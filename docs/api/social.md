# SIVA Social Feed — API contract (v1)

Reddit + Threads style feed. Shared by agent-social-be (Go) and agent-social-fe (Next.js).
Feature flag: `FEATURE_SOCIAL_FEED` (backend env, default off). When off, every endpoint returns 404.
While on but in "preview" (`SOCIAL_FEED_PREVIEW_USERS` = comma list of user ids, optional), only those users get 200.

All JSON, under `/api/social`. Auth = existing session (same as other modules). Anonymous may READ (GET) when flag on; writes need login.
Errors: existing httpx error shape. Rate limits via existing `ratelimit` package.

## Topics
`GET /api/social/topics` → `{ "topics": [Topic] }`
Topic = `{ "slug": "grants", "title_kk": "Гранттар", "title_ru": "Гранты", "icon": "award", "followed": bool, "post_count": int }`
Seed topics (slug): `grants` (гранттар, стипендия, мобильдік), `internships` (тағылымдама, жұмыс), `events` (іс-шара, хакатон, конкурс, олимпиада),
`exams` (IELTS/SAT/NUET/TOEFL), `ubt` (ҰБТ/ЕНТ), `materials` (кітаптар, файлдар), `lifehacks` (арзан, жеңілдік, лайфхак), `katu` (ҚАТУ жаңалықтары), `qa` (сұрақ-жауап), `general` (жалпы).
`POST /api/social/topics/{slug}/follow`, `DELETE /api/social/topics/{slug}/follow` → `{ "followed": bool }`

## Feed
`GET /api/social/feed?topic=<slug|all|following>&sort=<hot|new|top>&period=<day|week|month|all>&cursor=<opaque>&limit=20`
→ `{ "posts": [Post], "next_cursor": string|null, "reaction_variant": "votes"|"likes" }`
- `topic=all` (default) = common feed; `following` = followed topics (falls back to all if none). When the follows
  drop to none (or come back) between two pages, the next `following` page starts from the top instead of `400`.
- hot = Reddit-like: score = (up - down + likes + 2*comments) decayed by age (gravity 1.6, hours+2). Channel posts with a deadline within 14 days get a small boost. Poll votes add 0.5 each, at most 20 of them (+10), also inside the scaled rank.
  In the common feed the rank is scaled by the activity of the author and the topic, and a page holds at most 2 posts of one author per 10 (Deviation 25).
- Posts of authors the viewer muted and merged duplicates are never listed (Deviations 26, 27).

Post = {
  "id": string (uuid),
  "kind": "channel" | "student",
  "author": { "type": "channel"|"user", "name": string, "handle": string|null, "avatar_url": string|null, "verified": bool },
  "topic": { "slug", "title_kk", "title_ru" },
  "title": string|null,            // optional headline (channel posts usually have one)
  "body": string,                  // plain text, max 4000; links auto-detected client-side
  "images": [ { "url", "w", "h" } ],  // 0..4
  "link": { "url", "title", "domain" } | null,
  "source_url": string|null,       // original t.me link for channel posts (attribution)
  "deadline": "YYYY-MM-DD"|null,
  "created_at": RFC3339,
  "counts": { "up": int, "down": int, "likes": int, "comments": int },
  "my": { "vote": -1|0|1, "liked": bool, "saved": bool, "is_author": bool },
  "status": "published"|"pending"|"removed",  // authors see their own pending posts
  "also_in": [ { "name": string, "handle": string|null, "url": string|null } ],  // other channels with the same post (Deviation 27)
  "poll": Poll | null              // see Polls
}

`GET /api/social/posts/{id}` → `{ "post": Post }`
`POST /api/social/posts` (login) body `{ "topic": slug, "title"?: string, "body": string, "link_url"?: string, "image_ids"?: [string], "poll"?: { "options": [string], "days"?: 1|3|7 } }`
→ `{ "post": Post }` (status `pending` if moderation flags it, otherwise `published`). Limits: 5 posts/day/user, body 10..4000 chars.
`GET /api/social/me` (login) → trust level, see Deviation 24.
`DELETE /api/social/posts/{id}` (author or admin) → 204
Images: reuse the existing upload/safemedia flow; if none fits, `POST /api/social/images` multipart `file` → `{ "id", "url", "w", "h" }` (jpeg/png/webp, ≤5 MB).

