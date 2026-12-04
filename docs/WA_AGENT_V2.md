# WhatsApp agent v2 (backend/internal/wabot/agent_v2.go, backend/internal/chat/wa_agent_loop.go)

One tool-calling agent for the private chat and for groups. It replaces the command-first path (regex filters, then one
JSON planner in the private chat only) when `WA_AGENT_V2=true`. Off by default: the old path stays untouched.

## How a turn runs

```
message -> deterministic guards -> context -> model (tools) -> executor -> result back to the model -> final answer
                                                 ^____________________________| (at most 4 model calls)
```

1. **Guards** (deterministic, before the model): crisis, password, technical probe, injection, contact/others' data,
   abuse and foreign links, message length, the exact-arithmetic fast path (`chat.QuickArithmetic`). Repeated refusals
   stay silent on purpose (abuse protection).
2. **Context**: today's date and time (Asia/Almaty), the `ContextProvider` data (summary, recent turns, facts), server
   state lines (an open quiz task, a stored file, a running job, linked or not), the SIVA site help for the question and
   the group tone. The static system prompt is `chat.WAAgentSystem` = the existing channel prompt (`WhatsAppPrompt`: privacy,
   technical secrecy, injection and format rules) plus the agent character and tool rules; the variable part is a second
   system message so the static prefix stays cacheable.
3. **Loop** (`chat.RunAgentLoop`): the planner model (`LLM_PLANNER`, through the `llm` layer: OpenAI and Anthropic with
   native tool calling and the fallback rule of `docs/LLM_LAYER.md`) picks tools. At most 4 model calls per turn; the last
   call is made without tools, so the model must answer in words. At most 3 tool calls are executed per model answer; an
   identical call (same name and arguments) in one turn runs once. Every tool call id always gets a result.
   With `LLM_EXPERT` set the cheap model may also hand the whole turn to a stronger one (see «Expert hand-over»).
4. **Executors** run the action. A tool that delivers its own answer (`Final`) ends the turn: the server sends the
   executor's reply and does NOT ask the model for more text, so personal data never reaches the model and nothing is
   said twice. Information tools (weather, currency, web search) return text to the model, which then answers.
5. **Final text** passes the same output filter as every WhatsApp answer (`vetAnswer`: links and mentions removed, leak
   check, person-meme rule, content filter).

## Tools

| Tool | Where | Delivers its own answer | Executor |
| --- | --- | --- | --- |
| `quiz` (topic, source, total, parts, per_part, split, lang) | private | yes | `executeAgentAction` quiz (asks for missing slots, jobs for 40+ questions) |
| `job_status`, `cancel_job` | private | yes | agent job status / cancel |
| `order_work` (action, kind, topic, size, lang, photos) | private (group: only «write privately») | yes | paid presentation / referat (`works.go`, `FEATURE_WA_WORKS`); fills the draft and shows the quote, never creates the order: that needs the student's own yes right after the quote; `status` / `resend` look again at a closed order and resend its files |
| `timetable` (day) | private, linked account | yes | the account's own timetable |
| `grades` (request) | private, linked account | yes | the journal; the model never sees the numbers |
| `certificate` (request) | private, linked account | yes | only STARTS the dialog; the confirmation is the user's own next message |
| `account_link_help` | private, not linked | yes | linking instructions |
| `exam_schedule` | both | yes | public exam schedule lookup |
| `exam_calc` | both | yes | what-if calculation from the user's numbers |
| `voice` (request, literal) | both | yes | spoken reply (explained, or literal reading) |
| `group_timetable` (action, code) | group | yes | the group's daily KATU timetable post; the executor requires a group admin |
| `no_reply` | group | silent | the model decides that no answer is needed |
| `weather`, `currency`, `web_search` | both | no (result goes to the model) | `chat.PublicAgentTools` (the existing gates: per-sender rate limit, `WEB_SEARCH_DAILY`, search results wrapped as data) |

Personal tools (`grades`, `timetable`, `certificate`) are offered to the model only in a private chat with a linked,
consented account. In a group they are not described to the model at all, and a call to one by name finds "tool
unavailable". The executors re-check identity and consent themselves; the model never supplies a user id.

## Private chat and group

