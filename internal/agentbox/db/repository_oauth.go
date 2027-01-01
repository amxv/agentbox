package db

import (
	"context"
	"errors"
	"time"

	"agentbox/internal/agentbox/types"
	"github.com/jackc/pgx/v5"
)

const oauthGrantColumns = `g.id, g.user_id, g.client_id, g.client_name, g.label, g.resource, g.scopes, g.created_at, g.expires_at, g.last_used_at`

func scanOAuthGrant(row threadScanner, extra ...any) (types.OAuthGrant, error) {
	var grant types.OAuthGrant
	targets := append([]any{&grant.ID, &grant.UserID, &grant.ClientID, &grant.ClientName, &grant.Label, &grant.Resource, &grant.Scopes, &grant.CreatedAt, &grant.ExpiresAt, &grant.LastUsedAt}, extra...)
	err := row.Scan(targets...)
	return grant, err
}

func (r *Repository) CreateOAuthClient(ctx context.Context, client types.OAuthClient) error {
	_, err := r.pool.Exec(ctx, `
insert into oauth_clients (id, name, redirect_uris, secret_hash, created_at, expires_at)
values ($1, $2, $3, nullif($4, ''), $5, $6)
`, client.ID, client.Name, client.RedirectURIs, client.SecretHash, client.CreatedAt, client.ExpiresAt)
	return err
}

