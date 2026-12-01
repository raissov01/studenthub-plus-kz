-- A compacted empty copy must still prevent an older device from recreating a cleared list.
create table doc_checklist_sync (
  user_id bigint primary key references users(id) on delete cascade,
  pruned_through timestamptz not null
);

alter table doc_checklist_sync enable row level security;
grant select, insert on doc_checklist_sync to app_user;
grant update (pruned_through) on doc_checklist_sync to app_user;
create policy doc_checklist_sync_own on doc_checklist_sync for all to app_user
  using (user_id = app_user_id()) with check (user_id = app_user_id());
