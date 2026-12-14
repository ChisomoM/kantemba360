package conversations

import (
	"context"

	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
)

// Responder decides the bot's reply to a customer's message in a
// conversation that is in bot mode. Phase 2 replaces the echo with the
// button-driven ordering flow and Phase 4 with the AI agent.
type Responder interface {
	Respond(ctx context.Context, conv Conversation, customer Customer, in channel.InboundMessage) ([]channel.OutboundMessage, error)
}

// EchoResponder proves the loop: it repeats text back to the customer.
type EchoResponder struct{}

// Respond implements Responder.
func (EchoResponder) Respond(_ context.Context, _ Conversation, _ Customer, in channel.InboundMessage) ([]channel.OutboundMessage, error) {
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
