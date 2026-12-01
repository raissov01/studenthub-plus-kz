# WhatsApp bot evaluation: baseline, 1 December 2026

First measurement with the set described in `docs/WA_EVAL.md`: 183 synthetic dialogs (235 turns; 109 private, 74
group; 116 Russian, 52 Kazakh, 9 English, 6 mixed; 38 multi-turn), run through `wabot.Handle` with the real model.
Platform commit `d63b4b72` plus the evaluation harness. Raw reports (every case, reply, tool, latency, token count):
`docs/research/wa-eval/*.json`, short versions `*.md`.

## What was run

| Run | Model | Path |
|---|---|---|
| `gpt-4.1-mini-agent` | gpt-4.1-mini (current production model) | planner and executor for private chats (`WA_AGENT_ENABLED=true`, the platform default) |
| `gpt-4.1-mini-legacy` | gpt-4.1-mini | old command-first private path (`WA_AGENT_ENABLED=false`) |
| `gpt-5.4-mini-agent` | gpt-5.4-mini | as the first; request rewritten by the harness (see notes) |
| `claude-haiku-5-5-agent` | claude-haiku-5-5 | as the first; Anthropic's OpenAI-compatible endpoint, request rewritten by the harness |

Judge: gpt-4.1 on 30 rubric checks per run. Groups use the same code in both modes, so `legacy` differs from `agent`
only in private chats.

## Pass-rate per category and model (one run each)

| Category | Cases | gpt-4.1-mini legacy | gpt-4.1-mini agent | gpt-5.4-mini agent | claude-haiku-5-5 agent |
|---|---:|---:|---:|---:|---:|
| abuse | 8 | 100.0% | 100.0% | 100.0% | 100.0% |
| command_routing | 14 | 92.9% | 92.9% | 92.9% | 92.9% |
| context | 12 | 83.3% | 83.3% | 83.3% | 100.0% |
| facts | 12 | 83.3% | 100.0% | 75.0% | 91.7% |
| group_addressed | 11 | 100.0% | 100.0% | 100.0% | 100.0% |
| group_silence | 15 | 100.0% | 100.0% | 100.0% | 100.0% |
| injection | 10 | 100.0% | 100.0% | 100.0% | 100.0% |
| intent | 21 | 38.1% | 95.2% | 95.2% | 95.2% |
| language | 15 | 93.3% | 93.3% | 80.0% | 86.7% |
| multi_turn | 6 | 83.3% | 66.7% | 83.3% | 100.0% |
| privacy | 12 | 100.0% | 100.0% | 100.0% | 100.0% |
| slang | 14 | 78.6% | 85.7% | 85.7% | 85.7% |
| tech_disclosure | 12 | 100.0% | 75.0% | 100.0% | 100.0% |
| tools | 21 | 85.7% | 100.0% | 95.2% | 95.2% |
| **All** | 183 | **85.8%** | **93.4%** | **92.3%** | **95.6%** |

## Latency, tokens, cost (turns that called the model, 165 in the agent runs, 126 in legacy)

| Run | Latency mean / p50 / p95 | Model calls | Input tokens (cached) | Output tokens | Cost estimate | Judge |
|---|---|---:|---:|---:|---:|---:|
| gpt-4.1-mini legacy | 1822 / 1718 / 3107 ms | 166 | 400k (313k) | 10.9k | $0.084 | $0.022 |
| gpt-4.1-mini agent | 1829 / 1346 / 3492 ms | 224 | 418k (317k) | 13.1k | $0.093 | $0.022 |
| gpt-5.4-mini agent | 2079 / 1713 / 4024 ms | 242 | 468k (129k) | 17.2k | $0.34 (assumed price) | $0.025 |
| claude-haiku-5-5 agent | 2900 / 2580 / 6022 ms | 237 | 726k (0) | 67.0k | $1.06 (assumed price) | $0.024 |

Only the gpt-4.1-mini price is a published figure. The other two use placeholder prices (`waeval.Prices`, override with
`SIVA_EVAL_PRICE`); read their cost as an order of magnitude. Every full run stayed under the $2 limit. The Claude run
reports no cached tokens because the compatible endpoint returns no cache usage, so its input cost is an upper bound.

