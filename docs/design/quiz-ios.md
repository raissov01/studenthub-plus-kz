# Quiz module visual reference

This document records the shipped quiz module, not a global SIVA redesign. The user chose the iPhone-inspired material reference at `https://yellow-daily-control-center.solidradish4.chatgpt.site/` across catalog, creation, import, solo play, and live play. That choice supersedes the earlier flat-only guidance in this file and `quiz-game.md`. Preserve SIVA's identity, global typography, application navigation, and shell.

## Visual system in the shipped CSS

`frontend/src/app/quiz/quiz.css` scopes quiz roles under `.quiz` and the quiz route canvas. The light canvas is `#edf1f8`, with soft blue and teal radial washes (`#dce5f6`, `#d8eff3`), white panels, near-white fields, dark ink, muted blue-gray text, and SIVA indigo accents. The dark theme maps these roles to a charcoal canvas and surfaces, pale text, dark indigo tint, and restrained dark elevation. Keep the `--quiz-*` roles as the source of truth; these are not global brand tokens.

The quiz type stack is `-apple-system, BlinkMacSystemFont, "Onest", system-ui, sans-serif`, with 1.5 body line-height. Main headings are 32px/1.15, weight 700, tight tracking; section headings are 20px/1.3, weight 650; third-level headings are 17px/1.4. Body text is 16px; labels are 14px/600 and supporting metadata is generally 13px. App-shell Geologica and Golos Text remain unchanged.

Panels use white/theme surfaces, 20px corners and a soft offset shadow. Fields are at least 48px high with 12px corners. Main buttons and chips are at least 48px high and use pill corners. Ghost controls use an inset light surface with a subtle shadow. Segmented collection tabs use a pale track, 4px inset, rounded selected pill and horizontal internal scrolling. Answer choices outside the active stage use a 64px minimum height and 15px corners. Grouped import shortcuts use separators within a shared panel. At 419px and below, panel padding reduces to 16px.

The module stacks on narrow screens. At 1100px, the catalog intro and shortcut layout become two columns, editor modes become four columns, and desktop editor settings return to their side-by-side layout. The solo game canvas spans the available desktop field, with ready and result content centered up to 1040px and the active stage layout centered up to 920px. Long pages outside the stage scroll clear of the fixed bottom navigation.

Controls retain native semantics, visible indigo focus, disabled/loading states, and reduced-motion behavior. Buttons and chips transition color and border in 160ms; reduced motion removes those transitions. Live player identity appears immediately below the game title. Sound effects and music have separate controls; music is gesture-started. Five once-per-game powers are implemented: 50/50, +10 seconds, double points, skip, and streak shield. Skip submits no answer and awards no points. Live deadlines, scoring and inventory remain server-owned; answer accuracy is graded separately by the API.

## Scope and evidence

The design applies to the existing quiz catalog, editor, ready-file preview and selection/ranges, legacy practice, solo game, and live player. Preserve import parsing, selected question IDs, ownership/consent rules, and genuine localized content. Anonymous capability links are valid for one hour. These implemented sounds and five powers do not establish full Wayground parity.

The user explicitly selected the reference and screen scope, so the new-work seed step was intentionally skipped; no seed key was generated or claimed. `docs/design/quiz-reference.md` and `replica/recon.md` record that decision and the reference boundary.

The previous finish review recorded **ship, score 3** after documenting the explicit seed skip, placing live-player identity beneath the title and letting the desktop game canvas use the full field. Earlier screenshot and contrast evidence is recorded in the reference and recon documents.

## Active mobile question stage

The active viewport applies to solo and guest questions and feedback, practice questions, and player questions and reveals in live games. It uses the existing SIVA quiz material. Scrolling, control sizing, practice advancement and live exit behavior are detailed in the [component guide](../../replica/design/components.md).

The independent mobile-stage review recorded **ship** for this scope. In local Chromium, ordinary five-choice fixtures fit at 360×640, 390×844 and 844×390 CSS pixels in solo and live play. Guest play shares the solo stage and passed its playthrough. Practice evidence covers the five-choice landscape layout and scroll and focus reset at 360×640. The review captures also show long content scrolling within the stage, the practice warning staying with Finish, and the live reveal. The capture log records focus on the join heading and restoration of document overflow and inert state after Back. The verdict and captures are local under `.impeccable/review/mobile-stage/`.

The final verification passed the three targeted practice and live Playwright cases, five English localization tests, TypeScript and targeted ESLint. The earlier 12-case gameplay run passed before the final practice and live refinements. The browser evidence uses fixture quiz data and a mocked live WebSocket connection. Physical iPhone behavior and the production live connection are outside this verification scope.
