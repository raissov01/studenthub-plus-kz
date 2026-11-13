-- «Файлдан оқу» and «Неге қате?» (FEATURE_STUDYAI, internal/quiz/study.go, docs/api/quiz.md).
-- Additive only: two columns with defaults on the question and attempt tables (where a generated
-- question's source quote sits in the uploaded file) and a cache of AI explanations.

-- page of the uploaded file the source quote was found on (0 = unknown / a file without pages)
-- and that file's name (empty for typed text and hand-made questions)
alter table quiz_questions add column if not exists source_page int not null default 0
  check (source_page between 0 and 10000);
alter table quiz_questions add column if not exists source_file text not null default ''
  check (char_length(source_file) <= 120);
alter table quiz_attempt_answers add column if not exists source_page int not null default 0
  check (source_page between 0 and 10000);
alter table quiz_attempt_answers add column if not exists source_file text not null default ''
  check (char_length(source_file) <= 120);

-- «Неге қате?» explanations, cached by a hash of the question's stored snapshot (prompt, options,
-- correct key, author's explanation, source quote) and the output language. Only reachable through
-- the student's own attempt, which already shows the key, so a cached text never reveals more.
-- Server-side only: RLS on and no policy, so app_user cannot read it.
create table if not exists quiz_explanations (
  hash       text not null check (hash ~ '^[0-9a-f]{64}$'),
  lang       text not null check (lang in ('kk', 'ru', 'en')),
  body       text not null check (char_length(body) between 1 and 3000),
  created_at timestamptz not null default now(),
  primary key (hash, lang)
);
alter table quiz_explanations enable row level security;
