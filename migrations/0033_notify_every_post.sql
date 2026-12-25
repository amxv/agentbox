-- Whether this person gets a notification for every post. Otherwise they get
-- at most one per thread and minute. It covers all of their devices.
alter table users add column notify_every_post boolean not null default false;
