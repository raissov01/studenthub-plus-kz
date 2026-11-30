# Platonus academic sync link generation

An academic sync claims the current Platonus link and records its generation in the claim transaction. The session opener uses that generation before it can refresh an expired token. Refreshing the same account keeps its generation. Disconnecting and explicitly reconnecting creates a new generation.

Provider requests run outside database transactions. Each snapshot, grade history update, faculty mapping, profile fill, and sync outcome checks and locks the claimed link within its write transaction. An expired-session outcome uses that same transaction to mark the link expired. A response from a disconnected or replaced link ends the old run without changing the replacement's data, status, cadence, or running claim. The explicit session storage change releases a running claim from the superseded generation while retaining the cached data and cadence for in-place reauthentication.

The subject short-name cache contains shared course codes and titles. Each model call checks the generation before dispatch, and cache persistence checks it again inside the write transaction. A model request admitted before unlink can still finish because the model runs outside the transaction.

New grade and application-status notices check the link when the inbox and outbox rows are accepted. Notification dispatch begins after that transaction releases the lock. A notice accepted before the link changes remains eligible for delivery, including delivery after the link changes. The separate term-specific gradebook endpoint and certificate flows are outside this change.

## Verification

Local PostgreSQL tests pause a synthetic provider gradebook response, a provider failure, and a session rejection while the link is disconnected or replaced. They check that the old work stops, the replacement's running claim and active status survive, and a new sync writes the replacement's academic data. A held model response verifies that a replaced generation cannot publish course names to the shared cache, and a multi-chunk fixture checks that later model calls stop. Auth tests check that an obsolete generation cannot refresh a replacement session and the current generation can refresh its own session. Notification tests check that stale acceptance creates neither inbox nor outbox rows and current acceptance still works. The provider, model, and notification fixtures use synthetic data.
