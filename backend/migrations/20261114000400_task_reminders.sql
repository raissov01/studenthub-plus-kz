-- Spec 02 «Тапсырмалар»: assignments live on the student's device (localStorage); this is only the
-- server copy needed to remind about one (internal/tasks, FEATURE_ASSIGNMENTS). It holds the title
-- and the due moment, nothing else, and goes with the account (cascade).
--
-- task_key is the device's own id of the assignment, so a retried PUT is an upsert, never a duplicate.
-- eve_at (19:00 Almaty the evening before) and h2_at (2 hours before) are fixed when the due moment
-- is saved; sent_*_at mark a reminder as handled (sent, or skipped because it came too late).
-- Additive: a new table only.

create table task_reminders (
  id          bigint generated always as identity primary key,
  user_id     bigint not null references users(id) on delete cascade,
  task_key    text not null check (task_key ~ '^[A-Za-z0-9_-]{1,64}$'),
  title       text not null check (char_length(title) between 1 and 200),
  due_at      timestamptz not null,
  -- a deadline without a time: due_at is 23:59 Almaty and the message names the day only
  all_day     boolean not null default false,
  eve_at      timestamptz,
  h2_at       timestamptz not null,
  sent_eve_at timestamptz,
  sent_h2_at  timestamptz,
  created_at  timestamptz not null default now(),
  updated_at  timestamptz not null default now(),
  unique (user_id, task_key)
);
create index task_reminders_due on task_reminders (h2_at) where sent_h2_at is null;

alter table task_reminders enable row level security;
-- the student reads, writes and deletes only their own rows; the cron runs as the connection owner
grant select, insert, delete on task_reminders to app_user;
grant update (title, due_at, all_day, eve_at, h2_at, sent_eve_at, sent_h2_at, updated_at) on task_reminders to app_user;
create policy task_reminders_own on task_reminders for all to app_user
  using (user_id = app_user_id()) with check (user_id = app_user_id());
