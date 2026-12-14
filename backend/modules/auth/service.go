package auth

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ChisomoM/kantemba360/backend/db"
	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/models"
	"github.com/ChisomoM/kantemba360/backend/pkg/tokens"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var (
	// ErrInvalidCredentials covers unknown email, wrong password and inactive accounts,
	// so the response doesn't reveal which accounts exist.
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrWeakPassword is returned when a password is outside 8 to 72 bytes.
	ErrWeakPassword = errors.New("password must be 8 to 72 characters")
)

// dummyHash is compared against when the email is unknown, so a failed login
// takes about as long whether or not the account exists.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("kantemba360-timing-guard"), bcrypt.DefaultCost)

// SessionIssuer starts a signed-in session for a user. The shops module uses
// it to sign the owner in right after signup.
type SessionIssuer interface {
	IssueSession(db *gorm.DB, user *models.User, meta tokens.Meta) (*LoginResponse, error)
}

// Service defines authentication operations.
//
// Login and RequestPasswordReset get the tenant-scoped *gorm.DB (shop from the
// X-Tenant header). Refresh, Logout and ResetPassword get the platform
// *gorm.DB, because the token itself says which shop it belongs to.
type Service interface {
	SessionIssuer
	Login(db *gorm.DB, email, password string, meta tokens.Meta) (*LoginResponse, error)
	Refresh(platformDB *gorm.DB, refreshToken string, meta tokens.Meta) (*LoginResponse, error)
	Logout(platformDB *gorm.DB, refreshToken string) error
	RequestPasswordReset(db *gorm.DB, email string) error
	ResetPassword(platformDB *gorm.DB, token, newPassword string) error
	// Me returns the active user with this ID in the tenant that db is scoped to.
	Me(db *gorm.DB, userID string) (*UserDTO, error)
}

type service struct {
	app *global.App
}

// NewService creates a new auth service.
func NewService(app *global.App) Service {
	return &service{app: app}
}

// NormalizeEmail lower-cases and trims an email address.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// ValidatePassword checks the length rules (bcrypt ignores bytes past 72).
func ValidatePassword(password string) error {
	if len(password) < 8 || len(password) > 72 {
		return ErrWeakPassword
	}
	return nil
}

// HashPassword returns a bcrypt hash.
func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(b), err
}

// Login authenticates a user by email and password within the tenant of db.
func (s *service) Login(db *gorm.DB, email, password string, meta tokens.Meta) (*LoginResponse, error) {
	var user models.User
	err := db.Where("email = ?", NormalizeEmail(email)).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil || !user.IsActive {
		s.app.Logger.Infow("Login rejected", "user_id", user.ID, "tenant_id", user.TenantID)
		return nil, ErrInvalidCredentials
	}
	return s.IssueSession(db, &user, meta)
}

// IssueSession creates a refresh-token session and an access token for user.
// db may be tenant-scoped or a transaction; the session row is written to the
// same connection so signup stays atomic.
func (s *service) IssueSession(db *gorm.DB, user *models.User, meta tokens.Meta) (*LoginResponse, error) {
	tenantID := user.TenantID
	refresh, err := tokens.Issue(db.Session(&gorm.Session{NewDB: true}), tokens.Subject{
		Type: models.SubjectUser, ID: user.ID, TenantID: &tenantID,
	}, s.app.Config.RefreshTokenTTL, meta)
	if err != nil {
		return nil, fmt.Errorf("issue refresh token: %w", err)
	}
	access, err := s.accessToken(user)
	if err != nil {
		return nil, err
	}
	return &LoginResponse{
		AccessToken:  access,
		RefreshToken: refresh,
		TokenType:    "Bearer",
		ExpiresIn:    int64(s.app.Config.AccessTokenTTL.Seconds()),
		User:         toUserDTO(user),
	}, nil
}

