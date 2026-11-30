# Platonus certificate retry and submission verification

A failed preflight can now be retried with the same key. Once a university write may have happened, a retry checks Platonus before it can perform another write. SIVA records acceptance only after a recognized university acknowledgement or a matching application status that confirms submission. The website and WhatsApp use the same handler. WhatsApp reports a known but unconfirmed application by number and continues checking for its PDF.

## Request recovery

- The per-student PostgreSQL advisory lock serializes certificate writes. The ledger records whether the application list was still being checked, draft creation may have been dispatched, an editable draft was identified, or submission may have been dispatched. Each checkpoint is committed before the corresponding provider write.
- A failed application-list check leaves a retryable preflight. The unchanged form can resume under its existing key without another reservation or audit entry. The ledger binds an unfinished key to the form with a keyed digest. It stores neither the organisation nor the reason text.
- An ambiguous create saves the pre-create list of application IDs for the service and a keyed digest of the university account. A later confirmed request can reuse the sole new draft matching the account, service, and attempt window. An empty list or several possible matches leaves the result unknown. If the university already shows a matching advanced application, SIVA reports its reference without submitting.
- The provider ID is durable before submission. After a potentially sent submit, a saved draft, missing row, malformed body, or timeout leaves the result unknown. Same-key retries and fresh application-list reads can reconcile a known ID to an accepted or rejected state. They never repeat the submit POST from a saved status alone.
- A verified response and the corresponding service-success increment commit in one PostgreSQL transaction. If persistence fails, the handler reports the failure and includes the known application ID. Recovery reads the provider before completing the ledger.
- An already-open external application retains its existing conflict behavior. An editable external draft can be reused after a valid confirmation. If a confirmed new key takes over an unsubmitted draft, the original key replays the reference and both keys share one application and one daily-limit slot.

## Deployment and limits

Migration `20261205001300_platonus_cert_checkpoints.sql` adds the checkpoint metadata and expands the state constraint. The ledger remains keyed to the SIVA user and covered by its existing ownership policy. Provider account metadata and the form digest are cleared on resolution. Roll out the migration and then replace the certificate writer. An older binary does not recognize the new unresolved states, so avoid running it alongside the new writer or restoring it while those requests remain unresolved.

Older rows with status zero did not record where the failure occurred. They now receive an honest pending-verification result when a fresh list cannot identify a matching advanced application. The provider exposes neither an idempotency key nor a definitive negative acknowledgement for a missing row. An interrupted write can therefore stay unresolved if Platonus never exposes evidence of its outcome. Elapsed time alone cannot safely authorize a second official application. Historical service-success counters remain as recorded because the old ledger does not retain the provider acknowledgement.

Run the SSC, live Platonus, and WhatsApp certificate tests against local PostgreSQL and the fake university. The verification cases cover preflight failure, dropped create response with delayed visibility, same-key concurrency, existing draft reuse, provider-account and PostgreSQL ownership checks, malformed or empty submit responses, a draft-only upstream state, authoritative acceptance, repeated WhatsApp PDF enqueue, and a database failure after successful submission. No real credentials, applications, PDFs, or WhatsApp messages are needed.

The original findings are documented in [the backend audit](SITE_BACKEND_AUDIT_2026-11-30.md), [the academic endpoint audit](site-audit-2026-11-30/backend-academics.md), and [the integrations review](SITE_INTEGRATIONS_REVIEW_2026-11-30.md).