## Reactions
`POST /api/social/posts/{id}/vote` body `{ "value": -1|0|1 }` → `{ "counts": {...}, "my": {...} }`
`POST /api/social/posts/{id}/like` body `{ "liked": bool }` → same
`POST /api/social/posts/{id}/save` body `{ "saved": bool }` → same
Same for comments: `POST /api/social/comments/{id}/vote`, `/like`.

## Polls
A student post may carry one single-choice poll (Threads style): 2–4 options of 1..80 characters each, open 1, 3 or 7 days
(`days` defaults to 3). The options pass the same text filters as the post: a flagged option holds the whole post as pending.
Poll = {
  "options": [ { "id": int, "text": string, "votes": int|null } ],
  "total": int|null,               // votes and total are null while hidden (see below)
  "closes_at": RFC3339,
  "closed": bool,
  "my_choice": int|null            // the option id the viewer voted for
}
Results (`votes`, `total`) are visible after the viewer voted, to the post's author always, and to everyone once the poll is closed.
`POST /api/social/posts/{id}/poll` (login) body `{ "option_id": int }` → `{ "poll": Poll }` (with the results). One vote per student,
final (no change, no retraction). Errors: `400 bad_option` (not an option of this poll), `409 already_voted`, `409 poll_closed`,
`404` (no such post, a post without a poll, or a post that is not published). Analytics: `social_poll_vote` {variant}.

## Comments (threaded, depth ≤ 3; deeper replies attach to depth-3 parent)
`GET /api/social/posts/{id}/comments?sort=<top|new>` → `{ "comments": [Comment] }` (flat list, client builds tree by parent_id)
Comment = { "id", "post_id", "parent_id": string|null, "depth": 0..3, "author": {...as above, type "user"}, "body", "created_at",
  "counts": { "up","down","likes" }, "my": { "vote","liked","is_author" }, "status": "published"|"pending"|"removed",
  "muted": bool }   // the viewer muted this student: the client collapses it (Deviation 26)
`POST /api/social/posts/{id}/comments` (login) body `{ "body": string (1..2000), "parent_id"?: string }` → `{ "comment": Comment }`. Limit 60/day/user.
`DELETE /api/social/comments/{id}` (author/admin) → 204 (soft delete: body becomes "[deleted]" if it has replies)

## Reports / moderation
`POST /api/social/report` body `{ "target": "post"|"comment", "id": string, "reason": "spam"|"abuse"|"bullying"|"personal_data"|"self_harm"|"scam"|"cheating"|"wrong"|"other", "note"?: string }` → 204
Counted reports (Deviation 30) → auto-hide (status pending) until admin review; channel posts are only flagged.
`POST /api/social/appeal` (login, author) body `{ "target": "post"|"comment", "id": string, "note"?: string (≤500) }` → `201 { "appeal": "open" }` (Deviation 31).
Admin: `GET /api/admin/social/queue`, `POST /api/admin/social/{target}/{id}/decision` body `{ "action": "publish"|"remove", "reason"?: <report reason> }`;
`GET /api/admin/social/appeals?status=open|decided`, `POST /api/admin/social/appeals/{id}/decision` body `{ "action": "reverse"|"uphold", "note"?: string (≤500) }` → `{ "status": "reversed"|"upheld", "item_status": "published"|"removed" }` (admins only; screen `/admin/appeals`).

## Mutes (login)
`GET /api/social/mutes` → `{ "mutes": [Mute] }`, Mute = `{ "id": string, "type": "channel"|"user", "name", "handle": string|null, "avatar_url": string|null, "created_at" }`
`POST /api/social/mutes` body `{ "post_id": string }` or `{ "comment_id": string }` → `201 { "mute": Mute }` (hides the author of that item)
`DELETE /api/social/mutes` body `{ "id": string }` → 204

## A/B reaction experiment
Each user (or anonymous device id cookie) is deterministically assigned `reaction_variant` = "votes" (▲▼, Reddit) or "likes" (♥, Threads),
hash(user_id or device id) % 2; override via env `SOCIAL_REACTION_VARIANT=votes|likes|ab` (default `ab`).
Backend stores both kinds; the UI shows only the user's variant. Analytics events (existing analytics module):
`social_feed_view`, `social_post_open`, `social_react` {kind}, `social_comment`, `social_post_create`, `social_dwell` {ms}, each with `variant`.
Admin summary: `GET /api/admin/social/experiment` → per variant: users, reactions/user, comments/user, posts/user, D1/D7 return rate, avg dwell.

