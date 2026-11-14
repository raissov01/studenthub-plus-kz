package server

// Security review of internal/verify (verified student status, student card), merged into routePolicies.
var verifyPolicies = map[string]RoutePolicy{
	"GET /api/me/verification":                  {"signed-in (own row, RLS)", "no", "no (no input)", "verify"},
	"POST /api/me/verification/email":           {"signed-in (consented); address must be in the university's domain list; one live verification per address", "yes (+ 5 codes/user/hour, 3/address/hour, 60 s between codes)", "yes", "verify"},
	"POST /api/me/verification/email/confirm":   {"signed-in (own code; HMAC-stored, 15 min, 5 wrong tries delete it)", "yes (+ 10/user/10 min)", "yes", "verify"},
	"POST /api/me/verification/request":         {"signed-in (consented); one live request", "yes (+ 5/user/day)", "yes", "verify"},
	"POST /api/me/verification/request/photo":   {"signed-in (own pending request); magic bytes, re-encoded JPEG, private, deleted after the decision", "yes (+ 10/user/hour)", "yes", "verify"},
	"DELETE /api/me/verification/request":       {"signed-in (own pending request)", "yes", "no (no input)", "verify"},
	"GET /api/console/verifications":            {"admin (all); university_staff (bound university)", "no", "yes", "verify"},
	"GET /api/console/verifications/{id}/photo": {"admin; university_staff (bound university); never a starosta; not the own request; no-store, sandbox CSP", "no", "yes", "verify"},
	"POST /api/console/verifications/{id}":      {"reviewer: admin; university_staff (bound university); a verified starosta for their group's members (same university, 60/semester, method starosta); not the own request; audited", "yes", "yes", "verify"},
	"GET /api/card/token":                       {"signed-in (consented; own card, HMAC token for a 30 s window)", "no", "no (no input)", "verify"},
	"POST /api/card/check":                      {"anonymous (partner / organizer); first name + initial, university, verified flag only", "yes (+ 30/IP/min, 20/card/min)", "yes", "verify"},
}

func init() {
	for k, v := range verifyPolicies {
		routePolicies[k] = v
	}
}
