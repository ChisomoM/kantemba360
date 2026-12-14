package conversations

import "github.com/labstack/echo/v4"

// RegisterRoutes adds the signed-in shop routes. require builds an RBAC check.
func RegisterRoutes(g *echo.Group, h Handler, require func(codes ...string) echo.MiddlewareFunc) {
	g.GET("/conversations", h.List, require("conversations.view"))
	g.GET("/conversations/:id", h.Get, require("conversations.view"))
	g.GET("/conversations/:id/messages", h.Messages, require("conversations.view"))
	g.POST("/conversations/:id/messages", h.Reply, require("conversations.reply"))
	g.PUT("/conversations/:id/mode", h.SetMode, require("conversations.reply"))
}
