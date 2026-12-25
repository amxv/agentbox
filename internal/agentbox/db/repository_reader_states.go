package db

import (
	"context"
	"encoding/json"
	"errors"

	"agentbox/internal/agentbox/types"
	"github.com/jackc/pgx/v5"
)

// threadArchivedPredicate is true while user $1 has archived thread t and no
// later message has arrived.
const threadArchivedPredicate = `exists (
    select 1
    from thread_reader_states archive
    where archive.user_id = $1
      and archive.thread_id = t.id
      and archive.archived_through >= coalesce((
        select max(archived_message.position)
        from messages archived_message
        where archived_message.thread_id = t.id
      ), 0)
  )`

// threadReaderSelect is the state of thread t for user $1, as JSON. The read
// position covers messages from before the user's unread_since, so it is also
// right for threads that the user never opened.
const threadReaderSelect = `(
    select jsonb_build_object(
      'last_read_position', seen.position,
      'unread_count', (
        select count(*)
        from messages unread
        where unread.thread_id = t.id
          and unread.position > seen.position
          and (
            unread.created_by_user_id is distinct from $1
            or unread.posted_via is null
            or unread.posted_via not in ('dashboard', 'raycast')
          )
      ),
      'archived', ` + threadArchivedPredicate + `,
      'muted', seen.muted
    )
    from (
      select
        greatest(coalesce(state.last_read_position, 0), coalesce((
          select old.position
          from messages old
          where old.thread_id = t.id
            and old.position > coalesce(state.last_read_position, 0)
            and old.created_at <= reader.unread_since
          order by old.position desc
          limit 1
        ), 0)) as position,
        state.muted_at is not null as muted
      from users reader
      left join thread_reader_states state
        on state.user_id = reader.id and state.thread_id = t.id
      where reader.id = $1
    ) seen
  ) as reader`

func decodeReaderState(raw []byte) (*types.ReaderState, error) {
	state := &types.ReaderState{}
	if len(raw) == 0 {
		return state, nil
	}
	return state, json.Unmarshal(raw, state)
}

// UpdateReaderState locks the thread before it writes, for the reason given at
// ClaimPostNotifications.
func (r *Repository) UpdateReaderState(ctx context.Context, userID string, threadID string, change types.ReaderStateChange) (types.ReaderState, error) {
	result, err := r.pool.Exec(ctx, `
insert into thread_reader_states (user_id, thread_id, last_read_position, archived_through, muted_at)
select
  $1,
  t.id,
  least(latest.position, coalesce($3::bigint, 0)),
  case when $4::boolean then least(latest.position, coalesce($3::bigint, latest.position)) end,
  case when $5::boolean then now() end
from threads t
cross join lateral (
  select coalesce(max(m.position), 0) as position from messages m where m.thread_id = t.id
) latest
where `+normalThreadAccessPredicate+` and t.id = $2
for key share of t
on conflict (user_id, thread_id) do update
set last_read_position = greatest(thread_reader_states.last_read_position, excluded.last_read_position),
    archived_through = case when $4::boolean is null then thread_reader_states.archived_through else excluded.archived_through end,
    muted_at = case
      when $5::boolean is null then thread_reader_states.muted_at
      when $5::boolean then coalesce(thread_reader_states.muted_at, excluded.muted_at)
    end,
    updated_at = now()
`, userID, threadID, change.ReadThrough, change.Archived, change.Muted)
	if err != nil {
		return types.ReaderState{}, err
	}
	if result.RowsAffected() == 0 {
		return types.ReaderState{}, types.ErrThreadNotFound
	}
	var raw []byte
	err = r.pool.QueryRow(ctx, `
select `+threadReaderSelect+`
from threads t
where `+normalThreadAccessPredicate+` and t.id = $2
`, userID, threadID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return types.ReaderState{}, types.ErrThreadNotFound
	}
	if err != nil {
		return types.ReaderState{}, err
	}
	state, err := decodeReaderState(raw)
	if err != nil {
		return types.ReaderState{}, err
	}
	return *state, nil
}

// MarkAllThreadsRead moves the read position of every thread the user can open
// to its latest message. It stores positions rather than a time, because a
// message whose transaction began earlier can still commit later.
func (r *Repository) MarkAllThreadsRead(ctx context.Context, userID string) error {
	_, err := r.pool.Exec(ctx, `
insert into thread_reader_states (user_id, thread_id, last_read_position)
select $1, t.id, latest.position
from threads t
cross join lateral (
  select max(m.position) as position from messages m where m.thread_id = t.id
) latest
left join thread_reader_states state on state.user_id = $1 and state.thread_id = t.id
where `+normalThreadAccessPredicate+`
  and latest.position > coalesce(state.last_read_position, 0)
order by t.id
for key share of t
on conflict (user_id, thread_id) do update
set last_read_position = greatest(thread_reader_states.last_read_position, excluded.last_read_position),
    updated_at = now()
`, userID)
	return err
}
