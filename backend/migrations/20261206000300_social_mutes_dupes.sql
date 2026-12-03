-- Social feed (internal/social, docs/SOCIAL.md): muted authors and merged duplicate channel posts.
--
--   * social_mutes: a student hides a channel or another student. Their posts leave every feed of that student;
--     their comments are collapsed by the client (the server marks them «muted»).
--   * social_posts.dup_of / fp_link / fp_title / simhash: the same opportunity posted by several channels (the
--     bridge and the curated seed) is shown once. The fingerprints are computed by the server when a channel post is
--     inserted (social.linkDup); a later post with a matching fingerprint points at the first one (dup_of) and is
--     hidden from the feeds, the first one lists the others («Тағы 2 арнада»). fp_link = '' / fp_title = '' means
--     «computed, nothing to match on»; null = not computed yet (rows older than this migration: social.Dedupe
--     backfills them from the daily cron and from cmd/social-seed).
--
-- Additive only. pg_trgm is not used (no extension is created by the migrations); the body similarity is a 64-bit
-- simhash compared with bit_count.

create table social_mutes (
  id            bigint generated always as identity primary key,
  user_id       bigint not null references users(id) on delete cascade,
  channel_id    bigint references social_channels(id) on delete cascade,
  muted_user_id bigint references users(id) on delete cascade,
  created_at    timestamptz not null default now(),
  check (num_nonnulls(channel_id, muted_user_id) = 1),
  check (muted_user_id is distinct from user_id)
);
create unique index social_mutes_channel_one on social_mutes (user_id, channel_id) where channel_id is not null;
create unique index social_mutes_user_one on social_mutes (user_id, muted_user_id) where muted_user_id is not null;
create index social_mutes_muted_user on social_mutes (muted_user_id) where muted_user_id is not null;

alter table social_posts
  add column dup_of   uuid references social_posts(id) on delete set null,
  add column fp_link  text check (fp_link is null or char_length(fp_link) <= 600),
  add column fp_title text check (fp_title is null or char_length(fp_title) <= 300),
  add column simhash  bigint,
  add check (dup_of is distinct from id);

create index social_posts_dup_of on social_posts (dup_of) where dup_of is not null;
create index social_posts_fp_link on social_posts (fp_link) where fp_link <> '' and dup_of is null;
create index social_posts_fp_title on social_posts (fp_title) where fp_title <> '' and dup_of is null;
create index social_posts_simhash on social_posts (created_at) where simhash is not null and dup_of is null;
create index social_posts_fp_todo on social_posts (created_at) where kind = 'channel' and fp_link is null;
-- the activity of an author for the scaled hot rank (posts of the last 30 days per channel)
create index social_posts_channel on social_posts (channel_id, created_at desc) where channel_id is not null;

alter table social_mutes enable row level security;
grant select on social_mutes to app_user;
create policy social_mutes_self on social_mutes for select to app_user using (user_id = app_user_id());
