// Command api serves the KaNtemba360 HTTP API.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ChisomoM/kantemba360/backend/internal/wiring"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "api:", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	base, err := wiring.Setup()
	if err != nil {
		return err
	}
	defer base.Close()

	app, defaultTenantID, err := wiring.NewApp(ctx, base)
	if err != nil {
		return err
	}
	e := wiring.NewRouter(app, base.DB, defaultTenantID)

	errCh := make(chan error, 1)
	go func() {
		base.Logger.Infof("API listening on :%s (%s)", base.Config.Port, base.Config.Env)
		if err := e.Start(":" + base.Config.Port); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := e.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	base.Logger.Info("API stopped")
	return nil
}
