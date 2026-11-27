# Exam simulators (FEATURE_EXAMSIM)

Timed practice mocks of **Digital SAT** and **IELTS Academic**, built from a content bank that admins import as
`exam-bundle/1` JSON and publish only after a human key check. Code: `backend/internal/exam`, migration
`backend/migrations/20261128000100_exam_sim.sql`. Design (stack, schema, routes, slices):
`~/replica-studenthub/sim/{architecture,schema,api,build-order}.md`. **The Go code wins** where this page and the
design differ.

Status: slices 0 and 1 of the backend, the **shared engine** for linear, module-based forms (one timed module per
section). The frontend runner, SAT adaptivity, IELTS audio/writing/speaking and the scale tables come in later
slices. NUET is out of scope (owner decision, 2026-11-21).

## API changes after review

Schema: `20261128000100_exam_sim.sql` was edited in place during the review and renumbered after the platform migrations up to 20261127000100 (it was never applied anywhere). **From now on every schema change needs a new migration file.**

Changes after the first review of the engine (frontend: `agent-examsim-fe` should follow these):

| what | before | now |
| --- | --- | --- |
| sync `ops[].elapsed_ms` | optional | **required, > 0**: ms since `run.started_at` measured on the server-offset clock (`Date.now() + offset − started_at`), not `performance.now()` of the tab, so it keeps growing across a reload or a takeover. It must not decrease with `seq` within a run. Missing, 0 or negative → `rejected {code:"bad_elapsed"}`; lower than the newest applied op of the run by more than 2 s (`ElapsedSlackMS`, jitter) → `bad_elapsed` too |
| sync replay / reordering | `seq ≤ last_seq` skipped silently | idempotency is per item and field (answer / mark / eliminate / time). A reordered op (seq 3 after 5, another item or another field) is applied. An op not newer than the last one on the same field → `rejected {code:"stale"}` (the client deletes it like an applied one). Events: `seq ≤ last_seq` → `stale` |
| sync after the deadline | accepted up to `writable_until` if `elapsed_ms ≤ duration + 2 s` | in addition it must have been made **after the flush floor** (`elapsed_ms ≥ last_contact − started_at − 5 s`). A partial batch (fewer than `MaxOps` ops and no `more`) closes the flush: floor = now. A full batch or **`more: true`** moves the floor only to the newest op of that batch, so the rest of the same reconnect still lands. Accepted late ops log `late_sync_accepted` |
| sync batch size | ≤ 100 ops | **≤ 500 ops** (`MaxOps`), body ≤ 900 KB; new request field `more` (bool). A larger body → `413 {code:"body_too_large"}`: split it and send the rest with `more: true`. An empty or events-only batch is an ordinary contact (floor = now) even with `more` |
| client protocol | — | **one sync at a time** per attempt (the next only after the previous response); coalesce `time` ops per item (one op with the summed ms) and `answer` ops per item (keep only the latest; an offline IELTS essay autosave is ~15 KB per op) before sending; cut batches by bytes (≤ ~800 KB) as well as by op count. Two syncs in flight are serialised by the server; a later partial batch processed first closes the flush and the earlier batch's late ops come back as `deadline_passed` (reported, never silent) |
| elapsed jitter | — | an op may be up to 2 s (`ElapsedSlackMS`) older than the newest applied one of its run; beyond that → `bad_elapsed` |
| retry of an applied op | after the deadline answered `deadline_passed` | always `stale` (the per-field seq is checked before any clock check) |
| `GET …/result` | — | `attempt.late_sync_accepted`: number of ops accepted after a deadline (additive field) |
| runner rate limit | `auth.Write` (30/min per IP and per user) | start / sync / submit: per user only, `EXAM_SYNC_PER_MIN` (120/min); 429 `rate_limited` with `Retry-After` |
| `POST /api/admin/exam/items/{id}/key-check` | body optional `{note}` | body **required** `{updated_at, note?}`: the item's `updated_at` as shown; changed meanwhile → `409 version_conflict` |
| bundle `key` | unknown fields ignored | strict: an unknown key field → `bad_key_shape` |
| passages / templates | stored as given | sanitised at import (allow-list `p h3 em strong ul ol li table thead tbody tr td th sup sub br img[data-asset]`, td/th colspan/rowspan); `p, h3, li, td, th` of passages get `data-p="1…"` |
| review / review item | every item of the plan | only items of modules whose run started (an abandoned attempt never opens the rest) |
| events | `seq ≤ last_seq` skipped | out-of-order events (`seq ≤ last_seq`) are dropped as `stale`; they are telemetry only, nothing is scored from them |
| `GET /api/cron/exam` | `expired` = attempts | `expired` = runs; new `errors` (attempts that failed; the sweep goes on) |

