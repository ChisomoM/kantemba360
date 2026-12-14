package db

import (
	"github.com/ChisomoM/kantemba360/backend/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ForTenant returns a session limited to one tenant: queries, updates and deletes
// are filtered by tenant_id, and new records are stamped with it.
//
// Only use it with models that have a tenant_id column.
func ForTenant(base *gorm.DB, tenantID string) *gorm.DB {
	return base.
		Set(models.TenantIDKey, tenantID).
		Where(clause.Eq{
			Column: clause.Column{Table: clause.CurrentTable, Name: "tenant_id"},
			Value:  tenantID,
		}).
		Session(&gorm.Session{})
}

// EnsureDefaultTenant creates the default tenant if needed and returns its ID.
// It is safe to call from several processes at once.
func EnsureDefaultTenant(base *gorm.DB, slug string) (string, error) {
	if err := base.Clauses(clause.OnConflict{DoNothing: true}).
		Create(&models.Tenant{Name: slug, Slug: slug, IsActive: true}).Error; err != nil {
		return "", err
	}
	var tenant models.Tenant
	if err := base.Where("slug = ?", slug).First(&tenant).Error; err != nil {
		return "", err
	}
	return tenant.ID.String(), nil
}

// TenantOf returns the tenant a session from ForTenant is limited to, or "".
func TenantOf(scoped *gorm.DB) string {
	if v, ok := scoped.Get(models.TenantIDKey); ok {
		if id, ok := v.(string); ok {
			return id
		}
	}
	return ""
}
