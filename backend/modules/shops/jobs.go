package shops

import (
	"context"

	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/pkg/queue"
)

// RegisterWorkers adds this module's background jobs to the worker.
func RegisterWorkers(r *queue.Registry, app *global.App) {
	queue.Handle(r, func(ctx context.Context, job ShopCreatedJob) error {
		// Phase 1 sends the owner a WhatsApp welcome here.
		app.Logger.Infow("shop created", "tenant_id", job.TenantID, "shop_id", job.ShopID)
		return nil
	})
}
