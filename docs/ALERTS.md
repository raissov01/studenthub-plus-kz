# Saved searches, new-match alerts, «Сізге сәйкес»

`FEATURE_ALERTS` (on unless set to `off`). Code: `backend/internal/alerts`, `frontend/src/lib/alerts.ts`,
`frontend/src/lib/foryou.ts`, `frontend/src/components/views/alerts.tsx`. Migration `20261114000700_alerts_docreq.sql`.

## Saved searches

- «Іздеуді сақтау және хабарлау» under the search box of `/search`, `/jobs`, `/internships`, `/grants` saves the query and the
  filters being looked at: scope (`all | jobs | opps`), category (opportunity type/subtype or job subtype), city,
  paid/unpaid, no experience, deadline window (1–365 days), job tags (`remote`, `evening`, `daily`, `near`).
- At most 10 per account (409 `limit_reached`), the same search twice is 409 `duplicate`, 30 saves/user/hour.
- `/alerts` lists them (alert switch, delete); `/alerts?id=N` shows the search's current results.
- API: `GET|POST /api/me/saved-searches`, `PATCH|DELETE /api/me/saved-searches/{id}` (own rows, RLS).

## Alerts

The daily `/api/cron` run (`cronrun.OnDaily`) reads `/api/content` (sheets, feed items, employers' and admin jobs),
records when each item was first seen (`content_first_seen`; the very first run marks everything as old), and for
each student collects items that match a search with alerts on, appeared after the search was saved, and were never
alerted to them (`saved_search_hits`). One digest per Almaty day (`saved_search_digests`), sent with
`notify.DigestAs` in category **digest** — the student's switch, quiet hours and daily budget apply; key
`alerts:<user>:<day>`; link `/alerts?id=<search>` (or `/alerts` when several searches matched). A day that already
had a digest waits: its new items go out the next day, each only once.

## «Сізге сәйкес» and «Көрілгенді жасыру»

On the device (`lib/foryou.ts`), offered only when the profile is at least 50 % filled (`profileFill`). Score:
faculty 30, saved search 20, city 15, skills 8 each (max 3), course requirement met 10, like a saved item 10,
remote 6, posted within 7 days 8, deadline within 14 days 6. Ties: closer deadline, then id. The line under an item
is the strongest signal («Факультетіңізге сай»). Below 50 % the card badge «Сізге сәйкес» is hidden too.
«Көрілгенді жасыру» hides vacancies and opportunities whose page was opened on this device (`seen`, newest 500).

## Student hours

Jobs already have `subtype` (part-time is the default tab) and the `remote` tag. Evenings did not exist in the data:
an optional **`evening`** tag was added to employer (b2b) job posts and the admin content editor; the «Кешке, сабақтан
кейін» filter chip shows only when some vacancy carries it.
