package webhooks

import (
	"crypto/subtle"
	"io"
	"net/http"

	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// Handler serves Meta's webhook endpoints.
type Handler interface {
	VerifyWhatsApp(c echo.Context) error
	ReceiveWhatsApp(c echo.Context) error
}

type handler struct {
	app     *global.App
	service Service
}

// NewHandler creates the webhooks handler.
func NewHandler(app *global.App, service Service) Handler {
	return &handler{app: app, service: service}
}

// VerifyWhatsApp handles GET /webhooks/whatsapp: Meta's handshake when the
// webhook URL is saved. It echoes hub.challenge when hub.verify_token
// matches WHATSAPP_VERIFY_TOKEN.
func (h *handler) VerifyWhatsApp(c echo.Context) error {
	want := h.app.Config.WhatsAppVerifyToken
	got := c.QueryParam("hub.verify_token")
	if want == "" || c.QueryParam("hub.mode") != "subscribe" ||
		subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return c.String(http.StatusForbidden, "verification failed")
	}
	return c.String(http.StatusOK, c.QueryParam("hub.challenge"))
}

// ReceiveWhatsApp handles POST /webhooks/whatsapp. A 200 tells Meta the
// items are safe with us; anything else makes Meta send them again later,
// which is harmless because items are stored once.
func (h *handler) ReceiveWhatsApp(c echo.Context) error {
	adapter, ok := h.app.Channels.Get(channel.ProviderWhatsApp)
	if !ok || h.app.Config.WhatsAppAppSecret == "" {
		h.app.Logger.Warn("whatsapp webhook refused: WHATSAPP_APP_SECRET is not set")
		return c.NoContent(http.StatusServiceUnavailable)
	}
	body, err := io.ReadAll(c.Request().Body)
	if err != nil {
		return c.NoContent(http.StatusBadRequest)
	}
	if !adapter.VerifySignature(body, c.Request().Header.Get) {
		h.app.Logger.Warnw("whatsapp webhook with a bad signature", "ip", c.RealIP())
		return c.NoContent(http.StatusUnauthorized)
	}
	batch, err := adapter.Parse(body)
	if err != nil {
		// Signed by Meta but not something we read (another object type).
		// Accept it so Meta doesn't retry it for days.
		h.app.Logger.Warnw("whatsapp webhook not parsed", "error", err)
		return c.NoContent(http.StatusOK)
	}
	stored, err := h.service.Store(c.Request().Context(), c.Get("db").(*gorm.DB), batch)
	if err != nil {
		h.app.Logger.Errorw("whatsapp webhook not stored", "error", err)
		return c.NoContent(http.StatusInternalServerError)
	}
	h.app.Logger.Debugw("whatsapp webhook", "messages", len(batch.Messages), "statuses", len(batch.Statuses), "templates", len(batch.Templates), "new", stored)
	return c.NoContent(http.StatusOK)
}
