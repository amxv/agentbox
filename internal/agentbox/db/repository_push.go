package db

import (
	"context"
	"slices"
	"strings"

	"agentbox/internal/agentbox/types"
	"github.com/jackc/pgx/v5"
)

const pushSubscriptionColumns = `s.id, s.user_id, s.endpoint, s.p256dh, s.auth, s.label`

// SavePushSubscription adds a device or updates it. It writes nothing when
// nothing changed, because the dashboard repeats it on every visit.
func (r *Repository) SavePushSubscription(ctx context.Context, subscription types.PushSubscription) error {
	_, err := r.pool.Exec(ctx, `
insert into push_subscriptions as s (id, user_id, endpoint, p256dh, auth, label)
values ($1, $2, $3, $4, $5, $6)
on conflict (endpoint) do update
set user_id = excluded.user_id,
    p256dh = excluded.p256dh,
    auth = excluded.auth,
    label = excluded.label
where (s.user_id, s.p256dh, s.auth, s.label) is distinct from (excluded.user_id, excluded.p256dh, excluded.auth, excluded.label)
`, subscription.ID, subscription.UserID, subscription.Endpoint, subscription.P256dh, subscription.Auth, subscription.Label)
	return err
}

func (r *Repository) DeletePushSubscription(ctx context.Context, userID string, endpoint string) error {
	_, err := r.pool.Exec(ctx, `delete from push_subscriptions where user_id = $1 and endpoint = $2`, userID, endpoint)
	return err
}

// ListPushSubscriptions returns the devices of these people, without those of
// disabled ones.
func (r *Repository) ListPushSubscriptions(ctx context.Context, userIDs []string) ([]types.PushSubscription, error) {
	rows, err := r.pool.Query(ctx, `
select `+pushSubscriptionColumns+`
from push_subscriptions s
join users u on u.id = s.user_id
where s.user_id = any($1::text[]) and u.disabled_at is null
order by s.created_at, s.id
`, userIDs)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (types.PushSubscription, error) {
		var s types.PushSubscription
		err := row.Scan(&s.ID, &s.UserID, &s.Endpoint, &s.P256dh, &s.Auth, &s.Label)
		return s, err
	})
}

// threadNotifiesPredicate is true if user u hears about posts in thread t: they
// own it or have posted in it, and can still open it. Muting comes on top.
var threadNotifiesPredicate = `(
    t.owner_user_id = u.id
    or exists (select 1 from messages mine where mine.thread_id = t.id and mine.created_by_user_id = u.id)
  )
  and ` + strings.ReplaceAll(normalThreadAccessPredicate, "$1", "u.id")

// ClaimPostNotifications returns the devices of everyone who hears about a new
// post in a thread. exceptUserID, if any, is left out. One statement decides
// and records who gets a buzz, so of several posts at the same moment only one
// gets it, except for people who chose to hear about every post. It locks the
// thread before the rows it writes, in the same order as
// ManageThreadVisibility, so that the two can't block each other.
func (r *Repository) ClaimPostNotifications(ctx context.Context, threadID string, exceptUserID string) ([]types.PushTarget, error) {
	rows, err := r.pool.Query(ctx, `
with told as (
  select u.id
  from threads t
  join users u on u.disabled_at is null and u.id <> $2
  where t.id = $1
    and exists (select 1 from push_subscriptions device where device.user_id = u.id)
    and `+threadNotifiesPredicate+`
    and not exists (
      select 1
      from thread_reader_states state
      where state.user_id = u.id and state.thread_id = t.id and state.muted_at is not null
    )
  order by u.id
  for key share of t
), claimed as (
  insert into thread_reader_states (user_id, thread_id, last_notified_at)
  select told.id, $1, now() from told
  on conflict (user_id, thread_id) do update
  set last_notified_at = excluded.last_notified_at
  where thread_reader_states.last_notified_at is null
     or thread_reader_states.last_notified_at <= excluded.last_notified_at - interval '1 minute'
     or (select u.notify_every_post from users u where u.id = excluded.user_id)
  returning user_id
)
select `+pushSubscriptionColumns+`, s.user_id in (select user_id from claimed)
from push_subscriptions s
where s.user_id in (select id from told)
order by s.created_at, s.id
`, threadID, exceptUserID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (types.PushTarget, error) {
		var t types.PushTarget
		err := row.Scan(&t.ID, &t.UserID, &t.Endpoint, &t.P256dh, &t.Auth, &t.Label, &t.Buzz)
		return t, err
	})
}

func (r *Repository) NotifiesEveryPost(ctx context.Context, userID string) (bool, error) {
	var everyPost bool
	err := r.pool.QueryRow(ctx, `select notify_every_post from users where id = $1`, userID).Scan(&everyPost)
	return everyPost, err
}

