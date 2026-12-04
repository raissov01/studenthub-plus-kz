# Official KATU timetables (FEATURE_KATU_TIMETABLE)

Off by default (`FEATURE_KATU_TIMETABLE=true` turns it on; while off every route answers like an unknown one and
`GET /api/groups/mine` carries no official group). Owner-approved: the university's public lesson timetables are
imported automatically. Code: `backend/internal/katutt` (importer, parser), `backend/internal/groups/official.go`
(the student's side), migration `20261130000200_katu_timetable.sql`, frontend `components/views/official-tt.tsx`,
`components/views/admin-katu.tsx`, `lib/groups.ts`. It reuses the group timetable (docs/groups.md): no parallel model,
so it also needs FEATURE_GROUPS (on by default).

## Source

`https://kazatu.edu.kz/ru/pages/obucenie/bakalavriat`, sections «Расписание занятий (бакалавриат)» (one ZIP per
institute, «(обновлено DD.MM.YYYY)» next to it), «Расписание экзаменов …» and «Очное ДО …». Each ZIP holds one Excel
workbook per course (`.xls` BIFF8 and `.xlsx`; entry names in DOS code page 866). Exam archives are imported into
their own tables (see «Exam schedules» below); distance archives are listed in the report but **not imported**.

State on 2026-11-27: 7 lesson links; 6 download (kazatu.edu.kz), the humanities one points to
`portal.kazatu.kz`, which does not exist in DNS (NXDOMAIN at the authoritative hoster.kz servers), so it fails every
day until the university fixes the link; all exam links are on that host too.

### TLS

kazatu.edu.kz sends only its leaf certificate (`*.kazatu.edu.kz`, issued by «GoGetSSL RSA DV SSL CA 2») without the
intermediate, so standard clients fail with «unable to get local issuer certificate». Verification is **not** turned
off: the importer's own client (`katutt.NewClient`) verifies the chain itself — system roots, the served certificates
plus the bundled intermediate `backend/internal/katutt/gogetssl-rsa-dv-ssl-ca-2.pem` (the CA's own copy from
`http://crt.sectigo.com/GoGetSSLRSADVSSLCA2.crt`, valid to 2035-08-19, chains to «Sectigo Public Server
Authentication Root R46», SHA-256 `B5:28:67:96:…:BE:FE:07`) — and checks the host name. Only https URLs on
`kazatu.edu.kz` / `kazatu.kz` are fetched, redirects included. If the university renews with another CA, replace the
PEM (the failed run says «certificate signed by unknown authority»). With curl: `curl --cacert <(cat
/etc/ssl/certs/ca-certificates.crt gogetssl-rsa-dv-ssl-ca-2.pem) …`.

## Import

`GET /api/cron/katu-timetable` (CRON_SECRET; `docker/systemd/studenthub-katu-timetable.timer`, daily 05:20 Almaty),
«Қазір импорттау» on `/admin/timetable` (`POST /api/admin/katu-timetable/import {force}`), or
`go run ./cmd/katu-tt -import [-force]` against DATABASE_URL. One run at a time (a process mutex and a unique
«running» row; a run that died is closed after 30 minutes).

1. Read the page, record every ZIP link (`katu_tt_sources`: kind, institute, date, status, error).
2. A lesson archive is downloaded only when its link is new or its date changed (or `force`); an archive whose bytes
   hash the same as last time is not parsed again — except on `katu_tt_sources.recheck_on`, the next day on which
   another period sheet of some group takes over («19.10 по 04.12» → «07.12 по 11.12»): then it is parsed again, so
   the rollover happens without anyone touching the page. Limits: page 4 MB, ZIP 20 MB, a workbook 5 MB, 40 MB
   unpacked, 60 workbooks; a lying ZIP header is read only up to the limit. Before grate reads a workbook its
   dimensions are scanned (`xlcheck.go`: .xlsx `<dimension>` / `<row r>` / `<c r>` streamed, .xls DIMENSIONS and every
   cell record): beyond 5000 rows × 256 columns it is refused, because grate allocates rows × columns up front and a
   10 KB file with one cell at ZZ200000 would otherwise end the API process with an out-of-memory.
3. Parse every sheet (below). A file, a sheet or a block that cannot be read is a **problem** in the run report,
   never a crash (a parser panic ends the run as «failed» with the reason).
4. Upsert per institute in one transaction. Each group = a `study_groups` row with `source = 'katu_official'`
   (+ `katu_tt_groups`: code, institute, course, programme, language, period, source file / sheet, content hash,
   version). A class's key is weekday|start (`group_timetable_entries.source_key`): same classes = no write; a changed
   room or subject = an update in place (one-day changes stay); `version + 1` only when something changed. Groups
   missing from the institute's new archive are marked `stale` and kept as they were.
5. After the commit, alerts (below). The last 60 runs are kept.

### Parser

Layouts differ between institutes and between sheets of one file, so nothing relies on fixed positions:

- a table is found from its data: a column of time ranges («8:00 - 8:50», «08.00-08.50») with weekday names right
  before it (Kazakh, Russian, typos «Дуйсенбі», «Жүма»); tables side by side are several groups, tables one under
  another are split at the next header;
- columns are named from the header row (subject, kind, teacher, room; Kazakh or Russian labels, two «Аудитория»
  columns — the filled one wins); without a header, the usual order;
- the «Идентификаторлық код» column (Zoom logins **and passwords**) and «Лауазымы» (job title) are never read;
  anything that looks like a login / password / Zoom id is dropped from every stored field, and a job title that
  slipped into the room column is dropped;
- the group code («06-057-26-01 қазақ тобы», «03-073 -26- 17», «03-074-24--21») is read above the header within the
  table's columns; a subgroup letter («01-077-23-01 а», «… (Б)» on the code or programme line) becomes part of the
  code; one code used by a Kazakh and a Russian group of the same period becomes «CODE kk» / «CODE ru»;
- one row is one academic hour; consecutive hours of the same class merge (8:00–9:50);
- kinds: «-L», «Л», «Лекция» → lecture; «-Lab», «ЛЗ», «Лаб» → lab; «-P», «Р», «СПЗ», «СЗ», «-S», «PS», «Студ.»,
  «СРСП» → practice (the group timetable has three kinds);
- periods: some groups have several sheets («28.09 по 09.10», «12.10 по 11.12», «1 недель» / «7 недель» with dates
  only in the title). The period comes from the code cell, then the sheet name, then the title row (only when both
  dates fall in the current academic year: many titles are copied from old years). The importer keeps the variant
  that covers today, else the next one, else the latest past one. A period that is not today's shows the card
  («кесте DD.MM дейін болатын») but no classes;
- subgroups: a lab subject is split on the sheets and a student attends one half («Python тілінде программалау (А)»
  on Tuesday, «… (Б)» on Thursday). The marker at the end of the subject is stripped and stored normalised in
  `group_timetable_entries.subgroup` (`A`/`B`/`C`, or `1`…`4`), the clean name in `subject`, the cell text in
  `subject_raw`; code in `backend/internal/subgroup` (`Split`). Read: «(А)», «(б)», «( А)», Latin «(A)»/«(B)»,
  Cyrillic В and Latin/Cyrillic С = the third; «(1)», «(I)»/«(II)», «1-топ», «1 п/гр», «2 подгруппа», «А тобы» are
  understood too (not present in the 2026-11 files). A bare trailing letter is **not** a marker («Plan B», a teacher
  «Адалбек А»). One cell can hold both subgroups' subjects of the same hours («Python (А) Программалау технологиясы
  (Б)», 109 lessons in the real files): it becomes one class per subgroup (teachers and rooms are split in the same
  order when they split into exactly as many pieces, else each gets the whole cell). A subject with both markers
  («… (б) ,(а)») is for everyone. A class of a subgroup has the key `weekday|start|A`; classes without one keep
  `weekday|start`. A re-import after this change rewrites the classes that had a marker (new subject text, one
  «changed» alert for opted-in followers).
