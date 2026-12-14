// Package conversations keeps each shop's customers, their conversations and
// every message in and out. It processes stored webhook events in the
// worker, applies WhatsApp's 24-hour window and decides who answers: the bot
// or a person at the shop.
package conversations

import (
	"encoding/json"
	"time"

	"github.com/ChisomoM/kantemba360/backend/models"

	"github.com/google/uuid"
)

// Customer is someone who has messaged a shop.
type Customer struct {
	models.TenantBaseModel
	WaID           string `gorm:"column:wa_id"`
	Name           string
	Language       string
	DefaultAddress string
	BuyerTPIN      string `gorm:"column:buyer_tpin"`
}

// TableName sets the table for Customer.
func (Customer) TableName() string { return "customers" }

// Conversation is one customer's thread with one shop number.
type Conversation struct {
	models.TenantBaseModel
	CustomerID       uuid.UUID  `gorm:"type:uuid"`
	ChannelAccountID uuid.UUID  `gorm:"type:uuid"`
	Mode             string     `gorm:"default:bot"`
	AssignedUserID   *uuid.UUID `gorm:"type:uuid"`
	WindowExpiresAt  *time.Time
	LastMessageAt    *time.Time
	State            string `gorm:"type:jsonb;default:'{}'"`
}

// TableName sets the table for Conversation.
func (Conversation) TableName() string { return "conversations" }

// Conversation modes.
const (
	ModeBot   = "bot"   // the bot answers
	ModeHuman = "human" // someone at the shop answers; the bot stays quiet
)

// Message is one message in or out.
type Message struct {
	models.TenantBaseModel
	ConversationID    uuid.UUID `gorm:"type:uuid"`
	Direction         string
	Type              string
	Body              string
	Payload           string `gorm:"type:jsonb;default:'{}'"`
	MediaID           string
	ProviderMessageID *string
	Status            string
	Error             string
	SentByUserID      *uuid.UUID `gorm:"type:uuid"`
	SentAt            time.Time
}

// TableName sets the table for Message.
func (Message) TableName() string { return "messages" }

// Message directions.
const (
	DirectionIn  = "in"
	DirectionOut = "out"
)

// Window is how long after a customer's last message a shop may send
// free-form messages. After it, only approved templates may be sent.
const Window = 24 * time.Hour

// WindowOpen reports whether free-form messages may be sent now.
func (c Conversation) WindowOpen(now time.Time) bool {
	return c.WindowExpiresAt != nil && now.Before(*c.WindowExpiresAt)
}

// ConversationDTO is a conversation in the inbox list.
type ConversationDTO struct {
	ID              uuid.UUID  `json:"id"`
	Mode            string     `json:"mode"`
	CustomerID      uuid.UUID  `json:"customer_id"`
	CustomerName    string     `json:"customer_name"`
	CustomerWaID    string     `json:"customer_wa_id"`
	WindowOpen      bool       `json:"window_open"`
	WindowExpiresAt *time.Time `json:"window_expires_at"`
	LastMessageAt   *time.Time `json:"last_message_at"`
	LastMessage     string     `json:"last_message"`
	LastDirection   string     `json:"last_direction"`
}

// MessageDTO is a message as the API returns it.
type MessageDTO struct {
	ID           uuid.UUID       `json:"id"`
	Direction    string          `json:"direction"`
	Type         string          `json:"type"`
	Body         string          `json:"body"`
	Payload      json.RawMessage `json:"payload"`
	Status       string          `json:"status"`
	Error        string          `json:"error,omitempty"`
	SentByUserID *uuid.UUID      `json:"sent_by_user_id,omitempty"`
	SentAt       time.Time       `json:"sent_at"`
}

func toMessageDTO(m Message) MessageDTO {
	payload := json.RawMessage(m.Payload)
	if len(payload) == 0 {
		payload = json.RawMessage("{}")
	}
	return MessageDTO{
		ID: m.ID, Direction: m.Direction, Type: m.Type, Body: m.Body, Payload: payload,
		Status: m.Status, Error: m.Error, SentByUserID: m.SentByUserID, SentAt: m.SentAt,
	}
}

// ReplyRequest is a staff member's reply from the dashboard.
type ReplyRequest struct {
	Text string `json:"text"`
}

// ModeRequest switches a conversation between bot and human.
type ModeRequest struct {
	Mode string `json:"mode"`
}
