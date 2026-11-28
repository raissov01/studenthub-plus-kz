-- Subgroup markers of the official KATU lessons (docs/KATU_TIMETABLE.md, internal/subgroup).
--
-- A lab subject is split in two on the sheets («Python тілінде программалау (А)» on Tuesday, «… (Б)» on Thursday): a
-- student attends one of them. The importer now strips the marker from the subject and stores it normalised
-- (A, B, C, 1…4) in group_timetable_entries.subgroup; subject_raw keeps the text it was read from.
-- katu_tt_subgroup is the student's own choice: one row per (group, subject) with subject_key '' = «for every subject».
-- No row = «білмеймін»: both subgroups show, tagged.
--
-- Additive only: two columns with defaults, one new table (own rows under RLS; revoke-then-grant).

alter table group_timetable_entries
  add column subgroup text not null default '' check (subgroup ~ '^([A-C1-4])?$'),
  add column subject_raw text not null default '' check (length(subject_raw) <= 300);

create table katu_tt_subgroup (
  user_id      bigint not null references users(id) on delete cascade,
  group_id     bigint not null references study_groups(id) on delete cascade,
  -- '' = every subject; else internal/subgroup.SubjectKey of the subject (lower case, spaces collapsed)
  subject_key  text not null default '' check (length(subject_key) <= 120),
  subgroup     text not null check (subgroup ~ '^[A-C1-4]$'),
  updated_at   timestamptz not null default now(),
  primary key (user_id, group_id, subject_key)
);

alter table katu_tt_subgroup enable row level security;
revoke all on katu_tt_subgroup from app_user;
grant select, insert, update, delete on katu_tt_subgroup to app_user;
create policy katu_tt_subgroup_own on katu_tt_subgroup for all to app_user
  using (user_id = app_user_id()) with check (user_id = app_user_id());
