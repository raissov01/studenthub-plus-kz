# SIVA — құжаттар

SIVA үш бөліктен тұрады: Next.js фронтенд (`frontend/`), Go API (`backend/`) және Docker деплой қабаты
(`docker/`). Production — ортақ VPS (`85.137.91.47`), хосттағы nginx артында Docker Compose.

## Түбірлік құрылым

```text
.
├── AGENTS.md                 агенттерге қысқа ереже (frontend/AGENTS.md — Next.js туралы)
├── README.md
├── frontend/                 Next.js 16 қосымшасы
│   ├── src/
│   │   ├── app/              маршруттар: [[...slug]] (барлық таб, статикалық), job/opportunity/event/p (серверде)
│   │   ├── components/       қабық (Shell), экрандар (views/), квиз, UI
│   │   ├── features/         аналитика, кері байланыс, roadmap, Telegram
│   │   └── lib/              күй (store), фид (content-client), маршруттар, PWA, API клиенттері
│   ├── public/               sw.js, offline.html, шрифттер, белгішелер
│   ├── e2e/                  Playwright тесттері (mocked және real-api)
│   ├── tools/                контраст, экран суреттері, квиз тексерулері
│   └── next.config.ts        output: 'standalone', CSP, /api rewrite (тек dev/test)
├── backend/                  Go модулі github.com/raissov01/studenthub-plus-kz/backend
│   ├── cmd/                  server, migrate, routes (SECURITY.md), e2etest, json-to-csv, cafe-seed (тек dev)
│   ├── cmd/                  server, migrate, feeds-collect, routes (SECURITY.md), e2etest, json-to-csv
│   ├── internal/             auth, content, bot, notify, quiz, events, market, b2b, … (бұрынғы pkg/)
│   ├── migrations/           *.sql, аты бойынша ретпен, әрқайсысы бір рет (cmd/migrate)
│   ├── data/                 jobs/opportunities/discounts.json — Google Sheets істемесе API-дің қоры
│   ├── feeds/sources.yaml    мүмкіндіктер ағынының дереккөздері (docs/feeds.md)
│   └── templates/sheets/     Google Sheets үлгі CSV-лері
├── docker/
│   ├── backend.Dockerfile    Go → статикалық бинарлар (server + migrate + feeds-collect), alpine, non-root
│   ├── frontend.Dockerfile   Next standalone, node:22-alpine, non-root
│   ├── docker-compose.yml    PRODUCTION (ортақ VPS): postgres + api + web
│   ├── docker-compose.local.yml      ноутбукта бүкіл стек, бастапқы кодтан
│   ├── docker-compose.override.yml   + nginx контейнері, бір origin (:8088)
│   ├── nginx.host.conf       VPS хосттағы nginx (сайт + ескі sslip API хосты)
│   ├── nginx.conf            nginx контейнері TLS-пен (Swarm / жеке сервер нұсқасы)
│   ├── nginx.local.conf      nginx контейнері, жергілікті
│   ├── stack.yml             Docker Swarm нұсқасы (міндетті емес)
│   ├── smart-deploy.sh       ноутбуктан: өзгергенін ғана жинау, жіберу, қолдану
│   ├── deploy.sh             толық деплой (smart-deploy, бәрі қосулы)
│   ├── vps-apply.sh          серверде орындалатын бөлігі (build жоқ)
│   ├── swarm-init.sh, swarm-deploy.sh
│   └── systemd/              cron/notify timer-лері (хостта, API-ді 127.0.0.1:8110 арқылы шақырады)
├── services/
│   └── kaspi-pos/            кофейня Kaspi sidecar (ресми емес клиент, upstream 175577e), docs/cafe.md
├── scripts/
│   └── detect-smart-deploy.sh   diff → қай сервис қозғалады
├── docs/
└── archive/                  ескі бір файлдық нұсқа (legacy/) және systemd деплойы (deploy-systemd/)
```

## Негізгі бағыттар

- **Жылдамдық.** Қосымшаның қабығы және барлық таб (`/`, `/search`, `/calendar`, `/profile`, …) build кезінде
  алдын ала жасалады. Таб басқанда сервер ештеңе есептемейді: тек дайын статикалық RSC. Фид (вакансиялар,
  мүмкіндіктер, жеңілдіктер) браузерде: жадтағы / localStorage-тағы соңғы көшірме бірден көрінеді,
  `GET /api/content` фонда жаңартады (`frontend/src/lib/content-client.ts`).
