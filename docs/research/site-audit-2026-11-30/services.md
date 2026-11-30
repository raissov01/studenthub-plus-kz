# Student services and campus journeys

Read-only source review and public GET checks of student-facing work, opportunities, campus/community, and on-campus services on 2026-11-30. Public production endpoints included `/api/content`, `/api/events?limit=5`, `/api/cafes`, `/api/print/shops`, `/api/clubs`, `/api/market/items?university=all`, and `/api/campus/posts`. Anonymous route captures are available at `/home/midoriya/.cache/siva-site-ux-audit-2026-11-30/services.png` and `group-ru.png`. No user-specific listing, application, reservation, post, or order was made. Transaction completion and account-gated states remain unverified.

## Coverage

“Source reviewed” means implementation paths and local UI states were traced. It does not certify that a configured backend flow completed in production. Feature availability is the public production configuration, with `on` and `off` below reflecting that response.

| Surface | Route family | Production flag | Review state | Important bound |
|---|---|---:|---|---|
| Jobs, internships, grants, courses, events, discounts | `/jobs`, `/internships`, `/grants`, `/courses`, `/events`, `/discounts`, `/job/:id`, `/opportunity/:id` | Public config returned `events:on`; base feeds have no single matching flag | Source reviewed; `/api/content` GET verified | Response had 198 opportunities and 0 jobs. `/api/events?limit=5` returned 0 events. No listing or outbound application link opened. |
| My applications and saved items | `/applications`, `/saved`, `/alerts` | `alerts:on` | Source reviewed | Empty state, local follow-up details, and server-backed application status were traced. No account session or saved item was used. |
| Campus event registration, QR check-in, career fairs | `/event/:id`, `/checkin`, event sections | `events:on`, `fairs:on` | Source reviewed; public `/api/events?limit=5` verified empty | Registration, personal event list, and QR check-in not exercised. |
| Study group | `/group` | `groups:on` | Anonymous Russian production capture verified | Screen directs signed-out students to sign in before joining. Group data and membership not checked. |
| University news and campus feedback | `/campus`, `/feedback`, `/surveys` | `campus:on`, `feedback:on`, `surveys:on` | Source reviewed; public `/api/campus/posts` returned HTTP 401 | No account action or submission. |
| Clubs, mentors, ambassadors | `/clubs`, `/club?id=:id`, `/mentors`, `/ambassador` | `clubs:on`, `mentors:on`, `ambassador:on` | Public `/api/clubs` GET verified | API returned 49 active records, all with `recruiting:false`. Sampled records had `verified_at` 2026-11-05. Join/application states not browser-tested. |
| Lost and found, roommates, wellbeing | `/lostfound`, `/roommates`, `/wellbeing` | All `on` | Source reviewed | Listings, private contact routes, and submission states not exercised. |
| University services and documents | `/services`, `/certificates`, `/docs` | `docreq:off`; Platonus access separately enabled | Production `/services` and `/certificates` captures exist in parent set | Services screen links to map, nearby, documents, GPA, events. Generic document requests are off. No document requested. |
| Campus map | `/map`, `/map/near` | No feature switch in the inspected public response | Source reviewed | Map tiles, geolocation permission, and nearby behavior not exercised. |
| Give-away marketplace | `/market`, `/market/:id`, `/market/new`, `/market/mine` | `market:on` | Public `/api/market/items?university=all` GET verified empty | No listing, contact, reservation, or report action. Current public inventory was empty. |
| Café pre-order | `/cafe`, `/cafe?id=:cafe`, `/cafe/orders?id=:order` | `cafe:on` | Public `/api/cafes` GET verified demo-only; production `sampleShops:false` | Demo record is filtered from student list; intended coming-soon empty state appears. Checkout is unreachable without a live café. No order attempted. |
| Print/copy orders | `/print`, `/print?id=:shop`, `/print/jobs?id=:job` | `print:on` | Public `/api/print/shops` GET verified demo-only; production `sampleShops:false` | Demo record is filtered from student list; intended coming-soon empty state appears. Quote/upload is unreachable without a live shop. No order attempted. |
| Portfolio and points | `/portfolio`, `/points` | `portfolio:on`, `points:on` | Source reviewed | Account-gated publication and account data were not used. |
| Additional opportunity and campus categories | `/opportunities`, `/campus-life`, `/all` | Module switches from the public config | Production `/all` capture exists in the parent capture set; source reviewed | The catalogue is built from enabled modules, content, and available sections. Individual tiles are not proof that their task completes. |

