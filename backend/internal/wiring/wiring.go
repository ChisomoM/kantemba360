// Package wiring builds the shared pieces every binary needs: config, logger,
// database, the App and the module list. cmd/api, cmd/worker and cmd/migrate
// call it so they are set up the same way.
package wiring

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/modules/catalog"
	"github.com/ChisomoM/kantemba360/backend/modules/channels"
	"github.com/ChisomoM/kantemba360/backend/modules/conversations"
	"github.com/ChisomoM/kantemba360/backend/modules/flows"
	"github.com/ChisomoM/kantemba360/backend/modules/ops"
	"github.com/ChisomoM/kantemba360/backend/modules/orders"
	paymentsmod "github.com/ChisomoM/kantemba360/backend/modules/payments"
	"github.com/ChisomoM/kantemba360/backend/modules/sellerbot"
	"github.com/ChisomoM/kantemba360/backend/modules/sellerdesk"
	"github.com/ChisomoM/kantemba360/backend/modules/shops"
	"github.com/ChisomoM/kantemba360/backend/modules/templates"
	config "github.com/ChisomoM/kantemba360/backend/pkg"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
	"github.com/ChisomoM/kantemba360/backend/pkg/llm/claude"
	"github.com/ChisomoM/kantemba360/backend/pkg/payments"
	"github.com/ChisomoM/kantemba360/backend/pkg/queue"
	"github.com/ChisomoM/kantemba360/backend/pkg/secrets"
	"github.com/ChisomoM/kantemba360/backend/pkg/storage"
	"github.com/ChisomoM/kantemba360/backend/pkg/whatsapp"

	"go.uber.org/zap"
	"gorm.io/gorm"
)

// ModulePermissions lists the permission codes of every feature module.
// Add a module's Permissions here when you add the module.
func ModulePermissions() []string {
	var perms []string
	perms = append(perms, shops.Permissions...)
	perms = append(perms, channels.Permissions...)
	perms = append(perms, conversations.Permissions...)
	perms = append(perms, catalog.Permissions...)
	perms = append(perms, orders.Permissions...)
	return perms
}

// Base is what every binary starts from.
type Base struct {
	Config *config.Config
	Logger *zap.SugaredLogger
	DB     *gorm.DB
	SQL    *sql.DB
}

// Close flushes the logger and closes the database pool.
func (b *Base) Close() {
	if b.SQL != nil {
		_ = b.SQL.Close()
	}
	_ = b.Logger.Sync()
}

// NewLogger returns a readable logger in development and JSON elsewhere.
func NewLogger(cfg *config.Config) (*zap.SugaredLogger, error) {
	var (
		logger *zap.Logger
		err    error
	)
	if cfg != nil && cfg.IsDevelopment() {
		logger, err = zap.NewDevelopment()
	} else {
		logger, err = zap.NewProduction()
	}
	if err != nil {
		return nil, err
	}
	return logger.Sugar(), nil
}

