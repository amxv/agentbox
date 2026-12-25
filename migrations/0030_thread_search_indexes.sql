-- Search looks for the typed text anywhere in a title or message, which only a
-- trigram index can answer without reading every row. Searches shorter than
-- three characters can't use these indexes. Building them blocks new posts for
-- a few seconds.
create extension if not exists pg_trgm;

create index messages_body_trgm_idx
  on messages using gin (body gin_trgm_ops);

create index threads_title_trgm_idx
  on threads using gin (title gin_trgm_ops);

-- A new trigram index is recorded as having one row per trigram, over a
-- thousand times too many, so Postgres avoids it for longer texts. This
-- corrects the number.
analyze messages, threads;
