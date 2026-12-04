-- Social feed: the safety work before real students (docs/SOCIAL.md → «Қауіпсіздік», audit M19, concept P0).
--
-- * score counts distinct commenters other than the post's author (commenters), not 2 × every comment: an author's
--   own replies and one student's ten comments no longer lift a post. Existing rows are recounted below.
-- * counters move by +1 / −1 in the triggers (a vote no longer recounts every reaction of the post); social_recount
--   and social_poll_recount stay as the repair functions (`select social_recount(id, null) from social_posts`).
-- * reports: nine reasons (urgent ones hide after one counted report); a reported channel post is never hidden, it
--   is flagged for the queue (flagged_at); the reason of a hide or removal is kept on the item (mod_reason) for the
--   author's receipt; an admin's removal is marked (removed_by_admin) so a moderator cannot publish it again.
-- * social_appeals: one appeal per author and item, decided by an admin.

-- ---------- score: distinct commenters ----------

alter table social_posts add column commenters int not null default 0;
alter table social_posts drop column score; -- drops social_posts_top, recreated below
alter table social_posts add column score int generated always as (up - down + likes + 2 * commenters) stored;
create index social_posts_top on social_posts (score desc, created_at desc, id desc) where status = 'published';

-- ---------- moderation state ----------

alter table social_posts add column flagged_at timestamptz;
alter table social_posts add column mod_reason text;
alter table social_posts add column removed_by_admin boolean not null default false;
alter table social_comments add column mod_reason text;
alter table social_comments add column removed_by_admin boolean not null default false;
alter table social_posts add constraint social_posts_mod_reason_check check (mod_reason in
  ('spam', 'abuse', 'bullying', 'personal_data', 'self_harm', 'scam', 'cheating', 'wrong', 'other'));
alter table social_comments add constraint social_comments_mod_reason_check check (mod_reason in
  ('spam', 'abuse', 'bullying', 'personal_data', 'self_harm', 'scam', 'cheating', 'wrong', 'other'));
create index social_posts_flagged on social_posts (flagged_at) where flagged_at is not null;

alter table social_reports drop constraint social_reports_reason_check;
alter table social_reports add constraint social_reports_reason_check check (reason in
  ('spam', 'abuse', 'bullying', 'personal_data', 'self_harm', 'scam', 'cheating', 'wrong', 'other'));
-- the reporter's receipt of the decision is sent once
alter table social_reports add column notified_at timestamptz;

-- ---------- appeals ----------

create table social_appeals (
  id         bigint generated always as identity primary key,
  user_id    bigint not null references users(id) on delete cascade,
  post_id    uuid references social_posts(id) on delete cascade,
  comment_id uuid references social_comments(id) on delete cascade,
  note       text check (note is null or char_length(note) <= 500),
  status     text not null default 'open' check (status in ('open', 'upheld', 'reversed')),
  decided_by bigint references users(id) on delete set null,
  decided_at timestamptz,
  created_at timestamptz not null default now(),
  check (num_nonnulls(post_id, comment_id) = 1)
);
create unique index social_appeals_post_one on social_appeals (user_id, post_id) where post_id is not null;
create unique index social_appeals_comment_one on social_appeals (user_id, comment_id) where comment_id is not null;
create index social_appeals_open on social_appeals (created_at) where status = 'open';
create index social_appeals_decided_by on social_appeals (decided_by) where decided_by is not null;
create index social_appeals_post on social_appeals (post_id) where post_id is not null;
create index social_appeals_comment on social_appeals (comment_id) where comment_id is not null;

alter table social_appeals enable row level security;
grant select on social_appeals to app_user;
create policy social_appeals_self on social_appeals for select to app_user using (user_id = app_user_id());

-- ---------- counters: +1 / −1 ----------

