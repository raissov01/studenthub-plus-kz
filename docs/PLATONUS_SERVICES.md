# Platonus ЦОО services in SIVA

What SIVA lists, files and tracks from the student service centre (ЦОО) of Platonus. The list is code:
`backend/internal/platonus/live/services.go` (`Services` allowlist, `Denied` tier-3 denylist). Nothing outside the
allowlist is listed, created or downloaded; a denied id is refused with 403 even when a client asks.

## Tiers (owner decision 2026-11-25)

| Tier | What | In SIVA |
|---|---|---|
| 1 | certificates (cat. 2), transcripts (1, 81), copies from the personal file (14), contract copies (82, 56, 33, 66, 71, 57, 62, 64, 63, 36, 69, 67, 42, 70, 68), road compensation (-10), President scholarship (44), vacant grant (23) | one «Растау» |
| 2 | summer/additional semester (-1), repeat course (29, 49), IUP (2), programme transfer / comparison sheets (-3, -4, -5, -6), additional grant (51), personal data change (50) | a second confirmation (`confirmImportant`), «маңызды» tag; the AI chat never drafts them |
| 3 | withdrawal (45), обходной лист (15, 17, 19, 21), admission contract (27) | **not filed in SIVA**: an info row «Бұл өтінішті Platonus-та немесе ЦОО-да тапсырыңыз» + link |

## Online forms

| Service | Online in SIVA | Delivery | Required fields | Verified submit |
|---|---|---|---|---|
| 72–78 «Справка по месту требования» (per institute) | yes | PDF in SIVA, ~2 min (automatic) | languages, region (id + 3 names), org type 3, org name, phone/email + faculty/cafedra/profession from the wrapper `student` block | **yes**, 2026-11-25 (issued, PDF downloaded) |
| the services marked «online, бета» below | yes, «бета» | per table | per table (+ phone/email/ids from the student block, as for 72–78) | **no**: only the recon read their form (create/read/DELETE). The first real successful submit through SIVA is recorded (`platonus_service_success`) and drops «бета» for that service automatically |

Rules from the recon (2026-11-26, `cmd/platonus-recon`, run by the orchestrator with the owner's authorization; 39
drafts created and deleted, none left, 4 refused):
- `showDocumentForRegion` -> the region/organisation block is asked (as for 72–78); `displayApplicationSubmitReason`
  -> an optional reason text (`applicationSubmitReason*`; Platonus keeps its default text otherwise);
- `studentSubmissionDocuments` with a `required` scan (`documentScanCopy`) -> the service needs uploaded scans. The v6
  sources show no clear student upload endpoint, so these stay offline: «құжат көшірмелері керек: құжатпен ЦОО-ға»;
- `allowGetReadyDocOnline` + ready-document templates -> «PDF in SIVA» when ready, else «collect at ЦОО»;
- a refused draft with a filing period -> «Қазір өтінім қабылданбайды: «<Platonus text>»» (the period text is from
  the recon date; it changes when Platonus opens the period: re-run the recon then);
- no service showed military commissariat lists or relatives lists in its form (ГЦВП and 9 need scans anyway);
- the service catalog answers blank flags to a student; the wrapper of an application is the only reliable source.

### Recon table (2026-11-26)

