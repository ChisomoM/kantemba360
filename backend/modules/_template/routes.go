package MODULENAME

import "github.com/labstack/echo/v4"

// Permissions lists the permission codes this module uses. Pass them to
// db.SeedDefaultRoles in main.go so that roles can be granted them.
var Permissions = []string{
	"MODULENAME.view",
	"MODULENAME.create",
	"MODULENAME.update",
	"MODULENAME.delete",
}

// RegisterRoutes mounts the module on the protected API group.
// require builds a middleware that checks the user has a permission.
func RegisterRoutes(g *echo.Group, h Handler, require func(codes ...string) echo.MiddlewareFunc) {
	g.GET("/MODULENAME", h.List, require("MODULENAME.view"))
	g.GET("/MODULENAME/:id", h.Get, require("MODULENAME.view"))
	g.POST("/MODULENAME", h.Create, require("MODULENAME.create"))
	g.PUT("/MODULENAME/:id", h.Update, require("MODULENAME.update"))
	g.DELETE("/MODULENAME/:id", h.Delete, require("MODULENAME.delete"))
}
