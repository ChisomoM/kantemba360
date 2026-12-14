package channels

import (
	"errors"
	"net/http"

	"github.com/ChisomoM/kantemba360/backend/pkg/response"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// Handler defines channel HTTP handlers.
type Handler interface {
	List(c echo.Context) error
	ConnectWhatsApp(c echo.Context) error
	Disconnect(c echo.Context) error
	Templates(c echo.Context) error
	SyncTemplates(c echo.Context) error
}

type handler struct {
	service Service
}

// NewHandler creates the channels handler.
func NewHandler(service Service) Handler {
	return &handler{service: service}
}

// List handles GET /api/v1/channels.
func (h *handler) List(c echo.Context) error {
	accts, err := h.service.List(c.Get("db").(*gorm.DB))
	if err != nil {
		c.Logger().Errorf("list channels: %v", err)
		return c.JSON(http.StatusInternalServerError, response.Error("Could not load channels"))
	}
	return c.JSON(http.StatusOK, response.Success(accts))
}

// ConnectWhatsApp handles POST /api/v1/channels/whatsapp.
func (h *handler) ConnectWhatsApp(c echo.Context) error {
	var req ConnectRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, response.Error("Invalid request"))
	}
	acct, err := h.service.Connect(c.Request().Context(), c.Get("db").(*gorm.DB), req)
	switch {
	case errors.Is(err, ErrInvalidIDs), errors.Is(err, ErrTokenRequired), errors.Is(err, ErrCheckFailed):
		return c.JSON(http.StatusBadRequest, response.Error(err.Error()))
	case errors.Is(err, ErrAlreadyConnected), errors.Is(err, ErrNumberTaken):
		return c.JSON(http.StatusConflict, response.Error(err.Error()))
	case err != nil:
		c.Logger().Errorf("connect whatsapp: %v", err)
		return c.JSON(http.StatusBadGateway, response.Error("Could not reach Meta to check the number, please try again"))
	}
	return c.JSON(http.StatusCreated, response.Success(acct))
}

// Disconnect handles DELETE /api/v1/channels/:id.
func (h *handler) Disconnect(c echo.Context) error {
	err := h.service.Disconnect(c.Get("db").(*gorm.DB), c.Param("id"))
	if errors.Is(err, ErrNotFound) {
		return c.JSON(http.StatusNotFound, response.Error(err.Error()))
	}
	if err != nil {
		c.Logger().Errorf("disconnect channel: %v", err)
		return c.JSON(http.StatusInternalServerError, response.Error("Could not disconnect"))
	}
	return c.JSON(http.StatusOK, response.SuccessWithMessage("Disconnected", nil))
}

// Templates handles GET /api/v1/channels/templates.
func (h *handler) Templates(c echo.Context) error {
	list, err := h.service.Templates(c.Get("db").(*gorm.DB))
	if errors.Is(err, ErrNoWaba) {
		return c.JSON(http.StatusOK, response.Success([]any{}))
	}
	if err != nil {
		c.Logger().Errorf("list templates: %v", err)
		return c.JSON(http.StatusInternalServerError, response.Error("Could not load message templates"))
	}
	return c.JSON(http.StatusOK, response.Success(list))
}

// SyncTemplates handles POST /api/v1/channels/templates/sync.
func (h *handler) SyncTemplates(c echo.Context) error {
	err := h.service.SyncTemplates(c.Request().Context(), c.Get("db").(*gorm.DB))
	if errors.Is(err, ErrNoWaba) {
		return c.JSON(http.StatusBadRequest, response.Error(err.Error()))
	}
	if err != nil {
		c.Logger().Errorf("sync templates: %v", err)
		return c.JSON(http.StatusInternalServerError, response.Error("Could not start the check"))
	}
	return c.JSON(http.StatusAccepted, response.SuccessWithMessage("Checking templates with Meta", nil))
}
