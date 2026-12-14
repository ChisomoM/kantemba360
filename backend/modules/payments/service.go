// Package payments asks customers to pay for orders with mobile money: it
// sends a payment prompt to their phone through the gateway, follows it
// until the customer approves, declines or ignores it, and marks the order
// paid exactly once.
package payments

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/modules/catalog"
	"github.com/ChisomoM/kantemba360/backend/modules/orders"
	"github.com/ChisomoM/kantemba360/backend/modules/sellerbot"
	"github.com/ChisomoM/kantemba360/backend/modules/shops"
	"github.com/ChisomoM/kantemba360/backend/modules/templates"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
	"github.com/ChisomoM/kantemba360/backend/pkg/payments"
	"github.com/ChisomoM/kantemba360/backend/pkg/queue"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Request statuses (payment_requests.status).
const (
	StatusPending   = string(payments.StatusPending)
	StatusSucceeded = string(payments.StatusSucceeded)
	StatusFailed    = string(payments.StatusFailed)
	StatusExpired   = string(payments.StatusExpired)
)

// Errors callers can show.
var (
	ErrNotFound        = errors.New("payment not found")
	ErrOrderNotFound   = errors.New("order not found")
	ErrNotPayable      = errors.New("this order can't be paid now")
	ErrBadNumber       = errors.New("enter a Zambian mobile money number, for example 0971234567")
	ErrNoGateway       = errors.New("payments are not set up")
	ErrUnknownProvider = errors.New("unknown payment provider")
	ErrPromptWaiting   = errors.New("a payment prompt is still waiting on the customer's phone")
)

// Service manages payment requests. Calls take a tenant-scoped session
// unless they say otherwise.
type Service interface {
	// Request sends a payment prompt for an order. An order with a prompt
	// already waiting gets that one back with created=false. notify also
	// tells the customer in WhatsApp (for prompts started from the
	// dashboard; the WhatsApp flow writes its own reply).
	Request(ctx context.Context, db *gorm.DB, orderID uuid.UUID, msisdn string, notify bool) (req *RequestDTO, created bool, err error)
	// DefaultNumber is the number to charge when none is given: the last
	// one used for the order, else the customer's WhatsApp number.
	DefaultNumber(db *gorm.DB, orderID uuid.UUID) (string, error)
	// Latest is the newest request for an order, or nil.
	Latest(db *gorm.DB, orderID uuid.UUID) (*RequestDTO, error)
	ForOrder(db *gorm.DB, orderID uuid.UUID) ([]RequestDTO, error)
	// CancelUnpaid cancels an order the customer hasn't paid for.
	CancelUnpaid(ctx context.Context, db *gorm.DB, orderID uuid.UUID, actor string) (*orders.OrderDTO, error)

	// Send hands a request to the gateway (worker).
	Send(ctx context.Context, db *gorm.DB, requestID uuid.UUID, lastAttempt bool) error
	// Check asks the gateway about a request and expires it when its time
	// is up (worker). again says to check once more later.
	Check(ctx context.Context, db *gorm.DB, requestID uuid.UUID) (again bool, err error)
	// HandleCallback reads a gateway callback (platform session).
	HandleCallback(ctx context.Context, platformDB *gorm.DB, provider string, header http.Header, body []byte) error
	// Complete records a final result once; later results change nothing.
	Complete(ctx context.Context, db *gorm.DB, requestID uuid.UUID, res payments.Result) (changed bool, err error)
}

type service struct {
	app    *global.App
	orders orders.Service
	now    func() time.Time
}

// NewService creates the payments service.
func NewService(app *global.App, ord orders.Service) Service {
	return &service{app: app, orders: ord, now: time.Now}
}

// NormalizeMSISDN turns a Zambian mobile number into digits with the
// country code, e.g. "0971 234 567" -> "260971234567".
func NormalizeMSISDN(in string) (string, error) {
	n, err := shops.NormalizeZambianMobile(in)
	if err != nil {
		return "", ErrBadNumber
	}
	return strings.TrimPrefix(n, "+"), nil
}

// DisplayNumber shows a number as people write it, e.g. "+260 97 123 4567".
func DisplayNumber(msisdn string) string {
	if len(msisdn) == 12 && strings.HasPrefix(msisdn, "260") {
		return "+260 " + msisdn[3:5] + " " + msisdn[5:8] + " " + msisdn[8:]
	}
	return "+" + msisdn
}

func newReference() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "KT" + strings.ToUpper(hex.EncodeToString(b))
}

func (s *service) timeout() time.Duration {
	if d := s.app.Config.PaymentTimeout; d > 0 {
		return d
	}
	return 3 * time.Minute
}