- week parity: no sheet marks numerator / denominator weeks, so every class is `every`.

`go run ./cmd/katu-tt [-json] archive.zip …` parses archives on disk and prints counts and problems.

Real data on 2026-11-27 (6 archives): **27 workbooks, 412 sheets, 797 groups, 11 308 classes**; 6 problems:
three blocks of «ПО 23-15» (IIPT 4th year) and one block of «1 ЭКОЛ каз 1» (ISiLH) have no group code at all (the
template's code cell is empty) and are skipped; one group (05-183-25-29, energy) has two classes starting at the same
hour (one kept); the humanities archive cannot be downloaded (DNS). 27 groups (IIPT 4th year, energy 4th year «1/7
недель») have only past periods: their card says so and no classes show.

## The student's side

- **Which group**: `katu_tt_follow` (own row, RLS): `group_id` (picked), `null` = «my Platonus group», `hidden`.
  Without a row, `users.study_group` (Platonus `groupName`, «06-057-26-01») picks the official group with exactly
  that code. When the code names several official groups (subgroups / language variants), nothing is guessed:
  `official_match` makes the picker offer them first. Otherwise the picker: institute → course → group
  (`GET /api/katu-timetable/catalog`, `PUT /api/katu-timetable/follow {mode: auto|group|hidden, group_id?, notify?}`).
  The picker shows only to students of «Сейфуллин университеті» (or with a matching Platonus group).
- **Subgroup (А / Б)**: `PUT /api/katu-timetable/subgroup {group_id, subject?, subgroup}` — `subgroup` A/B/C/1…4
  (Cyrillic letters accepted) or `""` = «білмеймін» (the row goes). `subject` `""` = for every subject; otherwise a
  subject key from `official.subgroup.subjects[].key` (an override for one subject). Rows: `katu_tt_subgroup`
  (own rows, RLS, ≤ 60 per student; export `katuTimetableSubgroup`; deleted with the account). Without a choice both
  subgroups' classes show, tagged «(А)»/«(Б)»; with one only that subgroup's (and every class without a marker) stay.
  The chooser («Сіз қай кіші топтасыз?» + «Пәндер бойынша таңдау») is on «Сабақ кестесі» when
  `official.subgroup` is present (the group has subgroup classes).
  **One shared filter**: `groups.FilterSubgroup` (+ `groups.LoadSubgroupChoice`) in `internal/groups/subgroup.go`,
  called by `groups.LoadMine`, so the timetable, «Бүгін», the calendar, the bot's /today and any server-side reader of
  the student's timetable (lesson reminders) get the filtered classes; a reader that queries
  `group_timetable_entries` itself must call the same two functions. A class that stays because nothing was chosen
  keeps `Entry.Subgroup` (render with `Entry.Title()`); a class the choice kept has it cleared.
- **Where**: `GET /api/groups/mine` lists the official group in `groups` with role `official` (no join code, no
  members, never a membership: a trigger refuses it) and its classes in `entries`, plus `official {…}`. So «Бүгін»
  (next class, «Ресми кесте · жаңартылды DD.MM» and «Дереккөз: kazatu.edu.kz»), the calendar class layer, the bot's
  /today and «Сабақ кестесі» (the official card with the week) need no code of their own.
- **Precedence** (nothing a student or starosta wrote is overwritten): a class of the student's own (starosta's) group
  hides an overlapping official class on the same weekday (server, `officialPrecedence`); an own device entry hides
  an overlapping official class (client, `classesForDate`). The importer never touches `source = 'manual'` rows, and
  restrictive RLS policies stop app_user from writing official groups, their classes or one-day changes of them.