## Channel posts bridge
Every published opportunity/announcement from the existing feeds pipeline (`feed_posts` → published content) is mirrored as a `kind=channel` post
(author = the source channel, topic mapped from category: grant/scholarship/mobility/exchange/research → grants; internship/job → internships;
hackathon/competition/olympiad/conference/summit/event/volunteer/camp/summer → events; course → materials; other → general). Idempotent by source id.
Also an importer for curated seed JSON: `backend/data/social_seed.json` (see below), run via `go run ./cmd/social-seed`.

## Seed file format — backend/data/social_seed.json
{ "channels": [ { "handle": "studygrants", "name": "StudyGrants", "avatar_url": null } ],
  "posts": [ { "channel": "studygrants", "topic": "grants", "title": "...", "body": "...", "source_url": "https://t.me/studygrants/7673",
               "link_url": null, "deadline": "2027-01-10"|null, "created_at": "2026-11-20" } ] }

## Deviations

Notes from the backend implementation (`backend/internal/social`). Paths and field names above are unchanged; this
section lists what the contract left open and the few places where the closest sane option was taken.

1. **Feature switch and preview.** The switch is `social_feed` in `GET /api/config` → `features.social_feed`. It is
   `true` for everyone while `FEATURE_SOCIAL_FEED` is on, also during a preview: `SOCIAL_FEED_PREVIEW_USERS` is checked
   per request, so a client that is not on the list sees `features.social_feed = true` and still gets 404 from every
   `/api/social/*` route. Treat a 404 from `GET /api/social/topics` as «feed hidden».
2. **Ids.** Post, comment and image ids are UUIDs. User ids in `SOCIAL_FEED_PREVIEW_USERS` are the numeric `users.id`.
3. **Status codes.** `POST /posts`, `POST /posts/{id}/comments` and `POST /images` answer `201` (the body is as
   specified). Daily limits answer `429` with code `daily_limit`; the per-minute budgets answer `429 rate_limited`.
   An id that is not a UUID or does not exist is `404`.
4. **Consent.** Creating a post, a comment or an image needs the account's data-processing consent, as every other
   student-to-student module does: `403 consent_required` otherwise. Reactions, follows and reports do not.
5. **Author of a student post.** `name` is the short form of the account's name («Аружан Т.», «Студент» when empty;
   a visitor sees «Студент» for every student, Deviation 29), `handle` and `avatar_url` are
   always `null` (accounts have no public handle or avatar), `verified` is «the university confirmed the student».
   A channel author is always `verified: true`; its `handle` is the Telegram username, `null` for a site.
6. **`link`.** The server never fetches the page. `title` is the organizer for a mirrored opportunity and the domain
   otherwise; `domain` is the host without `www.`.
7. **Hot rank.** `(up - down + likes + 2*commenters + 1 + boost + 0.5 * min(poll_votes, 20)) / (age_hours + 2)^1.6`
   (`commenters`: Deviation 33; hot reads the last 30 days only, Deviation 34),
   boost = 3 for a channel post whose deadline is today … today + 14 days. Poll votes count in `hot` only, not in `score`
   (so not in `top`). The `+1` is added so that posts without reactions are ordered by age
   instead of all being 0. The rank is computed when the feed is read; the first page fixes a snapshot time that
   travels in the cursor, so later pages rank as of the same moment.
8. **Cursors** are bound to the `sort` they came from: a cursor used with another `sort`, or one that does not
   decode to a sane position, is `400`. `limit` is 1…50
   (larger values are capped at 50). `period` applies to `sort=top` only.
9. **Pending items.** An author's own pending post stays in their feed and in `GET /posts/{id}` with
   `status: "pending"`; nobody else sees it (404), and it accepts no reactions or comments until published.
   A removed post is `404` for everyone but moderators and, when a moderator removed it, its author (who sees
   `moderation`, Deviation 31).
