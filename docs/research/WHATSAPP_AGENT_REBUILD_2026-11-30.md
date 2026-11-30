# SIVA WhatsApp agent rebuild

User-directed scope, 2026-11-30. Replace command-first interception of natural language with a context-aware agent that uses validated SIVA actions. No human operator. Preserve explicit commands, authorization, certificate confirmation, group quiet mode, and content moderation. Finish the mobile quiz playing surface as part of this work.

## Confirmed user outcomes

- Understand informal Kazakh/Russian, typos and short follow-ups in context.
- Preserve the original material, language, total question count and partition settings independently. “200 questions, split by 50” means 200 questions and four links; a later number must fill the slot actually being asked.
- Ask one precise clarification for ambiguity. Never substitute five/ten questions or an unrelated action.
- Separate public exam schedules and grading rules from authenticated personal records.
- Execute long work through a persistent queue, resume after restart, and deliver one verified result.
- Keep bounded retries and machine-readable failures; no fabricated completion or links.
- On mobile, normal quiz questions, choices and main actions fit the visible playing screen; long source content remains readable without shrinking text or hiding choices.

## Delivery state

- Released API/transport: 5f4bd6877ecd. Shared content moderation, strict TTS guard, addressed group photo OCR, public session clarification and general grade-formula routing verified against production.
- Corrected deliveries: original Word205, Russian20 and requested cyberbullying5 were created as persistent unlisted quizzes and sent to the intended chats. Physics200 from all23 supplied topics was generated with real provider in91 seconds, persistently saved and sent to Merey as four50-question game links. No contact identifiers or capability tokens are stored here.
- In progress: replace command-first private routing with a validated action planner/executor; encrypted persistent thread/task state; durable large-quiz jobs and stable anonymous result retrieval; mobile playing layout.

## Intended implementation boundaries

1. A private turn first applies hard input/auth/safety controls and pending irreversible confirmations. Exact commands remain deterministic shortcuts. Natural language goes to the agent with the server's own thread/task context.
2. Typed action arguments distinguish total count, part count, questions per part, source and language. The executor owns validation and authorization; the model never chooses a user ID, account credentials or an internal URL.
3. Thread checkpoints contain bounded encrypted conversation and task state, scoped by keyed chat hash. Personal-record output is represented by safe action summaries, not copied into a model's general history.
4. Long quiz jobs record an encrypted immutable request, lease/retry state and result. Final result and existing outbox delivery are committed atomically; stale leases can resume. No unbounded retries or background tasks surviving only in a goroutine.
5. Generated source questions use bounded concurrency, per-topic quotas, exact total validation, normalized answer schemas and duplicate rejection. Partition links refer to the same source order and nonoverlapping ranges.
6. Persistent anonymous quiz capabilities have a bounded retention period and expose no answer keys in the play payload. Expiry is communicated accurately.
7. The quiz stage uses the actual available viewport, compact progress/score/time, readable question/choices and a reachable action area. Power-ups/audio use progressive disclosure, not several extra screenfuls. Existing catalog/editor/import aesthetics remain inherited.

## Verification required before release

- Multi-turn transcript regressions: Russian language correction;200 total + partition clarification +50 per part; separate chats; typo/slang; count correction; cancellation; duplicate delivery; restart recovery.
- Privacy/confirmation boundaries: own records only, no unconfirmed certificate submission, no password intake, no passive group image processing, no unsafe TTS.
- Actual provider: structured action selection, original photo, large source coverage/count/language, no invented completion.
- Mobile/desktop browser evidence for solo, guest, practice and live-player question/feedback states; long five-option content and keyboard navigation; selected ranges preserved.
- Go/vet, changed frontend checks, scoped browser scenarios and production health. Whole-repository E2E failures remain reported separately: current CI core frontend, Go and WhatsApp checks pass; exam simulator and general E2E jobs are not all green.

## Implementation packet (active work)

- Entry: an agent-first private handler after hard safety checks, with deterministic exceptions only for linking/unlinking, exact commands and pending certificate confirmation. Existing group flow stays quiet/addressed.
- Planner: typed bounded JSON through the existing chat completion service, no new runtime or framework. Kinds: chat, quiz, grades, timetable, certificate, exam_schedule, exam_calc, voice, cancel/status. Max three safe independent actions; certificate submission never model-controlled. Structured counts distinguish total/parts/per-part. Model output is decoded strictly and validated before any action.
- Persistence: encrypted thread payload scoped by HMAC chat key; bounded history/task slots/expiry, sensitive record output replaced by safe action summaries. Durable jobs for large quizzes with bounded attempts, leases, encrypted source and per-batch checkpoints, existing outbox for single result delivery. Stable anonymous artifacts encrypted and retained24h.
- Reuse: server glue supplies quiz/artifact callbacks to avoid wabot↔quiz import cycles. Start the worker from server.StartBackground. Add migration/RLS server-only tables. Keep existing auth/consent/grades/cert APIs as executors.
- Quiz generation already changed locally: max300 source questions,4 global model slots, explicit8–9-question quotas over all23 physics topics, exact total/duplicate checks. Actual200 generation passed in91.3s. These two source files are currently uncommitted. Merey's200 was already saved and delivered as four50-question links; no resend unless correcting a real defect.
- Still required: useful tests for batch quotas/concurrency/retry (old mocked31-question test assumes call order and needs thread-safe input-based fixtures); full agent transcript fixture tests + actual-provider checks; UI fixed viewport stage for solo/guest/practice/live-player, readable long content, compact audio/powers, new mobile fit assertions; fresh Impeccable finish reviewer and documenter as skill mandates.

Current core CI: frontend tsc/eslint/unit/build, Go, transport all pass. Entire CI is red because general e2e shards and exam simulator fail; exam errors include form_exists and missing review heading. Do not claim full CI green or fix unrelated application/exam flows while shipping this bot change.

## Final local verification · 1 December

Implementation is locally complete, pending combined integration, fresh mobile finish disposition and production deployment. Handler coverage includes 34 original transcript/replay groups plus five final-edge groups (13 subcases): short keyed text imports, consent interruptions, new-file/forwarded confirmation, public exam clarification. The exact source language, total and partitions are independent task slots.

The durable worker now recovers an encrypted queue intent without another incoming message, including a process failure before the job insert. Its destination and original account binding are authenticated independently of guest scope. PostgreSQL tests cancelled the original HTTP database wait after the intent commit and verified a restarted poller created and delivered the quiz once. Quiz writes, account debit, completion and encrypted outbox are atomic. Later split chunks wait for earlier acknowledgment.

Root quiz release tests passed under race detection. Actual provider verification produced 40 unique independently reviewed physics questions across two batches in 27.71 seconds. The last full planner pass was 25/26; its status-action failure passed a focused live rerun after the prompt correction. Do not describe these as a single 26/26 run.

The final mobile code passed typecheck, scoped lint, five English dictionary checks and 12 Playwright tests. Short five-choice questions were measured at 360×640, 390×844 and 844×390; long text scrolls internally. A measured 1.19px landscape clip was fixed by reducing gaps while retaining 44px targets and readable type. Fresh captures include live exit and restored focus/inert/overflow; a final independent finish disposition is still being completed.

The Word parser recovered the latest reported bank as 200 questions / 1,000 choices. It preserves OMML relationships and leaves keys unknown. Five embedded Word image questions and three duplicate-choice questions remain explicit review items. No student’s file or identity is committed.
