package shops

import (
	"encoding/json"
	"time"

	"github.com/ChisomoM/kantemba360/backend/models"
	"github.com/ChisomoM/kantemba360/backend/modules/auth"

	"github.com/google/uuid"
)

// Shop is one store on KaNtemba360. Each shop is exactly one tenant.
type Shop struct {
	models.TenantBaseModel
	DisplayName     string
	Slug            string
	Currency        string `gorm:"default:ZMW"`
	ContactPhone    string
	Description     string
	Hours           string `gorm:"type:jsonb;default:'{}'"`
	DeliveryOptions string `gorm:"type:jsonb;default:'{\"pickup\": true, \"delivery\": false}'"`
	TPIN            string `gorm:"column:tpin"`
	BranchCode      string
	Status          string `gorm:"default:active"`
	// AcceptingOrders is false while the owner has closed the shop for a
	// while; customers can browse but not check out.
	AcceptingOrders bool `gorm:"default:true"`
}

// TableName sets the table for Shop.
func (Shop) TableName() string { return "shops" }

// Shop statuses.
const (
	StatusActive    = "active"
	StatusSuspended = "suspended"
	StatusClosed    = "closed"
)

// SignupRequest creates a shop and its owner in one call.
type SignupRequest struct {
	ShopName   string `json:"shop_name"`
	Slug       string `json:"slug"` // optional; made from shop_name when empty
	FirstName  string `json:"first_name"`
	LastName   string `json:"last_name"`
	Email      string `json:"email"`
	Phone      string `json:"phone"` // owner's WhatsApp number, e.g. 0971234567 or +260971234567
	Password   string `json:"password"`
	TPIN       string `json:"tpin"`        // optional ZRA TPIN (10 digits)
	BranchCode string `json:"branch_code"` // optional ZRA branch code
}

// SignupResponse is the new shop plus a signed-in session for the owner.
type SignupResponse struct {
	Shop    ShopDTO             `json:"shop"`
	Session *auth.LoginResponse `json:"session"`
}

// UpdateRequest changes the shop profile. Omitted fields stay as they are.
type UpdateRequest struct {
	DisplayName     *string          `json:"display_name"`
	ContactPhone    *string          `json:"contact_phone"`
	Description     *string          `json:"description"`
	Hours           *json.RawMessage `json:"hours"`
	DeliveryOptions *json.RawMessage `json:"delivery_options"`
	TPIN            *string          `json:"tpin"`
	BranchCode      *string          `json:"branch_code"`
	AcceptingOrders *bool            `json:"accepting_orders"`
}

// ShopDTO is what the API returns for a shop.
type ShopDTO struct {
	ID              uuid.UUID       `json:"id"`
	TenantID        string          `json:"tenant_id"`
	DisplayName     string          `json:"display_name"`
	Slug            string          `json:"slug"`
	Currency        string          `json:"currency"`
	ContactPhone    string          `json:"contact_phone"`
	Description     string          `json:"description"`
	Hours           json.RawMessage `json:"hours"`
	DeliveryOptions json.RawMessage `json:"delivery_options"`
	TPIN            string          `json:"tpin"`
	BranchCode      string          `json:"branch_code"`
	Status          string          `json:"status"`
	AcceptingOrders bool            `json:"accepting_orders"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

func toDTO(s Shop) ShopDTO {
	return ShopDTO{
		ID:              s.ID,
		TenantID:        s.TenantID,
		DisplayName:     s.DisplayName,
		Slug:            s.Slug,
		Currency:        s.Currency,
		ContactPhone:    s.ContactPhone,
		Description:     s.Description,
		Hours:           jsonOr(s.Hours, "{}"),
		DeliveryOptions: jsonOr(s.DeliveryOptions, "{}"),
		TPIN:            s.TPIN,
		BranchCode:      s.BranchCode,
		Status:          s.Status,
		AcceptingOrders: s.AcceptingOrders,
		CreatedAt:       s.CreatedAt,
		UpdatedAt:       s.UpdatedAt,
	}
}

func jsonOr(v, fallback string) json.RawMessage {
	if v == "" {
		return json.RawMessage(fallback)
	}
	return json.RawMessage(v)
}