10. **Comment depth.** A reply to a depth-3 comment is stored at depth 3 with `parent_id` = the parent of the comment
    it answers (it becomes that comment's sibling), so `depth` and the tree built from `parent_id` always agree.
    A parent must be a published comment of the same post (`404` otherwise).
11. **Comment list.** `sort` defaults to `top`. A comment that is not published is listed only (a) to its author
    while pending, with its real text, or (b) when it has replies, as a placeholder: `body: "[deleted]"`,
    `author.name: "[deleted]"`, its real `status` (`removed` or `pending`).
12. **Deleting.** An author's `DELETE /posts/{id}` deletes the post with its comments, reactions and image files; a
    moderator's marks it `removed` (the author's later `DELETE` of such a post is a `204` that changes nothing).
    `DELETE /comments/{id}` deletes the comment, or keeps it as `[deleted]`
    (`status: "removed"`) when it has replies.
13. **Images.** `POST /api/social/images` (multipart field `file`) → `{id, url, w, h}`; the image is re-encoded as
    JPEG (max side 1280 px, metadata dropped). `url` is `/api/social/images/<name>.jpg`, public once its post is
    published (`Cache-Control: public, max-age=300`). Image reads have their own rate budget, separate from the
    JSON reads. An image belongs to one post; uploads never attached are removed after a day. 20 uploads per hour.
    A TL0 account is refused at upload time (`403 trust_locked` / `trust_demoted`), before anything is stored.
14. **Reports.** One report per student and item (repeats are accepted and ignored), `note` ≤ 500 characters,
    20 reports a day. Reporting your own item is `400 own_item`. After a moderator's decision the earlier reports no
    longer count towards the next auto-hide. Which reports count and the nine reasons: Deviation 30.
15. **Admin.** `GET /api/admin/social/queue` → `{ "items": [ { "target": "post"|"comment", "id", "post_id", "title",
    "body", "author", "author_user_id", "hold_reason": "filter"|"reports"|"trust"|null, "urgent": bool, "flagged": bool,
    "mod_reason": string|null, "reports": int, "reasons": { "spam": 2, … }, "notes": [string], "created_at" } ] }`
    (urgent first, then oldest first; `flagged`: a reported channel post that stays published). The decision answers
    `{ "status": "published"|"removed" }` and works on an item in any status, except that a comment kept only as
    the `[deleted]` placeholder cannot be published (`409 deleted`). Queue and decision are open to admins
    and moderators (`admin_grants`); the experiment summary to admins only.
16. **Reaction variant.** `reaction_variant` is also returned by `GET /posts/{id}` and `GET /posts/{id}/comments`
    (a deep link has no feed response). A signed-out visitor is assigned by the HttpOnly cookie `siva_sdev`, which
    the server sets on the first read; after signing in the assignment follows the account, so the variant may
    change once. Both reaction kinds are accepted from every user, whatever their variant.
17. **Analytics events** go through the existing `POST /api/events` (the client sends them). Accepted properties:
    `social_feed_view {variant, topic, sort}`, `social_post_open {variant, id}`, `social_react {variant, kind}`,
    `social_comment {variant}`, `social_post_create {variant}`, `social_dwell {variant, ms}` (`ms` 0…3 600 000),
    `social_poll_vote {variant}`.
    `variant` must be `votes` or `likes`; anything else is dropped by the whitelist.
18. **Experiment summary.** `GET /api/admin/social/experiment?days=30` → `{ "mode": "ab"|"votes"|"likes", "days",
    "variants": { "votes": Stats, "likes": Stats } }`, Stats = `{ users, reactions, comments, posts,
    reactions_per_user, comments_per_user, posts_per_user, d1_eligible, d1_returned, d1_rate, d7_eligible,
    d7_returned, d7_rate, avg_dwell_ms }`. It is computed from the analytics events, so a «user» is a device id.
19. **Bridge.** Categories the contract does not list: `practice` → `internships`; `startup` and anything unknown →
    `general`. The post's title and body are the Kazakh title and summary of the item (Russian when the Kazakh one
    is empty). An item taken down in the pipeline (`rejected`) removes its post; an expired item keeps it. An item
    whose original link already has a channel post (the curated seed) is not mirrored again.
20. **Seed.** `created_at` is a date (stored as 12:00 Asia/Almaty) or an RFC 3339 time. A post with an unknown
    channel or topic, a body outside 1…4000 characters or a bad link is skipped and reported, the rest is imported.
    Re-running refreshes the text of already imported posts and keeps their reactions and comments.
21. **Table names** carry the `social_` prefix: `social_topics`, `social_topic_follows`, `social_channels`,
    `social_posts`, `social_comments`, `social_reactions`, `social_reports`, `social_images`.
