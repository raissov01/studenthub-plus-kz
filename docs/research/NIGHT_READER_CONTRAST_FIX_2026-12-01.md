# Reader paper contrast fix

The default white paper inherited its text and caption colors from the app. In dark app mode, the resulting contrast was 1.19:1 for body text and 2.38:1 for captions. The reproducer and original color pairs are in the [reader audit](site-audit-2026-11-30/childfrontend-interaction.md).

White paper now sets its own ink, muted ink, surrounding surface, and borders. Text-mode code blocks and table headers use the paper’s surrounding surface. All four highlight fills use dark ink, and the bookmark, focus indicators, and mark jump outline follow the paper palette. Annotation swatches and pressed toolbar buttons use stronger borders on the app-themed chrome. [Reader styles](../../frontend/src/features/reader/reader.css)

## Verification

Four local Chromium runs on `/read/148` covered 390 px and 1280 px in light and dark app themes. Each run switched through all three papers using an eight-page synthetic reflow document and its matching PDF. Computed foreground and background pairs gave the same text ratios at both widths and in both app themes.

| Paper | Body and headings | Captions and page markers | Code and table headers | Lowest highlight text contrast |
| --- | ---: | ---: | ---: | ---: |
| White | 17.02:1 | 6.41:1 | 15.46:1 | 13.19:1 |
| Sepia | 11.47:1 | 5.58:1 | 10.50:1 | 13.19:1 |
| Dark | 13.56:1 | 7.29:1 | 14.96:1 | 13.19:1 |

Annotation text and metadata reached at least 6.41:1. Measured control pairs reached at least 3.53:1, including the attached-note marker boundary against the dark paper surface. The selected-tool borders reached 6.69:1 in the light app theme and 9.07:1 in the dark app theme.

Browser flows covered long-text scrolling, jumping from the marks panel, creating highlights in all four colors, opening a PDF note with the keyboard, bookmark visibility, zoom, and saving the paper, font size, and annotations across reload. Both PDF rendering filters and the reader’s 24 px font size and 1.9 line spacing were checked. These results use local fixtures and Chromium viewport emulation. They cover the reader’s own colors and controls on the test pages. Actual document colors depend on the PDF.

The reader unit suite passed all 27 tests, covering geometry and zoom, annotation anchoring and synchronization, and PDF export. The existing browser suite passed all eight cases across its Kazakh 390 × 844 and 1440 × 900 configurations.

At 1280 × 800, the original account-sync test waited for page 2 before the reader had mounted it. Selecting page 2 in the thumbnail list on each device let the same test verify that the highlight synced and reappeared on the second device at that viewport.
