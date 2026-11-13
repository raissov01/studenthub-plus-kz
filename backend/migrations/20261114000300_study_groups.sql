-- Study groups and the group timetable (FEATURE_GROUPS, internal/groups, docs/groups.md).
--
-- A group belongs to a university and has a name («ВТ-21-1») and a join code. Any signed-in
-- student creates one and becomes its starosta (exactly one per group; the role can be handed
-- over). Members join by code (site link or the bot's /start group_<code>).
--
-- Access model:
--   * every read runs as app_user under RLS: only members see a group, its timetable, its
--     overrides and its announcements; the member list is visible to the starosta only (a member
--     sees their own row);
--   * the starosta writes the timetable, overrides and announcements (RLS: app_is_group_starosta);
--   * creating a group, joining by code (a secret), handing over the role and leaving run as the
--     connection owner after the Go checks (rate limit, size cap), in one transaction with the
--     group row locked.
--
-- Additive only: new tables, one notify_prefs column with a default.

create table study_groups (
  id              bigint generated always as identity primary key,
  university      text not null check (length(university) between 2 and 160),
  name            text not null check (length(name) between 2 and 40),
  join_code       text not null unique check (join_code ~ '^[A-HJ-NP-Z2-9]{8}$'),
  -- any day of the first study week (a numerator week); null = parity unknown
  semester_start  date,
  created_by      bigint references users(id) on delete set null,
  created_at      timestamptz not null default now(),
  updated_at      timestamptz not null default now()
);
create index study_groups_uni on study_groups (university, lower(name));

create table study_group_members (
  group_id   bigint not null references study_groups(id) on delete cascade,
  user_id    bigint not null references users(id) on delete cascade,
  role       text not null default 'member' check (role in ('member', 'starosta')),
  joined_at  timestamptz not null default now(),
  primary key (group_id, user_id)
);
create index study_group_members_user on study_group_members (user_id);
create unique index study_group_one_starosta on study_group_members (group_id) where role = 'starosta';

-- weekly classes; weekday Monday = 0 … Sunday = 6 (the frontend's TimetableEntry.wd)
create table group_timetable_entries (
  id          bigint generated always as identity primary key,
  group_id    bigint not null references study_groups(id) on delete cascade,
  weekday     smallint not null check (weekday between 0 and 6),
  starts      time not null,
  ends        time not null,
  subject     text not null check (length(subject) between 1 and 120),
  room        text not null default '' check (length(room) <= 40),
  teacher     text not null default '' check (length(teacher) <= 80),
  kind        text not null default 'lecture' check (kind in ('lecture', 'practice', 'lab')),
  parity      text not null default 'every' check (parity in ('every', 'num', 'den')),
  created_at  timestamptz not null default now(),
  updated_at  timestamptz not null default now(),
  check (ends > starts)
);
create index group_timetable_entries_group on group_timetable_entries (group_id, weekday, starts);

-- one-day changes of one class: cancelled, or another room / time that day
create table group_timetable_overrides (
  entry_id    bigint not null references group_timetable_entries(id) on delete cascade,
  group_id    bigint not null references study_groups(id) on delete cascade,
  on_date     date not null,
  cancelled   boolean not null default false,
  room        text check (length(room) <= 40),
  starts      time,
  ends        time,
  note        text check (length(note) <= 200),
  updated_at  timestamptz not null default now(),
  primary key (entry_id, on_date),
  check ((starts is null) = (ends is null) and (ends is null or ends > starts))
);
create index group_timetable_overrides_group on group_timetable_overrides (group_id, on_date);

-- starosta announcements (members cannot post: that stays in the group's Telegram chat)
create table group_broadcasts (
  id          bigint generated always as identity primary key,
  group_id    bigint not null references study_groups(id) on delete cascade,
  author_id   bigint references users(id) on delete set null,
  body        text not null check (length(body) between 1 and 1000),
  due_date    date,
  link_url    text check (link_url ~ '^https://' and length(link_url) <= 500),
  created_at  timestamptz not null default now()
);
create index group_broadcasts_group on group_broadcasts (group_id, created_at desc);

-- the «Топ / Группа» notification switch (class changes and starosta announcements)
alter table notify_prefs add column groups boolean not null default true;

-- When the starosta's membership disappears (account deletion), the longest-standing member
-- becomes starosta so the group never stays without one. The API itself never lets a
-- starosta with other members leave without handing over.
create or replace function study_group_keep_starosta() returns trigger
language plpgsql security definer set search_path = public, pg_temp as $$
begin
  if old.role = 'starosta' and exists (select 1 from study_groups where id = old.group_id) then
    update study_group_members set role = 'starosta'
     where (group_id, user_id) = (select group_id, user_id from study_group_members
                                   where group_id = old.group_id order by joined_at, user_id limit 1);
  end if;
  return null;
end $$;
create trigger study_group_keep_starosta after delete on study_group_members
  for each row execute function study_group_keep_starosta();

-- ---------- helpers ----------

create or replace function app_is_group_member(p_group bigint) returns boolean
language sql stable security definer set search_path = public, pg_temp as $$
  select exists (select 1 from study_group_members where group_id = p_group and user_id = app_user_id())
$$;
create or replace function app_is_group_starosta(p_group bigint) returns boolean
language sql stable security definer set search_path = public, pg_temp as $$
  select exists (select 1 from study_group_members where group_id = p_group and user_id = app_user_id() and role = 'starosta')
$$;
revoke all on function app_is_group_member(bigint) from public;
revoke all on function app_is_group_starosta(bigint) from public;
grant execute on function app_is_group_member(bigint) to app_user;
grant execute on function app_is_group_starosta(bigint) to app_user;

-- ---------- RLS ----------

alter table study_groups enable row level security;
alter table study_group_members enable row level security;
alter table group_timetable_entries enable row level security;
alter table group_timetable_overrides enable row level security;
alter table group_broadcasts enable row level security;

grant select on study_groups to app_user;
grant update (name, semester_start, updated_at) on study_groups to app_user;
create policy study_groups_read on study_groups for select to app_user using (app_is_group_member(id));
create policy study_groups_starosta on study_groups for update to app_user
  using (app_is_group_starosta(id)) with check (app_is_group_starosta(id));

grant select, delete on study_group_members to app_user;
create policy study_group_members_own on study_group_members for select to app_user using (user_id = app_user_id());
create policy study_group_members_starosta on study_group_members for select to app_user using (app_is_group_starosta(group_id));
create policy study_group_members_remove on study_group_members for delete to app_user
  using (role = 'member' and app_is_group_starosta(group_id) and user_id <> app_user_id());

grant select, insert, update, delete on group_timetable_entries to app_user;
create policy group_entries_read on group_timetable_entries for select to app_user using (app_is_group_member(group_id));
create policy group_entries_insert on group_timetable_entries for insert to app_user with check (app_is_group_starosta(group_id));
create policy group_entries_update on group_timetable_entries for update to app_user
  using (app_is_group_starosta(group_id)) with check (app_is_group_starosta(group_id));
create policy group_entries_delete on group_timetable_entries for delete to app_user using (app_is_group_starosta(group_id));

grant select, insert, update, delete on group_timetable_overrides to app_user;
create policy group_overrides_read on group_timetable_overrides for select to app_user using (app_is_group_member(group_id));
create policy group_overrides_insert on group_timetable_overrides for insert to app_user
  with check (app_is_group_starosta(group_id)
    and exists (select 1 from group_timetable_entries e where e.id = entry_id and e.group_id = group_timetable_overrides.group_id));
create policy group_overrides_update on group_timetable_overrides for update to app_user
  using (app_is_group_starosta(group_id)) with check (app_is_group_starosta(group_id));
create policy group_overrides_delete on group_timetable_overrides for delete to app_user using (app_is_group_starosta(group_id));

grant select, insert on group_broadcasts to app_user;
create policy group_broadcasts_read on group_broadcasts for select to app_user using (app_is_group_member(group_id));
create policy group_broadcasts_post on group_broadcasts for insert to app_user
  with check (app_is_group_starosta(group_id) and author_id = app_user_id());
