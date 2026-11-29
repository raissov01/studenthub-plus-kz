-- WhatsApp groups that asked the bot to post their official KATU timetable (internal/wabot grouptt.go,
-- docs/WHATSAPP_BOT.md «Топ кестесі»). Only a WhatsApp group admin turns it on («Сива, кестені жазып тұр <топ>»).
--
-- Access model: server only (no app_user grants). group_hash = the HMAC the bot logs (WA_DATA_KEY); chat_enc = the group
-- id AES-256-GCM encrypted, the only way to post to it; enabled_by = the HMAC of the admin who turned it on. No member,
-- phone number or message is stored. The timetable itself is public university data (katu_tt_groups).
--
-- Additive only: new tables.

create table wa_group_timetable (
  group_hash    text primary key check (group_hash ~ '^[0-9a-f]{24}$'),
  chat_enc      text not null check (length(chat_enc) <= 512),
  tt_group_id   bigint not null references study_groups(id) on delete cascade,
  code          text not null check (length(code) between 5 and 20),
  status        text not null default 'pending' check (status in ('pending', 'active')),
  lang          text not null default 'kk' check (lang in ('kk', 'ru', 'en')),
  reminders     boolean not null default false,
  enabled_by    text not null check (enabled_by ~ '^[0-9a-f]{24}$'),
  created_at    timestamptz not null default now(),
  updated_at    timestamptz not null default now(),
  last_digest   date,     -- the morning digest was handled for this date (sent or skipped: holiday / no classes)
  last_sunday   date,     -- the Sunday-evening «ертеңгі кесте» was handled for this date
  sent_on       date,     -- proactive messages counted for this date …
  sent_count    smallint not null default 0 check (sent_count between 0 and 50),
  last_version  integer   -- katu_tt_groups.version at the last digest («кесте өзгерді»)
);
create index wa_group_timetable_active on wa_group_timetable (status) where status = 'active';

-- «сабақ 10 минуттан кейін»: one row per reminded class (never twice)
create table wa_group_remind_sends (
  group_hash text not null references wa_group_timetable(group_hash) on delete cascade,
  on_date    date not null,
  starts     time not null,
  primary key (group_hash, on_date, starts)
);

alter table wa_group_timetable enable row level security;
alter table wa_group_remind_sends enable row level security;
revoke all on wa_group_timetable, wa_group_remind_sends from app_user;
