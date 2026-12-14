package conversations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/modules/channels"
	"github.com/ChisomoM/kantemba360/backend/modules/sellerbot"
	"github.com/ChisomoM/kantemba360/backend/modules/templates"
	"github.com/ChisomoM/kantemba360/backend/modules/usage"
	"github.com/ChisomoM/kantemba360/backend/modules/webhooks"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
	"github.com/ChisomoM/kantemba360/backend/pkg/queue"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Permissions this module adds to the RBAC catalogue.
var Permissions = []string{"conversations.view", "conversations.reply"}

// Errors the handler shows to the user.
var (
	ErrNotFound     = errors.New("conversation not found")
	ErrWindowClosed = errors.New("more than 24 hours have passed since the customer's last message, so only an approved template can be sent")
	ErrEmptyReply   = errors.New("reply text is required")
	ErrInvalidMode  = errors.New("mode must be bot or human")
)

// errNotYetKnown asks for a retry: a delivery receipt can arrive before the
// send job has saved the message id it refers to.
var errNotYetKnown = errors.New("message for this receipt not stored yet")

// receiptGrace is how long a receipt for an unknown message is retried
// before it is ignored (it may be for a message sent outside KaNtemba360).
const receiptGrace = 2 * time.Minute

// SendMessageJob delivers one stored outbound message.
type SendMessageJob struct {
	TenantID  string `json:"tenant_id"`
	MessageID string `json:"message_id"`
}

// Kind names the job in the queue.
func (SendMessageJob) Kind() string { return "conversations.send_message" }

var sendOptions = &queue.Options{MaxAttempts: 6}

// Service manages conversations.
type Service interface {
	// ProcessEvent handles one stored webhook event (worker).
	ProcessEvent(ctx context.Context, platformDB *gorm.DB, eventID string) error
	// Deliver sends one pending outbound message (worker).
	Deliver(ctx context.Context, platformDB *gorm.DB, job SendMessageJob) error
	// Queue stores an outbound message and queues it for sending, in the
	// tenant scope of db. It applies the 24-hour window rule.
	Queue(ctx context.Context, db *gorm.DB, conversationID uuid.UUID, msg channel.OutboundMessage, sentBy *uuid.UUID) (*MessageDTO, error)

	List(db *gorm.DB, limit int) ([]ConversationDTO, error)
	Get(db *gorm.DB, id string) (*ConversationDTO, error)
	Messages(db *gorm.DB, conversationID string, limit int) ([]MessageDTO, error)
	SetMode(db *gorm.DB, conversationID string, mode string, userID *uuid.UUID) (*ConversationDTO, error)
}

type service struct {
	app       *global.App
	channels  channels.Service
	sellerbot sellerbot.Service
	responder Responder
	now       func() time.Time
}

// NewService creates the conversations service. responder may be nil for the
// echo bot.
func NewService(app *global.App, ch channels.Service, sb sellerbot.Service, responder Responder) Service {
	if responder == nil {
		responder = EchoResponder{}
	}
	return &service{app: app, channels: ch, sellerbot: sb, responder: responder, now: time.Now}
}

// ProcessEvent locks the event, routes it and marks it done in one
// transaction, so a job that runs twice changes nothing the second time.
func (s *service) ProcessEvent(ctx context.Context, platformDB *gorm.DB, eventID string) error {
	var markRead func()
	err := platformDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ev webhooks.InboundEvent
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", eventID).First(&ev).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			s.app.Logger.Warnw("inbound event not found", "event_id", eventID)
			return nil
		}
		if err != nil {
			return err
		}
		if ev.Status != webhooks.EventPending {
			return nil // already handled
		}

		var outcome, reason string
		switch ev.Kind {
		case webhooks.KindMessage:
			outcome, reason, markRead, err = s.handleMessage(ctx, tx, ev)
		case webhooks.KindStatus:
			outcome, reason, err = s.handleStatus(tx, ev)
		case webhooks.KindTemplate:
			outcome, reason, err = handleTemplate(tx, ev)
		default:
			outcome, reason = webhooks.EventIgnored, "unknown kind "+ev.Kind
		}
		if err != nil {
			return err
		}
		now := s.now()
		return tx.Model(&webhooks.InboundEvent{}).Where("id = ?", ev.ID).
			Updates(map[string]any{"status": outcome, "error": reason, "processed_at": now}).Error
	})
	if errors.Is(err, errNotYetKnown) {
		return err // retried by the queue
	}
	if err != nil {
		return fmt.Errorf("process inbound event %s: %w", eventID, err)
	}
	if markRead != nil {
		markRead()
	}
	return nil
}

