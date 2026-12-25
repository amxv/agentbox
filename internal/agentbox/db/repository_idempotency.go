package db

import (
	"context"
	"errors"

	"agentbox/internal/agentbox/types"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// FindIdempotentMessage returns the message the user posted with this key, or
// nil. It does not check that the user can still open the message.
func (r *Repository) FindIdempotentMessage(ctx context.Context, userID string, key string) (*types.IdempotentWrite, error) {
	return r.findIdempotentWrite(ctx, "messages", userID, key)
}

// FindIdempotentThread returns the thread the user created with this key, or
// nil. It does not check that the user can still open the thread.
func (r *Repository) FindIdempotentThread(ctx context.Context, userID string, key string) (*types.IdempotentWrite, error) {
	return r.findIdempotentWrite(ctx, "threads", userID, key)
}

func (r *Repository) findIdempotentWrite(ctx context.Context, table string, userID string, key string) (*types.IdempotentWrite, error) {
	var found types.IdempotentWrite
	err := r.pool.QueryRow(ctx, `
select id, idempotency_fingerprint
from `+table+`
where created_by_user_id = $1 and idempotency_key = $2
`, userID, key).Scan(&found.ID, &found.Fingerprint)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &found, nil
}

// idempotencyError recognises an insert that the unique index on keys refused.
// PostgreSQL waits for a concurrent insert of the same key to finish first, so
// the earlier row is always committed by then.
func idempotencyError(err error) error {
	var postgresError *pgconn.PgError
	if errors.As(err, &postgresError) && postgresError.Code == "23505" &&
		(postgresError.ConstraintName == "messages_idempotency_key_idx" || postgresError.ConstraintName == "threads_idempotency_key_idx") {
		return types.ErrIdempotencyKeyUsed
	}
	return err
}

// optionalIdempotencyKey unpacks the optional last argument of the methods that
// write threads and messages.
func optionalIdempotencyKey(once []types.IdempotencyKey) types.IdempotencyKey {
	if len(once) == 0 {
		return types.IdempotencyKey{}
	}
	return once[0]
}