## Switches

| env | default | what |
| --- | --- | --- |
| `FEATURE_EXAMSIM` | off | everything below; off → every route answers 404 like an unknown one |
| `FEATURE_EXAMSIM_AI` | off | Writing/Speaking AI scoring (slice 3, not wired yet) |
| `FEATURE_EXAMSIM_SPEAKING` | off | Speaking recordings (slice 4, not wired yet) |
| `exams.is_live` | false | per-exam rollout inside the flag: `PATCH /api/admin/exams/{code}` `{is_live}` |
| `EXAM_ATTEMPTS_PER_DAY` | 10 | attempt starts per student per 24 h |
| `EXAM_SYNC_PER_MIN` | 120 | start + sync + submit calls per student per minute (no per-IP bucket: a class behind one NAT) |
| `CRON_SECRET` | | Bearer for `GET /api/cron/exam` |
| `DESMOS_API_KEY` | | later (SAT slice): the owner holds a Desmos licence; dev uses the demo key until the prod key exists |

## Engine rules (what the tests pin down)

- **Time authority is the server.** `POST /api/exam/runs/{runId}/start` serves the module content and starts the
  clock in the same call: `deadline_at = started_at + duration_sec`, `writable_until = deadline_at + grace`
  (`form.config.offline_grace_sec`, default **900 s**). A second start returns the same deadline. A run cannot
  start while an earlier one is pending/active (`409 run_locked`) or during a break (`409 break_running`).
- **Offline grace.** Ops queued offline are accepted until `writable_until` if their own clock says they were made
  in time (`0 < elapsed_ms ≤ duration_ms + 2000`) and, once the deadline has passed, after the run's flush floor
  (`exam_module_runs.last_contact_at`: set at start; a partial sync batch sets it to now, a full or `more: true`
  batch to `started_at + max elapsed_ms` of that batch): an op older than that would have been flushed already. Otherwise `deadline_passed` + a `late_sync_rejected` event; an accepted late op logs
  `late_sync_accepted` and is counted on the result. After `writable_until` → `offline_grace_over`. The database
  enforces the clock too: RLS `app_exam_run_writable` makes a late `app_user` UPDATE affect 0 rows.
- **Auto-submit.** Every attempt-scoped request first runs `expireDue` (active runs past `writable_until` →
  `expired`, graded, `time_up` event); when nothing is left to sit the attempt is finalised. `GET /api/cron/exam`
  does the same for attempts nobody opens, runs jobs (`rescore_item`, `finalize_attempt`) and closes attempts idle
  for 7 days as `abandoned` (partial score kept).
- **Sync** (`POST /api/exam/attempts/{id}/sync`, ≤ 500 ops, `more` flag): applied in `seq` order; idempotency is per item and
  field (`value_seq`, `mark_seq`, `elim_seq`, `time_seq` on `exam_responses`), so a replay or an older op on the
  same field is `rejected {code:"stale"}` and a reordered op on another field still lands. Each refused op is
  reported as `{seq, code}` and the batch continues. `attempts.last_seq` serves the submit flush check and event
  replays. Op types now: `answer`, `mark`, `eliminate`, `time`, `event` (`ann_*` → slice 2, `audio_*` → slice 3).
  Response writes run as `app_user` under RLS, one savepoint per op.
- **Single tab.** Every write carries `X-Exam-Session: <uuid>`; a different one → `409 session_taken`;
  `POST …/takeover {session_id}` moves the writer (logged event), the old tab then gets 409s.
- **Resume.** `GET /api/exam/attempts/{id}` returns plan, run states and deadlines, the active run's content,
  responses (value, marked, eliminated), settings, `last_seq`, `session_ok` and `server_now`.
- **Submit** checks the flush (`last_seq` sent by the client ≤ server `last_seq`, else `409 sync_pending`), grades
  the run and returns `next` (`module` / `section_intro` / `break` / `finished`). Idempotent. Correctness stays
  server-side until the attempt is finished.
- **No key leakage.** Students never read `exam_item_keys` (RLS: admins only); items/stimuli/groups are readable
  only for a module whose run has started; player JSON goes through the `ItemView`/`ItemData` allow-lists. The
  grading columns are column-granted away from `app_user` (`exam_responses.credit/is_correct/graded_at`,
  `exam_module_runs.raw_correct`); the data export gets credit through `app_exam_finished_credits()`, which returns
  rows only for the owner's finished attempts. Review shows only modules that were started.
  `result`, `review` and `review/items/{id}` answer `403 not_finished` while the attempt is in progress.
