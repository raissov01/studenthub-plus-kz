# Quiz module visual reference

This document records the shipped quiz module, not a global SIVA redesign. The user chose the iPhone-inspired material reference at `https://yellow-daily-control-center.solidradish4.chatgpt.site/` across catalog, creation, import, solo play, and live play. That choice supersedes the earlier flat-only guidance in this file and `quiz-game.md`. Preserve SIVA's identity, global typography, application navigation, and shell outside the quiz routes; the rest of the site stays flat.

## Visual system in the shipped CSS

`frontend/src/app/quiz/quiz.css` is the single token set for the quiz routes (`--quiz-*`, light and dark), scoped under `.quiz` and, for the app bar, tab bar and backdrop, under `:root:has(#main .quiz)`. Nothing leaks to other screens. Measurements of the reference are stored in `~/siva-research/QUIZ_GLASS_2026-12-02/reference/`.

Material rules. The ambient backdrop is a saturated iOS-blue field (blue washes plus soft diagonal light streaks), one fixed pseudo-element on ordinary quiz pages and the stage background in the question stage; dark mode uses a deep navy version. Glass is used on bars, navigation, segmented tracks, the stage bars and the pills inside them; every surface that carries reading text (cards, the question card, feedback, the dialog sheet) is solid. Real `backdrop-filter` runs on the app bar (`blur(13px)`), the floating phone tab bar and the catalog segmented track (`saturate(145%) blur(17px)` / `saturate(185%) blur(22px)`), and on the two stage bars (`saturate(185%) blur(22px)`). The stage bars carry a gloss band, a bright top rim, an inner edge and a soft depth shadow. In the question stage the scroller runs the full height and the bars float over it; `QuizStage` measures the bars into `--quiz-stage-top` / `--quiz-stage-bottom`, which pad the scroller and its scroll margins, so content slides under the frosted bars without ever being hidden behind them.

Question stage layout. The question and its answers sit on one solid white card (22px radius) with a large bold title (22–32px, weight 750). Answers are an iOS grouped inset list: hairline separators inset past the check circle; the selected row gets a light blue fill, blue label and the blue check circle. Exit, timer and the five bonus buttons are glossy glass pills; Дыбыс / Музыка form a segmented control (recessed track, a lifted pill for each control that is on). The primary action is an iOS blue capsule with a glossy top highlight; the label sits on the darker middle so white text stays above 4.5:1.

Colour. The interactive tint is iOS blue: `#007aff` for fills, focus rings and progress, `#0062cc` for text and `#004eaa` for the selected segment (dark: `#0a84ff`, `#6cb4ff`, `#b0d6ff`). Primary buttons use a darker blue gradient so white labels stay above 4.5:1. Correct and wrong states use green and red with a glyph and a label, never colour alone. Interactive outlines use `--quiz-control-edge`, which is at least 3:1 against the canvas, the backdrop washes and white panels in both themes.

Type and shape. The stack is `-apple-system, BlinkMacSystemFont, "SF Pro Text", "Onest", system-ui`. Large titles are 34px/700 with -0.022em tracking; section headings 20px/650. Cards have 22px corners, fields 12px, answer choices 16px (14px rows inside the stage card), buttons, pills and segmented controls are capsules; the stage bars have 30–32px corners. Targets are at least 44px; main buttons 48px.

Motion. Press feedback scales controls to .97, the selected check and the feedback glyph pop in, feedback cards and the sheet rise in, the timer capsule turns red and pulses in the last five seconds. `prefers-reduced-motion` removes all of it.

Accessibility media. `prefers-reduced-transparency: reduce` and `prefers-contrast: more` replace glass with solid tokens (light and dark), drop every blur, the backdrop, gloss and shadows, outline panels, pills and the question card, and outline the selected answer row; `prefers-contrast: more` also darkens muted text, edges and the tint. `forced-colors: active` uses system colours, native checks and `Highlight` for selected states.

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
