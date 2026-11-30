-- The agent's 24-hex chat scope is the prefix of the existing full HMAC on wa_links.
-- A composite FK prevents delayed linked work being written for a previous binding.
alter table wa_links
  add column agent_chat_hash text generated always as (left(encode(chat_hash, 'hex'), 24)) stored,
  add unique (user_id, agent_chat_hash),
  add unique (user_id, chat_hash);

-- Legacy certificate and grade dialogs already used the full chat HMAC. Preserve
-- dialogs whose owner still holds that binding. Never transfer a pending confirmation.
alter table wa_sessions add constraint wa_sessions_current_binding
  foreign key (user_id,chat_hash) references wa_links(user_id,chat_hash) on delete cascade not valid;
delete from wa_sessions s where not exists (
  select 1 from wa_links l where l.user_id=s.user_id and l.chat_hash=s.chat_hash
);
alter table wa_sessions validate constraint wa_sessions_current_binding;
alter table wa_sessions alter column user_id set not null;
create index wa_sessions_expiry on wa_sessions(expires_at);

create table wa_agent_threads (
  chat_hash text not null check (chat_hash ~ '^[0-9a-f]{24}$'),
  user_id bigint,
  scope_id bigint generated always as (coalesce(user_id, 0)) stored,
  revision text not null check (length(revision) between 26 and 128),
  payload_enc text not null check (octet_length(payload_enc) between 1 and 8388608),
  queue_recover_at timestamptz,
  queue_recoveries smallint not null default 0 check (queue_recoveries between 0 and 3),
  created_at timestamptz not null default now(),
  expires_at timestamptz not null default now() + interval '24 hours'
    check (expires_at <= created_at + interval '24 hours'),
  primary key (chat_hash, scope_id),
  foreign key (user_id, chat_hash) references wa_links(user_id, agent_chat_hash) on delete cascade
);
create index wa_agent_threads_expiry on wa_agent_threads(expires_at);
create index wa_agent_threads_recovery on wa_agent_threads(queue_recover_at) where queue_recover_at is not null;
create index wa_agent_threads_user on wa_agent_threads(user_id) where user_id is not null;

create table wa_agent_jobs (
  id uuid primary key default gen_random_uuid(),
  idem text not null unique check (idem ~ '^[0-9a-f]{64}$'),
  chat_hash text not null check (chat_hash ~ '^[0-9a-f]{24}$'),
  user_id bigint,
  foreign key (user_id, chat_hash) references wa_links(user_id, agent_chat_hash) on delete cascade,
  chat_enc text not null check (octet_length(chat_enc) between 1 and 512),
  request_enc text not null check (octet_length(request_enc) <= 9437184),
  checkpoint_enc text not null check (octet_length(checkpoint_enc) <= 16777216),
  result_enc text not null default '' check (octet_length(result_enc) <= 262144),
  status text not null default 'queued' check (status in ('queued','running','completed','failed','cancelled')),
  attempts integer not null default 0,
  lease_token uuid,
  lease_until timestamptz,
  next_at timestamptz not null default now(),
  outbox_id uuid references wa_outbox(id) on delete set null,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  expires_at timestamptz not null default now() + interval '24 hours'
    check (expires_at <= created_at + interval '24 hours')
);
create index wa_agent_jobs_pending on wa_agent_jobs(next_at, created_at) where status in ('queued','running');
create index wa_agent_jobs_chat on wa_agent_jobs(chat_hash, created_at desc);
create index wa_agent_jobs_user on wa_agent_jobs(user_id) where user_id is not null;
create index wa_agent_jobs_expiry on wa_agent_jobs(expires_at);

-- Both directions are intentional. Acknowledging an individual delivery clears the job's
-- receipt. Expiring or unlinking a job retracts every pending delivery, including split messages.
alter table wa_outbox
  add column delivery_seq bigint generated always as identity,
  add column agent_job_id uuid references wa_agent_jobs(id) on delete cascade,
  add column agent_body_enc text,
  add column delivery_kind text not null default 'legacy' check (delivery_kind in ('legacy','general','certificate','reminder')),
  add column private_user_id bigint,
  add column private_chat_hash bytea,
  add foreign key (private_user_id,private_chat_hash)
    references wa_links(user_id,chat_hash) match full on delete cascade,
  add check (
    (delivery_kind in ('certificate','reminder') and agent_job_id is null and private_user_id is not null)
    or (delivery_kind in ('legacy','general') and private_user_id is null and private_chat_hash is null)
  ),
  add check (
    (agent_job_id is null and agent_body_enc is null)
    or (agent_job_id is not null and agent_body_enc is not null and
        octet_length(agent_body_enc) between 1 and 16384 and
        body = '' and doc_name = '' and doc_mime = '' and doc_data is null)
  );
create index wa_outbox_agent_job on wa_outbox(agent_job_id,delivery_seq) where agent_job_id is not null;
create index wa_outbox_private_user on wa_outbox(private_user_id) where private_user_id is not null;
create index wa_outbox_created on wa_outbox(created_at,delivery_seq);

-- Redeem replaces an existing account's chat by updating the wa_links row in place.
-- Erase the old chat's linked state before the composite FK checks the replacement.
create function wa_agent_clear_replaced_link() returns trigger language plpgsql as $$
begin
  delete from wa_sessions where user_id = old.user_id and chat_hash = old.chat_hash;
  delete from wa_outbox where private_user_id = old.user_id and private_chat_hash = old.chat_hash;
  delete from wa_agent_threads where user_id = old.user_id;
  delete from wa_agent_jobs where user_id = old.user_id;
  return new;
end
$$;
create trigger wa_agent_replaced_link before update of chat_hash on wa_links
  for each row when (old.chat_hash is distinct from new.chat_hash)
  execute function wa_agent_clear_replaced_link();

-- Re-enabling reminders later must not release a notice from a cancelled subscription.
create function wa_outbox_cancel_reminders() returns trigger language plpgsql as $$
begin
  delete from wa_outbox where private_user_id=old.user_id and delivery_kind='reminder';
  return new;
end
$$;
create trigger wa_outbox_reminders_disabled after update of remind_lessons on wa_links
  for each row when (old.remind_lessons and not new.remind_lessons)
  execute function wa_outbox_cancel_reminders();

-- Anonymous bearer capabilities never appear as lookup keys. Only the encrypted envelope
-- contains the capability and quiz. Admission in the server enforces aggregate quotas.
create table wa_agent_artifacts (
  code_hash bytea primary key check (octet_length(code_hash) = 32),
  owner_hash text not null check (owner_hash ~ '^[0-9a-f]{24}$'),
  payload_enc text not null check (octet_length(payload_enc) between 1 and 12582912),
  created_at timestamptz not null default now(),
  expires_at timestamptz not null check (expires_at <= created_at + interval '24 hours')
);
create index wa_agent_artifacts_expiry on wa_agent_artifacts(expires_at);
create index wa_agent_artifacts_owner on wa_agent_artifacts(owner_hash);

alter table wa_agent_threads enable row level security;
alter table wa_agent_jobs enable row level security;
alter table wa_agent_artifacts enable row level security;
revoke all on wa_agent_threads, wa_agent_jobs, wa_agent_artifacts from public, app_user;
