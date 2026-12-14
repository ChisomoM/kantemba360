package shops

import (
	"github.com/labstack/echo/v4"
)

// RegisterPublicRoutes adds signup to a group that has the platform db.
func RegisterPublicRoutes(g *echo.Group, h Handler) {
	g.POST("/shops/signup", h.Signup)
}

// RegisterRoutes adds the signed-in shop routes. require builds an RBAC check.
func RegisterRoutes(g *echo.Group, h Handler, require func(codes ...string) echo.MiddlewareFunc) {
	g.GET("/shops/me", h.GetMine, require("shops.view"))
	g.PUT("/shops/me", h.UpdateMine, require("shops.update"))
}
