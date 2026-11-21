# Кітап оқу құралы (FEATURE_READER)

«Файлдар кітапханасындағы» лицензиялы PDF кітаптарды сайттың ішінде оқу: `/read/<fileId>`. `fileId` — файл
атауының алдындағы Telegram хабарламасының нөмірі (`/files/swr/374_IELTS-Trainer.pdf` → `374`).

## Не бар

| Бөлік | Қайда |
| --- | --- |
| Маршрут, жалқау chunk (pdf.js, pdf-lib, каталог тек осы бетте) | `frontend/src/app/read/[id]/page.tsx`, `components/Screen.tsx` (`read:<id>`), `features/reader/Reader.tsx` |
| Бет режимі: pdf.js canvas + мәтін қабаты, виртуалды тізім, масштаб (ені / бүкіл бет / pinch), бетке өту, миниатюралар (≥1100 px), ақ / сепия / қараңғы, іздеу | `PageView.tsx`, `pdf.ts`, `geometry.ts` |
| Мәтін режимі («Мәтін режимі»): SIVA шрифті (Golos Text / Geologica), әріп өлшемі, жол аралығы, мазмұны, % | `TextView.tsx`, `reflow-index.ts`, `/files/swr-text/<id>.json` |
| Белгілер: бояу (4 түс), қалам / маркер / өшіргіш, жапсырма жазба, бетбелгі, болдырмау / қайтару, тізім | `Reader.tsx`, `PageView.tsx`, `types.ts` |
| Екі режимге ортақ якорь (дәйексөз + контекст, блок id + offset) | `anchor.ts` |
| Құрылғыда сақтау (IndexedDB), офлайн кезек, синхрондау | `storage.ts`, `queue.ts`, `sync.ts` |
| «Карточка жаса» → `S.decks` ішіндегі `book-<id>` жиыны (Карточкалар / Қайталау) | `Reader.tsx` `saveCard` |
| «Белгілерімен PDF жүктеу» (pdf-lib, браузерде) | `export.ts` |
| «Оқу» сілтемесі, «Менің кітаптарым» | `components/views/useful-files.tsx` |
| API, кесте, RLS | `backend/internal/reader`, `backend/migrations/20261121000100_reader.sql` |

PDF ішіне ештеңе жазылмайды: белгілер бөлек сақталады, экспорт — браузердегі көшірме.

## Бет режимі

- pdf.js `4.10` (Apache-2.0), worker біздің build-тен (`new Worker(new URL('pdfjs-dist/legacy/build/pdf.worker.min.mjs', import.meta.url))`,
  `/_next/static/...` — CSP `worker-src 'self'`). pdf.js-тің дайын viewer UI-ы қолданылмайды: тек өз құралдар тақтасы, бет — қолданба фонындағы карточка.
- Range жүктеу: `disableAutoFetch + disableStream + rangeChunkSize 256 KB`. Сервер (Caddy `/files/swr/`) `Accept-Ranges` береді,
  сондықтан 100 МБ кітаптың алдымен xref кестесі мен көрінген беттері ғана келеді.
- Экранда тек көрінген беттер + бір экран үсті/асты сызылады (`visiblePages`). Canvas ≤ 16 Мпикс, DPR ≤ 2.
- Мәтін қабаты жоқ бет (OCR-сыз скан) — бояу/іздеу жоқ, қаламмен сызуға болады (тақтада ескерту шығады).
- Стандарт шрифт деректері (`standardFontDataUrl`) мен CMap-тар серверге шығарылмаған: шрифті ендірілмеген PDF-те pdf.js жүйелік шрифтке ауысады.

## Белгілер және координаттар

Барлық координат беттің өзіне қатысты `0..1` (`geometry.ts`): масштаб, экран, экспорт — бәрінде сол сөздің үстінде.
Сия — нүктелер `[x, y, қысым]`, ені бет еніне қатысты; стилус қысымы қаламға әсер етеді, маркерге емес.
Стилус бір рет тигеннен кейін саусақ сызбайды, тек айналдырады (палманы елемеу).

Бояу дәйексөзді (`quote`, `prefix`, `suffix`) сақтайды. Бет режимінде жасалса — тіктөртбұрыштары бар; мәтін режимінде —
`anchor {block, start, end}`. Екінші режим дәйексөзді сол беттен тауып, орнын қосып сақтайды (`onPlace`). Сия тек бет режимінде.

## Сақтау және синхрон

1. Әр өзгеріс алдымен құрылғыда (IndexedDB `siva-reader`: `m:<id>`, `p:<id>`, `q:<id>`, `recent`). Жеке терезеде — жадта.
2. Кезек бір белгінің соңғы нұсқасын ғана сақтайды; кірген студентте `POST /api/reader/books/<id>/sync` топтамамен (≤100 + ≤100) жіберіледі,
   желі болмаса / 5xx / 429 — кейін (back-off, `online` оқиғасы, 20 с сайын).
3. Әр белгінің құрылғыда жасалған `id`-і мен `rev`-і (уақыт, мс) бар: топтаманы қайта жіберу ештеңе өзгертпейді, ескі `rev` жаңасын баспайды,
   өшіру — `rev`-і бар tombstone (30 күннен кейін тазаланады).
4. Кірмеген студент: бәрі құрылғыда, «Кіріңіз» жолағы; кіргенде кезектегінің бәрі аккаунтқа кетеді.
5. Соңғы бет: құрылғыда бірден, серверге 4 с тынығудан кейін (`PUT .../progress`).

## API

