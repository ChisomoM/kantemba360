package wiring

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/middleware"
	"github.com/ChisomoM/kantemba360/backend/modules/auth"
	"github.com/ChisomoM/kantemba360/backend/modules/catalog"
	"github.com/ChisomoM/kantemba360/backend/modules/channels"
	"github.com/ChisomoM/kantemba360/backend/modules/controlhub"
	"github.com/ChisomoM/kantemba360/backend/modules/conversations"
	"github.com/ChisomoM/kantemba360/backend/modules/ops"
	"github.com/ChisomoM/kantemba360/backend/modules/orders"
	paymentsmod "github.com/ChisomoM/kantemba360/backend/modules/payments"
	"github.com/ChisomoM/kantemba360/backend/modules/phonelogin"
	"github.com/ChisomoM/kantemba360/backend/modules/shops"
	"github.com/ChisomoM/kantemba360/backend/modules/staff"
	"github.com/ChisomoM/kantemba360/backend/modules/usage"
	"github.com/ChisomoM/kantemba360/backend/modules/webhooks"
	"github.com/ChisomoM/kantemba360/backend/pkg/storage"
	"github.com/ChisomoM/kantemba360/backend/routes"

	"github.com/labstack/echo/v4"
	echomw "github.com/labstack/echo/v4/middleware"
	"golang.org/x/time/rate"
	"gorm.io/gorm"
)

