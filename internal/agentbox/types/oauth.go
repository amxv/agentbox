package types

import (
	"errors"
	"time"
)

var (
	// ErrOAuthNotFound reports an unknown, expired, spent, or revoked code or token.
	ErrOAuthNotFound = errors.New("OAuth code or token not found")
	// ErrOAuthReplay reports a reused code or refresh token; its grant is revoked.
	ErrOAuthReplay = errors.New("OAuth code or refresh token reused; grant revoked")
)

// OAuthClient is a client created by dynamic client registration. SecretHash
// is set only for a confidential client.
type OAuthClient struct {
	ID           string
	Name         string
	RedirectURIs []string
	SecretHash   string
	CreatedAt    time.Time
	ExpiresAt    time.Time
}

// OAuthGrant is one user's approval of one MCP client. It lives until it is
// revoked or goes unused for the refresh lifetime.
type OAuthGrant struct {
	ID         string `json:"id"`
	UserID     string `json:"user_id"`
	ClientID   string `json:"client_id"`
	ClientName string `json:"client_name"`
	// Label is what the user calls this connection. Nil means ClientName.
	Label      *string    `json:"label,omitempty"`
	Resource   string     `json:"resource"`
	Scopes     []string   `json:"scopes"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// OAuthCode is a one-time authorization code, stored by hash.
type OAuthCode struct {
	Hash        string
	GrantID     string
	ClientID    string
	RedirectURI string
	Resource    string
	Scopes      []string
	Challenge   string
	ExpiresAt   time.Time
}

// OAuthTokenPair is a newly issued access and refresh token, stored by hash.
type OAuthTokenPair struct {
	AccessHash       string
	AccessExpiresAt  time.Time
	RefreshHash      string
	RefreshExpiresAt time.Time
}