22. **Common feed balance.** In the common feed (`topic=all`, and `topic=following` without follows) the `lifehacks`
    topic is held to at most a quarter of each page (`max(limit / 4, 1)`: one on a page of 1–7) while posts of other topics remain;
    the held-back lifehacks come on later pages, and once the other topics are used up they fill the pages. The
    cursor of the common feed carries two positions (other topics, lifehacks), so paging still shows every post once;
    it is `400` on a topic listing and the other way round. `topic=lifehacks` is not capped. See also 24.
23. **Link length.** `link_url` must be http(s) with a host; the limit (500 characters) is checked on the normalized,
    percent-encoded form that is stored (Cyrillic grows about 3x), so a long `kk.wikipedia.org` link is `400 bad_link`.
    The frontend checks `encodeURI(url).length <= 500`. A feed cursor whose score is outside int32 is `400`.
24. **Trust levels** (docs/SOCIAL.md, «Сенім деңгейлері»). The level is computed per request: TL0 new / TL1 basic / TL2 member;
    a university-verified student starts at TL1; admins and moderators are not limited. A removal by a moderator
    puts the author at TL0 for 7 days. `GET /api/social/me` (login, `401` otherwise) →
    `{ "trust_level": 0|1|2, "limits": { "posts_per_day", "comments_per_day", "posts_left", "comments_left", "links": bool,
    "images": bool }, "next_level_hint": null | { "level", "days_left", "comments_left", "activity_left", "reactions_left",
    "clean_days_left" }, "demoted_until": RFC3339|null, "posts_held": bool }`. `*_left` is what remains of today's
    budget; `next_level_hint` is numbers only (the client words them; `null` at TL2 and for staff); `posts_held` means the
    next post waits for a moderator (`hold_reason: "trust"` in the admin queue, alongside `filter` and `reports`).
    TL0 limits: 1 post and 10 comments a day; TL1: 5 / 60; TL2: 10 / 120. A TL0 post or comment with a link
    (`link_url`, a URL, `www.`, `t.me/` or a bare domain in the text) or an image is `403 trust_locked`
    (`403 trust_demoted` during a demotion) before any budget is spent. A TL2 member's report counts 2 toward
    `SOCIAL_REPORTS_HIDE`. A moderator's `DELETE /comments/{id}` now keeps the row as `removed` (like the decision
    endpoint), because the row is the record of the removal.
25. **Scaled hot and diversity (common feed).** In the common feed (`topic=all`, and `topic=following` without
    follows) `sort=hot` ranks by `hot / (log2(1 + a) * log2(1 + t))`, where `a` is the number of shown posts of the
    post's author (channel or student) and `t` of its topic in the 30 days up to the snapshot time (Lemmy's «Scaled»
    sort; a quiet author in a quiet topic keeps its plain rank). Topic listings and `topic=following` with follows
    keep the plain hot rank. In every sort of the common feed, a page holds at most 2 posts of one author in any 10
    consecutive posts while posts of other authors are at hand; the passed-over posts come first on the next page.
    The lifehacks share of Deviation 22 still applies. To keep «every post once», the cursor of the common feed also
    carries up to 20 short ids per stream (`a`, `b`) of posts shown ahead of the stream's position; a list that is
    malformed or longer, or one on a topic listing, is `400`. When a stream already has 20 such posts, the diversity
    rule gives way for it (the next post in order comes). The cursor is at most 2000 bytes before base64.
