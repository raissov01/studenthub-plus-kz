# Platonus (platonus.kazatu.kz) — student API, verified live 2026-11-23

Verified with one real student account (read-only GETs/POST-lists; nothing was created or changed in Platonus).
Platonus version: v7 Angular SPA (`/v7/`) + legacy v6 AngularJS (`/template.html#/…`) + legacy JSP pages.

## Auth
- `POST /rest/api/login` JSON `{"login","password"}`, header `Accept: */*` (application/json → 406).
- **Login = full university email** (`25B…@kazatu.edu.kz`); the bare student code returns 400 `invalid`.
- Success 200: `{login_status:"success", sid:<32 chars>, auth_token:<36 chars, uuid>, blockMinutesRemaining}`.
  Also sets cookies `JSESSIONID`, `plt_auth_cookie`, `plt_lang`.
- Wrong pair: HTTP 400 `{login_status:"invalid", message:"Неверно введен логин или пароль…"}`.
- **Authenticated REST calls**: headers `sid: <sid>` and `token: <auth_token>` (+ optional `Accept-Language: ru|kz|en`).
  (From the v7 HTTP interceptor: `{Accept-Language, clientId, sid, token}`.) Missing/expired → 401/403.
- Legacy JSP pages (`/current_progress_gradebook_student`, `/indcur`, `/calendarview`) render with the login
  cookies (JSESSIONID+plt_auth_cookie) → HTML scraping. Store cookies alongside sid/token.
- NOTE: unknown paths return **403 with an nginx "404" HTML body**; a wrong HTTP method returns 405 (Tomcat).
  Do not treat every 403 as "session expired" — confirm with a cheap authed call: **`GET /rest/integralGpa/selfStudentCard/{lang}`**.
- **`/rest/api/person/personID` is PUBLIC** (verified live 2026-11-24): it answers 200 with no `sid`/`token`, with `sid`
  only, with a bad token. It is NOT a session check. What matters is `token`: sid only / sid + bad token -> card and
  ЦОО 401; token only / bad sid + good token -> everything 200. Tokens expire within hours (a session from 23:54 gave
  ЦОО 401 at 10:50 while personID still said 200).

## Identity / profile (GET unless noted)
| Path | Returns |
|---|---|
| `/rest/api/person/personID` | `{personID, cryptPersonID}` — **public, not a health check** (answers without a session) |
| `/rest/api/person/personType` | `{personType:1 (student), isPasswordExpired}` |
| `/rest/api/person/roles` | `[{ID:1,name:"студент"}]` |
| `/rest/integralGpa/selfStudentCard/{lang}` | studentName, statusName, **courseNumber, facultyID, cafedraID, professionID, specializationID, groupID, degreeID, studyFormID**, academicGpa/scientificGpa/socialGpa/integralGpa, termMarks[] per year/term |
| `/rest/personalInfo/student/getPersonalInfo/{lang}` | large personal card (IIN, address, phones…) — **do not import**; sensitive |
| `/rest/common/currentStudyYear` | `{currentYear:2026}` |
| `/rest/person/main_menu/{lang}` | the student's menu (what modules this university enabled) |

## Academics
| Path | Method | Returns |
|---|---|---|
| `/rest/api/studentTranscript/{lang}` | GET | `{studentTranscript:{generalGPA, generalCreditsCount, dialedCreditsCount, generalEctsCredits, studentCurrentCourse, courses:[{courseNumber, gpa, terms:[…subjects, marks…]}]}}` |
| `/rest/schedule/userSchedule/student/initial/{personID}/{lang}` | POST `{}` | selectedStudyYear/term/week, startSemesterPeriod, finishSemesterPeriod, weekList, lessonHours[{number,start,finish,shiftNumber,displayNumber}], timetable.days[1..7].lessons[hourNumber].lessons[] |
| `/rest/schedule/userSchedule/student/calculate/{personID}/{lang}` | POST params (year, term, week from initial) | timetable for another week |
| `/rest/schedule/userSchedule/student/exam/initial/{personID}/{lang}` | GET | examSchedules[], yearList, termList, groupID |
| `/rest/schedule/userSchedule/student/exam/calculate/{personID}/{year}/{term}/{examType}/{lang}` | ? | exam schedule for a term |
| `/rest/testing_student/assigned/testings/{lang}` | GET | assigned tests (online testing) |
| `/rest/assignments/subjects/{year}/{term}/{lang}` | GET? | assignments by subject (v6 "Задания") |
| `/current_progress_gradebook_student` | JSP HTML | current gradebook (РК1/РК2, attendance) — needs scraping, cookies |
| `/indcur` | JSP HTML | individual curriculum (IUP) |
| `/calendarview` | JSP HTML | academic calendar |
| `/rest/library/books/{lang}` | GET? | library |

## Student Service Centre (ЦОО) — certificates («справка»)
KATU issues «СПРАВКА по месту требования» **automatically in ~2 minutes** after online submission
(observed: created 10:11 → status «Выдана» 10:13). One service per institute:

