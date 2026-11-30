# WhatsApp certificate PDF delivery binding

A certificate queued from WhatsApp now keeps the server-issued tracking reference for that application and Platonus account. Before looking up an application or downloading its PDF, the reader checks that reference against the currently authenticated account through a pinned Platonus session. If another account uses the same application number, the pending delivery is discarded before the PDF lookup. Ordinary browser PDF reads continue to use the student's currently linked account.

The reader attaches the verified link generation to each notification and PDF. The private outbox checks that generation when it stores a certificate delivery and again when it hands the delivery to the WhatsApp transport. An explicit link change starts a new generation. Routine refresh of the same link preserves it. A routine refresh that races an explicit link change cannot load the replacement credentials or overwrite the replacement session. The PDF reader can refresh an already expired session before pinning the same link. A 401 during a pinned read ends that check, and the next pending check can open the refreshed session. The certificate writer still uses its no-refresh transport.

## Handling existing work

Migration `20261205001600_wa_certificate_delivery_binding.sql` adds the link generation and key for pending delivery. Repeated scheduling of one provider application shares a pending row. Two providers can reuse an application number without replacing each other's rows. Pending rows and outbox rows without a verifiable binding are discarded as they come up for processing. A legacy request can still be checked in the certificate list under the correct university account.

Temporary provider, session, and rate-limit errors retain a pending row through the existing wait window. A local lookup failure postpones the check. The worker only produces a timeout notice when it has verified the associated link. A positive account mismatch ends the check immediately. The outbox can suppress deliveries until handoff. It cannot recall a document the external transport already received. The existing separation between removing a pending row and committing the outbox enqueue also remains.

Apply the migration with the updated certificate worker. The old pending writer uses the previous uniqueness constraint and the old outbox reader does not enforce the generation check.

## Verification

The PostgreSQL and mocked provider cases cover an application number reused after relink, missing legacy binding, a relink after fetch and after enqueue, routine refresh after an actual 401, a relink during routine authentication, repeated scheduling, and recovery from a temporary PDF error. The test PDFs and WhatsApp deliveries stayed in local fixtures.