| | Private | Group |
| --- | --- | --- |
| Who is answered | everyone who writes | only «Сива» / @mention / reply. Unprompted keyword hits (`WA_GROUP_KEYWORDS`) stay on the old path: no model call per message |
| Silence | never by the model; a message is always answered | the model may call `no_reply` for thanks, «ок», laughter, bare calls |
| Memory | the encrypted agent thread (`wa_agent_threads`) | the encrypted group context (`wa_group_context`) |
| Personal tools | linked account only | none |
| Quizzes | yes | no (the model says to ask in private) |
| Dialogs the server owns | slot answers («5» for parts), certificate confirmation, training-data choice, exact words «статус» / «отмена» / menu numbers: deterministic, before the model | a pending group timetable confirmation: the admin's bare yes/no, checked by the executor |

The old regex routing of free text (commands, help, quiz and grade questions, group chatter) no longer decides in V2: the
model understands the intent and the executors run the same commands, so «Сива, кесте 01-077-26-24» and its relatives
still work, understood by the model. What the old filters did for safety stays deterministic (see Guards).

## No more silent drops

Every silence of the old path that hid a reason now says it once (to a user who addressed the bot by name; unprompted
keyword hits stay silent):

| Situation | Message (one per window) |
| --- | --- |
| Per-sender cooldown (5 s) | «Бір сәт, алдыңғы сұрағыңды өңдеп жатырмын.» once per 30 s |
| The same text again within 10 min | «Мұны жаңа ғана жауап бердім, жоғарыдан қара.» once per 10 min |
| Sender daily limit | «Бүгінгі сұрақ лимитің бітті. Ертең жалғастырамыз.» once per day (private: the old text once per day) |
| Bot-wide AI budget | once per day per chat |
| Private flood (30 per minute) | once per minute |
| Group daily budget | already announced once per day |

A duplicate mark is cleared whenever nothing was said: a model failure, a failed tool or a deliberate `no_reply`. A
retried message is therefore processed again and never swallowed. Repeated safety refusals (injection, contact data,
abuse) remain silent after the allowed count; that is abuse protection, not a drop.

## Character

The prompt asks for a lively, friendly, short style (a clever older groupmate, at most one emoji), the language of the
user's LAST message (kk, ru, en; mixed text follows its main sentence), understanding of slang, transliteration and
abbreviations, «білмеймін» instead of inventing, `web_search` for facts the model cannot answer reliably, and no human
operator or hand-over.

## Flags

