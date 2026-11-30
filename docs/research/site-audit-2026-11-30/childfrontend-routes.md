# Frontend маршруттарының толық бастапқы тізілімі · 30.11.2026

Кестеде **34 App Router page.tsx**, catch-all генераторы жіберетін **177 нақты адрес** және параметрмен өзгеретін ішкі экрандар қамтылды. Әр адрес URL генераторынан есептелді. Екі адреске арнайы бет жауап береді. Сондықтан catch-all иелігінде **175 адрес**, бөлек **33 page.tsx** бар. Динамикалық беттегі еркін ID бір үлгі арқылы беріледі. Дәлел деңгейі — жергілікті бастапқы код және тест сценарийінің бар-жоғы. Браузер тобы сол 34 файл үшін 216 канондық сценарий дайындады. Жеке роль/guest/fixture нәтижесі, қай URL ашылғаны және тексерілмеген тармақтар әр жазбада көрсетіледі. [Браузер журналы](page-coverage.json)

База `43c494e9b264`. Жол тізімдері [staticSlugs](<../../../frontend/src/lib/routes.ts#L126>), [generateStaticParams](<../../../frontend/src/app/[[...slug]]/page.tsx#L16>), [PAGES](<../../../frontend/src/lib/pages.ts#L30>), [SECTIONS](<../../../frontend/src/lib/sections.ts#L15>) арқылы шығарылды. Тест бағанында Playwright spec ішіндегі тікелей `*.goto(…)` шақыруының бірінші орны берілген. Query/hash бұл бағанда топтастырылады, сондықтан мысалы `/grades` туралы белгі оның әр семестрін немесе табын тексергенді білдірмейді. Көмекші функция, click және айнымалы арқылы ашылатын маршруттар автоматты санақтан тыс. «—» — осы өлшемде сілтеме жоқ. Бұл аудит жалпы E2E suite-ін орындаған жоқ.

## Файлдық маршруттар

| App Router үлгісі | Бет декларациясы | Экран немесе бағыт | Spec ішіндегі тікелей өту |
|---|---|---|---|
| `/[[...slug]]` | [page.tsx](<../../../frontend/src/app/[[...slug]]/page.tsx#L37>) | [Screen](<../../../frontend/src/components/Screen.tsx#L100>) | Төмендегі жеке адрестер |
| `/admin/content/[...rest]` | [page.tsx](<../../../frontend/src/app/admin/content/[...rest]/page.tsx#L8>) | [AdminContent](<../../../frontend/src/components/views/admin-content.tsx#L36>) | — |
| `/certificate/[code]` | [page.tsx](<../../../frontend/src/app/certificate/[code]/page.tsx#L7>) | [CertificateView](<../../../frontend/src/components/views/ambassador.tsx#L440>) | — |
| `/deck/[id]` | [page.tsx](<../../../frontend/src/app/deck/[id]/page.tsx#L6>) | [DeckView](<../../../frontend/src/components/views/ai.tsx#L355>) | — |
| `/employer/[...rest]` | [page.tsx](<../../../frontend/src/app/employer/[...rest]/page.tsx#L9>) | [EmployerCabinet](<../../../frontend/src/components/views/employer.tsx#L25>) | [real-api/employer](<../../../frontend/e2e/real-api/employer.spec.ts#L9>) |
| `/event/[id]` | [page.tsx](<../../../frontend/src/app/event/[id]/page.tsx#L26>) | [DbEventView](<../../../frontend/src/components/views/events.tsx#L57>) | [desktop](<../../../frontend/e2e/desktop.spec.ts#L198>) · [profile](<../../../frontend/e2e/profile.spec.ts#L27>) · [real-api/events](<../../../frontend/e2e/real-api/events.spec.ts#L20>) · [specs-a](<../../../frontend/e2e/specs-a.spec.ts#L268>) |
| `/job/[id]` | [page.tsx](<../../../frontend/src/app/job/[id]/page.tsx#L37>) | [JobView](<../../../frontend/src/components/views/detail.tsx#L92>) | [real-api/employer](<../../../frontend/e2e/real-api/employer.spec.ts#L27>) · [specs-a](<../../../frontend/e2e/specs-a.spec.ts#L106>) |
| `/market/[id]` | [page.tsx](<../../../frontend/src/app/market/[id]/page.tsx#L8>) | [Market](<../../../frontend/src/components/views/market.tsx#L20>) | [real-api/market](<../../../frontend/e2e/real-api/market.spec.ts#L7>) |
| `/match/[id]` | [page.tsx](<../../../frontend/src/app/match/[id]/page.tsx#L9>) | [Match](<../../../frontend/src/components/views/ai.tsx#L432>) | — |
| `/opportunity/[id]` | [page.tsx](<../../../frontend/src/app/opportunity/[id]/page.tsx#L24>) | [OppView](<../../../frontend/src/components/views/detail.tsx#L156>) | [alerts](<../../../frontend/e2e/alerts.spec.ts#L128>) · [calendar](<../../../frontend/e2e/calendar.spec.ts#L508>) · [desktop](<../../../frontend/e2e/desktop.spec.ts#L114>) · [doccheck](<../../../frontend/e2e/doccheck.spec.ts#L25>) · [nav](<../../../frontend/e2e/nav.spec.ts#L340>) · [real-api/ambassador](<../../../frontend/e2e/real-api/ambassador.spec.ts#L26>) · [real-api/feeds](<../../../frontend/e2e/real-api/feeds.spec.ts#L57>) |
| `/organize/[id]` | [page.tsx](<../../../frontend/src/app/organize/[id]/page.tsx#L8>) | [Organize](<../../../frontend/src/components/views/events.tsx#L406>) | [clubs](<../../../frontend/e2e/clubs.spec.ts#L214>) · [real-api/events](<../../../frontend/e2e/real-api/events.spec.ts#L10>) · [security](<../../../frontend/e2e/security.spec.ts#L93>) |
| `/p/[slug]` | [page.tsx](<../../../frontend/src/app/p/[slug]/page.tsx#L59>) | [PortfolioPage](<../../../frontend/src/components/PortfolioPage.tsx#L82>) | [real-api/events](<../../../frontend/e2e/real-api/events.spec.ts#L62>) |
| `/plan/[id]` | [page.tsx](<../../../frontend/src/app/plan/[id]/page.tsx#L6>) | [PlanView](<../../../frontend/src/components/views/ai.tsx#L272>) | — |
| `/quiz/[id]/edit` | [page.tsx](<../../../frontend/src/app/quiz/[id]/edit/page.tsx#L3>) | [AccountGate](<../../../frontend/src/components/quiz/common.tsx#L36>) + [QuizEditor](<../../../frontend/src/components/quiz/editor.tsx#L24>) | [quiz-import](<../../../frontend/e2e/quiz-import.spec.ts#L124>) |
| `/quiz/[id]/game` | [page.tsx](<../../../frontend/src/app/quiz/[id]/game/page.tsx#L2>) | [QuizGame](<../../../frontend/src/components/quiz/game.tsx#L16>) | [quiz-game](<../../../frontend/e2e/quiz-game.spec.ts#L20>) · [quiz-viewport](<../../../frontend/e2e/quiz-viewport.spec.ts#L43>) |
| `/quiz/[id]/host` | [page.tsx](<../../../frontend/src/app/quiz/[id]/host/page.tsx#L3>) | [AccountGate](<../../../frontend/src/components/quiz/common.tsx#L36>) + [QuizHost](<../../../frontend/src/components/quiz/live.tsx#L76>) | — |
| `/quiz/[id]` | [page.tsx](<../../../frontend/src/app/quiz/[id]/page.tsx#L14>) | [QuizDetail](<../../../frontend/src/components/quiz/catalog.tsx#L293>) | [homework](<../../../frontend/e2e/homework.spec.ts#L125>) |
| `/quiz/[id]/play` | [page.tsx](<../../../frontend/src/app/quiz/[id]/play/page.tsx#L2>) | [QuizPlayScreen](<../../../frontend/src/components/quiz/play.tsx#L13>) | [study-ai](<../../../frontend/e2e/study-ai.spec.ts#L105>) |
| `/quiz/guest/[code]` | [page.tsx](<../../../frontend/src/app/quiz/guest/[code]/page.tsx#L3>) | [QuizGame](<../../../frontend/src/components/quiz/game.tsx#L16>) | [quiz-game](<../../../frontend/e2e/quiz-game.spec.ts#L57>) |
| `/quiz/homework/[id]` | [page.tsx](<../../../frontend/src/app/quiz/homework/[id]/page.tsx#L5>) | [HomeworkReportScreen](<../../../frontend/src/components/quiz/homework.tsx#L290>) | [homework](<../../../frontend/e2e/homework.spec.ts#L167>) |
| `/quiz/hw/[code]` | [page.tsx](<../../../frontend/src/app/quiz/hw/[code]/page.tsx#L6>) | [HomeworkScreen](<../../../frontend/src/components/quiz/homework.tsx#L119>) | [homework](<../../../frontend/e2e/homework.spec.ts#L141>) |
| `/quiz/join` | [page.tsx](<../../../frontend/src/app/quiz/join/page.tsx#L2>) | [QuizJoin](<../../../frontend/src/components/quiz/live.tsx#L25>) | — |
| `/quiz/live/[code]` | [page.tsx](<../../../frontend/src/app/quiz/live/[code]/page.tsx#L2>) | [QuizPlayer](<../../../frontend/src/components/quiz/live.tsx#L124>) | — |
| `/quiz/live` | [page.tsx](<../../../frontend/src/app/quiz/live/page.tsx#L3>) | Redirect → `/quiz/join?code=…` | — |
| `/quiz/new` | [page.tsx](<../../../frontend/src/app/quiz/new/page.tsx#L3>) | [AccountGate](<../../../frontend/src/components/quiz/common.tsx#L36>) + [QuizEditor](<../../../frontend/src/components/quiz/editor.tsx#L24>) | [quiz-import](<../../../frontend/e2e/quiz-import.spec.ts#L24>) · [study-ai](<../../../frontend/e2e/study-ai.spec.ts#L130>) |
| `/quiz` | [page.tsx](<../../../frontend/src/app/quiz/page.tsx#L2>) | [QuizCatalog](<../../../frontend/src/components/quiz/catalog.tsx#L14>) | [homework](<../../../frontend/e2e/homework.spec.ts#L139>) · [quiz-import](<../../../frontend/e2e/quiz-import.spec.ts#L90>) |
| `/quiz/s/[code]` | [page.tsx](<../../../frontend/src/app/quiz/s/[code]/page.tsx#L15>) | [QuizDetail](<../../../frontend/src/components/quiz/catalog.tsx#L293>) | [quiz-import](<../../../frontend/e2e/quiz-import.spec.ts#L64>) |
| `/read/[id]` | [page.tsx](<../../../frontend/src/app/read/[id]/page.tsx#L7>) | [Reader](<../../../frontend/src/features/reader/Reader.tsx#L51>) | [notebook](<../../../frontend/e2e/notebook.spec.ts#L75>) · [reader-shots](<../../../frontend/e2e/reader-shots.spec.ts#L28>) · [reader](<../../../frontend/e2e/reader.spec.ts#L77>) |
| `/sim/[formId]` | [page.tsx](<../../../frontend/src/app/sim/[formId]/page.tsx#L4>) | [SimIntro](<../../../frontend/src/components/sim/intro.tsx#L13>) | [exam/exam](<../../../frontend/e2e/exam/exam.spec.ts#L55>) |
| `/sim/a/[attemptId]` | [page.tsx](<../../../frontend/src/app/sim/a/[attemptId]/page.tsx#L5>) | [SimRunner](<../../../frontend/src/components/sim/runner.tsx#L43>) | [exam/exam](<../../../frontend/e2e/exam/exam.spec.ts#L228>) |
| `/sim/a/[attemptId]/result` | [page.tsx](<../../../frontend/src/app/sim/a/[attemptId]/result/page.tsx#L4>) | [SimResult](<../../../frontend/src/components/sim/results.tsx#L11>) | — |
| `/sim/a/[attemptId]/review` | [page.tsx](<../../../frontend/src/app/sim/a/[attemptId]/review/page.tsx#L4>) | [SimReview](<../../../frontend/src/components/sim/review.tsx#L14>) | — |
| `/sim` | [page.tsx](<../../../frontend/src/app/sim/page.tsx#L3>) | [SimCatalog](<../../../frontend/src/components/sim/catalog.tsx#L13>) | [exam/exam](<../../../frontend/e2e/exam/exam.spec.ts#L84>) |
| `/welcome` | [page.tsx](<../../../frontend/src/app/welcome/page.tsx#L14>) | [Landing](<../../../frontend/src/features/landing/Landing.tsx#L68>) | [welcome](<../../../frontend/e2e/welcome.spec.ts#L21>) |

## Registry және үлгісіз дерек беттері

| Адрес | Жауапты экран | Spec ішіндегі тікелей өту |
|---|---|---|
| `/` | [Home](<../../../frontend/src/components/views/home.tsx#L57>) | [calendar](<../../../frontend/e2e/calendar.spec.ts#L423>) · [clubs](<../../../frontend/e2e/clubs.spec.ts#L112>) · [desktop](<../../../frontend/e2e/desktop.spec.ts#L298>) · [empty](<../../../frontend/e2e/empty.spec.ts#L27>) · [google](<../../../frontend/e2e/google.spec.ts#L72>) · [groups](<../../../frontend/e2e/groups.spec.ts#L157>) · [i18n-en](<../../../frontend/e2e/i18n-en.spec.ts#L55>) · [icons](<../../../frontend/e2e/icons.spec.ts#L52>) · [install-offline](<../../../frontend/e2e/install-offline.spec.ts#L41>) · [katu-timetable](<../../../frontend/e2e/katu-timetable.spec.ts#L72>) · [nav](<../../../frontend/e2e/nav.spec.ts#L104>) · [notes](<../../../frontend/e2e/notes.spec.ts#L132>) · [p0-cleanup](<../../../frontend/e2e/p0-cleanup.spec.ts#L80>) · [platonus-login](<../../../frontend/e2e/platonus-login.spec.ts#L178>) · [platonus-onboarding](<../../../frontend/e2e/platonus-onboarding.spec.ts#L25>) · [profile](<../../../frontend/e2e/profile.spec.ts#L14>) · [real-api](<../../../frontend/e2e/real-api.spec.ts#L13>) · [security](<../../../frontend/e2e/security.spec.ts#L69>) · [specs-a](<../../../frontend/e2e/specs-a.spec.ts#L198>) · [study-ai](<../../../frontend/e2e/study-ai.spec.ts#L136>) · [welcome](<../../../frontend/e2e/welcome.spec.ts#L46>) |
| `/admin` | [Admin](<../../../frontend/src/components/views/admin.tsx#L340>) | [admin-console](<../../../frontend/e2e/admin-console.spec.ts#L22>) · [real-api/admin](<../../../frontend/e2e/real-api/admin.spec.ts#L24>) |
| `/admin/ambassadors` | [AdminAmbassadors](<../../../frontend/src/components/views/moderation.tsx#L274>) | — |
| `/admin/audit` | [AdminAudit](<../../../frontend/src/components/views/admin-console.tsx#L16>) | [real-api/admin](<../../../frontend/e2e/real-api/admin.spec.ts#L18>) |
| `/admin/cafe` | [AdminCafe](<../../../frontend/src/components/views/cafe-admin.tsx#L14>) | [real-api/cafe](<../../../frontend/e2e/real-api/cafe.spec.ts#L18>) |
| `/admin/clubs` | [AdminClubs](<../../../frontend/src/components/views/clubs.tsx#L495>) | — |
| `/admin/content` | [AdminContent](<../../../frontend/src/components/views/admin-content.tsx#L36>) | — |
| `/admin/docs` | [DocQueue](<../../../frontend/src/components/views/docreq.tsx#L163>) | [docreq](<../../../frontend/e2e/docreq.spec.ts#L97>) |
| `/admin/employers` | [AdminEmployers](<../../../frontend/src/components/views/employer.tsx#L599>) | — |
| `/admin/exports` | [AdminExports](<../../../frontend/src/components/views/admin-console.tsx#L136>) | — |
| `/admin/feeds` | [AdminFeeds](<../../../frontend/src/components/views/feeds.tsx#L79>) | [admin-console](<../../../frontend/e2e/admin-console.spec.ts#L165>) · [real-api/feeds](<../../../frontend/e2e/real-api/feeds.spec.ts#L38>) |
| `/admin/health` | [AdminHealth](<../../../frontend/src/components/views/admin-health.tsx#L162>) | — |
| `/admin/market` | [AdminMarket](<../../../frontend/src/components/views/moderation.tsx#L341>) | — |
| `/admin/mentors` | [AdminMentors](<../../../frontend/src/components/views/mentors.tsx#L345>) | [real-api/mentors](<../../../frontend/e2e/real-api/mentors.spec.ts#L16>) |
| `/admin/moderation` | [AdminModeration](<../../../frontend/src/components/views/admin-console.tsx#L233>) | — |
| `/admin/points` | [AdminPoints](<../../../frontend/src/components/views/points.tsx#L458>) | [real-api/points](<../../../frontend/e2e/real-api/points.spec.ts#L24>) |
| `/admin/print` | [AdminPrint](<../../../frontend/src/components/views/print-admin.tsx#L14>) | [real-api/print](<../../../frontend/e2e/real-api/print.spec.ts#L39>) |
| `/admin/queue` | [AdminQueue](<../../../frontend/src/components/views/moderation.tsx#L40>) | [desktop](<../../../frontend/e2e/desktop.spec.ts#L273>) |
| `/admin/reports` | [AdminReports](<../../../frontend/src/components/views/moderation.tsx#L236>) | — |
| `/admin/roles` | [AdminRoles](<../../../frontend/src/components/views/admin-console.tsx#L78>) | — |
| `/admin/shop` | [AdminShop](<../../../frontend/src/components/views/admin-shop.tsx#L26>) | — |
| `/admin/staff` | [AdminStaff](<../../../frontend/src/components/views/employer.tsx#L652>) | [real-api/university](<../../../frontend/e2e/real-api/university.spec.ts#L10>) |
| `/admin/timetable` | [AdminKatuTT](<../../../frontend/src/components/views/admin-katu.tsx#L18>) | — |
| `/admin/university` | [DeanDash](<../../../frontend/src/components/views/deandash.tsx#L17>) | [deandash](<../../../frontend/e2e/deandash.spec.ts#L75>) |
| `/admin/users` | [AdminUsers](<../../../frontend/src/components/views/admin-users.tsx#L22>) | [admin-console](<../../../frontend/e2e/admin-console.spec.ts#L60>) · [real-api/admin](<../../../frontend/e2e/real-api/admin.spec.ts#L14>) |
| `/admin/verify` | [VerifyQueue](<../../../frontend/src/components/views/verify.tsx#L291>) | [verify](<../../../frontend/e2e/verify.spec.ts#L121>) |
| `/admin/voice` | [AdminVoice](<../../../frontend/src/components/views/admin-console.tsx#L187>) | — |
| `/admission` | [Admission](<../../../frontend/src/components/views/profile.tsx#L429>) | — |
| `/ai` | [Ai](<../../../frontend/src/components/views/ai.tsx#L65>) | [student](<../../../frontend/e2e/student.spec.ts#L66>) |
| `/alerts` | [AlertsScreen](<../../../frontend/src/components/views/alerts.tsx#L139>) | [alerts](<../../../frontend/e2e/alerts.spec.ts#L73>) |
| `/all` | [AllServices](<../../../frontend/src/components/views/all.tsx#L18>) | [nav](<../../../frontend/e2e/nav.spec.ts#L107>) · [p0-cleanup](<../../../frontend/e2e/p0-cleanup.spec.ts#L82>) |
| `/ambassador` | [Ambassador](<../../../frontend/src/components/views/ambassador.tsx#L36>) | [real-api/ambassador](<../../../frontend/e2e/real-api/ambassador.spec.ts#L12>) |
| `/ambassador/apply` | [Ambassador](<../../../frontend/src/components/views/ambassador.tsx#L36>) | [real-api/ambassador](<../../../frontend/e2e/real-api/ambassador.spec.ts#L7>) |
| `/ambassador/mentors` | [AmbassadorMentors](<../../../frontend/src/components/views/mentors.tsx#L348>) | — |
| `/ambassador/rating` | [Ambassador](<../../../frontend/src/components/views/ambassador.tsx#L36>) | — |
| `/announcements` | [Announcements](<../../../frontend/src/components/views/jobs-b2b.tsx#L389>) | [real-api/university](<../../../frontend/e2e/real-api/university.spec.ts#L48>) |
| `/applications` | [ApplicationsScreen](<../../../frontend/src/components/views/applications.tsx#L36>) | [doccheck](<../../../frontend/e2e/doccheck.spec.ts#L48>) · [specs-a](<../../../frontend/e2e/specs-a.spec.ts#L114>) |
| `/booth` | [BoothScreen](<../../../frontend/src/components/views/fairs.tsx#L158>) | [specs-a](<../../../frontend/e2e/specs-a.spec.ts#L274>) |
| `/cafe` | [CafeScreen](<../../../frontend/src/components/views/cafe.tsx#L28>) | [cafe](<../../../frontend/e2e/cafe.spec.ts#L50>) · [desktop](<../../../frontend/e2e/desktop.spec.ts#L143>) · [p0-cleanup](<../../../frontend/e2e/p0-cleanup.spec.ts#L44>) · [real-api/cafe](<../../../frontend/e2e/real-api/cafe.spec.ts#L34>) |
| `/cafe/orders` | [CafeScreen](<../../../frontend/src/components/views/cafe.tsx#L28>) | [cafe](<../../../frontend/e2e/cafe.spec.ts#L133>) |
| `/cafe/staff` | [CafeScreen](<../../../frontend/src/components/views/cafe.tsx#L28>) | [cafe](<../../../frontend/e2e/cafe.spec.ts#L175>) · [real-api/cafe](<../../../frontend/e2e/real-api/cafe.spec.ts#L49>) |
| `/calendar` | [CalendarView](<../../../frontend/src/components/views/calendar.tsx#L669>) | [assignments](<../../../frontend/e2e/assignments.spec.ts#L33>) · [calendar](<../../../frontend/e2e/calendar.spec.ts#L135>) · [desktop](<../../../frontend/e2e/desktop.spec.ts#L103>) · [empty](<../../../frontend/e2e/empty.spec.ts#L62>) · [exam-week](<../../../frontend/e2e/exam-week.spec.ts#L109>) · [groups](<../../../frontend/e2e/groups.spec.ts#L161>) · [homework](<../../../frontend/e2e/homework.spec.ts#L161>) · [p0-cleanup](<../../../frontend/e2e/p0-cleanup.spec.ts#L137>) · [specs-a](<../../../frontend/e2e/specs-a.spec.ts#L134>) |
| `/campus` | [CampusScreen](<../../../frontend/src/components/views/campus-feed.tsx#L25>) | [campus](<../../../frontend/e2e/campus.spec.ts#L90>) |
| `/campus-life` | [HubScreen](<../../../frontend/src/components/views/hub.tsx#L47>) | — |
| `/cards` | [Cards](<../../../frontend/src/components/views/ai.tsx#L311>) | [empty](<../../../frontend/e2e/empty.spec.ts#L90>) |
| `/certificates` | [CertificatesScreen](<../../../frontend/src/components/views/platonus-data.tsx#L257>) | [platonus-chatcard](<../../../frontend/e2e/platonus-chatcard.spec.ts#L76>) · [platonus-data](<../../../frontend/e2e/platonus-data.spec.ts#L140>) |
| `/chat` | [Chat](<../../../frontend/src/components/views/ai.tsx#L117>) | [platonus-chatcard](<../../../frontend/e2e/platonus-chatcard.spec.ts#L37>) |
| `/checkin` | [Checkin](<../../../frontend/src/components/views/events.tsx#L272>) | [real-api/events](<../../../frontend/e2e/real-api/events.spec.ts#L45>) |
| `/club` | [ClubScreen](<../../../frontend/src/components/views/clubs.tsx#L135>) | [clubs](<../../../frontend/e2e/clubs.spec.ts#L162>) |
| `/clubs` | [ClubsScreen](<../../../frontend/src/components/views/clubs.tsx#L44>) | [clubs](<../../../frontend/e2e/clubs.spec.ts#L202>) · [desktop](<../../../frontend/e2e/desktop.spec.ts#L216>) |
| `/courses` | [SectionScreen](<../../../frontend/src/components/views/search.tsx#L602>) | — |
| `/discounts` | [SectionScreen](<../../../frontend/src/components/views/search.tsx#L602>) | [exam-week](<../../../frontend/e2e/exam-week.spec.ts#L137>) · [offline](<../../../frontend/e2e/offline.spec.ts#L7>) · [p0-cleanup](<../../../frontend/e2e/p0-cleanup.spec.ts#L106>) · [sections](<../../../frontend/e2e/sections.spec.ts#L177>) · [student](<../../../frontend/e2e/student.spec.ts#L100>) |
| `/doc/academic` | [DocView](<../../../frontend/src/components/views/profile.tsx#L410>) | — |
| `/doc/medical` | [DocView](<../../../frontend/src/components/views/profile.tsx#L410>) | — |
| `/doc/mobility` | [DocView](<../../../frontend/src/components/views/profile.tsx#L410>) | — |
| `/doc/status` | [DocView](<../../../frontend/src/components/views/profile.tsx#L410>) | — |
| `/doc/study` | [DocView](<../../../frontend/src/components/views/profile.tsx#L410>) | — |
| `/doc/transcript` | [DocView](<../../../frontend/src/components/views/profile.tsx#L410>) | — |
| `/docguide/exchange` | [DocGuideScreen](<../../../frontend/src/components/views/doccheck.tsx#L72>) | — |
| `/docguide/internship` | [DocGuideScreen](<../../../frontend/src/components/views/doccheck.tsx#L72>) | — |
| `/docguide/masters` | [DocGuideScreen](<../../../frontend/src/components/views/doccheck.tsx#L72>) | — |
| `/docguide/wat` | [DocGuideScreen](<../../../frontend/src/components/views/doccheck.tsx#L72>) | — |
| `/docs` | [Docs](<../../../frontend/src/components/views/profile.tsx#L397>) | [docreq](<../../../frontend/e2e/docreq.spec.ts#L36>) |
| `/edit` | [Edit](<../../../frontend/src/components/views/profile.tsx#L176>) | [desktop](<../../../frontend/e2e/desktop.spec.ts#L248>) · [profile](<../../../frontend/e2e/profile.spec.ts#L36>) |
| `/employer` | [EmployerCabinet](<../../../frontend/src/components/views/employer.tsx#L25>) | — |
| `/events` | [SectionScreen](<../../../frontend/src/components/views/search.tsx#L602>) | [calendar](<../../../frontend/e2e/calendar.spec.ts#L320>) · [sections](<../../../frontend/e2e/sections.spec.ts#L137>) |
| `/exam` | [Exam](<../../../frontend/src/components/views/ai.tsx#L238>) | — |
| `/feedback` | [FeedbackScreen](<../../../frontend/src/components/views/voice.tsx#L228>) | [voice](<../../../frontend/e2e/voice.spec.ts#L125>) |
| `/foryou` | [FeedScreen](<../../../frontend/src/components/views/feed.tsx#L131>) | [feed](<../../../frontend/e2e/feed.spec.ts#L60>) |
| `/gpa` | [Gpa](<../../../frontend/src/components/views/profile.tsx#L338>) | [empty](<../../../frontend/e2e/empty.spec.ts#L75>) · [gpa-sim](<../../../frontend/e2e/gpa-sim.spec.ts#L8>) · [nav](<../../../frontend/e2e/nav.spec.ts#L297>) · [specs-a](<../../../frontend/e2e/specs-a.spec.ts#L66>) |
| `/grad-internships` | [GradInternships](<../../../frontend/src/components/views/abroad.tsx#L436>) | [journey](<../../../frontend/e2e/journey.spec.ts#L182>) |
| `/grades` | [GradesScreen](<../../../frontend/src/components/views/grades.tsx#L106>) | [exam-week](<../../../frontend/e2e/exam-week.spec.ts#L122>) · [gradebook](<../../../frontend/e2e/gradebook.spec.ts#L49>) · [grades-shots](<../../../frontend/e2e/grades-shots.spec.ts#L102>) · [install-offline](<../../../frontend/e2e/install-offline.spec.ts#L200>) · [platonus-data](<../../../frontend/e2e/platonus-data.spec.ts#L45>) · [platonus-login](<../../../frontend/e2e/platonus-login.spec.ts#L174>) · [specs-a](<../../../frontend/e2e/specs-a.spec.ts#L21>) · [subject-reviews](<../../../frontend/e2e/subject-reviews.spec.ts#L68>) · [subject-short](<../../../frontend/e2e/subject-short.spec.ts#L34>) |
| `/grants` | [SectionScreen](<../../../frontend/src/components/views/search.tsx#L602>) | [feeds](<../../../frontend/e2e/feeds.spec.ts#L28>) · [sections](<../../../frontend/e2e/sections.spec.ts#L116>) |
| `/group` | [GroupScreen](<../../../frontend/src/components/views/group.tsx#L57>) | [exam-week](<../../../frontend/e2e/exam-week.spec.ts#L87>) · [groups](<../../../frontend/e2e/groups.spec.ts#L147>) · [homework](<../../../frontend/e2e/homework.spec.ts#L181>) |
| `/internships` | [SectionScreen](<../../../frontend/src/components/views/search.tsx#L602>) | [alerts](<../../../frontend/e2e/alerts.spec.ts#L50>) · [calendar](<../../../frontend/e2e/calendar.spec.ts#L376>) · [nav](<../../../frontend/e2e/nav.spec.ts#L179>) · [p0-cleanup](<../../../frontend/e2e/p0-cleanup.spec.ts#L76>) · [sections](<../../../frontend/e2e/sections.spec.ts#L133>) |
| `/interview` | [Interview](<../../../frontend/src/components/views/ai.tsx#L175>) | — |
| `/jobs` | [SectionScreen](<../../../frontend/src/components/views/search.tsx#L602>) | [alerts](<../../../frontend/e2e/alerts.spec.ts#L86>) · [empty](<../../../frontend/e2e/empty.spec.ts#L41>) · [p0-cleanup](<../../../frontend/e2e/p0-cleanup.spec.ts#L90>) · [profile](<../../../frontend/e2e/profile.spec.ts#L57>) · [sections](<../../../frontend/e2e/sections.spec.ts#L103>) · [welcome](<../../../frontend/e2e/welcome.spec.ts#L60>) |
| `/journey` | [Journey](<../../../frontend/src/components/views/journey.tsx#L86>) | [journey](<../../../frontend/e2e/journey.spec.ts#L52>) |
| `/journey/certificates` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/checkup` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/debate` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/eq` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/extra_language` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/freelance` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/grad_internship_abroad` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/hackathons` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/hobby` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/ielts` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/internship` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | [journey](<../../../frontend/e2e/journey.spec.ts#L36>) |
| `/journey/investing` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/journal` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/linkedin_portfolio` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/masters_abroad` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | [journey](<../../../frontend/e2e/journey.spec.ts#L205>) |
| `/journey/meaningful` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/meetup` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/mentor` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/military` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/mobility` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/photos` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/public_speaking` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/recommenders` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/research` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/savings` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/sport` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/student_orgs` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/student_perks` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/summer_schools` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/time_soft` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/travel` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/journey/volunteering` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | [journey](<../../../frontend/e2e/journey.spec.ts#L90>) |
| `/journey/work_travel` | [GuideView](<../../../frontend/src/components/views/journey-guide.tsx#L59>) | — |
| `/learn` | [LearnScreen](<../../../frontend/src/components/views/hub.tsx#L94>) | [icons](<../../../frontend/e2e/icons.spec.ts#L67>) |
| `/lostfound` | [LostFoundScreen](<../../../frontend/src/components/views/lostfound.tsx#L22>) | [community](<../../../frontend/e2e/community.spec.ts#L95>) |
| `/map` | [MapView](<../../../frontend/src/components/views/map.tsx#L200>) | [campus-map](<../../../frontend/e2e/campus-map.spec.ts#L40>) · [map](<../../../frontend/e2e/map.spec.ts#L6>) · [security](<../../../frontend/e2e/security.spec.ts#L6>) |
| `/map/near` | [MapView](<../../../frontend/src/components/views/map.tsx#L200>) | [map](<../../../frontend/e2e/map.spec.ts#L49>) |
| `/market` | [Market](<../../../frontend/src/components/views/market.tsx#L20>) | — |
| `/masters` | [Masters](<../../../frontend/src/components/views/abroad.tsx#L383>) | [doccheck](<../../../frontend/e2e/doccheck.spec.ts#L84>) · [journey](<../../../frontend/e2e/journey.spec.ts#L136>) |
| `/match` | [Match](<../../../frontend/src/components/views/ai.tsx#L432>) | — |
| `/materials` | [NotesScreen](<../../../frontend/src/components/views/notes.tsx#L29>) | — |
| `/mentors` | [Mentors](<../../../frontend/src/components/views/mentors.tsx#L19>) | [real-api/mentors](<../../../frontend/e2e/real-api/mentors.spec.ts#L7>) |
| `/mentors/become` | [Mentors](<../../../frontend/src/components/views/mentors.tsx#L19>) | [real-api/mentors](<../../../frontend/e2e/real-api/mentors.spec.ts#L11>) |
| `/mentors/me` | [Mentors](<../../../frontend/src/components/views/mentors.tsx#L19>) | [real-api/mentors](<../../../frontend/e2e/real-api/mentors.spec.ts#L21>) |
| `/mine` | [Mine](<../../../frontend/src/components/views/opps.tsx#L90>) | [real-api/employer](<../../../frontend/e2e/real-api/employer.spec.ts#L43>) |
| `/notes` | [NotesScreen](<../../../frontend/src/components/views/notes.tsx#L29>) | [exam-week](<../../../frontend/e2e/exam-week.spec.ts#L181>) · [notes](<../../../frontend/e2e/notes.spec.ts#L142>) · [study-ai](<../../../frontend/e2e/study-ai.spec.ts#L60>) |
| `/notifications` | [Notifications](<../../../frontend/src/components/views/home.tsx#L136>) | [calendar](<../../../frontend/e2e/calendar.spec.ts#L311>) · [clubs](<../../../frontend/e2e/clubs.spec.ts#L160>) · [groups](<../../../frontend/e2e/groups.spec.ts#L163>) · [real-api/employer](<../../../frontend/e2e/real-api/employer.spec.ts#L45>) |
| `/opportunities` | [HubScreen](<../../../frontend/src/components/views/hub.tsx#L47>) | [sections](<../../../frontend/e2e/sections.spec.ts#L218>) |
| `/organize` | [Organize](<../../../frontend/src/components/views/events.tsx#L406>) | — |
| `/pay` | [Pay](<../../../frontend/src/components/views/profile.tsx#L448>) | [empty](<../../../frontend/e2e/empty.spec.ts#L78>) |
| `/points` | [Points](<../../../frontend/src/components/views/points.tsx#L114>) | [nav](<../../../frontend/e2e/nav.spec.ts#L342>) · [points](<../../../frontend/e2e/points.spec.ts#L68>) · [real-api/points](<../../../frontend/e2e/real-api/points.spec.ts#L17>) · [specs-a](<../../../frontend/e2e/specs-a.spec.ts#L203>) |
| `/portfolio` | [Portfolio](<../../../frontend/src/components/views/profile.tsx#L482>) | [certs](<../../../frontend/e2e/certs.spec.ts#L126>) · [real-api/events](<../../../frontend/e2e/real-api/events.spec.ts#L55>) |
| `/prep/g-erasmus_exchange` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | — |
| `/prep/g-mobility` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | — |
| `/prep/g-work_travel` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | — |
| `/prep/gi-bolashak_ns` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | — |
| `/prep/gi-de_opportunity_card` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | — |
| `/prep/gi-erasmus_traineeship` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | — |
| `/prep/gi-j1_intern` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | — |
| `/prep/gi-j1_trainee` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | — |
| `/prep/gi-un_internship` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | — |
| `/prep/sch-bolashak` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | — |
| `/prep/sch-chevening` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | [doccheck](<../../../frontend/e2e/doccheck.spec.ts#L109>) |
| `/prep/sch-csc_china` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | — |
| `/prep/sch-daad_epos` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | — |
| `/prep/sch-gates_cambridge` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | — |
| `/prep/sch-gks` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | [doccheck](<../../../frontend/e2e/doccheck.spec.ts#L147>) |
| `/prep/sch-knight_hennessy` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | — |
| `/prep/sch-mext` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | — |
| `/prep/sch-stipendium_hungaricum` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | — |
| `/prep/sch-turkiye_burslari` | [PrepScreen](<../../../frontend/src/components/views/doccheck.tsx#L35>) | — |
| `/print` | [PrintScreen](<../../../frontend/src/components/views/print.tsx#L34>) | [p0-cleanup](<../../../frontend/e2e/p0-cleanup.spec.ts#L46>) · [print](<../../../frontend/e2e/print.spec.ts#L47>) · [real-api/print](<../../../frontend/e2e/real-api/print.spec.ts#L54>) |
| `/print/jobs` | [PrintScreen](<../../../frontend/src/components/views/print.tsx#L34>) | [print](<../../../frontend/e2e/print.spec.ts#L184>) |
| `/print/staff` | [PrintScreen](<../../../frontend/src/components/views/print.tsx#L34>) | [print](<../../../frontend/e2e/print.spec.ts#L226>) · [real-api/print](<../../../frontend/e2e/real-api/print.spec.ts#L75>) |
| `/privacy` | [Privacy](<../../../frontend/src/components/views/privacy.tsx#L91>) | — |
| `/profile` | [Profile](<../../../frontend/src/components/views/profile.tsx#L279>) | [empty](<../../../frontend/e2e/empty.spec.ts#L72>) · [google](<../../../frontend/e2e/google.spec.ts#L47>) · [icons](<../../../frontend/e2e/icons.spec.ts#L74>) · [platonus-onboarding](<../../../frontend/e2e/platonus-onboarding.spec.ts#L32>) · [verify](<../../../frontend/e2e/verify.spec.ts#L37>) |
| `/qa` | [QAScreen](<../../../frontend/src/components/views/qa.tsx#L22>) | [community](<../../../frontend/e2e/community.spec.ts#L128>) |
| `/quiz` | [QuizCatalog](<../../../frontend/src/components/quiz/catalog.tsx#L14>) | [homework](<../../../frontend/e2e/homework.spec.ts#L139>) · [quiz-import](<../../../frontend/e2e/quiz-import.spec.ts#L90>) |
| `/resume` | [Resume](<../../../frontend/src/components/views/ai.tsx#L150>) | — |
| `/review` | [ReviewScreen](<../../../frontend/src/components/views/review.tsx#L15>) | [review-fsrs](<../../../frontend/e2e/review-fsrs.spec.ts#L51>) |
| `/roadmap` | [Roadmap](<../../../frontend/src/components/views/roadmap.tsx#L175>) | [journey](<../../../frontend/e2e/journey.spec.ts#L82>) · [student](<../../../frontend/e2e/student.spec.ts#L55>) |
| `/roommates` | [RoommatesScreen](<../../../frontend/src/components/views/roommates.tsx#L21>) | [community](<../../../frontend/e2e/community.spec.ts#L195>) |
| `/saved` | [Saved](<../../../frontend/src/components/views/home.tsx#L197>) | [exam-week](<../../../frontend/e2e/exam-week.spec.ts#L168>) |
| `/search` | [Search](<../../../frontend/src/components/views/search.tsx#L461>) | [empty](<../../../frontend/e2e/empty.spec.ts#L37>) · [feeds](<../../../frontend/e2e/feeds.spec.ts#L24>) · [i18n-en](<../../../frontend/e2e/i18n-en.spec.ts#L77>) · [nav](<../../../frontend/e2e/nav.spec.ts#L230>) · [real-api/feeds](<../../../frontend/e2e/real-api/feeds.spec.ts#L50>) · [sections](<../../../frontend/e2e/sections.spec.ts#L60>) · [student](<../../../frontend/e2e/student.spec.ts#L12>) |
| `/services` | [Services](<../../../frontend/src/components/views/home.tsx#L181>) | — |
| `/settings` | [Settings](<../../../frontend/src/components/views/profile.tsx#L511>) | [desktop](<../../../frontend/e2e/desktop.spec.ts#L239>) · [google](<../../../frontend/e2e/google.spec.ts#L99>) · [i18n-en](<../../../frontend/e2e/i18n-en.spec.ts#L82>) · [install-offline](<../../../frontend/e2e/install-offline.spec.ts#L226>) · [push](<../../../frontend/e2e/push.spec.ts#L65>) · [security](<../../../frontend/e2e/security.spec.ts#L64>) · [student](<../../../frontend/e2e/student.spec.ts#L72>) |
| `/sim` | [SimCatalog](<../../../frontend/src/components/sim/catalog.tsx#L13>) | [exam/exam](<../../../frontend/e2e/exam/exam.spec.ts#L84>) |
| `/study` | [Study](<../../../frontend/src/components/views/ai.tsx#L392>) | — |
| `/subjects` | [SubjectsScreen](<../../../frontend/src/components/views/subjects.tsx#L57>) | [assignments](<../../../frontend/e2e/assignments.spec.ts#L64>) · [empty](<../../../frontend/e2e/empty.spec.ts#L87>) · [notes](<../../../frontend/e2e/notes.spec.ts#L32>) |
| `/suggest` | [SuggestPage](<../../../frontend/src/components/views/suggest.tsx#L145>) | — |
| `/suggestions` | [MySuggestionsPage](<../../../frontend/src/components/views/suggest.tsx#L200>) | — |
| `/surveys` | [SurveysScreen](<../../../frontend/src/components/views/voice.tsx#L31>) | [voice](<../../../frontend/e2e/voice.spec.ts#L47>) |
| `/timetable` | [TimetableScreen](<../../../frontend/src/components/views/timetable.tsx#L19>) | [empty](<../../../frontend/e2e/empty.spec.ts#L175>) · [exam-week](<../../../frontend/e2e/exam-week.spec.ts#L71>) · [groups](<../../../frontend/e2e/groups.spec.ts#L100>) · [install-offline](<../../../frontend/e2e/install-offline.spec.ts#L212>) · [katu-timetable](<../../../frontend/e2e/katu-timetable.spec.ts#L79>) |
| `/tools` | [NotesScreen](<../../../frontend/src/components/views/notes.tsx#L29>) | [notebook](<../../../frontend/e2e/notebook.spec.ts#L138>) · [reader](<../../../frontend/e2e/reader.spec.ts#L266>) |
| `/university` | [UniversityCabinet](<../../../frontend/src/components/views/university.tsx#L17>) | [real-api/university](<../../../frontend/e2e/real-api/university.spec.ts#L25>) |
| `/useful` | [Useful](<../../../frontend/src/components/views/useful.tsx#L89>) | [reader](<../../../frontend/e2e/reader.spec.ts#L111>) |
| `/v` | [CardCheckScreen](<../../../frontend/src/components/views/verify.tsx#L250>) | [verify](<../../../frontend/e2e/verify.spec.ts#L81>) |
| `/voice` | [VoiceStaff](<../../../frontend/src/components/views/voice.tsx#L599>) | [voice](<../../../frontend/e2e/voice.spec.ts#L92>) |
| `/wellbeing` | [WellbeingScreen](<../../../frontend/src/components/views/voice.tsx#L489>) | [voice](<../../../frontend/e2e/voice.spec.ts#L166>) |

## Құрамдас беттер және бөлім табтары

Алғашқы таб негізгі жолмен ашылады. Қосымша табтарда `?t=` жазылады. Ескі дербес адрестер жоғарыдағы тізілімде қалады. Жалауша, аккаунт немесе дерек құрамы көрінетін табтарды шектейді.

| Бет | Tab және экран | Қосымша шарты |
|---|---|---|
| `/tools` | `notes` → [NotesScreen](<../../../frontend/src/components/views/notes.tsx#L29>) | — |
| `/tools` | `cards` → [Cards](<../../../frontend/src/components/views/ai.tsx#L311>) | — |
| `/tools` | `review` → [ReviewScreen](<../../../frontend/src/components/views/review.tsx#L15>) | — |
| `/tools` | `files` → [FilesTab](<../../../frontend/src/components/views/tabbed.tsx#L39>) | studyai, quiz |
| `/tools` | `exam` → [Exam](<../../../frontend/src/components/views/ai.tsx#L238>) | — |
| `/tools` | `books` → [MyBooks](<../../../frontend/src/components/views/useful-files.tsx#L59>) | reader |
| `/journey` | `journey` → [Journey](<../../../frontend/src/components/views/journey.tsx#L86>) | — |
| `/journey` | `roadmap` → [Roadmap](<../../../frontend/src/components/views/roadmap.tsx#L175>) | — |
| `/certificates` | `certificates` → [CertificatesScreen](<../../../frontend/src/components/views/platonus-data.tsx#L257>) | — |
| `/certificates` | `docs` → [Docs](<../../../frontend/src/components/views/profile.tsx#L397>) | — |
| `/grades` | `grades` → [GradesScreen](<../../../frontend/src/components/views/grades.tsx#L106>) | — |
| `/grades` | `gpa` → [Gpa](<../../../frontend/src/components/views/profile.tsx#L338>) | — |
| `/grades` | `platonus` → [PlatonusScreen](<../../../frontend/src/components/views/platonus-data.tsx#L47>) | account, Platonus connect |
| `/applications` | `applications` → [ApplicationsScreen](<../../../frontend/src/components/views/applications.tsx#L36>) | — |
| `/applications` | `alerts` → [AlertsScreen](<../../../frontend/src/components/views/alerts.tsx#L139>) | alerts |
| `/feedback` | `feedback` → [FeedbackScreen](<../../../frontend/src/components/views/voice.tsx#L228>) | feedback |
| `/feedback` | `surveys` → [SurveysScreen](<../../../frontend/src/components/views/voice.tsx#L31>) | surveys |
| `/portfolio` | `portfolio` → [Portfolio](<../../../frontend/src/components/views/profile.tsx#L482>) | — |
| `/portfolio` | `points` → [Points](<../../../frontend/src/components/views/points.tsx#L114>) | points |
| `/settings` | `settings` → [Settings](<../../../frontend/src/components/views/profile.tsx#L511>) | — |
| `/settings` | `privacy` → [Privacy](<../../../frontend/src/components/views/privacy.tsx#L91>) | — |
| `/settings` | `mine` → [Mine](<../../../frontend/src/components/views/opps.tsx#L90>) | — |
| `/edit` | `edit` → [Edit](<../../../frontend/src/components/views/profile.tsx#L176>) | — |
| `/edit` | `verify` → [VerifySection](<../../../frontend/src/components/views/verify.tsx#L31>) | verify, account |
| `/jobs` | `parttime`, `youth`, `fulltime` | [visibleTabs](<../../../frontend/src/lib/sections.ts#L91>) |
| `/internships` | `company`, `practice`, `research`, `camps`, `wat` | [visibleTabs](<../../../frontend/src/lib/sections.ts#L91>) |
| `/grants` | `grants`, `mobility`, `exchange` | [visibleTabs](<../../../frontend/src/lib/sections.ts#L91>) |
| `/events` | `all`, `contests`, `hackathons`, `clubs`, `conf` | [visibleTabs](<../../../frontend/src/lib/sections.ts#L91>) |
| `/courses` | дербес таб жоқ | [visibleTabs](<../../../frontend/src/lib/sections.ts#L91>) |
| `/discounts` | `deals`, `free` | [visibleTabs](<../../../frontend/src/lib/sections.ts#L91>) |

## Динамикалық ішкі экрандардың мағынасы

URL ішіндегі идентификаторлар әдейі символмен берілді. Нақты шақыру кодтары немесе жеке жазбалар қажет емес.

| Кіреберіс | Ішкі тармақтар | Source |
|---|---|---|
| `/subjects?id=…` | Пән картасы | [subjects.tsx](<../../../frontend/src/components/views/subjects.tsx#L57>) |
| `/notes?id=… · /notes?files=1` | Конспект редакторы, файлмен оқу sheet | [notes.tsx](<../../../frontend/src/components/views/notes.tsx#L29>) |
| `/review?id=…` | Қайталау сессиясы, пән/жинақ бойынша | [review.tsx](<../../../frontend/src/components/views/review.tsx#L15>) |
| `/surveys?id=…` | Сауалнама немесе каталог | [voice.tsx](<../../../frontend/src/components/views/voice.tsx#L31>) |
| `/lostfound?id=…` | new, new:found, new:lost, mine, жазба ID | [lostfound.tsx](<../../../frontend/src/components/views/lostfound.tsx#L22>) |
| `/qa?id=…` | new, new:<subject>, s:<subject>, сұрақ ID | [community.ts](<../../../frontend/src/lib/community.ts#L123>) |
| `/campus?id=…` | t:<topic>, пост ID | [campusfeed.ts](<../../../frontend/src/lib/campusfeed.ts#L57>) |
| `/roommates?id=…` | new, requests, хабарландыру ID | [roommates.tsx](<../../../frontend/src/components/views/roommates.tsx#L21>) |
| `/club?id=…` | Клуб картасы | [clubs.tsx](<../../../frontend/src/components/views/clubs.tsx#L135>) |
| `/grades?id=…` | Пәннің бағалау парағы | [grades.tsx](<../../../frontend/src/components/views/grades.tsx#L106>) |
| `/group?id=…` | Топ, кесте және тапсырмалар | [group.tsx](<../../../frontend/src/components/views/group.tsx#L57>) |
| `/alerts?id=…` | Сақталған іздеу/хабарламалар | [alerts.tsx](<../../../frontend/src/components/views/alerts.tsx#L146>) |
| `/cafe?id=… · /cafe/orders?id=…` | Мәзір, тапсырыс немесе тарих | [cafe.tsx](<../../../frontend/src/components/views/cafe.tsx#L28>) |
| `/print?id=… · /print/jobs?id=…` | Баспа орны, тапсырма немесе тарих | [print.tsx](<../../../frontend/src/components/views/print.tsx#L34>) |
| `/market/[id]` | new, mine, сандық хабарландыру ID | [market.tsx](<../../../frontend/src/components/views/market.tsx#L20>) |
| `/organize/[id]` | new, сандық іс-шара ID, басқа мәнге neutral fallback | [events.tsx](<../../../frontend/src/components/views/events.tsx#L406>) |
| `/employer/[...rest]` | apply, join/<code>, jobs/new, jobs/<id>, jobs/<id>/edit | [employer.tsx](<../../../frontend/src/components/views/employer.tsx#L29>) |
| `/admin/content/[...rest]` | new, adm-<id>, ?kind=opportunities/jobs/discounts | [admin-content.tsx](<../../../frontend/src/components/views/admin-content.tsx#L36>) |
| `/quiz?tab=…` | discover, mine, history, homework | [catalog.tsx](<../../../frontend/src/components/quiz/catalog.tsx#L14>) |
| `/quiz/new` | Қолмен жасау, notes/ready/import режимдері және кіру шарты | [page.tsx](<../../../frontend/src/app/quiz/new/page.tsx#L3>) |
| `/quiz/[id]/play · /quiz/[id]/game` | share, attempt (тек play), дербес жаттығу мен ойын | [page.tsx](<../../../frontend/src/app/quiz/[id]/play/page.tsx#L2>) |
| `/quiz/join · /quiz/live · /quiz/live/[code]` | Код енгізу, ескі join URL, ойыншы | [page.tsx](<../../../frontend/src/app/quiz/live/page.tsx#L3>) |
| `/p/[slug]?lang=…` | Қоғамдық портфолио, kk/ru серверлік тіл таңдауы | [page.tsx](<../../../frontend/src/app/p/[slug]/page.tsx#L35>) |
| `/read/[id]#page=…` | Кітап беті және сақталған орын | [Reader.tsx](<../../../frontend/src/features/reader/Reader.tsx#L51>) |

## Қосымша шекаралар

Root layout және app shell [app/layout.tsx](<../../../frontend/src/app/layout.tsx#L45>) · [AppRoot](<../../../frontend/src/components/AppRoot.tsx#L16>). Quiz және simulator өз layout-тарын қолданады. [quiz/layout.tsx](<../../../frontend/src/app/quiz/layout.tsx#L1>) · [sim/layout.tsx](<../../../frontend/src/app/sim/layout.tsx#L1>). Catch-all loader және негізгі 404 бөлек. [loading.tsx](<../../../frontend/src/app/[[...slug]]/loading.tsx#L1>) · [not-found.tsx](<../../../frontend/src/app/not-found.tsx#L5>). Service worker офлайн HTML fallback ұсынады. [sw.js](<../../../frontend/public/sw.js#L1>) · [offline.html](<../../../frontend/public/offline.html#L1>).

Сілтемедегі query, тіл, feature flag, экран өлшемі, staff рөлі, қате жауабы, жекелеген sheet және барлық контент жазбаларының декарттық көбейтіндісі есепке кірмейді. Бір URL бірнеше UI күйін береді; осындай күйлерге арналған тәуекелдер негізгі есепте және мамандардың қосымшаларында берілді.
