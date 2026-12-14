// Package catalog holds a shop's categories, products, variants and images.
package catalog

import (
	"github.com/ChisomoM/kantemba360/backend/models"
	"github.com/ChisomoM/kantemba360/backend/pkg/money"

	"github.com/google/uuid"
)

// Category groups products in the WhatsApp menu.
type Category struct {
	models.TenantBaseModel
	Name      string
	SortOrder int
	IsActive  bool `gorm:"default:true"`
}

// TableName sets the table for Category.
func (Category) TableName() string { return "categories" }

// Product is one thing a shop sells.
type Product struct {
	models.TenantBaseModel
	CategoryID  *uuid.UUID
	Name        string
	Description string
	PriceNgwee  int64
	TrackStock  bool `gorm:"default:true"`
	StockQty    int
	IsActive    bool `gorm:"default:true"`
	SortOrder   int
	UnspscCode  string `gorm:"column:unspsc_code"`
	TaxCategory string
}

// TableName sets the table for Product.
func (Product) TableName() string { return "products" }

// Variant is a size, colour or pack of a product.
type Variant struct {
	models.TenantBaseModel
	ProductID  uuid.UUID
	Name       string
	PriceNgwee *int64
	StockQty   int
	IsActive   bool `gorm:"default:true"`
	SortOrder  int
}

// TableName sets the table for Variant.
func (Variant) TableName() string { return "product_variants" }

// Image is a product photo.
type Image struct {
	models.TenantBaseModel
	ProductID  uuid.UUID
	URL        string `gorm:"column:url"`
	StorageKey string
	SortOrder  int
}

// TableName sets the table for Image.
func (Image) TableName() string { return "product_images" }

// CategoryRequest creates or changes a category.
type CategoryRequest struct {
	Name      string `json:"name"`
	SortOrder int    `json:"sort_order"`
	IsActive  *bool  `json:"is_active"`
}

// CategoryDTO is a category as the API returns it.
type CategoryDTO struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	SortOrder int       `json:"sort_order"`
	IsActive  bool      `json:"is_active"`
	Products  int64     `json:"products"`
}

// VariantInput is one variant in a product request. An id updates that
// variant; no id adds one. Variants left out of an update are removed.
type VariantInput struct {
	ID         *uuid.UUID `json:"id"`
	Name       string     `json:"name"`
	PriceNgwee *int64     `json:"price_ngwee"`
	StockQty   int        `json:"stock_qty"`
	IsActive   *bool      `json:"is_active"`
}

// ProductRequest creates or changes a product. Prices are in ngwee.
type ProductRequest struct {
	CategoryID  *uuid.UUID     `json:"category_id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	PriceNgwee  int64          `json:"price_ngwee"`
	TrackStock  *bool          `json:"track_stock"`
	StockQty    int            `json:"stock_qty"`
	IsActive    *bool          `json:"is_active"`
	SortOrder   int            `json:"sort_order"`
	UnspscCode  string         `json:"unspsc_code"`
	TaxCategory string         `json:"tax_category"`
	Variants    []VariantInput `json:"variants"`
}

// StockRequest sets stock for a product or one of its variants.
type StockRequest struct {
	VariantID *uuid.UUID `json:"variant_id"`
	StockQty  int        `json:"stock_qty"`
}

// ImageRequest adds a photo by its public link.
type ImageRequest struct {
	URL string `json:"url"`
}

// VariantDTO is a variant as the API returns it.
type VariantDTO struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	PriceNgwee int64     `json:"price_ngwee"` // effective price
	Override   bool      `json:"price_override"`
	StockQty   int       `json:"stock_qty"`
	IsActive   bool      `json:"is_active"`
}

// ImageDTO is a product photo.
type ImageDTO struct {
	ID  uuid.UUID `json:"id"`
	URL string    `json:"url"`
}

// ProductDTO is a product as the API returns it.
type ProductDTO struct {
	ID          uuid.UUID    `json:"id"`
	CategoryID  *uuid.UUID   `json:"category_id"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	PriceNgwee  int64        `json:"price_ngwee"`
	Price       string       `json:"price"` // formatted, e.g. K25.00
	TrackStock  bool         `json:"track_stock"`
	StockQty    int          `json:"stock_qty"` // product stock, or the sum of its variants
	IsActive    bool         `json:"is_active"`
	SortOrder   int          `json:"sort_order"`
	UnspscCode  string       `json:"unspsc_code"`
	TaxCategory string       `json:"tax_category"`
	Variants    []VariantDTO `json:"variants"`
	Images      []ImageDTO   `json:"images"`
}

// InStock reports whether at least one unit can be ordered.
func (p ProductDTO) InStock() bool { return !p.TrackStock || p.StockQty > 0 }

// Format shows an amount in kwacha.
func Format(ngwee int64) string { return money.Ngwee(ngwee).String() }
