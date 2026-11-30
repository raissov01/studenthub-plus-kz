# SIVA learning and AI journey audit

**Review date:** 2026-11-30. **Evidence:** Public production, separate Playwright Chromium context, iPhone 13 emulation at 390 × 664 px, Russian browser locale with the app's default Kazakh language. Screenshots and captured page text are in `/home/midoriya/.cache/siva-site-ux-audit-2026-11-30/`. Public `GET /api/config` and `GET /api/me` observed. No account sign-in, message submission, upload, quiz creation, or other write action was performed. Source line references describe this checkout, commit `43c494e9`, which contains in-flight local quiz UI edits. Quiz/game mobile-stage details are omitted because a separate workstream is changing them. Production and checkout can differ.

## Verified high-impact findings

### P2 — Quiz catalogue can show stale cards or “no quizzes” beside a request error

- **Where:** `/quiz` discovery, search, personal quizzes, or history request errors. `frontend/src/components/quiz/catalog.tsx:22-50,57-59,84-108,211-222`.
- **Evidence:** The fetch rejection sets `error` and clears `busy`, but leaves the last `quizzes` (or `history`) state intact. After a failed discovery search, the panel renders the error above the old quiz cards. If no cards were previously loaded, it renders both the error and “Квизы не найдены. Создайте новый.” The search handler clears the error only when another submission begins. A student cannot tell whether results describe the current query or the empty state means the catalogue is genuinely empty.
- **Fix:** On each request, keep cached results explicitly identified as previous results or clear them, and render an error-specific retry state in place of the empty-catalogue copy. Preserve the query so retry is one action.
- **Boundary:** Directly verified in the local checkout's complete render and fetch branches. A catalogue fetch failure was not induced on production.

### P2 — Chat failures are visible but have no assistive announcement semantics

- **Where:** `/chat`, request failure and pending states. `frontend/src/components/views/ai.tsx:27-61,126-143`.
- **Evidence:** The chat screen and composer were verified in production. Source handles network, HTTP, and 503 errors and sets `chatErr`, but renders it as an ordinary `<div className="msg err">`; the pending dots also have no status role or live region. Screen-reader users who submit a message may not be notified that the response failed or is still processing. No failing POST was triggered in production.
- **Fix:** Announce a concise pending state and the resulting error through a restrained `role="status"` / `role="alert"` element, and preserve focus in the composer.
- **Boundary:** This is source-verified accessibility behavior, not an observed production failure.

### P2 — AI study-by-file requires account sign-in, discovered after choosing the tool

- **Where:** `/notes?files=1` and the “Файлдан оқу” sheet. `frontend/src/components/views/notes.tsx:45-54,62-67`; `frontend/src/components/views/study-files.tsx:28-46`.
- **Evidence:** Production route opened the sheet and showed “Файлдан карточка, конспект және тест жасау үшін кіріңіз” with Telegram sign-in. Thus the journey is discoverable to a guest but cannot reach the file picker or inspect its limits, language and output options before sign-in. Its implementation supports up to five 10 MB PDF/PPTX/DOCX/TXT/image files and generates selectable cards, a summary and quiz (`study-files.tsx:48-52,88-129`).
- **Fix:** Put the sign-in requirement and the fact that uploaded files are processed for generation on the entry tile, before opening the gated sheet. Preserve the upload picker behind sign-in.
- **Boundary:** Production gate and copy were directly verified. No authentication or upload was attempted. Whether the current position is deliberate is a product choice, so this is a discovery/expectation issue rather than a failed authenticated task.

## Journey coverage