- **Alerts**: after a re-import that changed a group, only students who follow it (picked, or «my Platonus group»
  with exactly that code) **and** turned «Кесте өзгерсе, хабарла» on (`notify`, off by default — the opt-in rule;
  no badges) get one message through notify (category «groups»: its switch, quiet hours, the daily budget, the
  inbox), key `katu:<group>:v<version>`, link `/timetable`, with up to four changed lines.
- Account export: `katuTimetableFollow`; account deletion cascades the row.

## Exam schedules

Code: `backend/internal/katutt/exam_*.go`, migration `20261208000200_katu_exams.sql`, the bot's reply
`backend/internal/wabot/exam_db.go`. Tables: `katu_exam_sources` (one row per source: an archive URL of the page, or
a file imported by hand: «name (institute)», or «name #hash» without `-institute`) and `katu_exam_entries` (group code normalised like `katu_tt_groups.code`,
base code, academic year + term, date, subject, lesson numbers as written, room, teacher, format, the raw cell, file /
sheet, `show_raw`). Entries are readable by every `app_user` (public data); sources are server-only.

- **Daily run**: every «Расписание экзаменов» link is downloaded when its link, date or bytes changed (like a lesson
  archive), parsed and written; the link's state stays in `katu_tt_sources` (ok / unchanged / skipped / failed with the
  reason and stats). An unreachable link (`portal.kazatu.kz`) is a failed source and `exam_failed` in the run's stats,
  never a run problem, so the lesson import's status does not change because of it. Exam links are processed after
  the lesson links (the run's time budget goes to the class timetables first). An archive with an unreadable part
  (a broken workbook, a sheet with codes and dates but no exams, a damaged ZIP) is written for the groups it did read,
  keeps the old rows of the others, and is recorded as `failed` with «partial: …» (the stored hash is cleared, so the
  next run reads it again whatever its bytes); the stats keep the `partial` reasons. A sheet with group codes and exam
  cells but no recognisable day column is such an unreadable part; other archive entries (a .pdf, an Excel lock file)
  and a sheet whose dates all belong to another academic year (last year's sheet left in the archive: skipped, noted)
  are not.
- **Hand import** (files an institute sends, not on the page): `katu-tt import-exams [-dry-run] [-json] [-institute
  name] file-or-dir ...`; each `.xls` / `.xlsx` / `.zip` is one source, keyed by its name and `-institute` (a corrected
  file of the same name and institute replaces its predecessor; without `-institute` the key is the name + a content
  hash, so the identical file replaces itself and another file of that name is another source). It prints per file:
  sheets read / skipped with the reason, groups, entries, unreadable parts.
- **Replacement rule**: importing a source again replaces its rows; a source that brings a group for an academic
  period replaces that group's rows of the period from every other source. The most recently imported schedule wins
  (a changed official archive published later replaces an earlier hand import of the same groups, and vice versa). An
  empty parse never wipes anything; a partial source replaces only the groups it read; a source re-read with the same
  bytes (a forced run) does not take back groups that a later source replaced.
- **Layout** (all 2026-12 files): a header block, a row of group codes (`06-057-25-01 қазақ тобы`), one row per day
  (`Дүйсенбі 14.12.2026`) with the exam cell per group: subject, «Емтихан» / «Экзамен» / «Ekzamen», the lessons
  («1,2-сабақ», «9,10-занятие»), teacher, room, format. Exam cells merged across groups belong to each of them; a day
  can continue in the next row. Dates are checked against the weekday next to them: copied sheets keep last year's
  dates («Дүйсенбі 14.12.2025» is a Sunday) or a typo year («23.12.23»), so the year whose weekday matches within the
  import's academic year is taken; a date that matches none, or a written year outside the academic year with no
  weekday to correct it by, is skipped and reported. A group code inside an exam cell («(06-057-25-03 тобымен
  бірге)») is not a header: code rows have no day cell and no exam word or lesson number in their code cells.
- **Several exams in one cell**: two subgroups at two times («Иностранный язык Экзамен 3,4-занятие … 2610 Экзамен
  1,2-занятие … 2608 устный билет»), or two subjects on their own lines, become one entry each with its own lessons,
  rooms and teachers (a format written once is shared; the same lesson twice is one entry with all rooms and
  teachers). One marker with several lessons is split when every lesson has its own teacher or room; otherwise the
  entry keeps the subject only, `show_raw` is set and the bot shows the whole cell (3 of 3730 entries in the 2026-12
  files). A sheet without group codes or
  recognisable dates, or without any exam cell, is skipped with the reason. A code with another admission year than
  the rest of its workbook (a typo such as `02-068-25-32` in a first-course sheet) loses to the sheet of its own
  cohort when both name it.
- **Clock times**: the sheets give lesson numbers only; the bot turns them into the span from the first lesson's start
  to the last one's end (`katuBells` in `wabot/exam_db.go`: lesson n = (7+n):00–(7+n):50, lessons 1…13, read from the
  official class timetables: 797 groups, all on one hourly grid, 2026-12-04). «7,8» is shown as «🕐 14:00–15:50» in
  every language; non-consecutive or unreadable lesson numbers, or a number outside 1…13, keep «1,2 / 5,6-сабақ».
  In a private chat the turn kept for follow-ups is a compact line per exam with its time («17.12 Философия —
  08:00–09:50, ауд. 2501», up to 1500 characters), so «философия нешеде?» / «во сколько экзамен?» goes back to
  `exam_schedule` or is answered from it; a group keeps the usual 300 (a code given there is never reused).
- **Day cells typed as Excel dates** are read as «14.12.2026» (grate gave «00:00», or the bare serial number for an
  .xls «DD.MM.YYYY» cell whose format it does not apply).
- **Bot**: `exam_schedule` answers from these tables first (today's academic period, else the latest one before today,
  so a stray row with a wrong year cannot hide the session; one reply per group code, so a base code with subgroups
  «а», «б» gets one per subgroup; a schedule longer than one message (1500 characters) continues in the next one,
  split between entries, never cut; upcoming exams first, then the
  past ones, a split exam once; «сессия аяқталды» when all are past); only a group without entries goes to the web search. No label such
  as «unofficial» or «preliminary» is shown (owner's decision, 2026-12-04).
- grate formats a text cell that has a date number format as an error message («MUST BE time.Time…»); the
  reader now keeps the cell's text (it affected the curators' day cells; lesson sheets are read the same way).

## Admin

`/admin/timetable` (admin, switch on): counts, «Қазір импорттау» (+ «re-read unchanged files»), the last runs,
every page link with its state / error, the latest run's problems (institute / file / sheet / reason). Problem
reasons are in English (technical).

## Fixtures

`backend/internal/katutt/testdata/*.json`: anonymised real sheets, one or two per institute layout (teacher names →
«Оқытушы N.Т.», Zoom ids / passwords → zeros, signatures dropped; `testdata/make/README.md`), `ibdt.xlsx` for the
reader (merged weekday cells), `page.html` a trimmed copy of the real page. No `.xls` fixture is committed (no BIFF
writer here); the `.xls` path was checked against all 412 real sheets (cell counts equal to xlrd's). Exam
schedules: `exams.xlsx` and `exams.xls`, the same synthetic sheets with invented names in both formats
(`testdata/make/mkexams.py`, openpyxl + xlwt).

## Other readers of the group tables

- The dean dashboard (`internal/deandash`) counts only `source = 'manual'` groups.
- «Пәндерге пікір» (`internal/subjectreviews/platonus.go`) also reads teacher names from official classes to refuse
  them in tips: intended (they are the same public names).

## Owner decisions (2026-11-28)

Decided: teacher names are shown (public on the official site); exam timetables as a separate model (built
2026-12-04, «Exam schedules» above);
code-less blocks are skipped and listed in the admin report; 40-character room notes are fine; SRSP → practice.

Open:

- The humanities (IHPS) lesson link and every exam link point to `portal.kazatu.kz`, which does not resolve: ask
  the university to fix them; the import retries daily.
