package catalog

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/ChisomoM/kantemba360/backend/pkg/response"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// Handler serves the catalogue API.
type Handler struct {
	service Service
}

// NewHandler creates the catalogue handler.
func NewHandler(service Service) *Handler {
	return &Handler{service: service}
}

func tenantDB(c echo.Context) *gorm.DB { return c.Get("db").(*gorm.DB) }

func (h *Handler) fail(c echo.Context, err error, what string) error {
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrVariantNotFound):
		return c.JSON(http.StatusNotFound, response.Error(err.Error()))
	case errors.Is(err, ErrNameRequired), errors.Is(err, ErrBadPrice), errors.Is(err, ErrBadStock),
		errors.Is(err, ErrBadCategory), errors.Is(err, ErrBadImageURL), errors.Is(err, ErrBadImage),
		errors.Is(err, ErrVariantNeeded), errors.Is(err, ErrDuplicateVariant):
		return c.JSON(http.StatusBadRequest, response.Error(err.Error()))
	case errors.Is(err, ErrNoStorage):
		return c.JSON(http.StatusServiceUnavailable, response.Error(err.Error()))
	}
	c.Logger().Errorf("%s: %v", what, err)
	return c.JSON(http.StatusInternalServerError, response.Error("Could not "+what))
}

func bad(c echo.Context) error {
	return c.JSON(http.StatusBadRequest, response.Error("Invalid request body"))
}

// ListCategories handles GET /categories.
func (h *Handler) ListCategories(c echo.Context) error {
	cats, err := h.service.Categories(tenantDB(c), false)
	if err != nil {
		return h.fail(c, err, "load categories")
	}
	return c.JSON(http.StatusOK, response.Success(cats))
}

// CreateCategory handles POST /categories.
func (h *Handler) CreateCategory(c echo.Context) error {
	var req CategoryRequest
	if err := c.Bind(&req); err != nil {
		return bad(c)
	}
	cat, err := h.service.CreateCategory(tenantDB(c), req)
	if err != nil {
		return h.fail(c, err, "create the category")
	}
	return c.JSON(http.StatusCreated, response.Success(cat))
}

// UpdateCategory handles PUT /categories/:id.
func (h *Handler) UpdateCategory(c echo.Context) error {
	var req CategoryRequest
	if err := c.Bind(&req); err != nil {
		return bad(c)
	}
	cat, err := h.service.UpdateCategory(tenantDB(c), c.Param("id"), req)
	if err != nil {
		return h.fail(c, err, "update the category")
	}
	return c.JSON(http.StatusOK, response.Success(cat))
}

// DeleteCategory handles DELETE /categories/:id.
func (h *Handler) DeleteCategory(c echo.Context) error {
	if err := h.service.DeleteCategory(tenantDB(c), c.Param("id")); err != nil {
		return h.fail(c, err, "delete the category")
	}
	return c.JSON(http.StatusOK, response.Success(nil))
}

// ListProducts handles GET /products?category_id=&q=&offset=&limit=.
func (h *Handler) ListProducts(c echo.Context) error {
	offset, _ := strconv.Atoi(c.QueryParam("offset"))
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	products, total, err := h.service.Products(tenantDB(c), ProductFilter{
		CategoryID: c.QueryParam("category_id"), Search: c.QueryParam("q"), Offset: offset, Limit: limit,
	})
	if err != nil {
		return h.fail(c, err, "load products")
	}
	return c.JSON(http.StatusOK, response.Success(map[string]any{"items": products, "total": total}))
}

// GetProduct handles GET /products/:id.
func (h *Handler) GetProduct(c echo.Context) error {
	p, err := h.service.Product(tenantDB(c), c.Param("id"))
	if err != nil {
		return h.fail(c, err, "load the product")
	}
	return c.JSON(http.StatusOK, response.Success(p))
}

