package MODULENAME

import (
	"errors"
	"strings"

	"github.com/ChisomoM/kantemba360/backend/global"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ErrNameRequired is returned when an item would be saved without a name.
var ErrNameRequired = errors.New("name is required")

// Service defines the business logic for this module.
//
// Every method receives the tenant-scoped *gorm.DB set up by TenantMiddleware,
// so there is no need to filter by or assign tenant_id here.
type Service interface {
	Create(db *gorm.DB, req CreateRequest) (*ResponseDTO, error)
	Get(db *gorm.DB, id uuid.UUID) (*ResponseDTO, error)
	List(db *gorm.DB) ([]ResponseDTO, error)
	Update(db *gorm.DB, id uuid.UUID, req UpdateRequest) (*ResponseDTO, error)
	Delete(db *gorm.DB, id uuid.UUID) error
}

// service is the unexported implementation of Service.
type service struct {
	app *global.App
}

// NewService creates a new service instance.
// Receives *global.App which holds infrastructure (config, logger, email, upload).
func NewService(app *global.App) Service {
	return &service{app: app}
}

// Create saves a new item.
func (s *service) Create(db *gorm.DB, req CreateRequest) (*ResponseDTO, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, ErrNameRequired
	}

	item := Item{Name: name, Description: req.Description}
	if err := db.Create(&item).Error; err != nil {
		return nil, err
	}

	dto := toDTO(item)
	return &dto, nil
}

// Get returns one item, or gorm.ErrRecordNotFound.
func (s *service) Get(db *gorm.DB, id uuid.UUID) (*ResponseDTO, error) {
	var item Item
	if err := db.First(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}

	dto := toDTO(item)
	return &dto, nil
}

// List returns all items, newest first. Add pagination before the table grows.
func (s *service) List(db *gorm.DB) ([]ResponseDTO, error) {
	var items []Item
	if err := db.Order("created_at DESC").Find(&items).Error; err != nil {
		return nil, err
	}

	dtos := make([]ResponseDTO, 0, len(items))
	for _, item := range items {
		dtos = append(dtos, toDTO(item))
	}
	return dtos, nil
}

// Update changes the fields present in the request.
func (s *service) Update(db *gorm.DB, id uuid.UUID, req UpdateRequest) (*ResponseDTO, error) {
	var item Item
	if err := db.First(&item, "id = ?", id).Error; err != nil {
		return nil, err
	}

	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" {
			return nil, ErrNameRequired
		}
		item.Name = name
	}
	if req.Description != nil {
		item.Description = *req.Description
	}

	if err := db.Model(&item).Select("Name", "Description").Updates(&item).Error; err != nil {
		return nil, err
	}

	dto := toDTO(item)
	return &dto, nil
}

// Delete soft-deletes an item, or returns gorm.ErrRecordNotFound.
func (s *service) Delete(db *gorm.DB, id uuid.UUID) error {
	result := db.Delete(&Item{}, "id = ?", id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
