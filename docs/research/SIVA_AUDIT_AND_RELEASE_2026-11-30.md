# SIVA аудиті және 30 қарашадағы түнгі релиздер

## Production күйі

1 желтоқсан, шамамен 03:18 Қазақстан уақыты. API, web және WhatsApp transport бір нұсқада: **`0067422418b6`**. API мен web `healthy`, transport жұмыс істеп тұр және соңғы байланыс оқиғасы `WhatsApp connected`. Бұрынғы сессия сақталды, жаңа QR қажет болмады. Дерекқорда 84 миграция бар. Kaspi production-да конфигурацияланбаған, café demo өшірулі.

Transport алдымен жаңартылды. API мен ішкі worker-лер тоқтатылып, 012–017 миграциялары қолданылған соң API және web іске қосылды. Жаңарту кезінде кідіртілген `studenthub-feeds.timer` қайта белсенді. `studenthub-platonus.service` реподағы unit-пен дәл сәйкес орнатылды. Platonus collector-ы қолмен іске қосылмады. Бұрынғы API-ге оралу үшін жаңа сертификат күйлері мен өзгерген схемаға үйлесетін қалпына келтіру жоспары қажет. [Жаңарту тәртібі](NIGHT_DEPLOY_DRAIN_FIX_2026-12-01.md)

Бірінші релизде API мен web `33a586109904`, transport `5f4bd6877ecd` болды. Сол релизге контексті WhatsApp агенті, үлкен квиз кезегі, Word импорты және ықшам мобильді ойын экрандары кірді.

## 30 қарашадағы аудит дәлелдері

| Бөлім | Есеп | Тексеру көлемі |
|---|---|---|
| Қолданушы жолдары | [UX](SITE_UX_AUDIT_2026-11-30.md) | 24 production маршрут, 48 кадр, жеке дерек пен төлем қолданылмады |
| Әр бетке кіру | [Беттер](SITE_PAGE_BY_PAGE_2026-11-30.md) | 216 жағдай: 191 өтті, 23 бұғатталды, 2 сәтсіз аяқталды. Қосымша 58 tab/query күйі тексерілді. Жеке дерек пен Live WebSocket толық расталмады |
| Фронтенд | [Техникалық аудит](SITE_FRONTEND_AUDIT_2026-11-30.md) | 34 page файлы, 208 адрес пен үлгі, 200 component/feature файлы, 24 тұжырым |
| Бэкенд | [API және операциялар](SITE_BACKEND_AUDIT_2026-11-30.md) | 50 пакет, 589 маршрут және 15 cron жолының тізімі |
| Қауіпсіздік | [Негізгі есеп](SITE_SECURITY_AUDIT_2026-11-30.md) | Identity, файл/ЖИ және интеграция тексерістері, код пен production дәлелдері көрсетілген |
| Салыстыру | [Ұқсас жобалар](SITE_COMPARABLES_2026-11-30.md) | 12 upstream репозиторийі мен лицензиясы, студенттің 15 міндеті |
| Бұрынғы Claude аудиті | [Тұжырымдарды салыстыру](CLAUDE_AUDIT_COMPARISON_2026-11-30.md) | Тарихи тұжырымдар сол күнгі код пен жария дерекке салыстырылды |
| Жаңа WhatsApp агенті | [Тәуелсіз бастапқы шолу](WHATSAPP_AGENT_RELEASE_REVIEW_2026-11-30.md) · [Түзетулерді тексеру](WHATSAPP_AGENT_FINAL_VERIFICATION_2026-12-01.md) | Тоғыз блоктаушы жағдайға түзету енгізілді, жергілікті дерекқормен 21 нысаналы тест өтті |

## Аудит қорытындылары және релиздегі күйі