26. **Mutes.** A student mutes the author of a post or a comment: `POST /api/social/mutes {post_id | comment_id}`
    (exactly one; no account id is ever sent or returned for a student). Muting again answers the same mute (`201`).
    Your own item is `400 own_item`; an item that is not published, a removed one, or a `[deleted]` comment is `404`;
    at most 500 mutes (`400 mute_limit`). The muted author's posts leave every feed of that student (common, topic,
    following), a post is still reachable by its link. Comments are listed with `muted: true` (text kept, the client
    collapses them as «Жасырылған пайдаланушы»); a visitor never sees `muted: true`. `GET /mutes` without a session is
    `401`; `DELETE /mutes {id}` removes only the caller's mute and answers `204` also for an unknown id; an `id` that is
    not a number is `400`. Mutes go with either account (cascade) and are part of «my data» (`socialMutes`, without the
    other student's id). A muted channel's post stays hidden even when other channels posted the same opportunity.
    A muted student's comment does not notify the student who muted them (reply notifications, docs/SOCIAL.md) and
    is not counted in the aggregated «N new replies».
27. **Duplicates.** Channel posts (bridge and seed) get fingerprints when inserted: the link without scheme, `www.`,
    fragment, `utm_*` and other tracking parameters (a site's front page, `t.me` links and link shorteners do not
    count); the normalized title with the deadline (a title without a deadline needs 5 words); a 64-bit simhash of a
    body of 120+ characters (two bodies within 3 bits match, posts within 45 days of each other). A post that matches
    a visible channel post on any of them, with no conflicting deadline, gets `dup_of` = that post and is not listed
    in any feed or in the topics' `post_count`; `GET /posts/{id}` still answers it. The first post carries `also_in`:
    one entry per other channel of its published duplicates (`url` = the duplicate's `source_url`, else its link), `[]`
    otherwise and for student posts. Student posts are never merged. Posts from before the fingerprints are processed
    by the daily cron and by `cmd/social-seed` (oldest first, so the oldest post of a group is the one shown). If the
    first post is deleted, its duplicates lose `dup_of` and are listed again.
28. **Polls.** Stored in `social_polls` (one per post; `closes_at`, `total`), `social_poll_options` (`position` 0–3, `votes`)
    and `social_poll_votes` (one row per poll and student). Counters are kept by a trigger from the vote rows, so an
    account deletion takes its votes out. `closes_at` = creation time + `days`, also for a post held for moderation.
    An option is trimmed and folded to one line (line breaks and runs of spaces become one space); two options equal
    ignoring case, fewer than 2 or more than 4 options, an empty or longer than 80 characters option, or `days` other
    than 1/3/7 is `400 bad_poll`, checked before the daily post budget is spent. `option_id` is the numeric option id.
    The author may vote too (the UI does not offer it: the author already sees the results). Channel posts have no
    polls. A held post's options are listed to moderators as `poll_options` in `GET /api/admin/social/queue`. A poll is part of
    its post: TL0 limits, mutes (a muted author's poll post leaves the feeds) and the scaled hot rank (the vote
    bonus counts inside it) apply as to any post.
29. **Author privacy** (audit M19.1). Signed-in readers see a student as `community.ShortName` of the account name
    («Аружан Тестова» → «Аружан Т.») with `verified`; a visitor sees every student post and comment as
    `{ "type": "user", "name": "Студент", "handle": null, "avatar_url": null, "verified": false }`. The same short name
    is used in reply notifications and in `GET /mutes`. Channel authors are unchanged. Only the moderators' queue and
    the admins' appeals list carry the full name.
30. **Report reasons and counting** (audit M19.2). Nine reasons: `spam`, `abuse` (insults), `bullying` (targeted
    harassment), `personal_data` (phone / ИИН / address), `self_harm` (self-harm or crisis), `scam` (scam or fake
    opportunity), `cheating` (exam answers), `wrong` (wrong or outdated information), `other`. A report counts toward
    the auto-hide only when the reporter's account is at least 7 days old (`moderation.CountedReporter`, the rule
    of the shared report queue); a counted report weighs 1, or 2 for a TL2 member. A student item is hidden
    (`pending`, `hold_reason: "reports"`) once the counted weight reaches `SOCIAL_REPORTS_HIDE` (3), or after one counted
    report of an urgent reason (`bullying`, `personal_data`, `self_harm`) whose reporter is trusted with an instant
    hide: trust level 1 or more and not a reporter whose last 3 decided reports were all rejected (stored as
    `social_reports.instant`; a decision sets `outcome`: `upheld` for a removal, `rejected` for a publish or a reversed
    appeal). Any other urgent report counts as an ordinary weighted report, and the still-published item enters the
    queue first with `urgent: true, flagged: true`. Uncounted reports are stored and shown in the queue. A channel post (`kind=channel`) is never hidden by reports: it stays published and enters the queue
    with `flagged: true` until a moderator decides. Reports on an item that is already pending are stored too (so the
    queue shows an urgent reason). The reporter gets a receipt in notifications (category `moderation`: «Шағымыңыз
    қабылданды», then the outcome once a moderator decides); the reporter's name is never shown to the author.
31. **Moderation receipts and appeals.** When reports hide an item, or a moderator removes one (decision or
    `DELETE`), its author gets a notification (category `moderation`) with the reason category and a link to the item
    (`/feed?id=<post>`, `#c-<comment>` for a comment). For its author a held or moderator-removed post or comment
    carries `"moderation": { "hold": "filter"|"reports"|"trust"|null, "reason": <reason>|null, "appeal":
    "none"|"open"|"upheld"|"reversed", "can_appeal": bool }` (absent for everyone else and on published items); the
    author still lists their own moderator-removed comment with its text. `POST /api/social/appeal` is allowed once
    per item (`409 appeal_exists`), only for a moderator's removal or a hide by reports (`409 not_appealable`
    otherwise, e.g. a filter or trust hold that is already waiting for a moderator), only by the author (`404` for
    anyone else); `note` ≤ 500 (`400 bad_note`). Appeals work while writes are paused. Admins list appeals at
    `GET /api/admin/social/appeals?status=open|decided` (default `open`, oldest first; `decided`: upheld and reversed,
    newest decision first; anything else `400`; at most 200) → `{ "items": [ { "id", "target", "item_id", "post_id",
    "title", "body", "status", "mod_reason", "removed_by_admin", "hold_reason", "deleted", "note", "author_user_id",
    "author_name", "reports", "reasons": { <reason>: n }, "notes": [string], "created_at", "appeal_status":
    "open"|"upheld"|"reversed", "decided_at", "decided_by_name", "decision_note" } ] }`. `status` is the item's status
    now; `reports` / `reasons` / `notes` count every report of the item, decided ones too, and never say who reported;
    `deleted: true` (with `body: ""`) is a comment its author deleted after the decision (kept as a placeholder because
    it has replies). A post its author deleted, or a comment without replies, is gone with its appeal (a decision on
    it answers `404`). They decide with `POST /api/admin/social/appeals/{id}/decision {action, note?}`: `reverse`
    publishes the item (`409 deleted` for a deleted comment), closes its open reports as `rejected` (their reporters
    hear «no rule broken») and turns the reports an earlier removal upheld into `rejected` (no new receipt to those
    reporters); `uphold` removes a held item (its open reporters hear the removal) or keeps a removed one, marking the
    removal as an admin's. The answer is `{ "status", "item_status" }`. The author is notified either way, with the
    admin's `note` (≤ 500, `400 bad_note`) when given; the note is kept (`social_appeals.decision_note`) and is in the
    student's export. `audit_log` action `social_appeal` (meta: appeal, target, id, action, note: bool). A decision's
    `reason` (optional, a report reason) is named in the author's removal receipt;
    without it the item's category (the filter's or the reports') is used, else `other`.
