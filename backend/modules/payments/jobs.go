package payments

import (
	"context"
	"errors"
	"time"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/modules/conversations"
	"github.com/ChisomoM/kantemba360/backend/modules/orders"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
	"github.com/ChisomoM/kantemba360/backend/pkg/queue"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// What a NoticeJob tells the customer.
const (
	NoticePromptSent = "prompt_sent"
	NoticeFailed     = "failed"
)

// NoticeJob sends the customer a payment message in WhatsApp.
type NoticeJob struct {
	TenantID  string `json:"tenant_id"`
	RequestID string `json:"request_id"`
	What      string `json:"what"`
}

// Kind names the job in the queue.
func (NoticeJob) Kind() string { return "payments.notice" }

// RegisterWorkers runs the payment jobs.
func RegisterWorkers(r *queue.Registry, app *global.App, platformDB *gorm.DB, svc Service, ord orders.Service, conv conversations.Service) {
	parse := func(tenantID, requestID string) (*gorm.DB, uuid.UUID, bool) {
		id, err := uuid.Parse(requestID)
		if err != nil || tenantID == "" {
			return nil, uuid.Nil, false
		}
		return db.ForTenant(platformDB, tenantID), id, true
	}

	queue.Handle(r, func(ctx context.Context, job SendJob) error {
		scoped, id, ok := parse(job.TenantID, job.RequestID)
		if !ok {
			return nil
		}
		err := svc.Send(ctx, scoped, id, queue.LastAttempt(ctx))
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	})

	queue.Handle(r, func(ctx context.Context, job CheckJob) error {
		scoped, id, ok := parse(job.TenantID, job.RequestID)
		if !ok {
			return nil
		}
		again, err := svc.Check(ctx, scoped, id)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil || !again {
			return err
		}
		next := app.Config.PaymentPollEvery
		if next <= 0 {
			next = 10 * time.Second
		}
		return app.Queue.Enqueue(ctx, job, &queue.Options{Delay: next, MaxAttempts: 5})
	})

	queue.Handle(r, func(ctx context.Context, job NoticeJob) error {
		scoped, id, ok := parse(job.TenantID, job.RequestID)
		if !ok {
			return nil
		}
		var p PaymentRequest
		if err := scoped.First(&p, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		o, err := ord.Load(scoped, p.OrderID)
		if err != nil {
			if errors.Is(err, orders.ErrNotFound) {
				return nil
			}
			return err
		}
		if o.ConversationID == nil {
			return nil
		}
		var msg channel.OutboundMessage
		switch job.What {
		case NoticePromptSent:
			if p.Status != StatusPending {
				return nil
			}
			msg = PromptSent(o.Number, toDTO(&p), false)
		case NoticeFailed:
			if o.Status != orders.StatusPaymentFailed {
				return nil // paid or retried since
			}
			msg = Failed(o.Number, toDTO(&p))
		default:
			return nil
		}
		_, err = conv.Queue(ctx, scoped, *o.ConversationID, msg, nil)
		if errors.Is(err, conversations.ErrWindowClosed) {
			app.Logger.Infow("payment message not sent: 24-hour window closed", "order", o.ID, "what", job.What)
			return nil
		}
		return err
	})
}
