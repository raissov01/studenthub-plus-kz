# WhatsApp assistant memory

Durable memory layer for the WhatsApp assistant (`backend/internal/wabot/longmem.go`, `longmem_facts.go`,
migration `20261205002100_wa_memory.sql`). It is a library: no planner calls it yet (stage 2 wires it in).
It does not replace `memory.go` (in-process cache), `wa_group_context` (the group's 30-minute window) or
`wa_agent_threads` (the agent checkpoint).

## Tables

| Table | Holds | Key | Cascades with |
|---|---|---|---|
| `wa_mem_messages` | one message of a private or group chat, body sealed | `id`, scope `chat_hash` | the WhatsApp binding (private rows of a linked chat), the account |
| `wa_mem_summaries` | the folded older part of a chat, sealed | `chat_hash` | same |
| `wa_mem_facts` | one fact about an account, value sealed | `(user_id, key)` | the account |

* `chat_hash` is 24 hex of an HMAC of the chat id. Private chats use the label `chat` (equal to
  `wa_links.agent_chat_hash`), groups the label `mem-group`, so the same id never collides across kinds.
* Every sealed value uses AES-256-GCM (`Settings.Seal`) with a key derived from `WA_DATA_KEY`, the row's scope and its
  own random `rev`; the account id is the GCM additional data. A ciphertext moved to another row, chat or user
  does not open; a row that does not open is skipped, never shown.
* RLS is on. `app_user` has `select` of its own rows only (the data export); the server is the only writer.

## Behaviour

* **History.** `AppendTurn` / `AppendMessage`; at most 200 rows per private chat and 100 per group (oldest dropped),
  4000 characters per message. Text with a password, API key, token (also the bot's own configured keys), phone number or card number (Luhn) is never stored.
* **Window.** `BuildContext(ctx, chat, userID, Budget{Total})` returns `{Summary, Recent[], Facts[], Tokens}`.
  Tokens are estimated pessimistically (`MemTokens`: 2 characters per token, as Kazakh Cyrillic runs, + 4 per item). Facts take at most a quarter of the
  budget, the summary a third, the rest holds the newest messages that fit whole; the window starts with a user turn.
  `Tokens` never exceeds the budget (default 2000). `PromptContext.Render()` gives facts and summary as text.
* **Summary.** `Compact(ctx, chat, Summarizer)` folds everything older than the verbatim window
  (`RecentTokens`, 1200) once at least 6 old messages exist; the newest exchange always stays verbatim. `Summarizer` is `func(ctx, []chat.Msg) (string, error)`;
  the previous summary arrives as a first `system` message. This package imports no model. The write is guarded
  by the summary's `rev`: a concurrent compaction gets `ErrMemConflict` and changes nothing; messages appended meanwhile
  stay. If the folded rows disappear while the summarizer runs (a forget, an expiry), nothing is written (`ErrMemConflict`). A failed summarizer deletes nothing. An unsafe summary (secret; for a group, personal data) is dropped.
* **Retention.** `WA_MEMORY_PRIVATE_DAYS` (30) and `WA_MEMORY_GROUP_DAYS` (7) set `expires_at` of every message and of
  a summary (from its last update). Expired rows are invisible at once and removed by `sweepAgentState`
  (bounded passes, the existing periodic worker). Facts have no expiry: they live until forgotten or the account goes.
* **Facts.** Private chats only, bound to the account: `UpsertFact(userID, key, value, source)`, `Facts`, `ForgetFact`.
  Keys are lowercase identifiers (`name`, `group`, `language`, `subjects`, `preferences`, `note`, or any other of that
  shape), values at most 300 characters, source one of `user`, `agent`, `account`, `import`, plus `updated_at`.
  At most 50 per user: the check and the write run under a per-user advisory lock, so parallel writers cannot exceed it
  (`ErrFactLimit`).
* **Forgetting.** `IsForgetRequest(text)` recognises a whole message such as «Мені ұмыт», «жадыңды өшір»,
  «забудь меня», «forget me». `ForgetMe(chat, userID)` deletes all facts of the account and all messages and summaries of
  the chat and of the account. The turn that asked for it must not be appended afterwards. `ForgetChat` clears one chat
  (a group reset). `ForgetMe` with a `userID` that is not linked to that chat returns `ErrMemScope` and erases nothing.
* **Guest rows.** Rows written before a chat was linked have no account; linking the chat (trigger `wa_mem_claimed_link`) deletes them, so a number that changed hands never opens its previous owner's guest conversation.
* **Binding.** Unlinking deletes the history of that chat (FK cascade); moving the account to another number deletes
  the old chat's history (trigger `wa_mem_replaced_link`). Facts stay with the account.
* **Account deletion and export.** All three tables cascade from `users`; the deletion fixture in
  `internal/server/deletion_test.go` covers them. `GET /api/me/export` has a `whatsappMemory` section with facts,
  messages and summaries of the account, decrypted for its owner (only counts and timestamps if the key is missing).

## What «forget me» does NOT cover

`ForgetMe` erases only the three tables above. It does not touch, and stage 2 or ops must handle separately:

* `wa_agent_threads` (24-hour checkpoint) and the in-process cache `privateConversations`: the stage-2 agent clears them;
* `wa_agent_jobs` (24 hours), `wa_outbox` deliveries already queued, `wa_training_*` consents and examples (revoke
  through their own flow);
* group rows and `wa_group_context`: groups hold no personal rows of the user, and a group is reset by `ForgetChat`;
* database backups (daily dump) until they rotate.

## Privacy rules

1. A group never gets facts: `BuildContext` for a group returns none whatever `userID` is passed, group rows never
   carry a user, and group text passes the same filter as `wa_group_context` (no contacts, identifiers, e-mail,
   «my name is …», other people's data).
2. A private chat gets facts only when `userID` is the account linked to exactly that chat; a guest or a wrong user id
   gets none, and a guest chat cannot write rows under an account (FK).
3. Nothing from one chat reaches another: every read is keyed by the chat's own hash.

## Not done here (stage 2)

Calling `AppendTurn`, `BuildContext`, `Compact` and `IsForgetRequest` from the planner; deleting the in-process cache and
`wa_agent_threads` history on «Мені ұмыт»; choosing when to compact.
