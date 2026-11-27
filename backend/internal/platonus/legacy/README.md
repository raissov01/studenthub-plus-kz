# platonus/legacy - JSP page parsers

Parsers (`golang.org/x/net/html`, already in go.mod) for the legacy Platonus pages that have no REST API.
Pure functions `HTML string -> struct`; fetch helpers take an authenticated `Doer` (login cookies
`JSESSIONID` + `plt_auth_cookie`).

| Parser | Page | Fetcher |
|---|---|---|
| `ParseGradebook` | `/current_progress_gradebook_student` | `FetchGradebook(ctx, doer, base, year, term, WithStudentID(id))` |
| `ParseIUP` | `/indcur` | `FetchIUP(ctx, doer, base, WithStudentID(id), WithIUPFilter(course, term))` |
| `ParseCalendar` | `/calendarview` | `FetchCalendar(ctx, doer, base)` |
| `DiffGradebook(old, new)` | - | - |

Errors: `ErrSessionExpired` (page contains a password input, i.e. the login page; also HTTP 401 or a followed redirect
whose final path contains "login"), `ErrUnrecognizedPage` (anything else unexpected). Parsers never panic. Missing columns
give zero values. HTTP 403 is returned as `*HTTPError` (PLATONUS_API.md: unknown paths also answer 403, so it is not
automatically an expired session).

## Gradebook (VERIFIED on one real page)
- Form: `<form action="current_progress_gradebook_student">` (no method = **GET**), fields `studentID` (hidden), `year`
  (select, start year of the academic year, e.g. `2026` = 2026-2027), `term` (select: `1`, `2`, `-1`, `-2` = additional
  periods); both selects auto-submit. `GradebookForm` documents the query. Whether `studentID` can be omitted is UNVERIFIED
  (it is a hidden field; the fetcher sends it only with `WithStudentID`). `year == 0` fetches the default selection.
- Table columns (header is 2 rows, rowspans): Дисциплина | Учебный поток | Преподаватель | weeks 1-7 | ТК1 | ТК1 ОБЩ. |
  РК1 | Р1 | weeks 8-15 | ТК2 | ТК2 ОБЩ. | РК2 | Р2 | Оценка за курсовую работу | Практика | Исследоват. работа |
  Рейтинг допуска | Итоговый контроль | Итоговая оценка (% / Буквенная).
- A subject = a `tr.subject` row + `tr.subject_study_groups` rows (one per study group: lecture `-L`, practice `-P`, lab,
  `-SRSP`). **Per-group**: group code, teacher, weekly marks, ТК1, ТК2. **Per-subject** (rowspan): everything else.
  The parser expands the rowspan grid and classifies columns by their (Russian) header; every subject-level column is also
  in `Subject.Columns[label]`.
- Cell values: number, empty, `н.п.` (grey cell; «не предусмотрено»: no mark is provided for that week / group, `MarkNotHeld`) or text (`недоп.`, `F`).
- The page has **no attendance/absence columns**. Absence marks, if any, would appear as text in week cells (UNVERIFIED).
- `DiffGradebook` reports new/changed marks by (subject name, group code, column). `Change.Derived` marks computed
  aggregates (ТК, ТК ОБЩ., Р1/Р2, рейтинг допуска, итог): notify on `!Derived` only, otherwise every new weekly mark
  produces several notifications. Removed marks are not reported.

## IUP / indcur (VERIFIED on one real page)
- Form `action="indcur"` (GET): `studentID`, `courseNumber` (0 = all), `studyYear` (0 = all), `termNumber`
  (0 = all, 1, 2, -1, -2), `print_form`. The default GET shows all courses.
- Blocks: `N Курс обучения YYYY-YYYY учебный год` -> `N Академический период` (numbered cumulatively 1..8; `Term` is derived
  as `(N-1)%2+1`) -> subject rows -> `Общее количество кредитов`. Extra summary rows (`... за курс`, `Итоговая оценка по
  практике`, `... теоретического и практического обучения`) go to `IUP.Totals`. The "Аттестация" table and the advisor
  signature block are ignored. `Warnings` = the «Предупреждения» list (credit-limit hints).
- Subject columns: № | ОК/ВК/КВ/ДВО/УПП | Код дисциплины | Название | Количество кредитов | Вид занятия | Часы |
  Форма контроля | Оценка; rows after the first per subject only add (Вид занятия, Часы).
- `Elective` is INFERRED: `КВ` (компонент по выбору) and `ДВО` are electives; `ОК`, `ВК`, `УПП` are not. The expansion of
  the codes is not printed on the page.
- Practice subjects use the control form "Итоговая оценка по практике" (not a summary row; the parser distinguishes by the
  empty № cell).

## Calendar (VERIFIED on one real page)
- Header: `Академический календарь на YYYY - YYYY учебный год <cohort/programme line>`. Sections: `h4` semester,
  `h5` block (Рубежные контроли, Сессия, Практика); rows are `td.tdPeriodName` + `td.tdPeriod`.
- Dates have **no year** ("12-16 октября", "14 декабря - 25 декабря", "1 сентября"); resolved against the header year
  (September-December = first year, January-August = second). Unparsed dates stay in `Event.Raw` with zero `Start/End`.
- «Начало/Конец X» pairs are merged into one event (`Semester`, `Выставление итоговой оценки`); «Всего недель» fills
  `Weeks` of the semester. Kinds: semester, boundary (`Number` = N of «Рубежный контроль N»), exam_session, practice,
  final_grading, holiday, other.
- **Holidays/каникулы are UNVERIFIED**: the sample has none; rows whose name or h5 contains «каникул»/«праздник» are
  classified `holiday`. Kazakh month names are a guess; English pages are not handled.

## Not verified
- The behaviour of the real login page / expired session for these JSP URLs (detection by a password input is a heuristic;
  tested on a synthetic page). The cookie names come from PLATONUS_API.md.
- Non-Russian page language (`plt_lang`): column classification relies on Russian headers; unknown headers still land in
  `Subject.Columns` / `Gradebook.Headers`.

## Fixtures
`testdata/*.html` are real pages with scripts/styles stripped and names/ids replaced by fakes; `*.golden.json` are
regenerated with `go test ./internal/platonus/legacy -update` (review the diff).
