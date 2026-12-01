# Quiz module visual reference

This document records the shipped quiz module, not a global SIVA redesign. The user chose the iPhone-inspired material reference at `https://yellow-daily-control-center.solidradish4.chatgpt.site/` across catalog, creation, import, solo play, and live play. That choice supersedes the earlier flat-only guidance in this file and `quiz-game.md`. Preserve SIVA's identity, global typography, application navigation, and shell outside the quiz routes; the rest of the site stays flat.

## Visual system in the shipped CSS

`frontend/src/app/quiz/quiz.css` is the single token set for the quiz routes (`--quiz-*`, light and dark), scoped under `.quiz` and, for the app bar, tab bar and backdrop, under `:root:has(#main .quiz)`. Nothing leaks to other screens. Measurements of the reference are stored in `~/siva-research/QUIZ_GLASS_2026-12-02/reference/`.

Material rules. Glass is used only on bars, navigation, segmented tracks and the stage bars; every surface that carries reading text (cards, answer choices, feedback, the dialog sheet) is solid. Real `backdrop-filter` runs on at most two layers per screen: the sticky app bar (`blur(13px)`) and the floating phone tab bar (`saturate(145%) blur(17px)`). The stage bars, ghost buttons and segmented tracks are painted glass (a translucent gradient with a specular inset edge over the static backdrop), because nothing scrolls beneath them. The ambient backdrop is one fixed pseudo-element, not `background-attachment: fixed`.

Colour. The interactive tint is iOS blue: `#007aff` for fills, focus rings and progress, `#0062cc` for text and `#004eaa` for the selected segment (dark: `#0a84ff`, `#6cb4ff`, `#b0d6ff`). Primary buttons use a darker blue gradient so white labels stay above 4.5:1. Correct and wrong states use green and red with a glyph and a label, never colour alone. Interactive outlines use `--quiz-control-edge`, which is at least 3:1 against the canvas, the backdrop washes and white panels in both themes.

Type and shape. The stack is `-apple-system, BlinkMacSystemFont, "SF Pro Text", "Onest", system-ui`. Large titles are 34px/700 with -0.022em tracking; section headings 20px/650. Cards have 22px corners, fields 12px, answer choices 16px (14px in the stage), buttons and segmented controls are capsules. Targets are at least 44px; main buttons 48px.

Motion. Press feedback scales controls to .97, the selected check and the feedback glyph pop in, feedback cards and the sheet rise in, the timer capsule turns red and pulses in the last five seconds. `prefers-reduced-motion` removes all of it.

Accessibility media. `prefers-reduced-transparency: reduce` and `prefers-contrast: more` replace glass with solid tokens, drop blur, the backdrop and shadows, and outline panels; `prefers-contrast: more` also darkens muted text, edges and the tint. `forced-colors: active` uses system colours, native checks and `Highlight` for selected states.

The module stacks on narrow screens. At 1100px, the catalog intro and shortcut layout become two columns, editor modes become four columns, and desktop editor settings return to their side-by-side layout. The solo game canvas spans the available desktop field, with ready and result content centered up to 1040px and the active stage layout centered up to 920px. Long pages outside the stage scroll clear of the floating bottom navigation.

Sound effects and music have separate controls; music is gesture-started. Five once-per-game powers are implemented: 50/50, +10 seconds, double points, skip, and streak shield. Skip submits no answer and awards no points. Live deadlines, scoring and inventory remain server-owned; answer accuracy is graded separately by the API.

## Scope and evidence

The design applies to the existing quiz catalog, editor, ready-file preview and selection/ranges, legacy practice, solo game, and live player. Preserve import parsing, selected question IDs, ownership/consent rules, and genuine localized content. Anonymous capability links are valid for one hour. These implemented sounds and five powers do not establish full Wayground parity.

The user explicitly selected the reference and screen scope, so the new-work seed step was intentionally skipped; no seed key was generated or claimed. `docs/design/quiz-reference.md` and `replica/recon.md` record that decision and the reference boundary.

The previous finish review recorded **ship, score 3** after documenting the explicit seed skip, placing live-player identity beneath the title and letting the desktop game canvas use the full field. Earlier screenshot and contrast evidence is recorded in the reference and recon documents.

## Active mobile question stage

The active viewport applies to solo and guest questions and feedback, practice questions, and player questions and reveals in live games. It uses the existing SIVA quiz material. Scrolling, control sizing, practice advancement and live exit behavior are detailed in the [component guide](../../replica/design/components.md).

The independent mobile-stage review recorded **ship** for this scope. In local Chromium, ordinary five-choice fixtures fit at 360×640, 390×844 and 844×390 CSS pixels in solo and live play. Guest play shares the solo stage and passed its playthrough. Practice evidence covers the five-choice landscape layout and scroll and focus reset at 360×640. The review captures also show long content scrolling within the stage, the practice warning staying with Finish, and the live reveal. The capture log records focus on the join heading and restoration of document overflow and inert state after Back. The verdict and captures are local under `.impeccable/review/mobile-stage/`.

The final verification passed the three targeted practice and live Playwright cases, five English localization tests, TypeScript and targeted ESLint. The earlier 12-case gameplay run passed before the final practice and live refinements. The browser evidence uses fixture quiz data and a mocked live WebSocket connection. Physical iPhone behavior and the production live connection are outside this verification scope.
