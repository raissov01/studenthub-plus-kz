-- «Сен үшін»: the personalized tab of the social feed (FEATURE_SOCIAL_REC, internal/social rec*.go,
-- docs/SOCIAL_REC.md). Signals (impressions with dwell and opens, «not interested»), what the 5-minute rollup learns
-- from them (per-post and per-cohort engaged rates, per-student topic and author affinity with a 21-day half-life)
-- and the short-lived feed session that keeps the pages of one ranking stable.
--
-- Additive: new tables, one column on users (the «personalized recommendations» switch, on by default) and one on
-- social_posts (the audience of a channel post). Every users(id) reference cascades. Only the public profile fields
-- (university, faculty, course, language) are ever joined; nothing of Platonus, grades or GPA.

alter table users add column social_personalize boolean not null default true;

-- {"university":"katu","faculties":["agro"],"course_min":1,"course_max":4}; {} = for everyone. Filled by whoever
-- knows the audience of a channel post (the bridge does not yet).
alter table social_posts add column audience jsonb not null default '{}'::jsonb;

-- One row per (student, post, feed session): the post was at least half visible for a second. dwell_ms adds up
-- over the batches of one session (capped at a minute); opened = «толығырақ» or the post page. position, source,
-- reason and propensity are copied by the server from the feed session, never taken from the client.
-- Rows older than 90 days are deleted by the daily cron.
create table social_impressions (
  id          bigint generated always as identity primary key,
  user_id     bigint not null references users(id) on delete cascade,
  post_id     uuid not null references social_posts(id) on delete cascade,
  session_id  uuid not null,
  surface     text not null default 'feed' check (surface in ('foryou', 'feed', 'post')),
  position    smallint,
  source      text,
  reason      text,
  propensity  real,
  dwell_ms    int not null default 0 check (dwell_ms between 0 and 60000),
  opened      boolean not null default false,
  -- opened, or dwelt long enough for the length of the text, or reacted / saved / commented (set by the rollup)
  engaged     boolean not null default false,
  -- the affinity delta of this row the rollup has already added (so a later, longer dwell adds only the difference)
  aff_applied real not null default 0,
  seen_at     timestamptz not null default now(),
  updated_at  timestamptz not null default now(),
  unique (user_id, post_id, session_id)
);
create index social_impressions_user on social_impressions (user_id, seen_at desc);
create index social_impressions_post on social_impressions (post_id);
create index social_impressions_updated on social_impressions (updated_at);
create index social_impressions_seen on social_impressions (seen_at);

-- Explicit negative feedback: «Қызық емес» on a post. The post leaves the student's «Сен үшін» and its topic and
-- author lose affinity. (Mutes live in their own table, built separately.)
create table social_feedback (
  user_id    bigint not null references users(id) on delete cascade,
  kind       text not null check (kind in ('not_interested')),
  post_id    uuid not null references social_posts(id) on delete cascade,
  created_at timestamptz not null default now(),
  primary key (user_id, kind, post_id)
);
create index social_feedback_post on social_feedback (post_id);
create index social_feedback_created on social_feedback (created_at);

-- Learned affinity with lazy exponential decay: score now = score * 2^(-(now - updated_at) / 21 days).
create table social_user_topic_aff (
  user_id    bigint not null references users(id) on delete cascade,
  topic_id   smallint not null references social_topics(id) on delete cascade,
  score      real not null default 0,
  updated_at timestamptz not null default now(),
  primary key (user_id, topic_id)
);

-- target = 'ch:<social_channels.id>' or 'u:<users.id>' (the author of a student post)
create table social_user_author_aff (
  user_id    bigint not null references users(id) on delete cascade,
  target     text not null check (target ~ '^(ch|u):[0-9]+$'),
  score      real not null default 0,
  updated_at timestamptz not null default now(),
  primary key (user_id, target)
);

-- Per-post aggregates for the Beta-smoothed engaged rate: one student counts once.
create table social_post_stats (
  post_id     uuid primary key references social_posts(id) on delete cascade,
  viewers     int not null default 0,
  engaged     int not null default 0,
  scroll_past int not null default 0,
  hides       int not null default 0,
  updated_at  timestamptz not null default now()
);

-- «Popular in your faculty / course / university». cohort = 'uni:<university>' | 'fac:<university>/<faculty>' |
-- 'course:<university>/<course>'. A row exists only while at least 5 distinct students of the cohort saw the post
-- (k-anonymity); study groups are never a cohort.
create table social_post_cohort_stats (
  post_id  uuid not null references social_posts(id) on delete cascade,
  cohort   text not null,
  viewers  int not null check (viewers >= 5),
  engaged  int not null default 0,
  primary key (post_id, cohort)
);

-- The snapshot of one ranking: page N of «Сен үшін» is a slice of ids, so pages never repeat or shift. served is how
-- many of them were sent; a new session leaves those out. Unlogged: a lost session is simply ranked again.
create unlogged table social_feed_sessions (
  id         uuid primary key,
  user_id    bigint not null references users(id) on delete cascade,
  algo       text not null,
  ids        uuid[] not null,
  sources    text[] not null,
  reasons    text[] not null,
  propensity real[] not null,
  served     int not null default 0,
  created_at timestamptz not null default now()
);
create index social_feed_sessions_user on social_feed_sessions (user_id, created_at desc);

-- Where the rollup stopped (one row).
create table social_rec_state (
  id        boolean primary key default true check (id),
  rolled_at timestamptz not null
);
insert into social_rec_state (rolled_at) values (now());

-- Scratch of one rollup pass (the affinity deltas of its signals); empty between passes.
create unlogged table social_rec_events (
  user_id bigint not null,
  post_id uuid not null,
  dt      real not null,
  da      real not null
);

-- ---------- access ----------

alter table social_impressions enable row level security;
alter table social_feedback enable row level security;
alter table social_user_topic_aff enable row level security;
alter table social_user_author_aff enable row level security;
alter table social_post_stats enable row level security;
alter table social_post_cohort_stats enable row level security;
alter table social_feed_sessions enable row level security;
alter table social_rec_state enable row level security;
alter table social_rec_events enable row level security;

-- Written and ranked by the server (connection owner). app_user reads only the student's own rows: the «my data»
-- export. The aggregates, the sessions and the rollup state are server-only.
grant select on social_impressions, social_feedback, social_user_topic_aff, social_user_author_aff to app_user;
create policy social_impressions_self on social_impressions for select to app_user using (user_id = app_user_id());
create policy social_feedback_self on social_feedback for select to app_user using (user_id = app_user_id());
create policy social_user_topic_aff_self on social_user_topic_aff for select to app_user using (user_id = app_user_id());
create policy social_user_author_aff_self on social_user_author_aff for select to app_user using (user_id = app_user_id());
