package server

// Security review of internal/notebook («Кітаптан сұра», FEATURE_NOTEBOOK), merged into routePolicies.
func init() {
	for k, v := range map[string]RoutePolicy{
		"GET /api/notebook/books/{book}":      {"signed-in (library book, or own upload under RLS; others 404)", "no", "yes", "notebook"},
		"POST /api/notebook/ask":              {"signed-in (consented; library book or own upload, RLS); per-minute limit (CHAT_LIMIT_PER_MIN value, own per-student counter) + NOTEBOOK_LIMIT_PER_DAY; ≤ NOTEBOOK_CONCURRENT answers at once; indexing a library book counted per user and globally", "yes", "yes", "notebook"},
		"POST /api/notebook/study":            {"signed-in (consented; library book or own upload, RLS); ≤ 30 pages; per-minute limit + NOTEBOOK_STUDY_PER_DAY", "yes", "yes", "notebook"},
		"GET /api/notebook/uploads":           {"signed-in (own rows, RLS)", "no", "no (no input)", "notebook"},
		"POST /api/notebook/uploads":          {"signed-in (consented); one PDF (magic bytes, page count) or UTF-8 .txt/.md; size, page, count and daily limits; random private file name", "yes", "yes", "notebook"},
		"DELETE /api/notebook/uploads/{id}":   {"signed-in (own row, RLS; removes passages and the file)", "yes", "yes", "notebook"},
		"GET /api/notebook/uploads/{id}/file": {"signed-in (own row, RLS; others 404)", "no", "yes", "notebook"},
	} {
		routePolicies[k] = v
	}
}