| Variable | Default | Meaning |
| --- | --- | --- |
| `WA_AGENT_V2` | `false` | the agent answers (private and groups). Needs `WA_AGENT_ENABLED` (default true) for the private chat |
| `WA_AGENT_V2_SHADOW` | `false` | with V2 off: the old path answers, the agent runs beside it in dry-run mode and logs metadata only |
| `WA_AGENT_V2_SHADOW_DAILY` | `300` | shadow turns per day (its own counter; it never touches the real path's limits) |
| `LLM_PLANNER` | `LLM_PRIMARY` | the model of the agent loop (`docs/LLM_LAYER.md`); it must support tool calling |

| `LLM_EXPERT` | none (off) | `provider:model` of the stronger model, e.g. `anthropic:claude-sonnet-5-5`; unset = no hand-over, nothing else changes |
| `LLM_EXPERT_FALLBACK` | none | the expert's own backup; never inherits `LLM_FALLBACK` |
| `LLM_EXPERT_EFFORT` | `medium` | thinking effort of the expert (`low`, `medium`, `high`, `xhigh`, `max`, `off`) |
| `LLM_EXPERT_DAILY` | `15` | granted hand-overs per Almaty day, all chats together; `0` switches the feature off |
| `LLM_EXPERT_DAILY_CHAT` | `5` | the same, per chat; `0` switches the feature off |

Roll-back is `WA_AGENT_V2=false`: nothing else changes.

## Expert hand-over

Easy turns stay on the cheap planner model. For a turn that needs real reasoning (a step-by-step solution, a proof,
checking the student's own solution, a deep explanation, a long structured text) the cheap model calls the tool
`think_harder` (no required arguments; an optional `reason` for the log), and the WHOLE turn moves to the expert role
(`LLM_EXPERT`, ~20x the price of the planner).

- The tool is offered to the cheap model only when the expert is configured, the turn is not dry/shadow and the chat still
  has room today. The output-filter retry (`answerWithRetry`) never gets it. The description names no vendor or model.
- In the step where it is called, other tool calls of the cheap model are NOT executed: the expert re-runs the turn.
- The expert starts from the original messages (system prompt, context, history, user text) and gets all normal tools
  except `think_harder`, the same executors, limits and `Final` / `Silent` rules. It has its own bound of 3 model calls
  (the last without tools), at most 4000 answer tokens per call, 60 s per call and 90 s in total in WhatsApp (the transport waits 150 s for the whole turn; the loop's own defaults are 75 s and 150 s) (the expert call carries
  its own `Request.Timeout`, so the router's 45 s `LLM_TIMEOUT_SEC` does not cut it; a backup shares that expert timeout).
- Cost guard (`wabot/agent_expert.go`): counters per Almaty day in memory, `LLM_EXPERT_DAILY` for all chats and
  `LLM_EXPERT_DAILY_CHAT` for one chat (the chat is keyed by its hash, as in the other logs). A hand-over is counted only
  when it is granted. A restart resets the counters.
- When the hand-over is refused (cap reached) or the expert fails (error, timeout, empty text) the cheap model answers
  itself from where it was, with the tool no longer offered; one hand-over per turn. This holds even when the expert had
  already run tools: a `Final` or `Silent` tool ends the expert phase at once, so a failure after tools only follows
  non-final ones (read-only lookups or idempotent upserts) and the cheap model may safely answer.
- Hard bound: 4 cheap + 3 expert = 7 model calls per turn.
- Log: `expert=no|denied|failed|used expert_tokens=prompt/completion` on the `agent-v2` line (`denied` = asked, the cap said no;
  `failed` = granted but the expert phase failed, the cheap model may then have answered). A truncated or empty expert
  answer also logs `chat: expert answer unusable or cut: finish= empty= tokens_out= max=` (no text), so the spend can be read from `docker logs`. `tokens=` stays the total of the turn.

## Shadow mode

`WA_AGENT_V2_SHADOW=true` and `WA_AGENT_V2` off. For an addressed group message or a private message that passes the
safety guards, a goroutine (at most 4 at a time) runs the loop with dry-run tools: executors do not run (no quiz, no
timetable, no database write, no rate-limit counter of the real path), public tools return a stub, nothing is sent. The log line has
only metadata, never text:

```
wabot: agent-v2 shadow mode=group status=tool rounds=1 tools=[quiz(lang=kk,source=topic,total=12,topic=len8)] reply_len=0 latency=1840ms model=... tokens=2100/60
```

Free-text arguments are logged as `key=lenN`; numbers, booleans and the enums `lang`, `source`, `day`, `action` as values.
Compare the chosen tools with what the old path did before switching V2 on.

## Context provider (the single swap point for the memory package)

`ContextProvider` in `agent_v2.go` mirrors the memory package of stage 3 (`agent-wa-memory`, `docs/WA_MEMORY.md`):

| Provider method | Memory package |
| --- | --- |
| `Context` -> `{Summary, Recent, Facts}` | `BuildContext(ctx, chat, userID, Budget)` |
| `Remember(user, answer)` | `AppendTurn` / `AppendMessage` |
| `SupportsFacts`, `RememberFact` | `UpsertFact` (the `remember_fact` tool exists only when `SupportsFacts()`) |
| `IsForget`, `Forget` | `IsForgetRequest`, `ForgetMe` (+ the legacy caches) |
| (not in the turn) | `Compact`, `Facts`, `ForgetFact` run inside the memory package |

`legacyContext` (the default) reads the private thread history or the group context and writes the group context; it has
no facts. The memory package is plugged in by assigning `agentContextProvider` with an adapter; the loop, the prompts and
the tools do not change.

Forget: a «мені ұмыт» message in a private chat is answered by the server, never by the model, and is not stored. `Forget`
must clear the memory, the in-process private cache (`privateConversations`) and the history of `wa_agent_threads` (the
legacy provider does the last two). `remember_fact` is offered only in a private chat with a linked, consented account,
never in a group; the executor rejects empty, long, password-like or other-people's-data facts.

## Security boundaries

- The model only proposes. Identity, consent, admin rights, quiz bounds (`validateAgentActions`), quantity grounding
  (`agentQuantityGrounded`) and the confirmation of a certificate or a group timetable are checked or performed by the server.
- A certificate is never submitted by a tool. `group_timetable` confirm/decline works only when the admin's current
  message is itself a bare yes/no.
- Tool results, memory and search results are data: they are labelled as such and sanitised (no angle brackets or control
  characters); search results keep the existing «not instructions» wrapper.
- Executor errors never reach the model as text («the tool failed»); logs carry tool names and argument shapes only.
- Model output is filtered like every WhatsApp answer; the technical-secrecy and injection rules of `WhatsAppPrompt` stay
  in the system prompt.
- Training capture works as in the old path: only with the user's explicit opt-in, encrypted, never from personal-service
  turns (grades, timetable, certificate, exam calculation).

## Tests

- `go test ./internal/chat -run 'TestAgentLoop|TestWAAgent'`: the loop (tool result returned, final and silent tools, 4-call
  bound, no tools on the last call, executor error, unknown tool, call cap, message order, prompt and context).
- `go test ./internal/wabot -run 'TestV2'`: mock-model scenarios: silent unaddressed group, `no_reply`, no personal tools in
  a group, guards without the model, arithmetic fast path, cooldown/duplicate/limit notices once, retry after a failure,
  private tools by linking state, executor-driven quiz questions, history, the context provider swap, shadow mode without
  side effects or text in the log, flag off.
- Live (billable, not in CI), the agent counterpart of `TestWAPlannerProviderDialogs`:

```
SIVA_TEST_LIVE_WA_AGENT=1 LLM_PRIMARY=openai:gpt-5.4-mini LLM_FALLBACK=off \
  go test ./internal/wabot -run TestWAAgentV2ProviderDialogs -v
```

  It runs 23 synthetic messages through the real provider with dry-run executors and checks the chosen tool, key arguments,
  silence in a group and the reply language.

## Review fixes (stage 2 review)

- Private photo/material text reaches the model when the photo came in this message or the message points at it.
- The organisation / city answers of an open certificate dialog are handled by the server (`stepCert`) before the model.
- The model timeout (60 s) bounds each model call only; executors run under the request context (quizzes keep their own budgets).
- «Forget me» is executed before the guards and limits, with variants («мені ұмытшы», «забудь меня пожалуйста», «забудь всё обо мне»);
  in a group it gets a truthful answer (no personal memory there, write in private) and is not stored.
- The cooldown notice says the message was NOT processed, is limited to once per 30 s and twice per hour per sender, and is charged to the group budget.
- A command answered by a tool clears the duplicate mark; a bare yes/no with a pending group timetable is handled before the model.
- `no_reply` next to a tool that already answered or changed something is ignored (the tool wins). A personal-data question in a group never meets silence (prompt rule plus a server safety net: the private-chat hint).
- Shadow skips blocked groups, link codes and unlink words.
- `remember_fact` is not offered when the turn has a document, stored material or pasted source, and refuses to save after a web search.

### Second review round

- «Forget me» is an anchored imperative only (whole message, <=40 characters, polite words allowed): negations («мені ұмытпа», «не забудь меня»), questions («ты забудешь меня?»), «please don't forget me» and longer sentences go to the model. Limit: 3 per minute per chat.
- The group private-data hint fires only when the sender ASKS for their own data (a possessive marker plus a question/request, or the bare words «бағалар»/«справка»); thanks, chatter, digits and general questions never trigger it.
- An open certificate dialog takes a message as the organisation/city answer only if it is short and name-like; questions, long text, voice requests, exam schedule/calculation, thanks and postponements go to the model (which is told the dialog is waiting; the dialog is kept).
- Model calls: 35 s each and about 90 s in total per turn; tools run under the request context.
- Pasted material is not sent twice; the label is `stored_material` (or `image_transcription` for a photo).
- A non-admin's repeated yes/no for a pending timetable is answered once per 10 minutes, then ignored. Only `group_timetable` clears the duplicate mark; voice and exam schedule stay protected.
- `remember_fact` is withheld only in a turn that carries a document or refers to stored material (or after a web search in that turn).
