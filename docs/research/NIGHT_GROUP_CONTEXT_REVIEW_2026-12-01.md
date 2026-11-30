# Independent review of WhatsApp group context

Reviewed `agent-night-group-context` at `8666e9a9` against `33a58610`. The review covered group routing, encrypted storage, retention, removal and the WhatsApp transport. All inspection and test preparation used the local worktree and synthetic messages. The diff passed `git diff --check`. The shared test lock was occupied, so this review relies on static inspection and leaves the package test results to the implementation run.

## Findings from the initial diff

1. The keyword fallback could recognize and answer a message that did not name, mention or reply to the bot. The storage condition originally accepted those successful replies. The revised condition requires explicit addressing while preserving keyword replies. The database fixture covers both behaviors.
2. The transport extracts captions from group video and document messages without forwarding a document object. The original API condition used only that object to detect an attachment. The revised transport sends attachment presence with the caption, and the API uses it in the retention decision. The parser fixture verifies the attachment bytes and metadata stay out of the request for documents and videos.
3. The initial retention guard accepted a question containing `I live at 10 Fictional Lane` and could also accept a reply containing somebody's address. The revised guard checks explicit disclosure and credential phrases on both sides of an exchange. A positive fixture checks that public historical names remain eligible.
4. Normal group reply delivery could return the same confirmed membership error used by the outbox, but its send failure path only logged the error. Without a separate leave event or pending outbox item, a new context row could remain until expiry. The revised transport checks for confirmed membership failures at the send boundary shared by ordinary replies and the outbox.
5. A provider response such as `I cannot help with that request` could pass output checks and enter history even though the model declined the request. The revised storage guard recognizes common direct refusal phrases in supported languages. Deterministic refusals and failed completions are already excluded before storage.

## Storage and removal

The encrypted row binds the payload to its group HMAC and revision. Reads enforce expiration and validate the pair shape and limits before passing context to the model. A fresh cache reloads an eligible row. SQL writes compare revisions and serialize admission with removal. When removal wins, a stale revision cannot update a prior row and a stale generation cannot insert a first row. The API fixture exercises authenticated deletion, existing-row and first-row races, and the ability to start a new window from fresh input.

The memory fallback has the same per-group limits. A healthy database read replaces the fallback, including when the row is missing, expired or unreadable. In the current single-API deployment, a removal clears the local fallback before attempting the database delete. A second API process with a populated local cache could still use that cache during a database outage until expiry or a later successful read.

The transport bounds each `/gone` report to three attempts, checks request cancellation, and suppresses simultaneous reports for the same group. The full change requires migration `20261205001400`, the updated API and the updated WhatsApp transport. If the services are released separately, the transport can ship first. The old API decoder accepts unknown JSON fields, so that order avoids a window where the new API receives unmarked attachment captions from the old transport. All production actions were outside this review.
