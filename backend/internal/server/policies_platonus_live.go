package server

// Security review of internal/platonus/live, merged into routePolicies. Every route sits behind
// FEATURE_PLATONUS_LOGIN + FEATURE_PLATONUS_IMPORT and answers 503 without PLATONUS_SESSION_KEY.
func init() {
	for k, v := range map[string]RoutePolicy{
		"GET /api/me/platonus/data":                  {"signed-in (own cached Platonus data, RLS; also while the link is expired)", "no", "no (no input)", "platonus"},
		"POST /api/me/platonus/sync":                 {"signed-in with an active Platonus link; runs in the background, one run per student at a time", "yes (+ 1/user/10 min)", "no (no input)", "platonus"},
		"GET /api/me/platonus/certificates":          {"signed-in (own Platonus applications; read live at most once per 20 s, the stored copy otherwise or when Platonus fails)", "yes (live read 1/user/20 s)", "no (no input)", "platonus"},
		"POST /api/me/platonus/certificates":         {"signed-in (consented) with an active Platonus link and a KATU institute in the profile; requires confirm:true; one request per student at a time (session advisory lock, 2-min in-flight block, optional Idempotency-Key replay); one Platonus create per request, never retried, detached from the client connection; service from Platonus before the profile; audited without the organisation name", "yes (+ 3/user/24 h)", "yes (languages 1-3, region id, verified org type, org name 1-200)", "platonus"},
		"GET /api/me/platonus/certificates/{id}/pdf": {"signed-in (the id must be in the caller's own application list, certificate services 72-78 only; read with the student's own Platonus session); streamed, never stored", "yes (10/user/10 min)", "yes (id, lang)", "platonus"},
		"GET /api/me/platonus/regions":               {"signed-in with an active Platonus link (proxy to Platonus CATO search)", "yes (30/user/min)", "yes (q 2-60 chars)", "platonus"},
		"GET /api/me/platonus/gradebook":             {"signed-in (own Platonus gradebook of another term, read with the student's own session; cached per term)", "yes (live read 1/user/20 s, the stored copy otherwise)", "yes (year 2000-2100, term 1|2|-1|-2)", "platonus"},
		"GET /api/me/platonus/services":              {"signed-in (the allowlisted ЦОО services with tiers; the denied ones only as names)", "no", "no (no input)", "platonus"},
		"GET /api/cron/platonus":                     {"cron (CRON_SECRET); one run at a time (advisory lock), 4-min deadline, stops after 3 students in a row find Platonus down", "no", "yes", "platonus"},
	} {
		routePolicies[k] = v
	}
}
