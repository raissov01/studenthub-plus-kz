# PDF parser resource limits

The local PDF reader serves generated quiz and study uploads, ready-question imports, print upload metadata and the notebook fallback used without Poppler. It previously allocated cross-reference tables, cross-reference stream rows and predictor buffers from PDF metadata before validating their size. A PDF's upload size, page count and read deadline did not bound this work.

## Limits

- Cross-reference tables and streams allow at most 131,072 entries. Subsection and index spans must fit before table growth or indexing. The reader checks three column widths of at most eight bytes and reads into a fixed 24-byte row buffer.
- The reader charges a 32 MiB document-wide allocation budget before parser collection growth, predictor buffers, CMap expansion, and plain text output. Styled extraction separately caps glyphs at 65,536 per page and 524,288 per document, and keeps the working glyph array for one page at a time. Font boldness is computed once per page font. Glyph and highlight processing check cancellation independently. Tokens are limited to 64 KiB, predictors to 65,536 columns and filter chains to four filters. Object-stream counts, offsets and raw stream lengths are checked before use. The existing depth limit of 64 also applies to nested syntax objects.
- One document can read up to 128 MiB in aggregate from its source and decode up to 16 MiB across all streams and filter stages. Reading a stream again charges the same document budget. The allocation accounting measures parser operations and does not measure Go heap or resident memory.
- One Go parser operation runs at a time across the API entry points. Print has five seconds, generated quiz and study have ten seconds, ready imports have eight seconds, and notebook fallback operations have two minutes. These deadlines include time waiting for the parser. Ready imports also stop when their web or WhatsApp request context is canceled. Quiz and notebook retain their application page limits. The notebook fallback counts pages from metadata and extracts only the selected number of pages. Text extraction traverses the page tree once in document order. Poppler metadata output is capped at 128 KiB, text output at 640,000 bytes per requested page and image output at 16 MiB. Text splitting allocates only as many page entries as requested and page cleanup reads at most 640,000 raw bytes per page.

## Upload behavior

Generated quiz and study preserve their existing localized `file_invalid` HTTP 400 response. Ready-question imports use their existing localized HTTP 422 invalid-file response. For print, a resource-limit failure uses the localized `file_invalid` HTTP 400 response. An ordinary unreadable file can still go through the print operator's page-count confirmation. The notebook upload continues to treat an unreadable PDF as a localized invalid file.

The Go parser still runs inside the API process. Its limits close the metadata-driven allocation paths covered here. A separate worker with an independently enforced memory limit would provide containment for future parser faults. Notebook's existing Poppler subprocess address-space and CPU limits remain in effect.

## Verification

The regression tests use synthetic data and small injected budgets. They cover classic and stream cross-reference spans, field widths, object-stream counts, predictor allocation, cumulative Flate output and the print HTTP response. Ordinary fixtures cover generated quiz text, highlighted ready-question answers, print page counts and notebook fallback text. Ready import tests also cover cancellation for web and guest PDF requests and comparable allocations for lowercase and mixed-case font names. Notebook fallback tests cover flat trees with 150 and 1,500 pages, and verify the position of blank pages.