| id | service | tier | recon draft | fields | delivery | days (termOfServiceInDays) | in SIVA |
|---|---|---|---|---|---|---|---|
| 10 | Справка о проживании в общежитии | 1 | created+deleted, deleted=True | languages, region/org, reason | PDF in SIVA | 3 | offline: scans required («құжатпен ЦОО-ға») |
| 12 | Справка о стипендии и других доходах | 1 | created+deleted, deleted=True | languages, region/org, reason | PDF in SIVA | 3 | offline: scans required («құжатпен ЦОО-ға») |
| 13 | Справка о сумме обучения за учебный год | 1 | created+deleted, deleted=True | languages, region/org, reason | PDF in SIVA | 3 | offline: scans required («құжатпен ЦОО-ға») |
| 9 | Справка в военкомат (Приложение №3) | 1 | created+deleted, deleted=True | languages, region/org, reason | PDF in SIVA | 3 | offline: scans required («құжатпен ЦОО-ға») |
| 53 | Справка ГЦВП: Приложение 2 (потеря кормильца) | 1 | created+deleted, deleted=True | languages, region/org, reason | PDF in SIVA | — | offline: scans required («құжатпен ЦОО-ға») |
| 3 | Справка ГЦВП: Приложение 2.1 (инвалидность, потеря кормильца) | 1 | created+deleted, deleted=True | languages, region/org, reason | PDF in SIVA | 3 | offline: scans required («құжатпен ЦОО-ға») |
| 55 | Справка ГЦВП: Приложение 29 (многодетная семья) | 1 | created+deleted, deleted=True | languages, region/org, reason | PDF in SIVA | — | offline: scans required («құжатпен ЦОО-ға») |
| 6 | Справка ГЦВП: Приложение 31 (соцвыплаты из Госфонда) | 1 | created+deleted, deleted=True | languages, region/org, reason | PDF in SIVA | 3 | offline: scans required («құжатпен ЦОО-ға») |
| 5 | Справка ГЦВП: Приложение 4 (пенсия за счёт бюджета) | 1 | created+deleted, deleted=True | languages, region/org, reason | PDF in SIVA | 3 | offline: scans required («құжатпен ЦОО-ға») |
| 54 | Справка ГЦВП: Приложение 4, новая (потеря кормильца) | 1 | created+deleted, deleted=True | languages, region/org, reason | PDF in SIVA | — | offline: scans required («құжатпен ЦОО-ға») |
| 7 | Справка ГЦВП: Приложение 6 (пенсия за счёт бюджета) | 1 | created+deleted, deleted=True | languages, region/org, reason | PDF in SIVA | 3 | offline: scans required («құжатпен ЦОО-ға») |
| 25 | Справка ГЦВП: без номера приложения | 1 | created+deleted, deleted=True | languages, region/org, reason | PDF in SIVA | 3 | offline: scans required («құжатпен ЦОО-ға») |
| 1 | Транскрипт | 1 | created+deleted, deleted=True | languages, region/org, reason | collect at ЦОО | 1 | online, бета |
| 81 | Транскрипт (Институт земельных ресурсов и архитектуры) | 1 | created+deleted, deleted=True | languages, region/org, reason | collect at ЦОО (automatic) | 1 | online, бета |
| 14 | Копии документов из личного дела | 1 | created+deleted, deleted=True | languages, region/org, reason | PDF in SIVA | 3 | online, бета |
| 36 | Договор: грант | 1 | created+deleted, deleted=True | languages | PDF in SIVA | — | online, бета |
| 69 | Договор: грант, докторантура | 1 | created+deleted, deleted=True | languages | PDF in SIVA | — | online, бета |
| 67 | Договор: грант, магистратура | 1 | created+deleted, deleted=True | languages | PDF in SIVA | — | online, бета |
| 42 | Договор: платное | 1 | created+deleted, deleted=True | languages | PDF in SIVA | — | online, бета |
| 70 | Договор: платное, докторантура | 1 | created+deleted, deleted=True | languages | PDF in SIVA | — | online, бета |
| 68 | Договор: платное, магистратура | 1 | created+deleted, deleted=True | languages | PDF in SIVA | — | online, бета |
| 82 | Договор аренды жилого помещения в общежитии | 1 | created+deleted, deleted=True | languages | PDF in SIVA | — | online, бета |
| 56 | Договор образовательных услуг (условно зачисленные) | 1 | created+deleted, deleted=True | languages | PDF in SIVA | — | online, бета |
| 33 | Договор образовательных услуг (грант) | 1 | created+deleted, deleted=True | languages | PDF in SIVA | — | online, бета |
| 66 | Договор образовательных услуг (платная магистратура) | 1 | created+deleted, deleted=True | languages | PDF in SIVA | — | online, бета |
| 71 | Дополнение к договору образовательных услуг | 1 | created+deleted, deleted=True | languages | PDF in SIVA | — | online, бета |
| 57 | Договор: дополнительный грант | 1 | created+deleted, deleted=True | languages | PDF in SIVA | — | online, бета |
| 62 | Трёхсторонний договор (бакалавриат, платно) | 1 | created+deleted, deleted=True | languages | PDF in SIVA | — | online, бета |
| 64 | Трёхсторонний договор (докторантура, платно) | 1 | created+deleted, deleted=True | languages | PDF in SIVA | — | online, бета |
| 63 | Трёхсторонний договор (магистратура, платно) | 1 | created+deleted, deleted=True | languages | PDF in SIVA | — | online, бета |
| -10 | Заявление на дорожную компенсацию | 1 | refused: «Период подачи на услугу с 11.01.2023 по 31.01.2023» | — | — | — | closed («Қазір өтінім қабылданбайды») |
| 44 | Заявление на Президентскую стипендию | 1 | created+deleted, deleted=True | languages, region/org, reason | PDF in SIVA | — | online, бета |
| 23 | Заявление на вакантный грант | 1 | created+deleted, deleted=True | languages, region/org, reason | PDF in SIVA | 3 | online, бета |
| -1 | Участие в летнем/дополнительном семестре | 2 | refused: «Период подачи на услугу с 13.04.2026 по 19.06.2026» | — | — | — | closed («Қазір өтінім қабылданбайды») |
| 29 | Заявление о повторном курсе обучения | 2 | created+deleted, deleted=True | languages | PDF in SIVA | — | online, бета (tier 2: second confirmation) |
| 49 | Заявление на повторный курс | 2 | created+deleted, deleted=True | languages, region/org, reason | PDF in SIVA | — | online, бета (tier 2: second confirmation) |
| 2 | Индивидуальный учебный план (ИУП) | 2 | created+deleted, deleted=True | languages, reason | collect at ЦОО | 1 | online, бета (tier 2: second confirmation) |
| -3 | Сличительная ведомость и перевод с ОП на ОП | 2 | refused: «Подача заявки на заданную услугу возможна только в  каникулярные дни. В вашем академическом календаре не указан период каникулярных дней. Обратитесь к офис-регистратору» | — | — | — | closed («Қазір өтінім қабылданбайды») |
| -4 | Сличительная ведомость и перевод с ГОП на ГОП | 2 | refused: «Подача заявки на заданную услугу возможна только в  каникулярные дни. В вашем академическом календаре не указан период каникулярных дней. Обратитесь к офис-регистратору» | — | — | — | closed («Қазір өтінім қабылданбайды») |
| -5 | Сличительная ведомость для внутренних обучающихся | 2 | created+deleted, deleted=True | languages | collect at ЦОО | — | online, бета (tier 2: second confirmation) |
| -6 | Сличительная ведомость для внешних обучающихся | 2 | created+deleted, deleted=True | languages | PDF in SIVA | — | offline: scans required («құжатпен ЦОО-ға») |
| 51 | Зачисление по дополнительному образовательному гранту (бакалавриат) | 2 | created+deleted, deleted=True | languages | PDF in SIVA | — | offline: scans required («құжатпен ЦОО-ға») |
| 50 | Заявление на смену персональных данных | 2 | created+deleted, deleted=True | languages, region/org, reason | PDF in SIVA | — | online, бета (tier 2: second confirmation) |

Shape only (booleans, numbers, list sizes); the `student` block was dropped by the tool; the raw file stays outside
the repository.

## Status tracking

Every allowlisted application is listed (`GET /api/me/platonus/certificates`) with its Platonus status, planned date
(`plannedDate`), `delivery`, `tier`, `group`. «PDF жүктеу» only for an issued 72–78 certificate; otherwise «Дайын болғанда
ЦОО-дан алыңыз». The daily sync sends one grouped message when a staff-processed application (not 72–78) changes
status: «Platonus ЦОО: өтінім күйі өзгерді — «Транскрипт» — В работе».

Daily cap: 3 real applications per 24 hours over all services (`platonus_cert_requests`).
