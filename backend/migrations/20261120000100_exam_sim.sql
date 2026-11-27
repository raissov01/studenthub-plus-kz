-- Exam simulators (IELTS Academic CD, Digital SAT): content bank, timed attempts, scoring.
-- FEATURE_EXAMSIM (internal/exam, docs/exam-sim.md). Design: replica-studenthub/sim/{architecture,schema,api}.md.
--
-- Conventions copied from the existing migrations (20261028000001_init.sql, 20261028000019_quiz.sql):
--   * bigint identity ids, users(id) is bigint; timestamptz everywhere (stored UTC, shown Asia/Almaty)
--   * RLS through app_user + app_user_id() (Go: db.WithUser); app_is_site_admin() from 20261105000042_clubs.sql
--   * the privileged path (Go: db.Tx, table owner, bypasses RLS) does grading, routing, timers and jobs
--   * no app_user policy on a table = no access for app_user
--
-- Access model in one paragraph:
--   Content (forms, sections, modules) of PUBLISHED forms is readable by any signed-in user; DRAFT content only by
--   site admins. Items and stimuli are readable only by admins, or by a student who has STARTED a run of that
--   module (no peeking at Listening part 4 or at SAT module 2 before it is served). Answer keys and rationales are
--   never readable by app_user; the review endpoint reads them in db.Tx after checking that the attempt belongs to
--   the caller and the module is submitted. Students write their own responses/annotations/events only while the
--   module run is active and before run.writable_until (deadline + offline grace). Attempts, runs, scores,
--   recordings and jobs are written only by the server.

-- ---------------------------------------------------------------------------------------------------------------
-- 1. Exams and forms
-- ---------------------------------------------------------------------------------------------------------------

create table exams (
  id           bigint generated always as identity primary key,
  code         text not null unique check (code in ('ielts_academic', 'sat')),
  name         text not null,                         -- neutral product name, never the official brand
  scoring_kind text not null check (scoring_kind in ('band', 'scaled_1600')),
  tools        jsonb not null default '{}',           -- defaults: {"highlight":true,"calculator":"none|scientific|graphing",...}
  is_live      boolean not null default false,        -- shown in the catalogue (per-exam rollout inside FEATURE_EXAMSIM)
  position     smallint not null default 0,
  created_at   timestamptz not null default now()
);

create table exam_forms (
  id            bigint generated always as identity primary key,
  exam_id       bigint not null references exams(id) on delete restrict,
  slug          text not null check (slug ~ '^[a-z0-9][a-z0-9-]{1,62}$'),
  version       int not null default 1 check (version >= 1),
  title         text not null check (char_length(title) between 1 and 200),
  kind          text not null default 'full' check (kind in ('full', 'section', 'preview')),
  status        text not null default 'draft' check (status in ('draft', 'review', 'published', 'archived')),
  -- where the content comes from; 'licensed' rows must say what licence covers them (rights_note)
  source        text not null check (source in ('siva_original', 'licensed', 'mynew_port')),
  rights_note   text not null default '' check (char_length(rights_note) <= 1000),
  access        text not null default 'free' check (access in ('free', 'premium')),
  description   jsonb not null default '{}',          -- {"kk":..,"ru":..,"en":..}
  config        jsonb not null default '{}',          -- {"route_threshold":0.6667,"section_order":"fixed|choice","offline_grace_sec":900}
  item_count    int not null default 0,
  created_by    bigint references users(id) on delete set null,
  published_at  timestamptz,
  created_at    timestamptz not null default now(),
  updated_at    timestamptz not null default now(),
  unique (slug, version),
  constraint exam_forms_rights check (source <> 'licensed' or char_length(rights_note) > 0),
  constraint exam_forms_published_at check ((status = 'published') = (published_at is not null) or status = 'archived')
);
create index exam_forms_catalog on exam_forms (exam_id, published_at desc) where status = 'published';
create index exam_forms_exam on exam_forms (exam_id, status);
create index exam_forms_created_by on exam_forms (created_by);

create table exam_sections (
  id              bigint generated always as identity primary key,
  form_id         bigint not null references exam_forms(id) on delete cascade,
  position        smallint not null check (position between 1 and 10),
  kind            text not null check (kind in ('listening', 'reading', 'writing', 'speaking',
                                                'rw', 'math')),
  title           text not null,
  directions      jsonb not null default '{}',        -- {"en": exam text, "kk": helper, "ru": helper}
  adaptive        boolean not null default false,     -- SAT: stage-2 module chosen from stage-1 result
  break_after_sec int not null default 0 check (break_after_sec between 0 and 1800),
  tools           jsonb not null default '{}',        -- overrides exams.tools (e.g. calculator per section)
  unique (form_id, position),
  unique (form_id, kind)
);
create index exam_sections_form on exam_sections (form_id, position);

