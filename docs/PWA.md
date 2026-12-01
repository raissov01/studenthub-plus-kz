# Интернетсіз жұмыс (PWA)

SIVA бір рет интернетпен ашылғаннан кейін негізгі бөлімдері интернетсіз де ашылады. Бұл — сайт баяу не
«құлап» тұрғанда да (review F1) студент кестесін, картасын, билетін көре алуы үшін.

Файлдар:

| Файл | Не істейді |
|---|---|
| `frontend/public/sw.js` | Service worker. Қолмен жазылған, кітапханасыз, build қадамы жоқ — басынан аяғына оқуға болады |
| `frontend/public/offline.html` | Ешқашан ашылмаған бет интернетсіз сұралса көрсетілетін бет (kk/ru, тақырып пен тіл localStorage-тан) |
| `frontend/src/lib/pwa.ts` | `useOnline()`, worker-ді тіркеу, «жаңа нұсқа» күйі, `keepPagesOffline()` |
| `frontend/src/components/Pwa.tsx` | Тіркеу (`PwaRegister`), «Интернет жоқ» жолағы (`OfflineBanner`), «Жаңа нұсқа дайын — Жаңарту» (`UpdateBar`) |
| `frontend/src/lib/tickets.ts` | Іс-шара билеттерінің құрылғыдағы көшірмесі (localStorage `studenthub.tickets`) |
| `frontend/src/lib/config.ts` | `/api/config` соңғы жауабы localStorage `studenthub.config`-та сақталады |
| `frontend/next.config.ts` | `/sw.js` тақырыптары (`no-store`), `NEXT_PUBLIC_BUILD_ID` |

## Интернетсіз не ашылады

- **Қолданба қабығы**: `/`, `/map`, `/settings`, `/roadmap`, `/profile`, `/mine`, `/events`, `/search`,
  `/notifications`, `/saved`, `/services`, `/discounts` (студенттік QR профильден, localStorage-тан салынады), `/calendar`,
  `/subjects`, `/notes`, `/review` (пән, конспект, қайталау: id сұраныс жолында — `/notes?id=…`, сондықтан бір сақталған бет
  кез келген конспектіні интернетсіз ашады; деректер IndexedDB `studenthub-study`-де, `frontend/src/lib/studydb.ts`) — worker орнатылғанда бірден сақталады. Басқа кез келген бет бір рет
  ашылса сақталады (мысалы `/job/j2`).
- **Сабақ кестесі** — басты бетте (`/`), деректері кодта.
- **Кампус картасы** — `/map` және `frontend/public/campus-map.jpg`.
- **Студенттік QR** (Профиль → цифрлық студенттік) — құрылғыдағы профильден жасалады.
- **Дерекқордағы іс-шара билеті және QR**: студент `/event/<id>` бетін не «Менің тізімім»-ді интернетпен ашқанда
  API-дің жауабы (`GET /api/events/{id}`, `GET /api/events/my`) `studenthub.tickets`-ке жазылады, ал `/event/<id>`
  беті worker-ге сақтауға жіберіледі. Интернетсіз билет пен QR осы көшірмеден шығады, үстінде «Сақталған көшірме
  (күні)». API шақырулары өзгерген жоқ — тек жауап есте сақталады.
  Көшірме өшеді: шыққанда (`signOut`), аккаунт өшірілгенде, «Барлық деректі өшіру»-де, сервер «кірмеген» деп
  жауап бергенде, құрылғыға басқа аккаунт кіргенде, іс-шара біткеннен 2 күн өткенде.
- **Құрылғыдағы барлық дерек** (профиль, сақталғандар, жоспар, roadmap) — бұрыннан localStorage-та.

Интернет жоқта:
- әр экранның басында бір жіңішке жол: «Офлайн · жаңартылды 08:42» / «Офлайн · обновлено 08:42» (уақыт белгісіз
  болса — «Офлайн — сақталған деректер көрсетілуде»);