func (r *Repository) FindOAuthClient(ctx context.Context, id string, now time.Time) (*types.OAuthClient, error) {
	var client types.OAuthClient
	var secretHash *string
	err := r.pool.QueryRow(ctx, `
select id, name, redirect_uris, secret_hash, created_at, expires_at
from oauth_clients
where id = $1 and expires_at > $2
`, id, now).Scan(&client.ID, &client.Name, &client.RedirectURIs, &secretHash, &client.CreatedAt, &client.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if secretHash != nil {
		client.SecretHash = *secretHash
	}
	return &client, nil
}

func (r *Repository) CountOAuthClientsSince(ctx context.Context, since time.Time) (int, error) {
	var count int
	err := r.pool.QueryRow(ctx, `select count(*) from oauth_clients where created_at > $1`, since).Scan(&count)
	return count, err
}

func (r *Repository) CreateOAuthGrant(ctx context.Context, grant types.OAuthGrant, code types.OAuthCode) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
insert into oauth_grants (id, user_id, client_id, client_name, resource, scopes, created_at, expires_at)
values ($1, $2, $3, $4, $5, $6, $7, $8)
`, grant.ID, grant.UserID, grant.ClientID, grant.ClientName, grant.Resource, grant.Scopes, grant.CreatedAt, grant.ExpiresAt); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
insert into oauth_codes (code_hash, grant_id, client_id, redirect_uri, resource, scopes, code_challenge, expires_at)
values ($1, $2, $3, $4, $5, $6, $7, $8)
`, code.Hash, grant.ID, code.ClientID, code.RedirectURI, code.Resource, code.Scopes, code.Challenge, code.ExpiresAt); err != nil {
		return err
	}
	// Abandoned approvals leave a grant without tokens; drop old ones here so
	// the table never accumulates them.
	if _, err := tx.Exec(ctx, `
delete from oauth_grants g
where g.created_at < $1
  and not exists (select 1 from oauth_tokens t where t.grant_id = g.id)
`, grant.CreatedAt.Add(-24*time.Hour)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) FindOAuthCode(ctx context.Context, codeHash string, now time.Time) (*types.OAuthCode, *types.OAuthGrant, error) {
	var code types.OAuthCode
	grant, err := scanOAuthGrant(r.pool.QueryRow(ctx, `
select `+oauthGrantColumns+`, c.code_hash, c.grant_id, c.client_id, c.redirect_uri, c.resource, c.scopes, c.code_challenge, c.expires_at
from oauth_codes c
join oauth_grants g on g.id = c.grant_id
join users u on u.id = g.user_id
where c.code_hash = $1
  and c.consumed_at is null
  and c.expires_at > $2
  and g.revoked_at is null
  and u.disabled_at is null
`, codeHash, now), &code.Hash, &code.GrantID, &code.ClientID, &code.RedirectURI, &code.Resource, &code.Scopes, &code.Challenge, &code.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return &code, &grant, nil
}

func (r *Repository) RedeemOAuthCode(ctx context.Context, codeHash string, tokens types.OAuthTokenPair, now time.Time) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var grantID string
	var consumedAt *time.Time
	err = tx.QueryRow(ctx, `select grant_id, consumed_at from oauth_codes where code_hash = $1 for update`, codeHash).Scan(&grantID, &consumedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return types.ErrOAuthNotFound
	}
	if err != nil {
		return err
	}
	if consumedAt != nil {
		// RFC 6749 section 4.1.2: a reused code revokes what it issued.
		if err := revokeOAuthGrantTx(ctx, tx, grantID, now); err != nil {
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		return types.ErrOAuthReplay
	}
	tag, err := tx.Exec(ctx, `
update oauth_codes c
set consumed_at = $2
from oauth_grants g
where c.code_hash = $1
  and c.expires_at > $2
  and g.id = c.grant_id
  and g.revoked_at is null
`, codeHash, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return types.ErrOAuthNotFound
	}
	if err := insertOAuthTokensTx(ctx, tx, grantID, tokens, now); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) RotateOAuthRefresh(ctx context.Context, refreshHash string, clientID string, resource string, tokens types.OAuthTokenPair, now time.Time, grace time.Duration) (*types.OAuthGrant, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var spentAt *time.Time
	var expiresAt time.Time
	var revokedAt *time.Time
	grant, err := scanOAuthGrant(tx.QueryRow(ctx, `
select `+oauthGrantColumns+`, t.spent_at, t.expires_at, g.revoked_at
from oauth_tokens t
join oauth_grants g on g.id = t.grant_id
join users u on u.id = g.user_id
where t.token_hash = $1
  and t.kind = 'refresh'
  and u.disabled_at is null
for update of t, g
`, refreshHash), &spentAt, &expiresAt, &revokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, types.ErrOAuthNotFound
	}
	if err != nil {
		return nil, err
	}
	if revokedAt != nil || !expiresAt.After(now) || !grant.ExpiresAt.After(now) || grant.ClientID != clientID || grant.Resource != resource {
		return nil, types.ErrOAuthNotFound
	}
	if spentAt != nil {
		if now.Sub(*spentAt) > grace {
			if err := revokeOAuthGrantTx(ctx, tx, grant.ID, now); err != nil {
				return nil, err
			}
			if err := tx.Commit(ctx); err != nil {
				return nil, err
			}
			return nil, types.ErrOAuthReplay
		}
	} else if _, err := tx.Exec(ctx, `update oauth_tokens set spent_at = $2 where token_hash = $1`, refreshHash, now); err != nil {
		return nil, err
	}
	if err := insertOAuthTokensTx(ctx, tx, grant.ID, tokens, now); err != nil {
		return nil, err
	}
	grant.ExpiresAt = tokens.RefreshExpiresAt
	grant.LastUsedAt = &now
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &grant, nil
}

// insertOAuthTokensTx stores a new token pair, renews the grant, and drops the
// grant's expired tokens so each grant keeps a bounded set of rows.
func insertOAuthTokensTx(ctx context.Context, tx pgx.Tx, grantID string, tokens types.OAuthTokenPair, now time.Time) error {
	if _, err := tx.Exec(ctx, `
insert into oauth_tokens (token_hash, grant_id, kind, expires_at)
values ($1, $3, 'access', $2), ($4, $3, 'refresh', $5)
`, tokens.AccessHash, tokens.AccessExpiresAt, grantID, tokens.RefreshHash, tokens.RefreshExpiresAt); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update oauth_grants set expires_at = $2, last_used_at = $3 where id = $1`, grantID, tokens.RefreshExpiresAt, now); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `delete from oauth_tokens where grant_id = $1 and expires_at <= $2`, grantID, now)
	return err
}

func revokeOAuthGrantTx(ctx context.Context, tx pgx.Tx, grantID string, now time.Time) error {
	if _, err := tx.Exec(ctx, `update oauth_grants set revoked_at = coalesce(revoked_at, $2) where id = $1`, grantID, now); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `delete from oauth_tokens where grant_id = $1`, grantID)
	return err
}

func (r *Repository) RevokeOAuthToken(ctx context.Context, tokenHash string, clientID string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var grantID string
	err = tx.QueryRow(ctx, `
select g.id
from oauth_tokens t
join oauth_grants g on g.id = t.grant_id
where t.token_hash = $1 and g.client_id = $2
`, tokenHash, clientID).Scan(&grantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return types.ErrOAuthNotFound
	}
	if err != nil {
		return err
	}
	if err := revokeOAuthGrantTx(ctx, tx, grantID, time.Now().UTC()); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) FindOAuthAccessToken(ctx context.Context, tokenHash string, now time.Time) (*types.OAuthGrant, *types.User, error) {
	var userCreatedAt, userUpdatedAt time.Time
	var userDisabledAt *time.Time
	var user types.User
	grant, err := scanOAuthGrant(r.pool.QueryRow(ctx, `
select `+oauthGrantColumns+`, u.id, u.email, u.display_name, u.password_hash, u.is_owner, u.created_at, u.updated_at, u.disabled_at
from oauth_tokens t
join oauth_grants g on g.id = t.grant_id
join users u on u.id = g.user_id
where t.token_hash = $1
  and t.kind = 'access'
  and t.expires_at > $2
  and g.revoked_at is null
  and u.disabled_at is null
`, tokenHash, now), &user.ID, &user.Email, &user.DisplayName, &user.PasswordHash, &user.IsOwner, &userCreatedAt, &userUpdatedAt, &userDisabledAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	user.CreatedAt = isoMillis(userCreatedAt)
	user.UpdatedAt = isoMillis(userUpdatedAt)
	return &grant, &user, nil
}

func (r *Repository) ListOAuthGrants(ctx context.Context, userID string, now time.Time) ([]types.OAuthGrant, error) {
	rows, err := r.pool.Query(ctx, `
select `+oauthGrantColumns+`
from oauth_grants g
where g.user_id = $1
  and g.revoked_at is null
  and g.expires_at > $2
  and exists (select 1 from oauth_tokens t where t.grant_id = g.id)
order by g.created_at desc
`, userID, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	grants := []types.OAuthGrant{}
	for rows.Next() {
		grant, err := scanOAuthGrant(rows)
		if err != nil {
			return nil, err
		}
		grants = append(grants, grant)
	}
	return grants, rows.Err()
}

// MarkOAuthGrantUsed records a use, unless one since before is already recorded.
func (r *Repository) MarkOAuthGrantUsed(ctx context.Context, grantID string, now time.Time, before time.Time) error {
	_, err := r.pool.Exec(ctx, `
update oauth_grants
set last_used_at = $2
where id = $1 and revoked_at is null and (last_used_at is null or last_used_at <= $3)
`, grantID, now, before)
	return err
}

// RenameOAuthGrant changes only what the user calls an active grant. It returns
// nil if the user has no such grant.
func (r *Repository) RenameOAuthGrant(ctx context.Context, userID string, grantID string, name string, now time.Time) (*types.OAuthGrant, error) {
	grant, err := scanOAuthGrant(r.pool.QueryRow(ctx, `
update oauth_grants g
set label = nullif($3, g.client_name)
where g.id = $1 and g.user_id = $2 and g.revoked_at is null and g.expires_at > $4
returning `+oauthGrantColumns, grantID, userID, name, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &grant, nil
}

func (r *Repository) RevokeOAuthGrant(ctx context.Context, userID string, grantID string) (bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var found string
	err = tx.QueryRow(ctx, `select id from oauth_grants where id = $1 and user_id = $2 and revoked_at is null for update`, grantID, userID).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := revokeOAuthGrantTx(ctx, tx, grantID, time.Now().UTC()); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
