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
| «Оқу» сілтемесі (Пайдалы материалдар → Файлдар кітапханасы), «Менің кітаптарым» (кітапхана үсті + Оқу құралдары → «Менің кітаптарым» қойындысы, `/tools?t=books`) | `components/views/useful-files.tsx`, `lib/pages.ts`, `lib/nav.ts` (`mybooks`) |
| API, кесте, RLS | `backend/internal/reader`, `backend/migrations/20261124000200_reader.sql` |

PDF ішіне ештеңе жазылмайды: белгілер бөлек сақталады, экспорт — браузердегі көшірме.

Қауіпсіздік: оқу құралы PDF-ті тек өз доменінен ашады — `/files/swr/<атауы>` (`books.ts` `bookUrl`, атау
`encodeURIComponent`-пен, `/`, `\`, `..`, схемасы бар атау қабылданбайды). Адрес жолағынан URL алынбайды: `/read/<id>`
тек сан, кітап статикалық каталогтан ізделеді → бөтен сайтқа сұраныс (SSRF / ашық прокси) жоқ. Мәтін JSON-ы да тек
`/files/swr-text/<сан>.json`.

## Файлдарға кіру (тек аккаунтқа кіргендерге)

Кітапхананың лицензиялы файлдары (`/files/swr/*` — PDF, `/files/swr-text/*` — мәтін режимінің JSON-ы мен суреттері)
**тек аккаунтқа кірген студентке** беріледі (аудит M9). Файлдарды edge Caddy статикалық түрде береді, бірақ әр сұраныстың
алдында API-дан сұрайды (`forward_auth`):

- `GET /api/auth/files` (`backend/internal/auth/files.go`): жарамды сессия (`sh_session` cookie **не** Mini App-тың
  `Authorization: Bearer`) → **204**; сессия жоқ / мерзімі өткен / шығарылған / аккаунт өшірілген → **401**; әкімші шектеген
  аккаунт (`user_blocks`) → **403** `account_restricted`. Келісім (`consent_at`) талап етілмейді. Сессия тек оқылады
  (сырғымалы жаңарту жоқ: Caddy 2xx жауаптың тақырыптарын браузерге бермейді). pdf.js әр 256 КБ бөлікке бір сұрайды, сондықтан
  өткен токен (SHA-256-сы ғана) процесс жадында **30 с** есте сақталады (`filesOKFor`, ең көбі 4096 жазба); шығу
  (`POST /api/auth/logout`) бұл есті бірден тазалайды, ал бұғаттау / өшіру ең көбі 30 с-та күшіне енеді. Шығумен қатар
  жүріп жатқан тексеру шығарылған токенді қайта есте сақтамайды (есте сақтау буыны, `okCache.gen`).
- `/api/auth/files` (GET/HEAD) API-дың бір уақыттағы сұраныс шегіне (`API_MAX_INFLIGHT`, `server/limit.go`) кірмейді,
  `/api/health` сияқты: pdf.js-тің әр бөлігі бір тексеру, әйтпесе бірнеше оқырман слоттарды толтырып, қалған API 503 алар еді.
- 204 болса Caddy файлды өзі береді (Range / 206 өзгеріссіз), басқа жауапты (401/403 JSON) браузерге сол күйі қайтарады.

**Продтағы Caddy** (репода жоқ, иесі қолмен қояды; бұрынғы `handle_path /files/*` блогының орнына):

```caddy
# SIVA: the licensed library, signed-in accounts only (docs/READER.md «Файлдарға кіру»)
handle_path /files/* {
	route {
		# every request first asks the API; Cookie, Authorization and Range are copied to it as they are
		forward_auth studenthub-api:8110 {
			uri /api/auth/files
			header_up X-Forwarded-Uri {http.request.orig_uri}
		}
		# reached only after a 204: a refused request gets the API's 401/403 JSON without these
		header X-Robots-Tag "noindex, nofollow"
		header Cache-Control "private, no-cache"
		header Content-Disposition attachment
		root * /srv/studenthub-files
		file_server
	}
}
```

- `route` ішінде директивалар жазылған ретпен орындалады: тақырыптар мен `file_server` тек `forward_auth` өткеннен кейін.
- `forward_auth` бастапқы сұраныстың **барлық** тақырыбын (Cookie, Authorization, Range) API-ға көшіреді; `uri` сұраныс
  жолын ғана ауыстырады. `handle_path` префиксті кесетіндіктен, `X-Forwarded-Uri`-ге түпнұсқа URI (`orig_uri`) беріледі
  (API оны қазір қолданбайды, лог/болашақ үшін).
- `Cache-Control: private, no-cache`: ортақ кэш сақтамайды, браузер әр жолы тексереді (қайта тексеру де `forward_auth`-тан
  өтеді, шыққан адамға кэштен ашылмайды; өзгермеген файлға 304).
- API контейнерінің аты мен порты: `docker/docker-compose.yml` (`studenthub-api`, `8110`), Caddy онымен edge желісінде.
- **Қою реті: API → web → Caddy.** Алдымен API (`/api/auth/files` бар нұсқа; онсыз Caddy әр файлға 404/502 алады). Сосын web:
  ескі web мәтін режимінің JSON-ын `credentials: 'omit'` арқылы сұрайды (cookie де, Bearer де жоқ), сондықтан Caddy ертерек
  қойылса, мәтін режимі мен суреттер барлық адамға 401 алады; Mini App-тың Bearer токенін де тек жаңа web жібереді. Caddy
  ең соңында. Жаңа web ескі API-мен де, Caddy-сыз да жұмыс істейді.
- **Caddy-дан кейін міндетті тексеру** (үшеуі де өтпесе, Caddy блогын кері қайтарыңыз):
  1. Аноним: `curl -sI https://<сайт>/files/swr/<атауы>.pdf` → `HTTP/2 401`.
  2. Сессиямен: `curl -sI -H 'Cookie: sh_session=<браузердегі мән>' https://<сайт>/files/swr/<атауы>.pdf` → `HTTP/2 200`,
     `X-Robots-Tag: noindex, nofollow`, `Cache-Control: private, no-cache`.
  3. Range: сол сұраныс + `-H 'Range: bytes=0-262143'` → `HTTP/2 206`, `Content-Range: bytes 0-262143/<өлшемі>`.

  Сосын браузерде кітап ашылып (DevTools → `206`), мәтін режимі мен «Жүктеу» жұмыс істейтінін көріңіз; `robots.txt`-те
  `Disallow: /files/`. Cookie мәнін терминал тарихында қалдырмаңыз (тексерген соң шығып, қайта кіріңіз).

**Frontend** (`frontend/src/features/reader/files.ts`, `FileLink.tsx`):

- Cookie сессиясы кез келген same-origin сұраныспен (сілтеме, pdf.js, `<img>`) өзі барады. Mini App-тың Bearer токені
  жадта ғана, браузер оны өзі қоспайды, сондықтан: pdf.js-ке `httpHeaders`, мәтін JSON-ы `fetch` + тақырып, сурет
  `fetch` → blob URL (`TextView.tsx` `Figure`). Қол қойылған уақытша сілтеме (signed URL) қолданылмайды.
- «Жүктеу»: алдымен `GET /api/auth/files` тақырыпсыз (тек cookie). 204 → браузердің кәдімгі жүктеуі (жадқа жиналмайды);
  Mini App-та да кіру cookie қояды (`startSession`), сондықтан Bearer сессиясы да әдетте осы жолмен жүктейді. 401 → кіру,
  403 → «шектелген» (cookie сессиясында тексеру басқаша құласа — офлайн, ескі API — бәрібір жүктейді, сервер шешеді).
  Тек Bearer болып, cookie 401 берсе (WebView cookie сақтамайды): файл тақырыппен `fetch` → blob, бірақ ең көбі **50 МБ**
  (`BLOB_MAX`; `Content-Length` бойынша, ол жоқ болса оқылған байт бойынша тоқтайды) — кітап 470 МБ-қа дейін, телефонның
  WebView-і оны жадта көтермейді. Үлкенірек файлға қысқа хабар және «Telegram-да ашу» (файлдың посты).
  `Telegram.WebApp.downloadFile` қолданылмайды: файлды Telegram клиенті өзі жүктейді, WebView-тің cookie-ісіз де,
  біздің тақырыпсыз да, сондықтан `/files` 401 берер еді.
- Оқу құралы кітапты ашпас бұрын `GET /api/auth/files` сұрайды (`checkFiles`): 401/403 болса pdf.js іске қосылмайды
  (pdf.js-тің worker-і бас тартылған алғашқы сұраныстан кейін өңделмеген rejection қалдырады). Басқа жауап / желі жоқ —
  кітап ашыла береді, шешімді сервер айтады; pdf.js-тің 401/403-і де сол беттерге апарады.
- Кірмеген қонақ: тізім бұрынғыдай көрінеді, үстінде кіру карточкасы; «Оқу» / «Жүктеу» кіру парағын ашады, файл сұралмайды.
  `/read/<id>` тікелей ашылса — «Кітапты оқу үшін кіріңіз» беті (`#rdNeedSignIn`). Кітап ашқанда `/files` 401 берсе
  (сессия бітті) — «Қайта кіріңіз» беті, 403 — «Файл жабық»; бұзық оқу құралы көрсетілмейді. Оқып отырғанда сессия
  бітсе де солай: беттің не кішкене суреттің (thumbnail) оқылуы құласа, pdf.js берген статус (401/403) не бір
  `checkFiles` сол беттерге апарады.
- Мәтін режимінің суреттері Bearer режимінде бірден емес, орны экранға жақындағанда ғана сұралады (`IntersectionObserver`).
- Service worker `/files/*`-ты кэштемейді (тек HTML беттер мен `/_next/static`, `public/sw.js`), сондықтан офлайнда кітап
  бұрынғыдай ашылмайды — бұл өзгерген жоқ.
- Dev / e2e-да Caddy жоқ: `/files/*`-ты Next бермейді (404), e2e Playwright mock-пен береді, mock продтағыдай cookie
  немесе Bearer болмаса 401 қайтарады (`e2e/reader.spec.ts` `serveBook`). `robots.txt`: `Disallow: /files/` (`app/robots.ts`).

## Мәтін режимі қашан көрінеді

Ауыстырғыш («Мәтін режимі», `#rdMode`) екі шарт бірге орындалғанда ғана шығады: (1) кітап `reflow-index.ts`-те `ok`;
(2) `/files/swr-text/<id>.json` шынымен жүктеліп, блоктары бар. Кітап ашылғанда JSON бірден сұралады; 404 / бұзық
JSON / желі қатесі — ауыстырғыш жасырын, бет режимі ғана, қате хабары **жоқ**. Соңғы сессия мәтін режимінде болып,
файл енді жоқ болса — үнсіз бет режиміне ауысады. Индексте жоқ кітаптар үшін сұраныс мүлде жіберілмейді (803 кітаптың
көбінде мәтін нұсқасы әлі жоқ).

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

1. Әр аккаунттың белгілері, оқу орны, кезегі және соңғы кітаптары IndexedDB-дегі `siva-reader` қоймасында `user:<uid>:` префиксімен сақталады. Қонақ деректерінің префиксі — `guest:`. IndexedDB қолжетімсіз болса, деректер жадта сақталады.
2. Кезек бір белгінің соңғы нұсқасын ғана сақтайды; кірген студентте `POST /api/reader/books/<id>/sync` топтамамен (≤100 + ≤100) жіберіледі,
   желі болмаса / 5xx / 429 — кейін (back-off, `online` оқиғасы, 20 с сайын).
3. Әр белгінің құрылғыда жасалған `id`-і мен `rev`-і (уақыт, мс) бар: топтаманы қайта жіберу ештеңе өзгертпейді, ескі `rev` жаңасын баспайды,
   өшіру — `rev`-і бар tombstone (30 күннен кейін тазаланады).
4. Қонақтың белгілері осы құрылғыда қалады. Аккаунтқа кіргенде сол студенттің белгілері ашылады. Иесі белгісіз ескі жазбалар автоматты түрде жүктелмейді. «Барлық деректерді өшіру» құрылғыдағы барлық көшірмені тазалайды.
5. Соңғы бет: құрылғыда бірден, серверге 4 с тынығудан кейін (`PUT .../progress`).

## API

| Маршрут | Не істейді |
| --- | --- |
| `GET /api/reader/books` | «Менің кітаптарым»: соңғы 30 кітап, беті, белгі саны |
| `GET /api/reader/books/{file}` | осы кітаптағы белгілер (tombstone-мен) және орны; `?offset=&limit=` (әдепкі бет = бүкіл кітап, `next` — келесі беттің offset-і); бір мезгілде ≤4 жауап құрылады |
| `POST /api/reader/books/{file}/sync` | `{upserts, deletes}` — idempotent, ≤100+100, кітапқа ≤3000 тірі белгі, ≤6000 жол (tombstone-мен) және ≤4 МБ дерек, аккаунтқа барлығы ≤30000 жол / ≤16 МБ (409 `limit_reached` / `quota_reached`; өшіру әрдайым өтеді), 600/сағ |
| `DELETE /api/reader/books/{file}/annotations/{id}` | бір белгі |
| `PUT /api/reader/books/{file}/progress` | `{page, pages, zoom, mode}`, 1200/сағ |

Кітап id-і тек кітапхана каталогындағы PDF болуы керек (`backend/internal/reader/books.txt`, `files-swr.ts`-тен; `TestBooksMatchCatalogue` екеуін салыстырады — каталог жаңарса, тест шығарған тізіммен `books.txt`-ті жаңарт), басқасы 404.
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
python3 tools/reflow-books.py --model gemini-3-flash-preview --chunk 20 --figures \
  --out ~/my-new_project/backend/telegram-media-text "148_IELTS WRITING COLLOCATIONS.pdf"
python3 tools/reflow-books.py --out ~/my-new_project/backend/telegram-media-text \
  --index frontend/src/features/reader/reflow-index.ts          # «ok» тізімін қайта жасау
```

- Gemini кітапты `--chunk` беттен (poppler `pdfseparate`/`pdfunite`) оқып, блоктар береді: тақырып, абзац, тізім, кесте, сурет (қиып WebP).
  Скандарды да өзі оқиды — OCR тек бет режимі үшін керек. Жергілікті torch модельдері жоқ (Docling 16 ГБ ноутбукты OOM-ге жеткізді; Marker GPL + шектеулі салмақтар — қолданылмайды).
- Тегін деңгей: модельге тәулігіне ~20 сұраныс. `--chunk 20–40` қойыңыз; квота біткенде скрипт тоқтап, себебін жазады.
  Әр жауап `OUT/.cache/`-те сақталады: ертең сол `--chunk`-пен қайта іске қоссаңыз, тоқтаған жерінен жалғасады.
  Жауап шектен асса (MAX_TOKENS / бұзылған JSON) — бөлік екіге бөлінеді; `RECITATION` (модель жарияланған тест кітабын
  қайталаудан бас тартады; 131_IELTS_tests-те болды) — ол беттер өткізіледі, сапа бағасы төмендейді.
- Суреттер (`--figures`, `Figures` класы): кесінді — PDF-тегі суреттің **өз** шекарасы (image XObject bbox, PyMuPDF),
  модельдің шамамен берген бет аймағы емес (бұрын 147-де кесінді көршілес мәтінді қамтитын). Модель тек «бұл бетте сурет
  бар» дейді және бір бетте бірнеше сурет болса, қайсысы екенін таңдауға оның `box`-ы қолданылады. Тасталады: беттің
  5%-ынан кіші суреттер (белгі, логотип); кітаптың ≥30% бетінде қайталанатын бір сурет (су таңба, безендіру); үстінде
  мәтін қабатының сөздері көп сурет (>6 сөз не ауданның >8%: фон панелі, қолжазба қабаты) — мәтін ешқашан суретке
  түспейді; беттің >85%-ы (скан бет, фон). Сканерленген беттерде XObject шекарасы жоқ, сондықтан сурет орнына тек оның
  жазуы (`caption`) қалады. PyMuPDF жоқ болса (`pip install --user pymupdf`) — барлық сурет жазуға айналады.
  Қайта іске қосу `OUT/<id>/fig-*.webp`-ті жаңадан нөмірлейді; Gemini жауабы `.cache`-тен алынады (квота жұмсалмайды).
- PyMuPDF пайдаланушы site-packages-те тұрғандықтан скрипт `python3 -I`-сіз іске қосылады (`-I` user site-ты өшіреді).
  Кітаптар — аргумент, скрипт репозиторийде; ішкі қалтадан Python іске қосылмайды.
- TextView суретті `<figure>` + `<figcaption>` ретінде көрсетеді (ортада, ≤70vh, 1px жиек); сурет жүктелмесе — тек жазуы.
- Шығысы: `<id>.json` (блоктар `p<бет>-<n>` id-мен) және `<id>/fig-N.webp`. Серверде `/files/swr-text/` астында (Caddy-де `/files/swr/` сияқты static) —
  иесі жүктейді. `reflow-index.ts` пен жүктелген файлдар бірге өзгеруі керек.
- Сапа: эвристика (`pagesWithText`, `letterShare`, `shortShare`, `wordsPerPara`, `badChars`, өткізілген беттер) → `ok | poor | none`;
  қолмен түзету — `tools/reflow-manual.json` (`{"<id>": "poor"}`). Ауыстырғыш тек `ok`-та көрінеді.

## Тесттер

- Go: `backend/internal/reader/reader_test.go` (RLS оқшаулау, idempotent batch, тексеру, шектер, rate limit, consent, flag).
- TS: `frontend/src/features/reader/reader.test.ts` (геометрия 0..1, якорь, кезек, экспорт) — `npm run test:ts` ішінде.
- E2E: `frontend/e2e/reader.spec.ts` — 390 px (kk, ru) және `kk-1440`; PDF тест ішінде pdf-lib-пен жасалады.
  `READER_SHOTS=<dir>` скриншоттарды сақтайды.

## Күйі (2026-11-25, `agent-reader-2`)

Тексерілді:
- `go vet`, `go test ./...` (reader пакеті, deletion/security тесттері бірге), `eslint` (0 қате), `tsc`, `npm run test:ts`
  (`reader.test.ts` ішінде), `next build`, `e2e/reader.spec.ts` (kk-390, ru-390, kk-1440; PDF тест ішінде жасалады),
  `e2e/reader-shots.spec.ts` нақты 147 (1–10 бет) + оның reflow нәтижесімен (`READER_IDS=147`).
- 390 px: төменгі жолақ көлденең айналмайды (e2e тексереді); түстер / ескерту — жеке жолда, бетбелгі, қайтару,
  масштаб, PDF экспорт — «⋯» мәзірінде (`#rdToolMore`).
- Каталогтағы атаулар URL-кодталған (`147_Writing%20IELTS.pdf`): `bookUrl` оларды қайта кодтамайды, тексеру
  декодталған атауға жасалады (`reader.test.ts`).
- Мәтін JSON-ы жоқ кітап: ауыстырғыш жоқ, қате жоқ, тек бет режимі (e2e: «no text version served»).
- Суреттерді қию: 147-нің 1–10 беттерінде (бір рет Gemini, `gemini-3-flash-preview`, 317 с) 5 сурет — бәрі PDF-тің
  өз image box-ы, ішінде мәтін жоқ; 3358-де (су таңба + қолжазба қабаттары) бірде-бір сурет алынбайды — дұрыс.

ТЕКСЕРІЛМЕГЕН (UNVERIFIED):
- Продтағы Caddy `/files/swr-text/` static маршруты және `Accept-Ranges` (локалда тек Playwright mock).
- Продтағы Caddy `forward_auth` блогы («Файлдарға кіру»): Range-тің `forward_auth` арқылы өтуі, 401-дің браузерге жетуі,
  Telegram мобиль клиентінде blob арқылы жүктеу (Mini App) — нақты серверде / телефонда тексерілмеген.
- Нақты телефондағы стилус / pinch, iOS Safari-де IndexedDB-нің жеке терезедегі әрекеті.
- 100+ МБ скан кітаптың range-жүктеу жылдамдығы (тек кіші PDF-пен тексерілді).
- Сканерленген беттердегі суреттер: әдейі тек жазуы қалады (XObject шекарасы жоқ); векторлық диаграммалар (image емес,
  сызықтар) да тек жазуымен қалады.
- `reflow-index.ts`-тегі 147/148/337 файлдары серверге әлі жүктелмеген: жүктелмегенше ауыстырғыш көрінбейді (дұрыс әрекет).

## Тағы кітаптарды мәтін режиміне қосу

1. Ноутбукта, бір-бірден (`flock`), `--figures`-пен: `python3 tools/reflow-books.py --chunk 20 --figures "<id>_<атауы>.pdf"`
   (кілт `~/.gemini/.env`; желі керек). Ұзақ іске қосуға `timeout 900` қойыңыз — ұйықтаған ноутбукта сұраныс ілініп қалады;
   қайта іске қосу `.cache`-тен жалғасады.
2. `OUT/<id>.json` пен `OUT/<id>/`-ны көзбен қараңыз (суреттер, `quality.verdict`); қажет болса `tools/reflow-manual.json`.
3. `--index frontend/src/features/reader/reflow-index.ts` → коммит; файлдарды серверге `/files/swr-text/` астына жүктеу
   (иесінің қадамы). Тәртібі маңызды емес: JSON жоқ болса ауыстырғыш жай жасырын тұрады.

## Мәтін режимі: API-сыз жол (`tools/reflow-local.py`)

Мәтін қабаты бар PDF үшін Gemini керек емес: `python3 tools/reflow-local.py [--out DIR] [--index frontend/src/features/reader/reflow-index.ts] "<id>_<атауы>.pdf"`
(PyMuPDF; `-I`-сіз). Нәтиже — `reflow-books.py` схемасы (`tool: local-pymupdf`): колонтитул/бет нөмірін алып тастау, тақырып (қаріп өлшемі/жуан), тізім,
абзацты біріктіру, тасымалды жою; сурет — `[сурет: PDF режимінде, N бет]` жазуы. `--index` бар жазбаларды сақтап, жаңаларын қосады.
`python3 tools/validate-reflow.py OUT/*.json` — схеманы тексеру; `python3 tools/test_reflow_local.py` — тесттер; `tools/booktext-inventory.py` — түгендеу
(`docs/research/BOOKTEXT_INVENTORY_2026-12-02.md`). Сканерленгендер: `docs/research/BOOKTEXT_QUEUE_2026-12-02.md` (қолмен оқу, `tool: claude-read-manual`).
Ауыстырғыш `reflow-index.ts` бандлында `ok` болғанда ғана көрінеді, сондықтан жаңа JSON жүктелгеннен кейін индексті релизге шығару керек.