-- the timed unit: every section has at least one module (IELTS: exactly one; SAT: stage 1 + easier + harder)
create table exam_modules (
  id             bigint generated always as identity primary key,
  section_id     bigint not null references exam_sections(id) on delete cascade,
  form_id        bigint not null references exam_forms(id) on delete cascade,  -- denormalised for RLS/queries
  stage          smallint not null default 1 check (stage in (1, 2)),
  variant        text not null default 'base' check (variant in ('base', 'easier', 'harder')),
  duration_sec   int check (duration_sec between 60 and 14400),  -- null only on preview forms (untimed);
                                                                   -- Listening: audio length + 120 s check time
  review_sec     int not null default 0 check (review_sec between 0 and 600),  -- IELTS Listening: 120
  question_count smallint not null default 0,
  unique (section_id, stage, variant),
  constraint exam_modules_stage_variant check ((stage = 1 and variant = 'base') or (stage = 2 and variant <> 'base'))
);
create index exam_modules_form on exam_modules (form_id);

-- ---------------------------------------------------------------------------------------------------------------
-- 2. Assets, stimuli, groups, items, keys
-- ---------------------------------------------------------------------------------------------------------------

-- files on the API host disk: $UPLOAD_DIR/exam/<sha256[:2]>/<sha256>.<ext>; served by Go with Range + signed token
create table exam_assets (
  id          bigint generated always as identity primary key,
  sha256      text not null unique check (sha256 ~ '^[0-9a-f]{64}$'),
  kind        text not null check (kind in ('audio', 'image', 'source_page', 'source_file', 'tts')),
  mime        text not null check (mime in ('audio/mpeg', 'audio/mp4', 'image/jpeg', 'image/png', 'image/webp',
                                           'image/svg+xml', 'application/pdf')),
  bytes       int not null check (bytes > 0 and bytes <= 60 * 1024 * 1024),
  duration_ms int check (duration_ms > 0),            -- audio only
  width       int, height int,                        -- images only
  form_id     bigint references exam_forms(id) on delete set null,  -- null = orphan, swept after 24 h
  created_by  bigint references users(id) on delete set null,
  created_at  timestamptz not null default now(),
  constraint exam_assets_audio_duration check (kind not in ('audio', 'tts') or duration_ms is not null)
);
create index exam_assets_form on exam_assets (form_id);
create index exam_assets_created_by on exam_assets (created_by);
create index exam_assets_orphans on exam_assets (created_at) where form_id is null;

-- shared material: a Reading passage, a Listening part's audio, a Writing task prompt, a figure/table, a cue card
create table exam_stimuli (
  id          bigint generated always as identity primary key,
  form_id     bigint not null references exam_forms(id) on delete cascade,
  module_id   bigint not null references exam_modules(id) on delete cascade,
  kind        text not null check (kind in ('passage', 'audio', 'writing_prompt', 'speaking_prompt', 'figure')),
  title       text not null default '',
  -- sanitised HTML subset (p, h3, em, strong, ul/ol/li, table, sup/sub, img[data-asset]) with a stable
  -- data-p="<n>" on every block, assigned at import; annotations anchor to (data-p, char offset)
  body_html   text not null default '' check (char_length(body_html) <= 60000),
  asset_id    bigint references exam_assets(id) on delete restrict,   -- audio or figure
  -- Listening: [{"part":1,"start_ms":0,"end_ms":402000}], transcript cues [{"ms":12000,"text":"..","q":[3]}]
  audio_parts jsonb not null default '[]',
  transcript  jsonb not null default '[]',
  constraint exam_stimuli_audio check (kind <> 'audio' or asset_id is not null)
);
create index exam_stimuli_module on exam_stimuli (module_id);
create index exam_stimuli_form on exam_stimuli (form_id);
create index exam_stimuli_asset on exam_stimuli (asset_id);

-- an IELTS "Questions 14-19" block or a SAT one-question screen: shared instructions + shared option list
create table exam_groups (
  id             bigint generated always as identity primary key,
  module_id      bigint not null references exam_modules(id) on delete cascade,
  form_id        bigint not null references exam_forms(id) on delete cascade,
  position       smallint not null,
  part_no        smallint not null default 1,         -- IELTS part / passage number for the footer bar
  stimulus_id    bigint references exam_stimuli(id) on delete set null,
  layout         text not null check (layout in ('single', 'split', 'audio', 'essay', 'speaking')),
  instructions   text not null default '' check (char_length(instructions) <= 2000),  -- English, as in the exam
  -- template text with blanks for completion tasks: "The museum opens at {{q:12}} on weekdays"
  template_html  text not null default '' check (char_length(template_html) <= 20000),
  shared_options jsonb not null default '[]',         -- [{"id":"A","text":"..."}] for matching / gap_choice
  options_reuse  boolean not null default false,      -- "You may use any letter more than once"
  unique (module_id, position)
);
create index exam_groups_form on exam_groups (form_id);
create index exam_groups_stimulus on exam_groups (stimulus_id);

