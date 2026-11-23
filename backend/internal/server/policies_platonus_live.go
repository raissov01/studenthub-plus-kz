package server

// Security review of internal/platonus/live, merged into routePolicies. Every route sits behind
// FEATURE_PLATONUS_LOGIN + FEATURE_PLATONUS_IMPORT and answers 503 without PLATONUS_SESSION_KEY.
func init() {
	for k, v := range map[string]RoutePolicy{
		"GET /api/me/platonus/data":                  {"signed-in (own cached Platonus data, RLS; also while the link is expired)", "no", "no (no input)", "platonus"},
		"POST /api/me/platonus/sync":                 {"signed-in with an active Platonus link; runs in the background, one run per student at a time", "yes (+ 1/user/10 min)", "no (no input)", "platonus"},
		"GET /api/me/platonus/certificates":          {"signed-in (own Platonus applications, read live; cached copy when Platonus fails)", "no", "no (no input)", "platonus"},
		"POST /api/me/platonus/certificates":         {"signed-in (consented) with an active Platonus link and a KATU institute in the profile; requires confirm:true; one Platonus create per request, never retried; audited without the organisation name", "yes (+ 3/user/24 h)", "yes (languages 1-3, region id, verified org type, org name 1-200)", "platonus"},
		"GET /api/me/platonus/certificates/{id}/pdf": {"signed-in (the application is read with the student's own Platonus session; certificate services 72-78 only); streamed, never stored", "no", "yes (id, lang)", "platonus"},
		"GET /api/me/platonus/regions":               {"signed-in with an active Platonus link (proxy to Platonus CATO search)", "yes (30/user/min)", "yes (q 2-60 chars)", "platonus"},
		"GET /api/cron/platonus":                     {"cron (CRON_SECRET)", "no", "yes", "platonus"},
	} {
		routePolicies[k] = v
	}
}
