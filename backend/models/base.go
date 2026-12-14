package models

import (
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// BaseModel defines a standard set of fields with a UUID primary key.
// Use this as the base for models in single-tenant mode or shared infrastructure tables.
type BaseModel struct {
	ID        uuid.UUID      `json:"id" gorm:"type:uuid;primary_key;"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `json:"deleted_at,omitempty" gorm:"index"`
}

// BeforeCreate hook to generate a new UUID for the primary key if not already set.
func (b *BaseModel) BeforeCreate(tx *gorm.DB) (err error) {
	if b.ID == uuid.Nil {
		b.ID = uuid.New()
	}
	return
}

// TenantBaseModel extends BaseModel with tenant_id for multi-tenant applications.
// All domain models that belong to a specific tenant should embed this instead of BaseModel.
type TenantBaseModel struct {
	BaseModel
	TenantID string `json:"tenant_id" gorm:"index;not null"`
}

// TenantIDKey is the GORM session setting that holds the current tenant.
// It is set by db.ForTenant.
const TenantIDKey = "tenant_id"

// BeforeCreate stamps new records with the tenant of the current session,
// overriding any value supplied by the caller.
func (t *TenantBaseModel) BeforeCreate(tx *gorm.DB) error {
	if value, ok := tx.Get(TenantIDKey); ok {
		if id, ok := value.(string); ok {
			t.TenantID = id
		}
	}
	if t.TenantID == "" {
		return errors.New("tenant_id is required: use a tenant-scoped database session")
	}
	return t.BaseModel.BeforeCreate(tx)
}
