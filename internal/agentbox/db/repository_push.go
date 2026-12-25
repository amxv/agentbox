package db

import (
	"context"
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

func (r *Repository) ListPushSubscriptions(ctx context.Context, userID string) ([]types.PushSubscription, error) {
	return r.queryPushSubscriptions(ctx, `
select `+pushSubscriptionColumns+`
from push_subscriptions s
where s.user_id = $1
order by s.created_at, s.id
`, userID)
}

// ListPushSubscriptionsForPost returns the devices of everyone who hears about
// a new message in a thread: its owner and whoever has posted in it, as long as
// they can still open it and haven't muted it. exceptUserID, if any, is left out.
func (r *Repository) ListPushSubscriptionsForPost(ctx context.Context, threadID string, exceptUserID string) ([]types.PushSubscription, error) {
	return r.queryPushSubscriptions(ctx, `
select `+pushSubscriptionColumns+`
from push_subscriptions s
join users u on u.id = s.user_id
join threads t on t.id = $1
where u.disabled_at is null
  and u.id <> $2
  and (
    t.owner_user_id = u.id
    or exists (select 1 from messages m where m.thread_id = t.id and m.created_by_user_id = u.id)
  )
  and `+strings.ReplaceAll(normalThreadAccessPredicate, "$1", "u.id")+`
  and not exists (
    select 1
    from thread_reader_states state
    where state.user_id = u.id and state.thread_id = t.id and state.muted_at is not null
  )
order by s.created_at, s.id
`, threadID, exceptUserID)
}

func (r *Repository) queryPushSubscriptions(ctx context.Context, query string, args ...any) ([]types.PushSubscription, error) {
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (types.PushSubscription, error) {
		var s types.PushSubscription
		err := row.Scan(&s.ID, &s.UserID, &s.Endpoint, &s.P256dh, &s.Auth, &s.Label)
		return s, err
	})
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
