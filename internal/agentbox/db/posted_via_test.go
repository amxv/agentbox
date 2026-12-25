package db

import (
	"context"
	"testing"
	"time"

	"agentbox/internal/agentbox/types"
)

// Threads don't record how they were started, so it is worked out from the key
// or assistant that started them. The same goes for messages from before
// posted_via.
func TestPostedViaIsWorkedOutFromWhoWroteIt(t *testing.T) {
	repo, ctx := openPostgresTestRepository(t)
	if err := repo.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	user, err := repo.BootstrapOwner(ctx, "owner@example.com", "Owner", "hash")
	if err != nil {
		t.Fatal(err)
	}
	withKey := func(name string, purpose string) types.AuthContext {
		key, err := repo.CreateAPIKey(ctx, user.ID, name, purpose, "hash of "+name, "agb_", []string{})
		if err != nil {
			t.Fatal(err)
		}
		return types.AuthContext{UserID: user.ID, SubjectType: types.AuthSubjectAPIKey, ActorName: name, KeyID: key.ID, KeyPurpose: purpose}
	}
	now := time.Now().UTC()
	if err := repo.CreateOAuthGrant(ctx,
		types.OAuthGrant{ID: "grant", UserID: user.ID, ClientID: "client", ClientName: "Claude", Scopes: []string{}, CreatedAt: now, ExpiresAt: now.Add(time.Hour)},
		types.OAuthCode{Hash: "code", GrantID: "grant", ClientID: "client", Scopes: []string{}, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	for name, test := range map[string]struct {
		auth types.AuthContext
		want types.PostedVia
	}{
		"dashboard":     {dashboardAuth(user), types.PostedViaDashboard},
		"key":           {withKey("homebox", "custom"), types.PostedViaAPIKey},
		"key as Claude": {withKey("Claude", "local"), types.PostedViaAPIKey},
		"raycast":       {withKey("laptop", "raycast"), types.PostedViaRaycast},
		"old connector": {withKey("my chat", "chatgpt"), types.PostedViaAPIKey},
		"assistant":     {types.AuthContext{UserID: user.ID, SubjectType: types.AuthSubjectOAuth, ActorName: "Claude"}, types.PostedViaAssistant},
		"unknown":       {types.AuthContext{UserID: user.ID, SubjectType: types.AuthSubjectAPIKey, ActorName: "from long ago"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			created, message, err := repo.CreateThreadWithMessage(ctx, user.ID, "Started by "+name, test.auth, "about zebras", nil)
			if err != nil {
				t.Fatal(err)
			}
			if test.want != "" && (created.PostedVia != test.want || message.PostedVia != test.want) {
				t.Errorf("when created: thread %q, message %q, want %q", created.PostedVia, message.PostedVia, test.want)
			}
			if _, err := repo.pool.Exec(ctx, `update messages set posted_via = null where id = $1`, message.ID); err != nil {
				t.Fatal(err)
			}
			for source, got := range readPostedVia(t, ctx, repo, user.ID, created.ID, message.ID) {
				if got != test.want {
					t.Errorf("%s: %q, want %q", source, got, test.want)
				}
			}
		})
	}
}

// readPostedVia reads a thread and its message in every way that returns them
// to someone who is signed in.
func readPostedVia(t *testing.T, ctx context.Context, repo *Repository, userID string, threadID string, messageID string) map[string]types.PostedVia {
	t.Helper()
	check := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]types.PostedVia{}
	thread, err := repo.GetThread(ctx, userID, threadID)
	check(err)
	got["thread"], got["its message"] = thread.PostedVia, thread.Messages[0].PostedVia
	message, err := repo.GetMessage(ctx, userID, messageID)
	check(err)
	got["message"] = message.PostedVia
	list, err := repo.ListThreadsPage(ctx, userID, types.ThreadListParams{})
	check(err)
	for _, listed := range list.Threads {
		if listed.ID == threadID {
			got["list"] = listed.PostedVia
		}
	}
	search, err := repo.SearchThreadsPage(ctx, userID, types.SearchThreadParams{Query: "zebras"})
	check(err)
	for _, found := range search.Threads {
		if found.ID == threadID {
			got["search"] = found.PostedVia
		}
	}
	content, err := repo.GetOwnerContentThread(ctx, userID, threadID)
	check(err)
	got["owner content"] = content.PostedVia
	if len(got) != 6 {
		t.Fatalf("the thread is missing somewhere: %v", got)
	}
	return got
}