| serviceID | Service |
|---|---|
| 72 | СПРАВКА по месту требования — Институт энергетики |
| 73 | … Институт бизнеса и цифровых технологий |
| 74 | … Институт гуманитарных и педагогических наук |
| 75 | … Институт земельных ресурсов и архитектуры |
| 76 | … Институт сельского и лесного хозяйства |
| 77 | … Институт науки о животных и ветеринарии |
| 78 | … Институт инжиниринга и пищевых технологий |
| 8 | old one — «не подавать» |
| 1 / 11 / 81 | Транскрипт (paper, processed by staff) |
| 9 / 35 | Справка Приложение №3 (военкомат) |
| 10, 12, 13 | dormitory / scholarship / tuition-amount certificates |

Catalog: `GET /rest/student_service_centre/service_categories/withServiceList` (all services, 450 KB);
student's categories: `GET /rest/student_service_centre/ssc_application_card/{lang}/categories`.

Flow (from v6 `ssc_is_services_ctrl.js` + `ssc_application_ctrl.js`):
1. `POST /rest/student_service_centre/ssc_application_card/application/{lang}/create` body `{serviceID}` → `{application_id, message}` (status 1 «Сохранена»).
2. `GET /rest/student_service_centre/ssc_application_card/application/{lang}?application_id=N` → full application object.
   Fields the student fills for «по месту требования»: `selectedLanguagesIssuedDocument` ([1]=kz?,[2]=ru?,[3]=en? — verify
   mapping), `documentForRegionCatoId` (+Cato names, e.g. 1889 = «710000000 г.Астана»), `documentForRegionOrgType`,
   `documentForRegionOrgName` (where the certificate is going, free text).
3. `POST …/application/{lang}/submit?acknowledged=false` body = the whole application object
   (the UI also sets facultyID/cafedraID/professionID from the student card) → automatic services go to
   COMPLETED/«Выдана».
4. List: `GET /rest/student_service_centre/ssc_application_card/{lang}/applications` →
   `applications[{id, cryptID, service_id, service_name, created, status_id, status, allowGetReadyDocOnline, selectedLanguagesIssuedDocument}]`.
   Status ids seen: 1 Сохранена, 4 В работе, 5 Выполнена, 6 Выдана.
5. Download: `GET /rest/student_service_centre/ssc_application_card/downloadReadyDoc/{cryptApplicationID}/{fileCryptID}?docLang={lang}`
   (fileCryptID comes from the application's scans / per-language template file — see `ssc_personal_cabinet_ctrl.js`;
   application object has `onlineIssuedDocIDru|kz|en`). **Not yet verified end-to-end — needs one real submission
   with the student's explicit consent.**
   Delete a saved draft: `DELETE …/application/{lang}?application_id=N`.

## University structure (for fixing SIVA's institutes/specialties)
- KATU now has **7 institutes** (names above, from the ЦОО services). SIVA's `frontend/src/lib/data/campus.ts`
  and `static.ts` still use the old «факультет» names and 7 generic SPECS.
- `POST /rest/applicant/allProfessions/{lang}` body `{}` → 96 educational programme groups
  `[{ID, name:"B044 Менеджмент и управление", classifierID}]` (works with a student session).
- Faculty/cafedra/profession dictionaries for staff (`academic_protocol/*`, `academicDegree`) → 403 for students.
- A connected student's own `facultyID/professionID/courseNumber/groupID` come from `selfStudentCard`; names need a
  dictionary (not yet found for students) — map IDs → names as students connect, or from the 7-institute list.

## Certificate submit + download — VERIFIED live 2026-11-25

A real «СПРАВКА по месту требования» (draft 409833, service of the student's institute) was submitted and **issued**,
the PDF downloaded:

- **Submit answer**: `{"message": {"messageHeader": "…", "reasonList": ["…"], "messageType": 1|4, …}}`. The human text
  is `messageHeader` (e.g. «Невозможно сохранить данные. Заполните все обязательные поля»), details in `reasonList`;
  `message.message` may be empty. `messageType` 4 = success, 1 = error.
- **Required fields** of the application object (diffed against an issued one; with exactly these the submit succeeded
  and the automatic service went to «Выполнена» (5)): `selectedLanguagesIssuedDocument` (e.g. `[1]`),
  `documentForRegionCatoId` (1889) **and the three names** `documentForRegionCato`, `documentForRegionCatoRu`
  («710000000 г.Астана»), `documentForRegionCatoKz` («710000000 Астана қ.»), `documentForRegionOrgType` (3),
  `documentForRegionOrgName`, `facultyID`/`cafedraID`/`professionID` and **`mobilePhone`, `email`** — the last five from
  the wrapper's `student` block. SIVA copies phone/email into the request only, never stores them.
- **Download**: `GET /rest/student_service_centre/ssc_application_card/downloadReadyDoc/{application cryptID}/{fileCryptID}?docLang={lang}`
  -> `application/pdf`. `fileCryptID` = `service.applicationReadyDocumentTemplates[i].cryptFileID` by position:
  ru (1) -> `[1]`, kz (2) -> `[0]`, en (3) -> `[2]`.
- Region names per language: the AutoCompleteServlet answer seen so far has one `label`; ru/kz variants are read if the
  servlet sends them (field names UNVERIFIED), otherwise the one label is used for all three.
