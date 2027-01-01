package db

import (
	"context"
	"sort"
	"sync"
	"time"

	"agentbox/internal/agentbox/types"
)

type memoryOAuthCode struct {
	Code       types.OAuthCode
	ConsumedAt *time.Time
}

type memoryOAuthToken struct {
	GrantID   string
	Kind      string
	ExpiresAt time.Time
	SpentAt   *time.Time
}

type memoryOAuth struct {
	mutex   sync.Mutex
	clients map[string]types.OAuthClient
	grants  map[string]*memoryOAuthGrant
	codes   map[string]*memoryOAuthCode
	tokens  map[string]*memoryOAuthToken
}

type memoryOAuthGrant struct {
	Grant     types.OAuthGrant
	RevokedAt *time.Time
}

var memoryOAuthStates sync.Map

// oauth returns this repository's OAuth state. It is kept outside the
// exported struct so existing literal constructions stay valid.
func (m *MemoryRepository) oauth() *memoryOAuth {
	state, _ := memoryOAuthStates.LoadOrStore(m, &memoryOAuth{
		clients: map[string]types.OAuthClient{},
		grants:  map[string]*memoryOAuthGrant{},
		codes:   map[string]*memoryOAuthCode{},
		tokens:  map[string]*memoryOAuthToken{},
	})
	return state.(*memoryOAuth)
}

func (m *MemoryRepository) activeUser(userID string) (types.User, bool) {
	for _, user := range m.Users {
		if user.ID == userID && user.DisabledAt == nil {
			return user, true
		}
	}
	return types.User{}, false
}

func (m *MemoryRepository) CreateOAuthClient(_ context.Context, client types.OAuthClient) error {
	state := m.oauth()
	state.mutex.Lock()
	defer state.mutex.Unlock()
	client.RedirectURIs = append([]string(nil), client.RedirectURIs...)
	state.clients[client.ID] = client
	return nil
}

func (m *MemoryRepository) FindOAuthClient(_ context.Context, id string, now time.Time) (*types.OAuthClient, error) {
	state := m.oauth()
	state.mutex.Lock()
	defer state.mutex.Unlock()
	client, ok := state.clients[id]
	if !ok || !client.ExpiresAt.After(now) {
		return nil, nil
	}
	client.RedirectURIs = append([]string(nil), client.RedirectURIs...)
	return &client, nil
}

func (m *MemoryRepository) CountOAuthClientsSince(_ context.Context, since time.Time) (int, error) {
	state := m.oauth()
	state.mutex.Lock()
	defer state.mutex.Unlock()
	count := 0
	for _, client := range state.clients {
		if client.CreatedAt.After(since) {
			count++
		}
	}
	return count, nil
}

func (m *MemoryRepository) CreateOAuthGrant(_ context.Context, grant types.OAuthGrant, code types.OAuthCode) error {
	state := m.oauth()
	state.mutex.Lock()
	defer state.mutex.Unlock()
	grant.Scopes = append([]string(nil), grant.Scopes...)
	state.grants[grant.ID] = &memoryOAuthGrant{Grant: grant}
	code.GrantID = grant.ID
	state.codes[code.Hash] = &memoryOAuthCode{Code: code}
	return nil
}

func (m *MemoryRepository) FindOAuthCode(_ context.Context, codeHash string, now time.Time) (*types.OAuthCode, *types.OAuthGrant, error) {
	state := m.oauth()
	state.mutex.Lock()
	defer state.mutex.Unlock()
	code, ok := state.codes[codeHash]
	if !ok || code.ConsumedAt != nil || !code.Code.ExpiresAt.After(now) {
		return nil, nil, nil
	}
	grant, ok := state.grants[code.Code.GrantID]
	if !ok || grant.RevokedAt != nil {
		return nil, nil, nil
	}
	if _, ok := m.activeUser(grant.Grant.UserID); !ok {
		return nil, nil, nil
	}
	foundCode := code.Code
	foundGrant := grant.Grant
	return &foundCode, &foundGrant, nil
}

func (m *MemoryRepository) RedeemOAuthCode(_ context.Context, codeHash string, tokens types.OAuthTokenPair, now time.Time) error {
	state := m.oauth()
	state.mutex.Lock()
	defer state.mutex.Unlock()
	code, ok := state.codes[codeHash]
	if !ok {
		return types.ErrOAuthNotFound
	}
	if code.ConsumedAt != nil {
		state.revokeLocked(code.Code.GrantID, now)
		return types.ErrOAuthReplay
	}
	grant, ok := state.grants[code.Code.GrantID]
	if !ok || grant.RevokedAt != nil || !code.Code.ExpiresAt.After(now) {
		return types.ErrOAuthNotFound
	}
	consumed := now
	code.ConsumedAt = &consumed
	state.insertTokensLocked(grant, tokens, now)
	return nil
}

func (m *MemoryRepository) RotateOAuthRefresh(_ context.Context, refreshHash string, clientID string, resource string, tokens types.OAuthTokenPair, now time.Time, grace time.Duration) (*types.OAuthGrant, error) {
	state := m.oauth()
	state.mutex.Lock()
	defer state.mutex.Unlock()
	token, ok := state.tokens[refreshHash]
	if !ok || token.Kind != "refresh" {
		return nil, types.ErrOAuthNotFound
	}
	grant, ok := state.grants[token.GrantID]
	if !ok || grant.RevokedAt != nil || !token.ExpiresAt.After(now) || !grant.Grant.ExpiresAt.After(now) || grant.Grant.ClientID != clientID || grant.Grant.Resource != resource {
		return nil, types.ErrOAuthNotFound
	}
	if _, ok := m.activeUser(grant.Grant.UserID); !ok {
		return nil, types.ErrOAuthNotFound
	}
	if token.SpentAt != nil {
		if now.Sub(*token.SpentAt) > grace {
			state.revokeLocked(grant.Grant.ID, now)
			return nil, types.ErrOAuthReplay
		}
	} else {
		spent := now
		token.SpentAt = &spent
	}
	state.insertTokensLocked(grant, tokens, now)
	result := grant.Grant
	return &result, nil
}

