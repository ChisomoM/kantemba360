package auth

import "github.com/labstack/echo/v4"

// RegisterPublicRoutes mounts the routes that need the shop from X-Tenant.
func RegisterPublicRoutes(g *echo.Group, h Handler) {
	g.POST("/login", h.Login)
	g.POST("/forgot-password", h.RequestPasswordReset)
}

// RegisterSessionRoutes mounts the routes whose token names the shop. The
// group must carry the platform (unscoped) database.
func RegisterSessionRoutes(g *echo.Group, h Handler) {
	g.POST("/refresh", h.RefreshToken)
	g.POST("/logout", h.Logout)
	g.POST("/reset-password", h.ResetPassword)
}
