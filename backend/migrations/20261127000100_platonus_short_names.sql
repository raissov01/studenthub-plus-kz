-- Short subject names for students (internal/platonus/live/shortnames.go): one LLM answer per (Russian subject code,
-- language), shared by every student who has that subject, so the model is called once per new subject, not per
-- student. full_name is the Platonus name the short one was made from: when Platonus renames the subject the row is
-- stale and is made again. No user id, server-only (RLS on, no grant, no policy), like platonus_service_success.
create table platonus_short_names (
  ru_code    text not null check (ru_code <> '' and length(ru_code) <= 64),
  lang       text not null check (lang in ('kk', 'ru', 'en')),
  full_name  text not null check (length(full_name) <= 400),
  short_name text not null check (short_name <> '' and length(short_name) <= 80),
  created_at timestamptz not null default now(),
  primary key (ru_code, lang)
);
alter table platonus_short_names enable row level security;
revoke all on platonus_short_names from app_user;
