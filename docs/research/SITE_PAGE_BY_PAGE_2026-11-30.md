# SIVA беттерін браузерде жеке тексеру · 30 қараша 2026

**34 Next.js бет файлы 216 бөлек маршрут жағдайын береді. Браузерде жеке ашылғаны — 216/216.** Қосымша 58 таб, параметр және сілтеме күйі бөлек есепке алынды. Өту мәртебесі жолда жазылған әрекетке қатысты. Студент, қонақ және синтетикалық рөл нәтижелері бөлек бағандарда көрсетілген. [Маршруттар, әрекеттер және дәлелдер](site-audit-2026-11-30/page-coverage.json) · [Кестеде сүзгілеуге арналған CSV](site-audit-2026-11-30/page-coverage.csv)

Аудит 30 қарашада басталып, жергілікті уақытпен 1 желтоқсанға өтті. Журналдардағы уақыт UTC бойынша берілген.

## Нақты байқалған жағдайлар

- **Вакансия болмаса, `/match` бос қалады.** 390 × 844 Chromium терезесінде сервер 200 қайтарды. Бет қайта бөлек ашылғанда `/api/content` ішіндегі `jobs` саны 0 болды. Деректі күткеннен кейін негізгі аймақта мәтін, тақырып және басқару элементі болмады. Қонаққа іздеуге немесе басқа бөлімге өтуге арналған осы бетке тән әрекет ұсынылмайды. Кодтағы бос `jobs` тармағы `null` қайтарады. Бос күйге «Қазір вакансия жоқ» түсіндірмесі мен вакансиялар бөліміне өту әрекетін қосып, бос каталогпен тексеруге болады. [Production бетін ашу](https://studenthub.studywithraissov.com/match) · [Компонент](../../frontend/src/components/views/ai.tsx#L435) · [Браузер өлшемдері](site-audit-2026-11-30/walk-shell-evidence.jsonl)
- **Ескірген вакансия сілтемесі басқа жұмыстың сәйкестік ұпайын көрсетеді.** Өндірістегі интерфейстің жергілікті көшірмесіне үш жасанды вакансия берілді. Екінші вакансияның жарамды сілтемесі сол вакансияны және оның ұпайын ашты. Тізімде жоқ ID-ге тікелей өткенде адрес жолағында сол ID қалса да, бет бірінші вакансияны таңдап, оның ұпайын көрсетті. Белгілі бір ID сұралғанда сол жазбаның жоқ екенін көрсету, ал әдепкі таңдауды параметрсіз `/match` үшін сақтау керек. [Екі бақылау, `match-confirm:1` және `match-confirm:2`](site-audit-2026-11-30/walk-shell-evidence.jsonl) · [Вакансия таңдау](../../frontend/src/components/views/ai.tsx#L435)
- **Қонақтың Platonus сілтемесі мен таб нәтижесі ажырасады.** Бұл тексерісте профильден Platonus сілтемесін басып, мекенжайға өтіп, браузермен кері оралдық. Алдыңғы production жүрісінде сол сілтеме таңдалғанда `/grades?t=platonus` ашылып, қолданушы қолмен баға қосу экранына түсті. Ресми журналға кіру әрекетін сол жерде көрсету және кіруден кейін бастапқы мақсатқа қайтару қажет. [Алдыңғы UX аудиті](SITE_UX_AUDIT_2026-11-30.md) · [Табтарды таңдау](../../frontend/src/lib/pages.ts#L122)
- **Рөлдерге арналған әрекеттерді шынайы аккаунтсыз тексеруге болады.** Жергілікті origin өндірістегі жария HTML және JS файлдарын көрсетеді. Барлық API жауаптары тесттік. Браузер баристаның панелін, модератордың жұмыс орнын, панелі жоқ студенттің күйін және әкімшінің сүзгілерін тексерді. Модерация батырмасының әсері сол тесттің жадындағы дерекпен шектелді. [Сценарий нәтижелері](site-audit-2026-11-30/walk-isolated-workflows.json) · [Бастапқы тесттер](../../frontend/e2e/admin-console.spec.ts)

## Орта бойынша қамту

| Орта | Өтті | Шектеулі | Ақау | Расталмаған |
|---|---:|---:|---:|---:|
| Production қонақ | 128 | 83 | 1 | 4 |
| Синтетикалық рөл немесе дерек | 72 | 1 | 1 | 142 |
| Иесінің аккаунты | 0 | 3 | 0 | 213 |

Бір URL бірнеше ортада тексерілсе, ол бірнеше жолға кіреді.

## Қалай оқылады

`өтті` — көрсетілген күйде жазылған әрекет орындалды. `шектеулі` — бет ашылды, бірақ мақсатты мазмұнға аккаунт, рөл, жарамды элемент, QR немесе функция тетігі керек. `ақау` — браузерде бақыланған нәтиже. Тесттік дерекке қатысты қателер жергілікті бағанда көрсетіледі. `—` — сол күйде расталмаған. Қонаққа рөл бермейтін production экраны мен рөл берілген жергілікті экранның екеуі де бір жолда көрінуі мүмкін.

Негізгі тізімде 115 registry жолы, 6 анықтамалық құжат, 33 студенттік жол нұсқаулығы, 19 дайындық бағдарламасы және 4 құжат түрі бар. Бұлар бірге 177 ақырлы жолды береді. Бұған арнайы `page.tsx` файлдарындағы қалған бағыттар, жұмыс беруші мен контент редакторының белгілі `rest` нұсқалары және `/organize/new`, `/market/new`, `/market/mine` қосылды. `/quiz` және `/sim` екі рет есептелген жоқ. Еркін ID бар жолда бір немесе бірнеше нақты үлгі тексеріледі. [Роутер](../../frontend/src/lib/routes.ts) · [Статикалық параметр генераторы](../../frontend/src/app/[[...slug]]/page.tsx)

Production қонақ жүрісі серверге өзгеріс жібермейді. Қатысушылар тізімі, студент жарияланымдары және жеке дерек бар API-лерге қажет жерлерде бос жергілікті жауап берілді. Жол дерегіндегі `fixtures` сол шектеуді көрсетеді. Телефон және desktop тексерістері Chromium viewport арқылы жасалды. Әр жолдан өлшемін көруге болады. Сайт бойымен KK, RU және EN күйлерінің тексерісі бар, бірақ үш тіл мен екі өлшемнің әрбір комбинациясы әр URL-да қайталанбаған. Желілік және console бағаны нақты навигацияның бақылау терезесін сипаттайды. Жалпы бет журналы HTTP 400+ жауаптары мен браузер қателерін санайды. Үшінші тарап ресурстары оқшауланған, байланыстың әр үзілуіне арналған бөлек із жүргізілмеген. HTTP 200-ден кейінгі бос бет немесе кіру диалогы жеке нәтиже ретінде жазылды. Бұрынғы кадрлардың абсолют жолдары аудит жүргізілген машинада ғана ашылады. Жаңа өлшемдер, орындалған әрекеттер және олардың нәтижелері осы каталогтағы JSON файлдарында сақталған.

## Навигация және құрылғыдағы күй

19 дайындық бағдарламасының әрқайсысында құжат нұсқаулығына апаратын түйме басылды. Барлығы тиісті `/docguide/...` бетіне өтті. Құжат түрлеріндегі ішкі сілтемелер анықтамалар бөліміне жеткізді. Әр бағдарламаның аты, нақты мекенжайы, оқылған тақырыптары және тексерілген өлшемі бөлек жазылды. [Нұсқаулықтар журналы](site-audit-2026-11-30/walk-guides.json)

Қонақ Services бетінен кампус картасына, AI-дан чатқа, бос Saved бетінен іздеуге, түйіндемеден профиль редакторына және Learn бетінен кестеге өтті. Кері батырмасы арқылы шыққан бет әр бақылауда жазылды. `/pay` ішінде төлем мерзімін енгізу терезесі ашылып, Escape арқылы жабылды. `/chat` ішіндегі мәтін редакторда тексеріліп, сұрау жіберілгенге дейін тазартылды. [Әрекет пен шыққан URL журналы](site-audit-2026-11-30/walk-shell-evidence.jsonl)

28 атаулы таб сілтемесі жеке ашылды. Қонақта `/grades?t=platonus` үшін негізгі бағалар табы таңдалды. `/events?t=conf` үшін барлық іс-шара табы таңдалды. Жұмыс пен тағылымдаманың бірнеше сүзгісіне тікелей кіргенде жеке таб көрсетілмеді. Іздеу компоненті дерегі бар табтарды ғана ұсынады. Мұндай жолдың өзі ашылғанымен, сұралған санатты сол күйде тексеру мүмкін болмады. [Табтардың нәтижелері](site-audit-2026-11-30/page-coverage.json) · [Көрінетін табтарды таңдау](../../frontend/src/components/views/search.tsx#L540)

## Маршрут бойынша нәтиже

Төмендегі кестеде канондық 216 жолдың 216-і браузерде ашылды. Барлық тексерілген орта бойынша нәтиже — 191 өтті, 23 шектеулі, 2 ақау, 0 расталмаған. Қосымша query күйлері мен алғашқы/соңғы өлшемдер, нақты қадамдар, консоль және HTTP нәтижелері JSON-да берілген. [Толық тізілім](site-audit-2026-11-30/page-coverage.json) · [Жалпы беттер өлшемдері](site-audit-2026-11-30/walk-shell-evidence.jsonl)

| Маршрут | Production қонақ | Тесттік рөл немесе дерек | Иесінің аккаунты |
|---|---|---|---|
| `/` | өтті | — | — |
| `/admin` | шектеулі | өтті | — |
| `/admin/ambassadors` | шектеулі | өтті | — |
| `/admin/audit` | шектеулі | өтті | — |
| `/admin/cafe` | шектеулі | өтті | — |
| `/admin/clubs` | шектеулі | өтті | — |
| `/admin/content` | шектеулі | өтті | — |
| `/admin/content/[id]` | шектеулі | өтті | — |
| `/admin/content/new` | шектеулі | өтті | — |
| `/admin/docs` | шектеулі | өтті | — |
| `/admin/employers` | шектеулі | өтті | — |
| `/admin/exports` | шектеулі | өтті | — |
| `/admin/feeds` | шектеулі | өтті | — |
| `/admin/health` | шектеулі | өтті | — |
| `/admin/market` | шектеулі | өтті | — |
| `/admin/mentors` | шектеулі | өтті | — |
| `/admin/moderation` | шектеулі | өтті | — |
| `/admin/points` | шектеулі | өтті | — |
| `/admin/print` | шектеулі | өтті | — |
| `/admin/queue` | шектеулі | өтті | — |
| `/admin/reports` | шектеулі | өтті | — |
| `/admin/roles` | шектеулі | өтті | — |
| `/admin/shop` | шектеулі | шектеулі | — |
| `/admin/staff` | шектеулі | өтті | — |
| `/admin/timetable` | шектеулі | өтті | — |
| `/admin/university` | шектеулі | өтті | — |
| `/admin/users` | шектеулі | өтті | — |
| `/admin/verify` | шектеулі | өтті | — |
| `/admin/voice` | шектеулі | өтті | — |
| `/admission` | өтті | — | — |
| `/ai` | өтті | — | — |
| `/alerts` | шектеулі | өтті | — |
| `/all` | өтті | — | — |
| `/ambassador` | шектеулі | — | — |
| `/ambassador/apply` | шектеулі | — | — |
| `/ambassador/mentors` | шектеулі | өтті | — |
| `/ambassador/rating` | өтті | — | — |
| `/announcements` | өтті | — | — |
| `/applications` | өтті | — | — |
| `/booth` | шектеулі | өтті | — |
| `/cafe` | өтті | өтті | — |
| `/cafe/orders` | шектеулі | — | — |
| `/cafe/staff` | шектеулі | өтті | — |
| `/calendar` | өтті | өтті | — |
| `/campus` | шектеулі | өтті | — |
| `/campus-life` | өтті | — | — |
| `/cards` | өтті | — | — |
| `/certificate/[code]` | шектеулі | — | — |
| `/certificates` | шектеулі | — | шектеулі |
| `/chat` | өтті | — | — |
| `/checkin` | шектеулі | — | — |
| `/club` | өтті | — | — |
| `/clubs` | өтті | — | — |
| `/courses` | өтті | — | — |
| `/deck/[id]` | — | өтті | — |
| `/discounts` | өтті | — | — |
| `/doc/academic` | өтті | — | — |
| `/doc/medical` | өтті | — | — |
| `/doc/mobility` | өтті | — | — |
| `/doc/status` | өтті | — | — |
| `/doc/study` | өтті | — | — |
| `/doc/transcript` | өтті | — | — |
| `/docguide/exchange` | өтті | — | — |
| `/docguide/internship` | өтті | — | — |
| `/docguide/masters` | өтті | — | — |
| `/docguide/wat` | өтті | — | — |
| `/docs` | өтті | — | — |
| `/edit` | өтті | — | — |
| `/employer` | шектеулі | өтті | — |
| `/employer/apply` | шектеулі | өтті | — |
| `/employer/jobs/[id]` | шектеулі | өтті | — |
| `/employer/jobs/[id]/edit` | шектеулі | өтті | — |
| `/employer/jobs/new` | шектеулі | өтті | — |
| `/employer/join/[code]` | шектеулі | өтті | — |
| `/event/[id]` | — | өтті | — |
| `/events` | өтті | — | — |
| `/exam` | өтті | — | — |
| `/feedback` | шектеулі | — | — |
| `/foryou` | өтті | — | — |
| `/gpa` | өтті | — | — |
| `/grad-internships` | өтті | — | — |
| `/grades` | өтті | — | — |
| `/grants` | өтті | — | — |
| `/group` | шектеулі | өтті | — |
| `/internships` | өтті | өтті | — |
| `/interview` | өтті | — | — |
| `/job/[id]` | шектеулі | — | — |
| `/jobs` | өтті | — | — |
| `/journey` | өтті | — | — |
| `/journey/certificates` | өтті | — | — |
| `/journey/checkup` | өтті | — | — |
| `/journey/debate` | өтті | — | — |
| `/journey/eq` | өтті | — | — |
| `/journey/extra_language` | өтті | — | — |
| `/journey/freelance` | өтті | — | — |
| `/journey/grad_internship_abroad` | өтті | — | — |
| `/journey/hackathons` | өтті | — | — |
| `/journey/hobby` | өтті | — | — |
| `/journey/ielts` | өтті | — | — |
| `/journey/internship` | өтті | — | — |
| `/journey/investing` | өтті | — | — |
| `/journey/journal` | өтті | — | — |
| `/journey/linkedin_portfolio` | өтті | — | — |
| `/journey/masters_abroad` | өтті | — | — |
| `/journey/meaningful` | өтті | — | — |
| `/journey/meetup` | өтті | — | — |
| `/journey/mentor` | өтті | — | — |
| `/journey/military` | өтті | — | — |
| `/journey/mobility` | өтті | — | — |
| `/journey/photos` | өтті | — | — |
| `/journey/public_speaking` | өтті | — | — |
| `/journey/recommenders` | өтті | — | — |
| `/journey/research` | өтті | — | — |
| `/journey/savings` | өтті | — | — |
| `/journey/sport` | өтті | — | — |
| `/journey/student_orgs` | өтті | — | — |
| `/journey/student_perks` | өтті | — | — |
| `/journey/summer_schools` | өтті | — | — |
| `/journey/time_soft` | өтті | — | — |
| `/journey/travel` | өтті | — | — |
| `/journey/volunteering` | өтті | — | — |
| `/journey/work_travel` | өтті | — | — |
| `/learn` | өтті | — | — |
| `/lostfound` | өтті | — | — |
| `/map` | өтті | — | — |
| `/map/near` | өтті | — | — |
| `/market` | өтті | — | — |
| `/market/[id]` | шектеулі | — | — |
| `/market/mine` | шектеулі | — | — |
| `/market/new` | шектеулі | — | — |
| `/masters` | өтті | — | — |
| `/match` | ақау | — | — |
| `/match/[id]` | — | ақау | — |
| `/materials` | өтті | — | — |
| `/mentors` | өтті | — | — |
| `/mentors/become` | шектеулі | — | — |
| `/mentors/me` | шектеулі | — | — |
| `/mine` | өтті | — | — |
| `/notes` | өтті | — | — |
| `/notifications` | өтті | — | — |
| `/opportunities` | өтті | — | — |
| `/opportunity/[id]` | өтті | — | — |
| `/organize` | шектеулі | өтті | — |
| `/organize/[id]` | шектеулі | — | — |
| `/organize/new` | шектеулі | өтті | — |
| `/p/[slug]` | шектеулі | — | — |
| `/pay` | өтті | — | — |
| `/plan/[id]` | — | өтті | — |
| `/points` | шектеулі | — | — |
| `/portfolio` | өтті | — | — |
| `/prep/g-erasmus_exchange` | өтті | — | — |
| `/prep/g-mobility` | өтті | — | — |
| `/prep/g-work_travel` | өтті | — | — |
| `/prep/gi-bolashak_ns` | өтті | — | — |
| `/prep/gi-de_opportunity_card` | өтті | — | — |
| `/prep/gi-erasmus_traineeship` | өтті | — | — |
| `/prep/gi-j1_intern` | өтті | — | — |
| `/prep/gi-j1_trainee` | өтті | — | — |
| `/prep/gi-un_internship` | өтті | — | — |
| `/prep/sch-bolashak` | өтті | — | — |
| `/prep/sch-chevening` | өтті | — | — |
| `/prep/sch-csc_china` | өтті | — | — |
| `/prep/sch-daad_epos` | өтті | — | — |
| `/prep/sch-gates_cambridge` | өтті | — | — |
| `/prep/sch-gks` | өтті | — | — |
| `/prep/sch-knight_hennessy` | өтті | — | — |
| `/prep/sch-mext` | өтті | — | — |
| `/prep/sch-stipendium_hungaricum` | өтті | — | — |
| `/prep/sch-turkiye_burslari` | өтті | — | — |
| `/print` | өтті | өтті | — |
| `/print/jobs` | шектеулі | — | — |
| `/print/staff` | шектеулі | өтті | — |
| `/privacy` | өтті | — | — |
| `/profile` | өтті | — | шектеулі |
| `/qa` | өтті | — | — |
| `/quiz` | өтті | өтті | — |
| `/quiz/[id]` | шектеулі | өтті | — |
| `/quiz/[id]/edit` | шектеулі | өтті | — |
| `/quiz/[id]/game` | шектеулі | өтті | — |
| `/quiz/[id]/host` | шектеулі | — | — |
| `/quiz/[id]/play` | шектеулі | өтті | — |
| `/quiz/guest/[code]` | шектеулі | өтті | — |
| `/quiz/homework/[id]` | шектеулі | өтті | — |
| `/quiz/hw/[code]` | шектеулі | өтті | — |
| `/quiz/join` | өтті | — | — |
| `/quiz/live` | өтті | өтті | — |
| `/quiz/live/[code]` | шектеулі | — | — |
| `/quiz/new` | шектеулі | өтті | — |
| `/quiz/s/[code]` | шектеулі | өтті | — |
| `/read/[id]` | өтті | — | — |
| `/resume` | өтті | — | — |
| `/review` | өтті | өтті | — |
| `/roadmap` | өтті | — | — |
| `/roommates` | шектеулі | — | — |
| `/saved` | өтті | — | — |
| `/search` | өтті | — | — |
| `/services` | өтті | — | — |
| `/settings` | өтті | — | — |
| `/sim` | шектеулі | өтті | — |
| `/sim/[formId]` | шектеулі | өтті | — |
| `/sim/a/[attemptId]` | шектеулі | өтті | — |
| `/sim/a/[attemptId]/result` | шектеулі | өтті | — |
| `/sim/a/[attemptId]/review` | шектеулі | өтті | — |
| `/study` | өтті | — | — |
| `/subjects` | өтті | өтті | — |
| `/suggest` | шектеулі | — | — |
| `/suggestions` | шектеулі | — | — |
| `/surveys` | шектеулі | өтті | — |
| `/timetable` | өтті | — | шектеулі |
| `/tools` | өтті | — | — |
| `/university` | шектеулі | өтті | — |
| `/useful` | өтті | — | — |
| `/v` | шектеулі | өтті | — |
| `/voice` | шектеулі | өтті | — |
| `/welcome` | өтті | — | — |
| `/wellbeing` | өтті | өтті | — |

## Күрделі әрекеттер

Сценарийлер 390 × 844 өлшемінде, RU интерфейсінде, тек синтетикалық дерекпен орындалды. Әр тест бір немесе бірнеше беттегі әрекетке дәлел береді. Кестеде сынақтың соңғы тіркелген нәтижесі берілген. [Толық журнал және тест жолдары](site-audit-2026-11-30/walk-isolated-workflows.json)

| Сценарий | Нәтиже |
|---|---|
| console: a café barista sees only their café panel, no admin sections | өтті |
| console: a moderator gets the moderation workspace only | өтті |
| console: a student without panels sees the neutral not-found screen | өтті |
| console: super admin overview, user directory filters, user detail and a block with a reason | өтті |
| feeds: a moderator filters the pending queue, selects items and bulk-publishes after a counted preview | өтті |
| year view: 12 months with marked days, a month opens in the month view; the month/year picker jumps | өтті |
| campus feed: menu entry, topic chips, post of the day, poll vote | өтті |
| groups: starosta creates a group, enters the timetable fast, changes today's room, posts an announcement; a member joins by link and sees it all | өтті |
| cafe: menu with options → cart → slot → pay at pickup → status with a big code | өтті |
| print: upload → the server prices it → pay at the counter → the job follows the operator to «Дайын» | өтті |
| fairs: companies on the fair page, booth scan, already scanned, «booths I visited» | өтті |
| card check page: valid, expired and a malformed QR | өтті |
| console: university staff approve and reject from the queue | өтті |
| quiz homework: the starosta assigns a quiz to the group; a member plays it before the deadline, it is in their assignments; the owner reads the report | өтті |
| group: a poll in a starosta announcement (vote once, then results) and the starosta confirms a member's student status | өтті |
| game powers, immediate feedback, sound preferences and final accuracy work without changing grade | өтті |
| guest capability quiz is playable without signing in | өтті |
| ready test preview keeps 475 questions, selects a range and saves only checked questions | өтті |
| part links retain share access and submit only the selected question IDs | өтті |
| catalog keyboard tabs load the selected collection and ready shortcut opens file import | өтті |
| a WhatsApp import link opens its owned preview without uploading again | өтті |
| a topic-generated draft asks to review AI answers without claiming a notes citation | өтті |
| cafe: the counter board accepts, marks ready and switches an item off | өтті |
| print: the operator board confirms or changes a price, prints and hands over | өтті |
| surveys: one question per screen, progress, submit once, then results for staff with k-anonymity | өтті |
| wellbeing: «I need help now» shows emergency numbers first; contacts empty state; mood stays on the device | өтті |
| save a search from /internships, find it in /alerts, open its results, switch alerts off, delete | өтті |
| study core: subject page from the menu, Cornell note survives reload, export, AI cards, spaced repetition | өтті |
| FSRS session: intervals under the buttons grow hard < good < easy, an answer is saved and survives a reload | өтті |

## Келесі тексеріс

Linux браузеріндегі иесіне тиесілі контексте төрт жаңа қойынды жеке ашылды. `/api/me` төрт тексерісте де белсенді қолданушыны қайтармады. Жеке профиль мазмұнын, ресми бағаны, жеке кестені және анықтаманың аккаунт ішіндегі нәтижесін production-да растау үшін белсенді сессия керек.

Production-дағы жеке баға, сертификат тапсыру, төлем, шақыру коды, қатысушылар тізімі мен хабарлама жіберу әрқайсысына тиісті тесттік дерегі бар бөлек сценарийді қажет етеді. Кестеде өндірісте немесе fixture-де жетпеген күйге `next` бағаны арқылы қажетті нақты шарт берілген. [Күйге сәйкес келесі әрекеттер](site-audit-2026-11-30/page-coverage.json)

[Құжаттар мен бағдарлама нұсқаулықтары](site-audit-2026-11-30/walk-guides.md)

[Квиз және емтихан](site-audit-2026-11-30/walk-quiz-sim.md)

[Жеке жазба мен иесінің аккаунты](site-audit-2026-11-30/walk-details-account.md)