- `api()` бірден `offline` қатесін береді: «Интернет жоқ — бұл әрекетке интернет керек.» (ұзақ күтпейді);
- іс-шарада «Тіркелу», «Бас тарту» батырмалары өшірулі, пікір формасы мен `.ics` сілтемесі жасырын, түсініктеме
  жазылады; «Telegram арқылы кір» батырмасы өшірулі («Кіру үшін интернет керек»);
- ешқашан ашылмаған бет (мысалы `/job/j1`) не `/p/<slug>` → `offline.html` («Интернет жоқ», «Қайталау», сақталған
  бөлімдерге сілтемелер; интернет қайтса өзі қайта жүктеледі). Браузердің «динозавр» беті шықпайды.

## Кэш ережелері (`frontend/public/sw.js`)

| Сұраныс | Стратегия |
|---|---|
| Бет (navigate), `/api`, `/p` емес | Алдымен желі. Желі жоқ, 4 с-тан баяу не 5xx болса — сақталған көшірме. Сақталмаған болса — `offline.html` |
| `/_next/static/*` (хэшті build файлдары) | Алдымен кэш |
| `/fonts/*`, `/icons/*`, `/campus-map.jpg`, `/manifest.webmanifest`, түбірдегі суреттер | Кэштегіні бірден береді, фонда жаңартады |
| Google Fonts (`fonts.googleapis.com`, `fonts.gstatic.com`) | Сол сияқты |
| `/api/*` | **Ешқашан** — worker тіпті ұстамайды (маңызды оқулар беттің өзінде сақталады, төменде «Емтихан аптасы») |
| `/p/*` (ашық портфолио, `no-store`) | **Ешқашан** сақталмайды; интернет жоқта тек `offline.html` |
| Router дерегі (`RSC: 1` тақырыбы не `?_rsc=`) | Тек желі; сәтсіз болса Next бетті толық жүктейді, оны worker сақталған беттен береді |
| `Authorization` тақырыбы бар, GET емес, басқа сайттар | Ұстамайды |

Қосымша:
- Бет кілті — тек жол (`/search?k=jobs` → `/search`), `/index.html` емес, `/`.
- Тек `200`, сол origin, redirect емес, `text/html` жауап сақталады.
- `Cache-Control: no-store` бет сақталмайды. Ерекшелік — сұраныс сайын рендерленетін, бірақ ішінде жеке дерек жоқ
  қабық беттер: жоғарыдағы `SHELL_PAGES` нақты жолдары және `/event/`, `/job/`, `/opportunity/`, `/market/`, `/organize/`, `/plan/`, `/deck/`, `/match/`,
  `/certificate/`, `/employer/` (экран деректі клиентте жүктейді). Жаңа динамикалық бетке жеке дерек
  серверде қосылса — оны `SHELL_DYNAMIC` тізіміне ҚОСПА.
- Авторизация жауаптары `/api/auth/*`, `/api/me` — `/api` астында, сондықтан ешқашан кэштелмейді.

## Нұсқа және жаңарту

Кэш аттары: `studenthub-pages-<VERSION>-<BUILD>` және `studenthub-static-<VERSION>-<BUILD>`.

- `BUILD` — әр build-тің өз id-і (`frontend/next.config.ts`: `BUILD_ID` (docker build arg, git sha) 12 таңбасы, болмаса уақыт).
  Бет worker-ді `/sw.js?v=<BUILD>&t=<build уақыты>` деп тіркейді, сондықтан **әр деплой автоматты түрде жаңа worker орнатады**.
  Желі баяу болғанда кэштен ашылған ЕСКІ бет өз ескі worker-ін тіркемейді (`t` жұмыс істеп тұрған worker-дікінен кіші болса, `lib/pwa.ts` `isOlderThanController`): бұрын осыдан «Жаңа нұсқа дайын» қайта-қайта шығатын.
- `VERSION` — `frontend/public/sw.js` басындағы `const VERSION = 'v1';`. Worker-дің логикасын (ережелерді) өзгерткенде
  көтер: `'v1'` → `'v2'`. Build id өзгермей тұрса да (бір коммиттен қайта деплой) жаңарту шығады.
