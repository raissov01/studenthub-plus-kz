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

## Reasoning models (gpt-5.4-mini is the default)

Hidden reasoning tokens are paid from `max_completion_tokens`, and callers size their caps for plain models
(chat 900, explain 700, verify 200+n*170, feeds 900 ...). So the OpenAI adapter:

- sends `reasoning_effort` (checked against the live API): `none` for gpt-5.<n>=1 (works with tools, JSON, vision;
  `minimal` is refused there), `minimal` for gpt-5/mini/nano without tools, nothing for o-series. A 400 naming
  `reasoning_effort` is retried once without it. `LLM_REASONING_EFFORT` overrides (`off` = never send).
- adds a reserve of 1024 tokens to the caller's cap whenever the model may think (effort other than `none`);
- if a call ends `finish_reason=length` with empty text and reasoning tokens spent, logs "reasoning budget exhausted"
  and repeats once with a larger cap. An empty cut answer is an upstream error, never "source too long"
  (`quiz/photo.go` reports `ErrPhotoSourceTooLong` only when text came back).

## Configuration (env)

| Variable | Meaning | Default |
| --- | --- | --- |
| `LLM_PRIMARY` | `provider:model` | `openai:gpt-5.4-mini` |
| `LLM_FALLBACK` | `provider:model`, or `off` | `anthropic:claude-haiku-5-5` |
| `ANTHROPIC_API_KEY` | empty = fallback disabled | |
| `OPENAI_API_KEY` | | |
| `LLM_PLANNER` | model of the WhatsApp planner | `LLM_PRIMARY` |
| `LLM_VISION` | model for photos | `LLM_PRIMARY` |
| `LLM_REASONING_EFFORT` | `none`, `minimal`, `low`... or `off` | automatic per model |
| `LLM_TIMEOUT_SEC` | wait for the primary before trying the backup | 45 |
| `OPENAI_BASE_URL`, `ANTHROPIC_BASE_URL` | endpoints | official |

Legacy, still honored: `OPENAI_MODEL` (when `LLM_PRIMARY` is unset it becomes `openai:<model>`),
`OPENAI_VISION_MODEL` (when `LLM_VISION` is unset), `OPENAI_BASE_URL`, `FEEDS_AI_MODEL` (feeds only).
A target without a key is dropped; a fallback equal to the primary is dropped. A bare model name means OpenAI.

NB: prod has no `OPENAI_MODEL`, so after this change the default model there becomes `gpt-5.4-mini` (was
`gpt-4.1-mini`). To keep the old model set `LLM_PRIMARY=openai:gpt-4.1-mini`.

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
SIVA_TEST_LIVE_LLM=1 LLM_FALLBACK=off go test ./internal/quiz ./internal/chat ./internal/feeds -run TestLiveLong -v  # long real inputs
SIVA_TEST_LIVE_WA_PLANNER=1 LLM_PRIMARY=anthropic:claude-haiku-5-5 LLM_FALLBACK=off \
  go test ./internal/chat -run TestWAPlannerProviderDialogs -v
```