32. **Who decides** (audit M19.3). Nobody decides on their own item: `403 own_submission` (queue decisions and appeal
    decisions alike). An item an admin removed (`removed_by_admin`) is published again only by an admin: a moderator
    gets `403 admin_decision`.
33. **Score** (audit M19.4). `score = up - down + likes + 2 * commenters`, where `commenters` is the number of distinct
    students with a published comment on the post, the post's author excluded: an author's own replies and one
    student's many comments no longer lift a post. `counts.comments` is still every published comment.
34. **Feed queries and counters** (audit M19.5). `sort=hot` reads the posts of the last 30 days (older posts stay in
    `new` and `top`). Published posts and the viewer's own pending posts are read as two branches of a `UNION ALL`, so
    the published branch uses the partial indexes. Reaction and poll counters move by +1 / −1 in their triggers; the
    comment counter too, and `commenters` is counted again under the post's row lock. `social_recount(post, comment)`
    and `social_poll_recount(post)` remain as repair functions. Every path that changes a comment locks its post row
    first (a reply and the deletion of its parent cannot deadlock, audit M19.6).
35. **Personal data filter.** Student posts, comments and poll options with a Kazakhstan mobile number
    (`+7 701 234 56 78`, `8 (701) 234-56-78`, `87012345678`, `7012345678`) or twelve digits in a row (an ИИН) are held
    (`pending`, `hold_reason: "filter"`, `moderation.reason: "personal_data"`), never rejected. Poll options are checked
    for links like the text: a TL0 account gets `403 trust_locked` for a link in an option.
