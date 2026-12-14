package templates

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
	"github.com/ChisomoM/kantemba360/backend/pkg/queue"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Template is one template on one WhatsApp Business Account.
type Template struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"-"`
	WabaID    string    `json:"-"`
	Name      string    `json:"name"`
	Language  string    `json:"language"`
	Category  string    `json:"category"`
	Status    string    `json:"status"`
	MetaID    string    `json:"-"`
	Reason    string    `json:"reason"`
	Error     string    `json:"error"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TableName sets the table for Template.
func (Template) TableName() string { return "message_templates" }

// StatusNotSubmitted marks a template we failed to submit; the next sync
// tries again. The other statuses are Meta's.
const StatusNotSubmitted = "NOT_SUBMITTED"

// platform drops any tenant scope from db (message_templates has no
// tenant), keeping its transaction.
func platform(db *gorm.DB) *gorm.DB {
	return db.Session(&gorm.Session{NewDB: true})
}

// Approved reports whether the template may be sent from the WhatsApp
// Business Account.
func Approved(db *gorm.DB, wabaID, name string) bool {
	if wabaID == "" {
		return false
	}
	var n int64
	err := platform(db).Model(&Template{}).
		Where("waba_id = ? AND name = ? AND language = ? AND status = ?", wabaID, name, Language, channel.TemplateApproved).
		Count(&n).Error
	return err == nil && n > 0
}

// ShopWaba returns the WhatsApp Business Account of the shop's number, or "".
func ShopWaba(db *gorm.DB, tenantID string) string {
	var waba string
	_ = platform(db).Raw(`SELECT waba_id FROM channel_accounts
		WHERE tenant_id = ? AND status = 'active' AND deleted_at IS NULL LIMIT 1`, tenantID).Scan(&waba).Error
	return waba
}

// List returns the templates of one WhatsApp Business Account, by name.
func List(db *gorm.DB, wabaID string) ([]Template, error) {
	var out []Template
	err := platform(db).Where("waba_id = ?", wabaID).Order("name").Find(&out).Error
	return out, err
}

// ApplyUpdate records a review result from Meta's webhook. Templates that
// KaNtemba360 didn't submit are ignored. It returns false when it changed
// nothing.
func ApplyUpdate(db *gorm.DB, u channel.TemplateUpdate) (bool, error) {
	updates := map[string]any{"status": u.Status, "reason": u.Reason, "updated_at": time.Now()}
	if u.TemplateID != "" {
		updates["meta_id"] = u.TemplateID
	}
	res := platform(db).Model(&Template{}).
		Where("waba_id = ? AND name = ? AND language = ?", u.AccountRef, u.Name, u.Language).
		Updates(updates)
	return res.RowsAffected > 0, res.Error
}

// SyncJob submits a business account's missing templates and refreshes
// the status of the rest. Admin is the admin number's account; otherwise
// AccountID names a shop's channel account.
type SyncJob struct {
	Admin     bool   `json:"admin,omitempty"`
	AccountID string `json:"account_id,omitempty"`
}

// Kind names the job in the queue.
func (SyncJob) Kind() string { return "templates.sync" }

// SyncAllJob queues a SyncJob for every business account.
type SyncAllJob struct{}

// Kind names the job in the queue.
func (SyncAllJob) Kind() string { return "templates.sync_all" }

// SyncEvery is how often every account is synced, as a safety net for
// webhooks that never arrived.
const SyncEvery = 6 * time.Hour

var syncOptions = &queue.Options{MaxAttempts: 8, UniqueFor: time.Minute}

// QueueShopSync asks for a shop's templates to be submitted, inside tx.
func QueueShopSync(ctx context.Context, app *global.App, tx *gorm.DB, accountID string) error {
	return app.Queue.EnqueueTx(ctx, tx, SyncJob{AccountID: accountID}, syncOptions)
}

// target is one business account to sync.
type target struct {
	waba string
	acct channel.Account
	defs []channel.TemplateDef
}

var errNoAccount = errors.New("no business account to sync")

func adminTarget(app *global.App) (target, error) {
	cfg := app.Config
	if cfg == nil || cfg.WhatsAppAdminWabaID == "" || cfg.WhatsAppAdminPhoneNumberID == "" {
		return target{}, errNoAccount
	}
	return target{
		waba: cfg.WhatsAppAdminWabaID,
		acct: channel.Account{Provider: channel.ProviderWhatsApp, ChannelRef: cfg.WhatsAppAdminPhoneNumberID, AccessToken: cfg.WhatsAppAdminAccessToken},
		defs: AdminTemplates,
	}, nil
}

