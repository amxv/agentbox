package db

import (
	"context"
	"strconv"

	"agentbox/internal/agentbox/types"
	"github.com/jackc/pgx/v5"
)

var trashExpiry = `now() - interval '` + strconv.Itoa(types.TrashRetentionDays) + ` days'`

// restorableThreadPredicate is true for a thread that user $1 owns and deleted
// recently enough to restore. An expired thread is gone for its owner even
// before it is purged.
var restorableThreadPredicate = `(t.owner_user_id = $1 and t.deleted_at > ` + trashExpiry + `)`

// lockOwnThreadForMutation refuses people who can open the thread but don't own
// it, and doesn't show other people that it exists.
func lockOwnThreadForMutation(ctx context.Context, tx pgx.Tx, userID string, threadID string) error {
	if err := lockThreadAccessForMutation(ctx, tx, userID, threadID); err != nil {
		return err
	}
	var owned bool
	if err := tx.QueryRow(ctx, `select owner_user_id = $1 from threads where id = $2`, userID, threadID).Scan(&owned); err != nil {
		return err
	}
	if !owned {
		return types.ErrThreadOwnerRequired
	}
	return nil
}

// RenameThread leaves updated_at alone, so the thread keeps its place in every
// list.
func (r *Repository) RenameThread(ctx context.Context, userID string, threadID string, title string) (types.Thread, error) {
	return r.changeOwnThread(ctx, userID, threadID, func(tx pgx.Tx) error {
		if err := lockOwnThreadForMutation(ctx, tx, userID, threadID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `update threads set title = $2 where id = $1`, threadID, title)
		return err
	})
}

// TrashThread hides a thread from everyone and revokes its public link. Team
// shares stay, so that restoring the thread brings them back.
func (r *Repository) TrashThread(ctx context.Context, userID string, threadID string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := lockOwnThreadForMutation(ctx, tx, userID, threadID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
update thread_public_links
set revoked_at = now(), updated_at = now()
where thread_id = $1 and revoked_at is null
`, threadID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update threads set deleted_at = now() where id = $1`, threadID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RestoreThread brings a deleted thread back. A thread that isn't deleted stays
// as it is, so repeating the request is safe.
func (r *Repository) RestoreThread(ctx context.Context, userID string, threadID string) (types.Thread, error) {
	return r.changeOwnThread(ctx, userID, threadID, func(tx pgx.Tx) error {
		restored, err := tx.Exec(ctx, `
update threads t
set deleted_at = null
where `+restorableThreadPredicate+` and t.id = $2
`, userID, threadID)
		if err != nil || restored.RowsAffected() > 0 {
			return err
		}
		return lockOwnThreadForMutation(ctx, tx, userID, threadID)
	})
}

func (r *Repository) changeOwnThread(ctx context.Context, userID string, threadID string, change func(tx pgx.Tx) error) (types.Thread, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return types.Thread{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := change(tx); err != nil {
		return types.Thread{}, err
	}
	thread, err := findThread(ctx, tx, userID, threadID)
	if err != nil {
		return types.Thread{}, err
	}
	return thread, tx.Commit(ctx)
}

// PurgeExpiredTrash removes up to limit threads for good and returns how many.
// Their files are only queued, for ListUploadCleanupCandidates.
func (r *Repository) PurgeExpiredTrash(ctx context.Context, limit int) (int, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
select id
from threads
where deleted_at <= `+trashExpiry+`
order by deleted_at, id
limit $1
for update skip locked
`, limit)
	if err != nil {
		return 0, err
	}
	threadIDs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(threadIDs) == 0 {
		return 0, err
	}

	// Deleting a thread cascades to the rows that name its files, so every key
	// has to be queued before that. A file that was attached from an upload
	// already has a row, marked as cleaned when the upload finished.
	if _, err := tx.Exec(ctx, `
insert into upload_cleanup_objects (id, storage_key, object_kind, not_before)
select 'ucl_' || gen_random_uuid(), file.storage_key, 'deleted_thread', now()
from (
  select distinct a.storage_key
  from assets a
  join messages m on m.id = a.message_id
  where m.thread_id = any($1)
) file
on conflict (storage_key) do update
set upload_id = null,
    object_kind = excluded.object_kind,
    not_before = excluded.not_before,
    cleaned_at = null,
    attempt_count = 0,
    last_attempt_at = null,
    last_error = null
`, threadIDs); err != nil {
		return 0, err
	}
	// Uploads that never became attachments have their files queued already.
	// Detaching keeps those rows when the uploads go.
	if _, err := tx.Exec(ctx, `
update upload_cleanup_objects c
set upload_id = null
from pending_uploads p
where p.id = c.upload_id
  and p.thread_id = any($1)
  and c.cleaned_at is null
`, threadIDs); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `delete from threads where id = any($1)`, threadIDs); err != nil {
		return 0, err
	}
	return len(threadIDs), tx.Commit(ctx)
}
