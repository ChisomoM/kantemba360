package global

import (
	config "github.com/ChisomoM/kantemba360/backend/pkg"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
	"github.com/ChisomoM/kantemba360/backend/pkg/llm"
	"github.com/ChisomoM/kantemba360/backend/pkg/payments"
	"github.com/ChisomoM/kantemba360/backend/pkg/queue"

	"go.uber.org/zap"
)

// App holds all shared infrastructure for the application.
// This is the single place where top-level infrastructure services (email, upload, config, logger)
// are initialized and stored. It is passed to module factories at startup.
//
// CRITICAL RULE: App NEVER contains *gorm.DB (or any tenant-scoped resource).
// Database access is always per-request, scoped by TenantMiddleware, and passed through
// handler → service as a method parameter.
//
// For adding new infrastructure services (e.g., LLM, transcriber, channel registry):
// 1. Add the field to App struct with an interface type, not concrete type
// 2. Set it in internal/wiring when the process starts
// 3. Module services receive App and use app.ServiceInterface
type App struct {
	Config *config.Config
	Logger *zap.SugaredLogger

	// Infrastructure services (tenant-agnostic)
	// Use interfaces to allow swapping implementations per project
	Email   EmailSender  // may be nil until an email provider is wired in
	Upload  FileUploader // may be nil until object storage is wired in
	Queue   queue.Queue  // background jobs (River on Postgres)
	Secrets Secrets      // encrypts tokens at rest

	// Channels holds one adapter per messaging app (WhatsApp now). Modules
	// send and parse only through these adapters, never by calling Meta.
	Channels *channel.Registry

	// Payments is the mobile money gateway (pkg/payments.Mock until one is chosen).
	Payments payments.Provider

	// AI is the shop assistant's model (pkg/llm/claude); nil when off.
	AI llm.Agent

	// Permissions lists every permission code from core and feature modules.
	// Shop signup seeds roles with it.
	Permissions []string
}

// Secrets encrypts small secrets before they are stored (pkg/secrets.Box).
type Secrets interface {
	Encrypt(plaintext string) (string, error)
	Decrypt(ciphertext string) (string, error)
}

// EmailSender is an interface for email services.
// Implementations can be SMTP, SendGrid, AWS SES, etc.
type EmailSender interface {
	Send(to, subject, body string) error
	SendTemplate(to, templateName string, data map[string]interface{}) error
}

// FileUploader is an interface for file storage services.
// Implementations can be MinIO, AWS S3, local filesystem, etc.
type FileUploader interface {
	Upload(bucketName, objectName string, data []byte) (url string, err error)
	Download(bucketName, objectName string) ([]byte, error)
	Delete(bucketName, objectName string) error
	GeneratePresignedURL(bucketName, objectName string, expirySeconds int) (url string, err error)
}

// New creates the App. Optional services can be set on the returned value.
// It is called once at startup by the wiring package.
func New(cfg *config.Config, logger *zap.SugaredLogger) *App {
	return &App{Config: cfg, Logger: logger}
}
