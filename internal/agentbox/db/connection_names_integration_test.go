package db

import (
	"errors"
	"testing"
	"time"

	"agentbox/internal/agentbox/types"
)

func TestPostgresRenamesConnections(t *testing.T) {
	repo, ctx := openPostgresTestRepository(t)
	// The names and the time of use outlive the migration.
	if err := migrateTestThrough(t, repo, ctx, "0033"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.pool.Exec(ctx, `
insert into users (id, email, display_name) values ('usr_names', 'names@example.invalid', 'Names');
insert into api_keys (id, user_id, name, purpose, token_prefix, token_hash, scopes) values ('key_before', 'usr_names', 'ci', 'custom', 'agb_before', 'hash-before', '{threads:read}');
insert into oauth_grants (id, user_id, client_id, client_name, resource, scopes, expires_at) values ('oag_before', 'usr_names', 'client', 'ChatGPT', 'resource', '{agentbox}', now() + interval '30 days')`); err != nil {
		t.Fatal(err)
	}
	if err := repo.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	const user = "usr_names"
	before, err := repo.ListAPIKeys(ctx, user)
	if err != nil || len(before) != 1 || before[0].Name != "ci" || before[0].OriginalName != nil {
		t.Fatalf("keys=%#v err=%v", before, err)
	}
	if _, err := repo.CreateAPIKey(ctx, user, "nightly", "custom", "hash-nightly", "agb_nightly", []string{"threads:read"}); err != nil {
		t.Fatal(err)
	}

	for _, step := range []struct{ name, original string }{{"Release bot", "ci"}, {"Deploys", "ci"}, {"ci", ""}} {
		key, err := repo.RenameAPIKeyForUserByID(ctx, user, "key_before", step.name)
		if err != nil || key == nil {
			t.Fatalf("rename to %q: %#v %v", step.name, key, err)
		}
		original := ""
		if key.OriginalName != nil {
			original = *key.OriginalName
		}
		if key.Name != step.name || original != step.original || key.TokenHash != "hash-before" || key.UpdatedAt != before[0].UpdatedAt || key.LastUsedAt != nil {
			t.Fatalf("rename to %q: %#v", step.name, key)
		}
	}
	if _, err := repo.RenameAPIKeyForUserByID(ctx, user, "key_before", "NIGHTLY"); !errors.Is(err, types.ErrCredentialLabelConflict) {
		t.Fatalf("taken name: %v", err)
	}
	if key, err := repo.RenameAPIKeyForUserByID(ctx, "usr_other", "key_before", "mine"); err != nil || key != nil {
		t.Fatalf("another user: %#v %v", key, err)
	}

	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, step := range []struct{ name, label string }{{"Work", "Work"}, {"ChatGPT", ""}, {"Research", "Research"}} {
		grant, err := repo.RenameOAuthGrant(ctx, user, "oag_before", step.name, now)
		if err != nil || grant == nil {
			t.Fatalf("rename to %q: %#v %v", step.name, grant, err)
		}
		label := ""
		if grant.Label != nil {
			label = *grant.Label
		}
		if grant.ClientName != "ChatGPT" || label != step.label || grant.LastUsedAt != nil {
			t.Fatalf("rename to %q: %#v", step.name, grant)
		}
	}
	if grant, err := repo.RenameOAuthGrant(ctx, "usr_other", "oag_before", "mine", now); err != nil || grant != nil {
		t.Fatalf("another user: %#v %v", grant, err)
	}

	lastUsed := func() time.Time {
		var used *time.Time
		if err := repo.pool.QueryRow(ctx, `select last_used_at from oauth_grants where id = 'oag_before'`).Scan(&used); err != nil || used == nil {
			t.Fatalf("last use=%v err=%v", used, err)
		}
		return used.UTC()
	}
	for _, step := range []struct{ at, want time.Duration }{{0, 0}, {4 * time.Minute, 0}, {6 * time.Minute, 6 * time.Minute}} {
		at := now.Add(step.at)
		if err := repo.MarkOAuthGrantUsed(ctx, "oag_before", at, at.Add(-5*time.Minute)); err != nil {
			t.Fatal(err)
		}
		if used := lastUsed(); !used.Equal(now.Add(step.want)) {
			t.Fatalf("after %v: last use=%v want %v", step.at, used, now.Add(step.want))
		}
	}
	if revoked, err := repo.RevokeOAuthGrant(ctx, user, "oag_before"); err != nil || !revoked {
		t.Fatalf("revoke: %v %v", revoked, err)
	}
	if grant, err := repo.RenameOAuthGrant(ctx, user, "oag_before", "ghost", now); err != nil || grant != nil {
		t.Fatalf("a revoked grant: %#v %v", grant, err)
	}
}