func (s *service) handleMessage(ctx context.Context, tx *gorm.DB, ev webhooks.InboundEvent) (string, string, func(), error) {
	var in channel.InboundMessage
	if err := json.Unmarshal([]byte(ev.Payload), &in); err != nil {
		return webhooks.EventFailed, "bad payload: " + err.Error(), nil, nil
	}
	route, err := s.channels.Resolve(tx, ev.Provider, ev.ChannelRef)
	if errors.Is(err, channels.ErrNotFound) {
		return webhooks.EventIgnored, "no active shop for this number", nil, nil
	}
	if err != nil {
		return "", "", nil, err
	}
	if route.Admin {
		if err := s.sellerbot.HandleInbound(ctx, tx, in); err != nil {
			return "", "", nil, err
		}
		return webhooks.EventProcessed, "", s.markReadFunc(route.Creds, in.ProviderMessageID), nil
	}

	scoped := db.ForTenant(tx, route.TenantID)
	customer, err := s.upsertCustomer(scoped, in)
	if err != nil {
		return "", "", nil, err
	}
	conv, err := s.openConversation(scoped, customer.ID, route.Account.ID)
	if err != nil {
		return "", "", nil, err
	}

	sentAt := in.Timestamp
	if sentAt.IsZero() {
		sentAt = s.now()
	}
	providerID := in.ProviderMessageID
	msg := Message{
		ConversationID:    conv.ID,
		Direction:         DirectionIn,
		Type:              in.Type,
		Body:              in.Text,
		Payload:           compactPayload(in),
		ProviderMessageID: &providerID,
		Status:            channel.StatusReceived,
		SentAt:            sentAt,
	}
	if in.Media != nil {
		msg.MediaID = in.Media.ID
	}
	res := scoped.Clauses(clause.OnConflict{DoNothing: true}).Create(&msg)
	if res.Error != nil {
		return "", "", nil, res.Error
	}
	if res.RowsAffected == 0 {
		return webhooks.EventIgnored, "message already stored", nil, nil
	}
	if err := usage.Add(tx, route.TenantID, usage.MessagesIn, 1); err != nil {
		s.app.Logger.Warnw("count inbound message", "tenant_id", route.TenantID, "error", err)
	}

	// The window runs 24 hours from the customer's latest message.
	expires := sentAt.Add(Window)
	if conv.WindowExpiresAt == nil || expires.After(*conv.WindowExpiresAt) {
		conv.WindowExpiresAt = &expires
	}
	if conv.LastMessageAt == nil || sentAt.After(*conv.LastMessageAt) {
		conv.LastMessageAt = &sentAt
	}
	if err := scoped.Model(&Conversation{}).Where("id = ?", conv.ID).Updates(map[string]any{
		"window_expires_at": conv.WindowExpiresAt, "last_message_at": conv.LastMessageAt,
	}).Error; err != nil {
		return "", "", nil, err
	}

	waiting := sellerbot.Waiting{
		ConversationID: conv.ID.String(), CustomerName: customer.Name, CustomerWaID: customer.WaID, Text: inboundSummary(in),
	}
	if conv.Mode != ModeBot {
		// Someone at the shop answers; pass the message on to the owners.
		if err := s.sellerbot.CustomerWaiting(ctx, scoped, waiting); err != nil {
			return "", "", nil, fmt.Errorf("tell owners: %w", err)
		}
		return webhooks.EventProcessed, "", nil, nil
	}
	replies, err := s.responder.Respond(ctx, scoped, Turn{Conversation: *conv, Customer: *customer, In: in})
	if err != nil {
		return "", "", nil, fmt.Errorf("bot reply: %w", err)
	}
	for _, r := range replies {
		if _, err := s.queueIn(ctx, scoped, conv, customer, r, nil); err != nil {
			return "", "", nil, err
		}
	}
	// The bot hands a chat to a person when the customer asks for one.
	var mode string
	if err := scoped.Model(&Conversation{}).Where("id = ?", conv.ID).Pluck("mode", &mode).Error; err != nil {
		return "", "", nil, err
	}
	if mode == ModeHuman {
		waiting.JustAsked = true
		if err := s.sellerbot.CustomerWaiting(ctx, scoped, waiting); err != nil {
			return "", "", nil, fmt.Errorf("tell owners: %w", err)
		}
	}
	return webhooks.EventProcessed, "", s.markReadFunc(route.Creds, in.ProviderMessageID), nil
}

