// Package staff lets a shop owner manage who works in the shop: add people,
// change their role, turn them off and remove them. Owners can also run the
// shop from WhatsApp when their account has a WhatsApp number.
package staff

import (
	"errors"
	"strings"
	"time"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/models"
	"github.com/ChisomoM/kantemba360/backend/modules/auth"
	"github.com/ChisomoM/kantemba360/backend/modules/shops"
	"github.com/ChisomoM/kantemba360/backend/pkg/tokens"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Errors the handler shows to the user.
var (
	ErrNotFound     = errors.New("team member not found")
	ErrNameRequired = errors.New("first name is required")
	ErrBadEmail     = errors.New("enter a valid email address")
	ErrEmailTaken   = errors.New("someone in this shop already uses that email")
	ErrPhoneTaken   = errors.New("someone in this shop already uses that WhatsApp number")
	ErrBadRole      = errors.New("role must be owner or staff")
	ErrSelf         = errors.New("you can't change your own role or remove yourself")
	ErrLastOwner    = errors.New("the shop needs at least one active owner")
	ErrInactive     = errors.New("turn this member back on before sending a new link")
)

// Member is one person on the shop's team.
type Member struct {
	ID        uuid.UUID `json:"id"`
	FirstName string    `json:"first_name"`
	LastName  string    `json:"last_name"`
	Email     string    `json:"email"`
	Phone     string    `json:"phone"`
	Role      string    `json:"role"`
	IsActive  bool      `json:"is_active"`
	// Invited is true until they have set a password.
	Invited   bool      `json:"invited"`
	IsYou     bool      `json:"is_you"`
	CreatedAt time.Time `json:"created_at"`
}

// Input adds or changes a member. Nil fields are left as they are on update.
type Input struct {
	FirstName *string `json:"first_name"`
	LastName  *string `json:"last_name"`
	Email     *string `json:"email"`
	Phone     *string `json:"phone"`
	Role      *string `json:"role"`
	IsActive  *bool   `json:"is_active"`
}

// Added is a new member plus the link they use to set their password.
type Added struct {
	Member     Member `json:"member"`
	InviteLink string `json:"invite_link"`
}

// Service manages the team. Every db is tenant-scoped.
type Service interface {
	List(db *gorm.DB, me uuid.UUID) ([]Member, error)
	Add(db *gorm.DB, me uuid.UUID, in Input) (*Added, error)
	Update(db *gorm.DB, me, id uuid.UUID, in Input) (*Member, error)
	Remove(db *gorm.DB, me, id uuid.UUID) error
	Reinvite(db *gorm.DB, me, id uuid.UUID) (string, error)
}

type service struct{ app *global.App }

// NewService creates the staff service.
func NewService(app *global.App) Service { return &service{app: app} }

func toMember(u *models.User, me uuid.UUID) Member {
	m := Member{
		ID: u.ID, FirstName: u.FirstName, LastName: u.LastName, Email: u.Email,
		Role: u.RoleSlug, IsActive: u.IsActive, Invited: u.PasswordHash == "",
		IsYou: u.ID == me, CreatedAt: u.CreatedAt,
	}
	if u.Phone != nil {
		m.Phone = *u.Phone
	}
	return m
}

func (s *service) List(tx *gorm.DB, me uuid.UUID) ([]Member, error) {
	var users []models.User
	if err := tx.Order("created_at").Find(&users).Error; err != nil {
		return nil, err
	}
	out := make([]Member, 0, len(users))
	for i := range users {
		out = append(out, toMember(&users[i], me))
	}
	return out, nil
}

func validRole(r string) bool { return r == db.RoleOwner || r == db.RoleStaff }

// clean checks and normalises the fields that are set.
func clean(in *Input) error {
	if in.FirstName != nil {
		v := strings.TrimSpace(*in.FirstName)
		if v == "" {
			return ErrNameRequired
		}
		in.FirstName = &v
	}
	if in.LastName != nil {
		v := strings.TrimSpace(*in.LastName)
		in.LastName = &v
	}
	if in.Email != nil {
		v := auth.NormalizeEmail(*in.Email)
		at := strings.Index(v, "@")
		if at < 1 || !strings.Contains(v[at:], ".") || strings.ContainsAny(v, " ,;<>") {
			return ErrBadEmail
		}
		in.Email = &v
	}
	if in.Phone != nil && strings.TrimSpace(*in.Phone) != "" {
		v, err := shops.NormalizeZambianMobile(*in.Phone)
		if err != nil {
			return err
		}
		in.Phone = &v
	}
	if in.Role != nil && !validRole(*in.Role) {
		return ErrBadRole
	}
	return nil
}

// taken reports whether another member uses the email or phone.
func taken(tx *gorm.DB, except uuid.UUID, in Input) error {
	var n int64
	if in.Email != nil {
		if err := tx.Model(&models.User{}).Where("email = ? AND id <> ?", *in.Email, except).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return ErrEmailTaken
		}
	}
	if in.Phone != nil && *in.Phone != "" {
		if err := tx.Model(&models.User{}).Where("phone = ? AND id <> ?", *in.Phone, except).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return ErrPhoneTaken
		}
	}
	return nil
}

