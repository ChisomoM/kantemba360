package wiring

import (
	"net/http"
	"strings"

	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/middleware"
	"github.com/ChisomoM/kantemba360/backend/modules/auth"
	"github.com/ChisomoM/kantemba360/backend/modules/channels"
	"github.com/ChisomoM/kantemba360/backend/modules/controlhub"
	"github.com/ChisomoM/kantemba360/backend/modules/conversations"
	"github.com/ChisomoM/kantemba360/backend/modules/shops"
	"github.com/ChisomoM/kantemba360/backend/modules/webhooks"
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
	e.Use(echomw.BodyLimit("1M"))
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

	// Session routes find the shop from the token itself.
	sessionAuth := e.Group("/api/v1/auth", limiter, middleware.PlatformDB(database))
	auth.RegisterSessionRoutes(sessionAuth, authHandler)

	// Shop signup creates a new tenant, so it runs on the platform db.
	signup := e.Group("/api/v1", limiter, middleware.PlatformDB(database))
	shops.RegisterPublicRoutes(signup, shopsHandler)

	// Meta's webhooks: public, signed by Meta, no tenant until the worker
	// finds the shop from the number.
	webhooks.RegisterRoutes(e.Group("/webhooks", middleware.PlatformDB(database)), webhooksHandler)

	// ControlHub (platform admins), separate from shop sign-in.
	routes.SetupControlHubRoutes(e, controlhubHandler, cfg, database)

	// Signed-in shop routes.
	api := e.Group("/api/v1", middleware.JWTMiddleware(cfg), middleware.TenantMiddleware(tenantCfg))
	api.Use(middleware.AuditMiddleware(database, logger))
	require := func(codes ...string) echo.MiddlewareFunc {
		return middleware.RBACMiddleware(database, logger, codes...)
	}
	api.GET("/auth/me", authHandler.Me)
	shops.RegisterRoutes(api, shopsHandler, require)
	channels.RegisterRoutes(api, channelsHandler, require)
	conversations.RegisterRoutes(api, conversationsHandler, require)

	// Feature modules register their routes here, e.g.
	//   catalog.RegisterRoutes(api, catalog.NewHandler(catalog.NewService(app)), require)

	return e
}

func splitOrigins(s string) []string {
	var out []string
	for _, o := range strings.Split(s, ",") {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
		}
	}
	return out
}
