# Platonus: студенттің университет аккаунтын қосу

SIVA — ресми емес қосымша. Platonus-та OAuth та, refresh token да жоқ, сондықтан студент логин мен құпиясөзін береді,
сервер оларды университеттің Platonus-ына жібереді (`POST <host>/rest/api/login`). **Иесінің шешімі (2026-11-24):**
Platonus токендері бірнеше сағатта бітеді, сондықтан логин мен құпиясөз **шифрланып сақталады** және сессия біткенде
SIVA өзі қайта кіреді (төмендегі «Пароль»). Құпиясөз логталмайды, қайтарылмайды, экспортқа кірмейді. Сессия да
(`sid`, `auth_token`, JSP беттерге керек `JSESSIONID`, `plt_auth_cookie` cookie-лері) AES-256-GCM-мен шифрланған.
Деректер (транскрипт, бағалар, емтихан, ЖОЖ, күнтізбе, справка) — төмендегі «Деректер» бөлімі; кесте Platonus-тан алынбайды.

## Қалай қосылады

| Айнымалы | Мағынасы |
|---|---|
| `FEATURE_PLATONUS_LOGIN` | көпір (кіру/байлау) қосулы, әдепкі өшірулі |
| `FEATURE_PLATONUS_IMPORT` | Platonus сессиясын шифрлап сақтау (карточка, status/disconnect) |
| `PLATONUS_SESSION_KEY` | 64 hex таңба: `openssl rand -hex 32`. Репоға нақты кілт салмаңыз |
| `PLATONUS_PASSWORD_KEY` | 64 hex, құпиясөзге **бөлек** кілт (ұсынылады). Жоқ болса `PLATONUS_SESSION_KEY`-ден HKDF-SHA256 (басқа label) арқылы шығарылады |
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
(белгісіз жолға Platonus 403 + nginx «404» береді): `Do` health-тексеруін жасайды (`GET /rest/integralGpa/selfStudentCard/ru`; `personID` сессиясыз да 200 береді, тексеру бола алмайды),
ол да 401/403 берсе ғана `expired` белгілеп `ErrSessionExpired` қайтарады. `Health(ctx)` — сол тексеру өз алдына.

## Тексерілмеген / ашық

- Платформаның нақты ұзақтығы (сессия қанша тұрады) белгісіз: `expires_hint` бос.
- `Accept-Language`, `clientId` header-лері қойылмайды (v7 интерцепторында бар, міндеттілігі тексерілмеген).
- Тест нақты Platonus-ты шақырмайды (httptest мини-Platonus); живой аккаунтпен тек docs/PLATONUS_API.md қолмен тексерілген.

## Деректер (internal/platonus/live)

Қосылған студенттің Platonus деректері серверде кэштеледі (`platonus_snapshots`, jsonb + `fetched_at`; миграция
`20261123000400_platonus_data.sql`). Бұл бұрынғы «баға мен транскрипт серверде сақталмайды» ережесін студенттің
шешімімен ауыстырады. Барлық кесте `platonus_links`-ке `on delete cascade`: Platonus-ты ажырату немесе аккаунтты
өшіру кэшті де өшіреді. `app_user` тек өз жолдарын оқиды (экспорт: `platonusData`, `platonusSync`,
`platonusProfileFill`), жазатын тек сервер.

| Түрі | Қайдан | Жиілігі |
|---|---|---|
| card (ID-лер + GPA, атысыз) | `selfStudentCard` | күнде |
| transcript | `studentTranscript` | күнде |
| exams | `exam/initial` | күнде |
| gradebook | JSP `current_progress_gradebook_student` | күнде, + «Жаңа баға» хабарламасы |
| applications | ЦОО тізімі | күнде |
| iup, calendar | JSP `indcur`, `calendarview` | семестрге бір рет (семестр ауысса не 120 күннен ескі болса) |

Сабақ кестесі алынбайды (KATU оны Platonus-та жүргізбейді); `client.Schedule` қолданылмайды.