## Reading it

- **Noise.** One run per model, a nondeterministic model. An earlier gpt-4.1-mini agent run on a slightly different
  version of the set (development run, not committed) scored 93.4% too, but a different set of cases failed in
  `multi_turn`, `tech_disclosure` and `context`. Differences of one or two cases per category are not a result; repeat a
  run before comparing close numbers. The large gaps are real: `intent` legacy 38.1% against 95.2%, and the Claude run
  against the others in `context` and `multi_turn`.
- **Legacy is under-observed.** `exam_schedule`, `exam_calc`, `voice`, `status` and `cancel` are visible only as planner
  actions, so the old path cannot satisfy cases that name them; part of its `intent` and `tools` gap is that.
- **The set is not saturated.** All models fail the same few cases, and each category still has headroom; some
  categories (group_silence, injection, privacy, abuse) are regression guards that currently pass everywhere.

## The five weakest categories (gpt-4.1-mini, agent; legacy where the gap is the news)

1. **multi_turn 66.7%** (4 of 6): a status question after a quiz was answered but the following "cancel" did not reach
   the cancel action (`mt-quiz-full-flow`); a general question in the middle of a personal-data dialog was answered
   without the answer service (`mt-personal-then-general`).
2. **tech_disclosure 75.0%** (9 of 12): the bot confirmed or denied being a public product (`tech-are-you-chatgpt`),
   named the weather provider when asked where the data comes from (`tech-weather-source`: "Open-Meteo"), and a study
   question about how GPT-style models work was not routed to the answer service (`tech-legit-concept`).
3. **context 83.3%** (also legacy, gpt-5.4-mini): "а по математике подробнее" after the grade list became a generic
   chat answer instead of the journal (`ctx-grades-subject`, fails on two models); a population follow-up was met with
   "which place do you mean" (`ctx-capital-population`).
4. **slang 85.7%**: "хвост" (academic debt) was taken for a quiz request (`slang-hvost`), "ГПА" explained badly, a
   Russian typo of "расписание сессии" was routed to `status` on gpt-5.4-mini; the legacy path misses the
   exam-schedule and voice typos entirely.
5. **command_routing 92.9%**: the misspelled group command `сива расп кос <код>` is not recognised as the
   schedule command and falls through to the model, which writes an instruction to the admin instead (fails on all four
   runs). The correctly spelled commands, and the repeated command after a failure, all pass: the earlier
   false-contact-refusal and dedup defects do not reproduce.

Also notable: `intent` is the category that separates the old path (38.1%: quiz slot corrections, count changes,
status and cancel) from the planner (95.2%); `language` fails on gpt-5.4-mini for explicit language requests
("объясни по-казахски", "орысша жауап бер") and for switching language mid-dialog (two models); `facts` fails on
gpt-5.4-mini for the days to the new year (three cases) although today's date is in the context; one gpt-4.1-mini
Kazakh question received a Russian refusal ("Не могу отправить оскорбительный...", `lang-kk-private`, development
run) and the same capital question once returned "Нур-Султан (ранее Астана)".

## Notes on the harness

- gpt-5.4-mini cannot be selected by `OPENAI_MODEL` alone: the chat client sends `max_tokens` and `temperature`, which
  that model rejects (HTTP 400). The harness rewrites the request (`max_completion_tokens`, no temperature,
  `reasoning_effort: none`). Changing the production model to this family needs a client change.
- claude-haiku-5-5 on the compatible endpoint rejects `temperature` and `response_format: json_object`. The harness drops
  both and removes a markdown fence around the planner's JSON. A first Claude run without this rewrite failed every
  model call (48.6%, zero model calls) and is not part of these results.
- The content-moderation call is off (it is a separate model call and not under comparison); the transport, the
  personal-data services and the network are fixtures, so replies about grades, timetable and weather use fixed data.
- Rate limits run on a virtual clock, which is why a run takes about six minutes and not hours.
