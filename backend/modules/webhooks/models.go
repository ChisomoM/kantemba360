// Package webhooks receives messaging webhooks (Meta's WhatsApp calls now):
// it checks the signature, stores each item once in inbound_events and
// queues a job for the worker. It answers fast and does no other work, so
// Meta never times out and retries.
package webhooks

import (
	"time"

	"github.com/google/uuid"
)

// InboundEvent is one webhook item: a customer message or a delivery
// receipt. It has no tenant: the worker finds the shop afterwards.
type InboundEvent struct {
	ID                uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	ReceivedAt        time.Time `gorm:"default:now()"`
	ProcessedAt       *time.Time
	Provider          string
	Kind              string
	ChannelRef        string
	ProviderMessageID string
	DedupeKey         string
	Payload           string `gorm:"type:jsonb"`
	Status            string `gorm:"default:pending"`
	Error             string
}

// TableName sets the table for InboundEvent.
func (InboundEvent) TableName() string { return "inbound_events" }

// Event kinds and statuses.
const (
	KindMessage  = "message"
	KindStatus   = "status"
	KindTemplate = "template" // a template review result

	EventPending   = "pending"
	EventProcessed = "processed"
	EventIgnored   = "ignored"
	EventFailed    = "failed"
)

// InboundEventJob asks the worker to process one stored event. The
// conversations module handles it.
type InboundEventJob struct {
	EventID string `json:"event_id"`
}

// Kind names the job in the queue.
func (InboundEventJob) Kind() string { return "webhooks.inbound_event" }