create table exam_items (
  id            bigint generated always as identity primary key,
  form_id       bigint not null references exam_forms(id) on delete cascade,
  module_id     bigint not null references exam_modules(id) on delete cascade,
  group_id      bigint not null references exam_groups(id) on delete cascade,
  position      smallint not null,                    -- order inside the module
  number        smallint not null,                    -- what the student sees ("Question 12"); mcq_multi spans 2
  number_span   smallint not null default 1 check (number_span between 1 and 3),
  type          text not null check (type in ('mcq', 'mcq_multi', 'tfng', 'ynng', 'gap', 'gap_choice',
                                              'match', 'spr', 'essay', 'speaking')),
  stem          text not null default '' check (char_length(stem) <= 6000),  -- restricted Markdown + $LaTeX$
  data          jsonb not null default '{}',          -- player view only: options, max_words, choose_n, prep_sec...
  stimulus_id   bigint references exam_stimuli(id) on delete set null,       -- SAT: its own short passage
  points        numeric(4, 1) not null default 1 check (points >= 0),
  scored        boolean not null default true,        -- false = SAT pretest item
  domain        text not null default '',             -- SAT domain / IELTS question family
  skill         text not null default '',
  difficulty    smallint check (difficulty between 1 and 3),  -- 1 easy, 2 medium, 3 hard
  source_ref    text not null default '' check (char_length(source_ref) <= 200),  -- "C13 T1 p.18 Q5"
  source_asset  bigint references exam_assets(id) on delete set null,          -- page image for the key check
  -- QA workflow: imported/AI rows start as 'draft'; publish needs every item 'approved'
  review_status text not null default 'draft' check (review_status in ('draft', 'flagged', 'approved')),
  qa_flags      text[] not null default '{}',         -- bad_key, math_garbled, needs_figure, ocr_noise, ...
  key_checked_by bigint references users(id) on delete set null,
  key_checked_at timestamptz,
  updated_at    timestamptz not null default now(),
  unique (module_id, position),
  unique (module_id, id),                             -- target of the composite FK from exam_responses
  constraint exam_items_approved check (review_status <> 'approved' or (key_checked_at is not null
                                         and cardinality(qa_flags) = 0))
);
create index exam_items_form_review on exam_items (form_id, review_status);
create index exam_items_group on exam_items (group_id);
create index exam_items_stimulus on exam_items (stimulus_id);
create index exam_items_domain on exam_items (form_id, domain);
create index exam_items_source_asset on exam_items (source_asset);
create index exam_items_checked_by on exam_items (key_checked_by);

-- correct answers and rationales: never readable by app_user except site admins
create table exam_item_keys (
  item_id     bigint primary key references exam_items(id) on delete cascade,
  form_id     bigint not null references exam_forms(id) on delete cascade,
  -- mcq/gap_choice/match/tfng/ynng {"answer":"B"} | mcq_multi {"answers":["A","D"]}
  -- gap {"accept":["(the) laboratory","lab"],"max_words":2} | spr {"accept":["3/4",".75"],"value":"0.75"}
  -- essay/speaking: {} (not auto-graded)
  key         jsonb not null check (jsonb_typeof(key) = 'object'),
  -- {"en":"..","kk":"..","ru":"..","options":{"A":{"en":..,"kk":..,"ru":..}},"location":{"p":4,"start":120,"end":188}}
  explanation jsonb not null default '{}',
  updated_at  timestamptz not null default now()
);
create index exam_item_keys_form on exam_item_keys (form_id);

-- ---------------------------------------------------------------------------------------------------------------
-- 3. Scales (raw -> estimate). All rows are estimates; is_official stays false until a published source exists.
-- ---------------------------------------------------------------------------------------------------------------

create table exam_scale_tables (
  id           bigint generated always as identity primary key,
  exam_id      bigint not null references exams(id) on delete cascade,
  section_kind text not null check (section_kind in ('listening', 'reading', 'rw', 'math')),
  route        text not null default '-' check (route in ('-', 'easier', 'harder')),
  version      int not null default 1,
  raw          smallint not null check (raw >= 0),
  scaled       numeric(6, 1) not null,                -- band 0-9 (.5 steps), 200-800, 0-120
  scaled_low   numeric(6, 1),                         -- SAT: estimate - RMSE
  scaled_high  numeric(6, 1),
  source       text not null,                         -- "ielts.org anchors + Apurba94 (MIT)", "strix/albert (MIT)", "SIVA linear"
  is_official  boolean not null default false,
  unique (exam_id, section_kind, route, version, raw)
);

-- ---------------------------------------------------------------------------------------------------------------
-- 4. Import pipeline and key-check audit
-- ---------------------------------------------------------------------------------------------------------------

create table exam_import_batches (
  id          bigint generated always as identity primary key,
  exam_id     bigint not null references exams(id) on delete restrict,
  form_id     bigint references exam_forms(id) on delete set null,   -- the draft it produced
  source_kind text not null check (source_kind in ('bundle_json', 'mynew_ielts', 'ai_extract')),
  status      text not null default 'received' check (status in ('received', 'validated', 'committed', 'failed')),
  stats       jsonb not null default '{}',            -- {"items":60,"flagged":7,"warnings":[...]}
  error       text,
  created_by  bigint references users(id) on delete set null,
  created_at  timestamptz not null default now()
);
create index exam_import_batches_created on exam_import_batches (created_at desc);
create index exam_import_batches_form on exam_import_batches (form_id);
create index exam_import_batches_exam on exam_import_batches (exam_id);
create index exam_import_batches_user on exam_import_batches (created_by);

