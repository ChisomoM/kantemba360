package webhooks

import "github.com/labstack/echo/v4"

// RegisterRoutes adds the public webhook endpoints to a group that has the
// platform db (no tenant: the shop is found later from the number).
func RegisterRoutes(g *echo.Group, h Handler) {
	g.GET("/whatsapp", h.VerifyWhatsApp)
	g.POST("/whatsapp", h.ReceiveWhatsApp)
}
