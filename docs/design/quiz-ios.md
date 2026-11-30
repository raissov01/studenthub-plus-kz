# Quiz interface direction

Mode: Operate. Scope: existing `/quiz` routes, list, creation, import, play and result. User confirmed all four screen categories. This is a precisely specified module redesign inside the established SIVA application, not a replacement product identity.

## Direction contract

- Ground and material: iOS-inspired grouped white surfaces on a light gray canvas; dark surfaces follow the user's theme. Flat fills and crisp one-pixel boundaries, no decorative gradients or blur.
- Type: native system sans on Apple devices, existing Onest/system fallback elsewhere; clear task headings and legible form labels, real Kazakh copy.
- Structure: grouped mobile import shortcuts and segmented collection selection. Retain the functional three-column editor on desktop and vertical flow on mobile.
- Interaction: large touch controls, visible keyboard focus, roving collection tabs, selected-answer feedback, result heading focus and scroll reset. Respect reduced motion.
- Reach: list, editor, ready-file preview, range links, practice and results. Leave application navigation outside the module styling boundary.
- Product truth: preserve file parsing, answer correction, selected question IDs, range scoring, ownership and consent. Fixtures appear only in review captures and tests.

## Process scope

Code-led local extension. No generated comp or concept seed applies: `new-work.md`, section “Extend an existing surface”, prescribes no concept tournament, and its whole-surface flow explicitly exempts a precisely specified narrow request. The user pinned an iPhone-like direction and confirmed the screen scope; no random FORM seed was run or claimed. No persistent build-path preference is recorded.

## Quality bar

Coherent grouped controls across all quiz tasks; no document overflow on 375px mobile, 812px landscape, 1440px desktop or 200% text; dark theme and reduced motion; usable keyboard focus and segmented tabs; all final actions reachable above or by scrolling clear of the existing bottom navigation. Verify genuine import, selection, own draft and result flows in both Kazakh and Russian.

Review captures under `.impeccable/review/` are local artifacts. The one mechanical detector pass returned no findings. Full-page screenshots show fixed navigation at the original viewport's bottom, while the rest of the document extends beneath it.

## Observed implementation

This is a module-scoped visual extension. The quiz styles are loaded by the quiz route layout and target `.quiz`; application navigation, global typography, and shell colors remain governed by SIVA's existing styles. Do not treat these quiz values as a replacement for SIVA's global brand tokens.

### Quiz palette

The light quiz canvas is `#f2f2f7`, with white grouped surfaces (`#ffffff`) and a near-white field fill (`#f7f7fa`). Text uses `#1c1c1e`, secondary text `#62626a`, and separators `#dedee6`; form control borders are `#8b8b94`. The primary fill is SIVA-adjacent indigo (`#5856d6`), with `#514fc5` for accent text, links, and focus, and `#edecfc` for selected or tinted surfaces. The segmented-control track is `#e5e5eb`.

Dark mode reassigns these module tokens: canvas `#111113`, surface `#1c1c1e`, field `#28282c`, text `#f5f5f7`, muted text `#b7b7bf`, separator `#414146`, control border `#82828c`, and selected border `#acabb6`. The indigo fill remains `#5856d6`; accent text becomes `#b4b1ff`, tint and segment become `#2c2a48` and `#2c2c30`. Keep role-based references (`--quiz-*`) so controls follow the active theme.

### Type and layout

Quiz content uses `-apple-system, BlinkMacSystemFont, "Onest", system-ui, sans-serif`, with a 1.5 body line-height. Main task headings are 32px/1.15 at weight 700 with tight tracking; second-level headings are 20px/1.3 at weight 650; third-level headings are 17px/1.4 at weight 650. Body copy is inherited at 16px; labels are 14px/weight 600, and supporting metadata is generally 13px. SIVA's app shell still uses its own Geologica heading and Golos Text body stacks.

The module stacks on narrow screens, with 24px default section gaps and 12px block padding. At 1100px, the intro becomes a two-column layout, shortcut options become a two-column grid, editor mode controls become four columns, and editor settings regain their side-by-side desktop treatment. Cards use 20px internal padding, reduced to 16px at widths of 419px and below. These are module rules; they do not define the application-wide grid or breakpoints.

### Shapes, controls, and depth

Quiz cards use a 16px radius, one-pixel separators, white or theme surface fills, and no shadow. Fields are at least 48px high with 12px corners; buttons and chips are at least 48px high with 14px corners, and use 12px 18px padding. Import shortcuts are grouped into a 16px-radius surface; each row is at least 80px high on mobile. Segmented tabs sit on a 14px track, with 10px selected-tab corners and a crisp selected border. Answer choices are at least 64px high with 15px corners. Keep fills flat; depth comes from surface grouping, borders, and state color rather than shadows or blur.

Keyboard focus uses a visible 2px indigo outline with a 3px offset (locally tightened for inset grouped controls). Button and chip transitions are 160ms for color and border changes; reduced-motion preference disables those transitions. Selected answers, active editor modes, and selected tabs use the module tint and accent roles. Catalog cards expose subject and draft state as metadata below the title.

### Verified review state

The finishing review recaptured 12 views. Its verdict is **ship**: the earlier documentation and contract gaps, overlarge radius, and catalog-title eyebrow findings were resolved, with no visible regressions across the recaptured mobile, desktop, dark, enlarged-text, and landscape views. The reviewer noted that fixed application navigation remains overlaid during scrolling; the reviewed flows retained access to controls and final actions. Review images remain local under `.impeccable/review/` and are not a source for global SIVA tokens.