-- every key check / key change, so a wrong key can be traced (238 broken T/F/NG keys came from OCR)
create table exam_item_reviews (
  id         bigint generated always as identity primary key,
  item_id    bigint not null references exam_items(id) on delete cascade,
  actor_id   bigint references users(id) on delete set null,
  action     text not null check (action in ('key_ok', 'key_changed', 'flag', 'unflag', 'content_edit', 'errata')),
  before     jsonb,
  after      jsonb,
  note       text not null default '' check (char_length(note) <= 1000),
  created_at timestamptz not null default now()
);
create index exam_item_reviews_item on exam_item_reviews (item_id, created_at desc);
create index exam_item_reviews_actor on exam_item_reviews (actor_id);

-- ---------------------------------------------------------------------------------------------------------------
-- 5. Attempts
-- ---------------------------------------------------------------------------------------------------------------

create table exam_attempts (
  id              bigint generated always as identity primary key,
  user_id         bigint not null references users(id) on delete cascade,
  form_id         bigint not null references exam_forms(id) on delete restrict,  -- published forms never vanish
  exam_id         bigint not null references exams(id) on delete restrict,
  mode            text not null check (mode in ('full', 'section', 'preview')),
  status          text not null default 'in_progress'
                  check (status in ('in_progress', 'scoring', 'scored', 'abandoned')),
  -- the tab that may write; a second tab gets 409 session_taken until it calls /takeover
  active_session  uuid not null,
  session_seen_at timestamptz not null default now(),
  last_seq        bigint not null default 0,          -- highest client op seq applied (idempotent sync)
  break_ends_at   timestamptz,                        -- SAT 10-min break (server clock)
  settings        jsonb not null default '{}',        -- {"text_size":"regular|large|xlarge","contrast":"bw|wb|yb"}
  scale_version   int not null default 1,
  started_at      timestamptz not null default now(),
  finished_at     timestamptz,
  updated_at      timestamptz not null default now()
);
create unique index exam_attempts_one_open on exam_attempts (user_id, form_id) where status = 'in_progress';
create index exam_attempts_user on exam_attempts (user_id, started_at desc);
create index exam_attempts_form on exam_attempts (form_id);
create index exam_attempts_exam on exam_attempts (exam_id);
create index exam_attempts_idle on exam_attempts (session_seen_at) where status = 'in_progress';

-- one row per timed module the student will sit, created up front (stage 2 of an adaptive section: at routing)
create table exam_module_runs (
  id             bigint generated always as identity primary key,
  attempt_id     bigint not null references exam_attempts(id) on delete cascade,
  module_id      bigint not null references exam_modules(id) on delete restrict,
  section_id     bigint not null references exam_sections(id) on delete restrict,
  position       smallint not null,                   -- order inside the attempt
  status         text not null default 'pending'
                 check (status in ('pending', 'active', 'submitted', 'expired', 'skipped')),
  started_at     timestamptz,                         -- clock starts when the content is served, not before
  deadline_at    timestamptz,                         -- the only time authority; null = untimed preview
  writable_until timestamptz,                         -- deadline + offline grace; RLS uses it
  submitted_at   timestamptz,
  -- Listening: first play and last confirmed position (heartbeat), so a reload resumes, never replays
  audio_started_at timestamptz,
  audio_pos_ms   int not null default 0,
  -- late-sync guard. last_contact_at is the flush floor: now() after a sync that delivered the whole outbox (a
  -- partial batch, an empty one or one without ops of this run); started_at + the batch's newest elapsed_ms after a
  -- full / more:true batch, so the rest of one reconnect still lands. After the deadline an offline op is accepted
  -- only if elapsed_ms ≥ floor − started_at − 5 s (else it would have been flushed) and ≤ duration + 2 s.
  -- last_elapsed_ms: the highest elapsed_ms accepted (an op may lag it by up to 2 s of jitter).
  last_contact_at timestamptz,
  last_elapsed_ms int not null default 0,
  raw_correct    numeric(6, 1),                       -- filled at submit (routing input)
  route          text check (route in ('easier', 'harder')),  -- stage 2 only: why this variant
  unique (attempt_id, position),
  unique (id, module_id),                             -- target of the composite FK from exam_responses
  constraint exam_module_runs_timed check (status in ('pending', 'skipped') or started_at is not null),
  constraint exam_module_runs_deadline check (deadline_at is null or writable_until >= deadline_at)
);
create index exam_module_runs_attempt on exam_module_runs (attempt_id, position);
create index exam_module_runs_module on exam_module_runs (module_id, attempt_id);
create index exam_module_runs_section on exam_module_runs (section_id);
create index exam_module_runs_expiring on exam_module_runs (writable_until) where status = 'active';

