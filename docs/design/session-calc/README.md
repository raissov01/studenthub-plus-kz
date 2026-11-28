# «Бағалар» through a first-year student's eyes

Real feedback on «Сессия калькуляторы» (2026-11): «түсініксіз — қай жерде не жазу керек, қалай қолдану керек; адам
кіре салып не істеу керек екенін түсінуі керек». The owner widened it to the whole «Бағалар» page, read by a
first-year student who does not know the KZ credit system (ТК, РК, Р1/Р2, рұқсат рейтингі, ОСӨЖ, «н.п.», GPA,
транскрипт). The maths and data are unchanged (lib/session-calc.ts, lib/scores.ts).

Screenshots: `shots/before-*.png` and `shots/after-*.png`, kk, 360 and 390 px, mocked API, made by
`frontend/e2e/grades-shots.spec.ts`:

    cd frontend
    GRADES_SHOTS=$PWD/../docs/design/session-calc/shots GRADES_TAG=after E2E_PORT=4450 E2E_API_PORT=4451 \
      npx playwright test grades-shots --project=kk-360 --project=kk-390

| # | state | file |
|---|---|---|
| 01–02 | Platonus connected: journal (term picker, tiles, legend, cards) | `*-01-journal-top`, `*-02-journal-full` |
| 03 | subject sheet | `*-03-subject-sheet` |
| 04 | «Бағалар қалай есептеледі» sheet (after only) | `after-*-04-how-sheet` |
| 05–07 | session calculator: list, a subject, chip 70 (07 after only) | `*-05-calc-list`, `*-06-calc-subject`, `after-*-07-calc-chip70` |
| 08 | «Өз есептеуім» (own device calculation) | `*-08-own-calc` |
| 09 | GPA calculator tab | `*-09-gpa` |
| 10 | Platonus tab (GPA, transcript, journal) | `*-10-platonus-tab` |
| 11 | Platonus session expired | `*-11-expired` |
| 12 | connected, gradebook empty | `*-12-gradebook-empty` |
| 13 | signed in, Platonus not connected | `*-13-not-connected` |
| 14 | guest | `*-14-guest` |

Full-page shots show the fixed bottom bar (and once the «skip to content» link) in the middle of the page: a capture
artefact, not a layout bug.

## Before: what a first-year student sees and where they get lost (ranked)

1. **Session calculator: nowhere to start.** A subject opens into a wall of empty dashed boxes — «Математика» alone has
   30 of them (one per empty week per group), labelled only «1-апта, 2-апта…». Nothing says what to type (the
   expected mark? the exam?) or that a single typical value is enough. The status «Р 82.5 · 30 апта бос» counts
   *cells*, so it reads as «30 weeks empty» in a 15-week term.
2. **Session calculator: no answer in words.** After typing, the result is a table «Р1 / Р2 / Рұқсат рейтингі 82.5
   кемінде 50» and a long grey paragraph («Семестр әлі бітпеген: 30 аптаның бағасы жоқ…»). The question the student has
   — «will I be admitted, and how much do I need?» — is never answered as a sentence, and the minimum needed in the
   remaining weeks is not shown at all.
3. **Risky subjects are not first.** The calculator and the journal list subjects in Platonus order. «Химия» (Р1 39)
   is second in the list and its calculator status is a neutral blue «Р 37 · 30 апта бос», the same colour as a safe
   subject.
4. **Abbreviations without a key.** ТК1, РК1, Р1, ТК2, РК2, Р2 on every card, «Р1» under the big number, «ОСӨЖ» as a
   group name, «Келесі РК», «Рұқсат». The legend explains only the colours, «н» and «н.п.». A first-year student does
   not know that Р1 is the first half's rating or that admission is (Р1 + Р2) / 2 ≥ 50.
5. **No «how is this calculated».** The only formula is inside the folded «Өз есептеуім → Есептеу формуласы» card,
   written as «R = (Р1 + Р2) / 2; қорытынды = 60 % · R + 40 % · емтихан» with a «расталмаған» badge — Latin R, no
   example, no letter scale.
6. **The own calculation speaks another dialect.** «Аралық бақылау (АБ)» in Kazakh but «РК» everywhere else; list rows
   say «R 100 · F 96.8 · A», «Р1 ғана: 82.7»; fields «Р1 (1-рейтинг)». Latin R/F appear nowhere else in the app.
7. **Subject sheet = chips again.** The detail sheet repeats «ТК1 82.3 · РК1 83 · Р1 82.65» chips and «Қалу (н): 0»;
   tapping a subject teaches nothing new about what the numbers mean.
8. **Platonus tab: four GPAs, no explanation.** «Академиялық 3.10 · Интегралдық 2.90 · Ғылыми — · Әлеуметтік —» and
   «Транскрипт GPA 3.12», then «Кредит: 30 / 240 · ECTS…». Which GPA matters, what a transcript is, what credits are —
   not said.
9. **GPA tab is titled «Менің оқуым».** The header changes from «Бағалар» to «Менің оқуым» while the tab row still says
   Бағалар | GPA калькулятор | Platonus; GPA itself is not explained.
