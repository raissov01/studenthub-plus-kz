-- A grant is an explicit opt-in for one current chat/account binding and policy version.
-- No grant row means no capture. A new grant after revocation always gets a new ID.
create table wa_training_consents (
  id uuid primary key default gen_random_uuid(),
  subject_hash bytea not null unique check (octet_length(subject_hash)=32),
  chat_hash text not null check (chat_hash ~ '^[0-9a-f]{24}$'),
  user_id bigint,
  policy_version smallint not null,
  created_at timestamptz not null default now(),
  expires_at timestamptz not null default now() + interval '2160 hours'
    check (expires_at <= created_at + interval '2160 hours'),
  foreign key (user_id,chat_hash) references wa_links(user_id,agent_chat_hash) on delete cascade
);
create index wa_training_consents_chat on wa_training_consents(chat_hash);
create index wa_training_consents_expiry on wa_training_consents(expires_at);
create index wa_training_consents_user on wa_training_consents(user_id) where user_id is not null;

create table wa_training_examples (
  id text primary key check (length(id) between 26 and 128),
  consent_id uuid not null references wa_training_consents(id) on delete cascade,
  event_hash bytea not null check (octet_length(event_hash)=32),
  payload_enc text not null check (octet_length(payload_enc) between 1 and 32768),
  quality text not null default 'pending' check (quality in ('pending','approved','rejected')),
  created_at timestamptz not null default now(),
  expires_at timestamptz not null default now() + interval '2160 hours'
    check (expires_at <= created_at + interval '2160 hours'),
  unique(consent_id,event_hash)
);
create index wa_training_examples_expiry on wa_training_examples(expires_at);
create index wa_training_examples_review on wa_training_examples(quality,id);

-- Linking starts a new privacy scope. The lock serializes guest opt-in with a link
-- arriving concurrently. Updating an account's link in place erases the old grant.
create function wa_training_binding_change() returns trigger language plpgsql as $$
declare
  new_hash text := left(encode(new.chat_hash,'hex'),24);
begin
  perform pg_advisory_xact_lock(hashtextextended('wa_training_guest:' || new_hash,0));
  delete from wa_training_consents where chat_hash=new_hash and user_id is null;
  if tg_op='UPDATE' then
    if new.chat_hash is distinct from old.chat_hash then
      delete from wa_training_consents where user_id=old.user_id;
    end if;
  end if;
  return new;
end
$$;
create trigger wa_training_binding before insert or update of chat_hash on wa_links
  for each row execute function wa_training_binding_change();

alter table wa_training_consents enable row level security;
alter table wa_training_examples enable row level security;
revoke all on wa_training_consents,wa_training_examples from public,app_user;
