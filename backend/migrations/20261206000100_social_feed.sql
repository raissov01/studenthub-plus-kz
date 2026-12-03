-- SIVA social feed (FEATURE_SOCIAL_FEED, internal/social, docs/SOCIAL.md, contract docs/api/social.md): a Reddit +
-- Threads style feed of channel posts (mirrored from the opportunity pipeline or imported from a curated seed) and
-- student posts, with topics, votes / likes / saves, threaded comments and reports.
--
-- Additive only: new tables, no change to existing ones. Every users(id) reference cascades, except a comment's
-- author (set null): a comment that has replies stays as «[deleted]» so the thread keeps its shape.
-- Counters (up, down, likes, comments) are maintained by triggers from the rows themselves, so every path that
-- removes a reaction or a comment (a handler, an account deletion cascade, an admin's SQL) leaves them right.

create table social_topics (
  id        smallint generated always as identity primary key,
  slug      text not null unique check (slug ~ '^[a-z0-9_]{2,24}$'),
  title_kk  text not null,
  title_ru  text not null,
  icon      text not null default '',
  position  smallint not null default 0
);

insert into social_topics (slug, title_kk, title_ru, icon, position) values
  ('grants',      'Гранттар',               'Гранты',               'award',           1),
  ('internships', 'Тағылымдама мен жұмыс',  'Стажировки и работа',  'briefcase',       2),
  ('events',      'Іс-шаралар',             'События',              'calendar',        3),
  ('exams',       'IELTS, SAT, NUET',       'IELTS, SAT, NUET',     'clipboard-check', 4),
  ('ubt',         'ҰБТ',                    'ЕНТ',                  'graduation-cap',  5),
  ('materials',   'Материалдар',            'Материалы',            'book-open',       6),
  ('lifehacks',   'Лайфхактар',             'Лайфхаки',             'lightbulb',       7),
  ('katu',        'ҚАТУ жаңалықтары',       'Новости КАТУ',         'landmark',        8),
  ('qa',          'Сұрақ-жауап',            'Вопросы и ответы',     'help-circle',     9),
  ('general',     'Жалпы',                  'Общее',                'message-circle', 10);

create table social_topic_follows (
  user_id    bigint not null references users(id) on delete cascade,
  topic_id   smallint not null references social_topics(id) on delete cascade,
  created_at timestamptz not null default now(),
  primary key (user_id, topic_id)
);

-- The author of a channel post: a Telegram channel or a site of the opportunity pipeline, or a channel of the
-- curated seed. key is "tg:<handle>" for a Telegram channel (so the pipeline and the seed meet in one row) and
-- "src:<feed source id>" for a source without a handle.
create table social_channels (
  id         bigint generated always as identity primary key,
  key        text not null unique,
  handle     text,
  name       text not null check (char_length(name) between 1 and 120),
  avatar_url text,
  source_id  text references feed_sources(id) on delete set null,
  created_at timestamptz not null default now()
);

create table social_posts (
  id          uuid primary key default gen_random_uuid(),
  kind        text not null check (kind in ('channel', 'student')),
  user_id     bigint references users(id) on delete cascade,
  channel_id  bigint references social_channels(id) on delete cascade,
  topic_id    smallint not null references social_topics(id),
  title       text check (title is null or char_length(title) between 1 and 200),
  body        text not null check (char_length(body) between 1 and 4000),
  link_url    text check (link_url is null or char_length(link_url) <= 500),
  link_title  text check (link_title is null or char_length(link_title) <= 200),
  source_url  text check (source_url is null or char_length(source_url) <= 500),
  -- idempotency key of a mirrored or imported post: "feed:<feed_items.id>" or "seed:<...>"
  source_key  text unique,
  deadline    date,
  status      text not null default 'published' check (status in ('published', 'pending', 'removed')),
  -- why a post is pending: the text filter caught it, or three students reported it
  hold_reason text check (hold_reason in ('filter', 'reports')),
  up          int not null default 0,
  down        int not null default 0,
  likes       int not null default 0,
  comments    int not null default 0,
  score       int generated always as (up - down + likes + 2 * comments) stored,
  created_at  timestamptz not null default now(),
  check ((kind = 'student' and user_id is not null and channel_id is null)
      or (kind = 'channel' and channel_id is not null and user_id is null))
);
-- sort=new (all topics / one topic), sort=top and the base of sort=hot. The hot rank decays with the age of the
-- post, so it is computed when the feed is read (from score and created_at) and cannot be an index itself.
create index social_posts_new on social_posts (created_at desc, id desc) where status = 'published';
create index social_posts_topic on social_posts (topic_id, created_at desc, id desc) where status = 'published';
create index social_posts_top on social_posts (score desc, created_at desc, id desc) where status = 'published';
create index social_posts_user on social_posts (user_id, created_at desc) where user_id is not null;
create index social_posts_pending on social_posts (created_at) where status = 'pending';
create index social_posts_source_url on social_posts (source_url) where source_url is not null;

create table social_comments (
  id          uuid primary key default gen_random_uuid(),
  post_id     uuid not null references social_posts(id) on delete cascade,
  parent_id   uuid references social_comments(id) on delete cascade,
  user_id     bigint references users(id) on delete set null,
  depth       smallint not null default 0 check (depth between 0 and 3),
  body        text not null check (char_length(body) between 1 and 2000),
  status      text not null default 'published' check (status in ('published', 'pending', 'removed')),
  hold_reason text check (hold_reason in ('filter', 'reports')),
  up          int not null default 0,
  down        int not null default 0,
  likes       int not null default 0,
  score       int generated always as (up - down + likes) stored,
  created_at  timestamptz not null default now(),
  check ((parent_id is null) = (depth = 0))
);
create index social_comments_post on social_comments (post_id, created_at);
create index social_comments_parent on social_comments (parent_id) where parent_id is not null;
create index social_comments_user on social_comments (user_id, created_at desc) where user_id is not null;
create index social_comments_pending on social_comments (created_at) where status = 'pending';

-- One row per (student, target, kind): a vote (value 1 or -1), a like or a save. Both experiment variants are
-- stored side by side; the client shows one of them.
create table social_reactions (
  id         bigint generated always as identity primary key,
  user_id    bigint not null references users(id) on delete cascade,
  post_id    uuid references social_posts(id) on delete cascade,
  comment_id uuid references social_comments(id) on delete cascade,
  kind       text not null check (kind in ('vote', 'like', 'save')),
  value      smallint not null default 1 check (value in (-1, 1)),
  created_at timestamptz not null default now(),
  check (num_nonnulls(post_id, comment_id) = 1),
  check (kind = 'vote' or value = 1),
  check (kind <> 'save' or post_id is not null)
);
create unique index social_reactions_post_one on social_reactions (user_id, kind, post_id) where post_id is not null;
create unique index social_reactions_comment_one on social_reactions (user_id, kind, comment_id) where comment_id is not null;
create index social_reactions_post on social_reactions (post_id, kind) where post_id is not null;
create index social_reactions_comment on social_reactions (comment_id, kind) where comment_id is not null;

create table social_reports (
  id          bigint generated always as identity primary key,
  reporter_id bigint not null references users(id) on delete cascade,
  post_id     uuid references social_posts(id) on delete cascade,
  comment_id  uuid references social_comments(id) on delete cascade,
  reason      text not null check (reason in ('spam', 'abuse', 'wrong', 'other')),
  note        text check (note is null or char_length(note) <= 500),
  resolved_at timestamptz,                               -- an admin decided; resolved reports no longer count
  created_at  timestamptz not null default now(),
  check (num_nonnulls(post_id, comment_id) = 1)
);
create unique index social_reports_post_one on social_reports (reporter_id, post_id) where post_id is not null;
create unique index social_reports_comment_one on social_reports (reporter_id, comment_id) where comment_id is not null;
create index social_reports_post on social_reports (post_id) where post_id is not null;
create index social_reports_comment on social_reports (comment_id) where comment_id is not null;

-- Uploaded images (re-encoded JPEG under $UPLOAD_DIR/social). post_id is null until the post is created.
create table social_images (
  id         uuid primary key default gen_random_uuid(),
  user_id    bigint not null references users(id) on delete cascade,
  post_id    uuid references social_posts(id) on delete cascade,
  position   smallint not null default 0,
  name       text not null unique check (name ~ '^[0-9a-f]{32}\.jpg$'),
  w          int not null check (w > 0),
  h          int not null check (h > 0),
  bytes      int not null check (bytes > 0),
  created_at timestamptz not null default now()
);
create index social_images_post on social_images (post_id, position) where post_id is not null;
create index social_images_user on social_images (user_id);
create index social_images_loose on social_images (created_at) where post_id is null;

-- ---------- counters ----------

-- security definer: an account deletion runs as app_user, and its cascades (the student's reactions and comments on
-- other people's posts) must still update counters that app_user itself may not write.
create function social_recount(p uuid, c uuid) returns void
language plpgsql security definer set search_path = public, pg_temp as $$
begin
  -- the target row is locked first: two reactions committing at once would otherwise each count without the other
  if p is not null then
    perform 1 from social_posts where id = p for update;
    update social_posts sp set up = a.up, down = a.down, likes = a.likes
      from (select count(*) filter (where kind = 'vote' and value = 1) as up,
                   count(*) filter (where kind = 'vote' and value = -1) as down,
                   count(*) filter (where kind = 'like') as likes
              from social_reactions where post_id = p) a
     where sp.id = p and (sp.up, sp.down, sp.likes) is distinct from (a.up::int, a.down::int, a.likes::int);
  end if;
  if c is not null then
    perform 1 from social_comments where id = c for update;
    update social_comments sc set up = a.up, down = a.down, likes = a.likes
      from (select count(*) filter (where kind = 'vote' and value = 1) as up,
                   count(*) filter (where kind = 'vote' and value = -1) as down,
                   count(*) filter (where kind = 'like') as likes
              from social_reactions where comment_id = c) a
     where sc.id = c and (sc.up, sc.down, sc.likes) is distinct from (a.up::int, a.down::int, a.likes::int);
  end if;
end $$;

create function social_reactions_count() returns trigger
language plpgsql security definer set search_path = public, pg_temp as $$
begin
  if tg_op <> 'INSERT' then
    perform social_recount(old.post_id, old.comment_id);
  end if;
  if tg_op <> 'DELETE' then
    perform social_recount(new.post_id, new.comment_id);
  end if;
  return null;
end $$;
revoke execute on function social_recount(uuid, uuid) from public;
create trigger social_reactions_count after insert or delete or update of value, kind on social_reactions
  for each row execute function social_reactions_count();

-- a post's comment counter: its published comments
create function social_comments_count() returns trigger
language plpgsql security definer set search_path = public, pg_temp as $$
declare
  p uuid := case when tg_op = 'DELETE' then old.post_id else new.post_id end;
begin
  -- serialise on the post: two comments committing at once would otherwise each count without the other
  perform 1 from social_posts where id = p for update;
  update social_posts sp set comments = a.n
    from (select count(*)::int as n from social_comments where post_id = p and status = 'published') a
   where sp.id = p and sp.comments is distinct from a.n;
  return null;
end $$;
create trigger social_comments_count after insert or delete or update of status on social_comments
  for each row execute function social_comments_count();

-- Pipeline items the bridge decided not to mirror (their original post is already in the feed from the curated
-- seed, or the item has no text): remembered, so a pass does not read them again.
create table social_bridge_skips (
  feed_item_id bigint primary key references feed_items(id) on delete cascade,
  reason       text not null,
  created_at   timestamptz not null default now()
);

-- ---------- access ----------

alter table social_bridge_skips enable row level security;

alter table social_topics enable row level security;
alter table social_topic_follows enable row level security;
alter table social_channels enable row level security;
alter table social_posts enable row level security;
alter table social_comments enable row level security;
alter table social_reactions enable row level security;
alter table social_reports enable row level security;
alter table social_images enable row level security;

-- The feed is served by the server (connection owner) after its own visibility rules. app_user reads only the
-- student's own rows: the «my data» export.
grant select on social_topic_follows, social_posts, social_comments, social_reactions, social_reports, social_images to app_user;
create policy social_topic_follows_self on social_topic_follows for select to app_user using (user_id = app_user_id());
create policy social_posts_self on social_posts for select to app_user using (user_id = app_user_id());
create policy social_comments_self on social_comments for select to app_user using (user_id = app_user_id());
create policy social_reactions_self on social_reactions for select to app_user using (user_id = app_user_id());
create policy social_reports_self on social_reports for select to app_user using (reporter_id = app_user_id());
create policy social_images_self on social_images for select to app_user using (user_id = app_user_id());
