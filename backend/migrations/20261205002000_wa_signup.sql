-- Sign-up and sign-in through WhatsApp (internal/wabot signup.go, weblink.go, login.go; docs/WA_SIGNUP.md; FEATURE_WA_SIGNUP).
--
--   * users.wa_signup_at: the account was opened from the WhatsApp chat (the number is the identity); it counts
--     as a sign-in identity in users_has_identity;
--   * wa_signups: the dialog of a chat that has no account yet (server only, 15 minutes, nothing else is kept);
--   * wa_web_links: the one-time link that opens the browser session to connect Platonus (token only as HMAC, 10 minutes,
--     single use, bound to the account and to its WhatsApp chat);
--   * wa_login_codes: the 6-digit code «WhatsApp арқылы кіру» sends to the number (HMAC only, 5 minutes, single use,
--     5 wrong tries burn it);
--   * wa_outbox.delivery_kind 'login_code' / 'link_code': the delivery of the sign-in code / of the confirmation code of a Platonus link (its text is sealed with the chat key).
--
-- The three tables are server only (RLS on, no grants to app_user); the two with a user cascade with the account.
-- Additive only.

alter table users add column wa_signup_at timestamptz;
alter table users drop constraint users_has_identity;
alter table users add constraint users_has_identity
  check (telegram_id is not null or email is not null or google_sub is not null or platonus_subject is not null or wa_signup_at is not null);

create table wa_signups (
  chat_hash   bytea primary key check (length(chat_hash) = 32),
  step        text not null check (step in ('ask_exists', 'name', 'group', 'consent')),
  name        text check (name is null or length(name) <= 80),
  study_group text check (study_group is null or length(study_group) <= 40),
  lang        text not null default 'kk' check (lang in ('kk', 'ru', 'en')),
  attempts    smallint not null default 0 check (attempts between 0 and 20),
  created_at  timestamptz not null default now(),
  expires_at  timestamptz not null
);
create index wa_signups_expiry on wa_signups (expires_at);

create table wa_web_links (
  token_hash bytea primary key check (length(token_hash) = 32),
  user_id    bigint not null references users(id) on delete cascade,
  chat_hash  bytea not null check (length(chat_hash) = 32),
  purpose    text not null default 'platonus' check (purpose in ('platonus')),
  created_at timestamptz not null default now(),
  expires_at timestamptz not null,
  used_at    timestamptz,
  -- the confirmation code the bot sends to the bound chat when the page asks to continue: the browser must type it
  -- before the token is spent, so a link forwarded to someone else cannot sign them in to the sender's account
  code_hash       bytea check (code_hash is null or length(code_hash) = 32),
  code_expires_at timestamptz,
  code_attempts   smallint not null default 0 check (code_attempts between 0 and 20),
  code_sent_at    timestamptz,
  code_sends      smallint not null default 0 check (code_sends between 0 and 20)
);
create index wa_web_links_user on wa_web_links (user_id);

create table wa_login_codes (
  id         uuid primary key default gen_random_uuid(),
  user_id    bigint not null references users(id) on delete cascade,
  chat_hash  bytea not null check (length(chat_hash) = 32),
  code_hash  bytea not null check (length(code_hash) = 32),
  attempts   smallint not null default 0 check (attempts between 0 and 20),
  created_at timestamptz not null default now(),
  expires_at timestamptz not null,
  used_at    timestamptz
);
create index wa_login_codes_user on wa_login_codes (user_id);
create index wa_login_codes_chat on wa_login_codes (chat_hash) where used_at is null;

alter table wa_signups enable row level security;
alter table wa_web_links enable row level security;
alter table wa_login_codes enable row level security;
revoke all on wa_signups, wa_web_links, wa_login_codes from app_user;

-- the data export reads the student's own rows, without the hashes
grant select (user_id, purpose, created_at, expires_at, used_at) on wa_web_links to app_user;
create policy wa_web_links_own on wa_web_links for select to app_user using (user_id = app_user_id());
grant select (user_id, attempts, created_at, expires_at, used_at) on wa_login_codes to app_user;
create policy wa_login_codes_own on wa_login_codes for select to app_user using (user_id = app_user_id());

-- the outbox: the login code is a private delivery bound to the account's current chat, like a certificate
do $$
declare c record;
begin
  for c in select conname from pg_constraint
    where conrelid = 'wa_outbox'::regclass and contype = 'c'
      and pg_get_constraintdef(oid) like '%delivery_kind%' loop
    execute format('alter table wa_outbox drop constraint %I', c.conname);
  end loop;
end $$;
alter table wa_outbox
  add constraint wa_outbox_delivery_kind_check
    check (delivery_kind in ('legacy','general','certificate','reminder','login_code','link_code')),
  add constraint wa_outbox_delivery_owner_check check (
    (delivery_kind in ('certificate','reminder','login_code','link_code') and agent_job_id is null and private_user_id is not null)
    or (delivery_kind in ('legacy','general') and private_user_id is null and private_chat_hash is null)
  );
