package oauth

import (
	"context"
	"errors"
	"time"

	"agentbox/internal/agentbox/types"
)

var (
	errNotFound       = errors.New("OAuth client or grant not found")
	errInvalidRequest = errors.New("invalid OAuth request")
	errRateLimited    = errors.New("OAuth rate limit reached")
	errUnavailable    = errors.New("OAuth state unavailable")
)

// Store keeps every piece of OAuth state in the agentbox database. Secrets
// never reach it: codes and tokens arrive as SHA-256 hashes, and a dynamic
// client's secret only as its hash.
type Store interface {
	CreateOAuthClient(ctx context.Context, client types.OAuthClient) error
	// FindOAuthClient returns nil when the client is unknown or expired.
	FindOAuthClient(ctx context.Context, id string, now time.Time) (*types.OAuthClient, error)
	CountOAuthClientsSince(ctx context.Context, since time.Time) (int, error)
	// CreateOAuthGrant stores a user's approval and its one-time authorization code.
	CreateOAuthGrant(ctx context.Context, grant types.OAuthGrant, code types.OAuthCode) error
	// FindOAuthCode returns an unconsumed, unexpired code of an active grant, or nils.
	FindOAuthCode(ctx context.Context, codeHash string, now time.Time) (*types.OAuthCode, *types.OAuthGrant, error)
	// RedeemOAuthCode consumes the code and stores the first token pair. A code
	// presented twice revokes its grant and returns types.ErrOAuthReplay.
	RedeemOAuthCode(ctx context.Context, codeHash string, tokens types.OAuthTokenPair, now time.Time) error
	// RotateOAuthRefresh spends a refresh token, stores the next pair, and renews
	// the grant until tokens.RefreshExpiresAt. Reuse within grace of the first
	// use is allowed; later reuse revokes the grant and returns types.ErrOAuthReplay.
	RotateOAuthRefresh(ctx context.Context, refreshHash string, clientID string, resource string, tokens types.OAuthTokenPair, now time.Time, grace time.Duration) (*types.OAuthGrant, error)
	// RevokeOAuthToken revokes the grant of an access or refresh token issued to clientID.
	RevokeOAuthToken(ctx context.Context, tokenHash string, clientID string) error
}
