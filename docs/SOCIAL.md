# Әлеуметтік лента (FEATURE_SOCIAL_FEED)

Reddit + Threads үлгісіндегі лента: арна жазбалары (мүмкіндіктер ағынынан және қолмен жиналған сеидтен) мен
студент жазбалары, тақырыптар, ▲▼ / ♥ / сақтау, тармақталған пікірлер, шағым және модерация. Код:
`backend/internal/social`. Фронтенд пен бэкенд ортақ келісімі: [api/social.md](./api/social.md) (соңындағы
«Deviations» бөлімі нақты мінез-құлықты сипаттайды).

## Қосқыштар мен айнымалылар

| Айнымалы | Әдепкі | Не істейді |
| --- | --- | --- |
| `FEATURE_SOCIAL_FEED` | өшік | Өшік кезде барлық `/api/social/*` және `/api/admin/social/*` 404 қайтарады |
| `SOCIAL_FEED_PREVIEW_USERS` | бос | Үтірмен бөлінген `users.id` тізімі: тек солар көреді, қалғанына 404 |
| `SOCIAL_REACTION_VARIANT` | `ab` | `votes` не `likes` — бәріне бір нұсқа; басқасы — эксперимент |
| `SOCIAL_POSTS_PER_DAY` / `SOCIAL_COMMENTS_PER_DAY` / `SOCIAL_REPORTS_PER_DAY` | 5 / 60 / 20 | Студентке тәуліктік шек |
| `SOCIAL_IMAGES_PER_HOUR` | 20 | Сурет жүктеу шегі |
| `SOCIAL_READS_PER_MIN` | 240 | Оқу (JSON) сұраныстары: кірген студентке аккаунт бойынша, қонаққа IP бойынша |
| `SOCIAL_IMAGE_READS_PER_MIN` | 3000 | Суреттерді оқу — бөлек есептегіш (бір бет ≈ 80 сурет), кілті дәл солай |
| `SOCIAL_REPORTS_HIDE` | 3 | Неше бөлек шағымнан кейін жазба жасырылады |

Жазу сұраныстары `auth.Write` арқылы өтеді (Origin тексеруі, `RATE_WRITE_PER_MIN`). Жазба, пікір және сурет үшін
деректерді өңдеуге келісім керек. Суреттер `$UPLOAD_DIR/social` ішінде (JPEG-ке қайта кодталады, метадерек жойылады).

## Кестелер

Миграция: `backend/migrations/20261206000100_social_feed.sql`.

| Кесте | Мазмұны |
| --- | --- |
| `social_topics` | 10 тақырып (grants, internships, events, exams, ubt, materials, lifehacks, katu, qa, general) |
| `social_topic_follows` | студент ↔ тақырып |
| `social_channels` | арна авторлары; `key` = `tg:<handle>` не `src:<feed source id>` |
| `social_posts` | `kind` channel / student, `status` published / pending / removed, санауыштар, `score` (есептелетін баған), `source_key` (қайталанбау кілті) |
| `social_comments` | `parent_id`, `depth` 0–3 |
| `social_reactions` | vote (±1) / like / save; студент + нысан + түр бойынша біреу |
| `social_reports` | шағымдар; `resolved_at` — модератор шешім қабылдады |
| `social_images` | жүктелген суреттер |

- Санауыштарды (`up`, `down`, `likes`, `comments`) триггерлер жолдардың өзінен қайта есептейді, сондықтан аккаунт
  өшірілгенде де дұрыс қалады.
- Барлық кестеде RLS қосулы; лентаны сервер береді, `app_user` тек өз жолдарын оқиды («менің деректерім» экспорты).
- Аккаунт өшірілгенде жазбалар, реакциялар, шағымдар, суреттер (файлымен) жойылады; жауабы бар пікір авторсыз
  `[deleted]` болып қалады.

## Сұрыптау

- `new` — уақыт бойынша; `top` — `score` бойынша (`period`: day / week / month / all);
- `hot` — `(score + 1 + boost) / (сағат + 2)^1.6`, мерзімі 14 күн ішінде бітетін арна жазбасына `boost = 3`.
  Оқу кезінде есептеледі; бірінші бет уақытты бекітіп, курсорға салады, сондықтан беттер арасында рет ауыспайды.

## Модерация

- Мәтінді үш сүзгі тексереді: `community.HasProfanity`, WhatsApp ботының лексиконы (`wabot.Profane`) және
  `feedback.Detect` (қорқыту). Ұсталған жазба не пікір қабылданады, бірақ `pending` күйінде тұрады: авторы көреді,
  басқалар көрмейді.
- Үш бөлек студент шағымданса, нысан `pending` болады (`hold_reason = reports`).
- Кезек: `GET /api/admin/social/queue`, шешім: `POST /api/admin/social/{post|comment}/{id}/decision`
  (`publish` / `remove`) — әкімші не модератор (`admin_grants`). Әр шешім `audit_log`-қа жазылады (`social_decision`).

## A/B: ▲▼ әлде ♥

- Нұсқа детерминді: `SHA-256("siva-social-reaction-v1:" + кілт)` алғашқы 8 байты mod 2; кілт — `u:<user id>`,
  кірмеген қонаққа `d:<құрылғы id>` (`siva_sdev` cookie, сервер бірінші оқуда қояды).
