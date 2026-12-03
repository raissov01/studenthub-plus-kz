-- Polls in student posts of the social feed (internal/social/polls.go, docs/SOCIAL.md, docs/api/social.md): a post may
-- carry one single-choice poll of 2–4 options that closes 1, 3 or 7 days after it was created. A student votes once
-- and the vote is final.
--
-- Additive only: new tables, no change to existing ones. Counters (an option's votes, a poll's total) are maintained
-- by a trigger from the vote rows, as the other social counters are, so an account deletion cascade leaves them right.

create table social_polls (
  post_id    uuid primary key references social_posts(id) on delete cascade,
  closes_at  timestamptz not null,
  total      int not null default 0,
  created_at timestamptz not null default now()
);

create table social_poll_options (
  id       bigint generated always as identity primary key,
  post_id  uuid not null references social_polls(post_id) on delete cascade,
  position smallint not null check (position between 0 and 3),
  text     text not null check (char_length(text) between 1 and 80),
  votes    int not null default 0,
  unique (post_id, position),
  unique (post_id, id)
);

-- One row per (poll, student): the vote is final. The option must belong to the same poll (composite key).
create table social_poll_votes (
  post_id    uuid not null references social_polls(post_id) on delete cascade,
  user_id    bigint not null references users(id) on delete cascade,
  option_id  bigint not null,
  created_at timestamptz not null default now(),
  primary key (post_id, user_id),
  foreign key (post_id, option_id) references social_poll_options(post_id, id) on delete cascade
);
create index social_poll_votes_user on social_poll_votes (user_id);

-- ---------- counters ----------

-- security definer: an account deletion runs as app_user, and its cascade (the student's votes in other people's
-- polls) must still update counters that app_user itself may not write.
create function social_poll_recount(p uuid) returns void
language plpgsql security definer set search_path = public, pg_temp as $$
begin
  -- the poll row is locked first: two votes committing at once would otherwise each count without the other
  perform 1 from social_polls where post_id = p for update;
  update social_poll_options o set votes = a.n
    from (select o2.id, count(v.user_id)::int as n
            from social_poll_options o2 left join social_poll_votes v on v.post_id = o2.post_id and v.option_id = o2.id
           where o2.post_id = p group by o2.id) a
   where o.id = a.id and o.votes is distinct from a.n;
  update social_polls pl set total = a.n
    from (select count(*)::int as n from social_poll_votes where post_id = p) a
   where pl.post_id = p and pl.total is distinct from a.n;
end $$;
revoke execute on function social_poll_recount(uuid) from public;

create function social_poll_votes_count() returns trigger
language plpgsql security definer set search_path = public, pg_temp as $$
begin
  perform social_poll_recount(case when tg_op = 'DELETE' then old.post_id else new.post_id end);
  return null;
end $$;
create trigger social_poll_votes_count after insert or delete on social_poll_votes
  for each row execute function social_poll_votes_count();

-- ---------- access ----------

alter table social_polls enable row level security;
alter table social_poll_options enable row level security;
alter table social_poll_votes enable row level security;

-- Served by the server (connection owner). app_user reads only the student's own votes: the «my data» export.
grant select on social_poll_votes to app_user;
create policy social_poll_votes_self on social_poll_votes for select to app_user using (user_id = app_user_id());
