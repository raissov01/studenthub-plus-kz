# Quiz components

These are module specimens from `frontend/src/app/quiz/quiz.css`; they reuse existing native elements and are not global SIVA component rules.

- **Primary action:** indigo fill, white label, 48px minimum height, pill radius, 12px × 18px padding. Disabled state reduces opacity. Ghost actions use the glass role, white edge and inset-control shadow; primary actions stay flat.
- **Panel:** white/theme surface, 20px radius, 24px padding (16px at ≤419px), soft `0 5px 18px rgb(34 54 87 / 7%)` elevation. Grouped import shortcuts share one panel with separator rows.
- **Field:** 48px minimum height, 12px radius, 1px control border, field fill, 12px × 14px padding. Search uses a white 48px pill.
- **Collection selector:** segmented pale track, 4px inset, 28px track radius, selected rounded inset pill with subtle elevation. Horizontal overflow stays inside the track; tabs preserve keyboard arrow/Home/End navigation and `aria-selected`.
- **Answer choice:** native answer input in a 64px minimum white row, 15px corners; selection uses module tint and accent border. Pending grading disables repeated submission; text feedback accompanies sound.
- **Game stats:** paired white panels with 20px corners and panel elevation; numeric figures use tabular numerals. The live player's name sits directly beneath the game title.
- **Power control:** five once-per-game controls in a two-column mobile grid and five-column desktop grid, 76px minimum height, 12px radius and explicit disabled/used state. Actual powers are 50/50, +10 seconds, ×2, skip, and streak shield. Skip records no answer and gives no game points.
- **Audio controls:** separate native pressed controls for effects and music. Preferences are remembered; music playback begins after interaction.
- **Question stage:** fixed to the dynamic viewport with safe-area padding; the page behind it stays still, while only the question/content region scrolls when it exceeds the available space. The header keeps exit, title/progress, score, timer and audio controls visible; the footer keeps powers and the primary answer action visible. Portrait places timer/audio on a second header row; wide layouts use one row. Short-height layouts tighten gaps and, below 440px, place powers and the primary action side by side. The question title can receive visible keyboard focus; answer rows and compact controls retain at least 44px height. Long text can wrap and question images are constrained to 28dvh.

Responsive layouts follow the module stylesheet, including dark role mapping, visible keyboard focus, reduced-motion transitions, and 200% text review. Do not imply full Wayground feature parity. Screenshots and fixtures are local review evidence under `.impeccable/review/`.
