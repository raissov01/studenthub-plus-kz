# Scheduled job health and Platonus timer

The backend audit found seven cron paths in the admin API. The admin page itself listed six. Both now use the actual router registrations, which include all 15 HTTP cron jobs. The admin page uses the returned states and displays a new route by its path until a localized label is available. [Backend operations audit](site-audit-2026-11-30/backend-operations.md#scheduled-work-and-health)

## What the report shows

- Enabled jobs with readable history show the last successful run or say that a success has yet to be recorded. The API also distinguishes a disabled feature, incomplete configuration and unavailable history. Platonus with its switches enabled and a missing or invalid session key is misconfigured.
- Platonus uses its existing success marker. The KATU import uses its own ledger. Only timer rows count toward the scheduled job's history. The most recent import attempt shows whether it is running, successful, partial or failed, alongside the last successful timer completion. The ledger retains the 60 most recent imports across timer, admin and CLI runs.
- Fairs, lessons, tasks, notification delivery, streak and exam now persist a successful sweep after their work completes. Reported per-item errors, incomplete lesson and exam sweeps, and the streak worker's off-hours no-op leave the previous timestamp in place. The existing delivery keys, claims and retry behavior continue to govern the work itself.
- The stale thresholds use the checked-in schedules. They include a ten-hour allowance for Platonus's overnight gap and a three-hour allowance for streak's two-hour pause. Exam reports its completion timestamp with no freshness assessment because the repository has no exam timer definition. Feed ingestion is a separate CLI with its own admin reporting.

The marker uses the existing `cron_runs` table and preserves the newest successful timestamp if runs overlap. The path constraint from `20261105000041_univoice.sql` already permits these endpoint names. KATU history comes from `20261130000200_katu_timetable.sql`. Both tables are covered by the existing migration sequence. The main daily cron still commits client-error and inbox retention together with its success marker.

A recorded success is the worker's completion marker. Only KATU exposes the latest attempt outcome in this view. Platonus's worker already skips its marker on busy or stopped batches, which can return HTTP 200. The launcher classifies HTTP and transport results. It accepts HTTP 200 and the 404 used for a disabled feature, exits nonzero for other HTTP statuses including the missing-key 503, and preserves nonzero curl exit codes.

## Verification

- `systemd-analyze verify` accepted the Platonus unit and timer. A fake curl supplied 200 and 404, which exited 0. Responses of 302, 401, 500 and 503 exited 1. Transport exits 7 and 28 propagated, including a simulated timeout that also supplied a 200 status.
- The router and health integration tests passed on a disposable local Postgres database. They compared the report against all 15 registered cron routes, exercised real marker writes with mock providers, verified disabled and misconfigured states, checked that unreadable history is unknown, and distinguished a partial KATU timer attempt from successful timer and manual runs. The security inventory, notification cron and daily inbox retention tests also passed.
- Focused worker tests passed for lesson delivery, assignment reminder idempotency and quiet hours, streak delivery, fair booths, KATU authorization and the Platonus cron lock and circuit breaker. The exam probe injected a failure into one attempt, verified that the other attempt finished, and confirmed that the partial sweep preserved the earlier success timestamp.
- Frontend route type generation, TypeScript, ESLint on the changed TypeScript files, and all five English dictionary tests passed. Verification used the local checkout, disposable database and simulated transport.
