package controlhub

import (
	"errors"
	"github.com/ChisomoM/kantemba360/backend/global"
	"github.com/ChisomoM/kantemba360/backend/models"
	"time"

	"github.com/ChisomoM/kantemba360/backend/pkg/tokens"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// Service defines ControlHub operations.
type Service interface {
	LoginCompanyAdmin(db *gorm.DB, email, password string, meta tokens.Meta) (*CompanyAdminLoginResponse, error)
	RefreshToken(db *gorm.DB, refreshToken string, meta tokens.Meta) (*CompanyAdminLoginResponse, error)
	Logout(db *gorm.DB, refreshToken string) error
}

// service implements Service.
type service struct {
	app *global.App
}

// NewService creates a new ControlHub service.
func NewService(app *global.App) Service {
	return &service{app: app}
}

// LoginCompanyAdmin authenticates a company admin (platform-level) and returns a JWT.
// This is separate from tenant-level user authentication.
func (s *service) LoginCompanyAdmin(db *gorm.DB, email, password string, meta tokens.Meta) (*CompanyAdminLoginResponse, error) {
	s.app.Logger.Infof("ControlHub login attempt: %s", email)
	var admin models.CompanyAdmin

	// Query unscoped DB (platform-level, no tenant scope)
	err := db.Where("email = ?", email).First(&admin).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			s.app.Logger.Warnf("CompanyAdmin not found: %s", email)
			return nil, errors.New("invalid credentials")
		}
		s.app.Logger.Errorf("Database error during ControlHub login: %v", err)
		return nil, err
	}

	// Check if admin is active
	if !admin.IsActive {
		s.app.Logger.Warnf("CompanyAdmin account inactive: %s", email)
		return nil, errors.New("account is inactive")
	}

	// Verify password
	if err := bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte(password)); err != nil {
		s.app.Logger.Warnf("Password mismatch for CompanyAdmin: %s", email)
		return nil, errors.New("invalid credentials")
	}

	refresh, err := tokens.Issue(db, tokens.Subject{Type: models.SubjectCompanyAdmin, ID: admin.ID},
		s.app.Config.RefreshTokenTTL, meta)
	if err != nil {
		return nil, err
	}
	s.app.Logger.Infof("ControlHub login successful: %s", email)
	return s.response(&admin, refresh)
}

// RefreshToken rotates a ControlHub refresh token.
func (s *service) RefreshToken(db *gorm.DB, refreshToken string, meta tokens.Meta) (*CompanyAdminLoginResponse, error) {
	subject, newRefresh, err := tokens.Rotate(db, refreshToken, s.app.Config.RefreshTokenTTL, meta)
	if err != nil {
		return nil, errors.New("invalid refresh token")
	}
	var admin models.CompanyAdmin
	if subject.Type != models.SubjectCompanyAdmin ||
		db.Where("id = ? AND is_active = ?", subject.ID, true).First(&admin).Error != nil {
		_ = tokens.Revoke(db, newRefresh)
		return nil, errors.New("invalid refresh token")
	}
	return s.response(&admin, newRefresh)
}

// Logout ends a ControlHub session.
func (s *service) Logout(db *gorm.DB, refreshToken string) error {
	if refreshToken == "" {
		return nil
	}
	return tokens.Revoke(db, refreshToken)
}

func (s *service) response(admin *models.CompanyAdmin, refresh string) (*CompanyAdminLoginResponse, error) {
	token, err := s.generateControlHubJWT(admin)
	if err != nil {
		return nil, err
	}
	return &CompanyAdminLoginResponse{
		Token:        token,
		RefreshToken: refresh,
		ExpiresIn:    int64(s.app.Config.AccessTokenTTL.Seconds()),
		Email:        admin.Email,
		Role:         "controlhub",
		UserType:     "controlhub_admin",
	}, nil
}

// generateControlHubJWT creates a JWT for platform-level access.
func (s *service) generateControlHubJWT(admin *models.CompanyAdmin) (string, error) {
	claims := jwt.MapClaims{
		"sub":       admin.ID.String(),
		"email":     admin.Email,
		"role":      "controlhub",       // Platform-level role
		"level":     "company_admin",    // Access level
		"user_type": "controlhub_admin", // Explicit type for frontend
		"typ":       "access",
		"iat":       time.Now().Unix(),
		"exp":       time.Now().Add(s.app.Config.AccessTokenTTL).Unix(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(s.app.Config.JWTSecret))
}