- Жаңарту автоматты түрде қолданылады. Студент мәтін өрісінде жұмыс істеп отырса, бет фокус өрістен кеткенше немесе
  қойынды жасырылғанша күтеді. Жаттығу, тест-тапсырма, жеке ойын, қонақ ойыны және тікелей эфир кезінде бет қайта жүктелмейді.
  Студент немесе жүргізуші нәтижені көріп, квизден шыққан соң жаңарту жалғасады. Жаңа worker басқа қойындыда
  іске қосылса да, ашық квиз беті шыққанша қайта жүктелмейді. Ұзақ ашық тұрған қойынды (Telegram Mini App)
  жарты сағат сайын және көрінгенде жаңартуды тексереді.
- Жаңа worker белсенді болғанда `studenthub-` префиксті, бірақ ағымдағы емес кэштердің бәрі өшеді.
- Worker тек production build-те тіркеледі (`next dev`-те жоқ) және тек `https:` немесе `localhost`-та.

Push хабарламалары (`push`, `notificationclick`, `pushsubscriptionchange`) да осы worker-де — [PUSH.md](./PUSH.md).

Worker-ді толық өшіру керек болса: `frontend/src/components/AppRoot.tsx`-тен `<PwaRegister />` алып таста және `frontend/public/sw.js`-ті
өзін-өзі өшіретін нұсқамен ауыстыр (`self.registration.unregister()` + кэштерді өшіру) — файлды жай өшірсең,
орнатылған worker-лер ескі кэшпен жұмыс істей береді.

## Орнату туралы белгі

Телефон браузерінде (орнатылмаған: `display-mode: standalone` емес) экран басында кішкентай чип: «Жүктеп алыңыз —
интернетсіз де ашылады» (`components/InstallHint.tsx`, шешімі `lib/install-hint.ts`, тест `install-hint.test.ts`).

- Android Chrome: `beforeinstallprompt` ұсталады (браузердің өз жолағы шықпайды), чипті басу — браузердің орнату
  терезесі бірден. Оқиға болмаса (орнатылған, Firefox) — чип жоқ.
- iPhone/iPad Safari (iOS-тағы Chrome, Firefox, Edge да): парақ «Бөлісу → Басты экранға қосу → Қосу» және iOS 16.4+
  хабарлама туралы ескерту.
- Telegram (Mini App не ішкі браузері), Instagram, Facebook және басқа WebView: орнату жұмыс істемейді, чип «Браузерде
  ашыңыз — орнатуға болады»: Mini App-та `openLink` сыртқы браузерді ашады, басқасында мәзір нұсқауы және «Сілтемені
  көшіру».
- Ноутбукта, орнатылған қолданбада — ешнәрсе.
- «×» — localStorage `siva.installHint` `{at, n}` (try/catch): 14 күннен кейін бір рет қайта шығады, екінші «×»-тан
  кейін ешқашан. Орнатылса (`accepted`, `appinstalled`) — ешқашан. Ештеңе өздігінен ашылмайды, бәрі — басумен.

## Орнатылуы (installable)

`frontend/src/app/layout.tsx` → `metadata.manifest: '/manifest.webmanifest'`. Манифестте `name`, `short_name`, `start_url: /`,
`display: standalone`, иконкалар 192 және 512 (`any`) және толық фонды `icon-maskable-512.png` (`maskable`).
Chrome `Page.getInstallabilityErrors` — бос (Playwright тексеруі).

## Тексеру

```bash
npx next build --webpack
API_ORIGIN=http://127.0.0.1:9 npx next start -p 3016   # API жоқ режим
```

DevTools → Application → Service workers / Cache storage; Network → Offline. Тексеру сценарийі (Playwright):
бір рет интернетпен ашу → `context.set_offline(True)` және серверді тоқтату (Playwright-тың offline белгісі
worker-дің өз сұраныстарына әрдайым жетпейді) → `/`, `/map`, `/settings`, `/roadmap`, `/event/<id>`, `/job/j1`, `/p/x`.

