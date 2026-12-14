package middleware

import (
	"net/http"

	"github.com/ChisomoM/kantemba360/backend/models"
	"github.com/ChisomoM/kantemba360/backend/pkg/response"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// TenantHeader lets public requests (login, register) pick a tenant by slug.
const TenantHeader = "X-Tenant"

// TenantConfig holds configuration for the tenant middleware.
//
// In single-tenant mode (MultiTenantEnabled=false) every request belongs to the
// default tenant, so handlers behave the same in both modes.
type TenantConfig struct {
	DB                 *gorm.DB
	Logger             *zap.SugaredLogger
	MultiTenantEnabled bool
	DefaultTenantID    string
	DefaultTenantSlug  string
	// RowLevelSecurity runs each request in a transaction under Postgres
	// row-level security. Set it from RowLevelSecurityReady.
	RowLevelSecurity bool
}

// TenantMiddleware reads the tenant from the validated JWT claims and attaches a
// tenant-scoped *gorm.DB to the context as "db". It must run after JWTMiddleware.
func TenantMiddleware(cfg TenantConfig) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			tenantID, _ := c.Get("tenant_id").(string)
			if _, err := uuid.Parse(tenantID); err != nil {
				return c.JSON(http.StatusUnauthorized, response.Error("Authentication required"))
			}
			if !cfg.MultiTenantEnabled && tenantID != cfg.DefaultTenantID {
				return c.JSON(http.StatusUnauthorized, response.Error("Authentication required"))
			}

			var count int64
			if err := cfg.DB.Model(&models.Tenant{}).
				Where("id = ? AND is_active = ?", tenantID, true).
				Count(&count).Error; err != nil || count == 0 {
				cfg.Logger.Warnf("Tenant not found: %s", tenantID)
				return c.JSON(http.StatusNotFound, response.Error("Tenant not found"))
			}

			return serveTenant(c, cfg, tenantID, next)
		}
	}
}

// PublicTenantMiddleware attaches a tenant-scoped "db" for routes that have no
// JWT yet. The tenant comes from the X-Tenant header, or is the default tenant.
func PublicTenantMiddleware(cfg TenantConfig) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			slug := cfg.DefaultTenantSlug
			if header := c.Request().Header.Get(TenantHeader); cfg.MultiTenantEnabled && header != "" {
				slug = header
			}

			var tenant models.Tenant
			if err := cfg.DB.Where("slug = ? AND is_active = ?", slug, true).First(&tenant).Error; err != nil {
				cfg.Logger.Warnf("Tenant not found: %s", slug)
				return c.JSON(http.StatusNotFound, response.Error("Tenant not found"))
			}

			return serveTenant(c, cfg, tenant.ID.String(), next)
		}
	}
}

// PlatformDB attaches the unscoped "db" for platform-level routes (ControlHub).
func PlatformDB(database *gorm.DB) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			c.Set("db", database)
			return next(c)
		}
	}
}
