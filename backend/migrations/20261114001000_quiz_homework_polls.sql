-- Three small features (all additive, safe on the live DB):
--
-- 1. Quiz homework (FEATURE_QUIZHW, internal/quiz/homework.go, docs/api/quiz.md «Homework»): a quiz owner assigns a
--    quiz to a study group they are starosta of, or by a share link, with a deadline and an attempts limit. Students
--    play it alone before the deadline; the owner sees a report (who completed, score distribution, hardest
--    questions). Homework attempts live in their own tables and never store or return answer keys (security
--    review #11), so /api/quiz/attempts/{id} and «retry wrong» cannot reveal them.
-- 2. Starosta as verifier (internal/verify ExtraReviewer, wired in internal/server/glue_verify_starosta.go): a new
--    method value 'starosta' for a manual request confirmed by the student's group starosta.
-- 3. Polls in starosta announcements (internal/groups/polls.go): one question, 2–6 options, single choice, closes at
--    a date. Own small tables: the campus poll tables hang off campus_posts.

-- ---------- 1. quiz homework ----------

create table quiz_homework (
  id             bigint generated always as identity primary key,
  quiz_id        bigint not null references quizzes(id) on delete cascade,
  owner_id       bigint not null references users(id) on delete cascade,
  group_id       bigint references study_groups(id) on delete cascade,  -- null = assigned by link only
  code           text not null unique check (code ~ '^[A-HJ-NP-Z2-9]{10}$'),
  title          text not null check (char_length(title) between 1 and 200),
  subject        text not null default '' check (char_length(subject) <= 80),
  note           text not null default '' check (char_length(note) <= 500),
  due_at         timestamptz not null,
  max_attempts   int not null default 1 check (max_attempts between 1 and 10),
  created_at     timestamptz not null default now()
);
create index quiz_homework_quiz on quiz_homework (quiz_id, due_at);
create index quiz_homework_owner on quiz_homework (owner_id, created_at desc);
create index quiz_homework_group on quiz_homework (group_id, due_at) where group_id is not null;

-- students who opened a link-mode homework (group homework goes to the group's current members)
create table quiz_homework_takers (
  homework_id bigint not null references quiz_homework(id) on delete cascade,
  user_id     bigint not null references users(id) on delete cascade,
  joined_at   timestamptz not null default now(),
  primary key (homework_id, user_id)
);
create index quiz_homework_takers_user on quiz_homework_takers (user_id);

create table quiz_homework_attempts (
  id            bigint generated always as identity primary key,
  homework_id   bigint not null references quiz_homework(id) on delete cascade,
  user_id       bigint not null references users(id) on delete cascade,
  score         numeric(8, 2) not null,
  max_score     int not null,
  percentage    int not null check (percentage between 0 and 100),
  correct_count int not null,
  total         int not null,
  time_spent    int not null default 0,
  created_at    timestamptz not null default now()
);
create index quiz_homework_attempts_hw on quiz_homework_attempts (homework_id, user_id);
create index quiz_homework_attempts_user on quiz_homework_attempts (user_id);

-- per graded question: right or wrong (for «hardest questions»); never the given answer or the key
create table quiz_homework_answers (
  attempt_id  bigint not null references quiz_homework_attempts(id) on delete cascade,
  position    int not null,
  question_id bigint references quiz_questions(id) on delete set null,
  credit      real not null default 0 check (credit between 0 and 1),
  is_correct  boolean not null default false,
  primary key (attempt_id, position)
);
create index quiz_homework_answers_question on quiz_homework_answers (question_id);

alter table quiz_homework enable row level security;
alter table quiz_homework_takers enable row level security;
alter table quiz_homework_attempts enable row level security;
alter table quiz_homework_answers enable row level security;

grant select, insert, delete on quiz_homework to app_user;
grant select on quiz_homework_takers, quiz_homework_attempts, quiz_homework_answers to app_user;

-- the owner, the group's members and link takers read a homework; only the quiz owner creates one, for a group
-- only as its starosta; only the owner deletes it
create policy quiz_homework_read on quiz_homework for select to app_user
  using (owner_id = app_user_id()
         or (group_id is not null and app_is_group_member(group_id))
         or exists (select 1 from quiz_homework_takers t where t.homework_id = quiz_homework.id and t.user_id = app_user_id()));
create policy quiz_homework_insert on quiz_homework for insert to app_user
  with check (owner_id = app_user_id()
              and exists (select 1 from quizzes q where q.id = quiz_id and q.user_id = app_user_id())
              and (group_id is null or app_is_group_starosta(group_id)));
create policy quiz_homework_delete on quiz_homework for delete to app_user using (owner_id = app_user_id());
create policy quiz_homework_takers_self on quiz_homework_takers for select to app_user using (user_id = app_user_id());
create policy quiz_homework_attempts_self on quiz_homework_attempts for select to app_user using (user_id = app_user_id());
create policy quiz_homework_answers_self on quiz_homework_answers for select to app_user
  using (exists (select 1 from quiz_homework_attempts a where a.id = attempt_id and a.user_id = app_user_id()));

-- ---------- 2. starosta as verifier ----------

alter table student_verifications drop constraint if exists student_verifications_method_check;
alter table student_verifications add constraint student_verifications_method_check
  check (method in ('email', 'google_workspace', 'manual', 'starosta'));
-- the per-starosta, per-semester quota counts these
create index if not exists student_verifications_starosta on student_verifications (reviewer_id, verified_at)
  where method = 'starosta';

-- ---------- 3. polls in starosta announcements ----------

create table group_broadcast_polls (
  broadcast_id bigint primary key references group_broadcasts(id) on delete cascade,
  group_id     bigint not null references study_groups(id) on delete cascade,
  question     text not null check (char_length(question) between 1 and 200),
  closes_at    timestamptz not null
);
create table group_poll_options (
  broadcast_id bigint not null references group_broadcast_polls(broadcast_id) on delete cascade,
  idx          smallint not null check (idx between 0 and 5),
  label        text not null check (char_length(label) between 1 and 80),
  primary key (broadcast_id, idx)
);
-- one vote per member per poll (the primary key is the double-vote guard); final
create table group_poll_votes (
  broadcast_id bigint not null references group_broadcast_polls(broadcast_id) on delete cascade,
  group_id     bigint not null references study_groups(id) on delete cascade,
  user_id      bigint not null references users(id) on delete cascade,
  idx          smallint not null,
  created_at   timestamptz not null default now(),
  primary key (broadcast_id, user_id),
  foreign key (broadcast_id, idx) references group_poll_options (broadcast_id, idx) on delete cascade
);
create index group_poll_votes_user on group_poll_votes (user_id);

alter table group_broadcast_polls enable row level security;
alter table group_poll_options enable row level security;
alter table group_poll_votes enable row level security;

grant select, insert on group_broadcast_polls, group_poll_options to app_user;
grant select, insert on group_poll_votes to app_user;
create policy group_polls_read on group_broadcast_polls for select to app_user using (app_is_group_member(group_id));
create policy group_polls_insert on group_broadcast_polls for insert to app_user
  with check (app_is_group_starosta(group_id)
    and exists (select 1 from group_broadcasts b where b.id = broadcast_id and b.group_id = group_broadcast_polls.group_id));
create policy group_poll_options_read on group_poll_options for select to app_user
  using (exists (select 1 from group_broadcast_polls p where p.broadcast_id = group_poll_options.broadcast_id));
create policy group_poll_options_insert on group_poll_options for insert to app_user
  with check (exists (select 1 from group_broadcast_polls p where p.broadcast_id = group_poll_options.broadcast_id
    and app_is_group_starosta(p.group_id)));
-- a member sees and casts only their own vote; totals are counted by the server after the visibility check
create policy group_poll_votes_self on group_poll_votes for select to app_user using (user_id = app_user_id());
create policy group_poll_votes_cast on group_poll_votes for insert to app_user
  with check (user_id = app_user_id() and app_is_group_member(group_id)
    and exists (select 1 from group_broadcast_polls p where p.broadcast_id = group_poll_votes.broadcast_id
      and p.group_id = group_poll_votes.group_id));
-- (the closing time is checked in Go against the API clock, with the poll row locked)

-- per-option totals of polls the caller may see results of: a member who voted, the starosta, or anyone in the
-- group once the poll closed (p_now = the API clock). Never who voted for what.
create or replace function app_group_poll_counts(p_broadcasts bigint[], p_now timestamptz)
returns table (broadcast_id bigint, idx smallint, votes bigint)
language sql stable security definer set search_path = public, pg_temp as $$
  select v.broadcast_id, v.idx, count(*)
  from group_poll_votes v join group_broadcast_polls p on p.broadcast_id = v.broadcast_id
  where v.broadcast_id = any(p_broadcasts)
    and app_is_group_member(p.group_id)
    and (p.closes_at <= p_now or app_is_group_starosta(p.group_id)
         or exists (select 1 from group_poll_votes x where x.broadcast_id = p.broadcast_id and x.user_id = app_user_id()))
  group by v.broadcast_id, v.idx
$$;
revoke all on function app_group_poll_counts(bigint[], timestamptz) from public;
grant execute on function app_group_poll_counts(bigint[], timestamptz) to app_user;
