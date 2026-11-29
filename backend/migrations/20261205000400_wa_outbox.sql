-- The WhatsApp bot's outbox (internal/wabot outbox.go): what the bot sends on its own (ready certificates, opt-in
-- reminders, group timetable posts) waits here until the wabot container acknowledges it was sent (at-least-once,
-- up to 5 tries, then dropped; everything older than a day is dropped). Server only. The chat id is AES-256-GCM
-- encrypted; a certificate PDF is kept only until it is acknowledged.
--
-- Also: wa_links.remind_next_at, the cursor of the lesson-reminder scan (every linked student gets a turn).

create table wa_outbox (
  id         uuid primary key default gen_random_uuid(),
  chat_enc   text not null check (length(chat_enc) <= 512),
  body       text not null default '' check (length(body) <= 4000),
  doc_name   text not null default '' check (length(doc_name) <= 120),
  doc_mime   text not null default '' check (length(doc_mime) <= 60),
  doc_data   bytea check (doc_data is null or length(doc_data) <= 20971520),
  created_at timestamptz not null default now(),
  next_at    timestamptz not null default now(),
  tries      smallint not null default 0 check (tries between 0 and 20)
);
create index wa_outbox_next on wa_outbox (next_at);

alter table wa_links add column remind_next_at timestamptz not null default now();
create index wa_links_remind on wa_links (remind_next_at) where remind_lessons;

alter table wa_outbox enable row level security;
revoke all on wa_outbox from app_user;
