package conversations

import (
	"context"

	"github.com/ChisomoM/kantemba360/backend/pkg/channel"

	"gorm.io/gorm"
)

// Turn is one customer message the bot answers.
type Turn struct {
	Conversation Conversation
	Customer     Customer
	In           channel.InboundMessage
}

// Responder decides the bot's reply to a customer's message in a
// conversation that is in bot mode. tx is the tenant-scoped transaction the
// message is stored in, so whatever the responder changes (a cart, the
// conversation's state) commits with it. Phase 2 answers with the
// button-driven ordering flow and Phase 4 with the AI agent.
type Responder interface {
	Respond(ctx context.Context, tx *gorm.DB, turn Turn) ([]channel.OutboundMessage, error)
}

// EchoResponder proves the loop: it repeats text back to the customer.
type EchoResponder struct{}

// Respond implements Responder.
func (EchoResponder) Respond(_ context.Context, _ *gorm.DB, turn Turn) ([]channel.OutboundMessage, error) {
	in := turn.In
	var text string
	switch in.Type {
	case channel.TypeText, channel.TypeReply:
		text = "You said: " + in.Text
	case channel.TypeReaction:
		return nil, nil // no reply to a reaction
	default:
		text = "Thanks, I got your " + in.Type + ". For now I can only read text messages."
	}
	if r := []rune(text); len(r) > channel.MaxTextLength {
		text = string(r[:channel.MaxTextLength])
	}
	return []channel.OutboundMessage{{Type: channel.TypeText, Text: text, ReplyToID: in.ProviderMessageID}}, nil
}

// SetState saves the bot's notes for a conversation (JSON).
func SetState(tx *gorm.DB, conversationID any, state string) error {
	if state == "" {
		state = "{}"
	}
	return tx.Model(&Conversation{}).Where("id = ?", conversationID).Update("state", state).Error
}

// HandToHuman switches a conversation to a person at the shop.
func HandToHuman(tx *gorm.DB, conversationID any) error {
	return tx.Model(&Conversation{}).Where("id = ?", conversationID).Update("mode", ModeHuman).Error
}
