// Command migrate applies or rolls back database migrations.
//
//	migrate up        apply all pending migrations (default)
//	migrate down      roll back the most recent migration
//	migrate status    list migrations and whether they are applied
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/internal/wiring"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
}

func run() error {
	cmd := "up"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	ctx := context.Background()

	base, err := wiring.Setup()
	if err != nil {
		return err
	}
	defer base.Close()

	switch cmd {
	case "up":
		return db.Migrate(ctx, base.SQL, base.Logger)
	case "down":
		provider, err := db.NewMigrator(base.SQL)
		if err != nil {
			return err
		}
		res, err := provider.Down(ctx)
		if res != nil {
			base.Logger.Infof("Rolled back %s", db.MigrationName(res.Source))
		}
		return err
	case "status":
		provider, err := db.NewMigrator(base.SQL)
		if err != nil {
			return err
		}
		statuses, err := provider.Status(ctx)
		if err != nil {
			return err
		}
		for _, s := range statuses {
			applied := "pending"
			if s.State == "applied" {
				applied = "applied " + s.AppliedAt.Format("2006-01-02 15:04")
			}
			fmt.Printf("%-28s %s\n", db.MigrationName(s.Source), applied)
		}
		return nil
	default:
		return fmt.Errorf("unknown command %q (use up, down or status)", cmd)
	}
}