| Маршрут | Не істейді |
| --- | --- |
| `GET /api/reader/books` | «Менің кітаптарым»: соңғы 30 кітап, беті, белгі саны |
| `GET /api/reader/books/{file}` | осы кітаптағы белгілер (tombstone-мен) және орны |
| `POST /api/reader/books/{file}/sync` | `{upserts, deletes}` — idempotent, ≤100+100, кітапқа ≤3000 белгі, 600/сағ |
| `DELETE /api/reader/books/{file}/annotations/{id}` | бір белгі |
| `PUT /api/reader/books/{file}/progress` | `{page, pages, zoom, mode}`, 1200/сағ |

Тексеру: `kind`/`color` тізімі, координаттар `0..1`, сия ≤4000 нүкте, мәтін ≤2000 таңба, белгісіз JSON кілті — 400, дерек қайта кодталады.
Кестелер `reader_annotations`, `reader_progress`; RLS `user_id = app_user_id()`; пайдаланушыны өшіргенде cascade; `/api/me/export`-та бар.

## Ауыстырып-қосқыш

`FEATURE_READER` — әдепкі **қосулы** (`features.DefaultOn`: тек студенттің өз дерегі). Production-да өшіру:

```bash
# VPS-тегі env файлына (docs/deployment/vps.md) жазып, api-ді қайта көтеру
FEATURE_READER=false
```

Өшкенде API 404, кітапханада «Оқу» және «Менің кітаптарым» жасырын, `/read/<id>` «Оқу құралы өшірулі» дейді.
Миграция қосымша (тек жаңа кестелер), feature өшік тұрса да қолданыла береді.

## OCR (сканерленген кітаптар, бет режимінің мәтін қабаты үшін)

```bash
# бір кітаптан, ноутбукта (серверде емес); ~/my-new_project/backend/telegram-media → ...-ocr, атаулары сол
TESSDATA_PREFIX=~/.local/share/tessdata tools/ocr-books.sh ~/my-new_project/backend/telegram-media ~/ocr-out 131_IELTS_tests.pdf
```

`ocrmypdf --skip-text --rotate-pages --deskew -l eng+rus`, `JOBS=2`, `OMP_THREAD_LIMIT=1`, бір уақытта бір іске қосу (`flock`).
Мәтіні бар файлдар өткізіледі; есеп — `OUT/ocr-report.tsv`. Орнату: `sudo apt install ocrmypdf tesseract-ocr-rus` немесе
`uv tool install ocrmypdf` + `rus.traineddata` (tessdata_fast) пайдаланушы папкасында, `configs/`, `tessconfigs/`, `pdf.ttf` сілтемелерімен.
OCR-ланған файлды сол атпен `/files/swr/`-ге қайта жүктеу — иесінің қолмен қадамы.

## Мәтін режимін дайындау (reflow)

```bash
python3 -I tools/reflow-books.py --model gemini-3-flash-preview --chunk 20 --figures \
  --out ~/my-new_project/backend/telegram-media-text "148_IELTS WRITING COLLOCATIONS.pdf"
python3 -I tools/reflow-books.py --out ~/my-new_project/backend/telegram-media-text \
  --index frontend/src/features/reader/reflow-index.ts          # «ok» тізімін қайта жасау
```

- Gemini кітапты `--chunk` беттен (poppler `pdfseparate`/`pdfunite`) оқып, блоктар береді: тақырып, абзац, тізім, кесте, сурет (қиып WebP).
  Скандарды да өзі оқиды — OCR тек бет режимі үшін керек. Жергілікті torch модельдері жоқ (Docling 16 ГБ ноутбукты OOM-ге жеткізді; Marker GPL + шектеулі салмақтар — қолданылмайды).
- Тегін деңгей: модельге тәулігіне ~20 сұраныс. `--chunk 20–40` қойыңыз; квота біткенде скрипт тоқтап, себебін жазады.
  Әр жауап `OUT/.cache/`-те сақталады: ертең сол `--chunk`-пен қайта іске қоссаңыз, тоқтаған жерінен жалғасады.
  Жауап шектен асса (MAX_TOKENS / бұзылған JSON) — бөлік екіге бөлінеді; `RECITATION` (модель жарияланған тест кітабын
  қайталаудан бас тартады; 131_IELTS_tests-те болды) — ол беттер өткізіледі, сапа бағасы төмендейді.
- Суреттердің шекарасын модель шамамен береді: кейде кесінді көршілес мәтінді қамтиды не суреттің шетін кеседі
  (147-де байқалды). `--figures`-сіз суреттің орнына тек оның жазуы қалады.
- Шығысы: `<id>.json` (блоктар `p<бет>-<n>` id-мен) және `<id>/fig-N.webp`. Серверде `/files/swr-text/` астында (Caddy-де `/files/swr/` сияқты static) —
  иесі жүктейді. `reflow-index.ts` пен жүктелген файлдар бірге өзгеруі керек.
- Сапа: эвристика (`pagesWithText`, `letterShare`, `shortShare`, `wordsPerPara`, `badChars`, өткізілген беттер) → `ok | poor | none`;
  қолмен түзету — `tools/reflow-manual.json` (`{"<id>": "poor"}`). Ауыстырғыш тек `ok`-та көрінеді.

## Тесттер

- Go: `backend/internal/reader/reader_test.go` (RLS оқшаулау, idempotent batch, тексеру, шектер, rate limit, consent, flag).
- TS: `frontend/src/features/reader/reader.test.ts` (геометрия 0..1, якорь, кезек, экспорт) — `npm run test:ts` ішінде.
- E2E: `frontend/e2e/reader.spec.ts` — 390 px (kk, ru) және `kk-1440`; PDF тест ішінде pdf-lib-пен жасалады.
  `READER_SHOTS=<dir>` скриншоттарды сақтайды.
