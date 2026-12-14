package MODULENAME

import (
	"errors"
	"net/http"

	"github.com/ChisomoM/kantemba360/backend/pkg/response"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// Handler defines all HTTP handlers for this module.
type Handler interface {
	Create(c echo.Context) error
	Get(c echo.Context) error
	List(c echo.Context) error
	Update(c echo.Context) error
	Delete(c echo.Context) error
}

// handler is the unexported implementation of Handler.
type handler struct {
	service Service
}

// NewHandler creates a new handler instance.
func NewHandler(service Service) Handler {
	return &handler{service: service}
}

// tenantDB returns the tenant-scoped DB set by TenantMiddleware.
func tenantDB(c echo.Context) *gorm.DB {
	return c.Get("db").(*gorm.DB)
}

// fail maps a service error to an HTTP response. Unexpected errors are logged
// and hidden from the client.
func fail(c echo.Context, err error) error {
	switch {
	case errors.Is(err, ErrNameRequired):
		return c.JSON(http.StatusBadRequest, response.Error(err.Error()))
	case errors.Is(err, gorm.ErrRecordNotFound):
		return c.JSON(http.StatusNotFound, response.Error("Item not found"))
	default:
		c.Logger().Error(err)
		return c.JSON(http.StatusInternalServerError, response.Error("Something went wrong"))
	}
}

func invalidID(c echo.Context) error {
	return c.JSON(http.StatusBadRequest, response.Error("Invalid id"))
}

func invalidBody(c echo.Context) error {
	return c.JSON(http.StatusBadRequest, response.Error("Invalid request body"))
}

// Create handles POST /MODULENAME
func (h *handler) Create(c echo.Context) error {
	var req CreateRequest
	if err := c.Bind(&req); err != nil {
		return invalidBody(c)
	}

	dto, err := h.service.Create(tenantDB(c), req)
	if err != nil {
		return fail(c, err)
	}

	return c.JSON(http.StatusCreated, response.Success(dto))
}

// Get handles GET /MODULENAME/:id
func (h *handler) Get(c echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return invalidID(c)
	}

	dto, err := h.service.Get(tenantDB(c), id)
	if err != nil {
		return fail(c, err)
	}

	return c.JSON(http.StatusOK, response.Success(dto))
}

// List handles GET /MODULENAME
func (h *handler) List(c echo.Context) error {
	dtos, err := h.service.List(tenantDB(c))
	if err != nil {
		return fail(c, err)
	}

	return c.JSON(http.StatusOK, response.Success(dtos))
}

// Update handles PUT /MODULENAME/:id
func (h *handler) Update(c echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return invalidID(c)
	}

	var req UpdateRequest
	// BindBody only: c.Bind would also try to bind the :id path parameter.
	if err := (&echo.DefaultBinder{}).BindBody(c, &req); err != nil {
		return invalidBody(c)
	}

	dto, err := h.service.Update(tenantDB(c), id, req)
	if err != nil {
		return fail(c, err)
	}

	return c.JSON(http.StatusOK, response.Success(dto))
}

// Delete handles DELETE /MODULENAME/:id
func (h *handler) Delete(c echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return invalidID(c)
	}

	if err := h.service.Delete(tenantDB(c), id); err != nil {
		return fail(c, err)
	}

	return c.JSON(http.StatusOK, response.SuccessWithMessage("Item deleted", nil))
}