func (s *service) pollEvery() time.Duration {
	if d := s.app.Config.PaymentPollEvery; d > 0 {
		return d
	}
	return 10 * time.Second
}

func lockOrder(tx *gorm.DB, id uuid.UUID) (*orders.Order, error) {
	var o orders.Order
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&o, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrOrderNotFound
	}
	return &o, err
}

func payable(status string) bool {
	return status == orders.StatusAwaitingPayment || status == orders.StatusPaymentFailed
}

func (s *service) Request(ctx context.Context, scoped *gorm.DB, orderID uuid.UUID, msisdn string, notify bool) (*RequestDTO, bool, error) {
	if s.app.Payments == nil {
		return nil, false, ErrNoGateway
	}
	num, err := NormalizeMSISDN(msisdn)
	if err != nil {
		return nil, false, err
	}
	var (
		out     *RequestDTO
		created bool
	)
	tenantID := db.TenantOf(scoped)
	err = scoped.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		o, err := lockOrder(tx, orderID)
		if err != nil {
			return err
		}
		if !payable(o.Status) {
			return ErrNotPayable
		}
		var waiting PaymentRequest
		err = tx.Where("order_id = ? AND status = ?", o.ID, StatusPending).First(&waiting).Error
		if err == nil {
			out = toDTO(&waiting)
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if o.Status == orders.StatusPaymentFailed {
			if _, err := s.orders.Move(ctx, tx, o.ID, orders.StatusAwaitingPayment, orders.ActorPayment, ""); err != nil {
				return err
			}
		}
		p := PaymentRequest{
			OrderID: o.ID, Provider: s.app.Payments.Name(), Reference: newReference(), MSISDN: num,
			AmountNgwee: o.TotalNgwee, Currency: o.Currency, Status: StatusPending, ExpiresAt: s.now().Add(s.timeout()),
		}
		if err := tx.Create(&p).Error; err != nil {
			return err
		}
		if err := s.app.Queue.EnqueueTx(ctx, tx, SendJob{TenantID: tenantID, RequestID: p.ID.String()}, &queue.Options{MaxAttempts: 5}); err != nil {
			return err
		}
		if err := s.app.Queue.EnqueueTx(ctx, tx, CheckJob{TenantID: tenantID, RequestID: p.ID.String()}, &queue.Options{Delay: s.pollEvery(), MaxAttempts: 5}); err != nil {
			return err
		}
		if notify && o.ConversationID != nil {
			if err := s.app.Queue.EnqueueTx(ctx, tx, NoticeJob{TenantID: tenantID, RequestID: p.ID.String(), What: NoticePromptSent}, &queue.Options{MaxAttempts: 5}); err != nil {
				return err
			}
		}
		out, created = toDTO(&p), true
		return nil
	})
	return out, created, err
}

func (s *service) DefaultNumber(scoped *gorm.DB, orderID uuid.UUID) (string, error) {
	last, err := s.Latest(scoped, orderID)
	if err != nil {
		return "", err
	}
	if last != nil {
		return last.MSISDN, nil
	}
	var waID string
	if err := scoped.Raw(`
		SELECT c.wa_id FROM orders o JOIN customers c ON c.id = o.customer_id
		WHERE o.id = ? AND o.tenant_id = ?`, orderID, db.TenantOf(scoped)).Scan(&waID).Error; err != nil {
		return "", err
	}
	if waID == "" {
		return "", ErrOrderNotFound
	}
	return NormalizeMSISDN(waID)
}

func (s *service) Latest(scoped *gorm.DB, orderID uuid.UUID) (*RequestDTO, error) {
	var p PaymentRequest
	err := scoped.Where("order_id = ?", orderID).Order("created_at DESC").First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return toDTO(&p), nil
}

func (s *service) ForOrder(scoped *gorm.DB, orderID uuid.UUID) ([]RequestDTO, error) {
	var list []PaymentRequest
	if err := scoped.Where("order_id = ?", orderID).Order("created_at DESC").Find(&list).Error; err != nil {
		return nil, err
	}
	out := make([]RequestDTO, 0, len(list))
	for i := range list {
		out = append(out, *toDTO(&list[i]))
	}
	return out, nil
}