- **Scoring.** Per section: raw over every run of the plan (skipped = 0), raw_max, domain breakdown, and `scaled`
  from `exam_scale_tables` (`exam`, `section_kind`, route `-`, `attempts.scale_version`) when a row exists.
  Overall: SAT = sum of the section scores once both are scaled; IELTS overall band → slice 3. No scale rows are
  seeded yet (SAT curves: slice 2, IELTS L/R tables: slice 3); until then results show raw/max. Every score row
  is labelled an estimate (`disclaimer: "estimate_unofficial"`).

## Residual risks and rendering rules

- A client that stops syncing **before** the deadline (never makes contact again) can still use the full offline
  grace for answers whose own clock stays within the duration. That is soft trust (practice, not proctoring); every
  such answer is logged as `late_sync_accepted` and counted on the result (`attempt.late_sync_accepted`).
- `more: true` cannot widen the offline allowance: it only keeps the floor at the newest op already delivered, every
  op still needs `elapsed_ms ≤ duration + 2 s`, and nothing is accepted after `writable_until`. A client that claims
  `more` and sends nothing gets the floor moved to now.
- Out-of-order events are dropped as `stale`; events are telemetry only.
- Only `stimuli.body_html` and `groups.template_html` are HTML (sanitised at import). **`stem`, `instructions` and
  option `text` are plain text with `$LaTeX$`/restricted Markdown: the frontend must render them as text (KaTeX for
  math), never through `dangerouslySetInnerHTML`.**

## Content import and the key-check gate

1. Build a bundle (JSON, `exam-bundle/1`, format = `backend/internal/exam/bundle.go`): form (slug, title, kind,
   source `siva_original|licensed|mynew_port`, **`rights_note` required for every form**), sections → modules →
   groups → items with `key`, `explanation {en,kk,ru}`, `domain`, `difficulty`, `source_ref`, optional
   `qa_flags` + `qa_reasons {flag: reason}`.
2. `POST /api/admin/exam/imports` (JSON body or multipart `file`, ≤ 64 MB): strict decode (unknown fields fail),
   the whole bundle is validated first (`422 bad_bundle {errors:[{path, code}]}`), then one transaction creates a
   **draft** form. Items start `draft`, or `flagged` with an `exam_item_reviews` row holding the reasons.
   `key_checked` in a bundle is ignored: nothing imported counts as checked. Assets (audio, figures) need the zip
   path of slice 3 and are refused for now (`assets_unsupported`); so are adaptive sections (`adaptive_unsupported`,
   slice 2).
3. Key-check queue: `GET /api/admin/exam/forms/{id}/items?status=&flag=`; fix with `PATCH /api/admin/exam/items/{id}`
   (optimistic `updated_at`; a changed stem/data/key goes back to draft); `POST …/key-check {updated_at}` (approved,
   flags cleared, audited; a stale `updated_at` → `409 version_conflict`); `POST …/flag {flag, on}`.
4. `POST /api/admin/exam/forms/{id}/validate` (dry run: question counts vs spec, untimed modules, unapproved items),
   then `POST …/publish`. **The database refuses to publish while any item is not approved** (trigger
   `exam_publish_guard`, `409 form_unreviewed`). Published content is frozen (`409 form_frozen`); a wrong key
   after publish goes through `POST /api/admin/exam/items/{id}/errata`, which re-grades past attempts via the cron.

Content rules: no official test content in fixtures or seeds. Licensed books need a `rights_note` that names the
licence. The June-2024 SAT screenshots may be imported later **without keys** (owner decision); the importer
currently has no rule against them.

## Content from books (`tools/exam-keys/exam_keys.py`)

The licensed IELTS / SAT books (`~/my-new_project/backend/telegram-media/`, and `/opt/studenthub/files/swr` on the
server) are scans, often without a text layer. `tools/exam-keys/exam_keys.py` turns one book into bundles:

1. `pages BOOK.pdf --book <id>` — page PNGs (150 dpi, grey) and the text layer, with PyMuPDF. Free.
2. `extract --book <id>` — one OpenAI vision call per page (`EXAM_KEYS_MODEL`, default `gpt-5.4-mini`, strict JSON
   schema): page kind, test/section, passages as HTML, question groups (type, instructions, items, options) and the
   answer-key lines printed in the book. Cached per page; a rerun asks only for missing pages.
3. `solve --book <id> --exam sat` — for questions without a printed key the model (`EXAM_KEYS_SOLVE_MODEL`, default
   `gpt-5.4`) answers with the page images. These keys are `source: model` and **unverified**.
4. `assemble --book <id> --exam … --title … --rights …` — `bundles/<slug>-t<N>-<section>.json` (exam-bundle/1, one
   `section` form per test and section), `keys.csv` (every key with `source` official | model) and `report.md`.
