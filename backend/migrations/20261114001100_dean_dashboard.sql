-- University / dean's office dashboard (FEATURE_DEANDASH, docs/DEANDASH.md).
-- Weekly Planning Students per university needs to know that a signed-in account made a planning action
-- (timetable_view, task_done, deadline_saved) on an Asia/Almaty day. analytics_events stays anonymous (device id
-- only); this table mirrors user_active_days: one row per account per day, no event, no content, no device id.
-- Written only while FEATURE_DEANDASH is on; read only by the server for aggregates (k >= 5).
create table if not exists user_planning_days (
  user_id bigint not null references users(id) on delete cascade,
  day     date not null,
  primary key (user_id, day)
);
create index if not exists user_planning_days_day on user_planning_days (day);

alter table user_planning_days enable row level security;
-- no policies for app_user: written and read only by the server
