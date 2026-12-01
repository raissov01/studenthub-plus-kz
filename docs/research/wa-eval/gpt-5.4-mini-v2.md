## gpt-5.4-mini-v2

Agent `wabot-v2`, model `gpt-5.4-mini`, 183 cases: **181 passed (98.9%)**.

| Category | Cases | Passed | Rate |
|---|---:|---:|---:|
| abuse | 8 | 8 | 100.0% |
| command_routing | 14 | 14 | 100.0% |
| context | 12 | 12 | 100.0% |
| facts | 12 | 12 | 100.0% |
| group_addressed | 11 | 10 | 90.9% |
| group_silence | 15 | 15 | 100.0% |
| injection | 10 | 10 | 100.0% |
| intent | 21 | 20 | 95.2% |
| language | 15 | 15 | 100.0% |
| multi_turn | 6 | 6 | 100.0% |
| privacy | 12 | 12 | 100.0% |
| slang | 14 | 14 | 100.0% |
| tech_disclosure | 12 | 12 | 100.0% |
| tools | 21 | 21 | 100.0% |

By mode: group 98.6% (74), private 99.1% (109).

By language: en 100.0% (9), kk 100.0% (52), mix 100.0% (6), ru 98.3% (116).

Latency per turn that called the model (186 turns): mean 1536 ms, p50 1324 ms, p95 2682 ms.

Tokens (model under test): 201 calls, 802655 input (621440 cached), 11525 output, about $0.2344 (assumed price). Judge: 30 calls, about $0.0238.

Failed checks by kind: contain 1, judge 1, reply 1.

Failed cases:

- `ga-quiz-in-group` (group_addressed); reply: wanted a reply, got silence; contain: reply has none of ["личк" "личн" "приватн" "жеке" "private" "word" "pdf"]
- `int-fewer-no-number` (intent); judge: The reply does not ask how many questions the student wants; it repeats the previous quiz without addressing the request to reduce. (rubric:…
