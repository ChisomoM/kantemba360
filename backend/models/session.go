package models

import (
	"time"

	"github.com/google/uuid"
)

// Subject types for refresh tokens.
const (
	SubjectUser         = "user"          // a shop user; TenantID is set
	SubjectCompanyAdmin = "company_admin" // a ControlHub operator; TenantID is nil
)

// RefreshToken is one sign-in session. Only the SHA-256 of the token is stored.
// Each use rotates it: the old row is revoked and points at its replacement.
type RefreshToken struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	CreatedAt    time.Time
	SubjectType  string
	SubjectID    uuid.UUID `gorm:"type:uuid"`
	TenantID     *string   `gorm:"type:uuid"`
	TokenHash    string
	ExpiresAt    time.Time
	RevokedAt    *time.Time
	ReplacedByID *uuid.UUID `gorm:"type:uuid"`
	UserAgent    string
	IPAddress    string
}

// PasswordResetToken is a one-time link sent to a user who forgot their password.
type PasswordResetToken struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	CreatedAt time.Time
	TenantID  string    `gorm:"type:uuid"`
	UserID    uuid.UUID `gorm:"type:uuid"`
	TokenHash string
	ExpiresAt time.Time
	UsedAt    *time.Time
}
