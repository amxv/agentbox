-- One browser or phone that agreed to notifications. The endpoint is the
-- address that its push service gave it, and the two keys encrypt what is sent
-- there. A device belongs to whoever turned notifications on last.
create table push_subscriptions (
  id text primary key,
  user_id text not null references users(id) on delete cascade,
  endpoint text not null unique,
  p256dh text not null,
  auth text not null,
  label text not null,
  created_at timestamptz not null default now(),
  last_success_at timestamptz,
  last_error text
);

create index push_subscriptions_user_id_idx on push_subscriptions (user_id);

-- When this person last got a notification about this thread.
alter table thread_reader_states add column last_notified_at timestamptz;
