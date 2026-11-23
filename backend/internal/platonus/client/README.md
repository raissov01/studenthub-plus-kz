# platonus/client

Pure Go client for the Platonus (platonus.kazatu.kz) student REST API. No DB, no handlers.
`New(baseURL, Creds{SID, Token, Cookies})` (https only, 15s timeout, redirects not followed, 2 MB body cap).
Every request sends `sid`, `token`, `Accept: */*`, `Accept-Language` (ru|kz|en; `kk` maps to `kz`) and the cookies.

## Fetchers

| Method | Call | Status |
|---|---|---|
| `PersonID` / `Check` | GET `/rest/api/person/personID` (health check) | verified live |
| `StudentCard` | GET `/rest/integralGpa/selfStudentCard/{lang}` | verified live (sample) |
| `Transcript` | GET `/rest/api/studentTranscript/{lang}` | verified live; subject fields read from a real sample |
| `Schedule(…, 0,0,0)` | POST `/rest/schedule/userSchedule/student/initial/{personID}/{lang}` body `{}` | envelope verified live; the sample week was empty |
| `Schedule(…, y,t,w)` | POST `…/student/calculate/{personID}/{lang}` body `{studyYear,term,week}` | inferred from v7 bundle, not called live |
| `ExamSchedule` | GET `…/student/exam/initial/{personID}/{lang}` | envelope verified live; sample had no exams |
| `ExamScheduleFor` | GET `…/student/exam/calculate/{personID}/{year}/{term}/{examType}/{lang}` | path from bundle, response shape assumed equal to initial |
| `Programmes` | POST `/rest/applicant/allProfessions/{lang}` body `{}` -> `[{ID,name}]`, "B044 Name" split into code + name | verified live |

## Inferred from the v7 bundle (chunk 9940), not seen in real data
- Lesson object (class `kd`): `number, subNumber, studyGroupID, studyGroupName, tutorName, tutorShortName, auditory,
  building, lessonID, groups, groupTypeShortName, groupTypeFullName, subjectName, onlineClass, webinarLink`.
  `lessonTypeName` is read as a fallback for the type. `subNumber` 1/2 = the two halves of a slot.
- Timetable keys: `days` keyed 1..7 (1 = Monday), `lessons` keyed by the lesson-hour `number` (702...), joined to `lessonHours`.
- Calculate body: the viewer sends its whole params object (`studyYear, term, week` plus defaults); we send only those three.
- Exam row (class `xt`): `examTimetableID, examTime, subjectName, subjectCode, tutorName, mainStudyGroupTutorName,
  buildingName, auditoryName, groupName, examType, onlineExam, additional, examDateTime`. The `examDateTime` format is
  unknown: strings in a few layouts or epoch ms are parsed (Asia/Almaty, UTC+5); the raw value is always kept in `DateTimeRaw`.

## Errors
- `ErrUnauthorized`: only when the health check itself gets 401/403. A 401/403 on a data call triggers the health check;
  if it passes the data call yields `ErrForbidden`.
- 403 with an nginx "404" HTML body (unknown path) or 404: `ErrNotFound`.
- Non-JSON, schema mismatch, redirects, other 4xx: `ErrUnexpected`. Network, 5xx, 429: `ErrUnavailable`. Tokens are never put in errors.

Parsers ignore unknown fields and leave missing ones empty; marks like `"-"` become nil pointers.
Tests use anonymized fixtures in `testdata/` (fake names/ids, structure kept) and never touch the real host.