- **Cron**: `GET /api/cron/platonus` (CRON_SECRET, `{due, synced, expired, failed, left, busy?, stopped?}`), `docker/systemd/studenthub-platonus.timer` сағат сайын 06:40–22:40.
  Бір студент 20 сағатта бір рет; студенттер бірінен соң бірі (параллель жоқ), шақырулар арасы 0,4 с, студенттер
  арасы 2 с, бір жүріс ≤ 4 мин (қалғандары келесі жүріске). Сессия қабылданбаса — сілтеме `expired`, сол
  студенттің синхроны тоқтайды.
- **Қосылғанда** толық синхрон фонда басталады (`auth.OnPlatonusSessionStored`), «жаңа баға» хабарламасыз.
- **Қолмен** `POST /api/me/platonus/sync` — 10 минутта бір рет, фонда; экран `GET /api/me/platonus/data`-ны
  `sync.running` біткенше сұрайды. Сессия біткен болса 409 `platonus_expired` («Қайта кіру»).
- **Жаңа баға**: күнделікті синхроннан кейін `legacy.DiffGradebook`, тек студент енгізген бағалар (`Derived` емес),
  бір топталған хабарлама `notify` арқылы (санат `groups` «Тобым», тыныш сағат пен күндік лимит сақталады).
- **ЦОО өтінішінің student блогы**: KATU карточкасы facultyID/cafedraID/professionID = 0 береді. Нақты ID-лер
  `GET …/ssc_application_card/application/{lang}?application_id=N` wrapper-інің `student` блогында (тірі тексерілді):
  facultyID, cafedraID, professionID, specializationID, course, groupName. Справка жасағанда ID-лер жаңа өтініштің
  блогынан алынады (Platonus UI-і сияқты); блокта да жоқ болса 409 `platonus_student_ids_missing`, жоба сақталады,
  жіберілмейді. Күнделікті синхрон студенттің ең жаңа өтінішін бір рет оқиды → карточка толады, professionID → KATU
  бағдарламасы (`katu_programmes.go`, `katu-structure.json`-нан генерацияланған), facultyID → институт
  (`platonus_faculty_institutes`: справка өтініші бар студенттерден үйренеді). **Ешқандай өтініші жоқ студентте** бұл
  деректер бірінші справка өтінішіне дейін жоқ.
- **Профиль**: курс = транскрипттің ағымдағы курсы, институт = студенттің бұрынғы справка өтініштерінің қызметі
  (72–78), болмаса бағдарламаның институты, болмаса үйренілген facultyID; топ = өтініштің `groupName`-і, болмаса
емтихан кестесіндегі топ; мамандық (`users.speciality`) = бағдарлама коды (B057). Студент қолмен өзгерткен өріс
  қайта жазылмайды (`platonus_profile_fill`).
- **Справка по месту требования**: `GET/POST /api/me/platonus/certificates`, `GET …/{id}/pdf`, `GET /api/me/platonus/regions`.
  `confirm:true`-сыз ештеңе жіберілмейді. Platonus сол қызметке аяқталмаған өтінім тұрғанда `create`-ті қабылдамайды
  («У вас имеется невыполненная заявка…»): сақталған жоба (статус 1) болса, жаңасы жасалмай, сол толтырылып
  жіберіледі (`ssc.SubmitDraft`, бір submit); статусы одан әрі болса 409 `platonus_open_application` (статус
  атымен). `create` осындай себеппен қабылданбаса, тізім бір рет қайта оқылады. Күніне 3 өтініш — тек Platonus-та
  өтінім жасалған/жіберілген сұраныстар санайды (өтінімсіз бас тартулар санамайды); (`platonus_cert_requests`, Platonus-қа дейін жазылады;
  `audit_log` `platonus_certificate`, ұйым атынсыз). Бір студенттің бір уақытта бір өтініші: create бойы ұсталатын
  session advisory lock, жауапсыз қалған өтініш 2 минут басқасын бөгейді, `Idempotency-Key` header-і бірінші жауапты
  қайталайды. Бір сұраныс = бір `CreateCertificate`, қайталанбайды, клиент байланысы үзілсе де аяқталады (45 с);
  өтініш жасалып, submit жауапсыз қалса — 202 `unknown`. ≤ 8 с күтеді, әйтпесе `pending`. PDF тек студенттің өз
  тізіміндегі 72–78 қызметтері үшін, 10 мин-та 10 рет, дискіге жазылмайды. Тізім Platonus-тан 20 с-та бір рет оқылады.
  Қызмет (институт) алдымен Platonus-тан (студенттің бұрынғы справка өтініші), болмаса профильдегі институттан
  (`katu-structure.json` sscServiceID); екеуі сәйкес келмесе Platonus-тікі алынады, жауапта `institute`.
  `orgType` тек 3 (байқалған жалғыз мән, мағынасы ТЕКСЕРІЛМЕГЕН, UI-да «басқа ұйым»).
