# University / dean's office dashboard (FEATURE_DEANDASH)

`/admin/university` — the numbers a rector's office, dean's office or career centre buys with the university
licence (`analysis-2026-11-14/05-growth-business.md`, stream 7). Off unless `FEATURE_DEANDASH=true`.

| Who | Sees |
|---|---|
| `university_staff` bound to a university (`university_staff` table) | that university only; `?university=` of another → 403 |
| admin | any university (picker, largest first) |
| anyone else | 403 from the API, the neutral not-found screen in the app |

API: `GET /api/console/university/dashboard?university=&weeks=4..26` (default 8) and `…/dashboard.csv` (same cells,
columns `section,metric,key,value,of,rate_percent`). Rate limit 60/user/min. Code: `backend/internal/deandash`,
`frontend/src/lib/deandash.ts`, `components/views/deandash.tsx`.

## Metrics

Weeks are Asia/Almaty, Monday 00:00 – Sunday 24:00; the period is the last `weeks` weeks including the current
(partial) one. Students = consented, not deleted, role student/ambassador, `users.university` = the university.

- **Engagement:** active students (`user_active_days`), **Weekly Planning Students** (`user_planning_days`: ≥1 of
  `timetable_view`, `task_done`, `deadline_saved` in the week), new students, D1/D7 retention of students who signed
  up in the period (active on day +1 / +7; counted once that day is over), by faculty and course (profile data).
- **Study groups:** groups, created in period, % with ≥1 timetable entry, starosta announcements (+ per week),
  students in a group, verified students (`student_verifications` verified and not expired); справка queue
  (open, ready, collected/rejected in period, median hours to ready) while `FEATURE_DOCREQ` is on.
- **Student voice:** response rate of up to 20 surveys open in the period (audience counted like
  `internal/surveys`), feedback tickets, first staff reply within the recipient's SLA, overdue now, median hours to
  first reply; wellbeing requests = tickets to a feedback recipient keyed `wellbeing` or `psychologist` (create one
  for the psychologist). Mood check-ins never leave the device.
- **Careers:** applications and applicants, employer reply (`responded_at`) within 14 days of applications at
  least 14 days old, career-fair booth visits and visitors.

## Privacy rules (tests: `backend/internal/deandash/deandash_test.go`)

- Aggregates only: no names, no per-student rows, no feedback text, in JSON and CSV.
- Every count of 1–4 reads `"< 5"` (the repo rule, `ambassador.Count` / `univoice.K`).
- A share is hidden (part and rate) when the part, the whole or the rest is 1–4.
- Faculties/courses: a group is named only when students, active, planners and students − active/planners are all
  0 or ≥ 5; the rest fold into `other`, and while `other` is itself unsafe the smallest named group joins it, so
  total − Σ(named) never isolates fewer than 5.
- Weekly series that add up to a shown total (new students, groups, announcements, applications) hide one more week
  while the hidden weeks sum to 1–4; the survey total hides when hidden surveys sum to 1–4.
- Medians need ≥ 5 values.
- `user_planning_days` (migration `20261114001100`) is written only while the switch is on, holds (user_id, day)
  only, has RLS with no app_user policy and is removed with the account.