// Setup loads and checks config, then opens the database.
func Setup() (*Base, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	logger, err := NewLogger(cfg)
	if err != nil {
		return nil, fmt.Errorf("create logger: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("check config: %w", err)
	}
	database, err := db.Open(cfg, logger)
	if err != nil {
		return nil, err
	}
	sqlDB, err := database.DB()
	if err != nil {
		return nil, err
	}
	return &Base{Config: cfg, Logger: logger, DB: database, SQL: sqlDB}, nil
}

// NewApp builds the shared App: secrets box, job queue and permissions. It
// refuses to start while migrations are pending, and makes sure the default
// tenant and its roles exist.
func NewApp(ctx context.Context, b *Base) (*global.App, string, error) {
	if err := db.CheckSchema(ctx, b.SQL); err != nil {
		return nil, "", err
	}

	box, err := secrets.New(b.Config.SecretsKey)
	if err != nil {
		return nil, "", fmt.Errorf("SECRETS_KEY: %w", err)
	}
	q, err := queue.NewRiverQueue(b.SQL)
	if err != nil {
		return nil, "", fmt.Errorf("create job queue: %w", err)
	}

	app := global.New(b.Config, b.Logger)
	app.Secrets = box
	app.Queue = q
	app.Permissions = ModulePermissions()
	app.Channels = channel.NewRegistry(whatsapp.New(whatsapp.Config{
		AppSecret:  b.Config.WhatsAppAppSecret,
		GraphURL:   b.Config.WhatsAppGraphURL,
		APIVersion: b.Config.WhatsAppAPIVersion,
	}))
	switch b.Config.FileStorageType {
	case "", "local":
		files, err := storage.NewLocal(b.Config.FileStorageDir, b.Config.PublicBaseURL)
		if err != nil {
			return nil, "", err
		}
		app.Upload = files
	default:
		b.Logger.Warnw("FILE_STORAGE_TYPE is not supported yet: photo uploads are off", "type", b.Config.FileStorageType)
	}
	if b.Config.WhatsAppAppSecret == "" {
		b.Logger.Warn("WHATSAPP_APP_SECRET is not set: WhatsApp webhooks will be refused")
	}
	switch b.Config.PaymentProvider {
	case "", "mock":
		app.Payments = &payments.Mock{Secret: b.Config.MockPaymentSecret, ApproveAfter: b.Config.MockPaymentApproveAfter}
		if b.Config.Env != "development" && b.Config.Env != "test" {
			b.Logger.Warn("PAYMENT_PROVIDER is mock: payments are pretend, no money moves")
		}
		if b.Config.MockPaymentSecret == "" {
			b.Logger.Warn("MOCK_PAYMENT_SECRET is not set: mock payment callbacks will be refused (status checks still work)")
		}
	default:
		b.Logger.Warnw("PAYMENT_PROVIDER is not supported yet: customers won't be asked to pay", "provider", b.Config.PaymentProvider)
	}

	if b.Config.AnthropicAPIKey != "" {
		app.AI = claude.New(claude.Config{APIKey: b.Config.AnthropicAPIKey, Model: b.Config.AIModel})
	} else {
		b.Logger.Warn("ANTHROPIC_API_KEY is not set: the AI assistant is off and free text gets the menu")
	}

	// The default tenant is used in single-tenant mode and by tools; shops
	// get their own tenant at signup.
	defaultTenantID, err := db.EnsureDefaultTenant(b.DB, b.Config.DefaultTenantSlug)
	if err != nil {
		return nil, "", fmt.Errorf("create default tenant: %w", err)
	}
	if err := db.SeedDefaultRoles(b.DB, defaultTenantID, b.Logger, app.Permissions...); err != nil {
		return nil, "", fmt.Errorf("seed default roles: %w", err)
	}
	return app, defaultTenantID, nil
}

// Services are the module services more than one binary needs.
type Services struct {
	Channels      channels.Service
	SellerBot     sellerbot.Service
	Conversations conversations.Service
	Catalog       catalog.Service
	Orders        orders.Service
	Payments      paymentsmod.Service
}

// NewServices builds the shared module services.
func NewServices(app *global.App) *Services {
	ch := channels.NewService(app)
	cat := catalog.NewService(app)
	ord := orders.NewService(app, cat)
	desk := sellerdesk.New(app, cat, ord)
	pay := paymentsmod.NewService(app, ord)
	flow := flows.New(cat, ord, pay)
	if app.AI != nil {
		flow.SetAssistant(app.AI, app.Logger)
		flow.SetLimits(flows.Limits{
			ShopTurnsPerDay:      app.Config.AIShopTurnsPerDay,
			CustomerTurnsPerHour: app.Config.AICustomerTurnsPerHour,
		})
	}
	convs := conversations.NewService(app, ch, desk, flow)
	desk.SetConversations(convs)
	return &Services{
		Channels:      ch,
		SellerBot:     desk,
		Conversations: convs,
		Catalog:       cat,
		Orders:        ord,
		Payments:      pay,
	}
}

// RegisterWorkers adds every module's background jobs to the registry.
func RegisterWorkers(r *queue.Registry, app *global.App, database *gorm.DB) {
	svc := NewServices(app)
	shops.RegisterWorkers(r, app)
	templates.RegisterWorkers(r, app, database)
	sellerbot.RegisterWorkers(r, app)
	conversations.RegisterWorkers(r, app, database, svc.Conversations)
	orders.RegisterWorkers(r, app, database, svc.Orders, svc.Conversations)
	paymentsmod.RegisterWorkers(r, app, database, svc.Payments, svc.Orders, svc.Conversations)
	ops.RegisterWorkers(r, app, database)
}
