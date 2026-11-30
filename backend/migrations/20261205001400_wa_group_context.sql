-- Group prompt history is short-lived, independent of private threads and delivery queues.
create table wa_group_context (
  group_hash text primary key check (group_hash ~ '^[0-9a-f]{64}$'),
  revision text not null check (revision ~ '^[A-Z2-7]{26,128}$'),
  payload_enc text not null check (octet_length(payload_enc) between 1 and 51200),
  updated_at timestamptz not null default statement_timestamp(),
  expires_at timestamptz not null default (statement_timestamp() + interval '30 minutes')
    check (expires_at > updated_at and expires_at <= updated_at + interval '30 minutes')
);
create index wa_group_context_expiry on wa_group_context(expires_at, group_hash);

-- A removal changes the generation even if there is no row yet. In-flight answers
-- cannot insert a new row after a removal erased the old context.
create table wa_group_context_generation (
  singleton boolean primary key default true check (singleton),
  generation bigint not null default 0
);
insert into wa_group_context_generation default values;

alter table wa_group_context enable row level security;
alter table wa_group_context_generation enable row level security;
revoke all on wa_group_context, wa_group_context_generation from public, app_user;
