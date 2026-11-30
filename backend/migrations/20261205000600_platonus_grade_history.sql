-- A private journal of marks newly observed by SIVA, not a claim about the teacher's assignment timestamp.
-- Separate from notification delivery and from the daily-sync baseline. Disconnecting Platonus removes both.
create table platonus_grade_observations (
 user_id bigint not null references platonus_links(user_id) on delete cascade,
 year integer not null,
 term integer not null,
 data jsonb not null check (pg_column_size(data) <= 2000000),
 tracking_since timestamptz not null default now(),
 observed_at timestamptz not null default now(),
 primary key (user_id,year,term)
);
create table platonus_grade_changes (
 id bigserial primary key,
 user_id bigint not null references platonus_links(user_id) on delete cascade,
 year integer not null,
 term integer not null,
 subject text not null,
 group_code text not null,
 column_name text not null,
 old_value text not null,
 new_value text not null,
 observed_at timestamptz not null default now()
);
create index platonus_grade_changes_day on platonus_grade_changes(user_id,year,term,observed_at desc);
-- Existing marks form a baseline: never label a whole imported journal as newly assigned today.
insert into platonus_grade_observations(user_id,year,term,data,observed_at)
 select user_id,(data->>'year')::integer,(data->>'term')::integer,data,fetched_at
 from platonus_snapshots where kind='gradebook' and data->>'year' ~ '^[0-9]{4}$' and data->>'term' ~ '^-?[12]$';
alter table platonus_grade_observations enable row level security;
alter table platonus_grade_changes enable row level security;
revoke all on platonus_grade_observations,platonus_grade_changes from app_user;
grant select on platonus_grade_observations,platonus_grade_changes to app_user;
create policy platonus_grade_observations_own on platonus_grade_observations for select to app_user using(user_id=app_user_id());
create policy platonus_grade_changes_own on platonus_grade_changes for select to app_user using(user_id=app_user_id());
