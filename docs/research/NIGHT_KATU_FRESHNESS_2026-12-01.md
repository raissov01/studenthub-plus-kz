# KazATU timetable freshness · 1 December 2026

Checked the public university sources and SIVA’s read-only timetable aggregates between 02:36 and 02:43 Almaty time on 1 December 2026 (21:36–21:43 UTC on 30 November).

## Session timetable for group 01-077-26-24

The university’s approved 2026–2027 bachelor’s academic calendar puts the winter exam session on **14–25 December 2026**. The academic process appendix places the first year of programme 6B08109, Plant Protection and Quarantine, in those same two exam weeks. These documents give the session window. Individual exam dates, times and rooms for the group could not be verified. [Bachelor’s academic calendar, page 1](https://kazatu.edu.kz/webroot/js/kcfinder/upload/files/%D0%B1%D0%B0%D0%BA%D0%B0%D0%BB%D0%B0%D0%B2%D1%80%D0%B8%D0%B0%D1%82/%D0%90%D0%9A%20%D0%B1%D0%B0%D0%BA%D0%B0%D0%BB%D0%B0%D0%B2%D1%80%D0%B8%D0%B0%D1%82%20%D1%80%D1%83%D1%81.%D1%8F%D0%B7..pdf#page=1) [Agriculture and Forestry academic process appendix, page 1](https://kazatu.edu.kz/webroot/js/kcfinder/upload/files/%D0%B1%D0%B0%D0%BA%D0%B0%D0%BB%D0%B0%D0%B2%D1%80%D0%B8%D0%B0%D1%82/%D0%98%D0%A1%D0%B8%D0%9B%D0%A5_%D0%B1%D0%B0%D0%BA%D0%B0%D0%BB%D0%B0%D0%B2%D1%80%20%28%D1%80%D1%83%D1%81.%D1%8F%D0%B7%29.pdf#page=1)

- Both language versions of the bachelor’s page returned HTTP 200. Their exam headings say 2026–2027 and show a 4 May 2026 update. The seven full-time bachelor’s archive links carry April–May 2026 dates. All seven and the distance exam archive point to `portal.kazatu.kz`. The Agriculture and Forestry file is `IAF_exam_bak_24_04_2026_14-39.zip`. The local resolver returned NXDOMAIN for A and AAAA, and `ns1.hoster.kz` confirmed an authoritative NXDOMAIN for A. These link labels alone cannot establish the archives’ academic term or verify a current group schedule. [Russian bachelor’s page](https://kazatu.edu.kz/ru/pages/obucenie/bakalavriat) [Kazakh bachelor’s page](https://kazatu.edu.kz/kz/pages/obucenie/bakalavriat) [Agriculture and Forestry exam archive link](https://portal.kazatu.kz/raspisanie/files/IAF_exam_bak_24_04_2026_14-39.zip)
- The dedicated exam directory returned HTTP 200 in both languages. Its undergraduate, master’s and doctoral entries also point to `portal.kazatu.kz`. The separate master’s programme page, updated 13 November for exams, does link to a reachable Agriculture and Forestry graduate workbook. That workbook is for master’s groups. The university’s public Platonus entry page responded successfully. Any authenticated schedule there remains unverified. [Russian exam directory](https://kazatu.edu.kz/ru/page/raspisanie-ekzamenov) [Kazakh exam directory](https://kazatu.edu.kz/kz/page/raspisanie-ekzamenov) [Master’s programme page](https://kazatu.edu.kz/ru/pages/obucenie/magistratura) [KazATU Platonus](https://platonus.kazatu.kz/)
- The university does publish **weekly lessons** for the exact code. The Agriculture and Forestry archive listed as updated 29 October 2026 returned HTTP 200. In its first-year workbook, worksheet `1 ЗиКР.каз` labels the group `01-077-26-24 қазақ тобы` under `В077 “Өсімдік қорғау және карантин”`. The dates printed on that sheet are **1 September–11 December 2026**, and the importer parsed **15 weekly lesson entries**. [Official lesson archive](https://kazatu.edu.kz/webroot/js/kcfinder/upload/files/%D0%B1%D0%B0%D0%BA%D0%B0%D0%BB%D0%B0%D0%B2%D1%80%D0%B8%D0%B0%D1%82/29%2010%202026%20%D1%80%D0%B0%D1%81%D0%BF%D0%B8%D1%81%D0%B0%D0%BD%D0%B8%D0%B5%20%D0%B7%D0%B0%D0%BD%D1%8F%D1%82%D0%B8%D0%B9%20%D0%B1%D0%B0%D0%BA.%20%D0%98%D0%A1%D0%B8%D0%9B%D0%A5%201-4%20%D0%BA%D1%83%D1%80%D1%81.zip)

## SIVA production evidence

The public configuration advertised `katu_timetable=true`, `platonusLogin=true` and `platonusConnect=true`. The catalog returned HTTP 401 without authentication. A read-only transaction against the production timetable tables returned 797 official lesson groups, zero marked stale and one exact match for `01-077-26-24`. It recorded 15 official lesson entries for the group, a matching validity window, and a last parser check at 06:52:37 UTC on 28 November. The SHA-256 prefix for that archive in SIVA matched the current university download (`a056a133e7f3`). [SIVA public configuration](https://studenthub.studywithraissov.com/api/config)

| Run | Trigger | Finished UTC | Outcome | Recorded reasons |
| --- | --- | --- | --- | --- |
| 3 | Timer | 30 Nov 2026, 00:25:11 | Partial. Six unchanged lesson sources skipped, one lesson download failed. | One DNS lookup failure for the Humanities and Pedagogical Sciences lesson source. |
| 2 | Timer | 29 Nov 2026, 00:22:54 | Partial. Six unchanged lesson sources skipped, one lesson download failed. | The same DNS lookup failure. |
| 1 | CLI | 28 Nov 2026, 06:52:46 | Partial. Six lesson archives downloaded and 797 groups imported. One lesson download failed. | The same DNS failure, four blocks with no group code, and one duplicate class start where the importer kept one entry. |

The failed source in all three runs was the Humanities and Pedagogical Sciences archive `IHPS_bak_28_01_2026_15-12.zip`. The six other lesson archives were skipped in runs 2 and 3 because their links and date labels matched previously imported sources. Seven exam archives, one distance exam archive and one distance lesson archive were tracked as skipped by design. The importer records those links without fetching their contents. [Humanities lesson archive link](https://portal.kazatu.kz/raspisanie/files/IHPS_bak_28_01_2026_15-12.zip) [Importer source](../../backend/internal/katutt/importer.go) [Prior production audit](SITE_BACKEND_AUDIT_2026-11-30.md)

The 30 November Engineering and Food Technologies link had changed by the source check. Its current and prior archives were both reachable and parsed to the same 59 group codes across years 3–4. The update concerns weekly lessons. The next scheduled timer was 05:24:16 Almaty time on 1 December, after this snapshot. A local parse of all six reachable lesson ZIPs yielded 27 workbooks, 412 sheets, 797 group schedules and 11,733 lesson entries before importer-level deduplication. Four blocks still lacked a group code. [Bachelor’s source page](https://kazatu.edu.kz/ru/pages/obucenie/bakalavriat) [Current engineering lesson archive](https://kazatu.edu.kz/webroot/js/kcfinder/upload/files/%D0%B1%D0%B0%D0%BA%D0%B0%D0%BB%D0%B0%D0%B2%D1%80%D0%B8%D0%B0%D1%82/30.11%203-4%20%D0%BA%D1%83%D1%80%D1%81%20%D0%A2%D0%95%D0%A5%201%20%D1%81%D0%B5%D0%BC%202026-2027.zip)

## Parser correction for separate review

The public worksheet stores the `В077` programme heading in merged range `A11:P11`, spanning both tables. The separate groups underneath occupy `A12:H12` and `I12:P12`. The parser had selected the quoted approval stamp `"Бекітемін"` for `01-077-26-24`. A production count confirmed that value on the exact group. [Official lesson archive](https://kazatu.edu.kz/webroot/js/kcfinder/upload/files/%D0%B1%D0%B0%D0%BA%D0%B0%D0%BB%D0%B0%D0%B2%D1%80%D0%B8%D0%B0%D1%82/29%2010%202026%20%D1%80%D0%B0%D1%81%D0%BF%D0%B8%D1%81%D0%B0%D0%BD%D0%B8%D0%B5%20%D0%B7%D0%B0%D0%BD%D1%8F%D1%82%D0%B8%D0%B9%20%D0%B1%D0%B0%D0%BA.%20%D0%98%D0%A1%D0%B8%D0%9B%D0%A5%201-4%20%D0%BA%D1%83%D1%80%D1%81.zip)

When a sign-off is the first candidate, programme recovery requires a complete merged header cell covering every labeled column of the target table. The cell must belong to that table or an aligned table immediately to its left. It must identify one matching programme number. Recovery checks the full whitespace-normalized labels for conflicts before shortening the result for display. With ambiguous or missing evidence, SIVA stores an empty programme label. [Workbook reader](../../backend/internal/katutt/xl.go) [Parser](../../backend/internal/katutt/parse.go) [Regression tests](../../backend/internal/katutt/parse_test.go)

The first patch could select a lesson from a neighboring table or a later unrelated quoted heading. It also missed differences past the display limit. The new cases reproduced those failures on that revision. The full `./internal/katutt` suite passed with `GOMAXPROCS=3` under `/tmp/claude-1000/heavy.lock`. A replay against base `9fbf0560` found every field other than programme identical across **797 groups and 11,733 lessons**. Of 339 baseline labels that were sign-off fields, 90 were recovered and 249 became empty. The exact group kept all 15 lessons and recovered its Plant Protection and Quarantine label. Both hunting groups, `01-079-24-19` and `01-079-25-20`, have empty labels in the replay.

The archive’s unchanged bytes and date may keep SIVA on the cached programme label until the source is parsed again. The production evidence above predates the patch. Production checks used public GET requests and a read-only transaction limited to official timetable aggregates and source metadata.

## Targeted cache repair

The four parser and evidence commits were applied to second-release base `0067422418b6`. The one-off command `backend/cmd/katu-programme-cas` parses the pinned public Agriculture and Forestry ZIP at the reviewed import date. It checks the SHA-256 of the ZIP, the exact programme, the lesson count and the importer’s lesson hash before generating SQL. The default output is a read-only transaction that ends in rollback. The command has no database connection. [Command](../../backend/cmd/katu-programme-cas/main.go) [SQL template](../../backend/cmd/katu-programme-cas/check.sql)

```sh
cd backend
go run ./cmd/katu-programme-cas /path/to/agriculture.zip > /tmp/katu-programme-dry-run.sql
```

The dry-run transaction verifies the exact official group, workbook and sheet, source SHA-256, stored content hash, version, and the old approval stamp. It independently hashes the 15 stored rows, including lesson fields and their source keys, versions and references. SQL returns only the proof hashes, the count, the version and the old and proposed labels.

At 03:26 Almaty time on 1 December 2026, the generated read-only transaction returned `ready` for group `01-077-26-24` and rolled back. The current value was `"Бекітемін"`, the proposal was `В077 “Өсімдік қорғау және карантин”`, and the stored data matched the public source.

| Evidence | Verified value |
| --- | --- |
| Group and lesson versions | 1 |
| Official entries | 15 |
| Imported lesson content hash | `54c8e72b6b181387954f050f17abda17` |
| ZIP SHA-256 | `a056a133e7f374891259f904d9529308d2eb03be633fccba7fd0bfe59cdd7e42` |
| Stored entry SHA-256 | `a274f323ea03aaa0647212e0a845656434a7aedd3c35d8f6ebe57de766c45d9f` |

The explicit `-print-update` option prints the transaction for separate approval and review. If authorized later, that transaction locks the pinned source, group and entries, applies the same preconditions, updates one `katu_tt_groups.programme` field, and rechecks the group and source before commit. A changed source, version, stored hash, lesson value or existing programme aborts the operation. Integration tests exercised the update only against disposable local PostgreSQL and checked the complete state of the source, group and lesson tables. They also verified rollback when a fixture trigger changed an unrelated group field. [Integration tests](../../backend/cmd/katu-programme-cas/main_test.go)