36. **Write kill switch.** `SOCIAL_WRITE_ENABLED=false` (default true): `POST /posts`, `/images`, `/posts/{id}/comments`,
    `/posts/{id}/vote|like|poll`, `/comments/{id}/vote|like` answer `503 writes_paused` (kk/ru message, `Retry-After`)
    for students; moderators and admins still write. Reading, reports, appeals, saves, mutes, follows, «Қызық емес»
    and moderation work. `GET /api/config` carries `socialWrite: bool`; the client hides the composer and comment boxes.

## «Сен үшін» — the personalized tab (FEATURE_SOCIAL_REC)

Second switch on top of `FEATURE_SOCIAL_FEED`: `features.social_rec` in `GET /api/config`. While it is off every
route below and `topic=foryou` answer 404 and the client hides the tab. Algorithm and tuning: [SOCIAL_REC.md](../SOCIAL_REC.md).

`GET /api/social/feed?topic=foryou&cursor=<opaque>&limit=20`
→ `{ "posts": [Post], "next_cursor": string|null, "reaction_variant", "personalized": bool, "session_id"?: string }`
- Signed-in student with personalization on: the server's ranking. `personalized: true`, `session_id` (uuid) names the
  feed session; `sort` and `period` are ignored. Each post may carry
  `"why": { "code", "text_kk", "text_ru" }` — one of `follow_topic`, `affinity_topic`, `affinity_author`, `opp_faculty`,
  `opp_deadline`, `cohort_fac`, `cohort_course`, `uni_trend`, `popular`, `explore_new`, `explore_topic`. The texts are the
  sentence after «Неге көрсетілді:» / «Почему показано:». `why` is absent when no true reason exists (the post is
  simply recent) and on posts shown again after the fresh ones ran out.
- The cursor is `session + offset`: pages of one session never repeat or shift. It is `400` in any other listing; a
  hot cursor here starts the ranking from the top (it still pages the hot feed for a student with personalization
  off); any other cursor is `400`. Posts carry `poll` and `also_in` as in the common feed; an author the student
  mutes in the middle of a session is left out of the session's later pages. A cursor whose session expired (1 hour) starts a new ranking from its first page.
  The viewer's own posts are never recommended, nor posts of a muted channel or student (Deviation 26), merged
  duplicates (`dup_of`, Deviation 27) or posts that are not published (a TL0 post held for a moderator included). A post removed after the ranking drops out of its page, so a page may
  be shorter than `limit`.
- Visitor, or a student who switched personalization off: the common hot feed (`topic=all&sort=hot`) with
  `personalized: false`, no `session_id`, no `why`, and the usual hot cursor.

`POST /api/social/impressions` (login) body `{ "session_id": uuid, "surface"?: "post", "items": [ { "post_id": uuid,
"dwell_ms": int, "opened": bool } ] }` → `204`. 1…50 items; `dwell_ms` is the time the post was visible since the
previous batch (the server adds it up, at most 60 000 per post and session). `session_id` is the feed session of the
«Сен үшін» answer, or any client-made uuid for another list; another student's feed session is `400`. `surface:
"post"` marks the post page. Position, source, reason and propensity are taken from the session on the server — extra
fields are ignored; a post that is not in the named session is skipped. Own posts and unpublished posts are not
logged. Nothing is stored for a student with personalization off (still `204`). Guard: allowed Origin, signed in, not
blocked, then its own budget `SOCIAL_IMPRESSIONS_PER_MIN` (20 batches a minute per student) — not counted against
`RATE_WRITE_PER_MIN`, neither per account nor per IP. At most `SOCIAL_IMPRESSIONS_PER_DAY` (5000) rows a student in
24 hours, then `429 daily_limit`.

`POST /api/social/posts/{id}/hide`, `DELETE /api/social/posts/{id}/hide` (login) → `{ "hidden": bool }` — «Қызық емес»
and its undo. The post leaves the student's «Сен үшін»; `404` for a post that is not published. It is not a mute: the
post stays in the other listings and the author's other posts are still recommended (a mute, `POST /mutes`, hides
the author everywhere).

`GET /api/social/settings` (login) → `{ "personalize": bool }`; `PUT /api/social/settings` body `{ "personalize": bool }`
→ the same. Default `true`. Switching off deletes the student's impressions, learned affinities and feed sessions.

`GET /api/cron/social-rec` (`Authorization: Bearer $CRON_SECRET`, every 5 minutes) → the rollup report
`{ engaged, posts, cohorts, topic_aff, author_aff, sessions }`.