| Басымдық | Ақау | Қазіргі күй |
|---|---|---|
| P1 | Reader/homework күйі аккаунттар арасында араласады, құрылғыны тазалау сертификат дерекқорын өткізіп алады | Бірінші релиздегі түзетулер prod-та. 38 unit тесті және Go, Chromium/IndexedDB, typecheck тексерістері өтті. [Құрылғы құпиялығы](NIGHT_PRIVACY_FIXES_2026-11-30.md) |
| P1 | Platonus import таңдауын елемейді, сәтсіз семестр ауысуы ескі бағаны жаңа тақырыппен көрсетеді | Бірінші релизде import таңдауы мен семестр күйі түзетілді. Екінші релизде ажырату мен қайта қосу жарыстары жабылды, оқу дерегін жазу нақты Platonus байланысына бекітілді. [Алғашқы түзетулер](NIGHT_PLATONUS_FIXES_2026-11-30.md) · [Import шолуы](NIGHT_PLATONUS_IMPORT_RACE_REVIEW_2026-12-01.md) · [Sync шолуы](NIGHT_PLATONUS_SYNC_GENERATION_REVIEW_2026-12-01.md) |
| P1 | Quiz редакторында нұсқа не аймақ жойылғанда дұрыс жауап ауысады | Бірінші релиздегі түзету prod-та. 9 unit тесті, Chromium, DB және 27 бағалау жағдайы өтті. [Тексеру](NIGHT_QUIZ_KEY_FIXES_2026-11-30.md) |
| P1 | Staff ауысқанда complaint рұқсаты, PDF ресурсын шамадан тыс бөлу | Рұқсат пен PDF allocation/deadline және беттерді бір рет аралау түзетулері бірінші релизде. PDF бюджеті үдерістің RSS жадына жеке шек қоймайды. [Staff](NIGHT_STAFF_SCOPE_FIX_2026-12-01.md) · [PDF шектері](NIGHT_PDF_LIMITS_FIX_2026-12-01.md) |
| P1 | Google unlink-тен кейін автоматты қайта қосылу, credential өзгерту жарыстары | Екінші релизде әдейі қайта байланыстыру және ескірген не қайтарылған сессиямен credential жазуды тоқтату іске қосылды. 012 миграциясы ауысу кезіндегі ескі unlink жазбасын да қорғайды. [Identity шолуы](NIGHT_GOOGLE_UNLINK_REVIEW_2026-12-01.md) |
| P1 | Сертификатты сол idempotency key-мен қайталау 409-да тұрып қалады, PDF басқа байланыс арқылы ізделеді | 013 және 016 екінші релизде. Сұрау расталған application-ға бекітіледі, белгісіз нәтиже тексеру күйінде қалады, PDF бастапқы chat пен Platonus байланысына бекітілді. Pending жолын алып тастау мен outbox-қа жазу арасында үзіліс болса, жеткізу жоғалуы мүмкін. [Қайталау](NIGHT_CERTIFICATE_RETRY_REVIEW_2026-12-01.md) · [PDF](NIGHT_CERTIFICATE_PDF_BINDING_REVIEW_2026-12-01.md) |
| P1/P2 | Қайтарым расталмайды, уақытша webhook қатесі төлем оқиғасын жоғалтады | API қорғаныстары prod-та, sidecar протоколы мен retry fixture-лері CI-де өтті. Kaspi конфигурацияланбаған, нақты төлем жасалмады. Қайтарым міндетін үзілістен кейін қалпына келтіру және бастапқы төлем сомасы мен merchant-ті растау ашық. [Refund](NIGHT_REFUND_TRUTH_REVIEW_2026-12-01.md) · [Webhook](NIGHT_KASPI_WEBHOOK_REVIEW_2026-12-01.md) |
| P2 | Feed жеткізілді деген белгі ерте қойылады | 015 миграциясы мен жаңарған collector prod-та. Расталған қабылдау ғана жеткізілді деп белгіленеді, анық бас тарту шектеулі қайталанады, екіұшты нәтиже тексеруге қалады. Нақты арнаға жеткізу осы релиздің smoke тексерісіне кірмеді. [Feed шолуы](NIGHT_FEED_DELIVERY_REVIEW_2026-12-01.md) |
| P2 | Notes жазылмаса да «сақталды» дейді, сүзгі қатесінде бұрынғы жолдар қалады | Екінші релизде сақтау нәтижесі тексеріледі, екі табтағы тәуелсіз нұсқалар қалпына келтіруге сақталады, басқа сүзгінің жолдары жасырылды. Жергілікті Chromium-да тексерілді. [Сақтау шолуы](NIGHT_STORAGE_TRUTH_REVIEW_2026-12-01.md) |
| P2 | Service worker ойынды үзеді, config уақытша қатеден кейін қалпына келмейді, қараңғы reader контрасты төмен | Үш түзету де екінші релизде. PWA тексерісі нақты service worker-мен жергілікті Chromium-да өтті. [PWA](NIGHT_PWA_QUIZ_REVIEW_2026-12-01.md) · [Config](NIGHT_CONFIG_RECOVERY_REVIEW_2026-12-01.md) · [Reader](NIGHT_READER_CONTRAST_FIX_2026-12-01.md) |
| P2 | Admin health 15 cron жолының жетеуін ғана қамтыды | Екінші релиз барлық 15 тіркелген жолды көрсетеді. Аяқталу белгісі systemd іске қосылғанын немесе әр студенттің дерегі жаңарғанын растамайды. [Cron шолуы](NIGHT_CRON_HEALTH_REVIEW_2026-12-01.md) |
| P2 | Үш partial KATU импорты және аудит кезінде шамамен 199 сағат ескірген бір feed | KATU-дың жеті апталық сабақ архивінің біреуі DNS қатесімен ашылмады. Бағдарлама атауын түзететін `843b5800` жұмысы prod-қа шыққан жоқ. `01-077-26-24` тобының 15 апталық сабағы бар, академиялық күнтізбедегі қысқы сессия 14–25 желтоқсан. Нақты бакалавр емтихан кестесі мен feed-тің кейін жаңарғаны расталмады. [Бастапқы backend аудиті](SITE_BACKEND_AUDIT_2026-11-30.md) |