Билетті API-сіз тексеру: `/api/config` (`features.events: true`), `/api/me`, `/api/events/<id>` (`my.status:
"registered"`, `my.ticket`) жауаптарын Playwright `context.route` арқылы беріп, `/event/<id>`-ті интернетпен ашу —
билет UI арқылы `studenthub.tickets`-ке жазылады. Не тікелей localStorage-қа:
`{"v":1,"owner":42,"events":{"7":{"event":<DbEvent, my-мен>,"savedAt":"…"}}}` және `studenthub.config`.

## Емтихан аптасы (FEATURE_OFFLINE)

Себеп: ҚР университет қолданбаларына пікірлердің №1 шағымы — рубежка мен дедлайн кезінде «интернет жоқ» дейді
(интернет бар болса да), құлайды, сессия түсіп қалады, жазылған мәтін өшеді
(`~/replica-studenthub/analysis-2026-11-14/06-reddit-play.md`). `FEATURE_OFFLINE` — әдепкі қосулы; `off` болса тек
оқу кэші өшеді (қате мәтіндері мен жолақтар қалады).

**Интернетсіз / сервер құласа ашылатын негізгі экрандар** (worker бетті, құрылғы деректі береді):
`/timetable` (өз кестесі + топ сілтемесі), `/group?id=…` (топ кестесі және бүгінгі өзгерістер), `/calendar`
(тапсырмалар), `/grades`, `/discounts` → цифрлық студенттік (тірі QR), `/saved`, `/notes`. `/group` пен `/grades`
`SHELL_PAGES`-ке қосылды (`VERSION` → `v5`).

**Оқу кэші** (`frontend/src/lib/offline.ts`, `lib/account.ts` `api()` / `apiRead()`):
- Тек нақты GET жолдары: `/api/me`, `/api/groups/{id}`, `/api/card/token`, `/api/me/platonus/data` («Бағалар» →
  Platonus: журнал, транскрипт, емтихандар) (`GET /api/groups/mine` — өз көшірмесі `lib/groupstore.ts`-те). localStorage
  `siva.read.<жол>` = `{v, uid, at, data}`; 200 000 таңбадан (Platonus — 600 000) үлкені, 30 күннен ескісі сақталмайды.
  Студент «еске сал» басқан дедлайндар, өз кестесі, тапсырмалары — бұрыннан құрылғыда.
  Platonus ажыратылса, оның бағаларының көшірмесі бірден өшеді (`disconnectPlatonus`). Жазу (POST/PATCH/DELETE) ешқашан кэштелмейді, қайталанбайды.
- Тек сол аккаунтқа: `uid` басқа болса оқылмайды және өшеді; құрылғыға басқа аккаунт кірсе бәрі өшеді.
- Тек желі/сервер ақауында қолданылады (offline, network, timeout, 5xx). 401/403/404 — ешқашан.
- Өшеді: шығу, аккаунтты өшіру, «Барлық деректі өшіру», сервер «кірмеген» деп жауап бергенде.
- Неге worker емес: сессия cookie-і HttpOnly (worker кімнің жауабы екенін білмейді), Mini App `Authorization: Bearer`
  жібереді (worker ондай сұранысқа тимейді). Бет өзі аккаунт id-імен сақтайды — екі жағдайда да дұрыс.
- Қолданба интернетсіз ашылса, аккаунт сақталған `/api/me`-ден алынады (`AccountState.savedAt > 0`), сондықтан топ,
  карта, кесте «шығып кеткендей» жоғалмайды. Сервер жауап бергенде нақты жауап ауыстырады.
- Студенттік QR: сақталған токен тек өз терезесі (`validUntil`) біткенше көрсетіледі, кейін — «Интернет жоқ / Сервер
  уақытша қолжетімсіз — кассир картаны тексере алмайды», «QR ескірді».

