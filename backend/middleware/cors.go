package middleware

import (
	"time"

	"net/http"

	"github.com/labstack/echo/v4"
	"go.uber.org/zap"
)

// CORSConfig holds CORS configuration.
type CORSConfig struct {
	AllowedOrigins []string
	Logger         *zap.SugaredLogger
}

// CORSMiddleware returns a configurable CORS middleware.
// AllowedOrigins should be provided via environment variable.
func CORSMiddleware(cfg CORSConfig) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			origin := c.Request().Header.Get("Origin")

			// Check if origin is allowed
			allowed := false
			for _, o := range cfg.AllowedOrigins {
				if origin == o {
					allowed = true
					break
				}
			}

			if allowed {
				c.Response().Header().Set("Access-Control-Allow-Origin", origin)
			}

			c.Response().Header().Set("Access-Control-Allow-Credentials", "true")
			c.Response().Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			c.Response().Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, "+TenantHeader)
			c.Response().Header().Set("Access-Control-Max-Age", "3600")

			if c.Request().Method == http.MethodOptions {
				return c.NoContent(http.StatusNoContent)
			}

			return next(c)
		}
	}
}

// LoggerMiddleware provides structured request/response logging via Zap.
func LoggerMiddleware(logger *zap.SugaredLogger) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			start := time.Now()
			err := next(c)
			if err != nil {
				c.Error(err)
			}
			req, res := c.Request(), c.Response()
			// The route pattern, not the raw path, and never the query
			// string, which can carry tokens.
			route := c.Path()
			if route == "" {
				route = req.URL.Path
			}
			fields := []any{
				"method", req.Method, "route", route, "status", res.Status,
				"ms", time.Since(start).Milliseconds(), "bytes", res.Size,
				"ip", c.RealIP(), "request_id", res.Header().Get(echo.HeaderXRequestID),
			}
			switch {
			case res.Status >= 500:
				logger.Errorw("request", fields...)
			case res.Status >= 400:
				logger.Warnw("request", fields...)
			default:
				logger.Infow("request", fields...)
			}
			return nil
		}
	}
}
