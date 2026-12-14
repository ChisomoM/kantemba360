// Package phonelogin signs dashboard users in with a one-time code sent to
// their WhatsApp number from the KaNtemba360 admin number.
//
// The code goes as free text when the person has written to the admin
// number in the last 24 hours, and otherwise as the kt_login_code
// authentication template once Meta has approved it. Only an HMAC of the
// code is stored, and the code never goes through the job queue.
package phonelogin

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/models"
	"github.com/ChisomoM/kantemba360/backend/modules/auth"
	"github.com/ChisomoM/kantemba360/backend/modules/channels"
	"github.com/ChisomoM/kantemba360/backend/modules/shops"
	"github.com/ChisomoM/kantemba360/backend/modules/templates"
	"github.com/ChisomoM/kantemba360/backend/pkg/channel"
	"github.com/ChisomoM/kantemba360/backend/pkg/tokens"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Limits on codes.
const (
	CodeTTL     = 10 * time.Minute
	MaxAttempts = 5           // wrong tries per code
	Cooldown    = time.Minute // between codes for one person
	HourlyLimit = 5           // codes per person per hour
	sendTimeout = 15 * time.Second
)

// Errors callers show.
var (
	ErrNotSetUp     = errors.New("WhatsApp sign-in isn't set up yet; sign in with your email and password")
	ErrInvalidCode  = errors.New("that code is wrong or has expired")
	ErrCodeRequired = errors.New("enter the 6-digit code")
)

// Service sends and checks codes. db is scoped to the shop from X-Tenant.
type Service interface {
	// Request makes a code for the active user with this number and sends
	// it in the background. It returns nil whether or not the number
	// belongs to anyone, so it can't be used to find accounts.
	Request(db *gorm.DB, phone string) error
	// Login spends a code and starts a session.
	Login(db *gorm.DB, phone, code string, meta tokens.Meta) (*auth.LoginResponse, error)
}

type service struct {
	app      *global.App
	sessions auth.SessionIssuer
	now      func() time.Time
	// sent, when set, is called after each send attempt (tests).
	sent func(err error)
}

// NewService creates the service.
func NewService(app *global.App, sessions auth.SessionIssuer) Service {
	return &service{app: app, sessions: sessions, now: time.Now}
}

func (s *service) hash(userID uuid.UUID, code string) string {
	m := hmac.New(sha256.New, []byte(s.app.Config.JWTSecret))
	m.Write([]byte("login-code:" + userID.String() + ":" + code))
	return hex.EncodeToString(m.Sum(nil))
}

func newCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// findUser returns the active user with this number, or nil.
func findUser(db *gorm.DB, phone string) (*models.User, error) {
	e164, err := shops.NormalizeZambianMobile(phone)
	if err != nil {
		return nil, nil
	}
	var u models.User
	err = db.Where("phone = ? AND is_active", e164).First(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &u, err
}

func (s *service) Request(db *gorm.DB, phone string) error {
	acct, ok := channels.AdminAccount(s.app)
	if !ok {
		return ErrNotSetUp
	}
	u, err := findUser(db, phone)
	if err != nil || u == nil {
		return err
	}
	plain := db.Session(&gorm.Session{NewDB: true})
	now := s.now()

	var recent []time.Time
	if err := plain.Raw(`SELECT created_at FROM login_codes WHERE user_id = ? AND created_at > ? ORDER BY created_at DESC`,
		u.ID, now.Add(-time.Hour)).Scan(&recent).Error; err != nil {
		return err
	}
	if len(recent) >= HourlyLimit || (len(recent) > 0 && now.Sub(recent[0]) < Cooldown) {
		s.app.Logger.Infow("login code not sent: too many requests", "user_id", u.ID)
		return nil
	}

	code, err := newCode()
	if err != nil {
		return err
	}
	err = plain.Transaction(func(tx *gorm.DB) error {
		// A new code replaces any older one.
		if err := tx.Exec(`UPDATE login_codes SET used_at = ? WHERE user_id = ? AND used_at IS NULL`, now, u.ID).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO login_codes (tenant_id, user_id, code_hash, expires_at, created_at) VALUES (?, ?, ?, ?, ?)`,
			u.TenantID, u.ID, s.hash(u.ID, code), now.Add(CodeTTL), now).Error
	})
	if err != nil {
		return err
	}

	msg, err := s.message(plain, strings.TrimPrefix(*u.Phone, "+"), code)
	if err != nil || msg == nil {
		s.app.Logger.Warnw("login code not sent", "user_id", u.ID, "error", err)
		if s.sent != nil {
			s.sent(err)
		}
		return nil
	}
	// Send after answering, so the answer takes as long for a number we
	// don't know as for one we do.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
		defer cancel()
		var err error
		if adapter, ok := s.app.Channels.Get(acct.Provider); ok {
			_, err = adapter.Send(ctx, acct, *msg)
		} else {
			err = errors.New("no WhatsApp adapter")
		}
		if err != nil {
			s.app.Logger.Errorw("login code send failed", "user_id", u.ID, "error", err)
		}
		if s.sent != nil {
			s.sent(err)
		}
	}()
	return nil
}

// message picks free text inside the 24-hour window, else the approved
// template, else nil.
func (s *service) message(plain *gorm.DB, waID, code string) (*channel.OutboundMessage, error) {
	var expires *time.Time
	if err := plain.Raw(`SELECT window_expires_at FROM seller_sessions WHERE wa_id = ?`, waID).Scan(&expires).Error; err != nil {
		return nil, err
	}
	if expires != nil && expires.After(s.now()) {
		return &channel.OutboundMessage{To: waID, Type: channel.TypeText, Text: fmt.Sprintf(
			"Your KaNtemba360 sign-in code is %s. It works for %d minutes. Don't share it with anyone.",
			code, int(CodeTTL.Minutes()))}, nil
	}
	if !templates.Approved(plain, s.app.Config.WhatsAppAdminWabaID, templates.LoginCode) {
		return nil, errors.New("24-hour window closed and the login code template isn't approved")
	}
	return &channel.OutboundMessage{To: waID, Type: channel.TypeTemplate,
		Template: &channel.Template{Name: templates.LoginCode, Language: templates.Language, Code: code}}, nil
}

func (s *service) Login(db *gorm.DB, phone, code string, meta tokens.Meta) (*auth.LoginResponse, error) {
	code = strings.TrimSpace(code)
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return nil, ErrCodeRequired
	}
	if _, ok := channels.AdminAccount(s.app); !ok {
		return nil, ErrNotSetUp
	}
	u, err := findUser(db, phone)
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, ErrInvalidCode
	}
	plain := db.Session(&gorm.Session{NewDB: true})
	now := s.now()
	ok := false
	err = plain.Transaction(func(tx *gorm.DB) error {
		var row struct {
			ID       uuid.UUID
			CodeHash string
			Attempts int
		}
		res := tx.Raw(`SELECT id, code_hash, attempts FROM login_codes
			WHERE user_id = ? AND used_at IS NULL AND expires_at > ?
			ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, u.ID, now).Scan(&row)
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}
		if row.Attempts >= MaxAttempts {
			return tx.Exec(`UPDATE login_codes SET used_at = ? WHERE id = ?`, now, row.ID).Error
		}
		if hmac.Equal([]byte(row.CodeHash), []byte(s.hash(u.ID, code))) {
			ok = true
			return tx.Exec(`UPDATE login_codes SET used_at = ?, attempts = attempts + 1 WHERE id = ?`, now, row.ID).Error
		}
		return tx.Exec(`UPDATE login_codes SET attempts = attempts + 1 WHERE id = ?`, row.ID).Error
	})
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrInvalidCode
	}
	return s.sessions.IssueSession(db, u, meta)
}
