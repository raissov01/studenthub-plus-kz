# Vacancy matcher fixes, 2026-12-01

The November 30 page audit recorded two matcher defects. Production `/match` returned HTTP 200 with zero jobs and an empty main region (`shell-recheck:18`). A loopback fixture with three jobs resolved the second job correctly (`match-confirm:1`), then assigned the first job and its score to an absent ID (`match-confirm:2`).

| Route or feed state | Matcher behavior |
| --- | --- |
| `/match` while the first feed request is pending | Shows the existing loading indicator. |
| `/match` with zero jobs | Explains that there are no jobs yet and links to `/jobs`, where students can browse and find job alerts. |
| `/match` with jobs | Uses the remembered selection if it is still available, otherwise the first job. |
| `/match/[id]` with a matching ID | Uses that vacancy for the selection, score, and recommendations. |
| `/match/[id]` with an absent ID | Keeps the requested URL and shows an unavailable-vacancy message with a link to `/jobs`. The picker, score, and recommendations are absent. |
| Feed request fails with no saved data | Explains that jobs could not load and provides the same jobs link. |

The state heading labels a section within the app's existing polite live region. The jobs action is a native link with visible text. The matcher continues to use the browser-loaded feed and its viewer filters. The new copy is available in Kazakh, Russian, and English.

Regression coverage lives in `frontend/src/lib/domain.test.ts` and `frontend/e2e/match.spec.ts`. The browser fixture gives the first and second jobs distinct scores and checks keyboard navigation from the empty matcher. The browser run uses a local Next.js development server and the existing mock API. Route type generation, TypeScript checking, 11 focused unit and translation tests, and lint for the changed frontend files passed.
