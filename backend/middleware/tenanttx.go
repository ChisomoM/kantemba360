package middleware

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/pkg/response"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// AppRole is the Postgres role that row-level security applies to (see
// migration 00011_row_level_security.sql).
const AppRole = "kantemba_app"

// RowLevelSecurityReady reports whether the database user can switch to
// AppRole, so requests can run under row-level security.
func RowLevelSecurityReady(database *gorm.DB) bool {
	var ok bool
	err := database.Raw(`SELECT COALESCE((SELECT pg_has_role(current_user, oid, 'MEMBER')
		FROM pg_roles WHERE rolname = ?), false)`, AppRole).Scan(&ok).Error
	return err == nil && ok
}

// serveTenant runs next with a tenant-scoped "db". With row-level security
// on, the whole request runs in one transaction as AppRole with
// app.tenant_id set, so Postgres itself keeps other shops' rows out. The
// response is held until the transaction commits, so a client never reads
// an answer about data that isn't saved yet.
func serveTenant(c echo.Context, cfg TenantConfig, tenantID string, next echo.HandlerFunc) error {
	if !cfg.RowLevelSecurity {
		c.Set("db", db.ForTenant(cfg.DB, tenantID))
		return next(c)
	}

	tx := cfg.DB.WithContext(context.WithoutCancel(c.Request().Context())).Begin(&sql.TxOptions{})
	if tx.Error != nil {
		cfg.Logger.Errorw("begin request transaction", "error", tx.Error)
		return c.JSON(http.StatusServiceUnavailable, response.Error("Database unavailable"))
	}
	if err := tx.Exec("SET LOCAL ROLE " + AppRole).Error; err != nil {
		tx.Rollback()
		cfg.Logger.Errorw("switch to app role", "error", err)
		return c.JSON(http.StatusInternalServerError, response.Error("Something went wrong"))
	}
	if err := tx.Exec("SELECT set_config('app.tenant_id', ?, true)", tenantID).Error; err != nil {
		tx.Rollback()
		cfg.Logger.Errorw("set tenant", "error", err)
		return c.JSON(http.StatusInternalServerError, response.Error("Something went wrong"))
	}

	res := c.Response()
	out := res.Writer
	buf := &heldResponse{header: http.Header{}, status: http.StatusOK}
	res.Writer = buf
	done := false
	defer func() {
		if !done {
			tx.Rollback()
			res.Writer = out
		}
	}()

	c.Set("db", db.ForTenant(tx, tenantID))
	if err := next(c); err != nil {
		c.Error(err)
	}
	commitErr := tx.Commit().Error
	done = true
	res.Writer = out
	// A failed answer stays as the handler wrote it: nothing was meant to be
	// saved, and a failed statement may have already ended the transaction.
	if commitErr != nil && buf.status < 400 {
		cfg.Logger.Errorw("commit request transaction", "error", commitErr, "path", c.Path())
		for k := range out.Header() {
			out.Header().Del(k)
		}
		out.Header().Set(echo.HeaderContentType, echo.MIMEApplicationJSONCharsetUTF8)
		res.Status = http.StatusInternalServerError
		out.WriteHeader(http.StatusInternalServerError)
		_, _ = out.Write([]byte(`{"success":false,"message":"Could not save; please try again"}` + "\n"))
		return nil
	}
	for k, v := range buf.header {
		out.Header()[k] = v
	}
	out.WriteHeader(buf.status)
	_, _ = out.Write(buf.body.Bytes())
	return nil
}

// heldResponse keeps a response in memory until the transaction commits.
type heldResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (h *heldResponse) Header() http.Header         { return h.header }
func (h *heldResponse) WriteHeader(status int)      { h.status = status }
func (h *heldResponse) Write(b []byte) (int, error) { return h.body.Write(b) }
