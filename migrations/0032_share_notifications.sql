-- When this person was first able to open the thread because it was shared with
-- a team. They hear about that once, however often it is shared again.
alter table thread_reader_states add column share_notified_at timestamptz;
