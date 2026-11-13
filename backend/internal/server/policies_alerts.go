package server

// Security review of internal/alerts (saved searches) and internal/docreq (справка requests), merged into
// routePolicies.
func init() {
	for k, v := range map[string]RoutePolicy{
		"GET /api/me/saved-searches":         {"signed-in (own rows, RLS)", "no", "no (no input)", "alerts"},
		"POST /api/me/saved-searches":        {"signed-in (consented); at most 10 per account, no duplicates", "yes (+ 30/user/hour)", "yes", "alerts"},
		"PATCH /api/me/saved-searches/{id}":  {"signed-in (own row, RLS)", "yes", "yes", "alerts"},
		"DELETE /api/me/saved-searches/{id}": {"signed-in (own row, RLS)", "yes", "yes", "alerts"},

		"GET /api/me/doc-requests":              {"signed-in (own rows, RLS)", "no", "no (no input)", "docreq"},
		"POST /api/me/doc-requests":             {"signed-in student (consented) of the profile's university; verified while FEATURE_VERIFY is on", "yes (+ 5/user/day)", "yes", "docreq"},
		"POST /api/me/doc-requests/{id}/cancel": {"signed-in (own request, only while requested)", "yes", "yes", "docreq"},
		"GET /api/console/doc-requests":         {"admin (all); university_staff (bound university)", "no", "yes", "docreq"},
		"POST /api/console/doc-requests/{id}":   {"admin; university_staff (bound university; another university's request is 404); not the own request; audited", "yes", "yes", "docreq"},
		"GET /api/console/doc-types":            {"admin (any university); university_staff (bound university)", "no", "yes", "docreq"},
		"PUT /api/console/doc-types":            {"admin (any university); university_staff (bound university); audited", "yes", "yes", "docreq"},
	} {
		routePolicies[k] = v
	}
}
