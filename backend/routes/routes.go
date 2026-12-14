// Package routes holds route groups that are not owned by one module.
// Modules register their own routes (see modules/*/routes.go and internal/wiring).
package routes

import (
	"github.com/ChisomoM/kantemba360/backend/middleware"
	"github.com/ChisomoM/kantemba360/backend/modules/controlhub"
	config "github.com/ChisomoM/kantemba360/backend/pkg"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// SetupControlHubRoutes registers ControlHub routes (platform-level, not tenant-scoped).
// It returns the signed-in ControlHub group for more platform routes.
func SetupControlHubRoutes(e *echo.Echo, handler controlhub.Handler, cfg *config.Config, database *gorm.DB) *echo.Group {
	// ControlHub sign-in is separate from shop sign-in.
	auth := e.Group("/controlhub/auth", middleware.PlatformDB(database))
	auth.POST("/login", handler.LoginCompanyAdmin)
	auth.POST("/refresh", handler.RefreshToken)
	auth.POST("/logout", handler.Logout)

	// Protected ControlHub routes: JWT + ControlHubOnly.
	controlhubAPI := e.Group("/api/v1/controlhub")
	controlhubAPI.Use(middleware.JWTMiddleware(cfg))
	controlhubAPI.Use(middleware.ControlHubOnly())
	return controlhubAPI
}
