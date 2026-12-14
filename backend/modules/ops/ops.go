// Package ops is for the people who run KaNtemba360: alerts on background
// jobs that failed for good, and ControlHub views of usage and failed jobs.
package ops

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/modules/usage"
	"github.com/ChisomoM/kantemba360/backend/pkg/queue"
	"github.com/ChisomoM/kantemba360/backend/pkg/response"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

// CheckEvery is how often the worker looks for jobs that failed for good.
const CheckEvery = 15 * time.Minute

// FailedJobsCheck looks for jobs set aside since the last check.
type FailedJobsCheck struct{}

// Kind implements queue.Job.
func (FailedJobsCheck) Kind() string { return "ops.failed_jobs_check" }

// RegisterWorkers adds the failed-job check.
func RegisterWorkers(r *queue.Registry, app *global.App, platform *gorm.DB) {
	queue.Handle(r, func(ctx context.Context, _ FailedJobsCheck) error {
		return CheckFailed(ctx, app, platform.WithContext(ctx), time.Now().Add(-CheckEvery))
	})
	r.Every(CheckEvery, func() queue.Job { return FailedJobsCheck{} })
}

// CheckFailed logs, and emails to ALERT_EMAIL when set, the jobs set aside
// since t. Jobs are retried with growing waits first, so a job here failed
// every attempt.
func CheckFailed(ctx context.Context, app *global.App, platform *gorm.DB, since time.Time) error {
	counts, err := queue.FailedSince(platform, since)
	if err != nil || len(counts) == 0 {
		return err
	}
	kinds := make([]string, 0, len(counts))
	total := 0
	for k, n := range counts {
		kinds = append(kinds, fmt.Sprintf("%s: %d", k, n))
		total += n
	}
	sort.Strings(kinds)
	app.Logger.Errorw("background jobs failed for good", "count", total, "by_kind", kinds)
	if to := app.Config.AlertEmail; to != "" && app.Email != nil {
		body := fmt.Sprintf("%d background job(s) used up their retries in the last %d minutes:\n\n%s\n\n"+
			"See them in ControlHub (GET /api/v1/controlhub/jobs/failed) and retry with POST /api/v1/controlhub/jobs/<id>/retry.",
			total, int(CheckEvery.Minutes()), strings.Join(kinds, "\n"))
		if err := app.Email.Send(to, "KaNtemba360: background jobs failed", body); err != nil {
			app.Logger.Warnw("send failed-job alert", "error", err)
		}
	}
	return nil
}

// Handler serves the ControlHub operations routes.
type Handler struct {
	app      *global.App
	platform *gorm.DB
}

// NewHandler creates the handler. platform is the unscoped database.
func NewHandler(app *global.App, platform *gorm.DB) *Handler {
	return &Handler{app: app, platform: platform}
}

// Usage handles GET /api/v1/controlhub/usage?from&to: every shop's totals.
func (h *Handler) Usage(c echo.Context) error {
	p, ok := usage.ParsePeriod(c.QueryParam("from"), c.QueryParam("to"))
	if !ok {
		return c.JSON(http.StatusBadRequest, response.Error("Use dates like 2026-12-01, with from before to"))
	}
	rows, err := usage.AllShops(h.platform.WithContext(c.Request().Context()), p)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, response.Error("Could not load usage"))
	}
	return c.JSON(http.StatusOK, response.Success(map[string]any{"period": p, "shops": rows}))
}

// FailedJobs handles GET /api/v1/controlhub/jobs/failed.
func (h *Handler) FailedJobs(c echo.Context) error {
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	jobs, err := queue.Failed(h.platform.WithContext(c.Request().Context()), limit)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, response.Error("Could not load jobs"))
	}
	return c.JSON(http.StatusOK, response.Success(jobs))
}

type retrier interface {
	Retry(ctx context.Context, id int64) error
}

// RetryJob handles POST /api/v1/controlhub/jobs/:id/retry.
func (h *Handler) RetryJob(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return c.JSON(http.StatusBadRequest, response.Error("Job id must be a number"))
	}
	q, ok := h.app.Queue.(retrier)
	if !ok {
		return c.JSON(http.StatusServiceUnavailable, response.Error("The queue can't retry jobs"))
	}
	if err := q.Retry(c.Request().Context(), id); err != nil {
		return c.JSON(http.StatusNotFound, response.Error("No such job"))
	}
	return c.JSON(http.StatusOK, response.SuccessWithMessage("Job queued to run again", nil))
}

// RegisterRoutes mounts the routes on the ControlHub group.
func RegisterRoutes(g *echo.Group, h *Handler) {
	g.GET("/usage", h.Usage)
	g.GET("/jobs/failed", h.FailedJobs)
	g.POST("/jobs/:id/retry", h.RetryJob)
}
