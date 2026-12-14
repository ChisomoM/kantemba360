package wiring

import (
	"bytes"
	"context"
	"encoding/json"

	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/global"
	config "github.com/ChisomoM/kantemba360/backend/pkg"

	"github.com/labstack/echo/v4"
	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// The integration test needs a throwaway Postgres with pgvector. It wipes the
// public schema. Run it with:
//
//	TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/kantemba360_test?sslmode=disable go test ./...

type mailbox struct{ last string }

func (m *mailbox) Send(to, subject, body string) error { m.last = body; return nil }
func (m *mailbox) SendTemplate(string, string, map[string]interface{}) error {
	return nil
}

type client struct {
	t *testing.T
	e *echo.Echo
}

type envelope struct {
	Status  int             `json:"status"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func (c client) do(method, path string, body any, headers map[string]string) (int, envelope) {
	c.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	c.e.ServeHTTP(rec, req)
	var env envelope
	_ = json.Unmarshal(rec.Body.Bytes(), &env)
	if env.Message == "" && rec.Code >= 400 {
		env.Message = rec.Body.String()
	}
	return rec.Code, env
}

func bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

type session struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	User         struct {
		ID       string `json:"id"`
		TenantID string `json:"tenant_id"`
		Email    string `json:"email"`
		Phone    string `json:"phone"`
		RoleSlug string `json:"role_slug"`
	} `json:"user"`
}

func decode[T any](t *testing.T, raw json.RawMessage) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return v
}

func setupIntegration(t *testing.T) (*Base, client, *mailbox, *global.App) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	t.Setenv("APP_ENV", "test")
	t.Setenv("JWT_SECRET", strings.Repeat("x", 40))
	t.Setenv("SECRETS_KEY", "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	t.Setenv("AUTH_RATE_LIMIT", "0")
	t.Setenv("MULTI_TENANT_ENABLED", "true")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}

	gdb, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := gdb.DB()
	logger := zap.NewNop().Sugar()
	base := &Base{Config: cfg, Logger: logger, DB: gdb, SQL: sqlDB}
	t.Cleanup(base.Close)

	ctx := context.Background()
	for _, stmt := range []string{"DROP SCHEMA public CASCADE", "CREATE SCHEMA public"} {
		if _, err := sqlDB.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}

	// Migrations go up, all the way down, and up again.
	if err := db.Migrate(ctx, sqlDB, logger); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	provider, err := db.NewMigrator(sqlDB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 0); err != nil {
		t.Fatalf("migrate down: %v", err)
	}
	if err := db.Migrate(ctx, sqlDB, logger); err != nil {
		t.Fatalf("migrate up again: %v", err)
	}

	app, defaultTenantID, err := NewApp(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	mail := &mailbox{}
	app.Email = mail
	return base, client{t: t, e: NewRouter(app, gdb, defaultTenantID)}, mail, app
}

func signup(c client, shop, slug, email, phone string) (int, envelope) {
	return c.do(http.MethodPost, "/api/v1/shops/signup", map[string]string{
		"shop_name": shop, "slug": slug, "first_name": "Mutale", "last_name": "Banda",
		"email": email, "phone": phone, "password": "correct-horse-1",
	}, nil)
}

func TestShopSignupAndSessions(t *testing.T) {
	base, c, mail, _ := setupIntegration(t)

	if code, _ := c.do(http.MethodGet, "/api/v1/health", nil, nil); code != http.StatusOK {
		t.Fatalf("health: %d", code)
	}

	// Signup creates the shop and signs the owner in.
	code, env := signup(c, "Mama Joy's Kitchen", "", "Joy@Example.com", "097 123 4567")
	if code != http.StatusCreated {
		t.Fatalf("signup: %d %s", code, env.Message)
	}
	created := decode[struct {
		Shop struct {
			Slug, TenantID, ContactPhone, Currency, Status string
			Hours                                          json.RawMessage
		} `json:"shop"`
		Session session `json:"session"`
	}](t, env.Data)
	if created.Shop.Slug != "mama-joys-kitchen" || created.Shop.Currency != "ZMW" || created.Shop.Status != "active" {
		t.Fatalf("unexpected shop: %+v", created.Shop)
	}
	if created.Session.User.RoleSlug != "owner" || created.Session.User.Email != "joy@example.com" ||
		created.Session.User.Phone != "+260971234567" {
		t.Fatalf("unexpected owner: %+v", created.Session.User)
	}

	// Same link again is refused; bad input is a 400.
	if code, _ := signup(c, "Another", "mama-joys-kitchen", "x@example.com", "0971111111"); code != http.StatusConflict {
		t.Fatalf("duplicate slug: %d", code)
	}
	if code, _ := signup(c, "Bad Phone", "", "y@example.com", "12345"); code != http.StatusBadRequest {
		t.Fatalf("bad phone: %d", code)
	}
	if code, _ := signup(c, "Reserved", "admin", "z@example.com", "0971111111"); code != http.StatusBadRequest {
		t.Fatalf("reserved slug: %d", code)
	}

	// The access token opens the shop's own routes.
	code, env = c.do(http.MethodGet, "/api/v1/shops/me", nil, bearer(created.Session.AccessToken))
	if code != http.StatusOK || !strings.Contains(string(env.Data), "Mama Joy") {
		t.Fatalf("shops/me: %d %s", code, env.Data)
	}
	code, env = c.do(http.MethodPut, "/api/v1/shops/me", map[string]any{
		"description": "Nshima and village chicken", "hours": map[string]string{"mon": "08:00-18:00"},
	}, bearer(created.Session.AccessToken))
	if code != http.StatusOK || !strings.Contains(string(env.Data), "village chicken") {
		t.Fatalf("update shop: %d %s", code, env.Data)
	}
	if code, _ := c.do(http.MethodGet, "/api/v1/auth/me", nil, bearer(created.Session.AccessToken)); code != http.StatusOK {
		t.Fatalf("auth/me: %d", code)
	}
	if code, _ := c.do(http.MethodGet, "/api/v1/shops/me", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("shops/me without token: %d", code)
	}

	// A second shop sees only its own data.
	code, env = signup(c, "Chilenje Hardware", "", "tools@example.com", "0761234567")
	if code != http.StatusCreated {
		t.Fatalf("second signup: %d %s", code, env.Message)
	}
	second := decode[struct {
		Session session `json:"session"`
	}](t, env.Data)
	_, env = c.do(http.MethodGet, "/api/v1/shops/me", nil, bearer(second.Session.AccessToken))
	if !strings.Contains(string(env.Data), "Chilenje") || strings.Contains(string(env.Data), "Mama Joy") {
		t.Fatalf("tenant isolation: %s", env.Data)
	}

	// Login is per shop.
	shopHeader := map[string]string{"X-Tenant": "mama-joys-kitchen"}
	login := func(password string, headers map[string]string) (int, envelope) {
		return c.do(http.MethodPost, "/api/v1/auth/login",
			map[string]string{"email": "joy@example.com", "password": password}, headers)
	}
	if code, _ := login("wrong-password", shopHeader); code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", code)
	}
	if code, _ := login("correct-horse-1", map[string]string{"X-Tenant": "chilenje-hardware"}); code != http.StatusUnauthorized {
		t.Fatalf("login at the wrong shop: %d", code)
	}
	code, env = login("correct-horse-1", shopHeader)
	if code != http.StatusOK {
		t.Fatalf("login: %d %s", code, env.Message)
	}
	first := decode[session](t, env.Data)

	// Refresh rotates the token; reusing the old one ends every session.
	refresh := func(token string) (int, envelope) {
		return c.do(http.MethodPost, "/api/v1/auth/refresh", map[string]string{"refresh_token": token}, nil)
	}
	code, env = refresh(first.RefreshToken)
	if code != http.StatusOK {
		t.Fatalf("refresh: %d %s", code, env.Message)
	}
	rotated := decode[session](t, env.Data)
	if rotated.RefreshToken == first.RefreshToken {
		t.Fatal("refresh token was not rotated")
	}
	if code, _ := refresh(first.RefreshToken); code != http.StatusUnauthorized {
		t.Fatalf("reused refresh token: %d", code)
	}
	if code, _ := refresh(rotated.RefreshToken); code != http.StatusUnauthorized {
		t.Fatalf("session should be revoked after reuse: %d", code)
	}

	// Logout ends that session.
	_, env = login("correct-horse-1", shopHeader)
	third := decode[session](t, env.Data)
	if code, _ := c.do(http.MethodPost, "/api/v1/auth/logout", map[string]string{"refresh_token": third.RefreshToken}, nil); code != http.StatusOK {
		t.Fatalf("logout: %d", code)
	}
	if code, _ := refresh(third.RefreshToken); code != http.StatusUnauthorized {
		t.Fatalf("refresh after logout: %d", code)
	}

	// Password reset: the link works once, then the new password works.
	if code, _ := c.do(http.MethodPost, "/api/v1/auth/forgot-password",
		map[string]string{"email": "nobody@example.com"}, shopHeader); code != http.StatusOK {
		t.Fatalf("forgot (unknown email): %d", code)
	}
	if code, _ := c.do(http.MethodPost, "/api/v1/auth/forgot-password",
		map[string]string{"email": "joy@example.com"}, shopHeader); code != http.StatusOK {
		t.Fatalf("forgot: %d", code)
	}
	resetToken := tokenFromMail(t, mail.last)
	reset := func() int {
		code, _ := c.do(http.MethodPost, "/api/v1/auth/reset-password",
			map[string]string{"token": resetToken, "new_password": "new-password-22"}, nil)
		return code
	}
	if code := reset(); code != http.StatusOK {
		t.Fatalf("reset: %d", code)
	}
	if code := reset(); code == http.StatusOK {
		t.Fatal("reset token worked twice")
	}
	if code, _ := login("correct-horse-1", shopHeader); code != http.StatusUnauthorized {
		t.Fatalf("old password after reset: %d", code)
	}
	if code, _ := login("new-password-22", shopHeader); code != http.StatusOK {
		t.Fatalf("new password: %d", code)
	}

	// Each signup queued one shop_created job in the same transaction.
	var jobs int64
	if err := base.DB.Raw("SELECT count(*) FROM river_job WHERE kind = 'shops.shop_created'").Scan(&jobs).Error; err != nil {
		t.Fatal(err)
	}
	if jobs != 2 {
		t.Fatalf("expected 2 shop_created jobs, got %d", jobs)
	}

	var tenants int64
	base.DB.Raw("SELECT count(*) FROM tenants").Scan(&tenants)
	if tenants != 3 { // default + 2 shops
		t.Fatalf("expected 3 tenants, got %d", tenants)
	}
}

func tokenFromMail(t *testing.T, body string) string {
	t.Helper()
	for _, field := range strings.Fields(body) {
		if strings.Contains(field, "reset-password?token=") {
			u, err := url.Parse(field)
			if err != nil {
				t.Fatal(err)
			}
			return u.Query().Get("token")
		}
	}
	t.Fatalf("no reset link in mail: %q", body)
	return ""
}