create table exam_responses (
  attempt_id    bigint not null references exam_attempts(id) on delete cascade,
  item_id       bigint not null,
  run_id        bigint not null,
  module_id     bigint not null,
  value         jsonb,                                -- null = cleared; essay {"text":..,"words":n}
  marked        boolean not null default false,
  eliminated    text[] not null default '{}',         -- struck option ids
  time_spent_ms int not null default 0 check (time_spent_ms >= 0),
  client_seq    bigint not null default 0,            -- highest op seq applied to this row (any field)
  -- per field group: an op older than the last one applied to the same field is refused as "stale"
  value_seq     bigint not null default 0,
  mark_seq      bigint not null default 0,
  elim_seq      bigint not null default 0,
  time_seq      bigint not null default 0,
  -- grading (server, at submit; re-run on key errata)
  credit        numeric(4, 1),
  is_correct    boolean,
  graded_at     timestamptz,
  updated_at    timestamptz not null default now(),
  primary key (attempt_id, item_id),
  foreign key (module_id, item_id) references exam_items(module_id, id) on delete cascade,
  foreign key (run_id, module_id) references exam_module_runs(id, module_id) on delete cascade
);
create index exam_responses_run on exam_responses (run_id);
create index exam_responses_item on exam_responses (item_id);    -- item stats, errata rescore
create index exam_responses_module on exam_responses (module_id, item_id);

-- highlights and notes; anchors are (paragraph data-p, char offset) so text-size changes do not move them
create table exam_annotations (
  id          bigint generated always as identity primary key,
  attempt_id  bigint not null references exam_attempts(id) on delete cascade,
  user_id     bigint not null references users(id) on delete cascade,
  client_id   uuid not null,                          -- generated in the browser: idempotent offline upsert
  stimulus_id bigint references exam_stimuli(id) on delete cascade,
  item_id     bigint references exam_items(id) on delete cascade,   -- SAT: highlight inside a question stem
  kind        text not null check (kind in ('highlight', 'note')),
  anchor      jsonb not null,                         -- {"p1":3,"o1":15,"p2":3,"o2":61,"quote":"..."}
  color       text not null default 'yellow' check (color in ('yellow', 'blue', 'pink', 'underline')),
  note        text not null default '' check (char_length(note) <= 2000),
  deleted_at  timestamptz,
  updated_at  timestamptz not null default now(),
  unique (attempt_id, client_id),
  constraint exam_annotations_target check ((stimulus_id is null) <> (item_id is null))
);
create index exam_annotations_attempt on exam_annotations (attempt_id);
create index exam_annotations_user on exam_annotations (user_id);
create index exam_annotations_stimulus on exam_annotations (stimulus_id);
create index exam_annotations_item on exam_annotations (item_id);

-- Speaking answers; files at $UPLOAD_DIR/exam-rec/<attempt>/<item>.<webm|m4a>, deleted after retention (90 d)
create table exam_recordings (
  id          bigint generated always as identity primary key,
  attempt_id  bigint not null references exam_attempts(id) on delete cascade,
  item_id     bigint not null references exam_items(id) on delete cascade,
  mime        text not null check (mime in ('audio/webm', 'audio/mp4', 'audio/ogg')),
  bytes       int not null check (bytes > 0 and bytes <= 8 * 1024 * 1024),
  duration_ms int not null check (duration_ms between 0 and 200000),
  path        text not null,
  transcript  text,                                   -- STT result
  stt_status  text not null default 'queued' check (stt_status in ('queued', 'done', 'failed', 'skipped')),
  created_at  timestamptz not null default now(),
  purged_at   timestamptz,                            -- file removed by retention, row kept for the score
  unique (attempt_id, item_id)
);
create index exam_recordings_item on exam_recordings (item_id);
create index exam_recordings_retention on exam_recordings (created_at) where purged_at is null;

create table exam_scores (
  id           bigint generated always as identity primary key,
  attempt_id   bigint not null references exam_attempts(id) on delete cascade,
  section_kind text not null check (section_kind in ('listening', 'reading', 'writing', 'speaking', 'rw', 'math',
                                                     'overall')),
  source       text not null check (source in ('auto', 'ai', 'teacher')),
  status       text not null default 'ready' check (status in ('pending', 'ready', 'failed')),
  raw          numeric(6, 1),
  raw_max      numeric(6, 1),
  scaled       numeric(6, 1),                         -- band / 200-800 / 400-1600 / 0-120
  scaled_low   numeric(6, 1),
  scaled_high  numeric(6, 1),
  -- W/S: {"task1":{"TA":6,"CC":6.5,"LR":6,"GRA":5.5,"band":6},"task2":{...},"comments":{...}}
  criteria     jsonb not null default '{}',
  domains      jsonb not null default '[]',           -- [{"domain":"Algebra","correct":9,"total":13}]
  model        text,                                  -- AI model id, for audit
  reviewer_id  bigint references users(id) on delete set null,
  scale_version int,
  created_at   timestamptz not null default now(),
  updated_at   timestamptz not null default now(),
  unique (attempt_id, section_kind, source)
);
create index exam_scores_reviewer on exam_scores (reviewer_id);
create index exam_scores_pending on exam_scores (created_at) where status = 'pending';

-- integrity log and support trail (soft proctoring only); capped per attempt in Go (2,000 rows)
create table exam_events (
  id         bigint generated always as identity primary key,
  attempt_id bigint not null references exam_attempts(id) on delete cascade,
  run_id     bigint references exam_module_runs(id) on delete cascade,
  kind       text not null check (kind in ('focus_lost', 'focus_back', 'reload', 'offline', 'online', 'takeover',
                                           'audio_error', 'audio_stall', 'paste', 'time_up', 'upload_failed',
                                           'late_sync_rejected', 'late_sync_accepted')),
  data       jsonb not null default '{}',
  client_at  timestamptz,
  at         timestamptz not null default now()
);
create index exam_events_attempt on exam_events (attempt_id, at);
create index exam_events_run on exam_events (run_id);

