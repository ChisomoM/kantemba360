package config

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

// Config holds all configuration for the KaNtemba360 backend (api, worker and migrate).
// Designed for simplicity: ~15 required vars for a working backend.
// Extended config (AI, OAuth, etc.) can be added as needed per project.
type Config struct {
	// Application
	Port string
	Env  string

	// Multi-tenancy
	MultiTenantEnabled bool
	DefaultTenantSlug  string

	// Database
	DBHost     string
	DBPort     string
	DBUsername string
	DBPassword string
	DBName     string

	// Connection pool tuning
	DBPoolMaxOpen int
	DBPoolMaxIdle int

	// CORS
	CORSAllowedOrigins string // Comma-separated, e.g., "http://localhost:3000,http://localhost:5173"

	// JWT and sessions
	JWTSecret       string
	AccessTokenTTL  time.Duration // short-lived JWT, default 15m
	RefreshTokenTTL time.Duration // opaque refresh token, default 30 days
	ResetTokenTTL   time.Duration // password reset link, default 1h

	// SecretsKey is a base64-encoded 32-byte key used to encrypt secrets at
	// rest (for example each shop's WhatsApp access token). See pkg/secrets.
	SecretsKey string

	// DashboardURL is the seller dashboard's public address, used in links
	// that the API sends out (password reset).
	DashboardURL string

	// AuthRateLimit is requests per minute per IP on sign-in and signup
	// routes (AUTH_RATE_LIMIT, default 10). 0 turns the limit off.
	AuthRateLimit int

	// WhatsApp Cloud API (see docs/WHATSAPP_SETUP.md).
	WhatsAppVerifyToken string // you choose it; Meta echoes it when you save the webhook URL
	WhatsAppAppSecret   string // Meta app secret; signs every webhook (X-Hub-Signature-256)
	WhatsAppGraphURL    string // defaults to https://graph.facebook.com; tests point it at a mock
	WhatsAppAPIVersion  string // Graph API version, e.g. v24.0
	// The one KaNtemba360 admin number shop owners message (the seller bot).
	// Optional: leave both empty to run without it.
	WhatsAppAdminPhoneNumberID string
	WhatsAppAdminAccessToken   string
	// WhatsAppAdminWabaID is the WhatsApp Business Account of the admin
	// number. Its message templates let the seller bot reach owners after
	// 24 hours of silence.
	WhatsAppAdminWabaID string

	// Mobile money payments. The gateway isn't chosen yet, so only "mock"
	// exists (see pkg/payments/mock.go for how it decides outcomes).
	PaymentProvider         string        // PAYMENT_PROVIDER, default mock
	PaymentTimeout          time.Duration // PAYMENT_TIMEOUT: how long a prompt waits for the customer, default 3m
	PaymentPollEvery        time.Duration // PAYMENT_POLL_EVERY: how often we ask the gateway, default 10s
	MockPaymentSecret       string        // MOCK_PAYMENT_SECRET signs mock callbacks
	MockPaymentApproveAfter time.Duration // MOCK_PAYMENT_APPROVE_AFTER, default 5s
	// AllowMockPayments lets APP_ENV=production run with the mock provider
	// (ALLOW_MOCK_PAYMENTS). Only for a test server: the mock marks orders
	// paid without any money moving.
	AllowMockPayments bool

	// AI shop assistant. With no key, free text gets the menu instead.
	AnthropicAPIKey string // ANTHROPIC_API_KEY
	AIModel         string // AI_MODEL, default claude-haiku-5-5
	// AI_SHOP_TURNS_PER_DAY caps assistant answers per shop per day (default
	// 500) and AI_CUSTOMER_TURNS_PER_HOUR the messages one customer may send
	// the assistant in an hour (default 30). Past either, free text gets the
	// menu. 0 turns a cap off.
	AIShopTurnsPerDay      int
	AICustomerTurnsPerHour int

	// APIRateLimit is requests per minute per IP on the signed-in API
	// (API_RATE_LIMIT, default 600; 0 turns it off).
	APIRateLimit int
	// AlertEmail gets an email when background jobs fail for good (ALERT_EMAIL).
	AlertEmail string

	// Email (optional, provide interface implementation or leave empty)
	SMTPHost      string
	SMTPPort      string
	SMTPUsername  string
	SMTPPassword  string
	SMTPFromEmail string

	// File upload (optional, provide interface implementation or leave empty)
	// Can be MinIO, S3, local filesystem, etc.
	FileStorageType string // "local" (the default) keeps files on disk; others are not built yet
	// FileStorageDir is where "local" storage keeps files (FILE_STORAGE_DIR).
	FileStorageDir string
	// PublicBaseURL is the API's public https address (PUBLIC_BASE_URL), used
	// to build links to stored files. WhatsApp fetches product photos from it.
	PublicBaseURL  string
	MinioURL       string
	MinioBucket    string
	MinioAccessKey string
	MinioSecretKey string
	MinioPublicURL string
}

