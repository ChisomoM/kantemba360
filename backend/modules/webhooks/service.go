package webhooks

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
	"github.com/ChisomoM/kantemba360/backend/pkg/queue"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Service stores webhook items.
type Service interface {
	// Store saves each item of the batch once and queues it. Items seen
	// before are skipped. It returns how many were new.
	Store(ctx context.Context, platformDB *gorm.DB, batch channel.Batch) (int, error)
}

type service struct {
	app *global.App
}

// NewService creates the webhooks service.
func NewService(app *global.App) Service {
	return &service{app: app}
}

// jobOptions: processing an event touches only our database, so a few
// retries cover deadlocks and restarts.
var jobOptions = &queue.Options{MaxAttempts: 10}

func (s *service) Store(ctx context.Context, platformDB *gorm.DB, batch channel.Batch) (int, error) {
	var events []InboundEvent
	for _, m := range batch.Messages {
		payload, err := json.Marshal(m)
		if err != nil {
			return 0, err
		}
		events = append(events, InboundEvent{
			Provider: m.Provider, Kind: KindMessage, ChannelRef: m.ChannelRef,
			ProviderMessageID: m.ProviderMessageID, DedupeKey: m.ProviderMessageID, Payload: string(payload),
		})
	}
	for _, st := range batch.Statuses {
		payload, err := json.Marshal(st)
		if err != nil {
			return 0, err
		}
		events = append(events, InboundEvent{
			Provider: st.Provider, Kind: KindStatus, ChannelRef: st.ChannelRef,
			ProviderMessageID: st.ProviderMessageID, DedupeKey: st.ProviderMessageID + ":" + st.Status, Payload: string(payload),
		})
	}
	for _, tu := range batch.Templates {
		payload, err := json.Marshal(tu)
		if err != nil {
			return 0, err
		}
		key := fmt.Sprintf("template:%s:%s:%s:%s:%d", tu.AccountRef, tu.Name, tu.Language, tu.Status, tu.Timestamp.Unix())
		events = append(events, InboundEvent{
			Provider: tu.Provider, Kind: KindTemplate, ChannelRef: tu.AccountRef,
			ProviderMessageID: tu.TemplateID, DedupeKey: key, Payload: string(payload),
		})
	}
	if len(events) == 0 {
		return 0, nil
	}

	stored := 0
	err := platformDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for i := range events {
			ev := &events[i]
			ev.ID = uuid.New()
			ev.Status = EventPending
			res := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "provider"}, {Name: "dedupe_key"}},
				DoNothing: true,
			}).Create(ev)
			if res.Error != nil {
				return fmt.Errorf("store inbound event: %w", res.Error)
			}
			if res.RowsAffected == 0 {
				continue // Meta sent this one before
			}
			stored++
			if err := s.app.Queue.EnqueueTx(ctx, tx, InboundEventJob{EventID: ev.ID.String()}, jobOptions); err != nil {
				return fmt.Errorf("queue inbound event: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return stored, nil
}
