package channels

import "github.com/labstack/echo/v4"

// RegisterRoutes adds the signed-in shop routes. require builds an RBAC check.
func RegisterRoutes(g *echo.Group, h Handler, require func(codes ...string) echo.MiddlewareFunc) {
	g.GET("/channels", h.List, require("channels.view"))
	g.POST("/channels/whatsapp", h.ConnectWhatsApp, require("channels.manage"))
	g.GET("/channels/templates", h.Templates, require("channels.view"))
	g.POST("/channels/templates/sync", h.SyncTemplates, require("channels.manage"))
	g.DELETE("/channels/:id", h.Disconnect, require("channels.manage"))
}
