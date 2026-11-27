# Study groups and the group timetable (FEATURE_GROUPS)

On by default (`FEATURE_GROUPS=false` turns it off; routes then answer like unknown routes). Code:
`backend/internal/groups`, migration `20261114000300_study_groups.sql`, frontend `/group`
(`components/views/group.tsx`, `lib/groups.ts`, `lib/groupstore.ts`).

## Model

- A group = university + name («ВТ-21-1») + an 8-character join code (`A–Z` without I/O, `2–9`). Any signed-in,
  consented student creates one and becomes its **starosta** (exactly one per group). The starosta hands the role
  over; a starosta with other members cannot leave. If the starosta's account is deleted, the longest-standing
  member becomes starosta (trigger).
- Join by code: the site (`/group?join=CODE`) or the bot (`t.me/<bot>?start=group_CODE`; joins directly when the
  account has consented, otherwise opens the site with the code filled in). Regenerating the code invalidates old links.
- Timetable entries: weekday (Mon = 0), start/end, subject, room, teacher, kind (`lecture|practice|lab`), parity
  (`every|num|den`). Week parity: the week (Mon–Sun) containing `semester_start` is the numerator («алым»), weeks
  alternate in both directions. Without `semester_start`, numerator/denominator classes show every week, labelled.
- One-day override per (entry, date): `cancelled`, or another room and/or time, with a note. The date must be today
  (Asia/Almaty) … +200 days and a day the class occurs. An override replaces only the fields it sets.
- Announcements (starosta only): text ≤ 1000, optional due date (appears in members' calendars), optional https link.
  10 per group per 24 h. Members cannot post (discussion stays in Telegram).
- Poll in an announcement (optional `poll: {question, options, closes_on}`): question 1–200, 2–6 different options of
  1–80 characters, single choice, closes at the end of the chosen Almaty day (today … +60 days); a poll alone takes
  its question as the announcement. `POST /api/groups/{id}/broadcasts/{bid}/vote {option}`: a member, once (final,
  primary key), before closing (409 `poll_closed` / `already_voted`). Totals show to a member after voting, to the
  starosta always, to everyone after closing (`app_group_poll_counts`, security definer); who voted for what never
  shows. Own tables `group_broadcast_polls`, `group_poll_options`, `group_poll_votes` (campus poll tables hang off
  `campus_posts`).
- Quiz homework for the group (starosta): docs/api/quiz.md «Homework». Verification of members by the starosta:
  docs/VERIFY.md (4).

## Notifications

Through `notify.Send`, category `groups` (switchable in settings and in the bot's /settings; quiet hours and the
shared daily budget apply; every message also lands in the inbox). Sent to every member except the actor, in each
member's language, after the response. The idempotency key names the change (`group:<id>:override:<entry>:<date>:<hash>`,
`edit:<entry>:<hash>`, `delete:<entry>`, `broadcast:<id>`), so a retry or double click is one message.

| action | alert |
| --- | --- |
| add classes (form, repeat on days, paste/CSV, import own timetable) | none (building the timetable) |
| edit a class | «ВТ-21-1: кесте өзгерді» + what changed; skipped when nothing visible changed or `notify:false` |
| remove a class | «… сабақ кестеден алынды» (skip with `?notify=0`) |
| one-day change / cancel | «ВТ-21-1: бүгін 10:00 Математика — болмайды» / «ауд. 305 → 412» |
| revert a one-day change | «… сабақ әдеттегідей өтеді» |
| announcement | «ВТ-21-1: старостаның хабарламасы» + text, due date, link; link `/group?id=<id>` |

## API

| route | who |
| --- | --- |
| `GET /api/groups/mine` | own groups, entries, overrides from yesterday on, announcements (30 days or still due) |
| `POST /api/groups` `{university, name, semester_start?}` | consented; 5 created/day; ≤ 5 memberships |
| `POST /api/groups/join` `{code}` | consented; 10 attempts/user and 30/IP per 15 min; 300 members max |
| `GET /api/groups/{id}` | member (404 otherwise); `members` only for the starosta |
| `PATCH /api/groups/{id}` `{name?, semester_start?}` (`""` clears) | starosta |
| `POST /api/groups/{id}/code` | starosta |
| `POST /api/groups/{id}/leave` | member (starosta only as the last member; the group is deleted then) |
| `POST /api/groups/{id}/starosta` `{user_id}` | starosta |
| `DELETE /api/groups/{id}/members/{userId}` | starosta |
| `POST /api/groups/{id}/entries` `{entries:[…]}` | starosta; ≤ 120 per group; 400 names the bad row `index` |
| `PATCH` / `DELETE /api/groups/{id}/entries/{entryId}` | starosta |
| `PUT` / `DELETE /api/groups/{id}/entries/{entryId}/overrides/{YYYY-MM-DD}` | starosta |
| `POST /api/groups/{id}/broadcasts` `{body, due_date?, link_url?, poll?}` | starosta |
| `POST /api/groups/{id}/broadcasts/{bid}/vote` `{option}` | member, once |
| `GET /api/groups/{id}/verifications` | starosta (requests only when verified for the group's university) |

Non-members get 404 (a group's existence is not revealed); members get 403 on starosta actions.

## Security

RLS on every table: `app_is_group_member` for reads, `app_is_group_starosta` for timetable / override /
announcement writes and member removal; the member list joins `users` as the owner after the role check. Joining,
creating, hand-over, leaving and code rotation run as the owner with the group row locked and the per-student
advisory lock. Account export includes memberships and authored announcements; account deletion cascades
memberships and anonymizes `created_by` / `author_id`.

## Client

`lib/groupstore.ts` caches `GET /api/groups/mine` in `localStorage` (`siva.groups.v1`) so today's classes show
offline; dropped on sign-out. Home («Бүгінгі сабақтар»), the calendar class layer and the desktop week preview merge
group classes with the student's own device timetable (an own entry at the same start with the same subject is
shown once). Paste import reads Tab / `;` / `,` separated lines: day, time, subject, room, teacher, kind, parity.
Not done: ICS export and «Пәндер» still read only the own device timetable.

Official KATU timetables (FEATURE_KATU_TIMETABLE, docs/KATU_TIMETABLE.md) reuse this model: an official group is a
`study_groups` row with `source = 'katu_official'` and no members; `GET /api/groups/mine` adds the followed one with
role `official`. A starosta's class wins over an overlapping official one; official rows are never writable here.
