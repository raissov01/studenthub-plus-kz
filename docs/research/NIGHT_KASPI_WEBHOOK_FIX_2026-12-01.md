# Kaspi terminal webhook delivery

The sidecar writes each terminal notification to the existing private `tracked-payments.json` volume before delivery. It keeps the original operation and cashier session and retries the same signed request body. After a direct HTTP 2xx response from the SIVA webhook, the sidecar checks for a JSON receipt containing `ok: true` and a resolved `outcome`. SIVA sends this receipt after the webhook transaction commits. A `duplicate` receipt confirms delivery when it includes the resolved `previousOutcome`. Generic subscribers retain their direct HTTP 2xx contract.

Each subscribed URL gets up to three attempts, with delays of five and thirty seconds following a failed attempt. The sidecar stores each attempt before sending and rejects redirects. Concurrent calls join the same polling cycle. A crash between recording an attempt and sending it can consume that attempt.

After the last failure, the sidecar moves the unresolved body to the private `webhook-deadletters/` directory. It retains up to 128 records and 8 MiB for 14 days and logs when older records age out or the archive reaches capacity. The sidecar reserves space before creating a payable operation and answers with HTTP 503 if all 128 tracking slots are in use. Provider creation and status responses are limited to 64 KiB. A payment that still lacks a final provider status after 24 hours emits `payment.lost`.

An event can arrive while SIVA is still registering the operation. The receiver records `unknown_operation` and returns HTTP 409. Redelivery reclaims that receipt and attempts reconciliation with the original amount and status. Once it records a final outcome, subsequent deliveries are idempotent. Upgrade the backend receiver first so duplicate receipts include the original outcome. The old receiver's duplicate receipt leaves the delivery pending.

QR expiry starts a ten-minute status reconciliation window under the original cashier session. The sidecar checks provider status before emitting a local expiry and can send a later success for the original operation even after a replacement QR settles. Expired QRs that had already been deleted by an older sidecar require reconciliation from other records.

The sidecar uses the existing Compose URL and data volume. On startup it copies old pending records from `webhook-retries.json` into the tracking state before removing the old file. A rollback to the previous image requires preserving the current volume and reconciling queued deliveries because the old image only reads its old retry format. The fix requires no database migration.

The signed SIVA endpoint is available when either `FEATURE_CAFE` or `FEATURE_PRINT` is enabled. The existing Compose URL and signing secret work with café-only, print-only and combined installations.

The Node 22 image preserves oversized numeric operation IDs as decimal strings on QR and invoice creation. The creation routes return an error for an invalid operation ID or a failed tracking write. Runtimes without access to the original JSON number reject oversized numeric IDs.

Loopback tests use a fake Kaspi status endpoint, a fake receiver, and a temporary private data directory. They cover HTTP rejection followed by acknowledgement, restart with an unsent event, duplicate tracking, delivery retry limits, redirects, invalid receipts, legacy state and late settlement on an expired QR. The sidecar remains disabled on SIVA production.
