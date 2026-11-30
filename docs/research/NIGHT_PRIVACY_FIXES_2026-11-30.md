# SIVA shared-browser privacy fixes

30 November 2026. Local review and synthetic account tests against the platform branch.

| Area | Change | Upgrade behavior |
| --- | --- | --- |
| Reader | The guest and each account have separate annotations, positions, recent books and queues. Changing identity replaces the open book and its editor state. A retired session cannot submit a pending batch or progress timer. | The reader leaves legacy IndexedDB entries of unknown ownership in place until device erase. They are hidden and excluded from upload. Marks already on the student's server account return on sign-in. |
| Homework | Assigned work and its local completion, notes, grades and reminder choices use an account-specific storage key. Manual deadlines remain in the device calendar. The homework list, calendar sync and reminder sender bind their work to the original session. | The client ignores unowned legacy homework in the shared list and rebuilds the signed-in student's assignments from the server. Local-only edits to those legacy items cannot be attributed. |
| Device erase | Settings waits for the certificate store clear transaction. Open portfolio tabs discard their certificate lists. Reset also clears reader data, homework copies and local reminder signatures. | Server-side certificates and marks remain available to their owner. A failed certificate transaction produces an error in Settings. |

A cookie change in another tab invalidates the local account view and triggers a fresh account lookup. Reader, homework and reminder requests also carry the expected account ID. Authenticated handlers reject a mismatch before they read or mutate records. The authenticated session remains the authority for the user ID.

Deploy the API and frontend together. Older, already-loaded bundles use the previous storage and sync logic until refreshed. Historical server annotations and reminders carry no reliable provenance for identifying transfers by a prior client.

## Local validation

- All 38 focused TypeScript tests passed across the reader, homework, certificate and shared-browser suites. The shared-browser test includes simultaneous outstanding reader and homework requests, a pending progress timer, sign-out, two accounts assigned the same task, reauthentication and explicit erase.
- The Go auth test passed for matching, absent, malformed and mismatched expected-owner headers. The rejected requests never invoked the protected handler.
- A Chromium check loaded the changed application modules against synthetic HTTP responses and real browser storage. Two open tabs observed a cookie account switch. A cold offline reload restored the same student's private annotation. Signed-in device erase cleared the open portfolio in the other tab. Both IndexedDB stores had zero records after reopening. The synthetic server certificate remained available through a read.
- Next route type generation and TypeScript checking passed. ESLint found zero errors and two existing unused imports in the profile view. The production build and the complete Playwright suite were outside this focused run.
