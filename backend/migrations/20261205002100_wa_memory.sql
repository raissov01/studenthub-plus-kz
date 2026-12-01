-- Durable memory of the WhatsApp assistant (internal/wabot longmem*.go; docs/WA_MEMORY.md).
--
--   * wa_mem_messages: the conversation history of one chat (private or group), every body encrypted under a key
--     derived for the chat and the row's revision. Private rows of a linked chat go with the binding (composite FK
--     like wa_agent_threads); group rows never carry a user.
--   * wa_mem_summaries: the folded older part of that history (one row per chat).
--   * wa_mem_facts: what the assistant knows about an account (name, group, language, subjects, preferences, a short
--     note): private chats only, at most 50 per user (enforced under an advisory lock), values encrypted.
--
-- Retention is a column, not a constant: the application sets expires_at from WA_MEMORY_PRIVATE_DAYS (30) and
-- WA_MEMORY_GROUP_DAYS (7); expired rows are invisible at once and swept by the periodic worker.
-- The student can read their own rows (export) but not write them; the server is the only writer. Additive only.

create table wa_mem_messages (
  id         bigint generated always as identity primary key,
  kind       text not null check (kind in ('private','group')),
  chat_hash  text not null check (chat_hash ~ '^[0-9a-f]{24}$'),
  user_id    bigint,
  role       text not null check (role in ('user','assistant')),
  rev        text not null check (length(rev) between 26 and 128),
  body_enc   text not null check (octet_length(body_enc) between 1 and 32768),
  tokens     integer not null check (tokens between 0 and 10000),
  created_at timestamptz not null default now(),
  expires_at timestamptz not null,
  check (expires_at > created_at),
  check (kind = 'private' or user_id is null),
  foreign key (user_id, chat_hash) references wa_links(user_id, agent_chat_hash) on delete cascade
);
create index wa_mem_messages_chat on wa_mem_messages(chat_hash, id);
create index wa_mem_messages_user on wa_mem_messages(user_id) where user_id is not null;
create index wa_mem_messages_expiry on wa_mem_messages(expires_at);

create table wa_mem_summaries (
  chat_hash       text primary key check (chat_hash ~ '^[0-9a-f]{24}$'),
  kind            text not null check (kind in ('private','group')),
  user_id         bigint,
  rev             text not null check (length(rev) between 26 and 128),
  summary_enc     text not null check (octet_length(summary_enc) between 1 and 32768),
  covered_through bigint not null,
  folded          integer not null default 0,
  updated_at      timestamptz not null default now(),
  expires_at      timestamptz not null,
  check (kind = 'private' or user_id is null),
  foreign key (user_id, chat_hash) references wa_links(user_id, agent_chat_hash) on delete cascade
);
create index wa_mem_summaries_user on wa_mem_summaries(user_id) where user_id is not null;
create index wa_mem_summaries_expiry on wa_mem_summaries(expires_at);

create table wa_mem_facts (
  user_id    bigint not null references users(id) on delete cascade,
  key        text not null check (key ~ '^[a-z][a-z0-9_]{0,31}$'),
  rev        text not null check (length(rev) between 26 and 128),
  value_enc  text not null check (octet_length(value_enc) between 1 and 4096),
  source     text not null check (source in ('user','agent','account','import')),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  primary key (user_id, key)
);

alter table wa_mem_messages enable row level security;
alter table wa_mem_summaries enable row level security;
alter table wa_mem_facts enable row level security;
revoke all on wa_mem_messages, wa_mem_summaries, wa_mem_facts from public, app_user;

-- read-only, own rows: the data export
grant select on wa_mem_messages, wa_mem_summaries, wa_mem_facts to app_user;
create policy wa_mem_messages_own on wa_mem_messages for select to app_user using (user_id = app_user_id());
create policy wa_mem_summaries_own on wa_mem_summaries for select to app_user using (user_id = app_user_id());
create policy wa_mem_facts_own on wa_mem_facts for select to app_user using (user_id = app_user_id());

-- Redeem moves an account to another chat by updating wa_links in place. The old chat's history must not follow
-- the account (and the composite FK would refuse the update), so it is erased first. Facts belong to the account and stay.
create function wa_mem_clear_replaced_link() returns trigger language plpgsql as $$
begin
  delete from wa_mem_messages where user_id = old.user_id;
  delete from wa_mem_summaries where user_id = old.user_id;
  return new;
end
$$;
create trigger wa_mem_replaced_link before update of chat_hash on wa_links
  for each row when (old.chat_hash is distinct from new.chat_hash)
  execute function wa_mem_clear_replaced_link();

-- A chat that talked to the bot before it was linked left rows with no account. The binding must not inherit them:
-- the number may have belonged to someone else, and their guest conversation must not open for the new owner.
create function wa_mem_claim_link() returns trigger language plpgsql as $$
begin
  -- the same lock the application takes before it writes a chat's rows (memLock("wa-mem:"+scope), scope = the first 24
  -- hex digits of wa_links.chat_hash): a guest row not yet committed finishes first and is then deleted
  perform pg_advisory_xact_lock(hashtextextended('wa-mem:' || left(encode(new.chat_hash,'hex'),24), 0));
  delete from wa_mem_messages where user_id is null and chat_hash = left(encode(new.chat_hash,'hex'),24);
  delete from wa_mem_summaries where user_id is null and chat_hash = left(encode(new.chat_hash,'hex'),24);
  return new;
end
$$;
create trigger wa_mem_claimed_link before insert or update of chat_hash on wa_links
  for each row execute function wa_mem_claim_link();