-- background work, claimed with `for update skip locked` by GET /api/cron/exam
create table exam_jobs (
  id           bigint generated always as identity primary key,
  kind         text not null check (kind in ('score_writing', 'stt', 'score_speaking', 'rescore_item',
                                             'explain_item', 'finalize_attempt')),
  ref_id       bigint not null,                       -- attempt id, recording id or item id (by kind)
  status       text not null default 'queued' check (status in ('queued', 'running', 'done', 'failed')),
  tries        smallint not null default 0,
  run_after    timestamptz not null default now(),
  locked_until timestamptz,
  generation   int not null default 0,                -- bumped by every enqueue: an older run never marks it done
  last_error   text,
  created_at   timestamptz not null default now(),
  unique (kind, ref_id)                               -- enqueue is idempotent
);
create index exam_jobs_due on exam_jobs (run_after) where status in ('queued', 'running');

-- AI scoring budget per Almaty day (writing = 1 unit per task, speaking = 1 unit per part)
create table exam_ai_usage (
  user_id bigint not null references users(id) on delete cascade,
  day     date not null,
  units   int not null default 0,
  primary key (user_id, day)
);

-- ---------------------------------------------------------------------------------------------------------------
-- 6. Triggers
-- ---------------------------------------------------------------------------------------------------------------

create function exam_touch() returns trigger language plpgsql as $$
begin
  new.updated_at := now();
  return new;
end $$;
create trigger exam_forms_touch before update on exam_forms for each row execute function exam_touch();
create trigger exam_items_touch before update on exam_items for each row execute function exam_touch();
create trigger exam_item_keys_touch before update on exam_item_keys for each row execute function exam_touch();
create trigger exam_attempts_touch before update on exam_attempts for each row execute function exam_touch();
create trigger exam_responses_touch before update on exam_responses for each row execute function exam_touch();
create trigger exam_annotations_touch before update on exam_annotations for each row execute function exam_touch();
create trigger exam_scores_touch before update on exam_scores for each row execute function exam_touch();

-- published content is frozen; only keys/explanations may change (errata -> rescore job), via exam_item_keys.
-- Exception: account deletion nulls exam_items.key_checked_by (on delete set null); that audit-only change passes.
create function exam_frozen_guard() returns trigger language plpgsql as $$
declare st text;
begin
  if tg_op = 'UPDATE' and tg_table_name = 'exam_items'
     and (to_jsonb(new) - 'key_checked_by' - 'updated_at') = (to_jsonb(old) - 'key_checked_by' - 'updated_at') then
    return new;
  end if;
  -- both sides of an UPDATE (a row moved between forms) and FOR SHARE, so a concurrent publish waits for us
  if tg_op in ('UPDATE', 'DELETE') then
    select status into st from exam_forms where id = old.form_id for share;
    if st in ('published', 'archived') then
      raise exception 'exam_form_frozen' using errcode = 'P0001';
    end if;
  end if;
  if tg_op in ('INSERT', 'UPDATE') then
    select status into st from exam_forms where id = new.form_id for share;
    if st in ('published', 'archived') then
      raise exception 'exam_form_frozen' using errcode = 'P0001';
    end if;
  end if;
  if tg_op = 'DELETE' then return old; end if;
  return new;
end $$;
create trigger exam_sections_frozen before insert or update or delete on exam_sections
  for each row execute function exam_frozen_guard();
create trigger exam_modules_frozen before insert or update or delete on exam_modules
  for each row execute function exam_frozen_guard();
create trigger exam_stimuli_frozen before insert or update or delete on exam_stimuli
  for each row execute function exam_frozen_guard();
create trigger exam_groups_frozen before insert or update or delete on exam_groups
  for each row execute function exam_frozen_guard();
create trigger exam_items_frozen before insert or update or delete on exam_items
  for each row execute function exam_frozen_guard();

-- a form can be published only when every item passed the human key check
create function exam_publish_guard() returns trigger language plpgsql as $$
begin
  if new.status = 'published' and old.status <> 'published' then
    if exists (select 1 from exam_items where form_id = new.id and review_status <> 'approved') then
      raise exception 'exam_form_unreviewed' using errcode = 'P0001';
    end if;
    if not exists (select 1 from exam_items where form_id = new.id) then
      raise exception 'exam_form_empty' using errcode = 'P0001';
    end if;
    new.published_at := now();
  end if;
  return new;
end $$;
create trigger exam_forms_publish before update of status on exam_forms
  for each row execute function exam_publish_guard();

-- ---------------------------------------------------------------------------------------------------------------
-- 7. RLS helpers
-- ---------------------------------------------------------------------------------------------------------------

-- the caller has started a run of this module (content may be shown)
create function app_exam_module_open(p_module bigint) returns boolean
language sql stable security definer set search_path = public, pg_temp as $$
  select exists (
    select 1 from exam_module_runs r join exam_attempts a on a.id = r.attempt_id
    where r.module_id = p_module and a.user_id = app_user_id() and r.started_at is not null)
