// Package channels stores each shop's messaging accounts (its WhatsApp
// business number) and finds the shop a webhook belongs to.
package channels

import (
	"time"

	"github.com/ChisomoM/kantemba360/backend/models"

	"github.com/google/uuid"
)

// Account is one shop's business number on a messaging app.
type Account struct {
	models.TenantBaseModel
	Provider      string
	PhoneNumberID string
	WabaID        string `gorm:"column:waba_id"`
	DisplayNumber string
	VerifiedName  string
	TokenEnc      string `gorm:"column:token_enc"`
	Status        string `gorm:"default:active"`
}

// TableName sets the table for Account.
func (Account) TableName() string { return "channel_accounts" }

// Account statuses.
const (
	StatusActive   = "active"
	StatusDisabled = "disabled"
)

// ConnectRequest connects a WhatsApp number. Until Embedded Signup (Phase 7)
// the ids and token are copied from the Meta app's WhatsApp > API Setup page.
type ConnectRequest struct {
	PhoneNumberID string `json:"phone_number_id"`
	WabaID        string `json:"waba_id"`
	AccessToken   string `json:"access_token"`
}

// AccountDTO is what the API returns. The token never leaves the server.
type AccountDTO struct {
	ID            uuid.UUID `json:"id"`
	Provider      string    `json:"provider"`
	PhoneNumberID string    `json:"phone_number_id"`
	WabaID        string    `json:"waba_id"`
	DisplayNumber string    `json:"display_number"`
	VerifiedName  string    `json:"verified_name"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
}

func toDTO(a Account) AccountDTO {
	return AccountDTO{
		ID:            a.ID,
		Provider:      a.Provider,
		PhoneNumberID: a.PhoneNumberID,
		WabaID:        a.WabaID,
		DisplayNumber: a.DisplayNumber,
		VerifiedName:  a.VerifiedName,
		Status:        a.Status,
		CreatedAt:     a.CreatedAt,
	}
}
