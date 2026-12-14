package channels

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/modules/templates"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

// Permissions this module adds to the RBAC catalogue.
var Permissions = []string{"channels.view", "channels.manage"}

// Errors the handler shows to the user.
var (
	ErrInvalidIDs       = errors.New("phone number id and WhatsApp Business Account id must be digits only")
	ErrTokenRequired    = errors.New("access token is required")
	ErrAlreadyConnected = errors.New("this shop already has a WhatsApp number; disconnect it first")
	ErrNumberTaken      = errors.New("that WhatsApp number is already connected to KaNtemba360")
	ErrCheckFailed      = errors.New("Meta did not accept this phone number id and access token")
	ErrNotFound         = errors.New("channel account not found")
	ErrNoAdapter        = errors.New("no adapter for this messaging app")
)

var digits = regexp.MustCompile(`^[0-9]{5,32}$`)

// Route is where an inbound message belongs.
type Route struct {
	// Admin is true for the KaNtemba360 admin number (seller bot). It has
	// no tenant.
	Admin    bool
	TenantID string
	Account  *Account
	Creds    channel.Account
}

// Service manages channel accounts.
type Service interface {
	// Connect checks the credentials with the provider and saves the
	// number for the tenant that db is scoped to.
	Connect(ctx context.Context, db *gorm.DB, req ConnectRequest) (*AccountDTO, error)
	// List returns the tenant's accounts.
	List(db *gorm.DB) ([]AccountDTO, error)
	// Disconnect removes an account from the tenant.
	Disconnect(db *gorm.DB, id string) error
	// Resolve finds who owns a business number. It runs before the tenant
	// is known, on the platform db. Returns ErrNotFound for unknown or
	// disabled numbers.
	Resolve(platformDB *gorm.DB, provider, ref string) (*Route, error)
	// Credentials loads and decrypts an account's credentials. db may be
	// tenant scoped.
	Credentials(db *gorm.DB, accountID string) (channel.Account, error)
	// Templates lists the message templates of the shop's WhatsApp
	// Business Account and their review status.
	Templates(db *gorm.DB) ([]templates.Template, error)
	// SyncTemplates asks for the shop's templates to be submitted again
	// and their status refreshed.
	SyncTemplates(ctx context.Context, db *gorm.DB) error
}

type service struct {
	app *global.App
}

// NewService creates the channels service.
func NewService(app *global.App) Service {
	return &service{app: app}
}

// AdminAccount returns the KaNtemba360 admin number's credentials, if set.
func AdminAccount(app *global.App) (channel.Account, bool) {
	cfg := app.Config
	if cfg == nil || cfg.WhatsAppAdminPhoneNumberID == "" {
		return channel.Account{}, false
	}
	return channel.Account{
		Provider:    channel.ProviderWhatsApp,
		ChannelRef:  cfg.WhatsAppAdminPhoneNumberID,
		AccessToken: cfg.WhatsAppAdminAccessToken,
	}, true
}

func (s *service) Connect(ctx context.Context, db *gorm.DB, req ConnectRequest) (*AccountDTO, error) {
	req.PhoneNumberID = strings.TrimSpace(req.PhoneNumberID)
	req.WabaID = strings.TrimSpace(req.WabaID)
	req.AccessToken = strings.TrimSpace(req.AccessToken)
	if !digits.MatchString(req.PhoneNumberID) || (req.WabaID != "" && !digits.MatchString(req.WabaID)) {
		return nil, ErrInvalidIDs
	}
	if req.AccessToken == "" {
		return nil, ErrTokenRequired
	}
	if admin, ok := AdminAccount(s.app); ok && admin.ChannelRef == req.PhoneNumberID {
		return nil, ErrNumberTaken
	}

	var existing int64
	if err := db.Model(&Account{}).Where("provider = ?", channel.ProviderWhatsApp).Count(&existing).Error; err != nil {
		return nil, err
	}
	if existing > 0 {
		return nil, ErrAlreadyConnected
	}

	acct := Account{
		Provider:      channel.ProviderWhatsApp,
		PhoneNumberID: req.PhoneNumberID,
		WabaID:        req.WabaID,
		Status:        StatusActive,
	}
	adapter, ok := s.app.Channels.Get(channel.ProviderWhatsApp)
	if !ok {
		return nil, ErrNoAdapter
	}
	if checker, ok := adapter.(channel.NumberChecker); ok {
		info, err := checker.CheckNumber(ctx, channel.Account{
			Provider: channel.ProviderWhatsApp, ChannelRef: req.PhoneNumberID, AccessToken: req.AccessToken,
		})
		if err != nil {
			var se *channel.SendError
			if errors.As(err, &se) {
				return nil, fmt.Errorf("%w: %s", ErrCheckFailed, se.Message)
			}
			return nil, fmt.Errorf("check number with Meta: %w", err)
		}
		acct.DisplayNumber = info.DisplayNumber
		acct.VerifiedName = info.VerifiedName
	}

	enc, err := s.app.Secrets.Encrypt(req.AccessToken)
	if err != nil {
		return nil, err
	}
	acct.TokenEnc = enc
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&acct).Error; err != nil {
			return err
		}
		if acct.WabaID == "" {
			return nil
		}
		// Submit the shop's message templates for Meta's review.
		return templates.QueueShopSync(ctx, s.app, tx, acct.ID.String())
	})
	if err != nil {
		if isUniqueViolation(err, "ux_channel_accounts_tenant") {
			return nil, ErrAlreadyConnected
		}
		if isUniqueViolation(err, "") {
			return nil, ErrNumberTaken
		}
		return nil, err
	}
	dto := toDTO(acct)
	return &dto, nil
}