10. **Small unclear labels.** «Platonus» alone next to «Жаңарту» (what is being refreshed?); the calculator entry is
    «Сессия калькуляторы — рұқсатты есептеу» (what is рұқсат?); «Қалулар (н)»; the empty-gradebook message does not
    say what happens next.

Fixed after review: the GPA tab's «Ағымдағы GPA —» / «0 кредит» beside a transcript with 3.12 / 30 — the card read
only the device inputs while the simulator below merged the transcript; both now use `withTranscript` (lib/gpa-sim.ts).
Not changed: the expired / not-connected states already had a clear first
action («Қайта кіру», «Platonus-ты қосу»).

## After: what changed (same ranking)

1. **One question per subject.** A subject opens on «Қалған сабақтарда орта есеппен қанша балл аласыз?» — one number
   field (numeric keyboard) and chips 60 / 70 / 80 / 90 / 100. The value fills every remaining empty week of every group
   at once (`fillRemaining`, the same typed-marks model). «N апта қалды» counts the weeks after the last graded week, not cells. The 30 boxes
   moved under «Апта бойынша өзгерту» (folded); editing one week there marks the average as «бөлек өзгертілген».
2. **The answer is a sentence** (`aria-live`): «Емтиханға жіберілесіз (рұқсат 65).» / «Жіберілмейсіз: рұқсат 46,
   кемінде 50 керек — қалған сабақтарда орта есеппен кемінде 63 алу керек.» / «Әзірше белгісіз: 5 апта қалды, қазіргі
   рейтинг 82.5. Жіберілу үшін … кемінде N алу керек.» The minimum is `minAvgForAdmission` (lowest whole average that
   admits, using `predict` unchanged). The exam list follows: «Ең жақын қолжетімді баға — B-: емтиханнан кемінде …» and a
   two-column «A үшін — жетпейді / B үшін — 71» list, unreachable letters greyed.
3. **Risky first, status in words.** Calculator rows are sorted not-admitted → risky → open → admitted → exam → no marks
   (by the real marks, so rows do not jump while typing), with «Жіберілмейді · рұқсат 40», «Қауіпті · 39 · 5 апта
   қалды», «Әзірше белгісіз · 5 апта қалды», «Жіберілді · рұқсат 63», «Емтихан тапсырылды»; risky cards get a red
   1px border. The exam column: a mark → «Емтихан бағасы қойылды» (also for F); «н» → «Емтиханға келмеген»;
   «недоп.» while weeks are still empty only means the marks are incomplete (Platonus writes it during the term) — the
   subject stays open/predicted with the note «Platonus қазір «недоп.» деп тұр — бағалар әлі толық емес»; «недоп.» with
   no empty week left → «Platonus: емтиханға жіберілмеген». «Even 100 is not enough» is said only when 100 in every
   remaining week really gives «not admitted» (a half with only «н.п.» gives no verdict, so it stays «open»).
4. **Abbreviations explained once and on tap.** Under the legend: «ТК — ағымдағы бақылау…, РК — аралық бақылау…, Р1, Р2 —
   1- және 2-рейтинг…, Рұқсат — (Р1 + Р2) / 2 …». An (i) «бұл не?» button (tap, keyboard, no hover) next to Орташа
   рейтинг, 1-рейтинг (Р1), Рұқсат рейтингі, Қорытынды, and on every mark in the subject sheet. «ОСӨЖ» reads «ОСӨЖ
   (оқытушымен өзіндік жұмыс)».
5. **«Бағалар қалай есептеледі?»** — a link on the journal, in the calculator, in the subject sheet and in the formula
   card opens a sheet: four steps in words (weekly marks → Р1/Р2 → admission ≥ 50 → final = 0.6 × admission + 0.4 ×
   exam), a worked example computed by `final()` / `letter()` (Р1 80, Р2 70 → 75; exam 85 → 79 → B-), the letter scale
   and GPA.
6. **Own calculation in the same words:** «рұқсат 81.5 · қорытынды 82.9 · B» instead of «R / F»; «1-рейтинг (Р1)»;
   «АБ» gone; the summary says «Өз есептеуім — бағаны қолмен жазу».
7. **Subject sheet:** a labelled list («Ағымдағы бақылау 1 (ТК1) 82.3», «1-рейтинг (Р1) 82.65» …) with «бұл не?».
8. **Platonus tab:** GPA and Транскрипт sections open with one sentence each (what GPA is, which one matters, what a
   transcript is); «Кредит» → «Жиналған кредит».
9. **GPA tab** keeps the «Бағалар» title and opens with what GPA is and what the page shows.
10. **Labels:** «Бағалар Platonus-тан күн сайын келеді [Жаңарту]», calculator entry «Емтиханға жіберілесіз бе,
    емтиханнан қанша керек — тексеру», «Қатыспаған сабақ (н)», «Келесі аралық бақылау», the empty gradebook says marks
    appear once a teacher enters them and «Жаңарту» checks now. A first-time 3-step hint (Пәнді таңдаңыз → бағаңызды
    қойыңыз → рұқсат пен керек балды көресіз) tops the calculator until «Түсінікті» (remembered on the device).
