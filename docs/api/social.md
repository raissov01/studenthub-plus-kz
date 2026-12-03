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
- `topic=all` (default) = common feed; `following` = followed topics (falls back to all if none).
- hot = Reddit-like: score = (up - down + likes + 2*comments) decayed by age (gravity 1.6, hours+2). Channel posts with a deadline within 14 days get a small boost.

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
  "status": "published"|"pending"|"removed"   // authors see their own pending posts
}

`GET /api/social/posts/{id}` → `{ "post": Post }`
`POST /api/social/posts` (login) body `{ "topic": slug, "title"?: string, "body": string, "link_url"?: string, "image_ids"?: [string] }`
→ `{ "post": Post }` (status `pending` if moderation flags it, otherwise `published`). Limits: 5 posts/day/user, body 10..4000 chars.
`DELETE /api/social/posts/{id}` (author or admin) → 204
Images: reuse the existing upload/safemedia flow; if none fits, `POST /api/social/images` multipart `file` → `{ "id", "url", "w", "h" }` (jpeg/png/webp, ≤5 MB).

## Reactions
`POST /api/social/posts/{id}/vote` body `{ "value": -1|0|1 }` → `{ "counts": {...}, "my": {...} }`
`POST /api/social/posts/{id}/like` body `{ "liked": bool }` → same
`POST /api/social/posts/{id}/save` body `{ "saved": bool }` → same
Same for comments: `POST /api/social/comments/{id}/vote`, `/like`.

## Comments (threaded, depth ≤ 3; deeper replies attach to depth-3 parent)
`GET /api/social/posts/{id}/comments?sort=<top|new>` → `{ "comments": [Comment] }` (flat list, client builds tree by parent_id)
Comment = { "id", "post_id", "parent_id": string|null, "depth": 0..3, "author": {...as above, type "user"}, "body", "created_at",
  "counts": { "up","down","likes" }, "my": { "vote","liked","is_author" }, "status": "published"|"pending"|"removed" }
`POST /api/social/posts/{id}/comments` (login) body `{ "body": string (1..2000), "parent_id"?: string }` → `{ "comment": Comment }`. Limit 60/day/user.
`DELETE /api/social/comments/{id}` (author/admin) → 204 (soft delete: body becomes "[deleted]" if it has replies)

## Reports / moderation
`POST /api/social/report` body `{ "target": "post"|"comment", "id": string, "reason": "spam"|"abuse"|"wrong"|"other", "note"?: string }` → 204
3 distinct reports → auto-hide (status pending) until admin review.
Admin: `GET /api/admin/social/queue`, `POST /api/admin/social/{target}/{id}/decision` body `{ "action": "publish"|"remove" }`.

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