// CreateProduct handles POST /products.
func (h *Handler) CreateProduct(c echo.Context) error {
	var req ProductRequest
	if err := c.Bind(&req); err != nil {
		return bad(c)
	}
	p, err := h.service.CreateProduct(tenantDB(c), req)
	if err != nil {
		return h.fail(c, err, "create the product")
	}
	return c.JSON(http.StatusCreated, response.Success(p))
}

// UpdateProduct handles PUT /products/:id.
func (h *Handler) UpdateProduct(c echo.Context) error {
	var req ProductRequest
	if err := c.Bind(&req); err != nil {
		return bad(c)
	}
	p, err := h.service.UpdateProduct(tenantDB(c), c.Param("id"), req)
	if err != nil {
		return h.fail(c, err, "update the product")
	}
	return c.JSON(http.StatusOK, response.Success(p))
}

// SetStock handles PUT /products/:id/stock.
func (h *Handler) SetStock(c echo.Context) error {
	var req StockRequest
	if err := c.Bind(&req); err != nil {
		return bad(c)
	}
	p, err := h.service.SetStock(tenantDB(c), c.Param("id"), req)
	if err != nil {
		return h.fail(c, err, "update stock")
	}
	return c.JSON(http.StatusOK, response.Success(p))
}

// DeleteProduct handles DELETE /products/:id.
func (h *Handler) DeleteProduct(c echo.Context) error {
	if err := h.service.DeleteProduct(tenantDB(c), c.Param("id")); err != nil {
		return h.fail(c, err, "delete the product")
	}
	return c.JSON(http.StatusOK, response.Success(nil))
}

// AddImage handles POST /products/:id/images: JSON {"url"} or a multipart
// "file" field.
func (h *Handler) AddImage(c echo.Context) error {
	if fh, err := c.FormFile("file"); err == nil {
		if fh.Size > MaxImageBytes {
			return h.fail(c, ErrBadImage, "add the photo")
		}
		f, err := fh.Open()
		if err != nil {
			return bad(c)
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, MaxImageBytes+1))
		if err != nil {
			return bad(c)
		}
		p, err := h.service.UploadImage(tenantDB(c), c.Param("id"), data)
		if err != nil {
			return h.fail(c, err, "add the photo")
		}
		return c.JSON(http.StatusCreated, response.Success(p))
	}
	var req ImageRequest
	if err := c.Bind(&req); err != nil {
		return bad(c)
	}
	p, err := h.service.AddImageURL(tenantDB(c), c.Param("id"), req.URL)
	if err != nil {
		return h.fail(c, err, "add the photo")
	}
	return c.JSON(http.StatusCreated, response.Success(p))
}

// DeleteImage handles DELETE /products/:id/images/:image_id.
func (h *Handler) DeleteImage(c echo.Context) error {
	p, err := h.service.DeleteImage(tenantDB(c), c.Param("id"), c.Param("image_id"))
	if err != nil {
		return h.fail(c, err, "remove the photo")
	}
	return c.JSON(http.StatusOK, response.Success(p))
}

// RegisterRoutes adds the catalogue routes. require builds an RBAC check.
func RegisterRoutes(g *echo.Group, h *Handler, require func(codes ...string) echo.MiddlewareFunc) {
	view, manage := require("catalog.view"), require("catalog.manage")
	g.GET("/categories", h.ListCategories, view)
	g.POST("/categories", h.CreateCategory, manage)
	g.PUT("/categories/:id", h.UpdateCategory, manage)
	g.DELETE("/categories/:id", h.DeleteCategory, manage)
	g.GET("/products", h.ListProducts, view)
	g.GET("/products/:id", h.GetProduct, view)
	g.POST("/products", h.CreateProduct, manage)
	g.PUT("/products/:id", h.UpdateProduct, manage)
	g.PUT("/products/:id/stock", h.SetStock, manage)
	g.DELETE("/products/:id", h.DeleteProduct, manage)
	g.POST("/products/:id/images", h.AddImage, manage)
	g.DELETE("/products/:id/images/:image_id", h.DeleteImage, manage)
}