The public feature response also returned `b2b:on`, `lostfound:on`, `roommates:on`, `wellbeing:on`, `verify:on`, and `feed:on`. It returned `examsim:off`, `docreq:off`, `deandash:off`, and `subject_reviews:off`. Public content had 198 opportunities, including grants, and zero jobs. Its most recent sampled items were posted 2026-11-27. Current results can change after the audit.

## Verified findings

### [P2] English UI falls back to Russian for feed content

**Where:** Feed-backed job and opportunity cards and details call `L()` for titles, descriptions, organisations, and requirement text. The app's i18n contract says feed content has Kazakh/Russian only and `L()` displays Russian for English users. The public site config and product context advertise a three-language UI. This leaves English-mode users reading Russian in the content where understanding eligibility, pay, location, deadlines, and employer instructions determines whether to act.

**Evidence:** [i18n contract](../../../frontend/src/lib/i18n/index.ts#L1) documents Russian fallback for API content. [Job detail](../../../frontend/src/components/views/detail.tsx#L122) renders pay, city, description, requirements, and source/contact data. [Opportunity card](../../../frontend/src/components/views/opps.tsx#L59) renders opportunity details and matching/qualification content. This is a documented implementation behavior, not a live example captured in English on a feed route.

**Fix:** Mark feed content with its actual language so assistive technology can pronounce it correctly, and tell English-mode users when the available text is Russian. Add English feed content where verified translations are available. Keep legal/employer-provided text in its original language and label it accurately.

### Service availability notes, not UI defects

**Café and print:** Production advertises both feature flags, but their public catalogue endpoints currently return only sample records. Public config says `sampleShops:false`; `liveShops()` removes demo entries before the student sees the list. The pages then show a coming-soon explanation and partner link. This is an actual service availability gap, while the empty-state handling is intentional and clear. No checkout attempt is needed or appropriate to establish the gap. Evidence: [shop filter](../../../frontend/src/lib/shops.ts#L17), [café/print empty state](../../../frontend/src/components/views/shops.tsx#L43), [production config parser](../../../frontend/src/lib/config.ts#L203).

**Market and events:** Public market browse returned zero items and the event endpoint returned zero events at audit time. Both APIs answered successfully, so these are empty inventories rather than verified request failures. The separate `/api/content` feed had 198 opportunities, including grants, while its jobs list was empty. Availability is category-specific and the current response can change.

## Positive findings to preserve

- Opportunity details expose source, publication date, last verification date, phone/email/site contacts, and a report path. The explicit “source and verification” block lets students assess provenance before acting. See [detail trust block](../../../frontend/src/components/views/detail.tsx#L62).
- Job pages include a prepayment safety message and list pay, schedule, city, requirements, and source information together, supporting a safer first-pass decision. See [job detail](../../../frontend/src/components/views/detail.tsx#L122).
- My Applications has a purposeful empty state linking back to job search. Entries have named edit actions and distinguish local external applications from server statuses. “I responded” accurately records an action the student took elsewhere, rather than claiming to submit an employer application. See [applications](../../../frontend/src/components/views/applications.tsx#L36).
- Campus event detail supports an offline saved copy and gives a visible status when serving that copy. See [event detail](../../../frontend/src/components/views/events.tsx#L122).
- Marketplace copy sets a free-only rule and presents category, condition, and university filters before listings. The new-item route is separate from browsing and disallows sale according to the implemented rule. See [market browse](../../../frontend/src/components/views/market.tsx#L42).
- Café and print screens disclose where payment goes, show order status/history for signed-in users, and surface errors/loading at the catalogue boundary. No order was placed. See [café list](../../../frontend/src/components/views/cafe.tsx#L72) and [print list](../../../frontend/src/components/views/print.tsx#L54).

## Routes and state coverage index

This index is intentionally exhaustive for the assigned surface families. A source-reviewed route is not a claim that its production task was completed.

| Route/state family | Source locations | State coverage |
|---|---|---|
| Opportunity category tabs and filtering | [nav.ts](../../../frontend/src/lib/nav.ts#L102), [sections.ts](../../../frontend/src/lib/sections.ts#L8), [opps.tsx](../../../frontend/src/components/views/opps.tsx#L21) | Live content GET verified: 198 opportunity records across grant/company/international/mobility, jobs empty. UI filters not exercised. |
| Job detail, verified employer content, outbound apply, local tracking | [detail.tsx](../../../frontend/src/components/views/detail.tsx#L92), [applications.tsx](../../../frontend/src/components/views/applications.tsx#L134) | Main control/state logic inspected; outbound links not followed. |
| Application list/edit/delete, follow-up, empty state | [applications.tsx](../../../frontend/src/components/views/applications.tsx#L36) | Source paths inspected; browser controls not exercised. |
| Saved searches and saved opportunities | [nav.ts](../../../frontend/src/lib/nav.ts#L114), [nav.ts](../../../frontend/src/lib/nav.ts#L159), [opps.tsx](../../../frontend/src/components/views/opps.tsx#L2) | Module and entry points inspected; no saved state verified in a user account. |
| Events, attendee state, saved/offline detail, registration | [events.tsx](../../../frontend/src/components/views/events.tsx#L65) | Loading/error/saved-copy paths inspected; registration and check-in not exercised. |
| Club list and detail (`/clubs`, `/club?id=:id`) | [nav.ts](../../../frontend/src/lib/nav.ts#L141), [clubs.tsx](../../../frontend/src/components/views/clubs.tsx#L48) | Public GET returned 49 active clubs, none recruiting at audit time; join flow not completed. |
| Campus feed and surveys/feedback (`/campus`, `/surveys`, `/feedback`) | `frontend/src/components/views/campus-feed.tsx`, `frontend/src/components/views/feed.tsx` | Public `/api/campus/posts` returned 401 without a session; no submissions. |
| Group, mentors, ambassadors, roommates (`/group`, `/mentors`, `/ambassador`, `/roommates?id=:id`) | [nav.ts](../../../frontend/src/lib/nav.ts#L123), `frontend/src/components/views/group.tsx`, `mentors.tsx`, `roommates.tsx` | `/group` anonymous capture confirms sign-in gate; member-specific states not exercised. |
| Lost and found browse/filter/new/mine/detail (`/lostfound`, `/lostfound?id=:id`) | [lostfound.tsx](../../../frontend/src/components/views/lostfound.tsx#L21) | Feature on in prod config; listing and submission not exercised. |
| Market browse/filter/pagination/new/mine/detail (`/market`, `/market/new`, `/market/mine`, `/market/:id`) | [market.tsx](../../../frontend/src/components/views/market.tsx#L20) | Public GET returned zero items; account-gated states not exercised. |
| Café browse/menu/cart/order/status/history (`/cafe`, `/cafe?id=:id`, `/cafe/orders?id=:id`) | [cafe.tsx](../../../frontend/src/components/views/cafe.tsx#L72), [routes.ts](../../../frontend/src/lib/routes.ts#L74) | Production public list is demo-only and filtered; no checkout path. |
| Print shops/order builder/upload/status/history (`/print`, `/print?id=:id`, `/print/jobs?id=:id`) | [print.tsx](../../../frontend/src/components/views/print.tsx#L33), [routes.ts](../../../frontend/src/lib/routes.ts#L77) | Production public list is demo-only and filtered; no upload or quote path. |
| Campus map/nearby (`/map`, `/map/near`) | [Screen.tsx](../../../frontend/src/components/Screen.tsx#L128), [routes.ts](../../../frontend/src/lib/routes.ts#L54), `frontend/src/components/views/map.tsx` | Route mapping reviewed; geolocation and map service availability not checked. |
| Portfolio/points | [portfolio.tsx](../../../frontend/src/components/views/portfolio.tsx#L64), [nav.ts](../../../frontend/src/lib/nav.ts#L156) | Feature flags on; public page publication and sharing not exercised. |

## Review boundary

No automated build, test suite, axe scan, synthetic keyboard pass, public listing inspection, authenticated session, WhatsApp interaction, or transaction was part of this assigned slice. Touch target sizes, actual route loading latency, live error handling, current inventory freshness, and production mobile overflow on these routes remain unverified. The evidence above supports the two findings; the coverage index records what remains to verify during a complete A-to-Z audit.
