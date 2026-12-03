# social_seed.json

Seed for the SIVA social feed (`go run ./cmd/social-seed`, format in docs/api/social.md).
Built 2026-12-03 from siva-research (results/opp*.jsonl, classified.jsonl, files*_channels.jsonl, tg-harvest).

Posts: 190, channels: 62.

| topic | posts |
|---|---|
| events | 54 |
| grants | 42 |
| internships | 28 |
| exams | 28 |
| lifehacks | 23 |
| materials | 12 |
| ubt | 3 |

- Opportunity posts (156): score >= 4 (score 3 only with deadline >= 2026-12-03); deadline < 2026-12-03 excluded; dedupe by opportunity (richest text kept, 22 duplicates removed).
- Lifehacks: evergreen, score 5, max 5 per channel.
- Library posts (34): one per channel with verdict library_source, body in Kazakh, source_url = t.me channel link.
- startup category is mapped to events (not in the contract).
- Dropped: RF-only (moscowmi), expired by text although deadline unset (Tomorrow School Aktobe), paid/promo (nFactorial bootcamp, Everest promos), posts with < 200 chars of text, book/study_material evergreen files, library channels with no known public handle (Muallim Said, KBTU 25BD, Dark Study), religious/self-help (Kitaptar Aissa) and 18+-risk channel (Zemli Senpaychika).

## Sources added to backend/feeds/sources.yaml (all enabled: false, trust: medium)

we_project, freetasks, nst_itsme, startup_course_com, pasha_harvard, amaltapeducation, asselibadulla, scholars_compass, worldabroad, admission_mentor.
Not added: aikerim_english, noborders_forwomen (1 kept post each), thetechkz, qumash_kz, podeshevlekz (mixed/off-topic feeds).
Notes say "found via account subscription 2026-12-03"; the pages were not opened on the web.