## WhatsApp және квиз

- Бірінші релиз нақты санды сұрайды, контекст пен материалды ажыратады, үлкен тапсырманы шифрланған кезекке қояды және шығын, нәтиже мен жеткізуді бір транзакцияда тіркейді. Жеке тапсырма chat пен аккаунт байланысына бекітіледі. Оқыту мысалдары анық келісіммен, шифрланған түрде 90 күнге дейін сақталады. Келісімді қайтарып алу мысалдарды өшіреді. Экспорт қолмен мақұлданады, автоматты оқыту қосылмаған. [Тексеру](WHATSAPP_AGENT_FINAL_VERIFICATION_2026-12-01.md) · [Дерек саясаты](WHATSAPP_TRAINING_DATA_2026-11-30.md)
- Екінші релиз оқу сұрақтарына арналған ашық техникалық терминдерге рұқсат береді, топ контекстін шектеулі әрі шифрланған күйде сақтайды, дайын квиз бен оқу материалын ажыратады. Transport API қосылымын алмағаны анық болса ғана қайта сұрайды. [Жауап сүзгісі](NIGHT_BOT_GUARD_QUALITY_2026-12-01.md) · [Топ контексті](NIGHT_GROUP_CONTEXT_FIX_2026-12-01.md) · [Материалды өңдеу](NIGHT_MATERIAL_INTENT_FIX_2026-12-01.md) · [Transport](NIGHT_TRANSPORT_RETRY_REVIEW_2026-12-01.md)
- Телефондағы квиздің әрекет нысаналары кемінде 44 px, ұзын мәтін ойын ішінде айналдырылады, ойыннан шыққанда фокус пен бет қалпы қалпына келеді. Бес қысқа жауаптың нақты телефонға сыйғанын тексеру ашық.
- Word банкінен 200 сұрақ пен 1 000 жауап нұсқасы алынды. OMML формулалары оқылды. Бес Word суреті және жауап нұсқасы қайталанған үш сұрақ белгіленді. Белгіленбеген жауап кілтін иесі растауы керек. [Импорт есебі](WORD_MATH_IMPORT_2026-11-30.md)

## Шығарылымды тексеру

