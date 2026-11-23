-- Platonus data cached for a connected student (internal/platonus/live, docs/PLATONUS.md «Деректер»).
--
-- The student's decision changed the earlier rule («grades and the transcript are never stored server-side»): SIVA
-- now keeps the last answer of each Platonus screen so the app shows it without calling Platonus on every visit and
-- so a new mark can be announced. Every table hangs off platonus_links (on delete cascade): disconnecting Platonus
-- (DELETE /api/me/platonus) or deleting the account removes the cached data with the session.
--
-- * platonus_snapshots: one row per (student, kind), the parsed answer as jsonb and when it was fetched. Kinds:
--   card (ids + GPA tiles, never the name/IIN/address), transcript, exams, gradebook, iup, calendar, applications
--   (the student service centre list). The class timetable is deliberately not a kind (KATU does not keep it in
--   Platonus). semester_key is the term the row was fetched for (iup and calendar are refreshed once a semester).
-- * platonus_sync: cadence bookkeeping per student: last daily run (transcript, card, exams, gradebook,
--   applications), last semester run (iup, calendar) and its term, the last outcome as a short code (never a
--   Platonus message), and a claim (running_since) so the cron and a manual refresh never run at once.
-- * platonus_profile_fill: the profile fields SIVA filled from Platonus and the value it wrote. A later sync
--   overwrites a field only while it still holds that value: a field the student changed by hand is left alone.
--
-- app_user reads its own rows (RLS, select only: the data export and nothing else); every write is the server's.

create table platonus_snapshots (
  user_id      bigint not null references platonus_links(user_id) on delete cascade,
  kind         text not null check (kind in ('card', 'transcript', 'exams', 'gradebook', 'iup', 'calendar', 'applications')),
  data         jsonb not null check (pg_column_size(data) <= 2000000),
  semester_key text check (semester_key is null or semester_key ~ '^[0-9]{4}-(-?[0-9])$'),
  fetched_at   timestamptz not null default now(),
  primary key (user_id, kind)
);

create table platonus_sync (
  user_id        bigint primary key references platonus_links(user_id) on delete cascade,
  daily_at       timestamptz,
  semester_at    timestamptz,
  semester_key   text check (semester_key is null or semester_key ~ '^[0-9]{4}-(-?[0-9])$'),
  last_status    text check (last_status is null or last_status in ('ok', 'partial', 'expired', 'error')),
  last_error     text check (last_error is null or last_error ~ '^[a-z_]{1,40}(,[a-z_]{1,40})*$'),
  running_since  timestamptz,
  updated_at     timestamptz not null default now()
);
create index platonus_sync_daily on platonus_sync (daily_at nulls first);

create table platonus_profile_fill (
  user_id bigint not null references platonus_links(user_id) on delete cascade,
  field   text not null check (field in ('course', 'faculty', 'study_group')),
  value   text not null check (char_length(value) between 1 and 80),
  set_at  timestamptz not null default now(),
  primary key (user_id, field)
);

alter table platonus_snapshots enable row level security;
alter table platonus_sync enable row level security;
alter table platonus_profile_fill enable row level security;
revoke all on platonus_snapshots, platonus_sync, platonus_profile_fill from app_user;
grant select on platonus_snapshots, platonus_sync, platonus_profile_fill to app_user;
create policy platonus_snapshots_own on platonus_snapshots for select to app_user using (user_id = app_user_id());
create policy platonus_sync_own on platonus_sync for select to app_user using (user_id = app_user_id());
create policy platonus_profile_fill_own on platonus_profile_fill for select to app_user using (user_id = app_user_id());