// inboundSummary is a customer's message as one line for the owner.
func inboundSummary(in channel.InboundMessage) string {
	switch in.Type {
	case channel.TypeText, channel.TypeReply:
		return in.Text
	case channel.TypeImage:
		if in.Media != nil && in.Media.Caption != "" {
			return "[photo] " + in.Media.Caption
		}
		return "[photo]"
	case channel.TypeAudio:
		return "[voice note]"
	case channel.TypeLocation:
		if in.Location != nil && in.Location.Address != "" {
			return "[location] " + in.Location.Address
		}
		return "[location]"
	}
	if in.Text != "" {
		return in.Text
	}
	return "[" + in.Type + "]"
}

// markReadFunc returns a best-effort call that shows the customer blue
// ticks. It runs after the transaction commits; a failure only gets logged.
func (s *service) markReadFunc(acct channel.Account, providerMessageID string) func() {
	return func() {
		adapter, ok := s.app.Channels.Get(acct.Provider)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := adapter.MarkRead(ctx, acct, providerMessageID); err != nil {
			s.app.Logger.Warnw("mark as read failed", "error", err)
		}
	}
}

func (s *service) upsertCustomer(scoped *gorm.DB, in channel.InboundMessage) (*Customer, error) {
	c := Customer{WaID: in.From, Name: in.FromName}
	onConflict := clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "wa_id"}},
		DoNothing: true,
	}
	if in.FromName != "" {
		onConflict = clause.OnConflict{
			Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "wa_id"}},
			DoUpdates: clause.Assignments(map[string]any{"name": in.FromName, "updated_at": s.now()}),
		}
	}
	if err := scoped.Clauses(onConflict).Create(&c).Error; err != nil {
		return nil, fmt.Errorf("save customer: %w", err)
	}
	var stored Customer
	if err := scoped.Where("wa_id = ?", in.From).First(&stored).Error; err != nil {
		return nil, err
	}
	return &stored, nil
}

func (s *service) openConversation(scoped *gorm.DB, customerID, accountID uuid.UUID) (*Conversation, error) {
	conv := Conversation{CustomerID: customerID, ChannelAccountID: accountID, Mode: ModeBot}
	if err := scoped.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "customer_id"}, {Name: "channel_account_id"}},
		DoNothing: true,
	}).Create(&conv).Error; err != nil {
		return nil, fmt.Errorf("open conversation: %w", err)
	}
	var stored Conversation
	if err := scoped.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("customer_id = ? AND channel_account_id = ?", customerID, accountID).First(&stored).Error; err != nil {
		return nil, err
	}
	return &stored, nil
}

// handleTemplate records Meta's review result for a template.
func handleTemplate(tx *gorm.DB, ev webhooks.InboundEvent) (string, string, error) {
	var u channel.TemplateUpdate
	if err := json.Unmarshal([]byte(ev.Payload), &u); err != nil {
		return webhooks.EventFailed, "bad payload: " + err.Error(), nil
	}
	changed, err := templates.ApplyUpdate(tx, u)
	if err != nil {
		return "", "", err
	}
	if !changed {
		return webhooks.EventIgnored, "not a KaNtemba360 template", nil
	}
	return webhooks.EventProcessed, "", nil
}

func (s *service) handleStatus(tx *gorm.DB, ev webhooks.InboundEvent) (string, string, error) {
	var st channel.StatusUpdate
	if err := json.Unmarshal([]byte(ev.Payload), &st); err != nil {
		return webhooks.EventFailed, "bad payload: " + err.Error(), nil
	}
	route, err := s.channels.Resolve(tx, ev.Provider, ev.ChannelRef)
	if errors.Is(err, channels.ErrNotFound) {
		return webhooks.EventIgnored, "no active shop for this number", nil
	}
	if err != nil {
		return "", "", err
	}
	if route.Admin {
		return webhooks.EventIgnored, "admin number receipts are not stored", nil
	}
	scoped := db.ForTenant(tx, route.TenantID)
	var msg Message
	err = scoped.Where("provider_message_id = ?", st.ProviderMessageID).First(&msg).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if s.now().Sub(ev.ReceivedAt) < receiptGrace {
			return "", "", errNotYetKnown
		}
		return webhooks.EventIgnored, "no message with this id", nil
	}
	if err != nil {
		return "", "", err
	}
	if channel.StatusRank(st.Status) <= channel.StatusRank(msg.Status) {
		return webhooks.EventProcessed, "", nil // an older receipt arriving late
	}
	updates := map[string]any{"status": st.Status}
	if st.Status == channel.StatusFailed {
		updates["error"] = st.Error
	}
	if err := scoped.Model(&Message{}).Where("id = ?", msg.ID).Updates(updates).Error; err != nil {
		return "", "", err
	}
	return webhooks.EventProcessed, "", nil
}