-- the repair function: every counter of the post (or comment) from the rows themselves
create or replace function social_recount(p uuid, c uuid) returns void
language plpgsql security definer set search_path = public, pg_temp as $$
begin
  if p is not null then
    perform 1 from social_posts where id = p for update;
    update social_posts sp set up = a.up, down = a.down, likes = a.likes, comments = k.n, commenters = k.people
      from (select count(*) filter (where kind = 'vote' and value = 1)::int as up,
                   count(*) filter (where kind = 'vote' and value = -1)::int as down,
                   count(*) filter (where kind = 'like')::int as likes
              from social_reactions where post_id = p) a,
           (select count(*)::int as n,
                   count(distinct c2.user_id) filter (where c2.user_id is distinct from (select user_id from social_posts where id = p))::int as people
              from social_comments c2 where c2.post_id = p and c2.status = 'published') k
     where sp.id = p
       and (sp.up, sp.down, sp.likes, sp.comments, sp.commenters) is distinct from (a.up, a.down, a.likes, k.n, k.people);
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
revoke execute on function social_recount(uuid, uuid) from public;

-- one reaction row in (d = 1) or out (d = −1); a save counts nowhere and touches no row
create function social_reaction_delta(p uuid, c uuid, k text, v smallint, d int) returns void
language plpgsql security definer set search_path = public, pg_temp as $$
declare
  du int := case when k = 'vote' and v = 1 then d else 0 end;
  dd int := case when k = 'vote' and v = -1 then d else 0 end;
  dl int := case when k = 'like' then d else 0 end;
begin
  if du = 0 and dd = 0 and dl = 0 then
    return;
  end if;
  if p is not null then
    update social_posts set up = up + du, down = down + dd, likes = likes + dl where id = p;
  end if;
  if c is not null then
    update social_comments set up = up + du, down = down + dd, likes = likes + dl where id = c;
  end if;
end $$;
revoke execute on function social_reaction_delta(uuid, uuid, text, smallint, int) from public;

create or replace function social_reactions_count() returns trigger
language plpgsql security definer set search_path = public, pg_temp as $$
begin
  if tg_op <> 'INSERT' then
    perform social_reaction_delta(old.post_id, old.comment_id, old.kind, old.value, -1);
  end if;
  if tg_op <> 'DELETE' then
    perform social_reaction_delta(new.post_id, new.comment_id, new.kind, new.value, 1);
  end if;
  return null;
end $$;

-- a post's comment counter moves by the published comment in or out; its distinct commenters (other than the author)
-- are counted again under the post's row lock (FOR NO KEY UPDATE: the counters are not a key, so a reaction or a
-- report inserted with a foreign key to the post is not blocked by it; an index range of one post's comments)
create or replace function social_comments_count() returns trigger
language plpgsql security definer set search_path = public, pg_temp as $$
declare
  p uuid := case when tg_op = 'DELETE' then old.post_id else new.post_id end;
  d int := 0;
  owner bigint;
  people int;
begin
  if tg_op <> 'INSERT' and old.status = 'published' then
    d := d - 1;
  end if;
  if tg_op <> 'DELETE' and new.status = 'published' then
    d := d + 1;
  end if;
  select user_id into owner from social_posts where id = p for no key update;
  if not found then
    return null; -- the post itself is being deleted
  end if;
  select count(distinct user_id)::int into people from social_comments
   where post_id = p and status = 'published' and user_id is not null and user_id is distinct from owner;
  update social_posts set comments = comments + d, commenters = people
   where id = p and (d <> 0 or commenters is distinct from people);
  return null;
end $$;
drop trigger social_comments_count on social_comments;
create trigger social_comments_count after insert or delete or update of status, user_id on social_comments
  for each row execute function social_comments_count();

create or replace function social_poll_votes_count() returns trigger
language plpgsql security definer set search_path = public, pg_temp as $$
begin
  -- the poll row first, then the option: the same order on every path
  if tg_op = 'DELETE' then
    update social_polls set total = total - 1 where post_id = old.post_id;
    update social_poll_options set votes = votes - 1 where post_id = old.post_id and id = old.option_id;
  else
    update social_polls set total = total + 1 where post_id = new.post_id;
    update social_poll_options set votes = votes + 1 where post_id = new.post_id and id = new.option_id;
  end if;
  return null;
end $$;

-- every existing post: commenters (the new score) and the other counters from the rows
select social_recount(id, null) from social_posts;
