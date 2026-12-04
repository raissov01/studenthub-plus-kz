# LLM layer (backend/internal/llm)

One provider-independent client for every AI feature: the web chat, the WhatsApp planner and answers, quiz
generation and photo reading, the notebook, the feeds classifier and the short-names job. Embeddings stay on OpenAI
(`chat.Embed`).

## Interface

`llm.Client`: `Complete`, `CompleteJSON(req, schema)`, `CompleteTools(req, tools)`. Vision is a user message with
`Parts` (text and image URLs, `data:` URLs become base64 for Anthropic). `llm.Router` implements it over an ordered
list of targets (provider + model). Adapters: `OpenAI` (chat/completions), `Anthropic` (Messages API).

Request rules both adapters keep:

- `tools` and `tool_choice` are in the body only when tools are offered (an empty array or a dangling `tool_choice`
  made OpenAI answer 400 and once took the whole chat down).
- GPT-5 and o-series models: `max_completion_tokens`, no `temperature`. Other OpenAI models: `max_tokens` and
  `temperature`. The choice is by model name (`reasoningFamily`).
- Anthropic: `x-api-key`, `anthropic-version: 2023-06-01`, no `temperature` (current Claude models answer 400
  "temperature is deprecated"), system messages become `system` blocks and the first one carries
  `cache_control: ephemeral` (keep the large static prompt first and byte-identical). JSON with a schema is a forced
  tool (`tool_choice` = that tool) whose input is returned as the text; JSON without a schema is a strict prompt
  suffix plus extraction of the first valid JSON object.

## Configuration (env)

| Variable | Meaning | Default |
| --- | --- | --- |
| `LLM_PRIMARY` | `provider:model` | `openai:gpt-5.4-mini` |
| `LLM_FALLBACK` | `provider:model`, or `off` | `anthropic:claude-haiku-5-5` |
| `ANTHROPIC_API_KEY` | empty = fallback disabled | |
| `OPENAI_API_KEY` | | |
| `LLM_PLANNER` | model of the WhatsApp planner | `LLM_PRIMARY` |
| `LLM_VISION` | model for photos | `LLM_PRIMARY` |
| `LLM_EXPERT` | `provider:model` of the expert role (the stronger model a WhatsApp turn can be handed to) | none: the role is off |
| `LLM_EXPERT_FALLBACK` | the expert's own backup | none |
| `LLM_EXPERT_EFFORT` | thinking effort of the expert (`low`..`max`, `off`) | `medium` |
| `LLM_EXPERT_DAILY`, `LLM_EXPERT_DAILY_CHAT` | caps of granted hand-overs per Almaty day (all chats / one chat), `0` = off | 15 / 5 |
| `LLM_TIMEOUT_SEC` | wait for the primary before trying the backup | 45 |
| `OPENAI_BASE_URL`, `ANTHROPIC_BASE_URL` | endpoints | official |

Legacy, still honored: `OPENAI_MODEL` (when `LLM_PRIMARY` is unset it becomes `openai:<model>`),
`OPENAI_VISION_MODEL` (when `LLM_VISION` is unset), `OPENAI_BASE_URL`, `FEEDS_AI_MODEL` (feeds only).
A target without a key is dropped; a fallback equal to the primary is dropped. A bare model name means OpenAI.

NB: prod has no `OPENAI_MODEL`, so after this change the default model there becomes `gpt-5.4-mini` (was
`gpt-4.1-mini`). To keep the old model set `LLM_PRIMARY=openai:gpt-4.1-mini`.

## Expert role

`llm.RoleExpert` (`LLM_EXPERT`) is the strong, expensive model for turns that need real reasoning (docs/WA_AGENT_V2.md,
«Expert hand-over»). Unlike every other role it has **no default and inherits nothing**: without `LLM_EXPERT` the router
has zero targets (`Configured()` is false), whatever `LLM_PRIMARY`, `OPENAI_MODEL` or `LLM_FALLBACK` say, and it never gets
the global `LLM_FALLBACK` or the default backup. Its only backup is `LLM_EXPERT_FALLBACK`. Reason: a failing expert hands
the turn back to the cheap agent model, it never silently runs on some other paid model.

Caveat: models that reject a forced `tool_choice` (Claude Sonnet 5.5, Opus 5.5) cannot serve roles whose calls pass a
JSON `Schema` (the layer forces a tool for those, see `llm/anthropic.go`); the expert role only uses `tool_choice: auto`,
so it is fine there. The loop gives the expert call its own `Request.Timeout` (60 s in WhatsApp), so the 45 s `LLM_TIMEOUT_SEC` cut
on a primary with a backup does not apply to it; `LLM_EXPERT_FALLBACK` shares that timeout.

## Fallback rule

One attempt on the backup, only when the primary could not serve us: network error, timeout, HTTP 5xx, 429, or
401/402/403/404/408. HTTP 400 (our request is wrong), an unparsable answer, or a cancelled caller never falls back.
A hung primary is cut after `LLM_TIMEOUT_SEC` so the backup still has time (the last target gets the caller's own
deadline).

Log, one line per attempt, no message text: `llm: role= provider= model= ok|FAIL latency= tokens_in= tokens_out=
cached= finish=` (FAIL adds `kind= status= code=` and `fallback=provider:model` when the backup is tried).

## Adding a model or provider

- New model on an existing provider: set `LLM_PRIMARY`/`LLM_FALLBACK`. If it needs different body fields, extend
  `reasoningFamily` (OpenAI) or the body builder (Anthropic) and add a case to `llm_test.go`.
- New provider: implement `llm.Provider` (`Name`, `Configured`, `Call`), return `*llm.Error` (kind network, timeout,
  status, parse; status and code only, never the provider's message), register it in `newProvider` in `config.go`.

## Tests

`go test ./internal/llm` (request bodies per model, fallback, parsing; no network). Live, billable, not in CI:

```
SIVA_TEST_LIVE_LLM=1 go test ./internal/llm -run TestLiveProviders -v          # plain, JSON, schema, tools, vision
SIVA_TEST_LIVE_WA_PLANNER=1 LLM_PRIMARY=anthropic:claude-haiku-5-5 LLM_FALLBACK=off \
  go test ./internal/chat -run TestWAPlannerProviderDialogs -v
```