func (s *service) Queue(ctx context.Context, tenantDB *gorm.DB, conversationID uuid.UUID, msg channel.OutboundMessage, sentBy *uuid.UUID) (*MessageDTO, error) {
	var out *MessageDTO
	err := tenantDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var conv Conversation
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", conversationID).First(&conv).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var customer Customer
		if err := tx.Where("id = ?", conv.CustomerID).First(&customer).Error; err != nil {
			return err
		}
		out, err = s.queueIn(ctx, tx, &conv, &customer, msg, sentBy)
		return err
	})
	return out, err
}

// queueIn stores a pending outbound message and queues its delivery in the
// transaction tx (tenant scoped).
func (s *service) queueIn(ctx context.Context, tx *gorm.DB, conv *Conversation, customer *Customer, msg channel.OutboundMessage, sentBy *uuid.UUID) (*MessageDTO, error) {
	msg.To = customer.WaID
	if err := msg.Validate(); err != nil {
		return nil, err
	}
	now := s.now()
	if msg.IsFreeForm() && !conv.WindowOpen(now) {
		return nil, ErrWindowClosed
	}
	payload, err := json.Marshal(msg)
	if err != nil {
		return nil, err
	}
	row := Message{
		ConversationID: conv.ID,
		Direction:      DirectionOut,
		Type:           msg.Type,
		Body:           msg.Summary(),
		Payload:        string(payload),
		Status:         channel.StatusPending,
		SentByUserID:   sentBy,
		SentAt:         now,
	}
	if err := tx.Create(&row).Error; err != nil {
		return nil, fmt.Errorf("store outbound message: %w", err)
	}
	if err := tx.Model(&Conversation{}).Where("id = ?", conv.ID).Update("last_message_at", now).Error; err != nil {
		return nil, err
	}
	job := SendMessageJob{TenantID: row.TenantID, MessageID: row.ID.String()}
	if err := s.app.Queue.EnqueueTx(ctx, tx, job, sendOptions); err != nil {
		return nil, fmt.Errorf("queue outbound message: %w", err)
	}
	dto := toMessageDTO(row)
	return &dto, nil
}

func (s *service) Deliver(ctx context.Context, platformDB *gorm.DB, job SendMessageJob) error {
	scoped := db.ForTenant(platformDB.WithContext(ctx), job.TenantID)
	var msg Message
	err := scoped.Where("id = ?", job.MessageID).First(&msg).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if msg.Status != channel.StatusPending || msg.Direction != DirectionOut {
		return nil // already sent or given up
	}
	fail := func(reason string) error {
		return scoped.Model(&Message{}).Where("id = ?", msg.ID).
			Updates(map[string]any{"status": channel.StatusFailed, "error": reason}).Error
	}

	var conv Conversation
	if err := scoped.Where("id = ?", msg.ConversationID).First(&conv).Error; err != nil {
		return err
	}
	var out channel.OutboundMessage
	if err := json.Unmarshal([]byte(msg.Payload), &out); err != nil {
		return fail("stored message is not readable")
	}
	if out.IsFreeForm() && !conv.WindowOpen(s.now()) {
		return fail(ErrWindowClosed.Error())
	}
	creds, err := s.channels.Credentials(scoped, conv.ChannelAccountID.String())
	if errors.Is(err, channels.ErrNotFound) {
		return fail("the shop's WhatsApp number is disconnected")
	}
	if err != nil {
		return err
	}
	adapter, ok := s.app.Channels.Get(creds.Provider)
	if !ok {
		return fail("no adapter for " + creds.Provider)
	}

	providerID, sendErr := adapter.Send(ctx, creds, out)
	if sendErr != nil {
		if channel.IsRetryable(sendErr) && !queue.LastAttempt(ctx) {
			// Keep it pending and note why; the queue tries again with backoff.
			_ = scoped.Model(&Message{}).Where("id = ?", msg.ID).Update("error", truncate(sendErr.Error(), 500)).Error
			return sendErr
		}
		return fail(truncate(sendErr.Error(), 500))
	}
	if err := scoped.Model(&Message{}).Where("id = ? AND status = ?", msg.ID, channel.StatusPending).
		Updates(map[string]any{"status": channel.StatusSent, "provider_message_id": providerID, "error": ""}).Error; err != nil {
		return err
	}
	s.countSent(platformDB, job.TenantID, out)
	return nil
}

// countSent adds a sent message to the shop's usage.
func (s *service) countSent(platformDB *gorm.DB, tenantID string, out channel.OutboundMessage) {
	err := usage.Add(platformDB, tenantID, usage.MessagesOut, 1)
	if err == nil && out.Template != nil {
		err = usage.Add(platformDB, tenantID, usage.Template(templates.CategoryOf(out.Template.Name)), 1)
	}
	if err != nil {
		s.app.Logger.Warnw("count sent message", "tenant_id", tenantID, "error", err)
	}
}

