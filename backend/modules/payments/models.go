package payments

import (
	"time"

	"github.com/ChisomoM/kantemba360/backend/models"

	"github.com/google/uuid"
)

// PaymentRequest is one payment prompt sent to a customer's phone.
type PaymentRequest struct {
	models.TenantBaseModel
	OrderID       uuid.UUID
	Provider      string
	Reference     string
	ProviderRef   string
	MSISDN        string `gorm:"column:msisdn"`
	AmountNgwee   int64
	Currency      string
	Status        string
	FailureReason string
	SentAt        *time.Time
	ExpiresAt     time.Time
	CompletedAt   *time.Time
}

// TableName sets the table for PaymentRequest.
func (PaymentRequest) TableName() string { return "payment_requests" }

// PaymentCallback is a callback as the gateway sent it (platform level).
type PaymentCallback struct {
	ID               uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	ReceivedAt       time.Time `gorm:"default:now()"`
	Provider         string
	SignatureOK      bool `gorm:"column:signature_ok"`
	Reference        string
	PaymentRequestID *uuid.UUID
	Body             string
	Outcome          string
}

// TableName sets the table for PaymentCallback.
func (PaymentCallback) TableName() string { return "payment_callbacks" }

// RequestDTO is a payment request as the API returns it.
type RequestDTO struct {
	ID            uuid.UUID  `json:"id"`
	OrderID       uuid.UUID  `json:"order_id"`
	Provider      string     `json:"provider"`
	Reference     string     `json:"reference"`
	MSISDN        string     `json:"msisdn"`
	AmountNgwee   int64      `json:"amount_ngwee"`
	Status        string     `json:"status"`
	FailureReason string     `json:"failure_reason"`
	CreatedAt     time.Time  `json:"created_at"`
	ExpiresAt     time.Time  `json:"expires_at"`
	CompletedAt   *time.Time `json:"completed_at"`
}

func toDTO(p *PaymentRequest) *RequestDTO {
	return &RequestDTO{
		ID: p.ID, OrderID: p.OrderID, Provider: p.Provider, Reference: p.Reference, MSISDN: p.MSISDN,
		AmountNgwee: p.AmountNgwee, Status: p.Status, FailureReason: p.FailureReason,
		CreatedAt: p.CreatedAt, ExpiresAt: p.ExpiresAt, CompletedAt: p.CompletedAt,
	}
}

// StartRequest asks for a payment prompt from the dashboard.
type StartRequest struct {
	MSISDN string `json:"msisdn"` // empty uses the number of the last prompt, or the customer's WhatsApp number
}

// Jobs.

// SendJob hands a new request to the gateway.
type SendJob struct {
	TenantID  string `json:"tenant_id"`
	RequestID string `json:"request_id"`
}

// Kind names the job in the queue.
func (SendJob) Kind() string { return "payments.send" }

// CheckJob asks the gateway about a pending request, and expires it when
// the customer hasn't answered in time.
type CheckJob struct {
	TenantID  string `json:"tenant_id"`
	RequestID string `json:"request_id"`
}

// Kind names the job in the queue.
func (CheckJob) Kind() string { return "payments.check" }
