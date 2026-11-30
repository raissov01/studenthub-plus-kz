# Commerce, payments, printing, and café audit

Audit date: 2026-11-30. Scope: checkout-local source, schema, docs, and test coverage for café pre-orders and print-shop jobs. No production transactions, payment operations, or private customer data were accessed. The coordinator separately verified public `GET /api/config` reports café and print enabled and `sampleShops` false. This confirms public feature configuration only, not order flow, payment success, worker health, or actual data freshness.

## Coverage and evidence

| Area | Coverage | Evidence |
|---|---|---|
| Café student order lifecycle | Reviewed routes, server-side pricing/slot checks, idempotency, order/pay/cancel paths, events, staff/admin endpoints | `backend/internal/cafe/{cafe.go,orders.go,pay.go,staff.go,admin.go}` and `backend/migrations/20261105000040_cafe.sql` |
| Café Kaspi | Reviewed invoice creation, signed webhook, operation reconciliation, poller, refund paths, cashier session provider | `backend/internal/cafe/pay.go`, `backend/internal/cafe/payments/*`, `backend/internal/shopkit/kaspi.go` |
| Print quote/job lifecycle | Reviewed upload/quote/create/pay/price/cancel and operator/admin routes, price calculations, queue and pickup flows | `backend/internal/printshop/{printshop.go,jobs.go,pay.go,pricing.go,staff.go,admin.go}` and `backend/migrations/20261105120060_print.sql` |
| Print files and retention | Reviewed type inspection, disk storage, signed downloads, account-delete hook, retention worker | `backend/internal/printshop/{files.go,extras.go}` |
| Runtime wiring | Route registration, feature gates, in-process pollers and deploy defaults | `backend/internal/server/routes_cafe.go`, `routes_print.go`, `docker/.env.example`, `docker/docker-compose.yml` |
| Operational deployment | Public config verified by coordinator (café + print enabled, sample shops false); worker/service health not independently inspected | `GET /api/config`, `docs/cafe.md`, `docs/print.md`, `docker/vps-apply.sh` |

## Route and worker inventory

- Café public reads are `GET /api/cafes` and `GET /api/cafes/{id}/menu`. Student routes cover create, mine/detail, cancel, and pay under `/api/cafe/orders`. Signed Kaspi webhook is `POST /api/cafe/kaspi/webhook`. Staff and admin route groups are registered in the same feature-gated `cafe.Routes` call. See `backend/internal/cafe/cafe.go:104-120` and `backend/internal/server/routes_cafe.go:15-20`.
- Print routes cover public shop/catalogue reads; authenticated upload/delete, quote, job create/list/detail/cancel/price-response/pay; signed short-lived file download; plus staff, extra, and admin groups. All are feature-gated. See `backend/internal/printshop/printshop.go:121-142` and `backend/internal/server/routes_print.go:9-15`.
- `server.StartBackground` starts café and print pollers in the API process. Café polls every `CAFE_POLL_SECONDS` (default 15); print polls every `PRINT_POLL_SECONDS` (default 15), also sending ready reminders and running file retention. Both skip work while their feature is off. See `backend/internal/server/routes_cafe.go:22-30`, `backend/internal/cafe/pay.go:571-590`, `backend/internal/printshop/pay.go:436-466`.
- Café poller checks at most 50 oldest pending payments per pass, times out old pending invoices, and cancels unpaid orders. Print has the analogous 50-payment pass and cancels unpaid jobs with an agreed price. Payment reads are reconciled through row-locked transitions. See `backend/internal/cafe/pay.go:599-659` and `backend/internal/printshop/pay.go:479-535`.
- Print file retention is in-process, not a systemd timer. The worker marks database rows deleted in a transaction, commits, and then removes bytes from disk. See `backend/internal/printshop/files.go:642-699` and `backend/internal/printshop/pay.go:453-462`.

## Findings

### P2 — retention can permanently strand bytes after a filesystem deletion error

`Retain` first commits `deleted_at` / `files_deleted_at`, then calls `removeFile`. On a removal error it only logs and still returns a nil error and counts the file as deleted (`backend/internal/printshop/files.go:668-698`). Future retention passes filter out `deleted_at is null` and `files_deleted_at is null`, so they will not retry those bytes. The user-facing file is logically inaccessible, but the private upload remains on disk indefinitely and the worker reports success. This is a confirmed source-code failure mode; no actual production removal failure or leaked file was observed. Keep a retryable deletion state until removal succeeds, or use a durable deletion queue/reconciler and surface failures in health/metrics.

