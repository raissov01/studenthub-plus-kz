-- «Қате бар» on the campus map (internal/campusmap, docs/CAMPUS_MAP.md): a signed-in student reports that a building or
-- a place on the map is wrong; a moderator checks it in the shared queue (kind campus_map_fix), writes the correction
-- and approves; the correction is an overlay the app applies on top of its static data file
-- (frontend/src/lib/data/campus-map.json). Nothing is sent to OpenStreetMap or 2GIS automatically.
--
-- * campus_map_reports: one row per report (the student's own data: export under RLS, deleted with the account).
--   target = a building id of the data file (b1, c6) or a place id (g + 2GIS id); the server checks the shape only.
-- * campus_map_fixes: the approved corrections, server-only (app_user has no grant). Not linked to the student: the
--   report it came from is a nullable reference, so deleting the account keeps the fix and drops the link.

create table campus_map_reports (
  id            bigint generated always as identity primary key,
  user_id       bigint not null references users(id) on delete cascade,
  target        text not null check (target ~ '^(b[0-9]{1,3}|c[0-9]{1,2}|g[0-9]{6,20})$'),
  target_name   text not null default '' check (length(target_name) <= 160),
  reason        text not null check (reason in ('name', 'place', 'hours', 'gone', 'other')),
  body          text not null default '' check (length(body) <= 300),
  status        text not null default 'pending' check (status in ('pending', 'fixed', 'rejected')),
  submission_id bigint references submissions(id) on delete set null,
  created_at    timestamptz not null default now()
);
create index campus_map_reports_user_day on campus_map_reports (user_id, created_at);
create index campus_map_reports_submission on campus_map_reports (submission_id) where submission_id is not null;

create table campus_map_fixes (
  id          bigint generated always as identity primary key,
  target      text not null check (target ~ '^(b[0-9]{1,3}|c[0-9]{1,2}|g[0-9]{6,20})$'),
  patch       jsonb not null check (jsonb_typeof(patch) = 'object' and patch <> '{}'::jsonb),
  report_id   bigint references campus_map_reports(id) on delete set null,
  approved_at timestamptz not null default now()
);
create index campus_map_fixes_target on campus_map_fixes (target, id);

alter table campus_map_reports enable row level security;
alter table campus_map_fixes enable row level security;
revoke all on campus_map_reports, campus_map_fixes from app_user;
grant select on campus_map_reports to app_user;
create policy campus_map_reports_own on campus_map_reports for select to app_user using (user_id = app_user_id());
