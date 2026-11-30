# Резервтік көшірме және қалпына келтіру (11-029)

SIVA дерекқоры `92.38.49.236` VPS-індегі `studenthub-postgres` контейнерінде. Compose
`/opt/studenthub/docker` ішінде, PostgreSQL 16 деректері сыртқы `studenthub-pg` томында,
база мен иесі `studenthub`.

## Көшірмелерді табу

Root cron `/root/backup-studenthub.sh` скриптін күнде **03:40 VPS уақытымен (UTC+05:00)**
іске қосады. `/opt/studenthub/backups/` ішінде күн бойынша екі файл жасалады.

| Файл | Мазмұны |
| --- | --- |
| `studenthub-YYYY-MM-DD.dump` | PostgreSQL custom format. Схема, дерек, RLS, grants және `schema_migrations`. |
| `uploads-YYYY-MM-DD.tgz` | `/opt/studenthub/uploads` ағашы. DB жазбалары мен файлдар бір күннің жұбы ретінде алынады. |

Cron күнделікті файлдарды `-mtime +14` шартымен тазалайды. Қолмен алынған бөлек
дамптың мерзімін оператор белгілейді. Қалпына келтіру нүктесін файлдың жасалған
уақытына және соңғы сәтті тексеруге қарап есепте.

```bash
ssh root@92.38.49.236
cd /opt/studenthub/backups
ls -lt studenthub-*.dump uploads-*.tgz | head -6

# Қажетті күнді таңда.
BACKUP_DATE=YYYY-MM-DD
DUMP="/opt/studenthub/backups/studenthub-${BACKUP_DATE}.dump"
UPLOADS="/opt/studenthub/backups/uploads-${BACKUP_DATE}.tgz"
test -s "$DUMP" && test -s "$UPLOADS"
docker exec -i studenthub-postgres pg_restore --list < "$DUMP" > /dev/null
tar -tzf "$UPLOADS" > /dev/null
```

`pg_restore --list` архив каталогын оқиды. Деректерді тексеру үшін төмендегі қалпына
келтіруді орында. Өзгеріс алдында custom форматтағы жеке дамп алуға болады.

```bash
umask 077
MANUAL_DUMP="/opt/studenthub/backups/before-change-$(date -u +%Y%m%dT%H%M%SZ).dump"
docker exec studenthub-postgres pg_dump -U studenthub -Fc studenthub > "$MANUAL_DUMP"
docker exec -i studenthub-postgres pg_restore --list < "$MANUAL_DUMP" > /dev/null
sha256sum "$MANUAL_DUMP"
```

Backup каталогының режимі **0700**, файлдардың режимі **0600**, иесі `root:root`.
VPS-ке орнатылған [cron скрипті](../../docker/backup-studenthub.sh) осы режимдермен
жаңа файл жасайды және дайын архивті уақытша каталогтан орнында ауыстырады.
Скриптті жаңартқанда VPS-тегі `/root/backup-studenthub.sh` файлының иесін,
**0700** режимін және SHA-256 сомасын тексер. Келесі cron орындалуынан кейін
жаңа файлдардың өлшемдерін, архив каталогтарын және рұқсаттарын қайта тексер.

## Таза базаға қалпына келтіру

Оқшауланған PostgreSQL 16 контейнерін немесе бар контейнердегі бөлек бос базаны
пайдалан. Төмендегі мысалда контейнер атауы `studenthub-postgres`, бос базаның атауы
`studenthub_restore`. Жергілікті сынақта өзіңнің уақытша контейнеріңнің атауын қой.
Таза кластерде бір рет `app_user` рөлін жаса және оның мүшелігін `studenthub` иесіне бер.
Бар кластерде осы рөл мен мүшеліктің барын тексер.