- **Cron қауіпсіздігі**: бір уақытта бір жүріс (`pg_try_advisory_lock`), 4 мин deadline барлық шақыруларға,
  Platonus қатарынан 3 студентке жауап бермесе жүріс тоқтайды (`stopped`, cron_runs-қа сәтті деп жазылмайды).
- **ЖИ чат**: `prepare_certificate` құралы (OpenAI function calling) тек белсенді Platonus сілтемесі бар студентке;
  жауапта `action: {type: "platonus_certificate", draft}` — тек жоба, жіберу сол POST арқылы растаумен.

## Пароль (шифрланып сақталады, автоматты қайта кіру)

- **Не сақталады**: `platonus_links.password_ciphertext` = AES-256-GCM(`{login, password}`), кілт `PLATONUS_PASSWORD_KEY`
  (жоқ болса сессия кілтінен HKDF, label `siva platonus password v1` — бөлек кілт ұсынылады), AAD `pw:v1:<user id>`
  (басқа қолданушыға көшірілген жол ашылмайды). Тек келісім берілгеннен кейін, сессиямен бірге, кіргенде және
  Параметрлерден қосқанда (opt-in жоқ). Келісімге дейінгі жаңа аккаунтта ештеңе сақталмайды — келісімнен кейін
  студент құпиясөзді қайта енгізеді (бұрынғыдай).
- **Кім оқиды**: тек сервер. `app_user`-де бағанға грант жоқ, деректер экспорты бағандарды тізіп алады (құпиясөз жоқ),
  жауаптарда да, логтарда да жоқ. Ашық мәтін byte slice-та, қолданылған соң нөлденеді.
- **Қашан қолданылады**: health-тексеру (`selfStudentCard`) 401/403 берсе, `PlatonusConn` бір рет
  `POST /rest/api/login` жасайды (пайдаланушыға 10 минутта бір рет + логин/университет лимиттері), жаңа сессияны
  сақтайды және бастапқы сұранысты бір рет қайталайды. Cron, «Жаңарту», справка — бәрі осы жолмен.
  Лимит жетсе не қайта кіру сәтсіз болса — сілтеме `expired` (`expired_reason = 'session'`), құпиясөз қалады,
  келесі жолы (cron) қайта кіруге тырысады.
- **Құпиясөз өзгерсе** (Platonus 400 invalid): сақталған құпиясөз өшіріледі, `expired_reason = 'password_changed'`;
  `GET /api/me/platonus` → `reason: "password_changed"`, API 409 `platonus_expired` + `reason` → UI «Platonus паролі
  өзгерген, қайта кіріңіз». Желі/5xx — ештеңе өзгермейді, «Platonus жауап бермей тұр».
- **Қалай өшіріледі**: `DELETE /api/me/platonus` жолды өшіреді (сессия + құпиясөз + кэш), аккаунтты өшіру cascade.
  Кілтті ауыстырсаң ескі жолдар ашылмайды: студенттер қайта кіреді.