func (s *service) Add(tx *gorm.DB, me uuid.UUID, in Input) (*Added, error) {
	if in.FirstName == nil {
		return nil, ErrNameRequired
	}
	if in.Email == nil {
		return nil, ErrBadEmail
	}
	if in.Role == nil {
		r := db.RoleStaff
		in.Role = &r
	}
	if err := clean(&in); err != nil {
		return nil, err
	}
	var out *Added
	err := tx.Transaction(func(tx *gorm.DB) error {
		if err := taken(tx, uuid.Nil, in); err != nil {
			return err
		}
		var inviter models.User
		if err := tx.First(&inviter, "id = ?", me).Error; err != nil {
			return err
		}
		shop, err := shops.Current(tx)
		if err != nil {
			return err
		}
		u := models.User{
			Email: *in.Email, FirstName: *in.FirstName, RoleSlug: *in.Role, IsActive: true,
		}
		u.TenantID = inviter.TenantID
		if in.LastName != nil {
			u.LastName = *in.LastName
		}
		if in.Phone != nil && *in.Phone != "" {
			u.Phone = in.Phone
		}
		if err := tx.Create(&u).Error; err != nil {
			return err
		}
		link, err := auth.Invite(s.app, tx, &u, shop.DisplayName, strings.TrimSpace(inviter.FirstName+" "+inviter.LastName))
		if err != nil {
			return err
		}
		out = &Added{Member: toMember(&u, me), InviteLink: link}
		return nil
	})
	return out, err
}

// load finds a member, locking the row.
func load(tx *gorm.DB, id uuid.UUID) (*models.User, error) {
	var u models.User
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&u, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &u, err
}

// keepsOwner checks that removing or demoting u leaves an active owner.
func keepsOwner(tx *gorm.DB, u *models.User) error {
	if u.RoleSlug != db.RoleOwner || !u.IsActive {
		return nil
	}
	var n int64
	if err := tx.Model(&models.User{}).
		Where("role_slug = ? AND is_active AND id <> ?", db.RoleOwner, u.ID).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return ErrLastOwner
	}
	return nil
}

// signOut ends every session of the member.
func signOut(tx *gorm.DB, id uuid.UUID) error {
	return tokens.RevokeAll(tx.Session(&gorm.Session{NewDB: true}), models.SubjectUser, id)
}

func (s *service) Update(tx *gorm.DB, me, id uuid.UUID, in Input) (*Member, error) {
	if err := clean(&in); err != nil {
		return nil, err
	}
	var out Member
	err := tx.Transaction(func(tx *gorm.DB) error {
		u, err := load(tx, id)
		if err != nil {
			return err
		}
		roleChange := in.Role != nil && *in.Role != u.RoleSlug
		turnOff := in.IsActive != nil && !*in.IsActive && u.IsActive
		if id == me && (roleChange || turnOff) {
			return ErrSelf
		}
		if (roleChange && u.RoleSlug == db.RoleOwner) || turnOff {
			if err := keepsOwner(tx, u); err != nil {
				return err
			}
		}
		if err := taken(tx, id, in); err != nil {
			return err
		}
		changes := map[string]any{"updated_at": time.Now()}
		if in.FirstName != nil {
			changes["first_name"] = *in.FirstName
		}
		if in.LastName != nil {
			changes["last_name"] = *in.LastName
		}
		if in.Email != nil {
			changes["email"] = *in.Email
		}
		if in.Phone != nil {
			if *in.Phone == "" {
				changes["phone"] = nil
			} else {
				changes["phone"] = *in.Phone
			}
		}
		if in.Role != nil {
			changes["role_slug"] = *in.Role
		}
		if in.IsActive != nil {
			changes["is_active"] = *in.IsActive
		}
		if err := tx.Model(u).Updates(changes).Error; err != nil {
			return err
		}
		if turnOff {
			if err := signOut(tx, id); err != nil {
				return err
			}
		}
		fresh, err := load(tx, id)
		if err != nil {
			return err
		}
		out = toMember(fresh, me)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *service) Remove(tx *gorm.DB, me, id uuid.UUID) error {
	if id == me {
		return ErrSelf
	}
	return tx.Transaction(func(tx *gorm.DB) error {
		u, err := load(tx, id)
		if err != nil {
			return err
		}
		if err := keepsOwner(tx, u); err != nil {
			return err
		}
		if err := tx.Delete(u).Error; err != nil {
			return err
		}
		return signOut(tx, id)
	})
}

func (s *service) Reinvite(tx *gorm.DB, me, id uuid.UUID) (string, error) {
	var link string
	err := tx.Transaction(func(tx *gorm.DB) error {
		u, err := load(tx, id)
		if err != nil {
			return err
		}
		if !u.IsActive {
			return ErrInactive
		}
		var inviter models.User
		if err := tx.First(&inviter, "id = ?", me).Error; err != nil {
			return err
		}
		shop, err := shops.Current(tx)
		if err != nil {
			return err
		}
		link, err = auth.Invite(s.app, tx, u, shop.DisplayName, strings.TrimSpace(inviter.FirstName+" "+inviter.LastName))
		return err
	})
	return link, err
}
