-- One introduction per group, including after reconnects/replayed join events. No group members or messages.
create table wa_group_welcomes (
  group_hash text primary key check (length(group_hash) = 24),
  outbox_id uuid references wa_outbox(id) on delete set null,
  created_at timestamptz not null default now()
);
alter table wa_group_welcomes enable row level security;
revoke all on wa_group_welcomes from app_user;