// NewRouter builds the HTTP API.
func NewRouter(app *global.App, database *gorm.DB, defaultTenantID string) *echo.Echo {
	cfg := app.Config
	logger := app.Logger

	e := echo.New()
	e.HideBanner = true
	e.HidePort = true
	// Trust X-Forwarded-For only from loopback and private networks (our own
	// reverse proxy), so clients can't fake their IP to dodge rate limits.
	e.IPExtractor = echo.ExtractIPFromXFFHeader()
	e.Use(echomw.Recover())
	e.Use(echomw.RequestID())
	// 1 MB for everything except product photo uploads, which may be 5 MB.
	e.Use(echomw.BodyLimitWithConfig(echomw.BodyLimitConfig{
		Limit: "1M",
		Skipper: func(c echo.Context) bool {
			return c.Request().Method == http.MethodPost && photoUpload.MatchString(c.Request().URL.Path)
		},
	}))
	e.Use(echomw.BodyLimitWithConfig(echomw.BodyLimitConfig{
		Limit:   "6M",
		Skipper: func(c echo.Context) bool { return !photoUpload.MatchString(c.Request().URL.Path) },
	}))
	e.Use(middleware.LoggerMiddleware(logger))
	e.Use(middleware.CORSMiddleware(middleware.CORSConfig{
		AllowedOrigins: splitOrigins(cfg.CORSAllowedOrigins),
		Logger:         logger,
	}))

	e.GET("/api/v1/health", func(c echo.Context) error {
		sqlDB, err := database.DB()
		if err == nil {
			err = sqlDB.PingContext(c.Request().Context())
		}
		if err != nil {
			return c.JSON(http.StatusServiceUnavailable, map[string]string{"status": "database unavailable"})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})

	// Stored files (product photos). WhatsApp fetches them from here, so this
	// must be reachable at PUBLIC_BASE_URL over https in production.
	if files, ok := app.Upload.(*storage.Local); ok {
		e.GET("/files/:bucket/*", func(c echo.Context) error {
			p, err := files.Path(c.Param("bucket"), c.Param("*"))
			if err != nil {
				return echo.ErrNotFound
			}
			c.Response().Header().Set("Cache-Control", "public, max-age=604800")
			c.Response().Header().Set("X-Content-Type-Options", "nosniff")
			return c.File(p)
		})
	}

	authService := auth.NewService(app)
	authHandler := auth.NewHandler(authService)
	shopsHandler := shops.NewHandler(shops.NewService(app, authService))
	controlhubHandler := controlhub.NewHandler(controlhub.NewService(app))
	svc := NewServices(app)
	channelsHandler := channels.NewHandler(svc.Channels)
	conversationsHandler := conversations.NewHandler(svc.Conversations)
	webhooksHandler := webhooks.NewHandler(app, webhooks.NewService(app))

	tenantCfg := middleware.TenantConfig{
		DB:                 database,
		Logger:             logger,
		MultiTenantEnabled: cfg.MultiTenantEnabled,
		DefaultTenantID:    defaultTenantID,
		DefaultTenantSlug:  cfg.DefaultTenantSlug,
		RowLevelSecurity:   middleware.RowLevelSecurityReady(database),
	}
	if !tenantCfg.RowLevelSecurity {
		logger.Warnw("row-level security is off: the database user can't switch to the " + middleware.AppRole +
			" role, so shops are kept apart by the code's tenant filter alone")
	}

	// Brake on guessing passwords and mass signups: AUTH_RATE_LIMIT requests
	// a minute per IP (default 10). Behind a proxy, set it to forward the
	// client IP (X-Forwarded-For) so each visitor gets their own allowance.
	limiter := func(next echo.HandlerFunc) echo.HandlerFunc { return next }
	if n := cfg.AuthRateLimit; n > 0 {
		limiter = echomw.RateLimiter(echomw.NewRateLimiterMemoryStoreWithConfig(
			echomw.RateLimiterMemoryStoreConfig{Rate: rate.Limit(float64(n) / 60.0), Burst: n},
		))
	}

	// Sign-in for a shop, picked by the X-Tenant header (the shop's link).
	publicAuth := e.Group("/api/v1/auth", limiter, middleware.PublicTenantMiddleware(tenantCfg))
	auth.RegisterPublicRoutes(publicAuth, authHandler)
	phonelogin.RegisterRoutes(publicAuth, phonelogin.NewHandler(phonelogin.NewService(app, authService)))

	// Session routes find the shop from the token itself.
	sessionAuth := e.Group("/api/v1/auth", limiter, middleware.PlatformDB(database))
	auth.RegisterSessionRoutes(sessionAuth, authHandler)

	// Shop signup creates a new tenant, so it runs on the platform db.
	signup := e.Group("/api/v1", limiter, middleware.PlatformDB(database))
	shops.RegisterPublicRoutes(signup, shopsHandler)

	// Meta's webhooks: public, signed by Meta, no tenant until the worker
	// finds the shop from the number.
	hooks := e.Group("/webhooks", middleware.PlatformDB(database))
	webhooks.RegisterRoutes(hooks, webhooksHandler)
	// Payment gateway callbacks: public, signed by the gateway.
	paymentsHandler := paymentsmod.NewHandler(svc.Payments)
	paymentsmod.RegisterWebhooks(hooks, paymentsHandler)

	// ControlHub (platform admins), separate from shop sign-in.
	hub := routes.SetupControlHubRoutes(e, controlhubHandler, cfg, database)
	ops.RegisterRoutes(hub, ops.NewHandler(app, database))

	// Signed-in shop routes.
	// A wider brake on the signed-in API: API_RATE_LIMIT requests a minute
	// per IP (default 600).
	apiLimiter := func(next echo.HandlerFunc) echo.HandlerFunc { return next }
	if n := cfg.APIRateLimit; n > 0 {
		apiLimiter = echomw.RateLimiter(echomw.NewRateLimiterMemoryStoreWithConfig(
			echomw.RateLimiterMemoryStoreConfig{Rate: rate.Limit(float64(n) / 60.0), Burst: n},
		))
	}
	api := e.Group("/api/v1", apiLimiter, middleware.JWTMiddleware(cfg), middleware.TenantMiddleware(tenantCfg))
	api.Use(middleware.AuditMiddleware(database, logger))
	require := func(codes ...string) echo.MiddlewareFunc {
		return middleware.RBACMiddleware(database, logger, codes...)
	}
	api.GET("/auth/me", authHandler.Me)
	shops.RegisterRoutes(api, shopsHandler, require)
	channels.RegisterRoutes(api, channelsHandler, require)
	conversations.RegisterRoutes(api, conversationsHandler, require)
	catalog.RegisterRoutes(api, catalog.NewHandler(svc.Catalog), require)
	orders.RegisterRoutes(api, orders.NewHandler(svc.Orders), require)
	paymentsmod.RegisterRoutes(api, paymentsHandler, require)
	usage.RegisterRoutes(api, require)
	staff.RegisterRoutes(api, staff.NewHandler(staff.NewService(app)), require)

	return e
}

// photoUpload matches POST /api/v1/products/:id/images.
var photoUpload = regexp.MustCompile(`^/api/v1/products/[^/]+/images/?$`)

func splitOrigins(s string) []string {
	var out []string
	for _, o := range strings.Split(s, ",") {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
		}
	}
	return out
}
