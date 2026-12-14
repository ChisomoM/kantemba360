package shops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"strings"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/models"
	"github.com/ChisomoM/kantemba360/backend/modules/auth"
	"github.com/ChisomoM/kantemba360/backend/pkg/tokens"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

// Permissions this module adds to the RBAC catalogue.
var Permissions = []string{"shops.view", "shops.update"}

// ShopCreatedJob is queued in the signup transaction. Later phases use it to
// send the welcome message and start WhatsApp onboarding.
type ShopCreatedJob struct {
	TenantID string `json:"tenant_id"`
	ShopID   string `json:"shop_id"`
	OwnerID  string `json:"owner_id"`
}

// Kind names the job in the queue.
func (ShopCreatedJob) Kind() string { return "shops.shop_created" }

// Service defines shop operations.
type Service interface {
	// Signup creates the tenant, its roles, the shop and the owner in one
	// transaction, then signs the owner in.
	Signup(ctx context.Context, platformDB *gorm.DB, req SignupRequest, meta tokens.Meta) (*SignupResponse, error)
	// Get returns the shop of the tenant that db is scoped to.
	Get(db *gorm.DB) (*ShopDTO, error)
	// Update changes the shop profile of the tenant that db is scoped to.
	Update(db *gorm.DB, req UpdateRequest) (*ShopDTO, error)
}

type service struct {
	app      *global.App
	sessions auth.SessionIssuer
}

// NewService creates the shops service.
func NewService(app *global.App, sessions auth.SessionIssuer) Service {
	return &service{app: app, sessions: sessions}
}

type validSignup struct {
	shopName, slug, first, last, email, phone, password, tpin, branch string
}

func validateSignup(req SignupRequest) (*validSignup, error) {
	v := &validSignup{
		shopName: strings.TrimSpace(req.ShopName),
		first:    strings.TrimSpace(req.FirstName),
		last:     strings.TrimSpace(req.LastName),
		email:    auth.NormalizeEmail(req.Email),
		password: req.Password,
		tpin:     strings.TrimSpace(req.TPIN),
		branch:   strings.TrimSpace(req.BranchCode),
	}
	if v.shopName == "" || len(v.shopName) > 120 {
		return nil, ErrShopNameRequired
	}
	v.slug = strings.ToLower(strings.TrimSpace(req.Slug))
	if v.slug == "" {
		v.slug = Slugify(v.shopName)
	}
	if err := ValidateSlug(v.slug); err != nil {
		return nil, err
	}
	if addr, err := mail.ParseAddress(v.email); err != nil || addr.Address != v.email {
		return nil, ErrInvalidEmail
	}
	phone, err := NormalizeZambianMobile(req.Phone)
	if err != nil {
		return nil, err
	}
	v.phone = phone
	if err := auth.ValidatePassword(v.password); err != nil {
		return nil, err
	}
	if err := ValidateTPIN(v.tpin); err != nil {
		return nil, err
	}
	return v, nil
}