$$;

-- the caller may write into this run right now
create function app_exam_run_writable(p_run bigint) returns boolean
language sql stable security definer set search_path = public, pg_temp as $$
  select exists (
    select 1 from exam_module_runs r join exam_attempts a on a.id = r.attempt_id
    where r.id = p_run and a.user_id = app_user_id() and a.status = 'in_progress'
      and r.status = 'active' and (r.writable_until is null or now() <= r.writable_until))
$$;

create function app_exam_attempt_open(p_attempt bigint) returns boolean
language sql stable security definer set search_path = public, pg_temp as $$
  select exists (select 1 from exam_attempts a
                 where a.id = p_attempt and a.user_id = app_user_id() and a.status = 'in_progress')
$$;

revoke all on function app_exam_module_open(bigint), app_exam_run_writable(bigint),
  app_exam_attempt_open(bigint) from public;
grant execute on function app_exam_module_open(bigint), app_exam_run_writable(bigint),
  app_exam_attempt_open(bigint) to app_user;

-- ---------------------------------------------------------------------------------------------------------------
-- 8. RLS policies
-- ---------------------------------------------------------------------------------------------------------------

alter table exams enable row level security;
alter table exam_forms enable row level security;
alter table exam_sections enable row level security;
alter table exam_modules enable row level security;
alter table exam_assets enable row level security;
alter table exam_stimuli enable row level security;
alter table exam_groups enable row level security;
alter table exam_items enable row level security;
alter table exam_item_keys enable row level security;
alter table exam_scale_tables enable row level security;
alter table exam_import_batches enable row level security;
alter table exam_item_reviews enable row level security;
alter table exam_attempts enable row level security;
alter table exam_module_runs enable row level security;
alter table exam_responses enable row level security;
alter table exam_annotations enable row level security;
alter table exam_recordings enable row level security;
alter table exam_scores enable row level security;
alter table exam_events enable row level security;
alter table exam_jobs enable row level security;
alter table exam_ai_usage enable row level security;

-- content: published -> everyone signed in; drafts -> site admins; admins write
grant select on exams, exam_forms, exam_sections, exam_modules, exam_stimuli, exam_groups, exam_items,
  exam_scale_tables to app_user;
grant insert, update, delete on exams, exam_forms, exam_sections, exam_modules, exam_stimuli, exam_groups,
  exam_items, exam_item_keys, exam_assets, exam_scale_tables to app_user;
grant select on exam_item_keys, exam_assets, exam_import_batches, exam_item_reviews to app_user;
grant insert, update on exam_import_batches to app_user;
grant insert on exam_item_reviews to app_user;

create policy exams_read on exams for select to app_user using (is_live or app_is_site_admin());
create policy exams_admin on exams for all to app_user using (app_is_site_admin()) with check (app_is_site_admin());

create policy exam_forms_read on exam_forms for select to app_user
  using (status = 'published' or app_is_site_admin());
create policy exam_forms_admin on exam_forms for all to app_user
  using (app_is_site_admin()) with check (app_is_site_admin());

create policy exam_sections_read on exam_sections for select to app_user
  using (exists (select 1 from exam_forms f where f.id = form_id));            -- runs under exam_forms_read
create policy exam_sections_admin on exam_sections for all to app_user
  using (app_is_site_admin()) with check (app_is_site_admin());
create policy exam_modules_read on exam_modules for select to app_user
  using (exists (select 1 from exam_forms f where f.id = form_id));
create policy exam_modules_admin on exam_modules for all to app_user
  using (app_is_site_admin()) with check (app_is_site_admin());

-- item-level content only after the module run started (or admin)
create policy exam_stimuli_read on exam_stimuli for select to app_user
  using (app_is_site_admin() or app_exam_module_open(module_id));
create policy exam_stimuli_admin on exam_stimuli for all to app_user
  using (app_is_site_admin()) with check (app_is_site_admin());
create policy exam_groups_read on exam_groups for select to app_user
  using (app_is_site_admin() or app_exam_module_open(module_id));
create policy exam_groups_admin on exam_groups for all to app_user
  using (app_is_site_admin()) with check (app_is_site_admin());
create policy exam_items_read on exam_items for select to app_user
  using (app_is_site_admin() or app_exam_module_open(module_id));
create policy exam_items_admin on exam_items for all to app_user
  using (app_is_site_admin()) with check (app_is_site_admin());

-- keys, assets registry, import, reviews: admins only (students never, not even after submit: review reads in db.Tx)
create policy exam_item_keys_admin on exam_item_keys for all to app_user
  using (app_is_site_admin()) with check (app_is_site_admin());
create policy exam_assets_admin on exam_assets for all to app_user
  using (app_is_site_admin()) with check (app_is_site_admin());
create policy exam_import_batches_admin on exam_import_batches for all to app_user
  using (app_is_site_admin()) with check (app_is_site_admin());
create policy exam_item_reviews_admin on exam_item_reviews for all to app_user
  using (app_is_site_admin()) with check (app_is_site_admin() and actor_id = app_user_id());

