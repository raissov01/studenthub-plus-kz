# WhatsApp quiz material intent

## Reproduction

Synthetic DOCX and searchable PDF lectures with zero parsed ready questions reached `WAQuiz` through the same request as an uploaded quiz bank. The linked flow returned `ready_empty`. The guest flow retained extracted source text and used the question-list or topic generator when it received a count. The same Russian lecture with a Kazakh university heading could enter generation in Kazakh because a single Kazakh letter determined language.

## Changes

- The planner, WhatsApp executor and quiz adapter use shared material language evidence. The detector looks at words across the material and discounts common formula notation and an institutional heading. Explicit quiz language and its follow-ups still override the material language. The conversational reply uses the current turn's language.
- A readable DOCX or PDF with zero parsed ready items can be treated as notes for a generic request. An unspecified total prompts one count clarification. The original file stays in the existing private thread or attachment context for reuse. An explicit count generates from the notes, and large requests use the existing durable queue.
- An explicit ready import uses the ready parser and preserves the full bank even if the request contains a different count. Prepared prompts with no answers can go to a linked review with missing keys. Guest play requires complete valid keys. A lecture supplied for explicit ready import returns a localized no-questions message.
- Authored import wording or established ready context authorizes strict ready mode. A generic upload can still be classified as notes if the planner labels it ready. The answer-key confirmation retains a request expressed as a number of parts or a size per part, and applies that choice to the actual bank. An upload supplying a requested source retains the chosen quiz language.
- Linked single-part results use a private draft or review. Generation uses its requested total to choose the output mode. Ready imports use their actual question count and partition request, and cache reuse respects that choice.
- Large file-backed notes are read against the generation limits before the job is queued. Short source text or an over-limit PDF gets a localized reply without occupying a queue slot.
- The web and WhatsApp ready imports share the existing DOCX, PDF and Excel parsers. A first-option confirmation stays scoped to a separate authored message for the pending original file.
- Clear photo section lists can be numbered when transcription omits the contents heading or wraps section rows in Markdown. A visible page column or a dense section outline supplies the evidence. Ordinary prose and formulas stay intact.

The auto fallback requires zero parsed ready items. Unkeyed numbered prompts can still be used as source topics. Word notes use plain text extraction, which can flatten structured equations or omit embedded images. The ready parser preserves supported Word equations and flags unreadable objects during import.

## Verification

Tests use synthetic files, local fake model responses and disposable test database records. They cover mixed material languages and dense notation, explicit language overrides, generic and explicit lecture requests, a natural count and partition conversation through `Handle` and `WAQuiz`, and the encrypted queue payload for a 48-question lecture. The photo fixtures keep all 23 observed sections with and without page numbers or Markdown and preserve equations in ordinary lesson text. Existing ready-import tests cover all 200 tagged Word math items, unknown keys, independent highlighting, continuation and PDF resource limits.
