# Independent review of PWA updates during quizzes

The review started at `eafad3e6` against baseline `33a58610`. It covers practice, solo and guest games, live player and host rooms, and the results that those screens hold in memory. The follow-up adds assigned homework to the same protection. The release criterion is to preserve the current document while any of those states are open, then let the automatic update continue after exit and ordinary editing.

**Approve `bead768b` for the reviewed quiz flows.** The follow-up resolves the lifecycle findings. The implementation owner verified the production build, typecheck, scoped lint, 15 focused Node tests and six `ru-390` Chromium cases. The implementation and browser assertions ran at `619b9cef`. The final commit records those results.

## Quiz and editor coverage

- Practice acquires the deferral when question data arrives and keeps it through submission, result review and retry. Solo and guest games acquire it at Start and keep it through feedback, result review and in-place replay. [Practice](../../frontend/src/components/quiz/play.tsx#L38) · [Solo and guest games](../../frontend/src/components/quiz/game.tsx#L29)
- Both live roles share `LiveBoard`, which acquires one deferral for the room. Switching between lobby, question, reveal and final rankings keeps the deferral. Leaving the board or returning to the host setup releases it. [Live room](../../frontend/src/components/quiz/live.tsx#L149)
- Assigned homework holds the deferral from Start through play and the in-memory result. An in-place retry moves directly from the result to play under the same deferral. [Assigned homework](../../frontend/src/components/quiz/homework.tsx#L136)
- Both the activation request and the reload pass through the same deferral and editing checks. A hidden tab still holds an active quiz. A visible focused field waits for focus to leave before a pending request or reload. A newly mounted quiz can also defer a reload after the current tab has sent its activation request. [Update gate](../../frontend/src/lib/pwa.ts#L86)

## Recovery findings at `eafad3e6`

Three local `EventTarget` probes reproduced gaps in the missed-event paths. Standard install events and cross-tab activation observed during an open quiz were covered separately.

1. A worker missed by `updatefound` could still be installing at quiz exit. The release check read only `registration.waiting`, so the later `installed` state went unobserved and no activation request was sent.
2. A waiting worker discovered on release had no state listener. If it became redundant and the replacement install event was also missed, the old local reference masked the currently waiting worker on the next release.
3. A controller replacement without a tracked waiting worker could arrive between the last deferral cleanup and the scheduled resume. At that moment the deferral count was already zero and the new active worker was no longer waiting, so neither code path arranged a reload.

The follow-up reconciles both `registration.installing` and `registration.waiting` at release, during worker state changes and during regular update checks. It keeps the last deferral in effect through the scheduled resume and remembers the identity of a waiting worker as another tab activates it. The latter lets a normal editor finish before reloading even when the registration has already cleared its waiting slot. Independent probes passed the three reproductions, ordinary editor blur after cross-tab activation, normal waiting-update recovery on visibility, and coalescing of requests and reloads. All eight tests in the updated PWA unit file passed. [Lifecycle changes](../../frontend/src/lib/pwa.ts#L37) · [Unit coverage](../../frontend/src/lib/pwa.test.ts#L128)

## Verification limits

The browser suite uses a real service worker and synthetic quiz responses and WebSocket messages. Practice, homework, solo game, guest game and live host cases observed the native activation request after navigation. The live player case observed activation from another tab, the selected answer arriving over the simulated socket, and a document reload after exit. The navigation timing type confirms the reload. Native same-tab activation completion was intermittent in earlier diagnostics, including a repeated request from the page. [Owner verification](NIGHT_PWA_QUIZ_FIX_2026-12-01.md#regression-checks) · [Browser assertions](../../frontend/e2e/quiz-pwa.spec.ts)

Independent checks used the focused PWA unit file, local lifecycle probes and `git diff --check`. The worker file is byte-identical to baseline. A newly opened document registers the new build URL when the worker script bytes are unchanged. An older tab gains the deferral when it loads the fixed client. Worker cache replacement is shared across tabs. Reopened saved practice results can be retrieved by attempt ID. [Registration](../../frontend/src/lib/pwa.ts#L122) · [Worker activation](../../frontend/public/sw.js#L62) · [Saved result load](../../frontend/src/components/quiz/play.tsx#L41)
