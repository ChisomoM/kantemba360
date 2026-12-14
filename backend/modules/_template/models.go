package MODULENAME

import (
	"time"

	"github.com/ChisomoM/kantemba360/backend/models"

	"github.com/google/uuid"
)

// Item is this module's database model. Rename it and add your own fields.
// Embedding TenantBaseModel gives it an ID, timestamps, soft delete and tenant_id.
type Item struct {
	models.TenantBaseModel
	Name        string `gorm:"not null"`
	Description string `gorm:"type:text"`
}

// TableName sets the database table for Item.
func (Item) TableName() string {
	return "MODULENAME"
}

// CreateRequest is the DTO for creating an item.
type CreateRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// UpdateRequest is the DTO for updating an item. Omitted fields are left unchanged.
type UpdateRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
}

// ResponseDTO is what the API returns. Keep it separate from Item so that
// database columns are never exposed by accident.
type ResponseDTO struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func toDTO(item Item) ResponseDTO {
	return ResponseDTO{
		ID:          item.ID,
		Name:        item.Name,
		Description: item.Description,
		CreatedAt:   item.CreatedAt,
		UpdatedAt:   item.UpdatedAt,
	}
}
