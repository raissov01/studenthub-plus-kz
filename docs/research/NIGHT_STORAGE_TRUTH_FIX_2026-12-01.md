# Frontend note persistence and filtered lists

This change addresses the false note-save confirmation and the actionable rows from a previous filter reported in the November 30 frontend audit. [Frontend audit](SITE_FRONTEND_AUDIT_2026-11-30.md) · [Interaction reproduction](site-audit-2026-11-30/childfrontend-interaction.md)

## Note persistence

Each edit stages a storage revision shared by the write-ahead copy and IndexedDB. Revisions identify which earlier versions the editor worked from, independently of the edit timestamp. Older records without revisions keep their timestamp-based recovery behavior. IndexedDB succeeds when the transaction completes. If it fails, `saveNote` verifies that the write-ahead store still contains the exact revision before reporting success. Cleanup checks the revision again before removing a copy. The in-memory copy stays available if both stores fail. Per-note write state lets the editor report the same result when opening a newly created or imported note. [Storage](../../frontend/src/lib/studydb.ts) · [Editor](../../frontend/src/components/views/notes.tsx) · [File summaries](../../frontend/src/components/views/study-files.tsx)

The editor announces the save result through its status region. After a failed save, students can retry and export the current draft with the existing Markdown and text controls. The success indication uses the edit time for that draft. Storage validation preserves the complete text of note blocks and captions.

When two tabs edit independently and one can write only to local storage, reopening the note can reveal two durable versions. Both copies stay in place until the student chooses. Notes search can find either version. The editor lets students preview and download the text of either version, using the existing Markdown export with photo captions. Photo references use the existing device image store. If one copy changes before a student confirms, the choice fails and leaves both copies intact. Each note has one write-ahead slot. A tab that cannot write to either IndexedDB or that slot reports its draft as unsaved and keeps it available for export in the open page.

## Filtered lists

The shared loader matches results to the current URL, language and device session. A new selection immediately drops the previous selection’s rows, errors and saved-copy metadata. A superseded request cannot commit its response. Lost and found includes the selected university in the URL, including when the user's university changes in the background. It hides the row actions during loading and offers an inline retry after a failure. [Shared loader](../../frontend/src/components/views/common.tsx) · [Lost and found](../../frontend/src/components/views/lostfound.tsx)

## Regression fixtures

- The notes scenarios simulate a full or inaccessible write-ahead store, unavailable IndexedDB, and a native IndexedDB transaction aborted after its `put` request succeeds. They check visible save messages, draft export and retry, reload from each store, equal timestamps, concurrent saves during a clock rollback, and text beyond the old truncation boundary. [Notes fixtures](../../frontend/e2e/notes.spec.ts)
- The two-tab scenario blocks IndexedDB writes in the tab with an older open note, then checks that a lower-order independent draft survives reload. It checks keyboard access to the preview, Markdown export, focus, a stale choice, and restoration after reopening. [Two-tab fixture](../../frontend/e2e/notes.spec.ts)
- The lost-and-found scenario holds the selected filter’s response, fails it, retries it, and delivers an older filter’s response after the current one has rendered. It checks for removal of the previous rows during pending and error states and after a university change on the same account. [Filter fixture](../../frontend/e2e/community.spec.ts)

Type checking, lint for the changed frontend files and all 19 focused unit checks passed. Six Chromium regressions passed in the combined run. The two-tab scenario also passed after its stale-choice assertion was scoped to the conflict panel to distinguish it from the framework’s route announcer. Both runs used the Kazakh phone project, one worker, a local Next.js development server and synthetic API responses. Browser storage changes were confined to fresh test contexts.
