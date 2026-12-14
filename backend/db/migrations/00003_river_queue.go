package migrations

import (
	"context"
	"database/sql"

	"github.com/pressly/goose/v3"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"github.com/riverqueue/river/rivermigrate"
)

// RiverSchemaVersion is the River migration version this schema is pinned to.
// When upgrading River, add a new goose Go migration that moves to the new
// version instead of changing this one.
const RiverSchemaVersion = 8

// RiverQueue installs River's tables (river_job, river_queue, river_leader, ...).
//
// It runs outside goose's transaction: one of River's steps adds an enum
// value and uses it, which Postgres doesn't allow in a single transaction.
// River runs each of its own steps in a transaction and records them in
// river_migration, so a failed run can be retried safely.
var RiverQueue = goose.NewGoMigration(3,
	&goose.GoFunc{RunDB: func(ctx context.Context, db *sql.DB) error {
		return migrateRiver(ctx, db, rivermigrate.DirectionUp, RiverSchemaVersion)
	}},
	&goose.GoFunc{RunDB: func(ctx context.Context, db *sql.DB) error {
		return migrateRiver(ctx, db, rivermigrate.DirectionDown, -1)
	}},
)

func migrateRiver(ctx context.Context, db *sql.DB, direction rivermigrate.Direction, target int) error {
	migrator, err := rivermigrate.New(riverdatabasesql.New(db), nil)
	if err != nil {
		return err
	}
	_, err = migrator.Migrate(ctx, direction, &rivermigrate.MigrateOpts{TargetVersion: target})
	return err
}

// Go lists the Go migrations, in version order.
func Go() []*goose.Migration {
	return []*goose.Migration{RiverQueue}
}
