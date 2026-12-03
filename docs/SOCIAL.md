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

Миграциялар: `backend/migrations/20261206000100_social_feed.sql`, сауалнамалар —
`backend/migrations/20261206000400_social_polls.sql`.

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
| `social_polls` | жазбаның сауалнамасы (біреу): `closes_at`, `total` |
| `social_poll_options` | 2–4 нұсқа, `position`, `votes` |
| `social_poll_votes` | студент + сауалнама бойынша бір дауыс (өзгертілмейді) |

- Санауыштарды (`up`, `down`, `likes`, `comments`, сауалнаманың `votes` / `total`) триггерлер жолдардың өзінен қайта есептейді, сондықтан аккаунт
  өшірілгенде де дұрыс қалады.
- Барлық кестеде RLS қосулы; лентаны сервер береді, `app_user` тек өз жолдарын оқиды («менің деректерім» экспорты).
- Аккаунт өшірілгенде жазбалар, реакциялар, шағымдар, суреттер (файлымен) жойылады; жауабы бар пікір авторсыз
  `[deleted]` болып қалады.

## Сұрыптау

- `new` — уақыт бойынша; `top` — `score` бойынша (`period`: day / week / month / all);
- `hot` — `(score + 1 + boost + 0.5 × min(сауалнама дауыстары, 20)) / (сағат + 2)^1.6`, мерзімі 14 күн ішінде бітетін
  арна жазбасына `boost = 3`. Сауалнама дауысы тек `hot`-қа әсер етеді (`score` пен `top`-қа емес).
  Оқу кезінде есептеледі; бірінші бет уақытты бекітіп, курсорға салады, сондықтан беттер арасында рет ауыспайды.

## Сауалнамалар

Студент жазбасына бір сауалнама қоса алады (Threads үлгісі): 2–4 нұсқа (әрқайсысы 1–80 таңба), бір таңдау, ұзақтығы
1 / 3 / 7 күн (әдепкі 3). Нұсқалар жазба мәтінімен бірге сол сүзгілерден өтеді: ұсталса, бүкіл жазба `pending`.
Кірген студент бір рет дауыс береді, дауыс түпкілікті (`POST /api/social/posts/{id}/poll`). Нәтижені (пайыз жолақтары
мен жалпы сан) дауыс бергендер, авторы әрдайым және аяқталған соң бәрі көреді; қонақ нұсқаларды және «Дауыс беру үшін
кіріңіз» батырмасын көреді. Код: `backend/internal/social/polls.go`, фронтенд `PollBlock` (`social.tsx`).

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
  `social_post_open`, `social_react`, `social_comment`, `social_post_create`, `social_dwell`, `social_poll_vote` —
  әрқайсысында `variant`.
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

## Тесттер

```bash
cd backend && go test ./internal/social/... ./internal/feeds/...   # Postgres 127.0.0.1:54329
```