**Жолақтар мен қате күйлері** (`components/Pwa.tsx`, `components/views/common.tsx`):
- `NetBanner` (әр экранның басы): интернет жоқта «Офлайн · жаңартылды 08:42»; интернет бар,
  бірақ GET 5xx/timeout/қосылмаса — «Сервер уақытша істемей тұр / баяу жауап беріп жатыр / Серверге жету мүмкін
  болмады — сақталған деректер көрсетілуде» + «Қайталау». Уақыт — соңғы API жауабы (`lib/netstate.ts`,
  localStorage `siva.lastsync`). Келесі сәтті жауапта жоғалады.
- `SavedNote`: дерек көшірмеден келгенде «Сақталған көшірме · соңғы жаңарту 08:42».
- `ErrorState`: сақталған ештеңе жоқ болса — себебі сөзбен (интернет жоқ / сервер / timeout / сессия) және
  «Қайталау» не «Қайта кіру». Бос бет не «Error» жоқ.
- `api()` бір жерде ажыратады: `ApiError.kind` = offline | network | timeout | server | session | client
  (`failKind`). GET 15 с-тан соң timeout. 5xx-тің «internal»/proxy 502 HTML-і орнына: «Серверде уақытша ақау —
  интернетіңіз дұрыс». `/api/config` сервер құласа да сақталған қосқыштарды қолданады (бұрын бәрі «өшірулі» болатын).
- **Сессия бітті (401)**: бет орнында қалады, `SessionBar` «Кіру мерзімі бітті. Қайта кіріңіз — жазғаныңыз
  орнында қалады»; жазу кезінде 401 болса кіру терезесі **бөлек қабатта** ашылады (`Shell.tsx` `relogin`,
  `app.tsx` `SheetScope`) — ашық форма/парақ ауыстырылмайды, мәтін өшпейді. Ұзын формалардағы `lib/draft.ts`
  автосақтау бет жабылса да мәтінді сақтайды (Google арқылы кіру бетті қайта жүктейді).

Тексеру: `frontend/e2e/exam-week.spec.ts` (390 px, kk/ru: 7 экран `context.setOffline` + API 500 / 502 / 401),
`src/lib/offline.test.ts`.

## Жүктеме (9:00 толқыны) және денсаулық

`scripts/load/` — Go құралы (тек жергілікті: loopback API, аты `studenthub_load*` дерекқор; прод-қа ешқашан):

```bash
docker exec studenthub-pg psql -U postgres -c "create database studenthub_load_x"
cd backend && DATABASE_URL=postgres://postgres:dev@127.0.0.1:54329/studenthub_load_x go run ./cmd/migrate
cd ../scripts/load
go run . seed  -dsn postgres://postgres:dev@127.0.0.1:54329/studenthub_load_x -users 2000   # студенттер, 80 топ, кампус
# API: DATABASE_URL=… SESSION_SECRET=… API_ADDR=127.0.0.1:18110 FEATURE_CAMPUS=true GOMEMLIMIT=120MiB GOMAXPROCS=2 go run ./cmd/server
go run . run   -dsn … -secret "$SESSION_SECRET" -users 2000 -ramp 60s -opens 3 -pid <api pid>
go run . count -dsn … -secret …     # бір сұранысқа келетін дерекқор транзакциялары
```

Әр студент қолданбаны ашады: `/api/config`, `/api/content`, `/api/me` қатар, сосын `/api/groups/mine`, сосын
`/api/groups/{id}` не `/api/campus/posts`. Есеп: эндпоинт бойынша p50/p95/p99, қателер, API-дің ең үлкен RSS-і.

Табылған тар жерлер және түзетулер:
- `/api/content` әр сұраныста фидті қайта жинап, JSON-ға айналдырып, қосымша көздерді (events, b2b, feeds…) сұрайтын,
  `SHEET_*_CSV` берілсе — Google Sheets-ті де әр сұраныста жүктейтін. Енді қатар келген сұраныстар бір жүктеуді
  бөліседі (`content.Loader.shared`; жауаптан кейін ештеңе сақталмайды) және парақ минутына ең көбі бір рет
  жүктеледі (`SheetTTL`, тек `content.Default`).
