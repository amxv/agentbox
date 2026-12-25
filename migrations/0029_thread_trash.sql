-- A deleted thread stays as a hidden row for 30 days, so that its owner can
-- restore it. After that it is removed for good.
alter table threads add column deleted_at timestamptz;

create index threads_deleted_at_idx
  on threads (deleted_at, id)
  where deleted_at is not null;

-- Removing a thread's rows also removes the only record of its files, so each
-- file is queued here first.
alter table upload_cleanup_objects drop constraint upload_cleanup_objects_object_kind_check;
alter table upload_cleanup_objects
  add constraint upload_cleanup_objects_object_kind_check
  check (object_kind in ('staging', 'final_candidate', 'deleted_thread'));
