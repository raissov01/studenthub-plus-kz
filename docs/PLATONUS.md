# Platonus: студенттің университет аккаунтын қосу

SIVA — ресми емес қосымша. Platonus-та OAuth жоқ, сондықтан студент логин мен құпиясөзін береді, сервер оларды
университеттің Platonus-ына **бір рет** жібереді (`POST <host>/rest/api/login`). Құпиясөз сақталмайды, логталмайды,
қайтарылмайды. Сақталатыны — Platonus қайтарған сессия (`sid`, `auth_token` және JSP беттерге керек
`JSESSIONID`, `plt_auth_cookie` cookie-лері), AES-256-GCM-мен шифрланған. Сессия бітсе студент қайта кіреді
(үнсіз қайта кіру жоқ: құпиясөз жоқ). Кесте/баға/справка алу әлі жасалмаған (docs/PLATONUS_API.md — тексерілген
endpoint-тер, келесі тапсырма). Кіру көпірі: docs/SECURITY.md, `internal/auth/platonus.go`.

## Қалай қосылады

| Айнымалы | Мағынасы |
|---|---|
| `FEATURE_PLATONUS_LOGIN` | көпір (кіру/байлау) қосулы, әдепкі өшірулі |
| `FEATURE_PLATONUS_IMPORT` | Platonus сессиясын шифрлап сақтау (карточка, status/disconnect) |
| `PLATONUS_SESSION_KEY` | 64 hex таңба: `openssl rand -hex 32`. Репоға нақты кілт салмаңыз |
| `PLATONUS_SUBJECT_KEY` | 64 hex: аккаунт хэшінің кілті, бір рет қойылады (өзгерту барлық байланысты үзеді) |
| `PLATONUS_UNIVERSITIES` | кодтағы тізімді тарылтады (әдепкі `kazatu`); жаңа адрес қоспайды |

Кілт жоқ болса: байлау/status `503 platonus_not_configured` (құпиясөз Platonus-қа жіберілмей-ақ), `/api/config`-те
`platonusConnect: false`, карточка жасырын. Кілтті ауыстырсаң ескі жолдар ашылмайды: студенттер қайта кіреді.

## API

- `POST /api/me/platonus` `{university, login, password, import: ["session"]}` — байлау + верификация; сессия тек `import: ["session"]` (студенттің таңдауы) болса **және** қолданушы деректер келісімін берген болса ғана шифрланып сақталады (жаңа Platonus аккаунты келісімсіз ашылады: жауапта `platonusImport.status = "skipped"`, студент кейін Баптаулардан қосады);
  жауап `{user, platonusImport: {status, loginMask}}`. Логин: **КАТУ-да университеттің толық email-ы**
  (`…@kazatu.edu.kz`), жай студент коды `400 invalid` береді.
  Қателер: `platonus_invalid` 401, `platonus_unexpected` 502 (JSON емес, жаңа `login_status`, токен жоқ, 406),
  `platonus_unavailable` 503 (желі, 5xx, редирект), `platonus_taken` 409 (бір Platonus аккаунты бір SIVA
  аккаунтына: `users.platonus_subject` unique), `platonus_mismatch` 409, `rate_limited` 429.
- `GET /api/me/platonus` — `{connected, status: none|active|expired, university, loginMask, connectedAt, lastCheckedAt}`.
  Шифрмәтін мен токендер ешқашан қайтарылмайды.
- `DELETE /api/me/platonus` — сақталған сессияны әрқашан өшіреді. Аккаунтта басқа кіру тәсілі болса (Telegram, Google, расталған email+құпиясөз) Platonus байланысы мен студент белгісі де алынады. Тек Platonus бар аккаунтта байланыс қалады (`signInKept: true`). Platonus logout endpoint-і белгісіз, шақырылмайды.
- Лимиттер: IP бойынша 60/15 мин, логин бойынша 5/15 мин (сәтті кіру санауышты тазалайды), университет бойынша 300/15 мин. Университет санауышы соңғы тексеріледі: оны тек Platonus-қа шынымен баратын әрекет арттырады (бір логинге жасалған жаудыру университетті бұғаттамайды). Кіру өлшемі: тек `login_status: "success"` + бос емес `sid` және `auth_token`; қалғаны `platonus_unexpected`.

## Сақтау

Кесте `platonus_links` (RLS қосулы, `app_user`-ге грант та, саясат та жоқ, `cafe_kaspi_sessions` сияқты). Шифр
форматы `v1:nonce:ct`, **AAD = `v1:<user id>`**: басқа қолданушыға көшірілген жол ашылмайды. Логин сақталмайды:
тек маска (`b.***li`); аккаунт кілті `users.platonus_subject = HMAC-SHA256(кілт, host:login)` (кілт `PLATONUS_SUBJECT_KEY`, жоқ болса `SESSION_SECRET`-тен шығарылады; студент email-дерінің кеңістігі кішкентай, сондықтан кілтсіз хэш болмайды). `app_user` тек өз жолының метадеректерін (host, маска, статус, уақыттар) оқи алады: олар деректер экспортына (`platonusLink`) кіреді, шифрмәтінге қолы жоқ. Аккаунт өшірілсе жол
`on delete cascade`-пен кетеді (`deletion_test.go` тексереді).

## Болашақ fetcher-лерге (Go)

`auth.OpenPlatonusConn(ctx, userID)` → `(*PlatonusConn).Do(req)`: `sid` + `token` header-лері және сақталған cookie-лер
қойылады, сұраныс тек сессияның өз хостына (https), редирект ілеспейді. 401/403 жалғыз өзі сессияны бітірмейді
(белгісіз жолға Platonus 403 + nginx «404» береді): `Do` `GET /rest/api/person/personID` health-тексеруін жасайды,
ол да 401/403 берсе ғана `expired` белгілеп `ErrSessionExpired` қайтарады. `Health(ctx)` — сол тексеру өз алдына.

## Тексерілмеген / ашық

- Платформаның нақты ұзақтығы (сессия қанша тұрады) белгісіз: `expires_hint` бос.
- `Accept-Language`, `clientId` header-лері қойылмайды (v7 интерцепторында бар, міндеттілігі тексерілмеген).
- Тест нақты Platonus-ты шақырмайды (httptest мини-Platonus); живой аккаунтпен тек docs/PLATONUS_API.md қолмен тексерілген.
