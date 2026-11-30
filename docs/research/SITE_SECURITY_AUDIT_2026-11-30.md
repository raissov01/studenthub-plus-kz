# SIVA site security and architecture review · 30 November 2026

Students sharing a browser can upload one another’s annotations, transferred staff retain access to their former university’s complaints, and returning students who decline academic-data import can still have their university credentials retained. The payment integration can also report a refund before the provider has confirmed it. These conclusions come from tracing source and database operations. Actual affected students, complaints, files and payments were never inspected.

The review covers the Go API, browser and offline client, database roles and migrations, application AI tools, two payment consumers and their sidecar, university integrations, proxy rules and logging. The local baseline was `43c494e9`. Separate production metadata supplied by the release reviewer identified API/transport image tag `5f4bd6877ecd` and web tag `71c23357a6b2`. Active, uncommitted WhatsApp and guest-quiz work is identified separately. Public configuration observed on 30 November enabled feedback, surveys, reader, quiz, café, print, Web Push and Platonus connection. It disabled generic document requests, the dean dashboard, subject reviews and the exam simulator. A feature flag does not establish an active merchant, enrolled user, successful delivery or affected record. [Public configuration and services](site-audit-2026-11-30/services.md) · [Signed-out browser review](site-audit-2026-11-30/shell-account.md)

P1 means prioritize remediation because this path can disclose another person’s data, misstate a financial or external action, or interrupt the shared service. P2 means the affected audience, privilege, timing or impact is narrower. A configuration-dependent P1 describes the consequence if that deployment condition exists. Individual rows state the evidence and condition explicitly.

## Findings in repair order

