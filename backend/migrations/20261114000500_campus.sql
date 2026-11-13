-- «Кампус сұрақтары» (FEATURE_CAMPUS, internal/community/campus.go, docs/api/community.md): a closed
-- per-university feed of questions, discussions and polls. Members = signed-in students whose
-- profile university matches; writing needs a verified student (community.CampusVerifier).
--
-- Anonymity: «anonymous» hides the author from other students only. user_id is always stored and
-- moderators see it; student-facing JSON never carries it. Poll votes are never shown per person.
-- Additive only: new tables, no change to existing ones. Every users(id) reference cascades.

create table campus_posts (
  id             bigint generated always as identity primary key,
  user_id        bigint not null references users(id) on delete cascade,
  university     text not null,
  kind           text not null check (kind in ('question', 'discussion', 'poll')),
  topic          text not null check (topic in ('teachers', 'schedule', 'dorm', 'events', 'food', 'study', 'work', 'other')),
  title          text not null check (char_length(title) between 8 and 150),
  body           text not null default '' check (char_length(body) <= 2000),
  anonymous      boolean not null default false,
  status         text not null default 'active' check (status in ('active', 'hidden', 'deleted')),
  hidden_reason  text check (hidden_reason in ('reports', 'admin')),
  edited_by_mod  boolean not null default false,
  best_answer    bigint,
  answers        int not null default 0,
  score          int not null default 0,
  poll_closes_at timestamptz,
  created_at     timestamptz not null default now(),
  updated_at     timestamptz not null default now(),
  check ((kind = 'poll') = (poll_closes_at is not null))
);
create index campus_posts_feed on campus_posts (university, id desc) where status = 'active';
create index campus_posts_topic on campus_posts (university, topic, id desc) where status = 'active';
create index campus_posts_user on campus_posts (user_id, created_at desc);

create table campus_answers (
  id            bigint generated always as identity primary key,
  post_id       bigint not null references campus_posts(id) on delete cascade,
  user_id       bigint not null references users(id) on delete cascade,
  body          text not null check (char_length(body) between 2 and 2000),
  anonymous     boolean not null default false,
  status        text not null default 'active' check (status in ('active', 'hidden', 'deleted')),
  hidden_reason text check (hidden_reason in ('reports', 'admin')),
  edited_by_mod boolean not null default false,
  score         int not null default 0,
  created_at    timestamptz not null default now()
);
create index campus_answers_post on campus_answers (post_id, id);
create index campus_answers_user on campus_answers (user_id, created_at desc);
alter table campus_posts add constraint campus_posts_best_fk
  foreign key (best_answer) references campus_answers(id) on delete set null;

-- upvotes only, like course Q&A
create table campus_votes (
  user_id     bigint not null references users(id) on delete cascade,
  target_kind text not null check (target_kind in ('post', 'answer')),
  target_id   bigint not null,
  created_at  timestamptz not null default now(),
  primary key (user_id, target_kind, target_id)
);
create index campus_votes_target on campus_votes (target_kind, target_id);

create table campus_poll_options (
  post_id bigint not null references campus_posts(id) on delete cascade,
  idx     smallint not null check (idx between 0 and 5),
  label   text not null check (char_length(label) between 1 and 80),
  votes   int not null default 0,
  primary key (post_id, idx)
);

-- one vote per person per poll (the primary key is the double-vote guard)
create table campus_poll_votes (
  post_id    bigint not null references campus_posts(id) on delete cascade,
  user_id    bigint not null references users(id) on delete cascade,
  idx        smallint not null,
  created_at timestamptz not null default now(),
  primary key (post_id, user_id)
);
create index campus_poll_votes_user on campus_poll_votes (user_id);

-- the rule card is accepted once, on the first post
create table campus_rules_ack (
  user_id     bigint primary key references users(id) on delete cascade,
  accepted_at timestamptz not null default now()
);

alter table campus_posts enable row level security;
alter table campus_answers enable row level security;
alter table campus_votes enable row level security;
alter table campus_poll_options enable row level security;
alter table campus_poll_votes enable row level security;
alter table campus_rules_ack enable row level security;

-- app_user reads only its own rows (exports, «mine»); the feed is served by the server after the
-- membership check, so a handler bug cannot list another university's posts through app_user.
grant select on campus_posts, campus_answers, campus_votes, campus_poll_votes, campus_rules_ack to app_user;
create policy campus_posts_self on campus_posts for select to app_user using (user_id = app_user_id());
create policy campus_answers_self on campus_answers for select to app_user using (user_id = app_user_id());
create policy campus_votes_self on campus_votes for select to app_user using (user_id = app_user_id());
create policy campus_poll_votes_self on campus_poll_votes for select to app_user using (user_id = app_user_id());
create policy campus_rules_ack_self on campus_rules_ack for select to app_user using (user_id = app_user_id());
