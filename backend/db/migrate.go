package db

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/ChisomoM/kantemba360/backend/db/migrations"
	"github.com/ChisomoM/kantemba360/backend/models"

	"github.com/pressly/goose/v3"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// NewMigrator returns a goose provider over the embedded migrations.
// SQL files in db/migrations are the only source of schema; GORM never
// creates or alters tables.
func NewMigrator(sqlDB *sql.DB) (*goose.Provider, error) {
	return goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.SQL,
		goose.WithGoMigrations(migrations.Go()...),
	)
}

// Migrate applies every pending migration.
func Migrate(ctx context.Context, sqlDB *sql.DB, logger *zap.SugaredLogger) error {
	provider, err := NewMigrator(sqlDB)
	if err != nil {
		return fmt.Errorf("load migrations: %w", err)
	}
	results, err := provider.Up(ctx)
	for _, r := range results {
		logger.Infof("Migrated %s (%s)", MigrationName(r.Source), r.Duration)
	}
	if err != nil {
		return fmt.Errorf("migrate up: %w", err)
	}
	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		return err
	}
	logger.Infof("Database schema at version %d", version)
	return nil
}

// CheckSchema returns an error if migrations are pending, so the api and the
// worker refuse to start against an old schema.
func CheckSchema(ctx context.Context, sqlDB *sql.DB) error {
	provider, err := NewMigrator(sqlDB)
	if err != nil {
		return err
	}
	pending, err := provider.HasPending(ctx)
	if err != nil {
		return fmt.Errorf("check migrations: %w", err)
	}
	if pending {
		return fmt.Errorf("database has pending migrations: run `make migrate` first")
	}
	return nil
}

// corePermissions are the permissions that exist without any feature modules.
var corePermissions = []string{
	"users.view",
	"users.create",
	"users.update",
	"users.delete",
	"admin.manage",
}

// Role slugs seeded for every shop.
const (
	RoleOwner = "owner" // the person who signed the shop up; every permission
	RoleStaff = "staff" // shop staff: every view permission plus StaffActions
)

// StaffActions are the day-to-day permissions staff get on top of viewing:
// moving orders on and answering customers. Products, settings, WhatsApp
// and the team stay with owners. Migration 00009 grants them to shops made
// before this list existed.
var StaffActions = []string{"orders.manage", "conversations.reply"}

// SeedDefaultRoles creates the "owner" and "staff" roles and their permissions
// for a tenant if they don't exist. Permission codes use "resource.action".
// It is safe to run more than once, and inside a transaction.
func SeedDefaultRoles(db *gorm.DB, tenantID string, logger *zap.SugaredLogger, modulePermissions ...string) error {
	tenantDB := ForTenant(db, tenantID)

	var all, staffPerms []models.Permission
	seen := map[string]bool{}
	for _, code := range append(append([]string{}, corePermissions...), modulePermissions...) {
		if seen[code] {
			continue
		}
		seen[code] = true
		resource, action, _ := strings.Cut(code, ".")

		// Insert-if-missing, then read back: safe when the API and worker
		// start at the same time.
		if err := tenantDB.Clauses(clause.OnConflict{DoNothing: true}).
			Create(&models.Permission{Code: code, Category: resource, Description: code}).Error; err != nil {
			logger.Errorf("Failed to seed permission %s: %v", code, err)
			return err
		}
		var perm models.Permission
		if err := tenantDB.Where("code = ?", code).First(&perm).Error; err != nil {
			return err
		}

		all = append(all, perm)
		if action == "view" || slices.Contains(StaffActions, code) {
			staffPerms = append(staffPerms, perm)
		}
	}

	roles := []struct {
		slug, name  string
		permissions []models.Permission
	}{
		{RoleOwner, "Owner", all},
		{RoleStaff, "Staff", staffPerms},
	}

	for _, r := range roles {
		if err := tenantDB.Clauses(clause.OnConflict{DoNothing: true}).
			Create(&models.Role{Slug: r.slug, Name: r.name, IsSystem: true}).Error; err != nil {
			logger.Errorf("Failed to seed role %s: %v", r.slug, err)
			return err
		}
		var role models.Role
		if err := tenantDB.Where("slug = ?", r.slug).First(&role).Error; err != nil {
			return err
		}

		// The join table has no tenant_id, so this uses the unscoped session.
		if err := db.Model(&role).Association("Permissions").Append(r.permissions); err != nil {
			logger.Errorf("Failed to grant permissions to role %s: %v", r.slug, err)
			return err
		}
	}

	return nil
}

// MigrationName names a migration for logs: its file, or "NNNNN (Go)".
func MigrationName(src *goose.Source) string {
	if src.Path != "" {
		return src.Path
	}
	return fmt.Sprintf("%05d (Go)", src.Version)
}
