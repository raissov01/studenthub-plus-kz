# PWA updates during quizzes

A pending app update could reload a practice or game while it held answers in memory. The editing guard checked focus on form fields, so moving to a question heading or the next button was enough to let the update proceed. [Frontend audit](site-audit-2026-11-30/childfrontend-render.md#1-preserve-in-progress-quiz-answers-across-a-worker-update)

During a practice or homework attempt, a started solo or guest game, or a live room with a player or host, the tab holds its activation request and automatic reload. The live room holds the deferral through the lobby, questions, reveal and final rankings. Result review also holds the deferral. Practice would restart on reload, a guest result and homework's per-question marks are kept on the current page, and a finished live room cannot restore its rankings through the join flow.

Leaving the protected screen releases its deferral and the update continues automatically once any ordinary editing has finished. The tab checks the current service-worker registration on release and during its regular update check. It observes both an installed worker and an installation still in progress, even if it missed the corresponding event. If another tab activates an update during the quiz or its transition away, the quiz tab keeps its document until it can reload safely. Worker activation is shared across tabs and can still replace the old caches. Tabs left open on a build before this fix need to load the fixed client before they gain this protection.

## Regression checks

The local production build, TypeScript check, scoped ESLint, 15 focused Node tests and six Playwright tests on the `ru-390` Chromium project passed.

- The Node tests exercise the first worker claim, focused editing, multiple deferrals, a hidden quiz tab, a missed installation event, a superseded waiting worker and controller changes during and immediately after deferral. [Unit tests](../../frontend/src/lib/pwa.test.ts)
- The local Chromium fixture uses the real service-worker registration to install a new version. Practice checks two earlier choices, the current selected choice, exact elapsed time, and the on-screen result. Homework checks an earlier choice, the current selected choice, and successful submission with both answers. Practice, homework, solo, guest and live host cases check that the quiz tab sends its activation request after exit. The live player case activates the worker from a second tab, submits the selected answer and verifies the protected tab reloads after exit. Direct same-tab activation was intermittent in diagnostic runs, including a native request repeated by the test page. The browser fixtures verify the activation request and the post-activation reload independently. [Browser fixtures](../../frontend/e2e/quiz-pwa.spec.ts)

## Guest game focus in CI

The `kk-360` guest case failed its Next-button focus assertion while the first answer feedback was still visible and the worker was waiting. The fixture requested button focus immediately after grading and first checked it after worker registration. A local Chromium diagnostic held the game's scheduled feedback focus and released it after the fixture focused Next. The game moved focus back to the question heading before any update was installed. The fixture now waits for the heading to receive focus and for Next to be enabled, then checks Next has focus both before and after installing the update. [CI run](https://github.com/raissov01/studenthub-plus-kz/actions/runs/46509133635)

The original guest fixture passed 12 ordinary local repetitions. After the fix, scoped ESLint, all six `kk-360` quiz PWA cases and 12 additional `kk-360` guest repetitions passed.
