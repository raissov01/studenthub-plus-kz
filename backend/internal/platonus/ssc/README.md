# platonus/ssc - Student Service Centre (справка)

Pure Go, no DB, no HTTP handlers. `ssc.New(doer, baseURL)` where `doer` is an already authenticated
`interface{ Do(*http.Request) (*http.Response, error) }` (adds `sid`/`token` headers and cookies).
Path language defaults to `ru` (`WithLang("kz")`); `WithPollInterval` tunes `WaitIssued`.

| Function | Endpoint |
|---|---|
| `ListApplications` | `GET /rest/student_service_centre/ssc_application_card/{lang}/applications` |
| `GetApplication(id)` | `GET .../application/{lang}?application_id=N` |
| `CreateCertificate(req)` | `POST .../application/{lang}/create` `{serviceID}` -> `GET` object -> fill -> `POST .../application/{lang}/submit?acknowledged=false` |
| `WaitIssued(id, timeout)` | polls `ListApplications` every 15 s until status 5/6 |
| `DownloadReadyDoc(app, lang)` | `GET .../downloadReadyDoc/{cryptApplicationID}/{fileCryptID}?docLang={lang}` |
| `Regions(query)` | `GET /AutoCompleteServlet?term=...` |

## Guarantees
- `CreateCertificate` validates the request first (service 72-78 only, languages, region, org, faculty/cafedra/profession),
  then performs **exactly one** `create`. No step is retried. A Platonus error message (`messageType == 1`) is returned
  as `*PlatonusError` with the message text; the result still carries `ApplicationID` once the draft exists, so the caller
  can inspect/delete it. `acknowledged` is always `false` (companion prompts are returned as errors, never auto-acknowledged).
- `DownloadReadyDoc` checks the `%PDF` magic and returns `ErrNotPDF` otherwise (e.g. an HTML login page).

## VERIFIED (against real responses, 2026-11-23, read-only)
- List response shape: `{applications_count, applications:[{id, cryptID, service_id, service_name, created, last_status_date,
  status_id, status, allowGetReadyDocOnline, selectedLanguagesIssuedDocument, scans[], ...}]}`; dates `dd-mm-yyyy HH:MM`.
- `GET application` returns a **wrapper** `{student, application, service, history, ...}`. Submit sends the inner
  `application` object (v6: `vm.application = response.application`). The object has ~150 fields; the client keeps it as
  `map[string]json.RawMessage` so every field round-trips untouched.
- Field names that the form fills: `selectedLanguagesIssuedDocument`, `documentForRegionCatoId`, `documentForRegionCato(Ru/Kz)`,
  `documentForRegionOrgType`, `documentForRegionOrgName`, `facultyID/cafedraID/professionID` (set from the student card at submit).
- Status ids (enums.SSC.ApplicationStatus): 1 Сохранена, 2 Подана, 3 Принята, 4 В работе, 5 Выполнена, 6 Выдана,
  7 Отменена, 8 Отменена по просьбе, 13 Отклонена, 14 Приостановлена.
- Service has `applicationReadyDocumentTemplates:[{fileID, cryptFileID, lang, name}]` (3 entries: kz/ru/en) and
  `automaticallyProcessedService: true` for 72-78.

## Language ids (differs from the brief!)
`1 = ru`, `2 = kz`, `3 = en` (`4` = three-language, transcript only, `51` = multilingual). Source: `enums.Languages` in v6
`_jscripts_app_enums.js`; confirmed by the sample templates (`lang:2` -> "Үлгі_каз", `lang:1` -> "Шаблон_рус",
`lang:3` -> "Template_en") and an application issued with `[3]` having `onlineIssuedDocIDen`.
Note: `applicationSubmitReasonMandatoryLanguage` uses a *different* numbering (1 kz, 2 ru, 3 en per the v6 code comment);
we do not touch it.

## INFERRED from the v6 JS, never exercised live (UNVERIFIED)
- **Submit/create end to end.** No application was created during the analysis (needs the student's consent). The request
  shapes come from `SSCApplicationCardFactory` (`create`: body `{serviceID}`; `submit`: params `acknowledged`, body = application)
  and `ssc_application_ctrl.js` (`vm.submit` copies `facultyID/cafedraID/professionID` from the student card).
  The sample list shows `automaticallyProcessedService` services jump to «Выполнена»(5) ~1-2 min after submit, then to
  «Выдана»(6) when the document is fetched online (history: "Документ получен онлайн").
- **Create response**: `{application_id, message}`; `application_id <= 0` means an error with `message.message`.
- **Submit response**: `message` object `{message, messageHeader, messageType}`; `messageType == 1` is an error. Also
  possible `companionRequiresAck`.
- **`documentForRegionOrgType` values.** The enum lives in an HTML template that is not in the captured sources; only `3`
  was observed (org name "Work and travel (компания ferienjob)"). Meaning of 1/2/other values unknown: the caller must pass
  a value; the library only requires `> 0`.
- **Region lookup.** The v6 select2 `#documentForRegionCatoSelect` is bound to `/AutoCompleteServlet` (`GET ?term=` ->
  `[{label, value}]`, header `token`), the same servlet other CATO selects use. `value` = CATO id (e.g. 1889 = "710000000 г.Астана").
  Not called live; the servlet may require a minimum term length.
- **Download.** v6 builds `downloadReadyDoc/{application.cryptApplicationID}/{fileCryptID}?docLang={lang}`. For registered
  scans `fileCryptID = scan.cryptID` (`scan.docLang`), for automatically issued documents it is the template's `cryptFileID`
  for that language (the server renders the PDF per application). The desktop UI additionally passes `lang=<ui lang>`; the
  mobile paths pass only `docLang`, which we follow. Response is assumed to be a PDF (v6 names the file `*.pdf`).
  `cryptID`s contain `__slash__` markers (kept verbatim, URL-path-escaped).
- `scans` are read from the wrapper's top level when present; the list rows also carry `scans` (use `Application.Scans`
  and copy into `ApplicationDetail.Scans` for non-automatic services).
- `applicationSubmitReasonMode` 1/3 services may need a reason text: `CertificateRequest.SubmitReason` writes
  `applicationSubmitReason` + `...RU/KZ/EN`. Service 73's default text ("В связи с тем, что") was accepted by the UI in the sample.

## Fixtures
`testdata/*.json` are anonymized copies of real responses (names, IIN, ids, e-mail, phone, org name, crypt ids replaced);
structure is untouched. Never commit raw samples.
