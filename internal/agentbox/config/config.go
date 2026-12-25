package config

import (
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

const (
	DefaultDBPoolSize        = int32(3)
	DefaultMaxFileSizeBytes  = int64(25 * 1024 * 1024)
	DefaultSessionCookieName = "agentbox_session"
	VercelMaxPayloadBytes    = int64(4_500_000)
)

type Config struct {
	DatabaseURL          string
	DBPoolSize           int32
	AllowedOrigins       []string
	AdminKey             string
	R2AccountID          string
	R2AccessKeyID        string
	R2SecretAccessKey    string
	R2Bucket             string
	MaxFileSizeBytes     int64
	MultipartLimitBytes  int64
	Environment          string
	VercelEnvironment    string
	AutoMigrate          bool
	MaintenanceMode      bool
	MaintenanceBypassKey string
	AppPublicURL         string
	SessionCookieName    string
	SessionSecret        string
	TokenHashPepper      string
	SecureCookies        bool
	// OAuthDCRRedirectHosts adds HTTPS callback hosts that MCP assistants may
	// register dynamically, beyond the built-in Google and Meta hosts.
	OAuthDCRRedirectHosts []string
}

func LoadFromEnv() Config {
	maxFileSize := int64FromEnv("AGENTBOX_MAX_FILE_SIZE_BYTES", DefaultMaxFileSizeBytes)
	cfg := Config{
		DatabaseURL:           os.Getenv("DATABASE_URL"),
		DBPoolSize:            int32FromEnv("AGENTBOX_DB_POOL_SIZE", DefaultDBPoolSize),
		AllowedOrigins:        commaList(os.Getenv("AGENTBOX_ALLOWED_ORIGINS")),
		AdminKey:              os.Getenv("AGENTBOX_ADMIN_KEY"),
		R2AccountID:           os.Getenv("R2_ACCOUNT_ID"),
		R2AccessKeyID:         os.Getenv("R2_ACCESS_KEY_ID"),
		R2SecretAccessKey:     os.Getenv("R2_SECRET_ACCESS_KEY"),
		R2Bucket:              os.Getenv("R2_BUCKET"),
		MaxFileSizeBytes:      maxFileSize,
		MultipartLimitBytes:   multipartLimit(maxFileSize),
		Environment:           firstNonEmpty(os.Getenv("AGENTBOX_ENV"), os.Getenv("NODE_ENV")),
		VercelEnvironment:     os.Getenv("VERCEL_ENV"),
		AutoMigrate:           truthy(os.Getenv("AGENTBOX_AUTO_MIGRATE")),
		MaintenanceMode:       truthy(os.Getenv("AGENTBOX_MAINTENANCE_MODE")),
		MaintenanceBypassKey:  strings.TrimSpace(os.Getenv("AGENTBOX_MAINTENANCE_BYPASS_KEY")),
		AppPublicURL:          strings.TrimRight(os.Getenv("AGENTBOX_APP_PUBLIC_URL"), "/"),
		SessionCookieName:     firstNonEmpty(os.Getenv("AGENTBOX_SESSION_COOKIE_NAME"), DefaultSessionCookieName),
		SessionSecret:         os.Getenv("AGENTBOX_SESSION_SECRET"),
		TokenHashPepper:       os.Getenv("AGENTBOX_TOKEN_HASH_PEPPER"),
		OAuthDCRRedirectHosts: commaList(os.Getenv("AGENTBOX_OAUTH_DCR_REDIRECT_HOSTS")),
	}
	cfg.SecureCookies = cfg.IsProduction()
	if value := strings.TrimSpace(os.Getenv("AGENTBOX_SECURE_COOKIES")); value != "" {
		cfg.SecureCookies = truthy(value)
	}
	return cfg
}

// OAuthSigningKey derives the key that signs MCP access tokens from the R2
// secret, which every deployment must already have and which is always machine
// generated, so signing needs no setting of its own. The derivation is one-way.
// Replacing the R2 secret does not disconnect assistants: the database still
// accepts tokens signed with the previous key until they expire.
func (c Config) OAuthSigningKey() []byte {
	if c.R2SecretAccessKey == "" {
		return nil
	}
	mac := hmac.New(sha256.New, []byte(c.R2SecretAccessKey))
	mac.Write([]byte("agentbox oauth access token v1"))
	return mac.Sum(nil)
}

// WebPushKeys derives the key pair that identifies this deployment to push
// services, in the same way and for the same reasons as OAuthSigningKey. After
// the R2 secret is replaced, each device subscribes again when it next opens
// the dashboard.
func (c Config) WebPushKeys() (private string, public string) {
	if c.R2SecretAccessKey == "" {
		return "", ""
	}
	for counter := byte(0); ; counter++ {
		mac := hmac.New(sha256.New, []byte(c.R2SecretAccessKey))
		mac.Write([]byte("agentbox web push vapid v1"))
		mac.Write([]byte{counter})
		// About one hash in four billion is not a valid P-256 key.
		key, err := ecdh.P256().NewPrivateKey(mac.Sum(nil))
		if err == nil {
			return base64.RawURLEncoding.EncodeToString(key.Bytes()), base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
		}
	}
}

func (c Config) IsProduction() bool {
	return c.Environment == "production" || c.VercelEnvironment == "production"
}

func (c Config) IsVercel() bool {
	return os.Getenv("VERCEL") == "1" || c.VercelEnvironment != ""
}

// TrustedAppPublicURL validates and normalizes the dashboard origin used in
// public links and connector setup material. Production deployments must use
// an explicit HTTPS origin so backend request headers can never choose where
// AgentBox sends users or persists connector configuration.
func (c Config) TrustedAppPublicURL() (string, error) {
	raw := strings.TrimSpace(c.AppPublicURL)
	if raw == "" {
		if c.IsProduction() {
			return "", fmt.Errorf("AGENTBOX_APP_PUBLIC_URL is required in production")
		}
		return "", nil
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("AGENTBOX_APP_PUBLIC_URL must be an absolute dashboard origin: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("AGENTBOX_APP_PUBLIC_URL must use http or https")
	}
	if c.IsProduction() && parsed.Scheme != "https" {
		return "", fmt.Errorf("AGENTBOX_APP_PUBLIC_URL must use https in production")
	}
	if parsed.Host == "" || parsed.Hostname() == "" || parsed.User != nil {
		return "", fmt.Errorf("AGENTBOX_APP_PUBLIC_URL must include a trusted host and no user information")
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return "", fmt.Errorf("AGENTBOX_APP_PUBLIC_URL must be an origin without a path")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" || parsed.RawFragment != "" {
		return "", fmt.Errorf("AGENTBOX_APP_PUBLIC_URL must not include a query or fragment")
	}
	return parsed.Scheme + "://" + parsed.Host, nil
}

func multipartLimit(maxFileSize int64) int64 {
	if os.Getenv("VERCEL") == "1" || os.Getenv("VERCEL_ENV") != "" {
		if maxFileSize > VercelMaxPayloadBytes {
			return VercelMaxPayloadBytes
		}
	}
	return maxFileSize
}

func commaList(raw string) []string {
	parts := strings.Split(raw, ",")
	values := make([]string, 0, len(parts))
	for _, part := range parts {
		value := strings.TrimSpace(part)
		if value != "" {
			values = append(values, value)
		}
	}
	return values
}

func int32FromEnv(name string, fallback int32) int32 {
	value, err := strconv.Atoi(os.Getenv(name))
	if err != nil {
		return fallback
	}
	return int32(value)
}

func int64FromEnv(name string, fallback int64) int64 {
	value, err := strconv.ParseInt(os.Getenv(name), 10, 64)
	if err != nil {
		return fallback
	}
	return value
}

func truthy(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
