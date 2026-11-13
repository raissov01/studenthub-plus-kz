# Справка (document) requests with status

`FEATURE_DOCREQ` (off by default: it needs the university's staff to work the queue). Code: `backend/internal/docreq`,
`frontend/src/lib/docreq.ts`, `frontend/src/components/views/docreq.tsx`. Migration `20261114000700_alerts_docreq.sql`.

## Student («Құжаттарым» on `/docs`)

- Picks a document from the university's list, a purpose (≤ 300) and copies (1–5). The university is the profile's.
- Only `student` / `ambassador` accounts; verified students while `FEATURE_VERIFY` is on (`verify.Status`); with it
  off, any signed-in student whose profile names the university. 5 requests per student per 24 h.
- Sees each request's status, pickup place/time, reason, and history; may cancel while it is `requested`.
- API: `GET /api/me/doc-requests` (items, types, `blocked: not_student | no_university | not_verified`),
  `POST /api/me/doc-requests`, `POST /api/me/doc-requests/{id}/cancel`.

## Staff (`/admin/docs`)

- `university_staff` bound to the university (`university_staff` table) see its queue; admins see every university.
  Another university's request answers 404; one's own request 403.
- `requested → in_progress → ready (pickup required) → collected`, `requested | in_progress → rejected (reason
  required)`. Unknown status 400; a move the machine does not allow (or a repeat) 409. Every move is in
  `doc_request_events` and `audit_log`, and the student gets a notify message (category moderation, link `/docs`).
- The list of documents: built-in (справка с места учёбы, военкомат, социальные выплаты, копия транскрипта) until the
  staff or an admin saves their own (`GET|PUT /api/console/doc-types`, ≤ 20, code + kk/ru titles, active switch).
