# PWA updates during quizzes

A pending app update could reload a practice or game while it held answers in memory. The editing guard checked focus on form fields, so moving to a question heading or the next button was enough to let the update proceed. [Frontend audit](site-audit-2026-11-30/childfrontend-render.md#1-preserve-in-progress-quiz-answers-across-a-worker-update)

During a practice attempt, a started solo or guest game, or a live room with a player or host, the tab holds its activation request and automatic reload. The live room holds the deferral through the lobby, questions, reveal and final rankings. Result review also holds the deferral. Practice would restart on reload, a guest result exists only on the current page, and a finished live room cannot restore its rankings through the join flow.

Leaving the protected screen releases its deferral and the update continues automatically once any ordinary editing has finished. If another tab already activated the update, the protected tab keeps its current document until it can reload safely. Worker activation is shared across tabs and can still replace the old caches. Tabs left open on a build before this fix need to load the fixed client before they gain this protection.

## Regression checks

- The Node test exercises the first worker claim, focused editing, multiple deferrals, a hidden quiz tab and a controller change after local activation has already been requested. [Unit test](../../frontend/src/lib/pwa.test.ts)
- The local Chromium fixture uses the real service-worker registration to install a new version. Practice checks two earlier choices, the current selected choice, exact elapsed time, and the on-screen result. Separate cases cover solo and guest feedback and results, a live host in the lobby and reveal, and a live player whose worker is activated by a second tab. Each flow checks that the update can reload the tab after exit. [Browser fixtures](../../frontend/e2e/quiz-pwa.spec.ts)