create policy exam_scale_tables_read on exam_scale_tables for select to app_user using (true);
create policy exam_scale_tables_admin on exam_scale_tables for all to app_user
  using (app_is_site_admin()) with check (app_is_site_admin());

-- attempts / runs / scores / recordings: own rows readable; written by the server (db.Tx); admins read for review
-- exam_module_runs.raw_correct (set at each run submit) stays server-only until the attempt is scored: column grant
grant select on exam_attempts, exam_scores, exam_recordings, exam_ai_usage to app_user;
grant select (id, attempt_id, module_id, section_id, position, status, started_at, deadline_at, writable_until,
  submitted_at, audio_started_at, audio_pos_ms, route, last_contact_at, last_elapsed_ms) on exam_module_runs to app_user;
create policy exam_attempts_self on exam_attempts for select to app_user
  using (user_id = app_user_id() or app_is_site_admin());
create policy exam_module_runs_self on exam_module_runs for select to app_user
  using (exists (select 1 from exam_attempts a where a.id = attempt_id));     -- runs under exam_attempts_self
create policy exam_scores_self on exam_scores for select to app_user
  using (exists (select 1 from exam_attempts a where a.id = attempt_id));
create policy exam_recordings_self on exam_recordings for select to app_user
  using (exists (select 1 from exam_attempts a where a.id = attempt_id));
create policy exam_ai_usage_self on exam_ai_usage for select to app_user using (user_id = app_user_id());

-- responses: the student writes only into an active run before writable_until (the DB enforces the clock)
-- column-level grants: grading columns (credit, is_correct, graded_at) are neither readable nor writable by app_user
grant insert (attempt_id, item_id, run_id, module_id, value, marked, eliminated, time_spent_ms, client_seq,
  value_seq, mark_seq, elim_seq, time_seq) on exam_responses to app_user;
grant select (attempt_id, item_id, run_id, module_id, value, marked, eliminated, time_spent_ms, client_seq,
  value_seq, mark_seq, elim_seq, time_seq, updated_at) on exam_responses to app_user;
grant update (value, marked, eliminated, time_spent_ms, client_seq, value_seq, mark_seq, elim_seq, time_seq)
  on exam_responses to app_user;
create policy exam_responses_read on exam_responses for select to app_user
  using (exists (select 1 from exam_attempts a where a.id = attempt_id));
create policy exam_responses_insert on exam_responses for insert to app_user
  with check (app_exam_run_writable(run_id)
              and exists (select 1 from exam_module_runs r where r.id = run_id and r.attempt_id = exam_responses.attempt_id));
create policy exam_responses_update on exam_responses for update to app_user
  using (app_exam_run_writable(run_id)) with check (app_exam_run_writable(run_id));

-- annotations: own, while the attempt is open (soft-delete via deleted_at)
grant select, insert, update on exam_annotations to app_user;
create policy exam_annotations_read on exam_annotations for select to app_user using (user_id = app_user_id());
create policy exam_annotations_write on exam_annotations for insert to app_user
  with check (user_id = app_user_id() and app_exam_attempt_open(attempt_id));
create policy exam_annotations_update on exam_annotations for update to app_user
  using (user_id = app_user_id() and app_exam_attempt_open(attempt_id))
  with check (user_id = app_user_id() and app_exam_attempt_open(attempt_id));

-- events: append-only for the student
grant select, insert on exam_events to app_user;
create policy exam_events_read on exam_events for select to app_user
  using (exists (select 1 from exam_attempts a where a.id = attempt_id));
create policy exam_events_insert on exam_events for insert to app_user
  with check (app_exam_attempt_open(attempt_id)
              and (run_id is null or exists (select 1 from exam_module_runs r
                                             where r.id = run_id and r.attempt_id = exam_events.attempt_id)));

-- the student's own grading after the attempt is finished (data export); nothing while it is in progress
create function app_exam_finished_credits(p_attempt bigint)
returns table (item_id bigint, credit numeric, is_correct boolean)
language sql stable security definer set search_path = public, pg_temp as $$
  select x.item_id, x.credit, x.is_correct from exam_responses x join exam_attempts a on a.id = x.attempt_id
  where a.id = p_attempt and a.user_id = app_user_id() and a.status <> 'in_progress'
$$;
revoke all on function app_exam_finished_credits(bigint) from public;
grant execute on function app_exam_finished_credits(bigint) to app_user;

-- exam_jobs: no app_user policy = server only.

-- ---------------------------------------------------------------------------------------------------------------
-- 9. Seed rows: the two exams, not live (per-exam rollout flips is_live). Scale tables (IELTS L/R band tables,
--    SAT section curves) arrive with their slices; until a table exists a section shows raw/max only.
-- ---------------------------------------------------------------------------------------------------------------

insert into exams (code, name, scoring_kind, tools, position) values
  ('sat', 'Digital SAT practice', 'scaled_1600', '{"highlight":true,"calculator":"scientific","eliminator":true}', 1),
  ('ielts_academic', 'IELTS Academic practice', 'band', '{"highlight":true,"calculator":"none","eliminator":false}', 2)
on conflict (code) do nothing;
