package controlhub

import (
	"github.com/ChisomoM/kantemba360/backend/pkg/response"
	"net/http"
	"strings"

	"github.com/ChisomoM/kantemba360/backend/pkg/tokens"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// Handler defines ControlHub HTTP handlers.
type Handler interface {
	LoginCompanyAdmin(c echo.Context) error
	RefreshToken(c echo.Context) error
	Logout(c echo.Context) error
}

// handler implements Handler.
type handler struct {
	service Service
}

// NewHandler creates a new ControlHub handler.
func NewHandler(service Service) Handler {
	return &handler{service: service}
}

// LoginCompanyAdmin handles POST /controlhub/auth/login
// Expects unscoped DB access (platform-level authentication).
func (h *handler) LoginCompanyAdmin(c echo.Context) error {
	var req CompanyAdminLoginRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, response.Error("Invalid request"))
	}

	// Unscoped platform DB (no tenant middleware here)
	db := c.Get("db").(*gorm.DB)
	email := strings.ToLower(strings.TrimSpace(req.Email))

	resp, err := h.service.LoginCompanyAdmin(db, email, req.Password, meta(c))
	if err != nil {
		return c.JSON(http.StatusUnauthorized, response.Error("Login failed"))
	}

	return c.JSON(http.StatusOK, response.Success(resp))
}

// RefreshToken handles POST /controlhub/auth/refresh
func (h *handler) RefreshToken(c echo.Context) error {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, response.Error("Invalid request"))
	}

	db := c.Get("db").(*gorm.DB)
	resp, err := h.service.RefreshToken(db, req.RefreshToken, meta(c))
	if err != nil {
		return c.JSON(http.StatusUnauthorized, response.Error("Token refresh failed"))
	}

	return c.JSON(http.StatusOK, response.Success(resp))
}

// Logout handles POST /controlhub/auth/logout and ends the refresh session.
func (h *handler) Logout(c echo.Context) error {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	_ = c.Bind(&req)
	if err := h.service.Logout(c.Get("db").(*gorm.DB), req.RefreshToken); err != nil {
		return c.JSON(http.StatusInternalServerError, response.Error("Logout failed"))
	}
	return c.JSON(http.StatusOK, response.SuccessWithMessage("Logged out successfully", nil))
}

func meta(c echo.Context) tokens.Meta {
	return tokens.Meta{UserAgent: c.Request().UserAgent(), IPAddress: c.RealIP()}
}
