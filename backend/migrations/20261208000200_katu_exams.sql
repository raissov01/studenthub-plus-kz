-- The official KATU exam schedules (internal/katutt exam_*.go, docs/KATU_TIMETABLE.md «Exam schedules»).
--
-- The daily import reads the «Расписание экзаменов» archives of the university page (katu_tt_sources keeps the
-- link's status as before); files that are not on the site (sent by an institute) are imported by hand with
-- `katu-tt import-exams <path>`. Both write here.
--
-- One source = one archive URL or one hand-imported file (its name and institute). Importing a source again replaces
-- its rows; a source that brings a group for an academic period (year + term) replaces that group's rows of the
-- period from any other source: the most recently imported schedule of a group wins. Two exceptions (ApplyExams): a
-- source with an unreadable part replaces only the groups it read, and a source re-read with unchanged bytes leaves
-- the groups a later source took over. One group may have several exams of one subject on one day (two subgroups).
--
-- Access model: exam dates are public university data, like the official class timetable: every app_user may read
-- the entries; only the server (the connection owner) writes. Sources are the admin's: no grant to app_user.
--
-- Additive only: two new tables.

create table katu_exam_sources (
  id           bigint generated always as identity primary key,
  kind         text not null check (kind in ('site', 'file')),
  ref          text not null check (length(ref) between 1 and 600),  -- the archive URL, or «file name (institute)»
  institute    text not null default '' check (length(institute) <= 160),
  sha256       text not null,
  imported_at  timestamptz not null default now(),
  stats        jsonb not null default '{}',
  unique (kind, ref)
);

create table katu_exam_entries (
  id            bigint generated always as identity primary key,
  source_id     bigint not null references katu_exam_sources(id) on delete cascade,
  -- normalised exactly like katu_tt_groups.code («06-057-25-01», «01-077-23-01 а»); base_code is the Platonus form
  code          text not null check (length(code) between 11 and 20),
  base_code     text not null check (base_code ~ '^\d{2}-\d{3}-\d{2}-\d{2}$'),
  acad_year     smallint not null check (acad_year between 2000 and 2100),  -- 2026 = the 2026-2027 academic year
  term          smallint not null check (term in (1, 2)),
  exam_date     date not null,
  subject       text not null check (length(subject) between 1 and 120),
  -- «1,2-сабақ»: the lesson numbers as written; no clock time is derived (the sheets do not give one)
  lesson_from   smallint check (lesson_from between 1 and 16),
  lesson_to     smallint check (lesson_to between 1 and 16),
  slot          text not null default '' check (length(slot) <= 40),
  room          text not null default '' check (length(room) <= 60),
  teacher       text not null default '' check (length(teacher) <= 160),
  format        text not null default '' check (length(format) <= 160),
  raw           text not null default '' check (length(raw) <= 600),       -- the cell, whitespace collapsed
  -- the cell has more lesson times than could be told apart: subject only, the reader is shown raw
  show_raw      boolean not null default false,
  lang          text not null default '' check (lang in ('', 'kk', 'ru', 'en')),
  programme     text not null default '' check (length(programme) <= 160),
  course        smallint check (course between 1 and 6),
  source_file   text not null default '' check (length(source_file) <= 300),
  source_sheet  text not null default '' check (length(source_sheet) <= 120),
  imported_at   timestamptz not null default now(),
  check (lesson_to is null or lesson_from is null or lesson_to >= lesson_from)
);
create index katu_exam_entries_group on katu_exam_entries (base_code, exam_date);
create index katu_exam_entries_period on katu_exam_entries (code, acad_year, term);
create index katu_exam_entries_source on katu_exam_entries (source_id);

-- ---------- RLS ----------

alter table katu_exam_sources enable row level security;
alter table katu_exam_entries enable row level security;
revoke all on katu_exam_sources, katu_exam_entries from app_user;

grant select on katu_exam_entries to app_user;
create policy katu_exam_entries_read on katu_exam_entries for select to app_user using (true);
