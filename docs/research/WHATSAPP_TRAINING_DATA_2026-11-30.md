# WhatsApp examples for future SIVA model training

The private WhatsApp assistant can retain selected text turns after the person explicitly opts in. Each example enters a review queue. A reviewer can approve a sample for a local JSONL export or reject it. Capture, review and export are separate operations. Model fitting and external transfers require a separate workflow.

## Consent and deletion

An absent grant means capture is off. The grant covers future turns in one private chat under its current guest or linked-account identity. The handler reads the grant before processing a turn. A database check at capture time verifies that the same grant is still current. Re-enrollment creates a fresh grant after revocation. An answer already in flight under an earlier grant stays ineligible.

In a private WhatsApp chat, “How is my data used?” reports the current preference. “I consent to using my conversations for training” opts in. “Do not use my conversations for training” withdraws consent. The same choices are available in Kazakh and Russian.

Turning off capture deletes the grant and every stored example that depends on it, including approved examples. Linking a guest chat clears its guest consent. Unlinking, deleting the account or replacing its WhatsApp chat clears the linked grant and its examples. The preferences and examples are server-only tables with row-level security and revoked application-role privileges.

A grant expires 90 days after explicit opt-in. Repeating the on command during an active grant leaves its original deadline in place. Each example also has a maximum lifetime of 90 days. Eligibility checks both deadlines. A startup and periodic sweep can remove up to 256 expired examples and 16 expired grants per pass. Deleting a grant cascades to its examples. An unavailable database or stopped server delays cleanup. Deletion applies to live rows. Database backup retention and previously written local exports require separate handling by their custodian.

## Captured fields

Each retained turn contains a user question, assistant reply, selected action kinds, language, result category, configured model identifier and the agent version. The dataset omits message history and source material. A keyed digest deduplicates the incoming message under the grant. The database stores consent under a purpose-specific keyed pseudonym and keeps the linked binding needed for deletion. Per-example encryption derives a separate key from the training purpose, grant, sample ID and pseudonym. The account scope also participates in authenticated encryption.

The handler supplies a conversational answer with explicit result metadata. Only ordinary text turns in private chats qualify. Media, forwarded messages, bot messages, group traffic, personal-record operations, record-backed follow-ups and unsupported tool or result kinds are excluded. Local checks inspect both sides of the exchange. They discard the whole example when they detect contact details, identifier-like strings, credential patterns, private-record terms, names in common patterns, URLs or sensitive topics. A number must be attached to an educational quiz count to qualify. The filter can discard harmless material. Free-form language can contain indirect identifiers that pattern checks miss, so the reviewer must check every candidate before approving it.

The database admits up to 64 examples per grant, 8,192 examples and 64 MiB of ciphertext across the dataset. There are at most 8,192 grants. Each ciphertext is limited to 32 KiB. Capacity pressure skips new capture while preserving existing examples. The assistant's normal 24-hour encrypted checkpoint uses its own store and expiry.

The WhatsApp data key derives the training lookup and encryption keys. A rotation that discards the old key makes older guest grants unreachable by chat and loses the ability to decrypt their samples. A rotation procedure should migrate those grants under the old key or erase the old training store before retiring it.

## Local review and export

Trusted code inside the backend can call the following helpers. They are not mounted as HTTP endpoints.

| Function | Operation |
| --- | --- |
| `GetTrainingConsent(ctx, s, chat, uid)` | Read the current grant before handling a private turn. A zero UID represents a guest. |
| `SetTrainingConsent(ctx, s, chat, uid, enabled)` | Apply an explicit choice. Turning off erases the grant and examples. |
| `RecordTrainingExample(ctx, s, grant, incoming, turn)` | Validate and capture an eligible turn as pending. A false result means it was skipped. |
| `ReviewTrainingExamples(ctx, s, afterID, limit)` | Read up to 100 pending samples, ordered by opaque review ID. |
| `SetTrainingQuality(ctx, id, quality)` | Set an explicit review decision of `approved` or `rejected`. A reviewer may withdraw an approval. |
| `ExportApprovedTrainingJSONL(ctx, s, writer)` | Write one approved, unexpired example per line to the supplied writer. Returns the number written and any error. |

An export contains message roles and contents, action names, language, result, model and agent version. It omits review IDs, grant IDs, pseudonyms, account IDs and incoming transport IDs. Each export is a snapshot of eligible approvals. If an export reports an error, discard the partial output. A new export reflects subsequent withdrawals and expiry. For example, an educational sample can be represented as follows.

```json
{"messages":[{"role":"user","content":"What is inertia?"},{"role":"assistant","content":"Inertia is the tendency of matter to resist changes in velocity."}],"actions":["chat"],"language":"en","result":"answered","model":"fixture-model","agentVersion":"siva-wa-agent-2026-11-30-v1"}
```

The PostgreSQL tests use disposable fixture chats and accounts. They exercise default-off capture, consent generation, binding changes and deletion, filtering of private content, encryption and ciphertext swapping, review decisions, approved-only export, quota enforcement, expiry and application-role denial.
