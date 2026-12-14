package staff

import (
	"errors"
	"net/http"

	"github.com/ChisomoM/kantemba360/backend/modules/shops"
	"github.com/ChisomoM/kantemba360/backend/pkg/response"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// Handler serves the team endpoints.
type Handler interface {
	List(c echo.Context) error
	Add(c echo.Context) error
	Update(c echo.Context) error
	Remove(c echo.Context) error
	Reinvite(c echo.Context) error
}

type handler struct{ service Service }

// NewHandler creates the staff handler.
func NewHandler(s Service) Handler { return &handler{service: s} }

func tenantDB(c echo.Context) *gorm.DB { return c.Get("db").(*gorm.DB) }

func me(c echo.Context) uuid.UUID {
	s, _ := c.Get("user_id").(string)
	id, _ := uuid.Parse(s)
	return id
}

func (h *handler) fail(c echo.Context, err error, what string) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return c.JSON(http.StatusNotFound, response.Error(err.Error()))
	case errors.Is(err, ErrEmailTaken), errors.Is(err, ErrPhoneTaken), errors.Is(err, ErrLastOwner),
		errors.Is(err, ErrSelf), errors.Is(err, ErrInactive):
		return c.JSON(http.StatusConflict, response.Error(err.Error()))
	case errors.Is(err, ErrNameRequired), errors.Is(err, ErrBadEmail), errors.Is(err, ErrBadRole),
		errors.Is(err, shops.ErrInvalidPhone):
		return c.JSON(http.StatusBadRequest, response.Error(err.Error()))
	}
	c.Logger().Errorf("%s: %v", what, err)
	return c.JSON(http.StatusInternalServerError, response.Error("Could not "+what))
}

func param(c echo.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	return id, err == nil
}

// List handles GET /api/v1/staff.
func (h *handler) List(c echo.Context) error {
	out, err := h.service.List(tenantDB(c), me(c))
	if err != nil {
		return h.fail(c, err, "load the team")
	}
	return c.JSON(http.StatusOK, response.Success(out))
}

// Add handles POST /api/v1/staff.
func (h *handler) Add(c echo.Context) error {
	var in Input
	if err := c.Bind(&in); err != nil {
		return c.JSON(http.StatusBadRequest, response.Error("Invalid request body"))
	}
	out, err := h.service.Add(tenantDB(c), me(c), in)
	if err != nil {
		return h.fail(c, err, "add the team member")
	}
	return c.JSON(http.StatusCreated, response.Success(out))
}

// Update handles PUT /api/v1/staff/:id.
func (h *handler) Update(c echo.Context) error {
	id, ok := param(c)
	if !ok {
		return h.fail(c, ErrNotFound, "")
	}
	var in Input
	if err := c.Bind(&in); err != nil {
		return c.JSON(http.StatusBadRequest, response.Error("Invalid request body"))
	}
	out, err := h.service.Update(tenantDB(c), me(c), id, in)
	if err != nil {
		return h.fail(c, err, "update the team member")
	}
	return c.JSON(http.StatusOK, response.Success(out))
}

// Remove handles DELETE /api/v1/staff/:id.
func (h *handler) Remove(c echo.Context) error {
	id, ok := param(c)
	if !ok {
		return h.fail(c, ErrNotFound, "")
	}
	if err := h.service.Remove(tenantDB(c), me(c), id); err != nil {
		return h.fail(c, err, "remove the team member")
	}
	return c.JSON(http.StatusOK, response.Success(nil))
}

// Reinvite handles POST /api/v1/staff/:id/invite.
func (h *handler) Reinvite(c echo.Context) error {
	id, ok := param(c)
	if !ok {
		return h.fail(c, ErrNotFound, "")
	}
	link, err := h.service.Reinvite(tenantDB(c), me(c), id)
	if err != nil {
		return h.fail(c, err, "make a new link")
	}
	return c.JSON(http.StatusOK, response.Success(map[string]string{"invite_link": link}))
}