| Priority | Finding, conditions and impact | Fix and acceptance check |
| --- | --- | --- |
| P1 | **Private data crosses account changes on a shared browser.** Reader storage and the pending queue use the book as their key. When B opens the same book after A signs out, reconciliation can copy A’s annotations into B’s *server* account. Document checklist synchronization uses similar device-global source state. A retained AI conversation can also display A’s text to B and send prior turns when B chats. Separately, a slow response for A can be saved using B’s current ID, including on allowlisted academic-data reads. The service worker’s API exclusion does not protect this application-managed cache. [Reader reconciliation](../../frontend/src/features/reader/sync.ts#L71) · [Checklist reconciliation](../../frontend/src/features/doccheck/sync.ts#L30) · [Chat history](../../frontend/src/components/views/ai.tsx#L123) · [Response caching](../../frontend/src/lib/account.ts#L188) | Namespace stores, recent lists and pending writes by the account that produced them. Capture identity at dispatch and discard replies after a switch. Exercise A → logout → B → A in one browser, a second device for B, and offline/online transitions with distinct synthetic annotations, transcripts and chats. |
| P1 | **Moving a staff member leaves old complaint permissions in place.** Recipient assignment checks the staff university once. The supported transfer updates university membership, while later inbox, attachment, reply and alert queries still accept the earlier recipient assignment. The former staff member can continue viewing non-held complaints, including signed author details and available photos, and acting on them. Requires a real earlier recipient grant and a later transfer or regrant. [Assignment](../../backend/internal/feedback/admin.go#L188) · [Transfer](../../backend/internal/b2b/university.go#L639) · [Inbox predicate](../../backend/internal/feedback/staff.go#L34) · [Notification recipient](../../backend/internal/feedback/feedback.go#L729) | Require both a current institutional relationship and the recipient assignment wherever a complaint is read, changed or sent. Revoke obsolete grants on transfer. A synthetic transfer must immediately end list, detail, photo, reply and notification access at the old university. |
| P1 | **A signed-in student’s explicit Platonus import choice is ignored.** Returning users with existing SIVA consent can clear the checkbox for connecting grades, transcripts and certificates. The frontend omits the import request. With import enabled the backend still retains encrypted reusable credentials and schedules academic sync. Initial sign-in before app consent correctly skips retention. The privacy page’s categorical statement about GPA also conflicts with persisted Platonus card and transcript snapshots. [Sign-in choice](../../frontend/src/components/views/platonus-signin.tsx#L103) · [Server decision](../../backend/internal/auth/platonus_import.go#L51) · [Privacy notice](../../frontend/src/components/views/privacy.tsx#L17) · [GPA projection](../../backend/internal/platonus/live/view.go#L110) · [Persistence](../../backend/internal/platonus/live/store.go#L47) | Give plain sign-in and connection separate server-side semantics, explain what happens to an existing connection, and disclose stored academic fields. Cover new/returning accounts, checked/unchecked import and existing links. An unlinked returning account that declines import must produce neither stored credentials nor a sync job. |
| P1 | **Unlinking Google can be reversed by the next ordinary Google sign-in.** Unlink clears the provider subject but keeps verified email. With an otherwise usable account and matching verified address, the login flow automatically attaches the subject again. A previously accepted provider can regain sign-in authority after an explicit unlink. This finding requires access to the relevant Google identity. [Unlink](../../backend/internal/auth/google.go#L759) · [Automatic link](../../backend/internal/auth/google.go#L634) · [UI confirmation](../../frontend/src/components/views/account.tsx#L180) | Preserve the user’s revocation decision and require an explicit link from an authenticated session to undo it. For a non-Gmail, non-Workspace address, verify current mailbox ownership before automatically linking identities. A reassigned third-party mailbox makes this a separate conditional account-takeover risk. [Google identity guidance](https://developers.google.com/identity/gsi/web/guides/verify-google-id-token) Test removal followed by fresh Google login, deliberate relink and retention of the alternate login method. |
| P1 | **Flagged complaints reach a wider staff audience and can outlive account deletion.** A threat/profanity hold copies the full complaint body into the global moderation queue with no author key. General moderators can read and decide that kind across universities. The form says the platform administrator reviews it. For a signed complaint, account deletion removes the source ticket but cannot cascade to this second copy. For an anonymous one, the moderation row also records a finer creation time than the ticket. Access requires an assigned moderator role. Names are absent as metadata on this copy, though students may identify themselves in the text. [Copied payload](../../backend/internal/feedback/feedback.go#L522) · [Queue authorization](../../backend/internal/moderation/http.go#L108) · [Queue projection](../../backend/internal/moderation/http.go#L210) · [Submission foreign key](../../backend/migrations/20261028000005_moderation.sql#L12) · [User-facing audience](../../frontend/src/components/views/voice.tsx#L312) | Limit sensitive review to the disclosed role, store a ticket reference and enforce its visibility on retrieval. Remove associated signed-ticket copies on deletion. Test two universities, a general moderator and an administrator before and after deletion. Preserve anonymous reporters’ ability to use their device token. |
| P1 | **A provider error can become a successful refund in SIVA.** The refund sidecar emits HTTP 200 for upstream JSON, and the Go client can interpret a missing or unparseable status as success. The order code then marks the payment refunded and notifies the student. A checkout and an ambiguous/error provider response are prerequisites. No actual refund was attempted or traced. [Sidecar](../../services/kaspi-pos/src/routes/refund.js#L47) · [Refund adapter](../../backend/internal/cafe/payments/kaspi.go#L244) · [Bookkeeping](../../backend/internal/cafe/pay.go#L433) | Require a recognized affirmative response, record an unknown outcome by original operation, reconcile it before retrying. Exercise upstream non-2xx, malformed/empty 2xx and an acknowledged refund for café and print. |
| P1 | **Refund dispatch and terminal payment delivery can lose work.** Receipt commits before refund dispatch. A restart or overlapping claim can leave the obligation without a worker. Separately, the sidecar treats HTTP rejection as delivered and retires terminal tracking. Backend polling covers current pending operations, leaving late payment on a replaced QR particularly exposed. [Payment commit and effect](../../backend/internal/cafe/pay.go#L512) · [Refund claim](../../backend/internal/cafe/pay.go#L403) · [Webhook delivery](../../services/kaspi-pos/src/polling.js#L188) · [Tracking cleanup](../../services/kaspi-pos/src/polling.js#L342) | Write one recoverable refund obligation per provider operation within the payment transaction. Acknowledge only confirmed webhook receipt. A provider fake must cover API restart after commit, two operations for one order and a later successful delivery following temporary rejection. |
| P1, provider-dependent | **Cashier selection accepts a different merchant profile.** In a multi-business cashier session, setup may save a profile from an omitted or mismatched organization in a provider response. Subsequent QR creation would use that profile. No evidence establishes provider mismatch or misdirected funds in production. [Profile selection](../../services/kaspi-pos/src/routes/session.js#L85) · [Go acceptance](../../backend/internal/cafe/payments/kaspi.go#L335) | Require upstream confirmation of the selected organization against the configured merchant before saving. Cover distinct, absent and matching organization IDs. |
| P1 | **PDF parsing has no enforceable allocation budget.** Earlier repairs bounded recursion and several loops. Remaining code allocates or grows structures from document metadata inside the shared API process. Per-upload byte limits and a read deadline do not bound those allocations. The resource defect is visible in source. Process termination and peak memory were not measured. Print is a reachable example for an authenticated, consented user. [Parser allocation](../../backend/internal/pdf/read.go#L229) · [Table growth](../../backend/internal/pdf/read.go#L432) · [IO deadline](../../backend/internal/pdf/patch.go#L34) · [Print parser](../../backend/internal/printshop/files.go#L203) | Validate object and byte budgets before allocation and put expensive parsing behind a process limit. Exercise a deliberately tiny configured budget with ordinary test fixtures and assert a clean failure while a concurrent health request still succeeds. |
| P1, misconfiguration | **Public print downloads fail open when the signing secret is missing.** The capability verifier derives a reproducible key if the session signing secret configuration is absent, then takes the viewer from the signed claim. This requires enabled print, retained files and a missing secret. The student-card verifier also falls back to a public development key if both applicable secrets are missing/short. Production key state was not read. [Print signing](../../backend/internal/printshop/files.go#L534) · [File authorization](../../backend/internal/printshop/files.go#L563) · [Card configuration](../../backend/internal/verify/card.go#L50) | Refuse issuance and verification in a misconfigured non-development environment. Use a local test deployment with seeded dummy records and missing/short keys. Verify ordinary authorized access after valid configuration. |
| P2 | **Repeated aggregate publication and named awards weaken anonymous surveys.** Staff see live recomputed aggregates and counts. When just one answer changes between publications, its contribution may be inferred. Separately, a privileged database operator with transaction metadata can link an anonymous response to a named survey award when the award writes in the same transaction. Staff do not ordinarily have that database access. [Live results](../../backend/internal/surveys/results.go#L125) · [Response and award](../../backend/internal/surveys/surveys.go#L305) · [Points integration](../../backend/internal/server/glue_univoice.go#L15) | Publish a frozen final result for anonymous surveys or apply a disclosure rule across releases and breakdowns. Separate anonymous storage from identifying reward writes at the transaction boundary. Verify consecutive releases, small groups, CSV and the full rewards-enabled router. |
| P2, feature-dependent | **Editable institution is treated as membership.** Survey audiences and complaint filing rely on user-editable profile values. With generic document requests enabled, the verification check requires only a valid student status somewhere and routes using that profile university. This permits filing into another institution’s queue and affects data quality. It does not establish access to any other student's existing records. Public configuration had generic doc requests off and surveys/feedback on. [Editable profile](../../backend/internal/me/me.go#L187) · [Audience](../../backend/internal/surveys/surveys.go#L160) · [Complaint routing](../../backend/internal/feedback/feedback.go#L457) · [Document eligibility](../../backend/internal/docreq/docreq.go#L254) | Separate display university from verified membership. Use an institution-bound attestation for restricted activities. Cover a profile claiming B with a verification from A, as well as the product’s explicitly open/unverified activities. |
| P2 | **Removing a local account and wiping device data do not cover all local grants.** A signed-out device can still receive its former user’s push notices if the subscription remains active. The explicit device wipe leaves independent storage for anonymous complaint reply tokens and the mood journal. Someone sharing that browser can subsequently read the retained data. [Logout](../../frontend/src/lib/account.ts#L443) · [Push subscription reads](../../backend/internal/webpush/store.go#L49) · [Device reset](../../frontend/src/lib/store.ts#L115) · [Complaint capability](../../frontend/src/lib/voice.ts#L150) | Remove the signed-out device’s notification binding and clear all promised stores on explicit device wipe, including IndexedDB. Keep other authorized devices working on single-device logout. Test later anonymous ticket lookup using a fresh browser context without inspecting real tickets. |

Additional release-significant findings include uncertainty recorded as certificate success, terminal certificate retries that remain pending, missing settlement amount checks, per-order manual refund confusion after duplicate QR payment, print retention retries, moderated homework/live distribution and cacheable private-live media. Each has a concrete prerequisite and regression target in the three companion reviews. [Identity and deletion](SITE_IDENTITY_REVIEW_2026-11-30.md) · [Files, AI and learning capabilities](SITE_FILES_AI_REVIEW_2026-11-30.md) · [Payments, documents and integrations](SITE_INTEGRATIONS_REVIEW_2026-11-30.md)

## Controls verified in implementation

- **Ordinary session revocation.** Requests check the signed session against the live role, block, grants, revoked session ID, deletion and session version under `db.WithUser`. Sliding renewal preserves identity and the original authentication time used for staff expiry. Password reset bumps the version. Ordinary single-session logout stores a revocation. RLS applies after a transaction-local role change. Code using `db.Tx` or `db.QueryRow` runs with the connection owner’s privileges, so its predicates and joins determine access. [Session lookup](../../backend/internal/auth/auth.go#L145) · [Claims and cookies](../../backend/internal/auth/session.go#L102) · [Logout](../../backend/internal/auth/auth.go#L589) · [DB roles](../../backend/internal/db/db.go#L48)
- **Browser writes.** The common mutation guard checks Origin or Referer, per-IP/per-user write budgets and current blocks. The source compares hostnames, so scheme and port are not part of that comparison. The router suite inventories declared mutations, with separate guards for machine callbacks and the exam runner. The general security wrapper defaults API responses to no-store. The service worker excludes API paths and authorized requests. [Guard](../../backend/internal/auth/auth.go#L272) · [Route-policy tests](../../backend/internal/server/security_test.go#L68) · [Headers](../../backend/internal/server/server.go#L38) · [Service worker](../../frontend/public/sw.js#L138)
- **Documents, files and AI.** Platonus credentials use authenticated encryption tied to the SIVA user. App-role exports project link metadata, while passwords/hashes use separate restricted tables. Portfolio certificate access checks the file and portfolio publication choices. The site chat accepts user/assistant history roles and can return a certificate draft. The actual submission path checks a signed-in student, consent, explicit confirmation and agreement. Model output cannot by itself perform the HTTP submission. [Credential storage](../../backend/internal/auth/platonus_session.go#L153) · [Export projection](../../backend/internal/me/me.go#L80) · [Certificate publication](../../backend/internal/portfolio/certfiles.go#L722) · [Chat tool dispatch](../../backend/internal/chat/chat.go#L193) · [Submission](../../backend/internal/platonus/live/cert.go#L391)
- **Transactions, capabilities and logs.** Points redemption locks reward and wallet in one transaction. Signed webhook bytes and stored operation IDs are separate controls from positive settlement verification. Printed files have link expiry, fresh file/role checks, attachment disposition, fixed MIME, sandbox CSP and no-store headers. The default push sender checks destination addresses and disables redirects. Platonus’s public HTTP logging generally records an error class. The Go panic logger records the actual URL path, so path-based capabilities can enter logs on panic. The checked-in nginx configs do not establish the deployed access-log format or retention. No actual log, token, key or student record was inspected. [Points](../../backend/internal/points/rewards.go#L148) · [Webhook verification](../../backend/internal/cafe/pay.go#L477) · [File delivery](../../backend/internal/printshop/files.go#L579) · [Push destination](../../backend/internal/webpush/send.go#L57) · [Error logging](../../backend/internal/server/server.go#L54) · [Host proxy](../../docker/nginx.host.conf#L102)

## Comparison with earlier reviews and equivalent projects

The earlier security review found recursion/loop failures in PDF processing, delivery and ownership weaknesses, and survey privacy issues. The fork retains the historical fixes for cyclic references. Its separate memory-budget concern is now a source-confirmed missing bound, with no current process-crash experiment. The earlier open survey findings still apply. The sensitive feedback/moderator question is now source-confirmed through the actual queue projection, access rules and student-facing copy. The positive payment-amount and manual-refund findings still apply. The earlier report’s counts and successful robustness run describe its older checkout. They cannot establish security of newer reader, identity, Platonus or WhatsApp paths. The November 14 inventory measured product parity. The November 30 WhatsApp audit measured specific bot behavior. Neither substitutes for browser-account isolation or merchant reconciliation. [November security review](../reviews/security-2026-11.md) · [November 30 bot review](WHATSAPP_BOT_AUDIT_2026-11-30.md)

| Peer design | Specific implication for SIVA |
| --- | --- |
| Moodle grants roles within an explicit context. Open edX likewise distinguishes course-team access and separately assigned moderation rights. | Recheck both institution and recipient at every sensitive complaint action. Assigning a general moderator should not silently confer complaint access across institutions. [Moodle roles and contexts](https://docs.moodle.org/503/en/Roles_and_permissions) · [Open edX course-team roles](https://docs.openedx.org/en/ulmo/educators/references/course_development/course_team_roles.html) |
| Canvas exposes answer visibility as a policy with attempt and time boundaries. | Encode the educator’s reveal/clone policy once and apply it to play, retry, clone, assignment and media views. Existing owner-only answer-key storage does not decide whether players may make an answer-bearing copy. [Canvas quiz settings](https://developerdocs.instructure.com/services/canvas/resources/quizzes) |
| Moodle documents feedback identity, submission notifications and results visibility as distinct controls. | State which people can see text, when statistics are released and what identity evidence a database operator can still correlate. [Moodle feedback settings](https://docs.moodle.org/503/en/Feedback_settings) |
| Stripe documents persisted outcomes and parameter matching for repeated idempotency keys. | For university applications and refunds, store the attempted operation and its verified/unknown outcome durably. Compare replay parameters and return a meaningful terminal result after recovery. This is a reference design for the adapter, not a claim about Kaspi or Platonus guarantees. [Stripe idempotent requests](https://docs.stripe.com/api/idempotent_requests) |

## Coverage and verification

The read-only route generator at commit `43c494e9` produced a byte-for-byte match with the tracked inventory of **589 registrations**, including one fallback, 228 GETs, 267 POSTs, 45 DELETEs, 26 PUTs and 22 PATCHes. The route table is the per-entry caller, validation, rate and feature ledger. Counts describe source discovery. They do not imply that 589 requests were sent or 589 object-ownership decisions were exercised. [Exact method/path inventory](../SECURITY.md) · [Inventory generator](../../backend/internal/server/inventory.go#L32)

| Area | Additional source/fixture evidence | Boundary of this review |
| --- | --- | --- |
| Auth, public config, accounts, admin, console, verification, student card, university staff, Google/Telegram | Session, revocation, OAuth link/unlink, verified identity and mutable profile, write guard, exports, console scopes and changing staff assignments. [Role tests](../../backend/internal/server/console_test.go#L44) · [Deletion fixtures](../../backend/internal/server/deletion_test.go#L81) | No account sign-in, provider exchange, private account or staff operation in production. |
| Surveys, feedback, wellbeing, dean dashboard, complaint photos | RLS/role predicates, anonymous storage and aggregate views, staff-transfer check, hold queue and deletion. [Survey results](../../backend/internal/surveys/results.go#L125) · [Dean scope and suppression tests](../../backend/internal/deandash/deandash_test.go#L279) | Survey inference requires the specified observations. No report of a person being identified. |
| Events, fairs, employers/jobs, applications, ambassadors, mentors, clubs and groups | Object scoping in employer applications, exhibitor sharing choices, club membership reads, staff event aggregate fixtures, verified group reviewers. [Employer isolation](../../backend/internal/b2b/b2b_test.go#L425) · [Fairs](../../backend/internal/fairs/fairs.go#L584) · [Clubs](../../backend/internal/clubs/clubs.go#L745) · [Event privacy](../../backend/internal/events/privacy_test.go#L13) · [Group verification](../../backend/internal/groups/verifyreq.go#L35) | Reviewed policies, selected SQL/handlers and fixture intent. No exhaustive cross-tenant execution, event registration or invitation. |
| Markets, lost and found, roommates, course Q&A, campus, map, moderation and subject reviews | Age/contact and resource predicates, moderation queue kinds, public projections, optional consent and member controls. [Market tests](../../backend/internal/market/market_test.go#L434) · [Community isolation](../../backend/internal/community/community_test.go#L440) · [Map reports](../../backend/internal/campusmap/campusmap_test.go#L194) · [Review anonymity](../../backend/internal/subjectreviews/subjectreviews_test.go#L367) | Self-declared age/gender and institutional affiliation remain product boundaries. The historical moderator self-decision item is distinct from the closed queue-only guard. |
| Quiz, guests, live sockets, homework, exam simulator, notebook, reader, portfolio files and web AI | Reviewed parsing, answer visibility, revocation, media/caches, draft-only tool authority and account transitions. [Files and AI supplement](SITE_FILES_AI_REVIEW_2026-11-30.md) | Exam simulator disabled in observed config. New guest persistence was work in progress. No model request, parser stress test, upload or room creation. |
| Café, print, Kaspi, points, discounts, portfolios, document checklists, generic documents and Platonus | Reviewed public/signed capabilities, event confirmation, shop scoping and callbacks, retries, data retention and attested university routing. [Integration supplement](SITE_INTEGRATIONS_REVIEW_2026-11-30.md) · [Discount ownership fixture](../../backend/internal/discounts/discounts_test.go#L204) | No real merchants, receipts, student PDFs, claims, file downloads or provider writes. |
| Feeds and public content, alerts, assignments, opportunity/lesson reminders, KATU timetable, push, notification preferences, streaks, analytics, health, cron and WhatsApp | Reviewed source inventory, cron/dispatch scope and a selection of privacy fixtures. KATU source import, feed freshness and background delivery are covered by the operational review. WhatsApp machine routes and existing audits were cross-referenced. [Queue controls](../../backend/internal/notify/send.go#L444) · [Analytics scrubbing tests](../../backend/internal/analytics/analytics_test.go#L18) · [Operations review](site-audit-2026-11-30/backend-operations.md) · [Bot audit](WHATSAPP_BOT_AUDIT_2026-11-30.md) | No crawl, secret inspection, external message, scheduled task, or assertion about actual provider/cron delivery. |
| Frontend, hosting and dependency boundary | Checked the static shell, offline cache, private data stores, public config and policy/runtime drift. The CSP allows inline and evaluated scripts. This is reduced defense in depth. A working injection was not identified. [Frontend CSP](../../frontend/next.config.ts#L36) · [Service worker](../../frontend/public/sw.js#L138) · [Offline data](../../frontend/src/lib/offline.ts#L40) | No historical secret scan, dependency/SBOM analysis, runtime TLS verification, third-party infrastructure audit, browser penetration exercise or legal compliance opinion. |

Four existing pure regression checks ran against an isolated copy of `43c494e9` without a database or providers. `TestSessionToken` passed, as did `TestSuppressComplementary`, `TestBreakdownHidesQuestionWhenAnyGroupIsSmall` and `TestCanMove`. These check session-token handling, single-snapshot suppression and permitted document status transitions respectively. A role-lifetime test in an earlier DB-free selection skipped for lack of PostgreSQL. An initial attempt to verify the moving worktree encountered mismatched signatures in the concurrent WhatsApp implementation. The inventory and the four passing results above therefore refer to the isolated baseline. Core CI successes supplied by the parent review concern their respective jobs. The complete E2E suite was not reported green, and this security review did not run it.

### Per-route review ledger

Every link below names an exact route in the regenerated baseline. Its inventory entry gives declared callers, validation, rate limit and feature policy. The coverage for every entry is registration and policy verification. The findings and area table above identify where individual implementation paths, fixtures or frontend behavior received a deeper review. No traffic was sent to enumerate these paths.

<details>
<summary>Expand the complete catalog by configured feature (589 registrations)</summary>

**Core and always-mounted routes · 78**

- **ANY** [`/api/`](../SECURITY.md#L97)
- **GET** [`/api/admin/analytics`](../SECURITY.md#L144), [`/api/admin/audit`](../SECURITY.md#L145), [`/api/admin/campus-map/fixes`](../SECURITY.md#L149), [`/api/admin/content`](../SECURITY.md#L151), [`/api/admin/content/{id}`](../SECURITY.md#L152), [`/api/admin/dashboard`](../SECURITY.md#L153), [`/api/admin/export/{file}`](../SECURITY.md#L159), [`/api/admin/grants`](../SECURITY.md#L163), [`/api/admin/health`](../SECURITY.md#L164), [`/api/admin/queue`](../SECURITY.md#L176), [`/api/admin/reports`](../SECURITY.md#L177), [`/api/admin/summary`](../SECURITY.md#L178), [`/api/admin/system`](../SECURITY.md#L179), [`/api/admin/users`](../SECURITY.md#L181), [`/api/admin/users/{id}`](../SECURITY.md#L182), [`/api/admin/voice`](../SECURITY.md#L183), [`/api/campus-map/fixes`](../SECURITY.md#L201), [`/api/config`](../SECURITY.md#L211), [`/api/console/me`](../SECURITY.md#L215), [`/api/content`](../SECURITY.md#L221), [`/api/cron`](../SECURITY.md#L222), [`/api/cron/notify`](../SECURITY.md#L233), [`/api/discounts/checks`](../SECURITY.md#L237), [`/api/health`](../SECURITY.md#L271), [`/api/me`](../SECURITY.md#L284), [`/api/me/doc-checklists`](../SECURITY.md#L285), [`/api/me/export`](../SECURITY.md#L287), [`/api/me/inbox`](../SECURITY.md#L288), [`/api/me/notifications`](../SECURITY.md#L290), [`/api/me/opp-reminders`](../SECURITY.md#L291), [`/api/submissions/my`](../SECURITY.md#L363)
- **POST** [`/api/admin/content`](../SECURITY.md#L405), [`/api/admin/content/validate`](../SECURITY.md#L406), [`/api/admin/content/{id}/hide`](../SECURITY.md#L407), [`/api/admin/content/{id}/unhide`](../SECURITY.md#L408), [`/api/admin/grants`](../SECURITY.md#L424), [`/api/admin/grants/revoke`](../SECURITY.md#L425), [`/api/admin/queue/{id}/approve`](../SECURITY.md#L445), [`/api/admin/queue/{id}/reject`](../SECURITY.md#L446), [`/api/admin/reports/dismiss`](../SECURITY.md#L449), [`/api/admin/role`](../SECURITY.md#L450), [`/api/admin/users/{id}/block`](../SECURITY.md#L453), [`/api/admin/users/{id}/delete`](../SECURITY.md#L454), [`/api/admin/users/{id}/unblock`](../SECURITY.md#L455), [`/api/auth/email/login`](../SECURITY.md#L461), [`/api/auth/email/register`](../SECURITY.md#L462), [`/api/auth/email/resend`](../SECURITY.md#L463), [`/api/auth/email/reset/confirm`](../SECURITY.md#L464), [`/api/auth/email/reset/request`](../SECURITY.md#L465), [`/api/auth/email/verify`](../SECURITY.md#L466), [`/api/auth/logout`](../SECURITY.md#L467), [`/api/auth/telegram/webapp`](../SECURITY.md#L469), [`/api/auth/telegram/widget`](../SECURITY.md#L470), [`/api/campus-map/reports`](../SECURITY.md#L484), [`/api/chat`](../SECURITY.md#L491), [`/api/client-errors`](../SECURITY.md#L492), [`/api/discounts/{id}/check`](../SECURITY.md#L502), [`/api/events`](../SECURITY.md#L514), [`/api/me/consent`](../SECURITY.md#L564), [`/api/me/email`](../SECURITY.md#L567), [`/api/me/email/confirm`](../SECURITY.md#L568), [`/api/me/inbox/read`](../SECURITY.md#L569), [`/api/me/password`](../SECURITY.md#L570), [`/api/reports`](../SECURITY.md#L645), [`/api/submissions`](../SECURITY.md#L656), [`/api/telegram`](../SECURITY.md#L658)
- **PUT** [`/api/admin/content/{id}`](../SECURITY.md#L661), [`/api/me/doc-checklists/{key}`](../SECURITY.md#L672), [`/api/me/notifications`](../SECURITY.md#L674), [`/api/me/opp-reminders/{id}`](../SECURITY.md#L675)
- **PATCH** [`/api/admin/queue/{id}`](../SECURITY.md#L376), [`/api/me`](../SECURITY.md#L385)
- **DELETE** [`/api/admin/campus-map/fixes/{target}`](../SECURITY.md#L100), [`/api/admin/content/{id}`](../SECURITY.md#L102), [`/api/me`](../SECURITY.md#L121), [`/api/me/doc-checklists/{key}`](../SECURITY.md#L122), [`/api/me/opp-reminders/{id}`](../SECURITY.md#L124)

**alerts · 4**

- **GET** [`/api/me/saved-searches`](../SECURITY.md#L299)
- **POST** [`/api/me/saved-searches`](../SECURITY.md#L576)
- **PATCH** [`/api/me/saved-searches/{id}`](../SECURITY.md#L386)
- **DELETE** [`/api/me/saved-searches/{id}`](../SECURITY.md#L127)

**ambassador · 15**

- **GET** [`/api/admin/ambassadors`](../SECURITY.md#L143), [`/api/ambassador/application`](../SECURITY.md#L185), [`/api/ambassador/me`](../SECURITY.md#L186), [`/api/ambassador/rating`](../SECURITY.md#L189), [`/api/ambassador/stats`](../SECURITY.md#L190), [`/api/certificates/{code}`](../SECURITY.md#L206), [`/api/cron/ambassador`](../SECURITY.md#L223)
- **POST** [`/api/admin/ambassadors/expire`](../SECURITY.md#L393), [`/api/admin/ambassadors/{id}/certificate`](../SECURITY.md#L394), [`/api/admin/ambassadors/{id}/end`](../SECURITY.md#L395), [`/api/ambassador/apply`](../SECURITY.md#L456), [`/api/ambassador/pause`](../SECURITY.md#L458), [`/api/ambassador/renew`](../SECURITY.md#L459)
- **PATCH** [`/api/admin/ambassadors/{id}`](../SECURITY.md#L371)
- **DELETE** [`/api/ambassador/pause`](../SECURITY.md#L107)

**assignments · 3**

- **GET** [`/api/cron/tasks`](../SECURITY.md#L236)
- **PUT** [`/api/me/task-reminders/{key}`](../SECURITY.md#L676)
- **DELETE** [`/api/me/task-reminders/{key}`](../SECURITY.md#L128)

**b2b · 39**

- **GET** [`/api/admin/employers`](../SECURITY.md#L154), [`/api/admin/university-staff`](../SECURITY.md#L180), [`/api/announcements`](../SECURITY.md#L191), [`/api/applications/my`](../SECURITY.md#L192), [`/api/cron/b2b`](../SECURITY.md#L224), [`/api/employer/jobs`](../SECURITY.md#L240), [`/api/employer/jobs/{id}/applications`](../SECURITY.md#L241), [`/api/employer/me`](../SECURITY.md#L242), [`/api/employer/members`](../SECURITY.md#L243), [`/api/jobs`](../SECURITY.md#L272), [`/api/jobs/{id}`](../SECURITY.md#L273), [`/api/university/me`](../SECURITY.md#L366), [`/api/university/posts`](../SECURITY.md#L367), [`/api/university/stats`](../SECURITY.md#L368), [`/api/university/stats.csv`](../SECURITY.md#L369)
- **POST** [`/api/admin/employers/{id}/restore`](../SECURITY.md#L409), [`/api/admin/employers/{id}/suspend`](../SECURITY.md#L410), [`/api/admin/university-staff`](../SECURITY.md#L452), [`/api/applications/{id}/withdraw`](../SECURITY.md#L460), [`/api/employer/applications/{id}/status`](../SECURITY.md#L503), [`/api/employer/apply`](../SECURITY.md#L504), [`/api/employer/close`](../SECURITY.md#L505), [`/api/employer/invites`](../SECURITY.md#L506), [`/api/employer/jobs`](../SECURITY.md#L507), [`/api/employer/jobs/{id}/close`](../SECURITY.md#L508), [`/api/employer/jobs/{id}/extend`](../SECURITY.md#L509), [`/api/employer/join`](../SECURITY.md#L510), [`/api/employer/leave`](../SECURITY.md#L511), [`/api/employer/rules/accept`](../SECURITY.md#L512), [`/api/employer/transfer`](../SECURITY.md#L513), [`/api/jobs/{id}/apply`](../SECURITY.md#L550), [`/api/jobs/{id}/report`](../SECURITY.md#L551), [`/api/university/posts`](../SECURITY.md#L659)
- **PATCH** [`/api/employer/jobs/{id}`](../SECURITY.md#L378), [`/api/employer/me`](../SECURITY.md#L379), [`/api/university/posts/{id}`](../SECURITY.md#L392)
- **DELETE** [`/api/admin/university-staff/{userId}`](../SECURITY.md#L106), [`/api/employer/members/{userId}`](../SECURITY.md#L114), [`/api/university/posts/{id}`](../SECURITY.md#L142)

**cafe · 35**

- **GET** [`/api/admin/cafe/orders`](../SECURITY.md#L146), [`/api/admin/cafe/orders/{id}`](../SECURITY.md#L147), [`/api/admin/cafes`](../SECURITY.md#L148), [`/api/cafe/orders/mine`](../SECURITY.md#L195), [`/api/cafe/orders/{id}`](../SECURITY.md#L196), [`/api/cafe/staff/menu`](../SECURITY.md#L197), [`/api/cafe/staff/orders`](../SECURITY.md#L198), [`/api/cafes`](../SECURITY.md#L199), [`/api/cafes/{id}/menu`](../SECURITY.md#L200), [`/api/console/cafe/{id}/stats`](../SECURITY.md#L212)
- **POST** [`/api/admin/cafes`](../SECURITY.md#L396), [`/api/admin/cafes/{id}/kaspi/check`](../SECURITY.md#L397), [`/api/admin/cafes/{id}/kaspi/login/start`](../SECURITY.md#L398), [`/api/admin/cafes/{id}/kaspi/login/verify`](../SECURITY.md#L399), [`/api/admin/cafes/{id}/staff`](../SECURITY.md#L400), [`/api/cafe/kaspi/webhook`](../SECURITY.md#L471), [`/api/cafe/orders`](../SECURITY.md#L472), [`/api/cafe/orders/{id}/cancel`](../SECURITY.md#L473), [`/api/cafe/orders/{id}/pay`](../SECURITY.md#L474), [`/api/cafe/staff/menu/categories`](../SECURITY.md#L475), [`/api/cafe/staff/menu/items`](../SECURITY.md#L476), [`/api/cafe/staff/menu/items/{id}/availability`](../SECURITY.md#L477), [`/api/cafe/staff/orders/{id}/accept`](../SECURITY.md#L478), [`/api/cafe/staff/orders/{id}/decline`](../SECURITY.md#L479), [`/api/cafe/staff/orders/{id}/no-show`](../SECURITY.md#L480), [`/api/cafe/staff/orders/{id}/picked-up`](../SECURITY.md#L481), [`/api/cafe/staff/orders/{id}/ready`](../SECURITY.md#L482), [`/api/cafe/staff/orders/{id}/refunded`](../SECURITY.md#L483), [`/api/console/cafe/{id}/team`](../SECURITY.md#L497)
- **PUT** [`/api/admin/cafes/{id}`](../SECURITY.md#L660), [`/api/cafe/staff/menu/categories/{id}`](../SECURITY.md#L666), [`/api/cafe/staff/menu/items/{id}`](../SECURITY.md#L667)
- **DELETE** [`/api/admin/cafes/{id}/kaspi`](../SECURITY.md#L98), [`/api/admin/cafes/{id}/staff/{userId}`](../SECURITY.md#L99), [`/api/console/cafe/{id}/team/{userId}`](../SECURITY.md#L112)

**campus · 12**

- **GET** [`/api/campus/me`](../SECURITY.md#L202), [`/api/campus/posts`](../SECURITY.md#L203), [`/api/campus/posts/{id}`](../SECURITY.md#L204)
- **POST** [`/api/admin/campus/edit`](../SECURITY.md#L401), [`/api/admin/campus/moderate`](../SECURITY.md#L402), [`/api/campus/posts`](../SECURITY.md#L485), [`/api/campus/posts/{id}/answers`](../SECURITY.md#L486), [`/api/campus/posts/{id}/best`](../SECURITY.md#L487), [`/api/campus/posts/{id}/poll`](../SECURITY.md#L488), [`/api/campus/vote`](../SECURITY.md#L489)
- **DELETE** [`/api/campus/answers/{id}`](../SECURITY.md#L108), [`/api/campus/posts/{id}`](../SECURITY.md#L109)

**clubs · 16**

- **GET** [`/api/admin/clubs`](../SECURITY.md#L150), [`/api/clubs`](../SECURITY.md#L207), [`/api/clubs/my`](../SECURITY.md#L208), [`/api/clubs/{id}`](../SECURITY.md#L209), [`/api/clubs/{id}/members`](../SECURITY.md#L210)
- **POST** [`/api/admin/clubs`](../SECURITY.md#L403), [`/api/admin/clubs/{id}/admins`](../SECURITY.md#L404), [`/api/clubs/leader-applications`](../SECURITY.md#L493), [`/api/clubs/{id}/join`](../SECURITY.md#L494), [`/api/clubs/{id}/posts`](../SECURITY.md#L495), [`/api/clubs/{id}/requests/{userId}`](../SECURITY.md#L496)
- **PATCH** [`/api/admin/clubs/{id}`](../SECURITY.md#L372), [`/api/clubs/{id}`](../SECURITY.md#L377)
- **DELETE** [`/api/admin/clubs/{id}/admins/{userId}`](../SECURITY.md#L101), [`/api/clubs/{id}/join`](../SECURITY.md#L110), [`/api/clubs/{id}/members/{userId}`](../SECURITY.md#L111)

**courseqa · 10**

- **GET** [`/api/qa/questions`](../SECURITY.md#L325), [`/api/qa/questions/{id}`](../SECURITY.md#L326)
- **POST** [`/api/admin/qa/moderate`](../SECURITY.md#L443), [`/api/admin/qa/questions/{id}/lock`](../SECURITY.md#L444), [`/api/qa/questions`](../SECURITY.md#L618), [`/api/qa/questions/{id}/accept`](../SECURITY.md#L619), [`/api/qa/questions/{id}/answers`](../SECURITY.md#L620), [`/api/qa/vote`](../SECURITY.md#L621)
- **DELETE** [`/api/qa/answers/{id}`](../SECURITY.md#L135), [`/api/qa/questions/{id}`](../SECURITY.md#L136)

**deandash · 2**

- **GET** [`/api/console/university/dashboard`](../SECURITY.md#L217), [`/api/console/university/dashboard.csv`](../SECURITY.md#L218)

**docreq · 7**

- **GET** [`/api/console/doc-requests`](../SECURITY.md#L213), [`/api/console/doc-types`](../SECURITY.md#L214), [`/api/me/doc-requests`](../SECURITY.md#L286)
- **POST** [`/api/console/doc-requests/{id}`](../SECURITY.md#L498), [`/api/me/doc-requests`](../SECURITY.md#L565), [`/api/me/doc-requests/{id}/cancel`](../SECURITY.md#L566)
- **PUT** [`/api/console/doc-types`](../SECURITY.md#L668)

**events · 24**

- **GET** [`/api/cron/events`](../SECURITY.md#L225), [`/api/events`](../SECURITY.md#L244), [`/api/events/manage`](../SECURITY.md#L245), [`/api/events/my`](../SECURITY.md#L246), [`/api/events/my/attendance`](../SECURITY.md#L247), [`/api/events/{id}`](../SECURITY.md#L248), [`/api/events/{id}/attendees`](../SECURITY.md#L249), [`/api/events/{id}/attendees.csv`](../SECURITY.md#L250), [`/api/events/{id}/checkin/live`](../SECURITY.md#L251), [`/api/events/{id}/feedback`](../SECURITY.md#L253), [`/api/events/{id}/ics`](../SECURITY.md#L254), [`/api/events/{id}/regs`](../SECURITY.md#L256)
- **POST** [`/api/events/checkin`](../SECURITY.md#L516), [`/api/events/checkin/claim`](../SECURITY.md#L517), [`/api/events/create`](../SECURITY.md#L518), [`/api/events/{id}/checkin/manual`](../SECURITY.md#L519), [`/api/events/{id}/checkin/revoke`](../SECURITY.md#L520), [`/api/events/{id}/checkin/start`](../SECURITY.md#L521), [`/api/events/{id}/feedback`](../SECURITY.md#L523), [`/api/events/{id}/finish`](../SECURITY.md#L524), [`/api/events/{id}/register`](../SECURITY.md#L525), [`/api/events/{id}/teams`](../SECURITY.md#L526)
- **PATCH** [`/api/events/{id}`](../SECURITY.md#L380)
- **DELETE** [`/api/events/{id}/register`](../SECURITY.md#L116)

**examsim · 30**

- **GET** [`/api/admin/exam/forms`](../SECURITY.md#L155), [`/api/admin/exam/forms/{id}`](../SECURITY.md#L156), [`/api/admin/exam/forms/{id}/items`](../SECURITY.md#L157), [`/api/admin/exam/imports/{id}`](../SECURITY.md#L158), [`/api/cron/exam`](../SECURITY.md#L226), [`/api/exam/attempts`](../SECURITY.md#L257), [`/api/exam/attempts/{id}`](../SECURITY.md#L258), [`/api/exam/attempts/{id}/result`](../SECURITY.md#L259), [`/api/exam/attempts/{id}/review`](../SECURITY.md#L260), [`/api/exam/attempts/{id}/review/items/{itemId}`](../SECURITY.md#L261), [`/api/exam/catalog`](../SECURITY.md#L262), [`/api/exam/forms/{id}`](../SECURITY.md#L263), [`/api/exam/runs/{runId}/content`](../SECURITY.md#L264)
- **POST** [`/api/admin/exam/forms/{id}/archive`](../SECURITY.md#L411), [`/api/admin/exam/forms/{id}/publish`](../SECURITY.md#L412), [`/api/admin/exam/forms/{id}/validate`](../SECURITY.md#L413), [`/api/admin/exam/imports`](../SECURITY.md#L414), [`/api/admin/exam/items/{id}/errata`](../SECURITY.md#L415), [`/api/admin/exam/items/{id}/flag`](../SECURITY.md#L416), [`/api/admin/exam/items/{id}/key-check`](../SECURITY.md#L417), [`/api/exam/attempts/{id}/abandon`](../SECURITY.md#L527), [`/api/exam/attempts/{id}/finish`](../SECURITY.md#L528), [`/api/exam/attempts/{id}/sync`](../SECURITY.md#L529), [`/api/exam/attempts/{id}/takeover`](../SECURITY.md#L530), [`/api/exam/forms/{id}/attempts`](../SECURITY.md#L531), [`/api/exam/runs/{runId}/start`](../SECURITY.md#L532), [`/api/exam/runs/{runId}/submit`](../SECURITY.md#L533)
- **PATCH** [`/api/admin/exam/items/{id}`](../SECURITY.md#L373), [`/api/admin/exams/{code}`](../SECURITY.md#L374), [`/api/exam/attempts/{id}/settings`](../SECURITY.md#L381)

**fairs · 8**

- **GET** [`/api/cron/fairs`](../SECURITY.md#L227), [`/api/employer/fairs`](../SECURITY.md#L238), [`/api/employer/fairs/{id}/checkins`](../SECURITY.md#L239), [`/api/events/{id}/exhibitors`](../SECURITY.md#L252), [`/api/events/{id}/my-booths`](../SECURITY.md#L255)
- **POST** [`/api/events/booth-checkin`](../SECURITY.md#L515), [`/api/events/{id}/exhibitors`](../SECURITY.md#L522)
- **DELETE** [`/api/events/{id}/exhibitors/{employerId}`](../SECURITY.md#L115)

**feedback · 16**

- **GET** [`/api/admin/feedback/recipients`](../SECURITY.md#L160), [`/api/cron/feedback`](../SECURITY.md#L228), [`/api/feedback/mine`](../SECURITY.md#L265), [`/api/feedback/photos/{name}`](../SECURITY.md#L266), [`/api/feedback/recipients`](../SECURITY.md#L267), [`/api/staff/feedback`](../SECURITY.md#L354), [`/api/staff/feedback/{id}`](../SECURITY.md#L355)
- **POST** [`/api/admin/feedback/recipients`](../SECURITY.md#L418), [`/api/feedback/lookup`](../SECURITY.md#L534), [`/api/feedback/tickets`](../SECURITY.md#L535), [`/api/feedback/tickets/{id}/messages`](../SECURITY.md#L536), [`/api/feedback/tickets/{id}/read`](../SECURITY.md#L537), [`/api/staff/feedback/{id}/reply`](../SECURITY.md#L651), [`/api/staff/feedback/{id}/status`](../SECURITY.md#L652)
- **PUT** [`/api/admin/feedback/recipients/{id}/staff`](../SECURITY.md#L662)
- **PATCH** [`/api/admin/feedback/recipients/{id}`](../SECURITY.md#L375)

**feeds · 7**

- **GET** [`/api/admin/feeds`](../SECURITY.md#L161), [`/api/admin/feeds/items`](../SECURITY.md#L162)
- **POST** [`/api/admin/feeds/items/bulk`](../SECURITY.md#L419), [`/api/admin/feeds/items/{id}/category`](../SECURITY.md#L420), [`/api/admin/feeds/items/{id}/unpublish`](../SECURITY.md#L421), [`/api/admin/feeds/reclassify`](../SECURITY.md#L422), [`/api/admin/feeds/sources/{id}`](../SECURITY.md#L423)

**google · 3**

- **GET** [`/api/auth/google/callback`](../SECURITY.md#L193), [`/api/auth/google/start`](../SECURITY.md#L194)
- **DELETE** [`/api/me/google`](../SECURITY.md#L123)

**groups · 16**

- **GET** [`/api/groups/mine`](../SECURITY.md#L268), [`/api/groups/{id}`](../SECURITY.md#L269)
- **POST** [`/api/groups`](../SECURITY.md#L538), [`/api/groups/join`](../SECURITY.md#L539), [`/api/groups/{id}/broadcasts`](../SECURITY.md#L540), [`/api/groups/{id}/broadcasts/{bid}/vote`](../SECURITY.md#L541), [`/api/groups/{id}/code`](../SECURITY.md#L542), [`/api/groups/{id}/entries`](../SECURITY.md#L543), [`/api/groups/{id}/leave`](../SECURITY.md#L544), [`/api/groups/{id}/starosta`](../SECURITY.md#L545)
- **PUT** [`/api/groups/{id}/entries/{entryId}/overrides/{date}`](../SECURITY.md#L669)
- **PATCH** [`/api/groups/{id}`](../SECURITY.md#L382), [`/api/groups/{id}/entries/{entryId}`](../SECURITY.md#L383)
- **DELETE** [`/api/groups/{id}/entries/{entryId}`](../SECURITY.md#L117), [`/api/groups/{id}/entries/{entryId}/overrides/{date}`](../SECURITY.md#L118), [`/api/groups/{id}/members/{userId}`](../SECURITY.md#L119)

**groups+verify · 1**

- **GET** [`/api/groups/{id}/verifications`](../SECURITY.md#L270)

**katu_timetable · 6**

- **GET** [`/api/admin/katu-timetable`](../SECURITY.md#L165), [`/api/cron/katu-timetable`](../SECURITY.md#L229), [`/api/katu-timetable/catalog`](../SECURITY.md#L274)
- **POST** [`/api/admin/katu-timetable/import`](../SECURITY.md#L426)
- **PUT** [`/api/katu-timetable/follow`](../SECURITY.md#L670), [`/api/katu-timetable/subgroup`](../SECURITY.md#L671)

**lostfound · 11**

- **GET** [`/api/lostfound/mine`](../SECURITY.md#L275), [`/api/lostfound/photos/{name}`](../SECURITY.md#L276), [`/api/lostfound/posts`](../SECURITY.md#L277), [`/api/lostfound/posts/{id}`](../SECURITY.md#L278)
- **POST** [`/api/admin/lostfound/moderate`](../SECURITY.md#L427), [`/api/lostfound/claims/{id}/decide`](../SECURITY.md#L552), [`/api/lostfound/claims/{id}/returned`](../SECURITY.md#L553), [`/api/lostfound/photos`](../SECURITY.md#L554), [`/api/lostfound/posts`](../SECURITY.md#L555), [`/api/lostfound/posts/{id}/claims`](../SECURITY.md#L556), [`/api/lostfound/posts/{id}/close`](../SECURITY.md#L557)

**market · 19**

- **GET** [`/api/admin/market/items`](../SECURITY.md#L166), [`/api/cron/market`](../SECURITY.md#L231), [`/api/market/items`](../SECURITY.md#L279), [`/api/market/items/{id}`](../SECURITY.md#L280), [`/api/market/me`](../SECURITY.md#L281), [`/api/market/mine`](../SECURITY.md#L282), [`/api/market/photos/{name}`](../SECURITY.md#L283)
- **POST** [`/api/admin/market/bans`](../SECURITY.md#L428), [`/api/admin/market/items/{id}/hide`](../SECURITY.md#L429), [`/api/admin/market/items/{id}/restore`](../SECURITY.md#L430), [`/api/market/items`](../SECURITY.md#L558), [`/api/market/items/{id}/extend`](../SECURITY.md#L559), [`/api/market/items/{id}/given`](../SECURITY.md#L560), [`/api/market/items/{id}/report`](../SECURITY.md#L561), [`/api/market/photos`](../SECURITY.md#L562), [`/api/market/rules/accept`](../SECURITY.md#L563)
- **PATCH** [`/api/market/items/{id}`](../SECURITY.md#L384)
- **DELETE** [`/api/admin/market/bans/{userId}`](../SECURITY.md#L103), [`/api/market/items/{id}`](../SECURITY.md#L120)

**mentors · 21**

- **GET** [`/api/admin/mentors`](../SECURITY.md#L167), [`/api/admin/mentors/pairs`](../SECURITY.md#L168), [`/api/admin/mentors/requests/{id}/candidates`](../SECURITY.md#L169), [`/api/ambassador/mentors`](../SECURITY.md#L187), [`/api/ambassador/mentors/requests/{id}/candidates`](../SECURITY.md#L188), [`/api/cron/mentors`](../SECURITY.md#L232), [`/api/mentors/me`](../SECURITY.md#L302), [`/api/mentors/pairs`](../SECURITY.md#L303), [`/api/mentors/summary`](../SECURITY.md#L304)
- **POST** [`/api/admin/mentors/match`](../SECURITY.md#L431), [`/api/admin/mentors/pairs/{id}/end`](../SECURITY.md#L432), [`/api/admin/mentors/{userId}/status`](../SECURITY.md#L433), [`/api/ambassador/mentors/match`](../SECURITY.md#L457), [`/api/mentors/apply`](../SECURITY.md#L582), [`/api/mentors/pairs/{id}/checkin`](../SECURITY.md#L583), [`/api/mentors/pairs/{id}/end`](../SECURITY.md#L584), [`/api/mentors/pairs/{id}/report`](../SECURITY.md#L585), [`/api/mentors/pairs/{id}/score`](../SECURITY.md#L586), [`/api/mentors/requests`](../SECURITY.md#L587), [`/api/mentors/requests/close`](../SECURITY.md#L588)
- **PATCH** [`/api/mentors/me`](../SECURITY.md#L387)

**notebook · 7**

- **GET** [`/api/notebook/books/{book}`](../SECURITY.md#L305), [`/api/notebook/uploads`](../SECURITY.md#L306), [`/api/notebook/uploads/{id}/file`](../SECURITY.md#L307)
- **POST** [`/api/notebook/ask`](../SECURITY.md#L589), [`/api/notebook/study`](../SECURITY.md#L590), [`/api/notebook/uploads`](../SECURITY.md#L591)
- **DELETE** [`/api/notebook/uploads/{id}`](../SECURITY.md#L131)

**platonus · 13**

- **GET** [`/api/cron/platonus`](../SECURITY.md#L234), [`/api/me/platonus`](../SECURITY.md#L292), [`/api/me/platonus/certificates`](../SECURITY.md#L293), [`/api/me/platonus/certificates/{id}/pdf`](../SECURITY.md#L294), [`/api/me/platonus/data`](../SECURITY.md#L295), [`/api/me/platonus/gradebook`](../SECURITY.md#L296), [`/api/me/platonus/regions`](../SECURITY.md#L297), [`/api/me/platonus/services`](../SECURITY.md#L298)
- **POST** [`/api/auth/platonus`](../SECURITY.md#L468), [`/api/me/platonus`](../SECURITY.md#L571), [`/api/me/platonus/certificates`](../SECURITY.md#L572), [`/api/me/platonus/sync`](../SECURITY.md#L573)
- **DELETE** [`/api/me/platonus`](../SECURITY.md#L125)

**points · 18**

- **GET** [`/api/admin/points/redemptions`](../SECURITY.md#L170), [`/api/admin/points/rewards`](../SECURITY.md#L171), [`/api/admin/points/users/{userId}`](../SECURITY.md#L172), [`/api/points/leaderboard`](../SECURITY.md#L309), [`/api/points/me`](../SECURITY.md#L310), [`/api/points/redemptions`](../SECURITY.md#L311), [`/api/points/rewards`](../SECURITY.md#L312)
- **POST** [`/api/admin/points/redemptions/{id}/approve`](../SECURITY.md#L434), [`/api/admin/points/redemptions/{id}/reject`](../SECURITY.md#L435), [`/api/admin/points/rewards`](../SECURITY.md#L436), [`/api/admin/points/users/{userId}/adjust`](../SECURITY.md#L437), [`/api/points/claim`](../SECURITY.md#L592), [`/api/points/daily`](../SECURITY.md#L593), [`/api/points/freeze`](../SECURITY.md#L594), [`/api/points/guest`](../SECURITY.md#L595), [`/api/points/redeem`](../SECURITY.md#L597)
- **PUT** [`/api/admin/points/rewards/{id}`](../SECURITY.md#L663)
- **PATCH** [`/api/points/settings`](../SECURITY.md#L388)

**portfolio · 11**

- **GET** [`/api/p/{slug}`](../SECURITY.md#L308), [`/api/portfolio/certificates`](../SECURITY.md#L313), [`/api/portfolio/files/{name}`](../SECURITY.md#L314), [`/api/portfolio/me`](../SECURITY.md#L315)
- **POST** [`/api/portfolio/certificates`](../SECURITY.md#L598), [`/api/portfolio/slug`](../SECURITY.md#L599)
- **PUT** [`/api/portfolio/items`](../SECURITY.md#L678)
- **PATCH** [`/api/portfolio/certificates/{id}`](../SECURITY.md#L390), [`/api/portfolio/settings`](../SECURITY.md#L391)
- **DELETE** [`/api/portfolio/certificates/{id}`](../SECURITY.md#L132), [`/api/portfolio/items`](../SECURITY.md#L133)

**print · 44**

- **GET** [`/api/admin/print/jobs`](../SECURITY.md#L173), [`/api/admin/print/jobs/{id}`](../SECURITY.md#L174), [`/api/admin/print/shops`](../SECURITY.md#L175), [`/api/console/print/{id}/stats`](../SECURITY.md#L216), [`/api/print/files/{id}`](../SECURITY.md#L316), [`/api/print/jobs/mine`](../SECURITY.md#L317), [`/api/print/jobs/{id}`](../SECURITY.md#L318), [`/api/print/shops`](../SECURITY.md#L319), [`/api/print/shops/{id}`](../SECURITY.md#L320), [`/api/print/staff/catalog`](../SECURITY.md#L321), [`/api/print/staff/jobs`](../SECURITY.md#L322), [`/api/print/staff/lookup`](../SECURITY.md#L323), [`/api/print/staff/report`](../SECURITY.md#L324)
- **POST** [`/api/admin/print/shops`](../SECURITY.md#L438), [`/api/admin/print/shops/{id}/kaspi/check`](../SECURITY.md#L439), [`/api/admin/print/shops/{id}/kaspi/login/start`](../SECURITY.md#L440), [`/api/admin/print/shops/{id}/kaspi/login/verify`](../SECURITY.md#L441), [`/api/admin/print/shops/{id}/staff`](../SECURITY.md#L442), [`/api/console/print/{id}/team`](../SECURITY.md#L499), [`/api/print/estimate`](../SECURITY.md#L600), [`/api/print/jobs`](../SECURITY.md#L601), [`/api/print/jobs/{id}/cancel`](../SECURITY.md#L602), [`/api/print/jobs/{id}/pay`](../SECURITY.md#L603), [`/api/print/jobs/{id}/price`](../SECURITY.md#L604), [`/api/print/quote`](../SECURITY.md#L605), [`/api/print/staff/goods`](../SECURITY.md#L606), [`/api/print/staff/goods/{id}/stock`](../SECURITY.md#L607), [`/api/print/staff/jobs/bulk`](../SECURITY.md#L608), [`/api/print/staff/jobs/{id}/decline`](../SECURITY.md#L609), [`/api/print/staff/jobs/{id}/no-show`](../SECURITY.md#L610), [`/api/print/staff/jobs/{id}/picked-up`](../SECURITY.md#L611), [`/api/print/staff/jobs/{id}/price`](../SECURITY.md#L612), [`/api/print/staff/jobs/{id}/printing`](../SECURITY.md#L613), [`/api/print/staff/jobs/{id}/ready`](../SECURITY.md#L614), [`/api/print/staff/jobs/{id}/refunded`](../SECURITY.md#L615), [`/api/print/staff/services`](../SECURITY.md#L616), [`/api/print/uploads`](../SECURITY.md#L617)
- **PUT** [`/api/admin/print/shops/{id}`](../SECURITY.md#L664), [`/api/print/staff/goods/{id}`](../SECURITY.md#L679), [`/api/print/staff/services/{id}`](../SECURITY.md#L680)
- **DELETE** [`/api/admin/print/shops/{id}/kaspi`](../SECURITY.md#L104), [`/api/admin/print/shops/{id}/staff/{userId}`](../SECURITY.md#L105), [`/api/console/print/{id}/team/{userId}`](../SECURITY.md#L113), [`/api/print/uploads/{id}`](../SECURITY.md#L134)

**quiz · 39**

- **GET** [`/api/quiz/attempts`](../SECURITY.md#L327), [`/api/quiz/attempts/{id}`](../SECURITY.md#L328), [`/api/quiz/attempts/{id}/retry`](../SECURITY.md#L329), [`/api/quiz/generate/usage`](../SECURITY.md#L330), [`/api/quiz/guest/{code}`](../SECURITY.md#L331), [`/api/quiz/import/draft/{code}`](../SECURITY.md#L335), [`/api/quiz/import/template.xlsx`](../SECURITY.md#L336), [`/api/quiz/live/history`](../SECURITY.md#L337), [`/api/quiz/live/sessions/{code}`](../SECURITY.md#L338), [`/api/quiz/live/ws`](../SECURITY.md#L339), [`/api/quiz/media/{name}`](../SECURITY.md#L340), [`/api/quiz/mine`](../SECURITY.md#L341), [`/api/quiz/quizzes`](../SECURITY.md#L342), [`/api/quiz/quizzes/{id}`](../SECURITY.md#L343), [`/api/quiz/quizzes/{id}/play`](../SECURITY.md#L344), [`/api/quiz/quizzes/{id}/stats`](../SECURITY.md#L345), [`/api/quiz/s/{code}`](../SECURITY.md#L346), [`/api/quiz/s/{code}/meta`](../SECURITY.md#L347)
- **POST** [`/api/admin/quiz/quizzes/{id}/hide`](../SECURITY.md#L447), [`/api/admin/quiz/quizzes/{id}/restore`](../SECURITY.md#L448), [`/api/quiz/generate/cards-from-files`](../SECURITY.md#L623), [`/api/quiz/generate/from-files`](../SECURITY.md#L624), [`/api/quiz/generate/from-text`](../SECURITY.md#L625), [`/api/quiz/guest/{code}/attempts`](../SECURITY.md#L627), [`/api/quiz/guest/{code}/feedback`](../SECURITY.md#L628), [`/api/quiz/import/ready`](../SECURITY.md#L631), [`/api/quiz/import/xlsx`](../SECURITY.md#L632), [`/api/quiz/live/join`](../SECURITY.md#L633), [`/api/quiz/live/sessions`](../SECURITY.md#L634), [`/api/quiz/live/sessions/{code}/host-token`](../SECURITY.md#L635), [`/api/quiz/media`](../SECURITY.md#L636), [`/api/quiz/quizzes`](../SECURITY.md#L637), [`/api/quiz/quizzes/{id}/attempts`](../SECURITY.md#L638), [`/api/quiz/quizzes/{id}/clone`](../SECURITY.md#L639), [`/api/quiz/quizzes/{id}/feedback`](../SECURITY.md#L640), [`/api/quiz/quizzes/{id}/share/reset`](../SECURITY.md#L642), [`/api/quiz/s/{code}/clone`](../SECURITY.md#L643)
- **PUT** [`/api/quiz/quizzes/{id}`](../SECURITY.md#L681)
- **DELETE** [`/api/quiz/quizzes/{id}`](../SECURITY.md#L138)

**quiz+quizhw · 7**

- **GET** [`/api/quiz/homework/mine`](../SECURITY.md#L332), [`/api/quiz/homework/{id}/report`](../SECURITY.md#L333), [`/api/quiz/hw/{code}`](../SECURITY.md#L334)
- **POST** [`/api/quiz/hw/{code}/attempts`](../SECURITY.md#L629), [`/api/quiz/hw/{code}/join`](../SECURITY.md#L630), [`/api/quiz/quizzes/{id}/homework`](../SECURITY.md#L641)
- **DELETE** [`/api/quiz/homework/{id}`](../SECURITY.md#L137)

**quiz, studyai · 2**

- **POST** [`/api/quiz/attempts/{id}/explain`](../SECURITY.md#L622), [`/api/quiz/generate/study-from-files`](../SECURITY.md#L626)

**reader · 5**

- **GET** [`/api/reader/books`](../SECURITY.md#L348), [`/api/reader/books/{file}`](../SECURITY.md#L349)
- **POST** [`/api/reader/books/{file}/sync`](../SECURITY.md#L644)
- **PUT** [`/api/reader/books/{file}/progress`](../SECURITY.md#L682)
- **DELETE** [`/api/reader/books/{file}/annotations/{id}`](../SECURITY.md#L139)

**roommates · 10**

- **GET** [`/api/roommates/listings`](../SECURITY.md#L350), [`/api/roommates/listings/{id}`](../SECURITY.md#L351), [`/api/roommates/me`](../SECURITY.md#L352), [`/api/roommates/requests`](../SECURITY.md#L353)
- **POST** [`/api/admin/roommates/moderate`](../SECURITY.md#L451), [`/api/roommates/gender`](../SECURITY.md#L646), [`/api/roommates/listings`](../SECURITY.md#L647), [`/api/roommates/listings/{id}/close`](../SECURITY.md#L648), [`/api/roommates/listings/{id}/requests`](../SECURITY.md#L649), [`/api/roommates/requests/{id}/decide`](../SECURITY.md#L650)

**streak · 3**

- **GET** [`/api/cron/streak`](../SECURITY.md#L235)
- **POST** [`/api/points/pause`](../SECURITY.md#L596)
- **PATCH** [`/api/points/streak`](../SECURITY.md#L389)

**subject_reviews · 4**

- **GET** [`/api/subject-reviews`](../SECURITY.md#L361), [`/api/subject-reviews/summary`](../SECURITY.md#L362)
- **PUT** [`/api/subject-reviews`](../SECURITY.md#L685)
- **DELETE** [`/api/subject-reviews`](../SECURITY.md#L141)

**surveys · 12**

- **GET** [`/api/staff/surveys`](../SECURITY.md#L356), [`/api/staff/surveys/{id}`](../SECURITY.md#L357), [`/api/staff/surveys/{id}/results`](../SECURITY.md#L358), [`/api/staff/surveys/{id}/results.csv`](../SECURITY.md#L359), [`/api/surveys`](../SECURITY.md#L364), [`/api/surveys/{id}`](../SECURITY.md#L365)
- **POST** [`/api/staff/surveys`](../SECURITY.md#L653), [`/api/staff/surveys/{id}/close`](../SECURITY.md#L654), [`/api/staff/surveys/{id}/publish`](../SECURITY.md#L655), [`/api/surveys/{id}/responses`](../SECURITY.md#L657)
- **PUT** [`/api/staff/surveys/{id}`](../SECURITY.md#L683)
- **DELETE** [`/api/staff/surveys/{id}`](../SECURITY.md#L140)

**verify · 12**

- **GET** [`/api/card/token`](../SECURITY.md#L205), [`/api/console/verifications`](../SECURITY.md#L219), [`/api/console/verifications/{id}/photo`](../SECURITY.md#L220), [`/api/me/verification`](../SECURITY.md#L300)
- **POST** [`/api/card/check`](../SECURITY.md#L490), [`/api/console/verifications/{id}`](../SECURITY.md#L500), [`/api/console/verifications/{id}/revoke`](../SECURITY.md#L501), [`/api/me/verification/email`](../SECURITY.md#L577), [`/api/me/verification/email/confirm`](../SECURITY.md#L578), [`/api/me/verification/request`](../SECURITY.md#L579), [`/api/me/verification/request/photo`](../SECURITY.md#L580)
- **DELETE** [`/api/me/verification/request`](../SECURITY.md#L129)

**webpush · 6**

- **GET** [`/api/cron/lessons`](../SECURITY.md#L230), [`/api/me/lesson-reminders`](../SECURITY.md#L289)
- **POST** [`/api/me/push`](../SECURITY.md#L574), [`/api/me/push/test`](../SECURITY.md#L575)
- **PUT** [`/api/me/lesson-reminders`](../SECURITY.md#L673)
- **DELETE** [`/api/me/push`](../SECURITY.md#L126)

**wellbeing · 3**

- **GET** [`/api/staff/wellbeing/contacts`](../SECURITY.md#L360), [`/api/wellbeing/contacts`](../SECURITY.md#L370)
- **PUT** [`/api/staff/wellbeing/contacts`](../SECURITY.md#L684)

**whatsapp · 6**

- **GET** [`/api/admin/whatsapp`](../SECURITY.md#L184)
- **POST** [`/api/internal/wa/gone`](../SECURITY.md#L546), [`/api/internal/wa/message`](../SECURITY.md#L547), [`/api/internal/wa/outbox`](../SECURITY.md#L548), [`/api/internal/wa/outbox/ack`](../SECURITY.md#L549)
- **PUT** [`/api/admin/whatsapp`](../SECURITY.md#L665)

**whatsapp_private · 4**

- **GET** [`/api/me/whatsapp`](../SECURITY.md#L301)
- **POST** [`/api/me/whatsapp/code`](../SECURITY.md#L581)
- **PUT** [`/api/me/whatsapp`](../SECURITY.md#L677)
- **DELETE** [`/api/me/whatsapp`](../SECURITY.md#L130)

</details>
