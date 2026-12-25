-- How each message was posted. Null means it predates this column.
alter table messages
  add column posted_via text
    constraint messages_posted_via_known
    check (posted_via in ('dashboard', 'raycast', 'api_key', 'assistant'));

-- Messages up to this moment count as read. Existing users get the time of
-- this migration, so nothing that is already here becomes unread.
alter table users add column unread_since timestamptz not null default now();

-- One person's private state for one thread. Teammates never see it, and it
-- never grants access. A thread is archived while no message has a later
-- position than archived_through, so a new message brings it back.
create table thread_reader_states (
  user_id text not null references users(id) on delete cascade,
  thread_id text not null references threads(id) on delete cascade,
  last_read_position bigint not null default 0,
  archived_through bigint,
  muted_at timestamptz,
  updated_at timestamptz not null default now(),
  primary key (user_id, thread_id)
);