func (s *service) Signup(ctx context.Context, platformDB *gorm.DB, req SignupRequest, meta tokens.Meta) (*SignupResponse, error) {
	v, err := validateSignup(req)
	if err != nil {
		return nil, err
	}
	hash, err := auth.HashPassword(v.password)
	if err != nil {
		return nil, err
	}

	var shop Shop
	var owner models.User
	err = platformDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var taken int64
		if err := tx.Model(&models.Tenant{}).Where("slug = ?", v.slug).Count(&taken).Error; err != nil {
			return err
		}
		if taken > 0 {
			return ErrSlugTaken
		}

		tenant := models.Tenant{Name: v.shopName, Slug: v.slug, IsActive: true}
		if err := tx.Create(&tenant).Error; err != nil {
			return err
		}
		tenantID := tenant.ID.String()

		if err := db.SeedDefaultRoles(tx, tenantID, s.app.Logger, s.app.Permissions...); err != nil {
			return fmt.Errorf("seed roles: %w", err)
		}

		scoped := db.ForTenant(tx, tenantID)
		shop = Shop{
			DisplayName:  v.shopName,
			Slug:         v.slug,
			Currency:     "ZMW",
			ContactPhone: v.phone,
			TPIN:         v.tpin,
			BranchCode:   v.branch,
			Status:       StatusActive,
		}
		if err := scoped.Create(&shop).Error; err != nil {
			return err
		}

		phone := v.phone
		owner = models.User{
			Email:        v.email,
			Phone:        &phone,
			PasswordHash: hash,
			FirstName:    v.first,
			LastName:     v.last,
			IsActive:     true,
			RoleSlug:     db.RoleOwner,
		}
		if err := scoped.Create(&owner).Error; err != nil {
			return err
		}

		if s.app.Queue != nil {
			job := ShopCreatedJob{TenantID: tenantID, ShopID: shop.ID.String(), OwnerID: owner.ID.String()}
			if err := s.app.Queue.EnqueueTx(ctx, tx, job, nil); err != nil {
				return fmt.Errorf("enqueue shop_created: %w", err)
			}
		}
		return nil
	})
	if isUniqueViolation(err) {
		// Two signups raced for the same link.
		return nil, ErrSlugTaken
	}
	if err != nil {
		return nil, err
	}

	// Load the stored row so defaults (hours, delivery options) come back filled.
	if err := db.ForTenant(platformDB, shop.TenantID).First(&shop, "id = ?", shop.ID).Error; err != nil {
		return nil, err
	}

	session, err := s.sessions.IssueSession(platformDB, &owner, meta)
	if err != nil {
		return nil, fmt.Errorf("issue session: %w", err)
	}
	return &SignupResponse{Shop: toDTO(shop), Session: session}, nil
}

func (s *service) Get(db *gorm.DB) (*ShopDTO, error) {
	var shop Shop
	if err := db.First(&shop).Error; err != nil {
		return nil, err
	}
	dto := toDTO(shop)
	return &dto, nil
}

func (s *service) Update(db *gorm.DB, req UpdateRequest) (*ShopDTO, error) {
	var shop Shop
	if err := db.First(&shop).Error; err != nil {
		return nil, err
	}
	updates := map[string]any{}
	if req.DisplayName != nil {
		name := strings.TrimSpace(*req.DisplayName)
		if name == "" || len(name) > 120 {
			return nil, ErrShopNameRequired
		}
		updates["display_name"] = name
	}
	if req.ContactPhone != nil {
		phone, err := NormalizeZambianMobile(*req.ContactPhone)
		if err != nil {
			return nil, err
		}
		updates["contact_phone"] = phone
	}
	if req.Description != nil {
		updates["description"] = strings.TrimSpace(*req.Description)
	}
	if req.AcceptingOrders != nil {
		updates["accepting_orders"] = *req.AcceptingOrders
	}
	for col, raw := range map[string]*json.RawMessage{"hours": req.Hours, "delivery_options": req.DeliveryOptions} {
		if raw == nil {
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal(*raw, &obj); err != nil || obj == nil {
			return nil, ErrInvalidJSON
		}
		updates[col] = string(*raw)
	}
	if req.DeliveryOptions != nil {
		var d DeliveryOptions
		if err := json.Unmarshal(*req.DeliveryOptions, &d); err != nil {
			return nil, ErrInvalidJSON
		}
		if d.DeliveryFeeNgwee < 0 || d.DeliveryFeeNgwee > 100_000_00 {
			return nil, ErrBadDeliveryFee
		}
		b, _ := json.Marshal(d) // keep only the fields we know
		updates["delivery_options"] = string(b)
	}
	if req.TPIN != nil {
		tpin := strings.TrimSpace(*req.TPIN)
		if err := ValidateTPIN(tpin); err != nil {
			return nil, err
		}
		updates["tpin"] = tpin
	}
	if req.BranchCode != nil {
		updates["branch_code"] = strings.TrimSpace(*req.BranchCode)
	}
	if len(updates) > 0 {
		if err := db.Model(&shop).Updates(updates).Error; err != nil {
			return nil, err
		}
		if err := db.First(&shop, "id = ?", shop.ID).Error; err != nil {
			return nil, err
		}
	}
	dto := toDTO(shop)
	return &dto, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// IsValidationError reports whether err is a problem with the request.
func IsValidationError(err error) bool {
	for _, target := range []error{
		ErrShopNameRequired, ErrInvalidSlug, ErrReservedSlug, ErrInvalidPhone,
		ErrInvalidEmail, ErrInvalidTPIN, ErrInvalidJSON, ErrBadDeliveryFee, auth.ErrWeakPassword,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}
