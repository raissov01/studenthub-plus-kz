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

| Service | Online in SIVA | Delivery | Typical term | Required fields | Verified |
|---|---|---|---|---|---|
| 72–78 «Справка по месту требования» (per institute) | yes | PDF in SIVA, ~2 min (automatic) | minutes | languages, region (id + 3 names), org type 3, org name, phone/email + faculty/cafedra/profession from the wrapper `student` block | **yes**, 2026-11-25 (issued, PDF downloaded) |
| every other allowlisted service | **no** (`409 service_offline`, UI: «Platonus-та немесе ЦОО-да тапсырыңыз») | unknown | unknown | unknown | **no**: waits for the recon below |

The service catalog endpoints answer blank flags to a student (`automaticallyProcessedService`, `allowGetReadyDocOnline`,
`showDocumentForRegion`, `uploadDocRequired`, `flagProhibitSubmittingMoreThanOnce` all false/empty for every
service in `sscsvc/svc_*.json`), so the real form config is only in the wrapper of an application of that service.

## Recon (to fill this table)

`backend/cmd/platonus-recon` reads each allowlisted service's wrapper with the student's own account:

```sh
cd backend
PLATONUS_LOGIN='…@kazatu.edu.kz' PLATONUS_PASSWORD='…' go run ./cmd/platonus-recon -out /tmp/platonus-recon.json
```

- an existing saved draft (status 1) of the service is read as it is; otherwise **one** draft is created, read, then
  `DELETE …/application/ru?application_id=N` and the list checked that it is gone (a leftover is printed loudly);
- **never submits** (no submit call exists in the program), never touches a denied service, a refused create is only
  recorded (its Platonus message);
- output: the config shape only (booleans, numbers, list sizes and item keys; strings reduced to their length except
  service names; the `student` block dropped): no phone, IIN or name; credentials only from the environment.

From the result, per service: required/visible fields (`showDocumentForRegion`, military commissariat lists, reasons /
`applicationSubmitReason*`, `studentSubmissionDocuments` / `uploadDocRequired`, languages, `allowByAnotherPerson`,
`servicePayed`, `termOfService*`, `allowGetReadyDocOnline`, `applicationReadyDocumentTemplates`,
`prohibitSubmissionStatuses`, relatives lists for ГЦВП) go into the registry (`Fields`, `Delivery`, `Days`,
`Verified`, `Online`). A service that needs uploaded documents stays offline («құжатпен ЦОО-ға барыңыз») until the
upload endpoint is verified.

**Status 2026-11-25: the recon has NOT been run by the agent** (it needs the student's own login; to be run by the
owner). Until then only 72–78 are online.

## Status tracking

Every allowlisted application is listed (`GET /api/me/platonus/certificates`) with its Platonus status, planned date
(`plannedDate`), `delivery`, `tier`, `group`. «PDF жүктеу» only for an issued 72–78 certificate; otherwise «Дайын болғанда
ЦОО-дан алыңыз». The daily sync sends one grouped message when a staff-processed application (not 72–78) changes
status: «Platonus ЦОО: өтінім күйі өзгерді — «Транскрипт» — В работе».

Daily cap: 3 real applications per 24 hours over all services (`platonus_cert_requests`).
