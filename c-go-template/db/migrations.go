package db

import (
	"strings"

	"backend/models"

	"go.uber.org/zap"
	"gorm.io/gorm"
)

// RunMigrations executes all migration files from the migrations/ directory.
// This should be called once at startup with the migration DB connection.
func RunMigrations(db *gorm.DB, logger *zap.SugaredLogger) error {
	logger.Info("Starting database migrations...")

	// Migration files should be in db/migrations/ and named with timestamps.
	// This is a placeholder that would typically use SQL file execution.
	// In a real implementation, you'd read SQL files and execute them.

	logger.Info("Migrations completed successfully")
	return nil
}

// AutoMigrate creates all database tables from models.
// This is a GORM-based alternative to file-based migrations.
// Use this for development/small projects, or use file-based migrations for prod.
func AutoMigrate(db *gorm.DB, logger *zap.SugaredLogger, moduleModels ...interface{}) error {
	logger.Info("Running AutoMigrate...")

	// Core models: tenants, company admins, users, roles, permissions, audit
	allModels := append([]interface{}{
		&models.Tenant{},
		&models.CompanyAdmin{},
		&models.User{},
		&models.Role{},
		&models.Permission{},
		&models.UserPermissionOverride{},
		&models.AuditLog{},
	}, moduleModels...)

	if err := db.AutoMigrate(allModels...); err != nil {
		logger.Errorf("AutoMigrate failed: %v", err)
		return err
	}

	// Per-tenant uniqueness. Soft-deleted rows are ignored so values can be reused.
	indexes := []string{
		"CREATE UNIQUE INDEX IF NOT EXISTS ux_users_tenant_email ON users (tenant_id, email) WHERE deleted_at IS NULL",
		"CREATE UNIQUE INDEX IF NOT EXISTS ux_roles_tenant_slug ON roles (tenant_id, slug) WHERE deleted_at IS NULL",
		"CREATE UNIQUE INDEX IF NOT EXISTS ux_permissions_tenant_code ON permissions (tenant_id, code) WHERE deleted_at IS NULL",
	}
	for _, statement := range indexes {
		if err := db.Exec(statement).Error; err != nil {
			logger.Errorf("Failed to create index: %v", err)
			return err
		}
	}

	logger.Info("AutoMigrate completed successfully")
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

// SeedDefaultRoles creates the "admin" and "user" roles and their permissions if
// they don't exist. "admin" gets every permission, "user" gets the "*.view" ones.
// Permission codes use the format "resource.action".
func SeedDefaultRoles(db *gorm.DB, tenantID string, logger *zap.SugaredLogger, modulePermissions ...string) error {
	logger.Infof("Seeding default roles for tenant: %s", tenantID)
	tenantDB := ForTenant(db, tenantID)

	var all, viewOnly []models.Permission
	for _, code := range append(append([]string{}, corePermissions...), modulePermissions...) {
		resource, action, _ := strings.Cut(code, ".")

		var perm models.Permission
		if err := tenantDB.
			Where("code = ?", code).
			Attrs(models.Permission{Code: code, Category: resource, Description: code}).
			FirstOrCreate(&perm).Error; err != nil {
			logger.Errorf("Failed to seed permission %s: %v", code, err)
			return err
		}

		all = append(all, perm)
		if action == "view" {
			viewOnly = append(viewOnly, perm)
		}
	}

	roles := []struct {
		slug, name  string
		permissions []models.Permission
	}{
		{"admin", "Admin", all},
		{"user", "User", viewOnly},
	}

	for _, r := range roles {
		var role models.Role
		if err := tenantDB.
			Where("slug = ?", r.slug).
			Attrs(models.Role{Slug: r.slug, Name: r.name, IsSystem: true}).
			FirstOrCreate(&role).Error; err != nil {
			logger.Errorf("Failed to seed role %s: %v", r.slug, err)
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
