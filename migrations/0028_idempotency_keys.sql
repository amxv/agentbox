-- A caller can name a write with its own key, so that repeating the request
-- returns the first result instead of posting twice. The fingerprint is a hash
-- of what was sent, which tells a repeat from a different request that reuses
-- the key. Keys belong to a person, and threads and messages count separately.
alter table messages
  add column idempotency_key text,
  add column idempotency_fingerprint text;

alter table threads
  add column idempotency_key text,
  add column idempotency_fingerprint text;

create unique index messages_idempotency_key_idx
  on messages (created_by_user_id, idempotency_key)
  where idempotency_key is not null;

create unique index threads_idempotency_key_idx
  on threads (created_by_user_id, idempotency_key)
  where idempotency_key is not null;
