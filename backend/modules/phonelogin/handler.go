package phonelogin

import (
	"errors"
	"net/http"

	"github.com/ChisomoM/kantemba360/backend/modules/auth"
	"github.com/ChisomoM/kantemba360/backend/pkg/response"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// CodeRequest asks for a code.
type CodeRequest struct {
	Phone string `json:"phone"`
}

// LoginRequest signs in with a code.
type LoginRequest struct {
	Phone string `json:"phone"`
	Code  string `json:"code"`
}

// Handler serves the WhatsApp sign-in endpoints.
type Handler struct{ service Service }

// NewHandler creates the handler.
func NewHandler(s Service) *Handler { return &Handler{service: s} }

// RequestCode handles POST /api/v1/auth/whatsapp/code. It always answers
// the same way for a number that belongs to someone and one that doesn't.
func (h *Handler) RequestCode(c echo.Context) error {
	var req CodeRequest
	if err := c.Bind(&req); err != nil || req.Phone == "" {
		return c.JSON(http.StatusBadRequest, response.Error("Enter your WhatsApp number"))
	}
	err := h.service.Request(c.Get("db").(*gorm.DB), req.Phone)
	if errors.Is(err, ErrNotSetUp) {
		return c.JSON(http.StatusServiceUnavailable, response.Error(err.Error()))
	}
	if err != nil {
		c.Logger().Errorf("login code: %v", err)
		return c.JSON(http.StatusInternalServerError, response.Error("Could not send a code"))
	}
	return c.JSON(http.StatusOK, response.SuccessWithMessage(
		"If that number belongs to someone in this shop, a code is on its way in WhatsApp", nil))
}

// Login handles POST /api/v1/auth/whatsapp/login.
func (h *Handler) Login(c echo.Context) error {
	var req LoginRequest
	if err := c.Bind(&req); err != nil || req.Phone == "" {
		return c.JSON(http.StatusBadRequest, response.Error("Enter your WhatsApp number and the code"))
	}
	resp, err := h.service.Login(c.Get("db").(*gorm.DB), req.Phone, req.Code, auth.RequestMeta(c))
	switch {
	case errors.Is(err, ErrCodeRequired):
		return c.JSON(http.StatusBadRequest, response.Error(err.Error()))
	case errors.Is(err, ErrInvalidCode):
		return c.JSON(http.StatusUnauthorized, response.Error(err.Error()))
	case errors.Is(err, ErrNotSetUp):
		return c.JSON(http.StatusServiceUnavailable, response.Error(err.Error()))
	case err != nil:
		c.Logger().Errorf("login with code: %v", err)
		return c.JSON(http.StatusInternalServerError, response.Error("Sign-in failed"))
	}
	return c.JSON(http.StatusOK, response.Success(resp))
}

// RegisterRoutes mounts the endpoints on the public, X-Tenant auth group.
func RegisterRoutes(g *echo.Group, h *Handler) {
	g.POST("/whatsapp/code", h.RequestCode)
	g.POST("/whatsapp/login", h.Login)
}
