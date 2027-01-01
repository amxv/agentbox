package service

import (
	"context"
	"log"
	"strings"
	"time"

	"agentbox/internal/agentbox/oauth"
	"agentbox/internal/agentbox/types"
)

// oauthUseInterval is how far behind the recorded last use of an assistant may
// be. Assistants make many calls in a row, and most of them need no write.
const oauthUseInterval = 5 * time.Minute

// OAuthStore is the repository the built-in OAuth server keeps its state in.
func (s *Service) OAuthStore() oauth.Store { return s.repo }

// AuthenticateOAuthAccessToken maps an access token issued for resource to the
// user it acts for. Unknown, expired, revoked, or foreign tokens return nil.
// The assistant is scoped like the connector API keys it replaces. recordUse
// says that the request does something for the user, unlike a handshake, so it
// counts as the last use that the user sees.
func (s *Service) AuthenticateOAuthAccessToken(ctx context.Context, token string, resource string, recordUse bool) (*types.AuthContext, error) {
	hash, ok := oauth.HashAccessToken(strings.TrimSpace(token))
	if !ok {
		return nil, nil
	}
	grant, user, err := s.repo.FindOAuthAccessToken(ctx, hash, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	if grant == nil || user == nil || grant.Resource != resource {
		return nil, nil
	}
	if now := time.Now().UTC(); recordUse && (grant.LastUsedAt == nil || now.Sub(*grant.LastUsedAt) >= oauthUseInterval) {
		// The user only loses a little accuracy if this fails, so the request goes on.
		if err := s.repo.MarkOAuthGrantUsed(ctx, grant.ID, now, now.Add(-oauthUseInterval)); err != nil {
			log.Printf("record the use of OAuth grant %s: %v", grant.ID, err)
		}
	}
	return &types.AuthContext{
		UserID:          user.ID,
		UserDisplayName: user.DisplayName,
		SubjectType:     types.AuthSubjectOAuth,
		ActorID:         grant.ID,
		ActorName:       grant.ClientName,
		Scopes:          defaultAPIKeyScopes(),
	}, nil
}

// ListOAuthGrants returns the assistants the signed-in user has connected.
func (s *Service) ListOAuthGrants(ctx context.Context, auth types.AuthContext) ([]types.OAuthGrant, error) {
	if err := requireBrowserSession(auth); err != nil {
		return nil, err
	}
	return s.repo.ListOAuthGrants(ctx, auth.UserID, time.Now().UTC())
}

// RenameOAuthGrant changes what the signed-in user calls one of their
// assistants. The assistant's own name stays on the grant and on its posts.
// Giving that name back removes the other one.
func (s *Service) RenameOAuthGrant(ctx context.Context, auth types.AuthContext, grantID string, name string) (types.OAuthGrant, error) {
	if err := requireBrowserSession(auth); err != nil {
		return types.OAuthGrant{}, err
	}
	name, err := connectionName(name)
	if err != nil {
		return types.OAuthGrant{}, err
	}
	renamed, err := s.repo.RenameOAuthGrant(ctx, auth.UserID, strings.TrimSpace(grantID), name, time.Now().UTC())
	if err != nil {
		return types.OAuthGrant{}, err
	}
	if renamed == nil {
		return types.OAuthGrant{}, CodedError{Code: "CREDENTIAL_NOT_FOUND", Message: "Connected app not found."}
	}
	return *renamed, nil
}

// RevokeOAuthGrant disconnects one of the signed-in user's assistants. Its
// tokens stop working immediately.
func (s *Service) RevokeOAuthGrant(ctx context.Context, auth types.AuthContext, grantID string) error {
	if err := requireBrowserSession(auth); err != nil {
		return err
	}
	revoked, err := s.repo.RevokeOAuthGrant(ctx, auth.UserID, strings.TrimSpace(grantID))
	if err != nil {
		return err
	}
	if !revoked {
		return CodedError{Code: "CREDENTIAL_NOT_FOUND", Message: "Connected app not found."}
	}
	return nil
}
