package flows

import (
	"errors"
	"fmt"

	"github.com/ChisomoM/kantemba360/backend/modules/orders"
	"github.com/ChisomoM/kantemba360/backend/modules/payments"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"

	"github.com/google/uuid"
)

// ownOrder loads one of this customer's orders. Another customer's order
// reads as not found.
func (t *run) ownOrder(id string) (*orders.OrderDTO, bool, error) {
	oid, err := uuid.Parse(id)
	if err != nil {
		return nil, false, nil
	}
	o, err := t.f.orders.Load(t.tx, oid)
	if errors.Is(err, orders.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if o.CustomerID != t.customerID() {
		return nil, false, nil
	}
	return o, true, nil
}

// requestPayment sends a payment prompt to number and says so.
func (t *run) requestPayment(o *orders.OrderDTO, number string, placed bool) ([]channel.OutboundMessage, error) {
	req, created, err := t.f.payments.Request(t.ctx, t.tx, o.ID, number, false)
	switch {
	case errors.Is(err, payments.ErrBadNumber):
		if err := t.setState(state{Await: "momo:" + o.ID.String()}); err != nil {
			return nil, err
		}
		return one(payments.AskNumber("That doesn't look like a Zambian mobile number.")), nil
	case errors.Is(err, payments.ErrNotPayable):
		return one(buttons(fmt.Sprintf("Order #%d is %s, so there's nothing to pay now.", o.Number, StatusLabel(o.Status)),
			btn("o", "My orders"), btn("h", "Talk to us"))), nil
	case errors.Is(err, payments.ErrNoGateway):
		return one(buttons(fmt.Sprintf("Your order #%d is placed. %s will contact you about payment.", o.Number, t.shop.DisplayName),
			btn("o", "My orders"))), nil
	case err != nil:
		return nil, err
	}
	if !created {
		return one(payments.PromptWaiting(o.Number, req)), nil
	}
	return one(payments.PromptSent(o.Number, req, placed)), nil
}

// payWith takes a typed mobile money number for an order.
func (t *run) payWith(orderID, typed string) ([]channel.OutboundMessage, error) {
	o, ok, err := t.ownOrder(orderID)
	if err != nil {
		return nil, err
	}
	if err := t.setState(state{}); err != nil {
		return nil, err
	}
	if !ok {
		return t.menu("")
	}
	return t.requestPayment(o, typed, false)
}

func (t *run) retryPayment(orderID string) ([]channel.OutboundMessage, error) {
	o, ok, err := t.ownOrder(orderID)
	if err != nil || !ok {
		if err != nil {
			return nil, err
		}
		return t.menu("")
	}
	number, err := t.f.payments.DefaultNumber(t.tx, o.ID)
	if err != nil {
		return t.askNumber(orderID)
	}
	return t.requestPayment(o, number, false)
}

func (t *run) askNumber(orderID string) ([]channel.OutboundMessage, error) {
	o, ok, err := t.ownOrder(orderID)
	if err != nil || !ok {
		if err != nil {
			return nil, err
		}
		return t.menu("")
	}
	if err := t.setState(state{Await: "momo:" + o.ID.String()}); err != nil {
		return nil, err
	}
	return one(payments.AskNumber("")), nil
}

func (t *run) cancelUnpaid(orderID string) ([]channel.OutboundMessage, error) {
	o, ok, err := t.ownOrder(orderID)
	if err != nil || !ok {
		if err != nil {
			return nil, err
		}
		return t.menu("")
	}
	done, err := t.f.payments.CancelUnpaid(t.ctx, t.tx, o.ID, orders.ActorCustomer)
	switch {
	case errors.Is(err, payments.ErrPromptWaiting):
		return one(buttons(fmt.Sprintf("A payment request for order #%d is still on your phone. Decline it or let it time out, then you can cancel.", o.Number),
			btn("h", "Talk to us"))), nil
	case errors.Is(err, payments.ErrNotPayable):
		return one(buttons(fmt.Sprintf("Order #%d is %s, so I can't cancel it here.", o.Number, StatusLabel(o.Status)),
			btn("h", "Talk to us"))), nil
	case err != nil:
		return nil, err
	}
	return one(buttons(fmt.Sprintf("Order #%d is cancelled.", done.Number), btn("b", "Browse"), btn("o", "My orders"))), nil
}
