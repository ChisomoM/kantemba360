// Command worker runs background jobs from the Postgres-backed queue.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ChisomoM/kantemba360/backend/internal/wiring"
	"github.com/ChisomoM/kantemba360/backend/pkg/queue"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap/exp/zapslog"
	"log/slog"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "worker:", err)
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

	app, _, err := wiring.NewApp(ctx, base)
	if err != nil {
		return err
	}

	pool, err := pgxpool.New(ctx, base.Config.DatabaseURL())
	if err != nil {
		return fmt.Errorf("connect worker pool: %w", err)
	}
	defer pool.Close()

	registry := queue.NewRegistry()
	wiring.RegisterWorkers(registry, app, base.DB)

	client, err := queue.NewWorkerClient(pool, registry, queue.WorkerConfig{
		Logger: slog.New(zapslog.NewHandler(base.Logger.Desugar().Core())),
	})
	if err != nil {
		return fmt.Errorf("create worker: %w", err)
	}
	if err := client.Start(ctx); err != nil {
		return fmt.Errorf("start worker: %w", err)
	}
	base.Logger.Infow("Worker started", "kinds", registry.Kinds())

	<-ctx.Done()

	// Let running jobs finish, then give up after 30 seconds.
	stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := client.Stop(stopCtx); err != nil {
		base.Logger.Warnf("Worker stop: %v", err)
	}
	base.Logger.Info("Worker stopped")
	return nil
}