// Load reads configuration from environment variables.
func Load() (*Config, error) {
	// Load .env file if it exists (for local dev)
	if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
		log.Printf("Warning: .env file not found or error reading it: %v", err)
	}

	cfg := &Config{
		Port:               getEnv("APP_PORT", "8080"),
		Env:                getEnv("APP_ENV", "development"),
		MultiTenantEnabled: getEnvBool("MULTI_TENANT_ENABLED", true),
		DefaultTenantSlug:  getEnv("DEFAULT_TENANT_SLUG", "default"),
		DBHost:             getEnv("DB_HOST", "localhost"),
		DBPort:             getEnv("DB_PORT", "5432"),
		DBUsername:         getEnv("DB_USERNAME", "postgres"),
		DBPassword:         getEnv("DB_PASSWORD", ""),
		DBName:             getEnv("DB_NAME", "kantemba360"),
		DBPoolMaxOpen:      getEnvInt("DB_POOL_MAX_OPEN", 25),
		DBPoolMaxIdle:      getEnvInt("DB_POOL_MAX_IDLE", 5),
		CORSAllowedOrigins: getEnv("CORS_ALLOWED_ORIGINS", "http://localhost:3000,http://localhost:5173"),
		JWTSecret:          getEnv("JWT_SECRET", "your-secret-key-change-in-production"),
		AccessTokenTTL:     getEnvDuration("ACCESS_TOKEN_TTL", 15*time.Minute),
		RefreshTokenTTL:    getEnvDuration("REFRESH_TOKEN_TTL", 30*24*time.Hour),
		ResetTokenTTL:      getEnvDuration("RESET_TOKEN_TTL", time.Hour),
		SecretsKey:         getEnv("SECRETS_KEY", ""),
		DashboardURL:       strings.TrimRight(getEnv("DASHBOARD_URL", "http://localhost:5173"), "/"),
		AuthRateLimit:      getEnvInt("AUTH_RATE_LIMIT", 10),
		SMTPHost:           getEnv("SMTP_HOST", ""),

		WhatsAppVerifyToken:        getEnv("WHATSAPP_VERIFY_TOKEN", ""),
		WhatsAppAppSecret:          getEnv("WHATSAPP_APP_SECRET", ""),
		WhatsAppGraphURL:           getEnv("WHATSAPP_GRAPH_URL", "https://graph.facebook.com"),
		WhatsAppAPIVersion:         getEnv("WHATSAPP_API_VERSION", "v24.0"),
		WhatsAppAdminPhoneNumberID: getEnv("WHATSAPP_ADMIN_PHONE_NUMBER_ID", ""),
		WhatsAppAdminAccessToken:   getEnv("WHATSAPP_ADMIN_ACCESS_TOKEN", ""),
		WhatsAppAdminWabaID:        getEnv("WHATSAPP_ADMIN_WABA_ID", ""),
		PaymentProvider:            getEnv("PAYMENT_PROVIDER", "mock"),
		PaymentTimeout:             getEnvDuration("PAYMENT_TIMEOUT", 3*time.Minute),
		PaymentPollEvery:           getEnvDuration("PAYMENT_POLL_EVERY", 10*time.Second),
		MockPaymentSecret:          getEnv("MOCK_PAYMENT_SECRET", ""),
		MockPaymentApproveAfter:    getEnvDuration("MOCK_PAYMENT_APPROVE_AFTER", 5*time.Second),
		AllowMockPayments:          getEnv("ALLOW_MOCK_PAYMENTS", "") == "true",
		AnthropicAPIKey:            getEnv("ANTHROPIC_API_KEY", ""),
		AIModel:                    getEnv("AI_MODEL", "claude-haiku-5-5"),
		AIShopTurnsPerDay:          getEnvInt("AI_SHOP_TURNS_PER_DAY", 500),
		AICustomerTurnsPerHour:     getEnvInt("AI_CUSTOMER_TURNS_PER_HOUR", 30),
		APIRateLimit:               getEnvInt("API_RATE_LIMIT", 600),
		AlertEmail:                 getEnv("ALERT_EMAIL", ""),
		SMTPPort:                   getEnv("SMTP_PORT", ""),
		SMTPUsername:               getEnv("SMTP_USERNAME", ""),
		SMTPPassword:               getEnv("SMTP_PASSWORD", ""),
		SMTPFromEmail:              getEnv("SMTP_FROM_EMAIL", ""),
		FileStorageType:            getEnv("FILE_STORAGE_TYPE", "local"),
		FileStorageDir:             getEnv("FILE_STORAGE_DIR", "./data/files"),
		PublicBaseURL:              strings.TrimRight(getEnv("PUBLIC_BASE_URL", "http://localhost:8080"), "/"),
		MinioURL:                   getEnv("MINIO_URL", ""),
		MinioBucket:                getEnv("MINIO_BUCKET", ""),
		MinioAccessKey:             getEnv("MINIO_ACCESS_KEY", ""),
		MinioSecretKey:             getEnv("MINIO_SECRET_KEY", ""),
		MinioPublicURL:             getEnv("MINIO_PUBLIC_URL", ""),
	}

	return cfg, nil
}

