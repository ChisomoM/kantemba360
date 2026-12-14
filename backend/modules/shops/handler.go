package shops

import (
	"errors"
	"net/http"

	"github.com/ChisomoM/kantemba360/backend/modules/auth"
	"github.com/ChisomoM/kantemba360/backend/pkg/response"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// Handler defines shop HTTP handlers.
type Handler interface {
	Signup(c echo.Context) error
	GetMine(c echo.Context) error
	UpdateMine(c echo.Context) error
}

type handler struct {
	service Service
}

// NewHandler creates the shops handler.
func NewHandler(service Service) Handler {
	return &handler{service: service}
}

// Signup handles POST /api/v1/shops/signup.
func (h *handler) Signup(c echo.Context) error {
	var req SignupRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, response.Error("Invalid request"))
	}
	db := c.Get("db").(*gorm.DB)

	resp, err := h.service.Signup(c.Request().Context(), db, req, auth.RequestMeta(c))
	switch {
	case errors.Is(err, ErrSlugTaken):
		return c.JSON(http.StatusConflict, response.Error(err.Error()))
	case IsValidationError(err):
		return c.JSON(http.StatusBadRequest, response.Error(err.Error()))
	case err != nil:
		c.Logger().Errorf("shop signup: %v", err)
		return c.JSON(http.StatusInternalServerError, response.Error("Signup failed"))
	}
	return c.JSON(http.StatusCreated, response.Success(resp))
}

// GetMine handles GET /api/v1/shops/me.
func (h *handler) GetMine(c echo.Context) error {
	shop, err := h.service.Get(c.Get("db").(*gorm.DB))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return c.JSON(http.StatusNotFound, response.Error("Shop not found"))
	}
	if err != nil {
		c.Logger().Errorf("get shop: %v", err)
		return c.JSON(http.StatusInternalServerError, response.Error("Could not load shop"))
	}
	return c.JSON(http.StatusOK, response.Success(shop))
}

// UpdateMine handles PUT /api/v1/shops/me.
func (h *handler) UpdateMine(c echo.Context) error {
	var req UpdateRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, response.Error("Invalid request"))
	}
	shop, err := h.service.Update(c.Get("db").(*gorm.DB), req)
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return c.JSON(http.StatusNotFound, response.Error("Shop not found"))
	case IsValidationError(err):
		return c.JSON(http.StatusBadRequest, response.Error(err.Error()))
	case err != nil:
		c.Logger().Errorf("update shop: %v", err)
		return c.JSON(http.StatusInternalServerError, response.Error("Could not save shop"))
	}
	return c.JSON(http.StatusOK, response.Success(shop))
}
