-- «Пәндерге пікір» (internal/subjectreviews, FEATURE_SUBJECT_REVIEWS, docs/SUBJECT_REVIEWS.md): what students who took
-- a subject say about the SUBJECT (never about a teacher): three 1–5 ratings, an optional short tip and the term.
--
-- * One row per (student, subject); the subject is its Russian Platonus code (ru_code), the key of the names map and
--   of platonus_short_names. Only a student with an active Platonus link whose transcript or gradebook has the
--   subject may write (checked by the server); the row is editable and deletable.
-- * Ratings are published at once; a tip goes through the shared moderation queue (tip_status, tip_submission =
--   the submissions row deciding it). A tip hidden by reports ('hidden') waits in the queue again.
-- * Anonymous: other students only ever get aggregates and tip texts, and only when the subject has ≥ 5 reviews.
-- * app_user reads its own rows (RLS, select only: the data export and «my review»); every write is the server's,
--   after the eligibility check. Deleting the account deletes the rows (cascade).

create table subject_reviews (
  id             bigint generated always as identity primary key,
  user_id        bigint not null references users(id) on delete cascade,
  ru_code        text not null check (ru_code <> '' and length(ru_code) <= 64),
  term           text not null check (term ~ '^20[0-9]{2}-(1|2|-1|-2)$'),
  difficulty     smallint not null check (difficulty between 1 and 5),
  usefulness     smallint not null check (usefulness between 1 and 5),
  workload       smallint not null check (workload between 1 and 5),
  tip            text not null default '' check (length(tip) <= 500),
  tip_status     text not null default 'none' check (tip_status in ('none', 'pending', 'published', 'rejected', 'hidden')),
  tip_reason     text check (tip_reason is null or length(tip_reason) <= 500),
  tip_submission bigint,
  created_at     timestamptz not null default now(),
  updated_at     timestamptz not null default now(),
  unique (user_id, ru_code),
  check ((tip = '') = (tip_status = 'none'))
);
create index subject_reviews_code on subject_reviews (ru_code);
create index subject_reviews_submission on subject_reviews (tip_submission) where tip_submission is not null;

alter table subject_reviews enable row level security;
revoke all on subject_reviews from app_user;
grant select on subject_reviews to app_user;
create policy subject_reviews_own on subject_reviews for select to app_user using (user_id = app_user_id());