// Validate checks that required configuration is present.
func (c *Config) Validate() error {
	required := []string{
		"DBHost", "DBPort", "DBName", "JWTSecret", "SecretsKey",
	}

	var missing []string
	for _, field := range required {
		switch field {
		case "DBHost":
			if c.DBHost == "" {
				missing = append(missing, "DB_HOST")
			}
		case "DBPort":
			if c.DBPort == "" {
				missing = append(missing, "DB_PORT")
			}
		case "DBName":
			if c.DBName == "" {
				missing = append(missing, "DB_NAME")
			}
		case "JWTSecret":
			if c.JWTSecret == "" || c.JWTSecret == "your-secret-key-change-in-production" {
				missing = append(missing, "JWT_SECRET (must be set to a secure value)")
			}
		case "SecretsKey":
			if c.SecretsKey == "" {
				missing = append(missing, "SECRETS_KEY (base64 of 32 random bytes: openssl rand -base64 32)")
			}
		}
	}

	if len(missing) > 0 {
		return fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
	}
	if (c.WhatsAppAdminPhoneNumberID == "") != (c.WhatsAppAdminAccessToken == "") {
		return fmt.Errorf("set both WHATSAPP_ADMIN_PHONE_NUMBER_ID and WHATSAPP_ADMIN_ACCESS_TOKEN, or neither")
	}
	if len(c.JWTSecret) < 32 {
		return fmt.Errorf("JWT_SECRET must be at least 32 characters (openssl rand -base64 48)")
	}
	if c.Env == "production" {
		if !strings.HasPrefix(c.PublicBaseURL, "https://") {
			return fmt.Errorf("PUBLIC_BASE_URL must be an https address in production (WhatsApp fetches product photos from it)")
		}
		if (c.PaymentProvider == "" || c.PaymentProvider == "mock") && !c.AllowMockPayments {
			return fmt.Errorf("PAYMENT_PROVIDER is mock, which marks orders paid without money moving; set ALLOW_MOCK_PAYMENTS=true only on a test server")
		}
		if c.MockPaymentSecret == "change-me" {
			return fmt.Errorf("MOCK_PAYMENT_SECRET is still the example value; set a long random string")
		}
	}

	return nil
}

// getEnv gets an environment variable with a default.
func getEnv(key, defaultVal string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultVal
}

// DatabaseURL returns a postgres:// URL for drivers that need one (pgx, River).
func (c *Config) DatabaseURL() string {
	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=%s",
		urlEscape(c.DBUsername), urlEscape(c.DBPassword), c.DBHost, c.DBPort, c.DBName, getEnv("DB_SSLMODE", "disable"))
}

// IsDevelopment reports whether the app runs in the development environment.
func (c *Config) IsDevelopment() bool {
	return c.Env == "development"
}

func urlEscape(s string) string {
	return strings.NewReplacer("%", "%25", ":", "%3A", "@", "%40", "/", "%2F", "?", "%3F", "#", "%23").Replace(s)
}

// getEnvDuration gets a duration (e.g. "15m", "720h") with a default.
func getEnvDuration(key string, defaultVal time.Duration) time.Duration {
	val := os.Getenv(key)
	if val == "" {
		return defaultVal
	}
	d, err := time.ParseDuration(val)
	if err != nil || d <= 0 {
		return defaultVal
	}
	return d
}

// getEnvBool gets a boolean environment variable with a default.
func getEnvBool(key string, defaultVal bool) bool {
	val := os.Getenv(key)
	if val == "" {
		return defaultVal
	}
	b, err := strconv.ParseBool(val)
	if err != nil {
		return defaultVal
	}
	return b
}

// getEnvInt gets an integer environment variable with a default.
func getEnvInt(key string, defaultVal int) int {
	val := os.Getenv(key)
	if val == "" {
		return defaultVal
	}
	i, err := strconv.Atoi(val)
	if err != nil {
		return defaultVal
	}
	return i
}
