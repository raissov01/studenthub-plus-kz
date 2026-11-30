# PWA updates during quizzes

A pending app update could reload a practice or game while it held answers in memory. The editing guard checked focus on form fields, so moving to a question heading or the next button was enough to let the update proceed. [Frontend audit](site-audit-2026-11-30/childfrontend-render.md#1-preserve-in-progress-quiz-answers-across-a-worker-update)

During a practice attempt, a started solo or guest game, or a live room with a player or host, the tab holds its activation request and automatic reload. The live room holds the deferral through the lobby, questions, reveal and final rankings. Result review also holds the deferral. Practice would restart on reload, a guest result exists only on the current page, and a finished live room cannot restore its rankings through the join flow.

Leaving the protected screen releases its deferral and the update continues automatically once any ordinary editing has finished. On release, the tab can find a waiting update even if it missed the install event. If another tab already activated the update, the protected tab keeps its current document until it can reload safely. Worker activation is shared across tabs and can still replace the old caches. Tabs left open on a build before this fix need to load the fixed client before they gain this protection.

## Regression checks

The local production build, TypeScript check, scoped ESLint, six focused Node tests and five Playwright tests on the `ru-390` Chromium project passed.

- The Node test exercises the first worker claim, focused editing, multiple deferrals, a hidden quiz tab, a missed install event and a controller change after local activation has already been requested. [Unit test](../../frontend/src/lib/pwa.test.ts)
- The local Chromium fixture uses the real service-worker registration to install a new version. Practice checks two earlier choices, the current selected choice, exact elapsed time, and the on-screen result. Practice, solo, guest and live host cases check that the quiz tab sends its activation request after exit. The live player case activates the worker from a second tab, submits the selected answer and verifies the protected tab reloads after exit. Direct same-tab activation was intermittent in diagnostic runs, including a native request repeated by the test page. The browser fixtures verify the activation request and the post-activation reload independently. [Browser fixtures](../../frontend/e2e/quiz-pwa.spec.ts)