func (s *memoryOAuth) insertTokensLocked(grant *memoryOAuthGrant, tokens types.OAuthTokenPair, now time.Time) {
	s.tokens[tokens.AccessHash] = &memoryOAuthToken{GrantID: grant.Grant.ID, Kind: "access", ExpiresAt: tokens.AccessExpiresAt}
	s.tokens[tokens.RefreshHash] = &memoryOAuthToken{GrantID: grant.Grant.ID, Kind: "refresh", ExpiresAt: tokens.RefreshExpiresAt}
	used := now
	grant.Grant.ExpiresAt = tokens.RefreshExpiresAt
	grant.Grant.LastUsedAt = &used
	for hash, token := range s.tokens {
		if token.GrantID == grant.Grant.ID && !token.ExpiresAt.After(now) {
			delete(s.tokens, hash)
		}
	}
}

func (s *memoryOAuth) revokeLocked(grantID string, now time.Time) {
	if grant, ok := s.grants[grantID]; ok && grant.RevokedAt == nil {
		revoked := now
		grant.RevokedAt = &revoked
	}
	for hash, token := range s.tokens {
		if token.GrantID == grantID {
			delete(s.tokens, hash)
		}
	}
}

func (m *MemoryRepository) RevokeOAuthToken(_ context.Context, tokenHash string, clientID string) error {
	state := m.oauth()
	state.mutex.Lock()
	defer state.mutex.Unlock()
	token, ok := state.tokens[tokenHash]
	if !ok {
		return types.ErrOAuthNotFound
	}
	grant, ok := state.grants[token.GrantID]
	if !ok || grant.Grant.ClientID != clientID {
		return types.ErrOAuthNotFound
	}
	state.revokeLocked(grant.Grant.ID, time.Now().UTC())
	return nil
}

func (m *MemoryRepository) FindOAuthAccessToken(_ context.Context, tokenHash string, now time.Time) (*types.OAuthGrant, *types.User, error) {
	state := m.oauth()
	state.mutex.Lock()
	defer state.mutex.Unlock()
	token, ok := state.tokens[tokenHash]
	if !ok || token.Kind != "access" || !token.ExpiresAt.After(now) {
		return nil, nil, nil
	}
	grant, ok := state.grants[token.GrantID]
	if !ok || grant.RevokedAt != nil {
		return nil, nil, nil
	}
	user, ok := m.activeUser(grant.Grant.UserID)
	if !ok {
		return nil, nil, nil
	}
	found := grant.Grant
	return &found, &user, nil
}

func (m *MemoryRepository) ListOAuthGrants(_ context.Context, userID string, now time.Time) ([]types.OAuthGrant, error) {
	state := m.oauth()
	state.mutex.Lock()
	defer state.mutex.Unlock()
	grants := []types.OAuthGrant{}
	for _, grant := range state.grants {
		if grant.Grant.UserID != userID || grant.RevokedAt != nil || !grant.Grant.ExpiresAt.After(now) {
			continue
		}
		issued := false
		for _, token := range state.tokens {
			if token.GrantID == grant.Grant.ID {
				issued = true
				break
			}
		}
		if issued {
			grants = append(grants, grant.Grant)
		}
	}
	sort.Slice(grants, func(i, j int) bool { return grants[i].CreatedAt.After(grants[j].CreatedAt) })
	return grants, nil
}

func (m *MemoryRepository) MarkOAuthGrantUsed(_ context.Context, grantID string, now time.Time, before time.Time) error {
	state := m.oauth()
	state.mutex.Lock()
	defer state.mutex.Unlock()
	grant, ok := state.grants[grantID]
	if ok && grant.RevokedAt == nil && (grant.Grant.LastUsedAt == nil || !grant.Grant.LastUsedAt.After(before)) {
		grant.Grant.LastUsedAt = &now
	}
	return nil
}

func (m *MemoryRepository) RenameOAuthGrant(_ context.Context, userID string, grantID string, name string, now time.Time) (*types.OAuthGrant, error) {
	state := m.oauth()
	state.mutex.Lock()
	defer state.mutex.Unlock()
	grant, ok := state.grants[grantID]
	if !ok || grant.Grant.UserID != userID || grant.RevokedAt != nil || !grant.Grant.ExpiresAt.After(now) {
		return nil, nil
	}
	grant.Grant.Label = nil
	if name != grant.Grant.ClientName {
		grant.Grant.Label = &name
	}
	renamed := grant.Grant
	return &renamed, nil
}

func (m *MemoryRepository) RevokeOAuthGrant(_ context.Context, userID string, grantID string) (bool, error) {
	state := m.oauth()
	state.mutex.Lock()
	defer state.mutex.Unlock()
	grant, ok := state.grants[grantID]
	if !ok || grant.Grant.UserID != userID || grant.RevokedAt != nil {
		return false, nil
	}
	state.revokeLocked(grantID, time.Now().UTC())
	return true, nil
}
