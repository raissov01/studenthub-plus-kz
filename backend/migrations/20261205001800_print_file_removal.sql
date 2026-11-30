-- A tombstone denies access immediately. Physical removal can be retried until
-- acknowledged, including for tombstones created before this migration.
alter table print_files add column removed_at timestamptz
  check (removed_at is null or deleted_at is not null);
create index print_files_pending_removal on print_files (id)
  where deleted_at is not null and removed_at is null;
comment on column print_files.deleted_at is 'Download disabled and physical removal scheduled.';
comment on column print_files.removed_at is 'Storage entry removed or confirmed absent.';

-- The users foreign key sets user_id to null during deletion. Tombstone in
-- that same transaction, including uploads committed while it waited on a user lock.
create function print_files_tombstone_on_owner_delete() returns trigger language plpgsql as $$
begin
  new.deleted_at := now();
  return new;
end
$$;
create trigger print_files_tombstone_on_owner_delete before update of user_id on print_files
  for each row when (old.user_id is not null and new.user_id is null and new.deleted_at is null)
  execute function print_files_tombstone_on_owner_delete();

-- Uploads always start with an owner. Reconcile files the old account hook
-- could miss if an upload committed after the hook ran.
update print_files set deleted_at = now() where user_id is null and deleted_at is null;