- Қонақ аккаунтқа кіргенде кілт `d:<құрылғы>`-дан `u:<id>`-ге ауысады, сондықтан нұсқасы өзгеруі мүмкін (шамамен
  жартысында). Есепте мұндай құрылғы екі нұсқада да бір-бір «қолданушы» болып саналады.
- Сервер екі реакция түрін де сақтайды; интерфейс тек өз нұсқасын көрсетеді (`reaction_variant`).
- Оқиғалар бар аналитика модулі арқылы (`POST /api/events`, [ANALYTICS.md](./ANALYTICS.md)): `social_feed_view`,
  `social_post_open`, `social_react`, `social_comment`, `social_post_create`, `social_dwell` — әрқайсысында `variant`.
- Қорытынды: `GET /api/admin/social/experiment?days=30` (тек әкімші) — нұсқа бойынша құрылғылар саны, бір құрылғыға
  реакция / пікір / жазба, D1 және D7 қайта оралу, орташа қарау уақыты. Оқиғалар терезеден 7 күн бұрыннан
  оқылады: терезеге дейін 7 күннен ұзақ үнсіз болған құрылғы жаңа болып есептеледі.

## Көпір: мүмкіндіктер ағыны → арна жазбалары

`social.MirrorFeed` жарияланған `feed_items`-ті `kind = channel` жазбасына көшіреді (`source_key = feed:<id>`,
қайталанбайды), санатты тақырыпқа аударады (`social.TopicOf`), ағыннан алынып тасталған (`rejected`) элементтің
жазбасын `removed` етеді. Көшірілмейтін элемент (түпнұсқа сілтемесі лентада бар — сид; мәтіні жоқ) `social_bridge_skips`
кестесіне жазылады да, келесі өтуде қайта оқылмайды. Шақырылатын жерлері:

- `feeds.OnChange` ілгегі: модератор мақұлдағанда, әкімші жариялаудан алғанда және `feeds-collect` әр жүрген сайын;
- күнделікті `/api/cron` (`cronrun.OnDaily`) — өткізіп алғанды қуып жетеді.

Көпір тек `FEATURE_SOCIAL_FEED` қосулы процесте жұмыс істейді: `feeds-collect` контейнеріне де осы айнымалыны беру
керек (берілмесе, жазбалар келесі күнгі cron-да пайда болады). Қате ағынның өз жұмысын тоқтатпайды (savepoint, лог).

## Сеид

```bash
cd backend && DATABASE_URL=postgres://... go run ./cmd/social-seed            # data/social_seed.json
cd backend && DATABASE_URL=postgres://... go run ./cmd/social-seed -file path.json
```

Пішімі [api/social.md](./api/social.md) соңында; мысал: `backend/internal/social/testdata/social_seed.example.json`.
Қайта іске қосу қауіпсіз: жазба кілті бойынша табылып, тек мәтіні жаңарады. Docker образында бинар `/app/social-seed`.

## «Сен үшін»: жекелендірілген таб (FEATURE_SOCIAL_REC)

Толық сипаттамасы мен баптауы: [SOCIAL_REC.md](./SOCIAL_REC.md). Қысқаша:

- `GET /api/social/feed?topic=foryou` — кірген студентке сервер реттеген лента (`personalized: true`, `session_id`,
  әр жазбада `why`); қонаққа және жекелендіруді өшірген студентке — жалпы «ыстық» лента (`personalized: false`).
- Сигналдар: `POST /api/social/impressions` (экранда ≥ 1 с көрінген жазба, қарау уақыты, ашу), «Қызық емес»
  (`POST|DELETE /api/social/posts/{id}/hide`), бар реакциялар, сақтаулар, пікірлер.
- 5 минут сайын `GET /api/cron/social-rec` (`docker/systemd/studenthub-social-rec.timer`) сигналдарды жинақтайды:
  жазба мен когорта статистикасы, тақырып пен авторға жақындық (жартылай ыдырау 21 күн).
- Қосқыш: Параметрлер → Құпиялылық → «Жекелендірілген ұсыныстар» (`GET|PUT /api/social/settings`). Өшірсе, жиналған
  импрессиялар, жақындық пен лента сессиялары жойылады, жаңасы жазылмайды.
- Миграция: `backend/migrations/20261206000500_social_rec.sql`. Импрессиялар 90 күн сақталады (күнделікті cron).

| Айнымалы | Әдепкі | Не істейді |
| --- | --- | --- |
| `FEATURE_SOCIAL_REC` | өшік | Өшік кезде `topic=foryou` және жоғарыдағы жолдар 404, таб көрінбейді, ештеңе жазылмайды |
| `SOCIAL_REC_WEIGHTS` | бос | Салмақтарды JSON-мен қайта анықтау, мысалы `{"deadline":0.9,"explore_slots":1}` |
| `SOCIAL_IMPRESSIONS_PER_MIN` | 30 | Бір студенттен минутына импрессия батчы |

## Тесттер

```bash
cd backend && go test ./internal/social/... ./internal/feeds/...   # Postgres 127.0.0.1:54329
```
