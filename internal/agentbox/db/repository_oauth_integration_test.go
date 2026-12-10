package db

import (
	"errors"
	"testing"
	"time"

	"agentbox/internal/agentbox/types"
)

func TestOAuthGrantLifecycleIsHashedSingleUseAndRevocable(t *testing.T) {
	repo, ctx := openPostgresTestRepository(t)
	if err := repo.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	user, err := repo.CreateUser(ctx, "oauth-user@example.com", "OAuth User", ptrString("hash"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	resource := "https://agentbox.example/api/mcp"

	client := types.OAuthClient{ID: "dcr_test", Name: "Gemini", RedirectURIs: []string{"https://oauth-redirect.googleusercontent.com/r/x"}, SecretHash: "secret-hash", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	if err := repo.CreateOAuthClient(ctx, client); err != nil {
		t.Fatal(err)
	}
	if found, err := repo.FindOAuthClient(ctx, client.ID, now); err != nil || found == nil || found.SecretHash != "secret-hash" || found.RedirectURIs[0] != client.RedirectURIs[0] {
		t.Fatalf("client=%#v err=%v", found, err)
	}
	if found, err := repo.FindOAuthClient(ctx, client.ID, now.Add(2*time.Hour)); err != nil || found != nil {
		t.Fatalf("expired client returned: %#v %v", found, err)
	}
	if count, err := repo.CountOAuthClientsSince(ctx, now.Add(-time.Minute)); err != nil || count != 1 {
		t.Fatalf("client count=%d err=%v", count, err)
	}

	grant := types.OAuthGrant{ID: "oag_test", UserID: user.ID, ClientID: client.ID, ClientName: client.Name, Resource: resource, Scopes: []string{"mcp"}, CreatedAt: now, ExpiresAt: now.Add(30 * 24 * time.Hour)}
	code := types.OAuthCode{Hash: "code-hash", ClientID: client.ID, RedirectURI: client.RedirectURIs[0], Resource: resource, Scopes: []string{"mcp"}, Challenge: "challenge", ExpiresAt: now.Add(5 * time.Minute)}
	if err := repo.CreateOAuthGrant(ctx, grant, code); err != nil {
		t.Fatal(err)
	}
	foundCode, foundGrant, err := repo.FindOAuthCode(ctx, "code-hash", now)
	if err != nil || foundCode == nil || foundGrant == nil || foundCode.GrantID != grant.ID || foundGrant.UserID != user.ID {
		t.Fatalf("code=%#v grant=%#v err=%v", foundCode, foundGrant, err)
	}
	if listed, err := repo.ListOAuthGrants(ctx, user.ID, now); err != nil || len(listed) != 0 {
		t.Fatalf("a grant without tokens is not a connection yet: %#v %v", listed, err)
	}

	first := types.OAuthTokenPair{AccessHash: "access-1", AccessExpiresAt: now.Add(time.Hour), RefreshHash: "refresh-1", RefreshExpiresAt: now.Add(30 * 24 * time.Hour)}
	if err := repo.RedeemOAuthCode(ctx, "code-hash", first, now); err != nil {
		t.Fatal(err)
	}
	if found, _, err := repo.FindOAuthCode(ctx, "code-hash", now); err != nil || found != nil {
		t.Fatalf("consumed code still found: %#v %v", found, err)
	}
	accessGrant, accessUser, err := repo.FindOAuthAccessToken(ctx, "access-1", now)
	if err != nil || accessGrant == nil || accessUser == nil || accessUser.ID != user.ID || accessGrant.ClientName != "Gemini" {
		t.Fatalf("access grant=%#v user=%#v err=%v", accessGrant, accessUser, err)
	}
	if found, _, err := repo.FindOAuthAccessToken(ctx, "refresh-1", now); err != nil || found != nil {
		t.Fatalf("refresh token accepted as access: %#v %v", found, err)
	}
	if found, _, err := repo.FindOAuthAccessToken(ctx, "access-1", now.Add(2*time.Hour)); err != nil || found != nil {
		t.Fatalf("expired access accepted: %#v %v", found, err)
	}
	if listed, err := repo.ListOAuthGrants(ctx, user.ID, now); err != nil || len(listed) != 1 || listed[0].ID != grant.ID {
		t.Fatalf("listed=%#v err=%v", listed, err)
	}

	second := types.OAuthTokenPair{AccessHash: "access-2", AccessExpiresAt: now.Add(time.Hour), RefreshHash: "refresh-2", RefreshExpiresAt: now.Add(30 * 24 * time.Hour)}
	if _, err := repo.RotateOAuthRefresh(ctx, "refresh-1", "dcr_other", resource, second, now, time.Minute); !errors.Is(err, types.ErrOAuthNotFound) {
		t.Fatalf("another client rotated the token: %v", err)
	}
	rotated, err := repo.RotateOAuthRefresh(ctx, "refresh-1", client.ID, resource, second, now, time.Minute)
	if err != nil || rotated.ID != grant.ID {
		t.Fatalf("rotate=%#v err=%v", rotated, err)
	}
	graced := types.OAuthTokenPair{AccessHash: "access-3", AccessExpiresAt: now.Add(time.Hour), RefreshHash: "refresh-3", RefreshExpiresAt: now.Add(30 * 24 * time.Hour)}
	if _, err := repo.RotateOAuthRefresh(ctx, "refresh-1", client.ID, resource, graced, now.Add(30*time.Second), time.Minute); err != nil {
		t.Fatalf("reuse within grace failed: %v", err)
	}
	replay := types.OAuthTokenPair{AccessHash: "access-4", AccessExpiresAt: now.Add(2 * time.Hour), RefreshHash: "refresh-4", RefreshExpiresAt: now.Add(31 * 24 * time.Hour)}
	if _, err := repo.RotateOAuthRefresh(ctx, "refresh-1", client.ID, resource, replay, now.Add(2*time.Minute), time.Minute); !errors.Is(err, types.ErrOAuthReplay) {
		t.Fatalf("replay after grace: %v", err)
	}
	if found, _, err := repo.FindOAuthAccessToken(ctx, "access-2", now); err != nil || found != nil {
		t.Fatalf("replay did not revoke the grant: %#v %v", found, err)
	}
	if err := repo.RedeemOAuthCode(ctx, "code-hash", replay, now); !errors.Is(err, types.ErrOAuthReplay) {
		t.Fatalf("code replay: %v", err)
	}

	// A second grant is revoked by its user, and another by the client.
	for index, id := range []string{"oag_user", "oag_client"} {
		other := grant
		other.ID = id
		otherCode := code
		otherCode.Hash = "code-" + id
		if err := repo.CreateOAuthGrant(ctx, other, otherCode); err != nil {
			t.Fatal(err)
		}
		pair := types.OAuthTokenPair{AccessHash: "access-" + id, AccessExpiresAt: now.Add(time.Hour), RefreshHash: "refresh-" + id, RefreshExpiresAt: now.Add(30 * 24 * time.Hour)}
		if err := repo.RedeemOAuthCode(ctx, otherCode.Hash, pair, now); err != nil {
			t.Fatal(err)
		}
		if index == 0 {
			if revoked, err := repo.RevokeOAuthGrant(ctx, "usr_someone_else", id); err != nil || revoked {
				t.Fatalf("another user revoked the grant: %v %v", revoked, err)
			}
			if revoked, err := repo.RevokeOAuthGrant(ctx, user.ID, id); err != nil || !revoked {
				t.Fatalf("user revoke: %v %v", revoked, err)
			}
		} else if err := repo.RevokeOAuthToken(ctx, "refresh-"+id, client.ID); err != nil {
			t.Fatal(err)
		}
		if found, _, err := repo.FindOAuthAccessToken(ctx, "access-"+id, now); err != nil || found != nil {
			t.Fatalf("revoked grant %s still authenticates: %#v %v", id, found, err)
		}
	}
	if listed, err := repo.ListOAuthGrants(ctx, user.ID, now); err != nil || len(listed) != 0 {
		t.Fatalf("revoked grants still listed: %#v %v", listed, err)
	}
}
