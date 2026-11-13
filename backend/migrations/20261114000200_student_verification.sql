-- Verified student status and the live student card (internal/verify, FEATURE_VERIFY, docs/VERIFY.md).
--
-- * student_verifications: one row per attempt. At most one live row (pending or verified) per user.
--   method: email (code sent to a university address), google_workspace (a verified Google ID token whose
--   hd / email domain is in the university's list), manual (admin or the university's staff confirmed it
--   from the console queue, optionally with a student-ID photo that is deleted right after the decision).
--   A verified row counts while expires_at is in the future (end of the academic year, 1 September).
-- * student_verify_codes: the live email code, stored as an HMAC only; server-only (no app_user grant).
-- * card_scans: what a partner / organizer check of the rotating card QR returned, for the student's own
--   history and partner counts. No DB write is needed to validate a token; this is a log.
-- * app_student_verified(user): the badge, readable by app_user for any user (true/false only), so listings
--   read under RLS can show it without seeing anyone's verification rows.
-- All additive; nothing existing changes.

create table student_verifications (
  id           bigint generated always as identity primary key,
  user_id      bigint not null references users(id) on delete cascade,
  method       text not null check (method in ('email', 'google_workspace', 'manual')),
  status       text not null check (status in ('pending', 'verified', 'rejected', 'replaced', 'revoked')),
  university   text not null check (length(university) between 1 and 120),
  email        text check (email is null or length(email) between 3 and 254),
  google_sub   text check (google_sub is null or length(google_sub) between 1 and 255),
  photo        text check (photo is null or photo ~ '^[0-9a-f]{32}\.jpg$'),
  note         text check (note is null or length(note) <= 300),
  reviewer_id  bigint references users(id) on delete set null,
  reason       text check (reason is null or length(reason) <= 300),
  verified_at  timestamptz,
  expires_at   timestamptz,
  decided_at   timestamptz,
  reminded_at  timestamptz,
  created_at   timestamptz not null default now(),
  check (status <> 'verified' or (verified_at is not null and expires_at is not null))
);
create unique index student_verifications_live on student_verifications (user_id) where status in ('pending', 'verified');
create index student_verifications_queue on student_verifications (created_at) where status = 'pending';
create index student_verifications_expiry on student_verifications (expires_at) where status = 'verified';
create index student_verifications_email on student_verifications (lower(email)) where status = 'verified';

create table student_verify_codes (
  user_id     bigint primary key references users(id) on delete cascade,
  university  text not null,
  email       text not null,
  code_hash   bytea not null,
  attempts    int not null default 0 check (attempts >= 0),
  expires_at  timestamptz not null,
  created_at  timestamptz not null default now()
);

create table card_scans (
  id          bigint generated always as identity primary key,
  user_id     bigint not null references users(id) on delete cascade,
  scanner_id  bigint references users(id) on delete set null,
  purpose     text not null check (purpose in ('check', 'discount', 'event')),
  ref         text check (ref is null or length(ref) <= 64),
  verified    boolean not null,
  at          timestamptz not null default now()
);
create index card_scans_user on card_scans (user_id, at);

create or replace function app_student_verified(p_user bigint) returns boolean
language sql stable security definer set search_path = public, pg_temp as $$
  select exists (select 1 from student_verifications
    where user_id = p_user and status = 'verified' and expires_at > now())
$$;
revoke all on function app_student_verified(bigint) from public;
grant execute on function app_student_verified(bigint) to app_user;

alter table student_verifications enable row level security;
alter table student_verify_codes enable row level security;
alter table card_scans enable row level security;
revoke all on student_verifications, student_verify_codes, card_scans from app_user;
grant select on student_verifications, card_scans to app_user;
create policy student_verifications_self on student_verifications for select to app_user using (user_id = app_user_id());
create policy card_scans_self on card_scans for select to app_user using (user_id = app_user_id());
