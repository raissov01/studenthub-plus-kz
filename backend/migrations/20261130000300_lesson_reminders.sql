-- «Сабаққа 15 минут қалды» (internal/lessonremind, docs/PUSH.md → «Сабақ пен баға»): a browser push before each
-- class of the student's timetable (the followed official KATU group, their study groups and the timetable they
-- keep on their device), and a separate switch for «Жаңа баға» (notify category 'grades').
--
-- Access model:
--   * lesson_remind_prefs is the student's own choice (on/off, 10/15/30 minutes) plus a copy of the device timetable
--     the browser sends so the server knows those classes too: own row only, under RLS (settings, export);
--   * lesson_remind_sends is the server's «already reminded» log (never twice): server-only, no grant to app_user;
--   * both cascade with the account.
--
-- Additive only: new tables, a new column with a default.

create table lesson_remind_prefs (
  user_id     bigint primary key references users(id) on delete cascade,
  -- no row = on with 15 minutes: nothing is sent anyway until the student turns browser notifications on
  enabled     boolean not null default true,
  minutes     smallint not null default 15 check (minutes in (10, 15, 30)),
  -- the device timetable (frontend TimetableEntry: wd, t, end, name, room), validated by the API
  own_entries jsonb not null default '[]' check (jsonb_typeof(own_entries) = 'array' and jsonb_array_length(own_entries) <= 120
                                                 and pg_column_size(own_entries) <= 65536),
  own_synced_at timestamptz,
  updated_at  timestamptz not null default now()
);

-- one row per reminded class: (student, date, start) is reminded at most once
create table lesson_remind_sends (
  user_id  bigint not null references users(id) on delete cascade,
  on_date  date not null,
  starts   time not null,
  subject  text not null check (length(subject) <= 200),
  sent_at  timestamptz not null default now(),
  primary key (user_id, on_date, starts)
);
create index lesson_remind_sends_date on lesson_remind_sends (on_date);

alter table lesson_remind_prefs enable row level security;
alter table lesson_remind_sends enable row level security;
revoke all on lesson_remind_prefs, lesson_remind_sends from app_user;

grant select, insert, update, delete on lesson_remind_prefs to app_user;
create policy lesson_remind_prefs_own on lesson_remind_prefs for all to app_user
  using (user_id = app_user_id()) with check (user_id = app_user_id());

-- «Жаңа баға» gets its own switch (it was part of «groups»): a student who had turned «groups» off keeps it off
alter table notify_prefs add column grades boolean not null default true;
update notify_prefs set grades = groups;
