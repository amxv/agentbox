package service

import (
	"context"
	"strings"
	"time"

	"agentbox/internal/agentbox/oauth"
	"agentbox/internal/agentbox/types"
)

// OAuthStore is the repository the built-in OAuth server keeps its state in.
func (s *Service) OAuthStore() oauth.Store { return s.repo }

// AuthenticateOAuthAccessToken maps an access token issued for resource to the
// user it acts for. Unknown, expired, revoked, or foreign tokens return nil.
// The assistant is scoped like the connector API keys it replaces.
func (s *Service) AuthenticateOAuthAccessToken(ctx context.Context, token string, resource string) (*types.AuthContext, error) {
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