func (s *service) List(tenantDB *gorm.DB, limit int) ([]ConversationDTO, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var convs []Conversation
	if err := tenantDB.Order("last_message_at DESC NULLS LAST").Limit(limit).Find(&convs).Error; err != nil {
		return nil, err
	}
	return s.toDTOs(tenantDB, convs)
}

func (s *service) Get(tenantDB *gorm.DB, id string) (*ConversationDTO, error) {
	conv, err := s.find(tenantDB, id)
	if err != nil {
		return nil, err
	}
	dtos, err := s.toDTOs(tenantDB, []Conversation{*conv})
	if err != nil {
		return nil, err
	}
	return &dtos[0], nil
}

func (s *service) find(tenantDB *gorm.DB, id string) (*Conversation, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrNotFound
	}
	var conv Conversation
	err := tenantDB.Where("id = ?", id).First(&conv).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &conv, err
}

func (s *service) toDTOs(tenantDB *gorm.DB, convs []Conversation) ([]ConversationDTO, error) {
	out := make([]ConversationDTO, 0, len(convs))
	if len(convs) == 0 {
		return out, nil
	}
	var customerIDs, convIDs []uuid.UUID
	for _, c := range convs {
		customerIDs = append(customerIDs, c.CustomerID)
		convIDs = append(convIDs, c.ID)
	}
	var customers []Customer
	if err := tenantDB.Where("id IN ?", customerIDs).Find(&customers).Error; err != nil {
		return nil, err
	}
	byID := map[uuid.UUID]Customer{}
	for _, c := range customers {
		byID[c.ID] = c
	}
	// Latest message of each conversation.
	var last []Message
	if err := tenantDB.Raw(`
		SELECT DISTINCT ON (conversation_id) conversation_id, body, type, direction
		FROM messages
		WHERE conversation_id IN ? AND deleted_at IS NULL
		ORDER BY conversation_id, sent_at DESC, created_at DESC`, convIDs).Scan(&last).Error; err != nil {
		return nil, err
	}
	lastBy := map[uuid.UUID]Message{}
	for _, m := range last {
		lastBy[m.ConversationID] = m
	}
	now := s.now()
	for _, c := range convs {
		cust := byID[c.CustomerID]
		lm := lastBy[c.ID]
		preview := lm.Body
		if preview == "" && lm.Type != "" {
			preview = "[" + lm.Type + "]"
		}
		out = append(out, ConversationDTO{
			ID: c.ID, Mode: c.Mode, CustomerID: c.CustomerID, CustomerName: cust.Name, CustomerWaID: cust.WaID,
			WindowOpen: c.WindowOpen(now), WindowExpiresAt: c.WindowExpiresAt, LastMessageAt: c.LastMessageAt,
			LastMessage: preview, LastDirection: lm.Direction,
		})
	}
	return out, nil
}

func (s *service) Messages(tenantDB *gorm.DB, conversationID string, limit int) ([]MessageDTO, error) {
	conv, err := s.find(tenantDB, conversationID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var msgs []Message
	// Newest page, shown oldest first.
	if err := tenantDB.Where("conversation_id = ?", conv.ID).
		Order("sent_at DESC, created_at DESC").Limit(limit).Find(&msgs).Error; err != nil {
		return nil, err
	}
	out := make([]MessageDTO, len(msgs))
	for i, m := range msgs {
		out[len(msgs)-1-i] = toMessageDTO(m)
	}
	return out, nil
}

func (s *service) SetMode(tenantDB *gorm.DB, conversationID, mode string, userID *uuid.UUID) (*ConversationDTO, error) {
	if mode != ModeBot && mode != ModeHuman {
		return nil, ErrInvalidMode
	}
	conv, err := s.find(tenantDB, conversationID)
	if err != nil {
		return nil, err
	}
	updates := map[string]any{"mode": mode, "assigned_user_id": nil}
	if mode == ModeHuman {
		updates["assigned_user_id"] = userID
	}
	if err := tenantDB.Model(&Conversation{}).Where("id = ?", conv.ID).Updates(updates).Error; err != nil {
		return nil, err
	}
	return s.Get(tenantDB, conversationID)
}

// compactPayload stores the normalised message; Meta's own JSON stays in it
// under "raw" for debugging.
func compactPayload(in channel.InboundMessage) string {
	b, err := json.Marshal(in)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return strings.TrimSpace(s)
}
