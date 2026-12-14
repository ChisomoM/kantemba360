package payments

import (
	"errors"
	"io"
	"net/http"

	"github.com/ChisomoM/kantemba360/backend/modules/orders"
	"github.com/ChisomoM/kantemba360/backend/pkg/payments"
	"github.com/ChisomoM/kantemba360/backend/pkg/response"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// Handler serves the payment routes.
type Handler struct {
	service Service
}

// NewHandler creates the payments handler.
func NewHandler(service Service) *Handler { return &Handler{service: service} }

func tenantDB(c echo.Context) *gorm.DB { return c.Get("db").(*gorm.DB) }

func (h *Handler) fail(c echo.Context, err error, what string) error {
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrOrderNotFound), errors.Is(err, orders.ErrNotFound):
		return c.JSON(http.StatusNotFound, response.Error(err.Error()))
	case errors.Is(err, ErrNotPayable), errors.Is(err, ErrPromptWaiting), errors.Is(err, orders.ErrBadTransition):
		return c.JSON(http.StatusConflict, response.Error(err.Error()))
	case errors.Is(err, ErrBadNumber):
		return c.JSON(http.StatusBadRequest, response.Error(err.Error()))
	case errors.Is(err, ErrNoGateway):
		return c.JSON(http.StatusServiceUnavailable, response.Error(err.Error()))
	}
	c.Logger().Errorf("%s: %v", what, err)
	return c.JSON(http.StatusInternalServerError, response.Error("Could not "+what))
}

// List handles GET /orders/:id/payments.
func (h *Handler) List(c echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return h.fail(c, ErrOrderNotFound, "load payments")
	}
	list, err := h.service.ForOrder(tenantDB(c), id)
	if err != nil {
		return h.fail(c, err, "load payments")
	}
	return c.JSON(http.StatusOK, response.Success(list))
}

// Start handles POST /orders/:id/payments: sends the customer a payment
// prompt from the dashboard.
func (h *Handler) Start(c echo.Context) error {
	var req StartRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, response.Error("Invalid request body"))
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return h.fail(c, ErrOrderNotFound, "request payment")
	}
	scoped := tenantDB(c)
	number := req.MSISDN
	if number == "" {
		if number, err = h.service.DefaultNumber(scoped, id); err != nil {
			return h.fail(c, err, "request payment")
		}
	}
	p, created, err := h.service.Request(c.Request().Context(), scoped, id, number, true)
	if err != nil {
		return h.fail(c, err, "request payment")
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	return c.JSON(status, response.Success(p))
}

// Callback handles POST /webhooks/payments/:provider. It is public; the
// gateway signs each callback.
func (h *Handler) Callback(c echo.Context) error {
	body, err := io.ReadAll(io.LimitReader(c.Request().Body, 64<<10))
	if err != nil {
		return c.JSON(http.StatusBadRequest, response.Error("Invalid request body"))
	}
	err = h.service.HandleCallback(c.Request().Context(), c.Get("db").(*gorm.DB), c.Param("provider"), c.Request().Header, body)
	switch {
	case err == nil:
		return c.JSON(http.StatusOK, response.Success(map[string]string{"status": "ok"}))
	case errors.Is(err, ErrUnknownProvider):
		return c.JSON(http.StatusNotFound, response.Error(err.Error()))
	case errors.Is(err, payments.ErrBadSignature):
		return c.JSON(http.StatusUnauthorized, response.Error("bad signature"))
	}
	c.Logger().Errorf("payment callback: %v", err)
	return c.JSON(http.StatusBadRequest, response.Error("callback not accepted"))
}

// RegisterRoutes adds the dashboard routes. require builds an RBAC check.
func RegisterRoutes(g *echo.Group, h *Handler, require func(codes ...string) echo.MiddlewareFunc) {
	g.GET("/orders/:id/payments", h.List, require("orders.view"))
	g.POST("/orders/:id/payments", h.Start, require("orders.manage"))
}

// RegisterWebhooks adds the public callback route on a platform-DB group.
func RegisterWebhooks(g *echo.Group, h *Handler) {
	g.POST("/payments/:provider", h.Callback)
}
