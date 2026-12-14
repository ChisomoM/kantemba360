package db

import (
	"backend/models"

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
func EnsureDefaultTenant(base *gorm.DB, slug string) (string, error) {
	var tenant models.Tenant
	err := base.
		Where("slug = ?", slug).
		Attrs(models.Tenant{Name: slug, Slug: slug, IsActive: true}).
		FirstOrCreate(&tenant).Error
	if err != nil {
		return "", err
	}
	return tenant.ID.String(), nil
}
