package auth

import (
	"errors"
	"net/http"

	"github.com/ChisomoM/kantemba360/backend/pkg/response"
	"github.com/ChisomoM/kantemba360/backend/pkg/tokens"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// Handler defines auth HTTP handlers.
type Handler interface {
	Login(c echo.Context) error
	RefreshToken(c echo.Context) error
	Logout(c echo.Context) error
	RequestPasswordReset(c echo.Context) error
	ResetPassword(c echo.Context) error
	Me(c echo.Context) error
}

type handler struct {
	service Service
}

// NewHandler creates a new auth handler.
func NewHandler(service Service) Handler {
	return &handler{service: service}
}

// RequestMeta returns the user agent and IP stored with a session.
func RequestMeta(c echo.Context) tokens.Meta {
	return tokens.Meta{UserAgent: c.Request().UserAgent(), IPAddress: c.RealIP()}
}

// Login handles POST /api/v1/auth/login (shop picked by the X-Tenant header).
func (h *handler) Login(c echo.Context) error {
	var req LoginRequest
	if err := c.Bind(&req); err != nil || req.Email == "" || req.Password == "" {
		return c.JSON(http.StatusBadRequest, response.Error("Email and password are required"))
	}
	db := c.Get("db").(*gorm.DB)

	resp, err := h.service.Login(db, req.Email, req.Password, RequestMeta(c))
	if errors.Is(err, ErrInvalidCredentials) {
		return c.JSON(http.StatusUnauthorized, response.Error("Wrong shop, email or password"))
	}
	if err != nil {
		c.Logger().Errorf("login: %v", err)
		return c.JSON(http.StatusInternalServerError, response.Error("Login failed"))
	}
	return c.JSON(http.StatusOK, response.Success(resp))
}

// RefreshToken handles POST /api/v1/auth/refresh. The old refresh token stops
// working; use the one in the response.
func (h *handler) RefreshToken(c echo.Context) error {
	var req RefreshTokenRequest
	if err := c.Bind(&req); err != nil || req.RefreshToken == "" {
		return c.JSON(http.StatusBadRequest, response.Error("refresh_token is required"))
	}
	db := c.Get("db").(*gorm.DB)

	resp, err := h.service.Refresh(db, req.RefreshToken, RequestMeta(c))
	if errors.Is(err, ErrInvalidCredentials) {
		return c.JSON(http.StatusUnauthorized, response.Error("Session expired, please sign in again"))
	}
	if err != nil {
		c.Logger().Errorf("refresh: %v", err)
		return c.JSON(http.StatusInternalServerError, response.Error("Token refresh failed"))
	}
	return c.JSON(http.StatusOK, response.Success(resp))
}

// Logout handles POST /api/v1/auth/logout.
func (h *handler) Logout(c echo.Context) error {
	var req RefreshTokenRequest
	_ = c.Bind(&req)
	db := c.Get("db").(*gorm.DB)
	if err := h.service.Logout(db, req.RefreshToken); err != nil {
		c.Logger().Errorf("logout: %v", err)
		return c.JSON(http.StatusInternalServerError, response.Error("Logout failed"))
	}
	return c.JSON(http.StatusOK, response.SuccessWithMessage("Signed out", nil))
}

// RequestPasswordReset handles POST /api/v1/auth/forgot-password. It answers
// the same way whether or not the email exists.
func (h *handler) RequestPasswordReset(c echo.Context) error {
	var req PasswordResetRequest
	if err := c.Bind(&req); err != nil || req.Email == "" {
		return c.JSON(http.StatusBadRequest, response.Error("Email is required"))
	}
	db := c.Get("db").(*gorm.DB)
	if err := h.service.RequestPasswordReset(db, req.Email); err != nil {
		c.Logger().Errorf("forgot password: %v", err)
	}
	return c.JSON(http.StatusOK, response.SuccessWithMessage(
		"If that email belongs to an account in this shop, a reset link is on its way", nil))
}

// ResetPassword handles POST /api/v1/auth/reset-password.
func (h *handler) ResetPassword(c echo.Context) error {
	var req ResetPasswordRequest
	if err := c.Bind(&req); err != nil || req.Token == "" {
		return c.JSON(http.StatusBadRequest, response.Error("token and new_password are required"))
	}
	db := c.Get("db").(*gorm.DB)

	err := h.service.ResetPassword(db, req.Token, req.NewPassword)
	switch {
	case errors.Is(err, ErrWeakPassword):
		return c.JSON(http.StatusBadRequest, response.Error(err.Error()))
	case errors.Is(err, tokens.ErrInvalid):
		return c.JSON(http.StatusBadRequest, response.Error("This reset link has expired or was already used"))
	case err != nil:
		c.Logger().Errorf("reset password: %v", err)
		return c.JSON(http.StatusInternalServerError, response.Error("Reset failed"))
	}
	return c.JSON(http.StatusOK, response.SuccessWithMessage("Password changed. Please sign in again.", nil))
}

// Me handles GET /api/v1/auth/me: the signed-in user.
func (h *handler) Me(c echo.Context) error {
	userID, _ := c.Get("user_id").(string)
	db := c.Get("db").(*gorm.DB)
	user, err := h.service.Me(db, userID)
	if errors.Is(err, ErrInvalidCredentials) {
		return c.JSON(http.StatusUnauthorized, response.Error("Session expired, please sign in again"))
	}
	if err != nil {
		c.Logger().Errorf("me: %v", err)
		return c.JSON(http.StatusInternalServerError, response.Error("Could not load your account"))
	}
	return c.JSON(http.StatusOK, response.Success(user))
}