func shopTarget(app *global.App, db *gorm.DB, accountID string) (target, error) {
	var row struct {
		Provider, PhoneNumberID, WabaID, TokenEnc string
	}
	err := platform(db).Raw(`SELECT provider, phone_number_id, waba_id, token_enc FROM channel_accounts
		WHERE id = ? AND status = 'active' AND deleted_at IS NULL`, accountID).Scan(&row).Error
	if err != nil {
		return target{}, err
	}
	if row.WabaID == "" || row.PhoneNumberID == "" {
		return target{}, errNoAccount
	}
	token, err := app.Secrets.Decrypt(row.TokenEnc)
	if err != nil {
		return target{}, fmt.Errorf("decrypt token of channel account %s: %w", accountID, err)
	}
	return target{
		waba: row.WabaID,
		acct: channel.Account{Provider: row.Provider, ChannelRef: row.PhoneNumberID, AccessToken: token},
		defs: ShopTemplates,
	}, nil
}

// sync lists the account's templates on Meta, records their status, and
// submits the ones Meta doesn't have yet.
func sync(ctx context.Context, app *global.App, db *gorm.DB, t target) error {
	adapter, ok := app.Channels.Get(channel.ProviderWhatsApp)
	if !ok {
		return nil
	}
	mgr, ok := adapter.(channel.TemplateManager)
	if !ok {
		return nil
	}
	existing, err := mgr.ListTemplates(ctx, t.acct, t.waba)
	if err != nil {
		return fmt.Errorf("list templates of %s: %w", t.waba, err)
	}
	have := map[string]channel.TemplateInfo{}
	for _, info := range existing {
		have[info.Name+"|"+info.Language] = info
	}
	for _, def := range t.defs {
		row := Template{WabaID: t.waba, Name: def.Name, Language: def.Language, Category: def.Category}
		if info, ok := have[def.Name+"|"+def.Language]; ok {
			row.Status, row.Reason, row.MetaID = info.Status, info.Reason, info.ID
			if info.Category != "" {
				row.Category = info.Category
			}
		} else {
			info, err := mgr.CreateTemplate(ctx, t.acct, t.waba, def)
			if err != nil {
				if channel.IsRetryable(err) {
					return fmt.Errorf("submit template %s: %w", def.Name, err)
				}
				row.Status, row.Error = StatusNotSubmitted, err.Error()
				app.Logger.Warnw("template not accepted for review", "waba", t.waba, "template", def.Name, "error", err)
			} else {
				row.Status, row.MetaID, row.Category = info.Status, info.ID, info.Category
			}
		}
		row.UpdatedAt = time.Now()
		if err := platform(db).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "waba_id"}, {Name: "name"}, {Name: "language"}},
			DoUpdates: clause.AssignmentColumns([]string{"category", "status", "meta_id", "reason", "error", "updated_at"}),
		}).Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

// RegisterWorkers adds the sync jobs, and syncs every account every
// SyncEvery and when the worker starts.
func RegisterWorkers(r *queue.Registry, app *global.App, platformDB *gorm.DB) {
	queue.Handle(r, func(ctx context.Context, job SyncJob) error {
		var (
			t   target
			err error
		)
		if job.Admin {
			t, err = adminTarget(app)
		} else {
			t, err = shopTarget(app, platformDB, job.AccountID)
		}
		if errors.Is(err, errNoAccount) {
			return nil
		}
		if err != nil {
			return err
		}
		err = sync(ctx, app, platformDB.WithContext(ctx), t)
		if err != nil && !channel.IsRetryable(err) && errors.As(err, new(*channel.SendError)) {
			app.Logger.Warnw("template sync failed", "waba", t.waba, "error", err)
			return nil // a bad token or a missing permission: retrying won't help
		}
		return err
	})
	queue.Handle(r, func(ctx context.Context, _ SyncAllJob) error {
		if _, err := adminTarget(app); err == nil {
			if err := app.Queue.Enqueue(ctx, SyncJob{Admin: true}, syncOptions); err != nil {
				return err
			}
		}
		var ids []string
		if err := platformDB.WithContext(ctx).Raw(`SELECT id::text FROM channel_accounts
			WHERE status = 'active' AND deleted_at IS NULL AND waba_id <> ''`).Scan(&ids).Error; err != nil {
			return err
		}
		for _, id := range ids {
			if err := app.Queue.Enqueue(ctx, SyncJob{AccountID: id}, syncOptions); err != nil {
				return err
			}
		}
		return nil
	})
	r.Every(SyncEvery, func() queue.Job { return SyncAllJob{} })
}
