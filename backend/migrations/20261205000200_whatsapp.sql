-- WhatsApp bot (internal/wabot, docs/WHATSAPP_BOT.md; FEATURE_WHATSAPP, off by default).
--
-- Access model:
--   * wa_link_codes: one-time codes «WhatsApp қосу» issues (HMAC-SHA256 of the code with WA_DATA_KEY, never the code
--     itself), 10 minutes, single use; server only;
--   * wa_links: the student's WhatsApp chat bound to the account: chat_hash = HMAC-SHA256 of the normalised chat id
--     (phone@s.whatsapp.net) for lookups, chat_enc = the same id AES-256-GCM encrypted (the only way to send to it
--     later); the student reads their own row (export: linked_at and the reminder switch, never the ciphertext);
--   * wa_sessions: the short-lived state of a private chat (the certificate dialog), keyed by chat_hash, expires;
--   * wa_cert_pending: certificates submitted from WhatsApp whose PDF is not issued yet (sent when ready);
--   * wa_remind_sends: «already reminded» log of the opt-in WhatsApp lesson reminders (never twice);
--   * everything cascades with the account. No group message is stored anywhere.
--
-- Additive only: new tables.

create table wa_link_codes (
  code_hash  bytea primary key check (length(code_hash) = 32),
  user_id    bigint not null references users(id) on delete cascade,
  created_at timestamptz not null default now(),
  expires_at timestamptz not null,
  used_at    timestamptz
);
create index wa_link_codes_user on wa_link_codes (user_id);

create table wa_links (
  user_id        bigint primary key references users(id) on delete cascade,
  chat_hash      bytea not null unique check (length(chat_hash) = 32),
  chat_enc       text not null check (length(chat_enc) <= 512),
  linked_at      timestamptz not null default now(),
  -- «Сабақ туралы WhatsApp-қа еске салу»: off unless the student turns it on in the web settings
  remind_lessons boolean not null default false
);

create table wa_sessions (
  chat_hash  bytea primary key check (length(chat_hash) = 32),
  user_id    bigint references users(id) on delete cascade,
  state      jsonb not null check (pg_column_size(state) <= 16384),
  expires_at timestamptz not null
);

create table wa_cert_pending (
  user_id        bigint not null references users(id) on delete cascade,
  application_id integer not null,
  languages      text not null default '' check (length(languages) <= 20),
  created_at     timestamptz not null default now(),
  next_at        timestamptz not null default now(),
  primary key (user_id, application_id)
);

create table wa_remind_sends (
  user_id bigint not null references users(id) on delete cascade,
  on_date date not null,
  starts  time not null,
  sent_at timestamptz not null default now(),
  primary key (user_id, on_date, starts)
);
create index wa_remind_sends_date on wa_remind_sends (on_date);

alter table wa_link_codes enable row level security;
alter table wa_links enable row level security;
alter table wa_sessions enable row level security;
alter table wa_cert_pending enable row level security;
alter table wa_remind_sends enable row level security;
revoke all on wa_link_codes, wa_links, wa_sessions, wa_cert_pending, wa_remind_sends from app_user;

grant select (user_id, linked_at, remind_lessons) on wa_links to app_user;
create policy wa_links_own on wa_links for select to app_user using (user_id = app_user_id());

-- the owner's switches (admin API, audited): the kill switch and blocked groups (by the hash the bot logs)
create table wa_control (
  id         boolean primary key default true check (id),
  paused     boolean not null default false,
  updated_by bigint references users(id) on delete set null,
  updated_at timestamptz not null default now()
);
insert into wa_control (id) values (true);

create table wa_group_blocks (
  group_hash text primary key check (group_hash ~ '^[0-9a-f]{24}$'),
  created_by bigint references users(id) on delete set null,
  created_at timestamptz not null default now()
);

alter table wa_control enable row level security;
alter table wa_group_blocks enable row level security;
revoke all on wa_control, wa_group_blocks from app_user;
