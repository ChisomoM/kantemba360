package payments

import (
	"fmt"

	"github.com/ChisomoM/kantemba360/backend/modules/catalog"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
)

// Reply ids the WhatsApp flow handles for payments (modules/flows).
const (
	ReplyRetry    = "pr" // pr:<order id>  send the prompt again
	ReplyNumber   = "pn" // pn:<order id>  pay with another number
	ReplyCancel   = "pc" // pc:<order id>  cancel the unpaid order
	ReplyTalkToUs = "h"
)

func button(id, title string) channel.Button { return channel.Button{ID: id, Title: title} }

// PromptSent tells the customer to look at their phone. placed says the
// order was just placed, so the message thanks them first.
func PromptSent(orderNumber int64, req *RequestDTO, placed bool) channel.OutboundMessage {
	amount, to := catalog.Format(req.AmountNgwee), DisplayNumber(req.MSISDN)
	text := fmt.Sprintf("I've sent a payment request for order #%d (%s) to %s.", orderNumber, amount, to)
	if placed {
		text = fmt.Sprintf("Thank you. Your order #%d is placed. Total %s.\n\nI've sent a payment request to %s.", orderNumber, amount, to)
	}
	text += " Please check your phone and enter your mobile money PIN to pay."
	return channel.OutboundMessage{Type: channel.TypeButtons, Text: text, Buttons: []channel.Button{
		button(ReplyNumber+":"+req.OrderID.String(), "Use another number"),
		button(ReplyTalkToUs, "Talk to us"),
	}}
}

// AskNumber asks which mobile money number should pay.
func AskNumber(lead string) channel.OutboundMessage {
	text := "Which mobile money number should pay? Type it, for example 0971234567."
	if lead != "" {
		text = lead + "\n\n" + text
	}
	return channel.OutboundMessage{Type: channel.TypeText, Text: text}
}

// Failed tells the customer a payment didn't go through and offers ways on.
func Failed(orderNumber int64, req *RequestDTO) channel.OutboundMessage {
	reason := req.FailureReason
	if reason == "" {
		reason = "the payment didn't go through"
	}
	text := fmt.Sprintf("Payment for order #%d (%s) didn't go through: %s.\n\nYour order is kept. You can try again, pay with another number, or cancel it.",
		orderNumber, catalog.Format(req.AmountNgwee), reason)
	id := req.OrderID.String()
	return channel.OutboundMessage{Type: channel.TypeButtons, Text: text, Buttons: []channel.Button{
		button(ReplyRetry+":"+id, "Try again"),
		button(ReplyNumber+":"+id, "Another number"),
		button(ReplyCancel+":"+id, "Cancel order"),
	}}
}

// PromptWaiting says a prompt for the order is already on the customer's phone.
func PromptWaiting(orderNumber int64, req *RequestDTO) channel.OutboundMessage {
	text := fmt.Sprintf("A payment request for order #%d (%s) is already waiting on %s. Please check your phone and enter your PIN.",
		orderNumber, catalog.Format(req.AmountNgwee), DisplayNumber(req.MSISDN))
	return channel.OutboundMessage{Type: channel.TypeButtons, Text: text, Buttons: []channel.Button{
		button(ReplyNumber+":"+req.OrderID.String(), "Use another number"),
		button(ReplyTalkToUs, "Talk to us"),
	}}
}
