// Package sellerbot answers shop owners on the one KaNtemba360 admin number.
// An owner is recognised by the WhatsApp number on their account, the
// number they gave at signup.
//
// This package holds what other modules need to reach owners (the send job
// and NotifyOwners); the commands owners use live in modules/sellerdesk,
// which builds on the catalogue, orders and conversations.
package sellerbot

import (
	"context"
	"errors"
	"strings"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/modules/channels"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
	"github.com/ChisomoM/kantemba360/backend/pkg/queue"

	"gorm.io/gorm"
)

// SendJob sends one message from the admin number. Message, when set, is
// sent as it is (buttons, lists); otherwise Text is sent as plain text.
type SendJob struct {
	To        string                   `json:"to"`
	Text      string                   `json:"text,omitempty"`
	Message   *channel.OutboundMessage `json:"message,omitempty"`
	ReplyToID string                   `json:"reply_to_id,omitempty"`
}

// Kind names the job in the queue.
func (SendJob) Kind() string { return "sellerbot.send" }

// Owner is one shop an admin-number sender owns.
type Owner struct {
	TenantID  string
	UserID    string
	FirstName string
	ShopName  string
	ShopSlug  string
}

// Waiting is a customer's message in a chat that a person at the shop
// handles, or a customer who has just asked for a person.
type Waiting struct {
	ConversationID string
	CustomerName   string
	CustomerWaID   string
	Text           string
	JustAsked      bool // the customer asked for a person in this message
}

// Service handles messages to the admin number (modules/sellerdesk).
type Service interface {
	// HandleInbound decides the reply to an owner's message and queues it
	// inside tx, so it is sent only if the event is saved as processed.
	HandleInbound(ctx context.Context, tx *gorm.DB, msg channel.InboundMessage) error
	// CustomerWaiting tells the shop's owners, inside the tenant-scoped tx,
	// that a customer is waiting for a person.
	CustomerWaiting(ctx context.Context, scoped *gorm.DB, w Waiting) error
}

// FindOwners lists the shops whose owner has this WhatsApp id.
func FindOwners(platformDB *gorm.DB, waID string) ([]Owner, error) {
	phone := "+" + strings.TrimPrefix(waID, "+")
	var owners []Owner
	err := platformDB.Raw(`
		SELECT u.tenant_id, u.id AS user_id, u.first_name, s.display_name AS shop_name, s.slug AS shop_slug
		FROM users u
		JOIN shops s ON s.tenant_id = u.tenant_id AND s.deleted_at IS NULL
		WHERE u.phone = ? AND u.role_slug = ? AND u.is_active AND u.deleted_at IS NULL
		ORDER BY s.created_at`, phone, db.RoleOwner).Scan(&owners).Error
	return owners, err
}

// ActionID names a seller desk button or list row for one shop, so a tap
// on an old message acts on the shop it was about. action is the desk's
// own code, like "sv:<order id>".
func ActionID(tenantID, action string) string { return "@" + tenantID + ":" + action }

// OrderButtons are the buttons on an owner's order message: view the order,
// and the next steps the order can take from where it is.
func OrderButtons(tenantID, orderID string, nextSteps ...channel.Button) []channel.Button {
	bs := make([]channel.Button, 0, 3)
	for _, b := range nextSteps {
		if len(bs) == 2 {
			break
		}
		bs = append(bs, channel.Button{ID: ActionID(tenantID, "sx:"+orderID+":"+b.ID), Title: b.Title})
	}
	return append(bs, channel.Button{ID: ActionID(tenantID, "sv:"+orderID), Title: "View order"})
}

// JoinNames writes "A, B and C".
func JoinNames(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// RegisterWorkers adds the admin-number send job to the worker.
func RegisterWorkers(r *queue.Registry, app *global.App) {
	queue.Handle(r, func(ctx context.Context, job SendJob) error {
		acct, ok := channels.AdminAccount(app)
		if !ok {
			app.Logger.Warnw("seller bot reply dropped: admin number not configured", "to", job.To)
			return nil
		}
		adapter, ok := app.Channels.Get(acct.Provider)
		if !ok {
			return errors.New("no WhatsApp adapter")
		}
		msg := channel.OutboundMessage{Type: channel.TypeText, Text: job.Text}
		if job.Message != nil {
			msg = *job.Message
		}
		msg.To, msg.ReplyToID = job.To, job.ReplyToID
		_, err := adapter.Send(ctx, acct, msg)
		if err != nil && channel.IsRetryable(err) && !queue.LastAttempt(ctx) {
			return err
		}
		if err != nil {
			app.Logger.Errorw("seller bot reply failed", "to", job.To, "error", err)
		}
		return nil
	})
}

// NotifyOwners queues a message from the admin number to every owner of a
// shop, inside tx. It does nothing when the admin number isn't configured.
//
// Meta only lets a business send free text within 24 hours of the owner's
// last message to the admin number; outside that a template is needed, and
// the send fails and is logged.
func NotifyOwners(ctx context.Context, app *global.App, tx *gorm.DB, tenantID, text string) error {
	return NotifyOwnersMessage(ctx, app, tx, tenantID, channel.OutboundMessage{Type: channel.TypeText, Text: text})
}

// NotifyOwnersMessage is NotifyOwners for a message with buttons or a list.
func NotifyOwnersMessage(ctx context.Context, app *global.App, tx *gorm.DB, tenantID string, msg channel.OutboundMessage) error {
	if _, ok := channels.AdminAccount(app); !ok {
		return nil
	}
	var phones []string
	if err := tx.Raw(`
		SELECT phone FROM users
		WHERE tenant_id = ? AND role_slug = ? AND is_active AND deleted_at IS NULL AND phone <> ''`,
		tenantID, db.RoleOwner).Scan(&phones).Error; err != nil {
		return err
	}
	for _, p := range phones {
		job := SendJob{To: strings.TrimPrefix(p, "+")}
		if msg.Type == channel.TypeText && msg.Image == nil {
			job.Text = msg.Text
		} else {
			m := msg
			job.Message = &m
		}
		if err := app.Queue.EnqueueTx(ctx, tx, job, &queue.Options{MaxAttempts: 5}); err != nil {
			return err
		}
	}
	return nil
}
