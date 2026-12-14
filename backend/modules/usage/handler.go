package usage

import (
	"net/http"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/pkg/response"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// ShopUsage handles GET /api/v1/shops/me/usage?from=YYYY-MM-DD&to=YYYY-MM-DD.
func ShopUsage(c echo.Context) error {
	p, ok := ParsePeriod(c.QueryParam("from"), c.QueryParam("to"))
	if !ok {
		return c.JSON(http.StatusBadRequest, response.Error("Use dates like 2026-12-01, with from before to"))
	}
	scoped := c.Get("db").(*gorm.DB)
	rows, err := ForShop(scoped, db.TenantOf(scoped), p)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, response.Error("Could not load usage"))
	}
	return c.JSON(http.StatusOK, response.Success(map[string]any{"period": p, "days": rows}))
}

// RegisterRoutes mounts the shop's usage on the signed-in API (owners).
func RegisterRoutes(g *echo.Group, require func(...string) echo.MiddlewareFunc) {
	g.GET("/shops/me/usage", ShopUsage, require("shops.update"))
}