- **Бірінші релиз.** `33a58610` үшін CI толық өтті. Жергілікті 11 Go пакеті `-race`, API vet, transport test/vet, frontend typecheck/lint және 516 unit тесті өтті. Нақты провайдер 27,71 секундта 40 бірегей сұрақ жасады, жауап кілті бөлек тексерілді. Planner жиынтығында 25/26 жағдай өтті, қалған status жағдайы бөлек қайта тексерісте өтті. Хабарлама жібермейтін production smoke-тың фото бойынша кейінгі тексерісі шифрланған тапсырмада 23 тақырыпты растады. [CI 46499528410](https://github.com/raissov01/studenthub-plus-kz/actions/runs/46499528410)
- **Екінші релиз.** Нақты `0067422418b6e80bfb8c55eea46f47f4762e1394` және оның алдындағы `9fbf0560` үшін екі CI іске қосылымында да 9/9 тапсырма өтті. Олар Go, transport, Kaspi sidecar, frontend build және тесттерді, төрт Playwright shard пен real-API exam сценарийін қамтыды. Бекітілген жұмыс көшірмесінде 8 Go пакеті `-race`, API vet және transport test/vet өтті. Нақты провайдермен бір жаңа planner іске қосылымында 26/26 синтетикалық жағдай өтті. [Нақты SHA, CI 46519913477](https://github.com/raissov01/studenthub-plus-kz/actions/runs/46519913477) · [Алдыңғы SHA, CI 46517636470](https://github.com/raissov01/studenthub-plus-kz/actions/runs/46517636470)
- **Екінші релиздің production smoke-ы.** Нақты WhatsApp хабарламасы жіберілмейтін 9 тексеріс өтті. Орысша оқу сұрағы, ашық API/дерекқор терминдері, топты нақтылау, қауіпсіз Ogg voice-only, қауіпті мәтінді дыбыстамау, Word кілтін растау, фото бойынша сан сұрау, бес агент кестесі мен үш қызметтің күйі қамтылды. Жеке фото тексерісі санды күту күйін растады, ал тақырып тексергіші `sourceTopics=0` қайтарды. Екінші релизде 23 тақырыптың сақталуын растау ашық.
- Жеке production аккаунттарымен толық UI, физикалық телефондағы ойын және нақты жеке Platonus құжат жеткізуі ашық тексеріс болып қалды.

## Сақтық көшірме және қалпына келтіру

Бірінші релиз алдындағы `/root/studenthub-before-agent-20261130T194845Z.dump` каталогында 206 `TABLE DATA` жазбасы бар, көлемі 4 776 279 байт. Екінші релиз алдында 30 қараша 21:44 UTC-де алынған `/root/studenthub-before-phase2-20261130T214436Z.dump` көлемі 4 895 634 байт, каталогында 211 `TABLE DATA` жазбасы бар. Онымен бірге `/root/studenthub-before-phase2-20261130T214436Z-uploads.tgz` сақталды. Көшірмелер бастапқы файлдарға сәйкес келді.

30 қараша 03:40 KZ-дегі тәуліктік көшірменің дерекқоры, uploads және бөлек конфигурация архиві ноутбукке шифрланып көшірілді. Оқшауланған PostgreSQL қалпына келтіруі 203 кестені растады және 84 миграцияға дейін өтті. Қолмен іске қосылған backup service сәтті аяқталды, тәуліктік user timer қосулы және белсенді. Бұл сынақ жаңа релиз алдындағы 211 жазбалы архивті, қолданбаның толық ауысуын және нақты файлдар мен WhatsApp құрылғы сессиясын қалпына келтіруді қамтыған жоқ. [Ноутбукке көшіру мен restore дәлелі](siva-offhost-backup-2026-12-01.md) · [Қалпына келтіру тәртібі](../operations/offhost-backup.md)

## Үшінші релиз

1 желтоқсан, шамамен 15:30 Қазақстан уақыты. API және WhatsApp transport **`a8ff0aceda23`** нұсқасында, web өзгермей `0067422418b6` қалды (frontend-ке өзгеріс кірмеген). Жаңа миграция бір ғана: `20261205001800_print_file_removal.sql` (аддитивті, drain қажет болмады). Қазір дерекқорда 85 миграция бар. Деплой екі қадаммен: алдымен тек wabot, сосын миграциямен API.

- **Құрамы.** KazATU бағдарлама атауын қалпына келтіру, желтоқсан кестесінің дәлелі, print файлын өшіруді қайталау, API panic логтарынан сұрау дерегін алу, WhatsApp фото транскрипциясын сақтау, KazATU бағдарлама CAS қоршауы, нақты квиз бөлігі/саны/тілі түзетулерін ескеру. Қайта ревьюден кейін бір бөлікті квиз кейінгі сан өзгерісінде бөлінбейді, қазақ жалғаулы тіл сөздері танылады, теріске шығару қысқа тіркесте ескеріледі.
- **CI.** Бірінші run [46622609788](https://github.com/raissov01/studenthub-plus-kz/actions/runs/46622609788) `Go vet + test` job-ында құлады: panic-лог тесті CONNECT redirect-ін тек 307 деп күткен, ал CI Go 1.25 оны 301-мен қайтарады (жергілікті Go 1.27 өткізіп жүрген). Тест екі кодты қабылдайтын болды, өнімдегі код өзгермеді. Нақты SHA [46625318391](https://github.com/raissov01/studenthub-plus-kz/actions/runs/46625318391): 9/9 job өтті.
- **Нақты провайдер.** `api.openai.com`, `gpt-4.1-mini`: planner жиынтығы 29/29 өтті (түзетулерден кейін де).
- **Бэкап.** `/root/studenthub-before-release3-20261201T102909Z.dump`, 5 123 936 байт, каталогында 213 `TABLE DATA`. Бірге `/root/studenthub-before-release3-20261201T102909Z-uploads.tgz` (204 байт: `uploads` ішінде тек бос каталогтар, екінші релиздегімен бірдей).
- **Smoke.** API мен web `healthy`, `WhatsApp connected` (сессия сақталды), 10 минутта `status 400|upstream failed|panic` бойынша API логы бос, сайттың басты беті мен `/api/health` 200. Нақты WhatsApp хабарламасы жіберілмеді.
- **Қайтару.** `/opt/studenthub/docker/.env` ішінде `API_TAG` пен `WABOT_TAG` мәнін `0067422418b6`-ге қайтарып, `docker compose up -d --no-deps api wabot`. Миграция аддитивті, бұрынғы API онымен үйлесімді.
- **Ашық.** Doccheck синхронизациясы (`agent-night-doccheck`) бұл релизге кірмеді. Нақты WhatsApp-та түзетілген квиз сценарийлерін тексеру, физикалық телефондағы ойын және жеке Platonus құжат жеткізуі ашық. Жергілікті Go 1.27 мен CI Go 1.25 арасындағы айырмашылық қайталанбас үшін жергілікті тексерісте `GOTOOLCHAIN=go1.25.0` қолдану керек.

## Төртінші релиз

1 желтоқсан, шамамен 20:30 Қазақстан уақыты. API және web **`0a83c0264522`** нұсқасында, WhatsApp transport өзгеріссіз `a8ff0aceda23` (wabot-қа тиген өзгеріс жоқ). Құрамы: құжат чек-листінің сервер синхроны (`agent-night-doccheck`) және `20261205001900_doc_checklist_sync.sql` миграциясы. Drain қажет болмады.

- **CI.** Run [46675174797](https://github.com/raissov01/studenthub-plus-kz/actions/runs/46675174797): 9/9 өтті. Бірінші әрекетте Playwright shard 4/4 тест емес, `playwright install --with-deps chromium` қадамында құлады (`security.ubuntu.com` қаріп пакеттерін жүктей алмады, желі сәтсіздігі). Қайта іске қосқанда shard нақты тестпен өтті.
- **Жергілікті тексеріс.** doccheck және server Go пакеттері `go1.25.0`-мен өтті, doccheck/device-privacy TS тесттері 18/18, diff-те секрет жоқ.
- **Бэкап.** `/root/studenthub-before-release4-20261201T151014Z.dump`, 5 449 675 байт, 213 `TABLE DATA`; uploads tgz 204 байт (бос каталогтар).
- **Smoke.** API мен web `healthy`, API логында `status 400|upstream failed|panic` жоқ, `schema_migrations` = 86, `doc_checklist_sync` кестесі бар, басты бет пен `/api/health` 200, `/api/me/doc-checklists` аутентификациясыз 401. wabot қайта іске қосылмады, соңғы `WhatsApp connected` оқиғасы өзгеріссіз.
- **Қайтару.** `/opt/studenthub/docker/.env`: `API_TAG`=`a8ff0aceda23`, `WEB_TAG`=`0067422418b6`, кейін `docker compose up -d --no-deps api web`. Миграция аддитивті болуы тиіс, бірақ қайтарар алдында `doc_checklist_sync` деректерін тексеру керек.
- **Ашық.** Нақты қолданушы құрылғыларында чек-лист синхроны, екі құрылғы арасындағы қайшылық жағдайлары тексерілмеді.

## Бесінші релиз

1 желтоқсан, шамамен 22:55 Қазақстан уақыты. API, web және WhatsApp transport бір нұсқада: **`1530c5c65ad9`**. Құрамы: WhatsApp арқылы тіркелу, Platonus-қа бір реттік сілтеме мен чат коды, WhatsApp кодымен кіру (`agent-wa-signup`) және `20261205002000_wa_signup.sql`. Фича `FEATURE_WA_SIGNUP` флагымен **өшік** күйде шықты: флаг прод `.env` файлдарында да, API контейнерінде де жоқ.

- **Merge.** Бір конфликт: `frontend/src/lib/i18n/en.ts` (екі жақ та жаңа аудармалар қосқан), екі блок да сақталды, қайталанған кілт жоқ.
- **CI.** Run [46706236501](https://github.com/raissov01/studenthub-plus-kz/actions/runs/46706236501): барлық job өтті. Жергілікті: auth, features, server, wabot, me, cmd/wabot Go тесттері (`go1.25.0`), `test:ts` 533/533, секрет-скан таза.
- **Бэкап.** `/root/studenthub-before-release5-20261201T174228Z.dump`, 5 688 926 байт, 214 `TABLE DATA`; uploads tgz 204 байт.
- **Деплой.** `DEPLOY_BACKEND=true RUN_MIGRATIONS=true DEPLOY_FRONTEND=true DEPLOY_WABOT=true`. Drain қажет болмады, миграция аддитивті.
- **Smoke.** API мен web `healthy`, API логында `status 400|upstream failed|panic` жоқ, `schema_migrations`=87, `wa_signups`, `wa_web_links`, `wa_login_codes` кестелері бар, басты бет пен `/api/health` 200, `/api/auth/whatsapp/request` флаг өшік кезде 404. Wabot қайта қосылғанда `WhatsApp connected`, QR сұралмады. Нақты WhatsApp хабарламасы жіберілмеді.
- **Қайтару.** `.env`: `API_TAG`=`WEB_TAG`=`0a83c0264522`, `WABOT_TAG`=`a8ff0aceda23`, содан кейін `docker compose up -d --no-deps api web wabot`. Жаңа кестелер қалады, олар флагсыз қолданылмайды.
- **Ашық.** Флагты қосып, нақты WhatsApp арқылы тіркелу мен кіру ағынын тексеру әлі жасалмады.

## Алтыншы релиз

1 желтоқсан, шамамен 23:40 Қазақстан уақыты. API **`c874e8c13700`** (`agent-wa-agent2` + прод платформа), web және WhatsApp transport өзгеріссіз `1530c5c65ad9` (`cmd/wabot` пен web-ке өзгеріс жоқ, сондықтан қайта жиналмады, WhatsApp сессиясына тиген жоқ). Миграция жоқ. Құрамы: `llm` қабаты (gpt-5.4-mini негізгі, claude-haiku-5-5 резерв) және V2 агенті (бір агент, tool calling). Durable memory кірмеді.

- **Env.** `/opt/studenthub/.env` (API `env_file`-ы; `docker/.env` тек тегтер үшін): `WA_AGENT_V2=true`, `LLM_PRIMARY=openai:gpt-5.4-mini`, `LLM_FALLBACK=anthropic:claude-haiku-5-5`, `ANTHROPIC_API_KEY`. Файл құқығы 600. Env тек API-ге жетеді, wabot LLM env-ін оқымайды. `WA_AGENT_ENABLED` берілмеген, әдепкі қосулы.
- **CI.** Run [46714567865](https://github.com/raissov01/studenthub-plus-kz/actions/runs/46714567865): барлық job өтті. Жергілікті `go1.25.0`: llm, chat, wabot, quiz, feeds, notebook, platonus тесттері өтті, секрет-скан таза.
- **Нағыз провайдер (деплойдан бұрын).** `TestLiveProviders`: OpenAI gpt-5.4-mini 7/7 және Anthropic claude-haiku-5-5 7/7 (plain, json, schema, tools, tools roundtrip, tools-сіз соңғы шақыру, vision), бос `tools` 400 бермеді. V2 live `TestWAAgentV2ProviderDialogs`: 23/23.
- **Бэкап.** `/root/studenthub-before-release6-20261201T182718Z.dump`, 5 917 507 байт, 217 `TABLE DATA`; `.env.bak-release6` (екі `.env` үшін, құқық 600).
- **Бақылау (15 мин).** API `healthy`, API мен wabot логында `status 400|upstream failed|panic|fallback` жоқ, `llm: role=planner provider=openai model=gpt-5.4-mini ok`, кешігу 1,2–2,3 с, басты бет пен `/api/health` 200. WhatsApp-қа хабарлама жіберілмеді.
- **Қайтару.** `.env`-те `WA_AGENT_V2=false` және API-ді қайта қосу; жеткіліксіз болса `API_TAG=1530c5c65ad9`.
- **Ашық.** Нақты қолданушы сынағы пайдаланушыда. Hotfix 7 (Haiku-ға ауысу, дыбыстау тыйымы, стиль түзетулері) бөлек шығады.

## Жетінші релиз (hotfix)

2 желтоқсан, шамамен 01:45 Қазақстан уақыты. API **`6309343a0674`** (`agent-hotfix7` `f00c7808` + прод платформа + тест түзетулері). Web мен WhatsApp transport өзгеріссіз `1530c5c65ad9` (`cmd/wabot` пен frontend-ке өзгеріс жоқ). Миграция жоқ.

- **Құрамы.** Дыбыстау тек аудио, қорлау тыйымы, рөлге бөлек fallback (`LLM_PLANNER_FALLBACK`), pending тазалау, жеке чат FIFO кезегі, телефон сүзгісі, кінәламайтын бас тарту, қазақ тілін анықтау.
- **Env (`/opt/studenthub/.env`, құқық 600).** `WA_AGENT_V2=true`, `LLM_PRIMARY=openai:gpt-5.4-mini`, `LLM_FALLBACK=anthropic:claude-haiku-5-5`, `LLM_PLANNER=anthropic:claude-haiku-5-5`, `LLM_PLANNER_FALLBACK=openai:gpt-5.4-mini`. `ANTHROPIC_API_KEY` қолданушы қойған жаңа мәнмен қалды. Sonnet қойылмады (қаржы себебі).
- **CI.** Run [46728634527](https://github.com/raissov01/studenthub-plus-kz/actions/runs/46728634527): 9/9 өтті. Алдыңғы run-да үш тест құлаған, барлығы біздің өзгеріске қатысы жоқ, уақытқа тәуелді тест ақаулары: `feeds` `TestCollectorPipeline` (қатты жазылған дедлайн `2026-12-01` нақты сағатпен салыстырылып `expired`), `printshop` `TestEstimateEndpointEtaReminderAndReport` (`shopkit.Clock` `24:00` қабылдамайды, `OpenAt` жабылу минутын қоспайды, сондықтан 23:59-да дүкен жабық), gradebook e2e (аналитиканың 1,5 с таймерімен `POST /api/events`). Үшеуі де тест кодында түзетілді, өнімдегі `OpenAt`-қа тиген жоқ.
- **Нағыз провайдер.** `TestLiveProviders` екі провайдерде 15/15. V2 live: Haiku-да `public_schedule_typo` құлайды (`agent-release6` кодымен де, яғни hotfix регресі емес), бір жүгіруде `quiz_without_count` да; OpenAI-да 2/3 жүгіруде әр жолы басқа тест құлады (дисперсия). Hotfix8-де промпт ережесімен түзетіледі.
- **Бэкап.** `/root/studenthub-before-release7-20261201T194221Z.dump`, 6 175 599 байт, 217 `TABLE DATA`; `/opt/studenthub/.env.bak-release7`.
- **Smoke.** API `healthy`, `llm` env API контейнерінде дұрыс, басты бет пен `/api/health` 200, API мен wabot логында `status 400|upstream failed|panic` жоқ, wabot қайта қосылмады (соңғы `WhatsApp connected` өзгеріссіз, QR жоқ). Бақылау кезінде (01:43–01:58) трафик болмады: `llm:` жолдары жоқ, сондықтан `role=planner provider=anthropic` және `reply_len` нақты мәндері әлі расталмады. WhatsApp-қа хабарлама жіберілмеді.
- **Қайтару.** `API_TAG=c874e8c13700` және `.env.bak-release7` қалпына келтіру, `docker compose up -d --no-deps api`.
- **Ашық.** Нақты трафикте planner/reply_len логын қарау, Haiku `public_schedule_typo` (hotfix8).

## Сегізінші релиз

2 желтоқсан, шамамен 03:15 Қазақстан уақыты. API, web және WhatsApp transport бір нұсқада: **`8d8989a01b30`**. Құрамы: `agent-hotfix8` (persona, Haiku effort мен кэш, ұзақ жады, reask, топ шаблондары, 8 таңбалы код, reply контексі), `agent-wa-transport` (typing, оқылды, реакция, жауапты бөлу, кіріс дауыс, транспорттағы debounce) және әр V2 айналымында жауап тілін айқын көрсететін жол. Миграция: `20261205002100_wa_memory.sql` (`wa_mem_facts`, `wa_mem_messages`, `wa_mem_summaries`).

- **Merge.** Бір конфликт: `backend/cmd/wabot/transport.go` (`Incoming` құрылымы), екі жақтың өрістері де сақталды. Debounce атаулары қақтығыспайды: API `WA_DEBOUNCE_MS` әдепкі 0, transport 2500, олар бөлек env файлдарынан оқылады.
- **CI-дағы ақаулар.** Біріктіруден кейін үшеуі шықты (екеуі `agent-hotfix8` мен `agent-wa-transport` бұтақтарының өз CI-ында да құлаған): `docs/SECURITY.md` route audit дрейфі, `en.ts` ағылшынша аудармалары (6 санды → 8 санды), `wa-signup` e2e 6 таңбалы кодпен. Үшеуі де түзетілді. Run [46755606695](https://github.com/raissov01/studenthub-plus-kz/actions/runs/46755606695): 9/9 өтті. Алдыңғы run-да shard 2 (`cafe`, `install-offline`) бір рет құлап, қайта іске қосқанда өтті, frontend-ке тимейтін уақытқа тәуелді жарыс деп жорамалданады.
- **Агент тілі.** Haiku планнері жаңа persona промптында қысқа ағылшынша сұраққа орысша жауап беретін (`english_stays_english`, 4/5 жүгіруде құлады, OpenAI-да 3/3 өтті). Статикалық промпт кэштелгендіктен, әр айналымның server-state жолына тіл нұсқауы қосылды: нақты сұраныс, содан кейін соңғы хабарлама тілі, содан кейін тред тілі. Кириллица мен латын аралас хабарлама тек кириллица сөздері қазақша болса ғана қазақша деп саналады. Haiku live: 3 жүгіруде `english_stays_english` және барлық тіл кейстері өтті, тек бұрыннан бар `public_schedule_typo` қалды.
- **Нағыз провайдер.** `TestLiveProviders` өтті. V2 live (Haiku): жоғарыдағы нәтиже.
- **Бэкап.** `/root/studenthub-before-release8-20261201T220330Z.dump`, 6 665 740 байт, 217 `TABLE DATA`; `.env.bak-release8` және `wabot.env.bak-release8`.
- **Env.** `wabot.env`-ке кіріс дауыс үшін `OPENAI_API_KEY` қосылды (API `.env`-тегі мән, құқық 600). API env өзгермеді: `WA_AGENT_V2=true`, `LLM_PRIMARY=openai:gpt-5.4-mini`, `LLM_FALLBACK=anthropic:claude-haiku-5-5`, `LLM_PLANNER=anthropic:claude-haiku-5-5`, `LLM_PLANNER_FALLBACK=openai:gpt-5.4-mini`.
- **Smoke.** API, web `healthy`, `schema_migrations` = 88, `wa_mem_*` кестелері бар, басты бет пен `/api/health` 200, wabot қайта іске қосылғанда `WhatsApp connected`, QR сұралмады. 15 минутта API мен wabot логында `status 400|upstream failed|panic|presence|voice|error` жоқ. Трафик болмағандықтан `role=planner provider=anthropic` мен `reply_len` әлі расталмады. WhatsApp-қа хабарлама жіберілмеді.
- **Қайтару.** `API_TAG`=`6309343a0674`, `WEB_TAG`=`WABOT_TAG`=`1530c5c65ad9`, `.env.bak-release8` пен `wabot.env.bak-release8` қалпына келтіру. Миграция аддитивті, `wa_mem_*` кестелері қалады.
- **Ашық.** Нақты трафикте planner, `reply_len`, кіріс дауыс, typing/оқылды/реакция және жады жұмысы. Haiku `public_schedule_typo`.

## Тоғызыншы релиз (сайт)

2 желтоқсан, шамамен 05:15 Қазақстан уақыты. API, web және WhatsApp transport бір нұсқада: **`9af887dc27ca`**. Миграция жоқ. Go 1.27.4 (`agent-sec-a`) барлық backend пен wabot-қа әсер еткендіктен, үш образ да қайта жиналды.

- **Құрамы** (11 бұтақ, осы ретпен): `agent-n2-b1` (тұрақсыз тесттер, Platonus жасы, cafe e2e), `agent-n2-f1a` (Platonus тұйығы, баға, «Бүгін», топ кестесі), `agent-n2-f1b` (анықтама іздеу, квиз жобасы/каталог), `agent-n2-f2` (a11y, aria-live, 404), `agent-ui-polish` (радиус токендері, таб, /all, бос күйлер, кітапхана), `agent-quiz-glass` (квиздің iOS Liquid Glass дизайны), `agent-n2-focus` (фокус-сессия, оқу белсенділігі), `agent-n2-mistakes` (қате→карточка, әлсіз жерлер), `agent-seo` (метадеректер, sitemap, robots, JSON-LD, OG, верификация), `agent-booktext` (134 кітаптың мәтін режимі), `agent-sec-a` (N1 timeout, N2 чат шегі, N8 rate_limits тазалау, N10 safemedia, N13 Go 1.27.4).
- **Конфликттер.** `en.ts` (екі жақтың аудармалары біріктірілді, қайталанған кілт алынды), `package.json` `test:ts` тізімі (екі тізімнің одағы), `globals.css` (радиус токендері мен F2 селекторы бірге), `features.go` мен `config.ts` (`focus`, `studylog`, `mistakecards`, `weakspots` төртеуі де).
- **CI.** Run [46774931770](https://github.com/raissov01/studenthub-plus-kz/actions/runs/46774931770): 9/9 жасыл. Жолда табылған және түзетілген себептер: `TestChat` (тест ортасы `CHAT_ANON_HISTORY`-ді көмекші функциядан кейін қайта қойған), `Seg` көрші қойындыға көшуде React `currentTarget`-ті тазалап, фокус жоғалған (түзетілді), F2 спектері нақты қосымшаға сәйкес емес (`/chat`, `/event/abc` қайта бағыттауы, қажетті mock-тар), `nav.spec` бірінші `main` баласы JSON-LD скрипті, `desktop.spec` сүзгі панелінің жаңа мәтіні, `e2e/seo.spec.ts` ES2017 нысанында `s` жалауын қабылдамайды, `katu-timetable`/`groups` e2e тесттері жүгіру сағатына тәуелді (runner UTC, қолданба Алматы уақытымен жұмыс істейді; браузер енді `Asia/Almaty` белдеуінде, спектер Алматы күнін есептейді).
- **Бэкап.** `/root/studenthub-before-release9-20261201T231603Z.dump`, 6 660 830 байт, 220 `TABLE DATA`; `.env.bak-release9` және `wabot.env.bak-release9`.
- **Флагтар.** Прод `.env`-ке қосылды: `FEATURE_FOCUS=true`, `FEATURE_STUDYLOG=true`, `FEATURE_MISTAKECARDS=true`, `FEATURE_WEAKSPOTS=true`. `/api/config` төртеуін де `true` қайтарады. Төртеуі де құрылғыдағы немесе қолданушының өз дерегімен жұмыс істейді.
- **Smoke.** API, web `healthy`; басты бет, `/robots.txt`, `/sitemap.xml` (17 адрес), `/quiz`, `/focus`, `/welcome`, `/api/health` 200; лендингтің SSR мәтінінде «SIVA (Сива)» және JSON-LD бар; кітап 25-тің мәтін режимі `/files/swr-text/25.json` 200; API логы таза (`status 400|upstream failed|panic` жоқ); wabot `WhatsApp connected`, QR сұралмады.
- **Қайтару.** `API_TAG`, `WEB_TAG`, `WABOT_TAG` = `8d8989a01b30`, `.env.bak-release9`, содан кейін `docker compose up -d --no-deps api web wabot`. Миграция жоқ.
- **Ашық.** (1) Белгісіз жол (`/definitely-not-a-page`) HTTP 200-мен ағынмен жауап береді және оның HTML-інде `noindex` жоқ (Next not-found метадеректерін ағынды жауапқа қоспайды); тесттен алынды, түзету бөлек. (2) `Seg` қойындысында Home/End пернесімен фокус баяу runner-де жоғалады, спектте тек көрсеткілер тексеріледі. (3) Search Console пен Яндекс верификациясы: `GSC_HTML_FILE` және `YANDEX_HTML_FILE` env-тері (web контейнері) әлі қойылмаған, кодтарды алып қою керек.