- **Бір origin.** Браузер үшін бәрі `https://studenthub.studywithraissov.com`: `/api/*` пен квиз WebSocket-і
  nginx-тен тура Go-ға, қалғаны Next-ке.
- **Сервер build жасамайды.** VPS жады клиент боттарымен ортақ: image-дер ноутбукта (не CI-да) жиналып,
  `docker save | ssh docker load` арқылы барады.

## Құжаттар

| Тақырып | Файл |
| --- | --- |
| Архитектура, диаграмма | [architecture.md](./architecture.md) |
| Жергілікті орта | [setup.md](./setup.md) |
| Деплой шолуы, нұсқалар (Compose / Swarm / CI) | [deployment/overview.md](./deployment/overview.md) |
| VPS, env, systemd → Compose көшу, rollback | [deployment/vps.md](./deployment/vps.md) |
| Smart deploy ережелері | [deployment/smart-deploy.md](./deployment/smart-deploy.md) |
| Резерв көшірме, қалпына келтіру | [operations/backup-restore.md](./operations/backup-restore.md) |
| Апта сайынғы әкімшілік тізім | [operations/admin-weekly.md](./operations/admin-weekly.md) |
| Аккаунттар, сессиялар, env | [ACCOUNTS.md](./ACCOUNTS.md) |
| Telegram бот | [BOT.md](./BOT.md) |
| Кофейня: алдын ала тапсырыс, Kaspi (кофейняның өз шоты), пилот runbook | [cafe.md](./cafe.md) |
| Полиграфия: файл жүктеу, сервер бағасы, кезек, оператор тақтасы, пилот runbook және полиграфияға сұрақтар | [print.md](./print.md) |
| Контент (Google Sheets, data/*.json) | [CONTENT.md](./CONTENT.md) |
| Мүмкіндіктер ағыны (Telegram, сайттар, ИИ сүзгісі) | [feeds.md](./feeds.md) |
| PWA, офлайн, емтихан аптасы (FEATURE_OFFLINE), жүктеме тесті, API денсаулығы | [PWA.md](./PWA.md) |
| Браузер хабарламалары (Web Push) | [PUSH.md](./PUSH.md) |
| Google арқылы кіру (OAuth, Console қадамдары, Android дизайны) | [GOOGLE_LOGIN.md](./GOOGLE_LOGIN.md) |
| Тілдер (kk / ru / en), ағылшын сөздігі | [I18N.md](./I18N.md) |
| Атау (SIVA), неге ішкі атаулар `studenthub`, иесінің қолмен қадамдары | [BRAND.md](./BRAND.md) |
| Қауіпсіздік тақырыптары | [HEADERS.md](./HEADERS.md) |
| API маршруттарының аудиті (генерацияланады) | [SECURITY.md](./SECURITY.md) |
| Аналитика | [ANALYTICS.md](./ANALYTICS.md) |
| Сауалнама, анонимді өтініш, әл-ауқат (анонимдік схемасы) | [UNIVOICE.md](./UNIVOICE.md) |
| Клубтар (FEATURE_CLUBS), ресми сеид | [clubs.md](./clubs.md), [clubs-seed.md](./clubs-seed.md) |
| Оқу топтары және топ кестесі (FEATURE_GROUPS): староста, алым/бөлім апта, өзгеріс хабарламасы, /today | [groups.md](./groups.md) |
| ҚАТУ ресми сабақ кестесі (FEATURE_KATU_TIMETABLE, әдепкі өшік): күнделікті импорт, парсер, TLS, Platonus тобы / таңдау, өзгеріс хабарламасы (тек қосқанға), әкімші есебі | [KATU_TIMETABLE.md](./KATU_TIMETABLE.md) |
| Сақталған іздеу, жаңа сәйкестік хабарламасы, «Сізге сәйкес» реті (FEATURE_ALERTS) | [ALERTS.md](./ALERTS.md) |
| Анықтама (справка) сұрау және күйі, ЖОО қызметкерінің кезегі (FEATURE_DOCREQ) | [DOCREQ.md](./DOCREQ.md) |
| Университет / деканат көрсеткіштері, тек жиынтық сандар (FEATURE_DEANDASH) | [DEANDASH.md](./DEANDASH.md) |
| Студенттік жол, шетелде магистратура мен тағылымдама, басты беттегі «Сенің кезеңің» (FEATURE_JOURNEY) | [JOURNEY.md](./JOURNEY.md) |
| «Құжаттарды дайындау»: бағдарламалардың ресми құжаттар тізімі, жалпы бағдар (қайдан, қанша уақыт), жеке чек-лист және оның сервер көшірмесі | [DOCCHECK.md](./DOCCHECK.md) |
| Кітап оқу құралы: бет / мәтін режимі, белгілер, синхрон, экспорт, OCR және reflow (FEATURE_READER) | [READER.md](./READER.md) |
| Емтихан симуляторы: Digital SAT, IELTS Academic (FEATURE_EXAMSIM, әдепкі өшік): қозғалтқыш, импорт, кілт тексеру, нәтиже | [exam-sim.md](./exam-sim.md) |
| «Кітаптан сұра»: тек кітаптан жауап, бет дәйексөзі, конспект / карточка / тест, өз PDF (FEATURE_NOTEBOOK), сақтау таңдауы, пилот құны | [NOTEBOOK.md](./NOTEBOOK.md) |
| Карточкаларды аралықпен қайталау: FSRS (`ts-fsrs`), «Қайталау қарқыны», SM-2-ден көшу, сақтау пішімі | [FLASHCARDS.md](./FLASHCARDS.md) |
| «Пәндерге пікір»: пән туралы аноним бағалар мен модерацияланған кеңестер, Platonus арқылы рұқсат, 5 пікірден бастап (FEATURE_SUBJECT_REVIEWS) | [SUBJECT_REVIEWS.md](./SUBJECT_REVIEWS.md) |
| Әлеуметтік лента: арна және студент жазбалары, тақырыптар, ▲▼ / ♥ A/B, пікірлер, шағым, ағын көпірі, сеид (FEATURE_SOCIAL_FEED, әдепкі өшік) | [SOCIAL.md](./SOCIAL.md), [api/social.md](./api/social.md) |
| «Сен үшін»: әлеуметтік лентаның жекелендірілген табы — сигналдар, скор формуласы, зерттеу, әртүрлілік, rollup, баптау (FEATURE_SOCIAL_REC, әдепкі өшік) | [SOCIAL_REC.md](./SOCIAL_REC.md) |
| Коворкинг: орынды 1–2 сағатқа брондау, QR арқылы растау, 15 минуттан соң босату, әкімші CRUD (FEATURE_COWORKING, әдепкі өшік) | [COWORKING.md](./COWORKING.md), [api/coworking.md](./api/coworking.md) |
| Кампус картасы: 2GIS/OSM деректері, MapLibre, OpenFreeMap → өз PMTiles, маршрут сілтемелері, «Қате бар» модерациясы, иесі растауы керек тізім | [CAMPUS_MAP.md](./CAMPUS_MAP.md) |
| «Фокус» таймері және «Оқу белсенділігі» торы: құрылғыдағы журнал, 90 % ережесі, абсолют уақыт (FEATURE_FOCUS, FEATURE_STUDYLOG) | [FOCUS.md](./FOCUS.md) |
| Браузерлік тесттер | [E2E.md](./E2E.md) |
| API модульдері | [api/](./api/) |
| Промпттар / ТЗ, паритет | [prompts/](./prompts/), [PARITY.md](./PARITY.md) |
| Дизайн | [design/](./design/) |

## Жиі командалар

```bash
# фронтенд
cd frontend && npm ci && npm run dev            # http://localhost:3000, /api → localhost:8080
cd frontend && npx tsc --noEmit && npx eslint . && npm run test:ts && npm run build
# бэкенд
cd backend && go run ./cmd/server               # :8080
cd backend && go vet ./... && go test ./...
# бүкіл стек Docker-де
docker compose -f docker/docker-compose.local.yml up -d --build
# деплой (ноутбуктан)
DRY_RUN=1 bash docker/smart-deploy.sh           # не өзгерді, не жүреді
bash docker/smart-deploy.sh
```