| Journey / route | Evidence | Result and limits |
|---|---|---|
| Study hub `/learn` | Production mobile screenshot and DOM capture | **Verified.** Schedule, grades, tools, subjects, calendar, group, roadmap; shortcut chips for notes/cards/review/file study/quizzes and a chat entry. No horizontal overflow at 390 px. |
| Notes and study tools `/tools`, `/notes` | Production guest screenshot and text | **Verified.** Offline notes and empty-state creation are exposed. File study routes to account gate. No generated content or local note was created. |
| AI landing `/ai` | Production mobile screenshot and DOM capture | **Verified.** Chat CTA, four prompt chips, quiz, file study, resume, interview, exam-prep and job-match links. No horizontal overflow at 390 px. |
| AI chat `/chat` | Production mobile guest screenshot and DOM capture | **Partially verified.** Greeting and text composer rendered. No message was submitted; network response and reply were not verified. |
| Quiz discovery `/quiz` | Production mobile screenshot and DOM capture | **Verified.** Empty catalogue, create, join, ready-test and text-to-quiz entry points. Production `GET /api/quiz/quizzes` returned 200. |
| Quiz creation `/quiz/new` | Production mobile screenshot and DOM capture | **Verified gate.** Guest sees “account needed” and a sign-in CTA before the editor. Import/editor and save flow not exercised. |
| Quiz code join `/quiz/join` | Production mobile screenshot and DOM capture | **Verified form only.** Six-digit code and nickname are requested. No live game was joined. |
| Book reader `/read/[id]` | Route and PDF endpoint checked on production; controls source-only | **Partially runtime-verified.** Reader module is dynamically loaded on route (`frontend/src/components/Screen.tsx:60-61`) and both `reader` and `notebook` are enabled in the freshly rechecked production config. A public fixture is known: `/read/374` resolves to the library PDF `IELTS-Trainer` (`frontend/src/lib/data/files-swr.ts:334`, `frontend/src/features/reader/books.ts:1-3`). Production returned HTTP 200 for `/read/374` and HTTP 206 `application/pdf` for a 16-byte range request to the PDF. The rendered reading controls, text mode and note-taking task were not walked. |
| SAT/IELTS mock exam `/sim` | Source and production config | **Unavailable in production.** `examsim` is false; nav entry is feature-gated (`frontend/src/lib/nav.ts:127`). |
| Notebook uploads / “Мои PDF” | Source and production config | **Flag is on; task unverified.** Production `/api/config` now confirms `notebook:true`. The owner upload UI supports PDF/TXT/MD, private files, indexing statuses and “ask” entry (`frontend/src/features/notebook/Uploads.tsx:14-22,30-39,41-79`). A load failure is silently converted to an empty list at line 21 and mapped to no rows without an error/retry state. This can make saved uploads appear absent during an outage. |
| Exam preparation `/exam` | Production AI landing showed the tool; source only for its detail flow | **Entry verified, task unverified.** This is a preparation-plan tool in AI (`frontend/src/components/views/ai.tsx:69-76`), distinct from the disabled SAT/IELTS simulator. No plan was generated. |
| Personal quiz history `/quiz?tab=history` | Source | **Guest sees an account gate.** The entire non-discover tab body is wrapped in `AccountGate` (`frontend/src/components/quiz/catalog.tsx:229-230`). The local history API-error empty state is documented above. |

### P2 — Notebook upload-list failure is represented as an empty list

- **Where:** Reader’s “Мои PDF” notebook uploads. `frontend/src/features/notebook/Uploads.tsx:14-28,66-80`.
- **Evidence:** Production config confirms `notebook:true`; the library reader route and public IELTS-Trainer fixture are reachable as above. In the source, a failed `uploads()` request is caught and converted to `{items:[], ...}`. The UI renders only `data.items.map(...)`, with no error message or retry control for this fetch. On a transient API or network failure, existing personal PDFs disappear from this panel and look like no uploads exist.
- **Fix:** Keep request failure separate from an empty successful response and expose a retry action while retaining cached rows when possible.
- **Boundary:** Source verified; authenticated upload-list request was not made in the production walkthrough.

## Quiz sharing and ready-import states

- Ready-import links `/quiz/new?ready=1` use the same account gate as all quiz creation (`frontend/src/app/quiz/new/page.tsx:3-9`). Production showed the guest gate before the file chooser. On an authenticated path, the importer describes DOCX, selectable-text PDF and XLSX with a 4 MB limit, offers an Excel template, lets the student inspect/edit answers, select a subset/range, and disables adding questions that still need review (`frontend/src/components/quiz/ready-import.tsx:47-52,67-102`). Import/preview itself was not exercised.
- Quiz detail provides practice and game-mode links and supports sharing according to visibility. Private quizzes show instructions to change access before sharing, while public/unlisted quizzes expose link, QR and Telegram sharing (`frontend/src/components/quiz/catalog.tsx:235-290,321-355`). Guest practice is supported by the result path, which explicitly says guest results are not saved and errors can be retried (`frontend/src/components/quiz/play.tsx:120-130`). A specific public quiz fixture was not discoverable in the production catalogue during this walk, so no shared quiz was played.
- Range practice generates URLs with `from` and `limit`, optionally carrying the unlisted share code (`frontend/src/components/quiz/split-links.tsx:15-48`). Invalid ranges are rejected on load with an actionable error directing students back to the quiz page (`frontend/src/components/quiz/play.tsx:42-53`). These are source-verified task paths, not production-completed tasks.

## Good existing task support

- Study-by-file form labels its subject, files, output types, language and quantity; rejects unsupported type/count/size and offers per-output retry messaging. It warns offline use is unavailable and reports long-input truncation. `frontend/src/components/views/study-files.tsx:48-67,88-134`.
- Quiz creation and answer-review paths include explicit load/save errors, loading status, and import validation for missing answers. `frontend/src/components/quiz/common.tsx:57-87`; `frontend/src/components/quiz/ready-import.tsx:84-102`.
- Play results return keyboard focus to the result heading and offer targeted retry of wrong answers. `frontend/src/components/quiz/play.tsx:58-85,88-106`.
- Learning hub organizes common academic tasks ahead of less-used routes, and the captured phone screen fit the viewport without horizontal scrolling.

## Prioritized follow-up

1. Separate quiz API error states from zero-result copy and old results.
2. Separate notebook upload-list failures from a confirmed empty library, with a retry path.
3. Add accessible pending/error announcements to AI chat.
4. Clarify the file-study sign-in prerequisite before the guest enters the sheet.
5. Complete a signed-in production walkthrough for reader controls, notebook indexing, generated-study save, exam plan and ready import; these task completions remain unverified.