### P2 — account deletion can leave file metadata and bytes inconsistent on partial failure

The account deletion hook updates all matching file rows to `deleted_at` and removes each corresponding file before the enclosing database transaction commits (`backend/internal/printshop/files.go:703-717`). If removal fails partway through the list, the function returns an error and the database transaction can roll back, while earlier filesystem removals cannot be rolled back. The result can be active rows pointing to missing bytes, with remaining rows/files undeleted. This is a confirmed code-level partial-failure condition, not an observed production event. Move filesystem work out of the DB transaction and persist per-file deletion intent/status for retry, or otherwise make the operation idempotently reconcilable.

### P2 — print Kaspi webhook depends on café feature routing

Print registers its reconciliation handler with `shopkit`, but the only webhook route is `POST /api/cafe/kaspi/webhook`, registered behind `FEATURE_CAFE` (`backend/internal/shopkit/kaspi.go:334-353`, `backend/internal/cafe/cafe.go:104-119`). When print is enabled and café disabled, sidecar webhook deliveries are rejected by the café feature gate and cannot reach the print handler. The print poller still queries payment status every 15 seconds, so this is a webhook delivery/retry and latency degradation rather than a demonstrated permanent loss of payment reconciliation. The public config currently has both features enabled, so this split configuration was not observed in production. Move the shared endpoint to an always-registered payments route or gate it on either consumer being enabled.

### Other reviewed payment safeguards

The reviewed checkout has safeguards for several high-impact state transitions: totals are calculated from catalog data; order/job creation uses idempotency keys; payment reconciliation records the paid state once under database row locks; webhook duplication is persisted with unique operation/event keys; and the API records audit events for transitions. Café tests exercise concurrent webhook/poller/status reads and assert one paid event (`backend/internal/cafe/cafe_test.go:569-610`). Print tests cover late payment after a pickup-method switch and after a price change, including refund handling (`backend/internal/printshop/printshop_test.go:928-965`). These are source and test observations, not production verification.

### Public config is enabled, while worker and transaction health remain unverified

The student-facing sample classifier eliminated the single raw result in each catalog. Neither catalog had a student-visible partner at check time. A production container listing filtered for StudentHub included no running Kaspi sidecar. An independently hosted provider was not ruled out. [Runtime evidence](../SITE_BACKEND_AUDIT_2026-11-30.md)

The coordinator's read-only public `/api/config` check reports `cafe=true`, `print=true`, and `sampleShops=false`, so these features are publicly enabled in the checked deployment. The committed example environment still defaults both off, and café Kaspi uses an optional Compose profile (`docker/.env.example:10-41`). Neither public configuration nor source confirms that a real merchant session is configured or that pollers, retention, and the `kaspi-pos` sidecar are healthy. Production order/payment transactions and underlying freshness were not tested.

## State and data handling notes

- Café and print totals are integer tiyn and constrained to whole tenge for Kaspi. Print quote and final job creation both calculate prices server-side. Café order creation serializes each student's order attempts and locks the café row while checking slot capacity. See `backend/internal/cafe/orders.go` and `backend/internal/printshop/jobs.go`.
- Café payments go directly to the café’s merchant account. Print payments go directly to each shop’s account through the shared optional Kaspi sidecar. Student Hub stores encrypted cashier sessions and payment references, not customer funds. This is the documented architecture in `docs/cafe.md` and `docs/print.md`.
- Print file storage is outside PostgreSQL and is explicitly excluded from `pg_dump` according to `docs/print.md`. A database restore without corresponding upload storage will preserve job metadata while losing document bytes. Backup/restore completeness was not operationally verified in this audit.
- The new migration mentioned elsewhere in the current checkout is unrelated to these modules. Café and print schema reviewed here is from migrations `20261105000040_cafe.sql` and `20261105120060_print.sql`.

## Tests and follow-up verification

Existing targeted regression coverage includes café exactly-once payment reconciliation (`TestWebhookMarksPaidExactlyOnce`) and late payment after pickup switch (`TestOldQRPaidAfterSwitchToPickup`), plus print late payment and stale-price refund behavior (`TestOldQRPaidAfterPickupSwitchOrPriceChange`). No test suite was run for this audit. Production poller/retention health and actual print file deletion outcomes were not checked. No conclusion about successful live orders or merchant payments can be made from public feature configuration alone.
