package conversations

import (
	"context"

	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/modules/webhooks"
	"github.com/ChisomoM/kantemba360/backend/pkg/queue"

	"gorm.io/gorm"
)

// RegisterWorkers adds the inbound event and send jobs to the worker.
func RegisterWorkers(r *queue.Registry, app *global.App, platformDB *gorm.DB, svc Service) {
	queue.Handle(r, func(ctx context.Context, job webhooks.InboundEventJob) error {
		return svc.ProcessEvent(ctx, platformDB, job.EventID)
	})
	queue.Handle(r, func(ctx context.Context, job SendMessageJob) error {
		return svc.Deliver(ctx, platformDB, job)
	})
}