```bash
PG_CONTAINER=studenthub-postgres
RESTORE_DB=studenthub_restore

# Тек жаңа кластер үшін.
docker exec "$PG_CONTAINER" psql -X -U studenthub -d postgres -v ON_ERROR_STOP=1 \
  -c 'CREATE ROLE app_user NOLOGIN' -c 'GRANT app_user TO studenthub'

docker exec "$PG_CONTAINER" createdb -U studenthub -T template0 "$RESTORE_DB"
docker exec -i "$PG_CONTAINER" pg_restore --exit-on-error --single-transaction \
  -U studenthub -d "$RESTORE_DB" < "$DUMP"

docker exec "$PG_CONTAINER" psql -X -U studenthub -d "$RESTORE_DB" -v ON_ERROR_STOP=1 \
  -c 'SELECT count(*) FROM public.schema_migrations' \
  -c "SELECT count(*) FROM pg_tables WHERE schemaname = 'public'" \
  -c "SELECT count(*) FROM pg_constraint
      WHERE connamespace = 'public'::regnamespace AND NOT convalidated"
```

Дерекқордағы негізгі кестелерді агрегаттармен тексер. Архивтегі кесте атауларын жаңа
базамен салыстыр. Тексерісте RLS-ті екі синтетикалық пайдаланушымен сына. Кандидат API
image ішіндегі `/app/migrate` бинарын `DATABASE_URL` арқылы **жаңа базаға** бағыттап
орында және `schema_migrations` тізімін image ішіндегі SQL файлдарымен салыстыр.
Файл архивін бөлек уақытша каталогқа ашып, қалпына келетін дерекпен сәйкестігін тексер.

### Апат кезінде ауыстыру

- Контейнер жұмыс істесе, қалпына келтірілген базаны тексеріп болған соң, жоспарлы
  үзілісте SIVA-ның жазатын қызметтері мен timer-лерін тоқтат. Қайта іске қосу үшін
  олардың бастапқы күйін жазып ал. Жазулар мен ашық DB қосылымдарының тоқтағанын
  раста, ағымдағы базаның жеке дампын ал, содан кейін база атауларын ауыстыр
  (`studenthub` → `studenthub_old`, `studenthub_restore` → `studenthub`). Алдыңғы
  базаны rollback үшін сақта. Қызметтерді іске қосып, API денсаулығын, дерекқорға
  тәуелді әрекетті және файлдан оқуды тексер. Rollback қажет болса, қызметтерді қайта
  тоқтатып, атауларды кері ауыстыр.
- Бір кесте немесе жазба қажет болса, жеке қалпына келтірілген базадан баста.
  Тәуелді жазбаларды және RLS талаптарын тексеріп, өзгерісті транзакцияда жаса.
- Том немесе хост жоғалса, жаңа ортада Postgres пен оның сыртқы `studenthub-pg`
  томын дайында. Баптауларды құпия қоймадан алып, PostgreSQL рөлдерін құр, DB мен
  файлдарды қайтар. Содан кейін ғана [Compose қызметтерін](../deployment/vps.md)
  іске қосып, жұмысын тексер.

## Хосттан тыс көшірме және тексерілген шек

Ноутбукке DB мен upload архивінің жұбы және SIVA баптаулары бөлек шифрланып
көшірілді. Ноутбуктегі көшірмеден дерекқор қалпына келтірілді. Тәуліктік user timer
23:10 UTC-де (VPS уақытымен 04:10) іске қосылады. Қалпына келу үшін ноутбук пен
түпнұсқа құпия сөз файлы керек. [Хосттан тыс көшірме нұсқаулығы](offhost-backup.md) ·
[Көшірме мен қалпына келтіру дәлелі](../research/siva-offhost-backup-2026-12-01.md).

Кітапхана файлдарына, WhatsApp байланысқан құрылғы күйіне және Kaspi POS томына
бөлек қалпына келтіру көзі қажет. Баспа құжаттары үшін
[сақтау мерзімін](../print.md) сақта.

2026-12-01 күні 206 кестесі бар қолмен алынған өндірістік архив оқшауланған
PostgreSQL 16-ға қалпына келтірілді. Деплойдағы API image үш қосымша миграцияны
қолданып, ledger 78-ге жетті. RLS және сыртқы кілт синтетикалық жазбалармен
тексерілді. [Сынақ дәлелдері мен шегі](../research/backup-restore-2026-12-01.md).