- Әр кірген сұраныс: аккаунт тексеру 2 сұраудан 1-ге (`auth.lookup`), `db.WithUser` 3 round trip-тен 2-ге
  (`set_config('role', …)`), `GET /api/me`-дің console/verify тексерулері транзакциясыз бір сұрау (`db.QueryRow`).
  Шектеу CPU емес, дерекқор round trip-тері (pprof: 2 ядроның ~40%-ы).
- `API_MAX_INFLIGHT` (әдепкі 64; 0 = өшірулі) бір уақытта орындалатын сұраныстар; қалғаны `API_QUEUE_WAIT_MS`
  (8000) күтеді, сосын 503 `busy` + `Retry-After: 2` (клиентте «Сервер уақытша…» және сақталған көшірме). WebSocket
  және `/api/health` кезексіз.
- Баяу клиенттен қорғаныс (аудит 2026-12-02, H2): `ReadHeaderTimeout` 10 с, `IdleTimeout` 120 с, `MaxHeaderBytes` 64 КБ;
  сұраныс денесі `API_BODY_TIMEOUT_MS` (15000) ішінде келуі тиіс, multipart және жүктеу жолдары үшін
  `API_UPLOAD_TIMEOUT_MS` (120000). Дене оқылған соң мерзім алынады; WebSocket, `/api/health`, `/api/internal/wa/` тыс.
  `WriteTimeout` жоқ (ЖИ жауабы мен wabot NDJSON ағыны кеш жазады).
- Сайт чаты: аноним IP-ге `CHAT_ANON_PER_DAY` (20) және тарих `CHAT_ANON_HISTORY` (6); кірген пайдаланушы user id бойынша
  `CHAT_LIMIT_PER_DAY`; бүкіл сайтқа `CHAT_GLOBAL_PER_DAY` (3000, теріс = өшірулі), асқанда 429 `global`.
- Сурет декоды: `IMAGE_DECODE_MAX_MB` (48) және бір ортақ слот (`internal/safemedia`); ZIP каталогы `zip.NewReader`-ге дейін
  тексеріледі. Сағаттық notify cron `rate_limits` ескі жолдарын (48 сағаттан ескі) өшіреді.

Нәтиже (2026-11-14, ноутбук, басқа агенттер жүктеп тұрған, API `GOMAXPROCS=2 GOMEMLIMIT=120MiB DB_MAX_CONNS=4`,
2000 студент, FEATURE_CAMPUS/EVENTS/FEEDS/B2B/AMBASSADOR қосулы, қателер екі жақта да 0):

| Сценарий | p95 бұрын → кейін | p99 бұрын → кейін | API RSS шыңы бұрын → кейін |
|---|---|---|---|
| 60 с ішінде ашады, әрқайсы 3 рет (30 000 сұраныс) | 794 → 51 ms | 1352 → 93 ms | 47 → 32 MiB |
| 20 с ішінде, 1 рет | 5513 → 262 ms | 5751 → 383 ms | 97 → 38 MiB |
| 5 с ішінде (қоңырау соққандай), 1 рет | 11199 → 2392 ms | 11743 → 2426 ms | **151** → 129 MiB |

5 с толқынында бұрын RSS 150M шегінен асатын (контейнер OOM-мен өлер еді); енді шектеу кезекте ұстайды.

Денсаулық: `GET /api/admin/health` (тек admin) енді `dbLatencyMs` (`select 1` round trip) және `api` — осы процестің
соңғы 15 минуты: `requests`, `errors5xx`, `errorRate`, `slow` (>2 с), `avgMs` (`backend/internal/reqstats`, жадта,
минуттық 16 себет). `/admin/health` бетінде көрсетіледі. Ашық `/api/health` өзгерген жоқ (`{"status":"ok"}`).