// Refresh rotates a refresh token and returns a new access token.
func (s *service) Refresh(platformDB *gorm.DB, refreshToken string, meta tokens.Meta) (*LoginResponse, error) {
	subject, newRefresh, err := tokens.Rotate(platformDB, refreshToken, s.app.Config.RefreshTokenTTL, meta)
	if errors.Is(err, tokens.ErrInvalid) {
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	if subject.Type != models.SubjectUser || subject.TenantID == nil {
		_ = tokens.Revoke(platformDB, newRefresh)
		return nil, ErrInvalidCredentials
	}

	user, err := s.activeUser(platformDB, *subject.TenantID, subject.ID)
	if err != nil {
		_ = tokens.Revoke(platformDB, newRefresh)
		return nil, err
	}
	access, err := s.accessToken(user)
	if err != nil {
		return nil, err
	}
	return &LoginResponse{
		AccessToken:  access,
		RefreshToken: newRefresh,
		TokenType:    "Bearer",
		ExpiresIn:    int64(s.app.Config.AccessTokenTTL.Seconds()),
		User:         toUserDTO(user),
	}, nil
}

// Logout ends the session of a refresh token. Unknown tokens are ignored.
func (s *service) Logout(platformDB *gorm.DB, refreshToken string) error {
	if refreshToken == "" {
		return nil
	}
	return tokens.Revoke(platformDB, refreshToken)
}

// RequestPasswordReset creates a one-hour reset link and sends it by email.
// It returns nil when the email is unknown, so callers can't probe accounts.
func (s *service) RequestPasswordReset(db *gorm.DB, email string) error {
	var user models.User
	err := db.Where("email = ? AND is_active = ?", NormalizeEmail(email), true).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	link, err := passwordLink(s.app, db, &user, s.app.Config.ResetTokenTTL)
	if err != nil {
		return err
	}
	switch {
	case s.app.Email != nil:
		body := fmt.Sprintf("Someone asked to reset your KaNtemba360 password. "+
			"Open this link within %s to choose a new one:\n\n%s\n\n"+
			"If it wasn't you, you can ignore this email.", s.app.Config.ResetTokenTTL, link)
		return s.app.Email.Send(user.Email, "Reset your KaNtemba360 password", body)
	case s.app.Config.IsDevelopment():
		// No email provider yet: in development only, print the link so it can be tested.
		s.app.Logger.Infow("Password reset link (development only)", "email", user.Email, "link", link)
	default:
		s.app.Logger.Warnw("Password reset requested but no email sender is configured", "user_id", user.ID)
	}
	return nil
}

// ResetPassword sets a new password from a reset link and signs the user out
// everywhere.
func (s *service) ResetPassword(platformDB *gorm.DB, token, newPassword string) error {
	if err := ValidatePassword(newPassword); err != nil {
		return err
	}
	hashed, err := HashPassword(newPassword)
	if err != nil {
		return err
	}

	return platformDB.Transaction(func(tx *gorm.DB) error {
		var row models.PasswordResetToken
		now := time.Now()
		// Claim the token in one statement so it can only be used once.
		res := tx.Model(&models.PasswordResetToken{}).
			Where("token_hash = ? AND used_at IS NULL AND expires_at > ?", tokens.Hash(token), now).
			Update("used_at", now)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return tokens.ErrInvalid
		}
		if err := tx.Where("token_hash = ?", tokens.Hash(token)).First(&row).Error; err != nil {
			return err
		}

		upd := db.ForTenant(tx, row.TenantID).Model(&models.User{}).
			Where("id = ? AND is_active = ?", row.UserID, true).
			Update("password_hash", hashed)
		if upd.Error != nil {
			return upd.Error
		}
		if upd.RowsAffected == 0 {
			return tokens.ErrInvalid
		}
		return tokens.RevokeAll(tx, models.SubjectUser, row.UserID)
	})
}

func (s *service) activeUser(platformDB *gorm.DB, tenantID string, userID uuid.UUID) (*models.User, error) {
	var tenant models.Tenant
	if err := platformDB.Where("id = ? AND is_active = ?", tenantID, true).First(&tenant).Error; err != nil {
		return nil, ErrInvalidCredentials
	}
	var user models.User
	if err := db.ForTenant(platformDB, tenantID).
		Where("id = ? AND is_active = ?", userID, true).First(&user).Error; err != nil {
		return nil, ErrInvalidCredentials
	}
	return &user, nil
}

// accessToken creates a short-lived JWT carrying the tenant.
func (s *service) accessToken(user *models.User) (string, error) {
	now := time.Now()
	claims := jwt.MapClaims{
		"sub":       user.ID.String(),
		"email":     user.Email,
		"role_slug": user.RoleSlug,
		"tenant_id": user.TenantID,
		"typ":       "access",
		"iat":       now.Unix(),
		"exp":       now.Add(s.app.Config.AccessTokenTTL).Unix(),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(s.app.Config.JWTSecret))
}

func toUserDTO(u *models.User) UserDTO {
	return UserDTO{
		ID:        u.ID.String(),
		TenantID:  u.TenantID,
		Email:     u.Email,
		Phone:     u.Phone,
		FirstName: u.FirstName,
		LastName:  u.LastName,
		RoleSlug:  u.RoleSlug,
	}
}

func (s *service) Me(db *gorm.DB, userID string) (*UserDTO, error) {
	id, err := uuid.Parse(userID)
	if err != nil {
		return nil, ErrInvalidCredentials
	}
	var user models.User
	err = db.Where("id = ? AND is_active = ?", id, true).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}
	dto := toUserDTO(&user)
	return &dto, nil
}

// InviteTTL is how long a new team member's set-password link works.
const InviteTTL = 72 * time.Hour

// passwordLink stores a single-use token for user and returns the dashboard
// link that spends it.
func passwordLink(app *global.App, db *gorm.DB, user *models.User, ttl time.Duration) (string, error) {
	raw, hash, err := tokens.Generate()
	if err != nil {
		return "", err
	}
	row := models.PasswordResetToken{
		TenantID:  user.TenantID,
		UserID:    user.ID,
		TokenHash: hash,
		ExpiresAt: time.Now().Add(ttl),
	}
	if err := db.Session(&gorm.Session{NewDB: true}).Create(&row).Error; err != nil {
		return "", err
	}
	return fmt.Sprintf("%s/reset-password?token=%s", app.Config.DashboardURL, raw), nil
}

// Invite creates a set-password link for a new team member, emails it when
// an email sender is set up, and returns it so whoever added them can pass
// it on (for example over WhatsApp).
func Invite(app *global.App, db *gorm.DB, user *models.User, shopName, inviter string) (string, error) {
	link, err := passwordLink(app, db, user, InviteTTL)
	if err != nil {
		return "", err
	}
	if app.Email != nil {
		body := fmt.Sprintf("%s added you to %s on KaNtemba360. "+
			"Open this link within %s to choose your password and sign in:\n\n%s",
			inviter, shopName, InviteTTL, link)
		if err := app.Email.Send(user.Email, "You've been added to "+shopName+" on KaNtemba360", body); err != nil {
			app.Logger.Warnw("Invite email failed", "user_id", user.ID, "error", err)
		}
	}
	return link, nil
}
