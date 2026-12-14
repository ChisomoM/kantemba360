// Package tokens manages refresh-token sessions and one-time tokens.
//
// Tokens are 32 random bytes, base64url encoded; the database keeps only
// their SHA-256, so a leaked database can't be used to sign in. Every
// function here takes the unscoped (platform) *gorm.DB, because a refresh
// request doesn't know its tenant until the token is looked up.
package tokens

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"

	"github.com/ChisomoM/kantemba360/backend/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrInvalid means the token is unknown, expired, or already used.
var ErrInvalid = errors.New("tokens: invalid or expired token")

// Generate returns a new random token and its hash.
func Generate() (raw, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(b)
	return raw, Hash(raw), nil
}

// Hash returns the stored form of a token.
func Hash(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// Meta is request information kept with a session, for the user's own review.
type Meta struct {
	UserAgent string
	IPAddress string
}

// Subject identifies who a session belongs to.
type Subject struct {
	Type     string // models.SubjectUser or models.SubjectCompanyAdmin
	ID       uuid.UUID
	TenantID *string
}

// Issue starts a new session and returns the raw refresh token.
func Issue(db *gorm.DB, s Subject, ttl time.Duration, meta Meta) (string, error) {
	raw, hash, err := Generate()
	if err != nil {
		return "", err
	}
	row := models.RefreshToken{
		SubjectType: s.Type,
		SubjectID:   s.ID,
		TenantID:    s.TenantID,
		TokenHash:   hash,
		ExpiresAt:   time.Now().Add(ttl),
		UserAgent:   truncate(meta.UserAgent, 512),
		IPAddress:   truncate(meta.IPAddress, 64),
	}
	if err := db.Create(&row).Error; err != nil {
		return "", err
	}
	return raw, nil
}

// Rotate exchanges a refresh token for a new one and returns the session's
// subject. Presenting a token that was already rotated is treated as theft:
// every session of that subject is revoked and ErrInvalid is returned.
func Rotate(db *gorm.DB, raw string, ttl time.Duration, meta Meta) (Subject, string, error) {
	var subject Subject
	var newRaw string
	reused := false

	err := db.Transaction(func(tx *gorm.DB) error {
		var current models.RefreshToken
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("token_hash = ?", Hash(raw)).First(&current).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrInvalid
			}
			return err
		}
		subject = Subject{Type: current.SubjectType, ID: current.SubjectID, TenantID: current.TenantID}

		if current.RevokedAt != nil {
			reused = current.ReplacedByID != nil
			return ErrInvalid
		}
		if time.Now().After(current.ExpiresAt) {
			return ErrInvalid
		}

		var hash string
		var err error
		newRaw, hash, err = Generate()
		if err != nil {
			return err
		}
		next := models.RefreshToken{
			SubjectType: current.SubjectType,
			SubjectID:   current.SubjectID,
			TenantID:    current.TenantID,
			TokenHash:   hash,
			ExpiresAt:   time.Now().Add(ttl),
			UserAgent:   truncate(meta.UserAgent, 512),
			IPAddress:   truncate(meta.IPAddress, 64),
		}
		if err := tx.Create(&next).Error; err != nil {
			return err
		}
		now := time.Now()
		return tx.Model(&models.RefreshToken{}).Where("id = ?", current.ID).
			Updates(map[string]any{"revoked_at": now, "replaced_by_id": next.ID}).Error
	})

	if reused {
		// Outside the failed transaction, so the revocation sticks.
		if rerr := RevokeAll(db, subject.Type, subject.ID); rerr != nil {
			return Subject{}, "", rerr
		}
	}
	if err != nil {
		return Subject{}, "", err
	}
	return subject, newRaw, nil
}

// Revoke ends one session. Unknown tokens are ignored.
func Revoke(db *gorm.DB, raw string) error {
	return db.Model(&models.RefreshToken{}).
		Where("token_hash = ? AND revoked_at IS NULL", Hash(raw)).
		Update("revoked_at", time.Now()).Error
}

// RevokeAll ends every session of a subject (password reset, suspected theft).
func RevokeAll(db *gorm.DB, subjectType string, subjectID uuid.UUID) error {
	return db.Model(&models.RefreshToken{}).
		Where("subject_type = ? AND subject_id = ? AND revoked_at IS NULL", subjectType, subjectID).
		Update("revoked_at", time.Now()).Error
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