func (r *Repository) SetNotifiesEveryPost(ctx context.Context, userID string, everyPost bool) error {
	_, err := r.pool.Exec(ctx, `update users set notify_every_post = $2 where id = $1`, userID, everyPost)
	return err
}

var pendingPostsQuery = `
with waiting as materialized (
  select u.id as user_id, t.id as thread_id, t.title, ` + strings.ReplaceAll(threadReaderSelect, "$1", "u.id") + `
  from users u
  join threads t on ` + threadNotifiesPredicate + `
  where u.id = any($1::text[])
    -- Most threads have nothing new, and this is much faster to find out.
    and exists (
      select 1
      from messages later
      where later.thread_id = t.id
        and later.created_at > u.unread_since
        and later.position > coalesce((
          select state.last_read_position
          from thread_reader_states state
          where state.user_id = u.id and state.thread_id = t.id
        ), 0)
    )
), unread as (
  select waiting.user_id, waiting.thread_id, waiting.title, newest.id as message_id, newest.created_at
  from waiting
  cross join lateral (
    select m.id, m.created_at
    from messages m
    where m.thread_id = waiting.thread_id
      and m.position > (waiting.reader->>'last_read_position')::bigint
      and (
        m.created_by_user_id is distinct from waiting.user_id
        or m.posted_via is null
        or m.posted_via not in ('dashboard', 'raycast')
      )
    order by m.position desc
    limit 1
  ) newest
  where not (waiting.reader->>'archived')::boolean
    and not (waiting.reader->>'muted')::boolean
)
select distinct on (user_id) user_id, count(*) over (partition by user_id), thread_id, title, message_id
from unread
order by user_id, created_at desc, message_id
`

// PendingPosts returns what waits for each of these people. Unread means the
// same as on the board. Someone with nothing waiting has no entry.
func (r *Repository) PendingPosts(ctx context.Context, userIDs []string) (map[string]types.PendingPosts, error) {
	rows, err := r.pool.Query(ctx, pendingPostsQuery, userIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	pending := map[string]types.PendingPosts{}
	for rows.Next() {
		var userID string
		var newest types.PendingPost
		var count int
		if err := rows.Scan(&userID, &count, &newest.ThreadID, &newest.ThreadTitle, &newest.MessageID); err != nil {
			return nil, err
		}
		pending[userID] = types.PendingPosts{Count: count, Newest: &newest}
	}
	return pending, rows.Err()
}

// threadReaderIDs lists everyone who can open a thread.
func threadReaderIDs(ctx context.Context, tx pgx.Tx, threadID string) ([]string, error) {
	rows, err := tx.Query(ctx, `
select owner_user_id from threads where id = $1
union
select membership.user_id
from thread_team_shares share
join team_memberships membership on membership.team_id = share.team_id
where share.thread_id = $1
`, threadID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// claimShareNotifications returns who hears that a thread was shared: those in
// after who are not in before, except the person sharing it and anyone who had
// access at any earlier time. It records everyone who has had access by now, so
// that sharing again tells nobody twice. The thread must be locked.
func claimShareNotifications(ctx context.Context, tx pgx.Tx, threadID string, sharedBy string, before []string, after []string) ([]string, error) {
	gained := slices.DeleteFunc(slices.Clone(after), func(id string) bool { return id == sharedBy || slices.Contains(before, id) })
	rows, err := tx.Query(ctx, `
with recorded as (
  insert into thread_reader_states (user_id, thread_id, share_notified_at, last_notified_at)
  select person, $1, now(), case when person = any($3::text[]) then now() end
  from (select distinct unnest($2::text[]) as person) people
  order by person
  on conflict (user_id, thread_id) do update
  set share_notified_at = excluded.share_notified_at,
      last_notified_at = coalesce(excluded.last_notified_at, thread_reader_states.last_notified_at)
  where thread_reader_states.share_notified_at is null
  returning user_id
)
select user_id from recorded where user_id = any($3::text[]) order by user_id
`, threadID, slices.Concat(before, after), gained)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// RecordPushOutcomes notes how sending went, and removes the devices that are
// gone.
func (r *Repository) RecordPushOutcomes(ctx context.Context, outcomes []types.PushOutcome) error {
	gone, kept, errors := []string{}, []string{}, []string{}
	for _, outcome := range outcomes {
		if outcome.Gone {
			gone = append(gone, outcome.SubscriptionID)
			continue
		}
		kept = append(kept, outcome.SubscriptionID)
		errors = append(errors, outcome.Error)
	}
	_, err := r.pool.Exec(ctx, `
with removed as (
  delete from push_subscriptions where id = any($1::text[])
)
update push_subscriptions s
set last_success_at = case when sent.error = '' then now() else s.last_success_at end,
    last_error = nullif(sent.error, '')
from unnest($2::text[], $3::text[]) as sent(id, error)
where s.id = sent.id
`, gone, kept, errors)
	return err
}
