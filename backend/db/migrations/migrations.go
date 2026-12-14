// Package migrations holds the database schema. It is the only source of
// schema: SQL files for our own tables, plus a Go migration that installs
// River's queue tables at a pinned version.
//
// Add a change as the next numbered file, e.g. 00004_channels.sql, with
// "-- +goose Up" and "-- +goose Down" sections. Never edit a migration that has
// already run anywhere; add a new one instead.
package migrations

import "embed"

// SQL is the embedded set of SQL migration files.
//
//go:embed *.sql
var SQL embed.FS
