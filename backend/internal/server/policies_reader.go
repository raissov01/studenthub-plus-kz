package server

// Security review of internal/reader (marks and reading position per library book), merged into routePolicies.
func init() {
	for k, v := range map[string]RoutePolicy{
		"GET /api/reader/books":                            {"signed-in (own rows, RLS)", "no", "no (no input)", "reader"},
		"GET /api/reader/books/{file}":                     {"signed-in (own rows, RLS)", "no", "yes", "reader"},
		"POST /api/reader/books/{file}/sync":               {"signed-in (consented; own rows, RLS); ≤ 100 upserts + 100 deletes, ≤ 3000 marks per book, older revisions ignored", "yes (+ 600/user/hour)", "yes", "reader"},
		"DELETE /api/reader/books/{file}/annotations/{id}": {"signed-in (own row, RLS)", "yes (+ 600/user/hour)", "yes", "reader"},
		"PUT /api/reader/books/{file}/progress":            {"signed-in (consented; own row, RLS)", "yes (+ 1200/user/hour)", "yes", "reader"},
	} {
		routePolicies[k] = v
	}
}