func (s *service) CancelUnpaid(ctx context.Context, scoped *gorm.DB, orderID uuid.UUID, actor string) (*orders.OrderDTO, error) {
	var out *orders.OrderDTO
	err := scoped.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		o, err := lockOrder(tx, orderID)
		if err != nil {
			return err
		}
		if o.Status == orders.StatusCancelled {
			out, err = s.orders.Load(tx, o.ID)
			return err
		}
		if !payable(o.Status) {
			return ErrNotPayable
		}
		var n int64
		if err := tx.Model(&PaymentRequest{}).Where("order_id = ? AND status = ?", o.ID, StatusPending).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return ErrPromptWaiting
		}
		if out, err = s.orders.Move(ctx, tx, o.ID, orders.StatusCancelled, actor, ""); err != nil {
			return err
		}
		return sellerbot.NotifyOwners(ctx, s.app, tx, db.TenantOf(tx),
			fmt.Sprintf("Order #%d from %s was cancelled by the customer before paying.", out.Number, nameOf(out)))
	})
	return out, err
}

func nameOf(o *orders.OrderDTO) string {
	if o.CustomerName != "" {
		return o.CustomerName
	}
	return "+" + o.CustomerWaID
}

func (s *service) load(scoped *gorm.DB, id uuid.UUID) (*PaymentRequest, error) {
	var p PaymentRequest
	err := scoped.First(&p, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &p, err
}

func (s *service) Send(ctx context.Context, scoped *gorm.DB, id uuid.UUID, lastAttempt bool) error {
	p, err := s.load(scoped, id)
	if err != nil {
		return err
	}
	if p.Status != StatusPending || p.ProviderRef != "" {
		return nil
	}
	var number int64
	if err := scoped.Model(&orders.Order{}).Where("id = ?", p.OrderID).Pluck("number", &number).Error; err != nil {
		return err
	}
	shopName := ""
	if shop, err := shops.Current(scoped); err == nil {
		shopName = shop.DisplayName
	}
	res, err := s.app.Payments.RequestPayment(ctx, payments.Request{
		Reference: p.Reference, MSISDN: p.MSISDN, AmountNgwee: p.AmountNgwee, Currency: p.Currency,
		Description: strings.TrimSpace(fmt.Sprintf("%s order %d", shopName, number)),
		CallbackURL: s.app.Config.PublicBaseURL + "/webhooks/payments/" + s.app.Payments.Name(),
	})
	if err != nil {
		if lastAttempt {
			_, cerr := s.Complete(ctx, scoped, p.ID, payments.Result{Status: payments.StatusFailed, Reason: "we couldn't reach the payment service"})
			return cerr
		}
		return err
	}
	if res.Status.Final() {
		_, err := s.Complete(ctx, scoped, p.ID, *res)
		return err
	}
	now := s.now()
	return scoped.Model(&PaymentRequest{}).Where("id = ? AND status = ?", p.ID, StatusPending).
		Updates(map[string]any{"provider_ref": res.ProviderRef, "sent_at": now}).Error
}

func (s *service) Check(ctx context.Context, scoped *gorm.DB, id uuid.UUID) (bool, error) {
	p, err := s.load(scoped, id)
	if err != nil {
		return false, err
	}
	if p.Status != StatusPending {
		return false, nil
	}
	if p.ProviderRef != "" {
		res, err := s.app.Payments.GetStatus(ctx, p.Reference, p.ProviderRef)
		switch {
		case err != nil:
			s.app.Logger.Warnw("payment status check failed", "reference", p.Reference, "error", err)
		case res.Status.Final():
			_, err := s.Complete(ctx, scoped, p.ID, *res)
			return false, err
		}
	}
	if !s.now().Before(p.ExpiresAt) {
		_, err := s.Complete(ctx, scoped, p.ID, payments.Result{
			Status: payments.StatusExpired, Reason: "the payment prompt wasn't answered in time",
		})
		return false, err
	}
	return true, nil
}

func (s *service) HandleCallback(ctx context.Context, platformDB *gorm.DB, provider string, header http.Header, body []byte) error {
	if s.app.Payments == nil || provider != s.app.Payments.Name() {
		return ErrUnknownProvider
	}
	cb := PaymentCallback{Provider: provider, Body: string(body)}
	save := func(outcome string) {
		cb.Outcome = outcome
		if err := platformDB.WithContext(ctx).Create(&cb).Error; err != nil {
			s.app.Logger.Errorw("store payment callback", "error", err)
		}
	}
	res, err := s.app.Payments.ParseCallback(header, body)
	if err != nil {
		cb.SignatureOK = !errors.Is(err, payments.ErrBadSignature)
		save("rejected: " + err.Error())
		return err
	}
	cb.SignatureOK = true
	cb.Reference = res.Reference
	var row struct {
		ID       uuid.UUID
		TenantID string
	}
	if err := platformDB.WithContext(ctx).Raw(
		`SELECT id, tenant_id FROM payment_requests WHERE reference = ? AND provider = ? AND deleted_at IS NULL`,
		res.Reference, provider).Scan(&row).Error; err != nil {
		return err
	}
	if row.ID == uuid.Nil {
		save("unknown reference")
		return nil // nothing to retry
	}
	cb.PaymentRequestID = &row.ID
	if !res.Status.Final() {
		save("still pending")
		return nil
	}
	changed, err := s.Complete(ctx, db.ForTenant(platformDB, row.TenantID), row.ID, *res)
	if err != nil {
		return err // the gateway sends it again
	}
	if changed {
		save("applied: " + string(res.Status))
	} else {
		save("already settled")
	}
	return nil
}

func (s *service) Complete(ctx context.Context, scoped *gorm.DB, id uuid.UUID, res payments.Result) (bool, error) {
	changed := false
	tenantID := db.TenantOf(scoped)
	err := scoped.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var p PaymentRequest
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, "id = ?", id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if p.Status != StatusPending || !res.Status.Final() {
			return nil
		}
		status, reason := string(res.Status), res.Reason
		mismatch := status == StatusSucceeded && res.AmountNgwee != 0 && res.AmountNgwee != p.AmountNgwee
		if mismatch {
			status, reason = StatusFailed, "the amount paid didn't match the order"
		}
		updates := map[string]any{"status": status, "failure_reason": reason, "completed_at": s.now()}
		if p.ProviderRef == "" && res.ProviderRef != "" {
			updates["provider_ref"] = res.ProviderRef
		}
		if err := tx.Model(&PaymentRequest{}).Where("id = ?", p.ID).Updates(updates).Error; err != nil {
			return err
		}
		changed = true

		o, err := lockOrder(tx, p.OrderID)
		if err != nil {
			return err
		}
		dto, err := s.orders.Load(tx, o.ID)
		if err != nil {
			return err
		}
		owners := func(text string) error { return sellerbot.NotifyOwners(ctx, s.app, tx, tenantID, text) }
		amount := catalog.Format(p.AmountNgwee)

		if mismatch {
			return owners(fmt.Sprintf("Check payment %s for order #%d: the gateway reported %s, but the order is %s. The order was not marked paid.",
				p.Reference, dto.Number, catalog.Format(res.AmountNgwee), amount))
		}
		if status == StatusSucceeded {
			if !payable(o.Status) {
				return owners(fmt.Sprintf("%s came in by mobile money for order #%d, which is %s. Please refund %s (%s). Reference %s.",
					amount, dto.Number, o.Status, nameOf(dto), DisplayNumber(p.MSISDN), p.Reference))
			}
			// Moving to paid tells the customer (orders.StatusChangedJob).
			if _, err := s.orders.Move(ctx, tx, o.ID, orders.StatusPaid, orders.ActorPayment, ""); err != nil {
				return err
			}
			buttons := sellerbot.OrderButtons(tenantID, dto.ID.String(),
				channel.Button{ID: orders.StatusPreparing, Title: "Preparing"}, channel.Button{ID: orders.StatusReady, Title: "Ready"})
			payloads := make([]string, len(buttons))
			for i, b := range buttons {
				payloads[i] = b.ID
			}
			shopName := ""
			if shop, err := shops.Current(tx); err == nil {
				shopName = shop.DisplayName
			}
			return sellerbot.NotifyOwnersOr(ctx, s.app, tx, tenantID, channel.OutboundMessage{
				Type:    channel.TypeButtons,
				Text:    fmt.Sprintf("Order #%d is paid: %s from %s by mobile money. Reference %s.", dto.Number, amount, nameOf(dto), p.Reference),
				Buttons: buttons,
			}, templates.New(templates.OwnerOrderPaid, payloads, fmt.Sprint(dto.Number), shopName, amount, nameOf(dto)))
		}

		// Failed or expired.
		if o.Status != orders.StatusAwaitingPayment {
			return nil
		}
		if _, err := s.orders.Move(ctx, tx, o.ID, orders.StatusPaymentFailed, orders.ActorPayment, reason); err != nil {
			return err
		}
		if o.ConversationID != nil {
			if err := s.app.Queue.EnqueueTx(ctx, tx, NoticeJob{TenantID: tenantID, RequestID: p.ID.String(), What: NoticeFailed}, &queue.Options{MaxAttempts: 5}); err != nil {
				return err
			}
		}
		return owners(fmt.Sprintf("Payment for order #%d (%s) didn't go through: %s. The customer can try again in WhatsApp.", dto.Number, amount, reason))
	})
	return changed, err
}
