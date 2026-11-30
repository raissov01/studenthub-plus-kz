# Quiz editor answer keys · 30 November 2026

Deleting an option previously selected the first remaining option for grading. Deleting a hotspot region also selected the first remaining region. The manual editor and the import review use the same question component.

MCQ and dropdown deletion now shifts the index of the original answer. Multiple choice keeps every marked option that survives. Hotspots retain their selected region by ID. Deleting the last correct answer leaves the question unanswered. Save finds the first missing selection across the quiz, including comprehension subquestions, and focuses its answer control. Import preview reads the key for the active question type and requires a selection before applying a question.

Nine unit regressions passed for first, middle and last deletions, unordered and empty multiple-choice keys, repeat deletions, nested MCQs, polls, labeling and import data with an inactive key. Run them from `frontend/` with `./node_modules/.bin/tsx --test src/components/quiz/answer-key.test.ts`. The frontend typecheck and focused ESLint checks also passed.

A local Chromium fixture exercised the editor at 1280 px and 390 px. It verified a blocked save, focus on the offscreen question, an explicit replacement, question reordering and the reopened keys. It also verified that import review required a replacement for a deleted hotspot. A separate Go integration fixture applied the captured editor payload to a draft in temporary Postgres, reopened all five question types through the owner API and verified all 27 grading cases, including every subset of the remaining multiple-choice options.
