-- The official KATU lesson timetables (FEATURE_KATU_TIMETABLE, internal/katutt, docs/KATU_TIMETABLE.md).
--
-- Reuses the group timetable (20261114000300_study_groups.sql): each official academic group is a study_groups
-- row with source = 'katu_official' and its classes are group_timetable_entries rows with the same source. Nobody
-- is a member or a starosta of an official group: only the importer (the connection owner) writes it, and a
-- starosta's own group (source = 'manual') is never touched by the importer.
--
-- Access model:
--   * official groups and their classes are public university data: every app_user reads them (picker, timetable);
--   * app_user can never write an official group, its classes or one-day changes of them (restrictive policies on
--     top of the starosta ones; there is no starosta anyway);
--   * katu_tt_follow is the student's own choice (which official group, alerts on/off): own row only, under RLS;
--   * sources / runs (the admin report) are server-only: no grant to app_user.
--
-- Additive only: new tables, new columns with defaults.

alter table study_groups add column source text not null default 'manual' check (source in ('manual', 'katu_official'));

alter table group_timetable_entries
  add column source text not null default 'manual' check (source in ('manual', 'katu_official')),
  -- the importer's key of a class within its group (weekday|start): stable across imports, so a changed room is
  -- an edit (its one-day changes stay) and an unchanged class is no change at all
  add column source_key text,
  -- the official group's version that last wrote this class
  add column source_version integer,
  -- workbook / sheet the class came from (the admin report and «source» links)
  add column source_ref text check (length(source_ref) <= 300),
  add constraint group_timetable_entries_source_key check ((source = 'manual') = (source_key is null));
create unique index group_timetable_entries_source on group_timetable_entries (group_id, source_key) where source_key is not null;

-- one row per official group
create table katu_tt_groups (
  group_id      bigint primary key references study_groups(id) on delete cascade,
  code          text not null unique check (length(code) between 11 and 20),  -- «06-057-26-01», «01-077-23-01 а», «02-076-24-29 kk»
  base_code     text not null check (base_code ~ '^\d{2}-\d{3}-\d{2}-\d{2}$'),  -- the Platonus groupName form
  institute     text not null check (length(institute) between 2 and 160),
  course        smallint check (course between 1 and 6),
  programme     text not null default '' check (length(programme) <= 160),
  lang          text not null default '' check (lang in ('', 'kk', 'ru', 'en')),
  valid_from    date,
  valid_to      date,
  source_url    text not null check (source_url ~ '^https://' and length(source_url) <= 600),
  source_file   text not null default '' check (length(source_file) <= 300),
  source_sheet  text not null default '' check (length(source_sheet) <= 120),
  content_hash  text not null,
  version       integer not null default 1,
  changed_at    timestamptz not null default now(),  -- the classes last changed
  checked_at    timestamptz not null default now(),  -- the last import that read this group
  stale         boolean not null default false,      -- not in the institute's latest archive (kept as it was)
  check (valid_to is null or valid_from is null or valid_to >= valid_from)
);
create index katu_tt_groups_base on katu_tt_groups (base_code);
create index katu_tt_groups_pick on katu_tt_groups (institute, course, code);

-- one row per link on the university page (lesson and exam archives)
create table katu_tt_sources (
  url          text primary key check (url ~ '^https://' and length(url) <= 600),
  kind         text not null check (kind in ('lessons', 'exams', 'distance_lessons', 'distance_exams')),
  institute    text not null check (length(institute) <= 160),
  label_date   date,          -- «(обновлено 11.11.2026)» next to the link
  sha256       text,
  fetched_at   timestamptz,
  changed_at   timestamptz,   -- the archive's content last changed
  status       text not null default 'new' check (status in ('new', 'ok', 'unchanged', 'skipped', 'failed', 'gone')),
  error        text check (length(error) <= 500),
  stats        jsonb not null default '{}',
  -- a later period sheet of some group takes over on this day («07.12 по 11.12» after «19.10 по 04.12»): the archive
  -- is parsed again then even when its link, date and bytes are unchanged
  recheck_on   date,
  seen_at      timestamptz not null default now()
);

-- one row per import run: the admin report
create table katu_tt_runs (
  id           bigint generated always as identity primary key,
  trigger      text not null check (trigger in ('timer', 'admin', 'cli')),
  by_user      bigint references users(id) on delete set null,
  started_at   timestamptz not null default now(),
  finished_at  timestamptz,
  status       text not null default 'running' check (status in ('running', 'ok', 'partial', 'failed')),
  stats        jsonb not null default '{}',
  problems     jsonb not null default '[]'
);
create index katu_tt_runs_recent on katu_tt_runs (started_at desc);

-- the student's choice: group_id null = «my Platonus group» (users.study_group), hidden = do not show the official
-- timetable at all, notify = alerts about changes (off until the student turns them on)
create table katu_tt_follow (
  user_id     bigint primary key references users(id) on delete cascade,
  group_id    bigint references study_groups(id) on delete set null,
  hidden      boolean not null default false,
  notify      boolean not null default false,
  updated_at  timestamptz not null default now()
);
create index katu_tt_follow_group on katu_tt_follow (group_id) where group_id is not null;

-- ---------- RLS ----------

alter table katu_tt_groups enable row level security;
alter table katu_tt_sources enable row level security;
alter table katu_tt_runs enable row level security;
alter table katu_tt_follow enable row level security;
revoke all on katu_tt_groups, katu_tt_sources, katu_tt_runs, katu_tt_follow from app_user;

grant select on katu_tt_groups to app_user;
create policy katu_tt_groups_read on katu_tt_groups for select to app_user using (true);

grant select, insert, update, delete on katu_tt_follow to app_user;
create policy katu_tt_follow_own on katu_tt_follow for all to app_user
  using (user_id = app_user_id()) with check (user_id = app_user_id());

-- official groups and their classes: readable by every student
create policy study_groups_official_read on study_groups for select to app_user using (source = 'katu_official');
create policy group_entries_official_read on group_timetable_entries for select to app_user using (source = 'katu_official');

-- …and never writable through the API: these restrictive policies are ANDed with the starosta ones
create policy study_groups_manual_only on study_groups as restrictive for update to app_user
  using (source = 'manual') with check (source = 'manual');
create policy group_entries_manual_insert on group_timetable_entries as restrictive for insert to app_user
  with check (source = 'manual' and source_key is null);
create policy group_entries_manual_update on group_timetable_entries as restrictive for update to app_user
  using (source = 'manual') with check (source = 'manual' and source_key is null);
create policy group_entries_manual_delete on group_timetable_entries as restrictive for delete to app_user
  using (source = 'manual');
create policy group_overrides_manual_only on group_timetable_overrides as restrictive for all to app_user
  using (exists (select 1 from study_groups g where g.id = group_id and g.source = 'manual'))
  with check (exists (select 1 from study_groups g where g.id = group_id and g.source = 'manual'));

-- only one import at a time (a crashed run is closed by the next one after 30 minutes)
create unique index katu_tt_runs_one_running on katu_tt_runs ((true)) where status = 'running';

-- nobody ever becomes a member of an official group (joining runs as the owner, so RLS alone would not stop it)
create or replace function study_group_members_manual_only() returns trigger
language plpgsql set search_path = public, pg_temp as $$
begin
  if exists (select 1 from study_groups where id = new.group_id and source <> 'manual') then
    raise exception 'official groups have no members' using errcode = 'check_violation';
  end if;
  return new;
end $$;
create trigger study_group_members_manual_only before insert or update on study_group_members
  for each row execute function study_group_members_manual_only();
