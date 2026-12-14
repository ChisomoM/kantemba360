// Package sellerbot answers shop owners on the one KaNtemba360 admin number.
// An owner is recognised by the WhatsApp number on their account, the
// number they gave at signup.
//
// Phase 1 only recognises the owner and says which shops they run. The
// commands (add a product from a photo, stock, orders, open or close the
// shop, take over a chat) come in Phase 5.
package sellerbot

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/modules/channels"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
	"github.com/ChisomoM/kantemba360/backend/pkg/queue"

	"gorm.io/gorm"
)

// SendJob sends one message from the admin number.
type SendJob struct {
	To        string `json:"to"`
	Text      string `json:"text"`
	ReplyToID string `json:"reply_to_id,omitempty"`
}

// Kind names the job in the queue.
func (SendJob) Kind() string { return "sellerbot.send" }

// Owner is one shop an admin-number sender owns.
type Owner struct {
	TenantID  string
	FirstName string
	ShopName  string
	ShopSlug  string
}

// Service handles messages to the admin number.
type Service interface {
	// HandleInbound decides the reply to an owner's message and queues it
	// inside tx, so it is sent only if the event is saved as processed.
	HandleInbound(ctx context.Context, tx *gorm.DB, msg channel.InboundMessage) error
	// FindOwner lists the shops whose owner has this WhatsApp id.
	FindOwner(platformDB *gorm.DB, waID string) ([]Owner, error)
}

type service struct {
	app *global.App
}

// NewService creates the seller bot.
func NewService(app *global.App) Service {
	return &service{app: app}
}

func (s *service) FindOwner(platformDB *gorm.DB, waID string) ([]Owner, error) {
	phone := "+" + strings.TrimPrefix(waID, "+")
	var owners []Owner
	err := platformDB.Raw(`
		SELECT u.tenant_id, u.first_name, s.display_name AS shop_name, s.slug AS shop_slug
		FROM users u
		JOIN shops s ON s.tenant_id = u.tenant_id AND s.deleted_at IS NULL
		WHERE u.phone = ? AND u.role_slug = ? AND u.is_active AND u.deleted_at IS NULL
		ORDER BY s.created_at`, phone, db.RoleOwner).Scan(&owners).Error
	return owners, err
}

func (s *service) HandleInbound(ctx context.Context, tx *gorm.DB, msg channel.InboundMessage) error {
	owners, err := s.FindOwner(tx, msg.From)
	if err != nil {
		return fmt.Errorf("find owner: %w", err)
	}
	job := SendJob{To: msg.From, Text: s.reply(owners), ReplyToID: msg.ProviderMessageID}
	return s.app.Queue.EnqueueTx(ctx, tx, job, &queue.Options{MaxAttempts: 5})
}

func (s *service) reply(owners []Owner) string {
	if len(owners) == 0 {
		return "Hi. This is the KaNtemba360 line for shop owners, and I don't have a shop for this number yet.\n\n" +
			"To open a shop, sign up at " + s.app.Config.DashboardURL + "/signup with this WhatsApp number."
	}
	var shops []string
	for _, o := range owners {
		shops = append(shops, o.ShopName)
	}
	name := owners[0].FirstName
	if name == "" {
		name = "there"
	}
	return fmt.Sprintf("Hi %s. You run %s on KaNtemba360.\n\n"+
		"Managing your shop from this chat is coming soon. For now, use the dashboard at %s.",
		name, joinNames(shops), s.app.Config.DashboardURL)
}

func joinNames(names []string) string {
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
		_, err := adapter.Send(ctx, acct, channel.OutboundMessage{
			To: job.To, Type: channel.TypeText, Text: job.Text, ReplyToID: job.ReplyToID,
		})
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
// last message to the admin number; outside that a template is needed
// (Phase 5), and the send fails and is logged.
func NotifyOwners(ctx context.Context, app *global.App, tx *gorm.DB, tenantID, text string) error {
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
		job := SendJob{To: strings.TrimPrefix(p, "+"), Text: text}
		if err := app.Queue.EnqueueTx(ctx, tx, job, &queue.Options{MaxAttempts: 5}); err != nil {
			return err
		}
	}
	return nil
}
