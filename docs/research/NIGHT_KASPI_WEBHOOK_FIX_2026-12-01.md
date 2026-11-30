# Kaspi terminal webhook delivery

The sidecar writes each terminal notification to the existing private `tracked-payments.json` volume before delivery. It keeps the original operation and cashier session and retries the same signed request body. After a direct HTTP 2xx response from the SIVA webhook, the sidecar also checks for a JSON receipt containing `ok: true` and a nonempty `outcome`. SIVA sends this receipt after the webhook transaction commits. A `duplicate` receipt confirms delivery because SIVA already stores each operation and event once. Generic subscribers retain their direct HTTP 2xx contract.

Each subscribed URL gets up to three attempts, with delays of five and thirty seconds following a failed attempt. The sidecar stores each attempt before sending, rejects redirects, and retains exhausted notifications for manual reconciliation. A crash between recording an attempt and sending it can consume that attempt. The persisted body remains available for reconciliation. The SIVA receipt confirms storage of the callback. The recorded `outcome` carries the business result, including `unknown_operation` and `amount_mismatch`.

QR expiry starts a ten-minute status reconciliation window under the original cashier session. The sidecar checks provider status before emitting a local expiry and can send a later success for the original operation even after a replacement QR settles. Expired QRs that had already been deleted by an older sidecar require reconciliation from other records.

The sidecar uses the existing Compose URL and data volume. On startup it copies old pending records from `webhook-retries.json` into the tracking state before removing the old file. A rollback to the previous image requires preserving the current volume and reconciling queued deliveries because the old image only reads its old retry format. The fix requires no database migration.

The signed SIVA endpoint is available when either `FEATURE_CAFE` or `FEATURE_PRINT` is enabled. The existing Compose URL and signing secret work with café-only, print-only and combined installations.

Loopback tests use a fake Kaspi status endpoint, a fake receiver, and a temporary private data directory. They cover HTTP rejection followed by acknowledgement, restart with an unsent event, duplicate tracking, delivery retry limits, redirects, invalid receipts, legacy state and late settlement on an expired QR. The sidecar remains disabled on SIVA production.
