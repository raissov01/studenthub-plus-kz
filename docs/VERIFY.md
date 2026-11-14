# Verified student status and the live student card

`FEATURE_VERIFY` (on unless set to `off`). Code: `backend/internal/verify`, `frontend/src/lib/verify.ts`,
`frontend/src/components/views/verify.tsx`. Migration `20261114000200_student_verification.sql`.

## Paths (in the order the profile offers them)

1. **University Google account** (`google_workspace`): signing in with Google, or linking Google from settings,
   with an ID token that is fully verified (signature, iss, aud, exp, nonce) and has `email_verified = true`.
   The `hd` claim (Workspace domain) is read only from that token; without `hd` the verified email's domain counts,
   and when both exist they must belong to the same university. The university is the one whose domain list holds
   the domain. Each later Google sign-in with the same account renews the verification to the current academic
   year's end. After unlinking Google nothing renews it: it stays until `expires_at` and then runs out.
2. **Email code** (`email`): 6 digits to an address in the university's list, HMAC-stored, 15 minutes, 5 wrong
   tries delete the code; 5 codes per user per hour, 3 per address per hour, 60 s between codes, 10 checks per
   user per 10 minutes. One address verifies one account at a time.
3. **Dean's office / admin** (`manual`): a request, optionally with a student-ID photo (re-encoded JPEG, metadata
   dropped, private, deleted right after the decision). Admins review every university, `university_staff` their
   bound university, nobody their own request. Decisions go to the student through `notify` (moderation).
4. **Group starosta** (`starosta`): `verify.ExtraReviewer`, wired in `internal/server/glue_verify_starosta.go`
   (FEATURE_GROUPS and FEATURE_VERIFY). A starosta who holds a live verification for the group's university confirms
   the pending manual request of a member of that group naming the same university, through the same
   `POST /api/console/verifications/{id}`; the row becomes `method = 'starosta'`, `reviewer_id` = the starosta, audit
   action `student_verify_starosta_approve` / `_reject`. At most `verify.StarostaQuota` (60) confirmations per
   starosta per semester (`SemesterStart`: 1 September for September–January, 1 February otherwise; revoked ones still
   count), serialized by an advisory lock. The starosta never sees the student-ID photo. The group page shows the queue
   («Растау сұраулары», `GET /api/groups/{id}/verifications`). Admins see these rows in the console list
   (`method`, `reviewer`) and revoke any verified status: `POST /api/console/verifications/{id}/revoke {reason}`
   (audited `student_verify_revoke`, the student is told why).

## Domains

`verify.Domains` in `verify.go`; KazATU (`Сейфуллин университеті`): `kazatu.edu.kz`, `kazatu.kz` and their
subdomains (`stud.kazatu.edu.kz`), matched by labels. Other universities are empty until confirmed;
`VERIFY_DOMAINS_JSON={"University": ["domain"]}` adds or replaces lists without a deploy of code.

## Expiry and reminders

`expires_at` = the next 1 September 00:00 Almaty (the year after, when that is under 30 days away). The daily
`/api/cron` run sends one re-verify reminder 14 days before (`reminded_at`, notify key `verify-expiry:<id>`).

## Card

`GET /api/card/token`: `sc` + base64url(user id · 30-second window · HMAC[:12]); the QR holds `SITE_URL/v?t=…`
(the deal sheet adds `&d=<discount>`). Valid in windows W-1..W+1, expired from W+2; offline the card shows the
last token only until its window ends. Key: `CARD_TOKEN_SECRET` (32+ bytes); without it a key derived from
`SESSION_SECRET`, or a public development key when that is missing too, each logged as a warning.
`POST /api/card/check` is public (30/IP/min, 20/card/min) and answers `valid | expired | invalid`, the first name
with the surname's initial, the university and the verified flag — no photo, surname, email or IIN. Each check is
logged in `card_scans` (purpose `check | discount | event`) and is part of the student's data export. Organizers
can check a student in with the card: `POST /api/events/{id}/checkin/manual {"card": "sc…"}`.

## Badge, not a gate

`GET /api/me` has `studentVerified` and `verifiedUntil`. Marketplace items, roommate listings, lost & found /
roommate contact reveals, employer applications and fair visitor lists carry `studentVerified` (via the security
definer `app_student_verified(user)`). Nothing is blocked for unverified students yet: a hard gate would shut out
students whose university has no domain list and no reviewer, so it waits until those paths cover everyone.
