package wiring

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ChisomoM/kantemba360/backend/middleware"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// TestRowLevelSecurity: in a shop's request, Postgres itself hides and
// refuses other shops' rows, even for a query with no tenant filter.
func TestRowLevelSecurity(t *testing.T) {
	base, c, _, _ := setupIntegration(t)
	if !middleware.RowLevelSecurityReady(base.DB) {
		t.Fatal("test database user can't use the app role")
	}

	// Every table with a tenant_id is locked, except the platform ones.
	var open []string
	base.DB.Raw(`SELECT c.table_name FROM information_schema.columns c
		JOIN pg_class p ON p.relname = c.table_name AND p.relkind = 'r'
		WHERE c.table_schema = 'public' AND c.column_name = 'tenant_id' AND NOT p.relrowsecurity
		AND c.table_name NOT IN ('seller_sessions')`).Scan(&open)
	if len(open) > 0 {
		t.Fatalf("tables with tenant_id but no row-level security: %v", open)
	}

	for _, s := range []struct{ name, slug, email, phone string }{
		{"Shop A", "shop-a", "a@rls.test", "0977000001"},
		{"Shop B", "shop-b", "b@rls.test", "0977000002"},
	} {
		if code, env := signup(c, s.name, s.slug, s.email, s.phone); code != http.StatusCreated {
			t.Fatalf("signup %s: %d %s", s.slug, code, env.Message)
		}
	}
	var tenantB string
	base.DB.Raw(`SELECT id FROM tenants WHERE slug = 'shop-b'`).Scan(&tenantB)
	var allShops int64
	base.DB.Raw(`SELECT count(*) FROM shops`).Scan(&allShops)
	if allShops < 2 {
		t.Fatalf("shops: %d", allShops)
	}

	cfg := middleware.TenantConfig{DB: base.DB, Logger: base.Logger, MultiTenantEnabled: true, DefaultTenantSlug: "default", RowLevelSecurity: true}
	e := echo.New()
	e.GET("/peek", func(c echo.Context) error {
		plain := c.Get("db").(*gorm.DB).Session(&gorm.Session{NewDB: true})
		var shops, users int64
		plain.Raw(`SELECT count(*) FROM shops`).Scan(&shops)
		plain.Raw(`SELECT count(*) FROM users`).Scan(&users)
		// Writing a row for another shop is refused.
		err := plain.Exec(`UPDATE shops SET display_name = 'taken' WHERE tenant_id = ?`, tenantB).Error
		var changed int64
		plain.Raw(`SELECT count(*) FROM shops WHERE display_name = 'taken'`).Scan(&changed)
		insertErr := plain.Transaction(func(tx *gorm.DB) error {
			return tx.Exec(`INSERT INTO categories (tenant_id, name) VALUES (?, 'sneaky')`, tenantB).Error
		})
		return c.JSON(http.StatusOK, map[string]any{
			"shops": shops, "users": users, "update_err": err != nil, "changed": changed, "insert_refused": insertErr != nil,
		})
	}, middleware.PublicTenantMiddleware(cfg))

	req := httptest.NewRequest(http.MethodGet, "/peek", nil)
	req.Header.Set(middleware.TenantHeader, "shop-a")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("peek: %d %s", rec.Code, rec.Body.String())
	}
	got := rec.Body.String()
	want := `{"changed":0,"insert_refused":true,"shops":1,"update_err":false,"users":1}` + "\n"
	if got != want {
		t.Fatalf("inside shop A's request:\n got %s\nwant %s", got, want)
	}
	var nameB string
	base.DB.Raw(`SELECT display_name FROM shops WHERE tenant_id = ?`, tenantB).Scan(&nameB)
	if nameB != "Shop B" {
		t.Fatalf("shop B renamed to %q", nameB)
	}

	// A request whose statement failed outside a savepoint keeps its own
	// error answer; one that claimed success gets a 500 instead.
	e.GET("/broken", func(c echo.Context) error {
		_ = c.Get("db").(*gorm.DB).Exec(`SELECT 1/0`).Error
		if c.QueryParam("claim") == "ok" {
			return c.JSON(http.StatusOK, map[string]string{"saved": "yes"})
		}
		return c.JSON(http.StatusConflict, map[string]string{"message": "taken"})
	}, middleware.PublicTenantMiddleware(cfg))
	for q, want := range map[string]int{"": http.StatusConflict, "?claim=ok": http.StatusInternalServerError} {
		req := httptest.NewRequest(http.MethodGet, "/broken"+q, nil)
		req.Header.Set(middleware.TenantHeader, "shop-a")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("broken%s: %d %s", q, rec.Code, rec.Body.String())
		}
	}
}
