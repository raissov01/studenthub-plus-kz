# Backend audit: learning, quizzes, exams, reader, and AI

Audit date: 2026-11-30. Scope: backend routes and associated study flows in the current checkout. Static code and repository review plus the parent audit's read-only public configuration verification. The verified public config reports `quiz`, `studyai`, `quizhw`, `reader`, and `notebook` ON, and `examsim` plus its extensions OFF. AI provider health, actual indexed-content freshness, and internal runtime health were not checked.

## Route and module inventory

| Area | Backend entry points | Data and behavior | Evidence status |
| --- | --- | --- | --- |
| Quiz authoring and practice | `/api/quiz/quizzes`, `/mine`, `/quizzes/{id}`, `/play`, `/attempts`, `/s/{code}`, `/guest/{code}`, import and media endpoints | Owner-created quizzes, attempt scoring/history, share and capability-link play, cloning, XLSX/ready imports, media | Routes at `backend/internal/quiz/quiz.go:57-100`; implementation/tests present. Public config says quiz ON. |
| Live quiz | `/api/quiz/live/*`, `/api/quiz/live/ws` | Host session lifecycle, join, websocket play, host token and history | Routes at `backend/internal/quiz/quiz.go:101-110`; implementation and websocket tests present (`backend/internal/quiz/live_test.go`). Proxy/socket behavior not checked. |
| AI quiz and study generation | `/api/quiz/generate/{usage,from-text,from-files,cards-from-files,study-from-files}`, attempt explain | Generate questions/cards/study output from supplied material and explain eligible wrong answers, subject to `studyai` | Routes at `backend/internal/quiz/quiz.go:94-100`; upload/generation tests in `backend/internal/quiz/study_test.go`. Config says studyai ON. Provider availability and answer quality not verified. |
| Homework quizzes | Additional routes wired through `homeworkRoutes` | Quiz assignment to study groups, participant attempts/results | `backend/internal/quiz/quiz.go:111`; implementation in `homework.go`, tests in `homework_test.go`. Config says quizhw ON. |
| Exam simulator | `/api/exam/*`, `/api/admin/exam/*`, `/api/cron/exam` | Published form catalog; timed attempts, run start/sync/submit, results and review; admin import, key-check, validation, publish/archive/errata | Route map at `backend/internal/exam/routes.go:57-98`; public config says examsim OFF. Its end-to-end test failures do not establish a live student impact under that flag. |
| Exam scoring extensions | AI writing/speaking scoring and speaking recordings are separate flags | Extensions are documented as off by default and not wired | `backend/internal/exam/routes.go:33-38`, `docs/exam-sim.md:41-44`. |
| In-app reader | `/api/reader/books`, `/api/reader/books/{file}`, annotation sync/delete and progress | Student-specific offline annotation synchronization and reading position | `backend/internal/reader/reader.go:87-94`; tests cover user separation, stale revisions, concurrent writes, limits and invalid ids (`reader_test.go`). Config says reader ON. |
| Book Q&A and study outputs | `/api/notebook/*`, including `POST /api/notebook/study` | Indexed library book or own-upload text, book-grounded answers and study outputs | `backend/internal/notebook/notebook.go:135-145,409-456`; tests in `notebook_test.go`. Config says notebook ON. |
| Device-local flashcards and spaced repetition | Frontend study database and review screen, no backend persistence route identified | FSRS review state and scheduling are stored locally on device | `frontend/src/components/views/review.tsx:1-3`, `frontend/src/lib/studydb.ts`, `frontend/src/lib/srs.ts`. Cross-device sync was not found in this slice. |

Repository defaults differ from the verified public configuration: `studyai`, `reader`, and `quizhw` default on, while `quiz`, `examsim`, and `notebook` default off. Runtime overrides are supported by `backend/internal/features/features.go:20-30`.

## Verified finding

### P2 — Notebook does not detect updates to an indexed library PDF

`libraryFile` caches the mapping from numeric book id to filename and returns only a path and name, with no file fingerprint or modification time (`backend/internal/notebook/ingest.go:83-113`). A `ready` book is treated as current indefinitely by `ensureIndexed` (`backend/internal/notebook/notebook.go:241-259`). When indexing does run, it reads all existing `notebook_pages` rows by book id into the page cache and reuses them (`backend/internal/notebook/ingest.go:654-669`). The index is marked ready after chunk generation (`:891-892`). This path has no source digest, mtime comparison, or library-refresh invalidation.

Reproduction condition: index `N_Title.pdf`, replace its contents while retaining the same numeric id and filename, then ask about material that exists only in the replacement. Lookup finds the old `ready` row and skips ingest, so retrieval still uses old page text and vectors. This affects notebook Q&A and page-range study generation after an in-place library refresh. No production replacement or query was performed.

Recommended correction: persist and compare a library source fingerprint before serving a `ready` index. If it changes, invalidate cached pages/chunks and re-index. Add a regression test that indexes fixture content A, replaces the file at the same id/name with content B, and asserts the subsequent status/ask flow exposes B and no longer retrieves A-only text.

## Exam E2E verification status

The audit context reports the exam E2E shard failed with `form_exists` and a missing review heading. Core frontend, Go and transport jobs were reported successful, while general E2E shards and exam remain failing. The current fixture helper imports and expects HTTP 201 before mutating that form to approved/published/live (`frontend/e2e/exam/exam.spec.ts:32-40`). The review screen defines the heading “Жауаптарды талдау” / “Разбор ответов” (`frontend/src/components/sim/review.tsx:60-64`). The checkout contains no CI trace artifact, and this audit did not rerun the job, so neither failure cause is confirmed. Public config reports examsim OFF. Keep this as an unresolved CI gap, not a demonstrated production failure.

## Test evidence and limits

- Reader tests cover ownership, sync revision ordering, tombstones, concurrent sync, body/quantity limits, rate limits, and consent in `backend/internal/reader/reader_test.go`. Inspected, not run.
- AI study tests cover uploads, formats, limits, language, output selection, quiz draft creation, and disabled-feature behavior in `backend/internal/quiz/study_test.go`. Inspected, not run.
- Notebook tests cover book-grounded answer/study behavior and invalid inputs in `backend/internal/notebook/notebook_test.go`. They do not exercise replacing a source PDF after its index is ready. Inspected, not run.
- Exam runner/importer tests exist under `backend/internal/exam/*_test.go`; E2E failure labels came from audit context. Not rerun.
- No student records or AI provider were queried. Production notebook index freshness, scheduled operations, and internal health remain unverified.
