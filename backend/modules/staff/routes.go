package staff

import "github.com/labstack/echo/v4"

// RegisterRoutes adds the team routes. The users.* permissions are core
// permissions: owners have them all, staff only users.view.
func RegisterRoutes(g *echo.Group, h Handler, require func(codes ...string) echo.MiddlewareFunc) {
	g.GET("/staff", h.List, require("users.view"))
	g.POST("/staff", h.Add, require("users.create"))
	g.PUT("/staff/:id", h.Update, require("users.update"))
	g.DELETE("/staff/:id", h.Remove, require("users.delete"))
	g.POST("/staff/:id/invite", h.Reinvite, require("users.update"))
}