func (s *service) List(db *gorm.DB) ([]AccountDTO, error) {
	var accts []Account
	if err := db.Order("created_at").Find(&accts).Error; err != nil {
		return nil, err
	}
	out := make([]AccountDTO, 0, len(accts))
	for _, a := range accts {
		out = append(out, toDTO(a))
	}
	return out, nil
}

func (s *service) Disconnect(db *gorm.DB, id string) error {
	if _, err := uuid.Parse(id); err != nil {
		return ErrNotFound
	}
	res := db.Where("id = ?", id).Delete(&Account{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *service) Resolve(platformDB *gorm.DB, provider, ref string) (*Route, error) {
	if admin, ok := AdminAccount(s.app); ok && provider == admin.Provider && ref == admin.ChannelRef {
		return &Route{Admin: true, Creds: admin}, nil
	}
	var acct Account
	err := platformDB.Where("provider = ? AND phone_number_id = ? AND status = ?", provider, ref, StatusActive).First(&acct).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	creds, err := s.creds(acct)
	if err != nil {
		return nil, err
	}
	return &Route{TenantID: acct.TenantID, Account: &acct, Creds: creds}, nil
}

func (s *service) Credentials(db *gorm.DB, accountID string) (channel.Account, error) {
	var acct Account
	err := db.Where("id = ?", accountID).First(&acct).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return channel.Account{}, ErrNotFound
	}
	if err != nil {
		return channel.Account{}, err
	}
	if acct.Status != StatusActive {
		return channel.Account{}, ErrNotFound
	}
	return s.creds(acct)
}

// ErrNoWaba is returned when the shop's number has no WhatsApp Business
// Account id, so it can't have templates.
var ErrNoWaba = errors.New("connect a WhatsApp number with its WhatsApp Business Account id first")

func (s *service) whatsApp(db *gorm.DB) (*Account, error) {
	var acct Account
	err := db.Where("provider = ? AND status = ?", channel.ProviderWhatsApp, StatusActive).First(&acct).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && acct.WabaID == "") {
		return nil, ErrNoWaba
	}
	return &acct, err
}

func (s *service) Templates(db *gorm.DB) ([]templates.Template, error) {
	acct, err := s.whatsApp(db)
	if err != nil {
		return nil, err
	}
	return templates.List(db, acct.WabaID)
}

func (s *service) SyncTemplates(ctx context.Context, db *gorm.DB) error {
	acct, err := s.whatsApp(db)
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		return templates.QueueShopSync(ctx, s.app, tx, acct.ID.String())
	})
}

func (s *service) creds(acct Account) (channel.Account, error) {
	token, err := s.app.Secrets.Decrypt(acct.TokenEnc)
	if err != nil {
		return channel.Account{}, fmt.Errorf("decrypt token of channel account %s: %w", acct.ID, err)
	}
	return channel.Account{Provider: acct.Provider, ChannelRef: acct.PhoneNumberID, AccessToken: token}, nil
}

// isUniqueViolation reports a unique index violation, optionally on one index.
func isUniqueViolation(err error, index string) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return false
	}
	return index == "" || pgErr.ConstraintName == index
}