5. `cost --book <id>` — tokens per stage (`EXAM_KEYS_PRICE=in,out` in USD per 1M adds money).
6. `cd backend && go run ./cmd/exam-bundle-check <bundles>` — the importer's own validation, offline.

Key sources in a bundle: an official key gets `source_ref "p.<page> · key: official p.<key page>"`; a model key gets
`qa_flags ["other"]` with `qa_reasons.other = "key_source: model (unverified, …)"` and `source_ref "… · key: model"`,
so it imports as `flagged` and the publish guard keeps it out until a person checks it. Noisy scans add `ocr_noise`,
figures that text cannot carry add `needs_figure`.

**The output is the books' content and the repository is public**: the work directory is
`~/siva-exam-content/<book>/` (`EXAM_KEYS_HOME`), never inside the repo. Bundles go to the server only through
`POST /api/admin/exam/imports`. The API key comes from `OPENAI_API_KEY` in the environment and is never written.

Scope now: IELTS Reading (Listening needs audio assets, Writing Task 1 needs figures: slice 3), SAT R&W and Math
(linear modules; adaptive routing is slice 2).

## Routes done (vs api.md)

Student: `catalog`, `forms/{id}`, `forms/{id}/attempts`, `attempts` (history), `attempts/{id}`, `takeover`,
`settings`, `abandon`, `runs/{id}/start`, `runs/{id}/content`, `sync`, `runs/{id}/submit`, `finish`, `result`,
`review`, `review/items/{id}`. Admin: `forms`, `imports` POST/GET, `forms/{id}`, `forms/{id}/items`, `items/{id}`
PATCH, `key-check`, `flag`, `validate`, `publish`, `archive`, `errata`, `PATCH /api/admin/exams/{code}`.
Cron: `GET /api/cron/exam`.

Later slices: `assets/*`, `sound-check`, `recordings`, `break/skip`, `feedback/{section}`, `teacher-review`,
`report.pdf`, `progress`, `ai-usage`, admin `assets`, `stimuli` PATCH, `ai-explain`, `new-version`, `scales`,
`reviews`, `attempts/{id}/scores/{section}`, `attempts/{id}/events`.

JSON field names follow `api.md` (snake_case); errors use the repo's `{"error":{"code","message"}}` shape, extra
fields (`attempt_id`, `errors`, `last_seq`) sit next to `error`.

## Operations (not applied — do this when the feature ships)

- **Proxy body limits.** Prod is behind Caddy (`/opt/caddy-sites/studenthub.caddy`, default `/api` body 1 MB).
  These paths need bigger limits:

  | path | limit |
  | --- | --- |
  | `POST /api/admin/exam/imports` | 64 MB |
  | `POST /api/admin/exam/assets` (slice 3) | 64 MB |
  | `POST /api/exam/attempts/*/recordings` (slice 4) | 9 MB |

  Caddy sketch: `@examimport path /api/admin/exam/imports /api/admin/exam/assets` +
  `request_body @examimport { max_size 64MB }`, and the same with `9MB` for
  `path_regexp ^/api/exam/attempts/[0-9]+/recordings$`. The sync route stays under 1 MB (512 KB cap in Go).
- **Cron.** Every 2 minutes: `curl -fsS -m 60 -H "Authorization: Bearer $CRON_SECRET" http://127.0.0.1:8110/api/cron/exam`
  (a `studenthub-exam.{service,timer}` pair like `studenthub-tasks`, `OnCalendar=*:0/2`, `Persistent=true`).
  Not added to `docker/systemd/` yet so nothing is installed before the flag is on.
- **Backups.** Exam audio/recordings (later slices) live under `$UPLOAD_DIR/exam*`, outside pg_dump.

## Tests

`cd backend && TEST_DATABASE_URL=postgres://postgres:dev@127.0.0.1:<port>/studenthub go test ./internal/exam/`
(fixture: an original SAT-style linear form, 2 modules × n MCQ, 90-second modules, explanations tagged `LEAK-…`
so the leak test can grep every content/state/submit response). Covered: bundle validation and strict parsing,
graders, start idempotency and `run_locked`, deadline/grace/late ops and the RLS clock, lazy expiry and cron
finalisation, sync replay/ordering/per-op rejection, flush check and idempotent submit, session takeover and
resume, key leakage before finish, RLS isolation between students and column grants, import/key-check/publish
gate/frozen content, scale lookup, review filters, errata rescore, flag off → 404.

Review probes (`review_fixes_test.go`): P1 late-sync cheat and `late_sync_accepted`, P2 per-user runner budget behind one
IP (+ origin, block), P3 per-field idempotency and `stale`, P4 hidden grading columns and export credit, P5 review of
unstarted modules; HTML sanitising, key-check version conflict, frozen guard on both form ids, job generation,
cron continuing past a failing attempt, event run ownership.
