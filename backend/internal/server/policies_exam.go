package server

// Security review of the exam simulators (internal/exam, docs/exam-sim.md), merged into routePolicies.
// Keys never reach a student before the attempt is finished; module content only after its run started (RLS
// app_exam_module_open); response writes run under RLS app_exam_run_writable (deadline + offline grace).
var examPolicies = map[string]RoutePolicy{
	"GET /api/exam/catalog":                             {"anonymous (own badges when signed in); published forms of live exams", "no", "yes", "examsim"},
	"GET /api/exam/forms/{id}":                          {"anonymous (own attempts when signed in); published forms of live exams, admin for drafts", "no", "yes", "examsim"},
	"POST /api/exam/forms/{id}/attempts":                {"signed-in (consented); published form of a live exam; one open attempt per form", "yes (+ 10/user/day)", "yes", "examsim"},
	"GET /api/exam/attempts":                            {"signed-in; own attempts only", "no", "yes", "examsim"},
	"GET /api/exam/attempts/{id}":                       {"attempt owner; runs lazy expiry; content of the active run only (RLS), no keys", "no", "yes", "examsim"},
	"POST /api/exam/attempts/{id}/takeover":             {"attempt owner; open attempt; logged event", "yes", "yes", "examsim"},
	"PATCH /api/exam/attempts/{id}/settings":            {"attempt owner, active tab session", "yes", "yes", "examsim"},
	"POST /api/exam/attempts/{id}/abandon":              {"attempt owner, active tab session", "yes", "yes", "examsim"},
	"POST /api/exam/runs/{runId}/start":                 {"attempt owner, active tab session; earlier runs done, break over; idempotent; content without keys", "own per-user 120/min (exam.runnerWrite, no IP bucket)", "yes", "examsim"},
	"GET /api/exam/runs/{runId}/content":                {"attempt owner; started run only; no keys", "no", "yes", "examsim"},
	"POST /api/exam/attempts/{id}/sync":                 {"attempt owner, active tab session; writes under RLS before writable_until; idempotent by seq", "own per-user 120/min (exam.runnerWrite, no IP bucket)", "yes", "examsim"},
	"POST /api/exam/runs/{runId}/submit":                {"attempt owner, active tab session; idempotent; no correctness in the response", "own per-user 120/min (exam.runnerWrite, no IP bucket)", "yes", "examsim"},
	"POST /api/exam/attempts/{id}/finish":               {"attempt owner, active tab session; idempotent", "yes", "yes", "examsim"},
	"GET /api/exam/attempts/{id}/result":                {"attempt owner or admin; finished attempts only (403 not_finished)", "no", "yes", "examsim"},
	"GET /api/exam/attempts/{id}/review":                {"attempt owner or admin; keys only after the attempt is finished", "no", "yes", "examsim"},
	"GET /api/exam/attempts/{id}/review/items/{itemId}": {"attempt owner or admin; finished attempt; item of this attempt only", "no", "yes", "examsim"},
	"GET /api/admin/exam/forms":                         {"admin (role + RLS app_is_site_admin)", "no", "yes", "examsim"},
	"POST /api/admin/exam/imports":                      {"admin (RLS); bundle ≤ 64 MB, strict JSON, validated before any write; items start unchecked", "yes", "yes", "examsim"},
	"GET /api/admin/exam/imports/{id}":                  {"admin (RLS)", "no", "yes", "examsim"},
	"GET /api/admin/exam/forms/{id}":                    {"admin (RLS); includes keys", "no", "yes", "examsim"},
	"GET /api/admin/exam/forms/{id}/items":              {"admin (RLS); key-check queue with keys", "no", "yes", "examsim"},
	"PATCH /api/admin/exam/items/{id}":                  {"admin (RLS); draft forms only (frozen trigger); optimistic updated_at; audited", "yes", "yes", "examsim"},
	"POST /api/admin/exam/items/{id}/key-check":         {"admin (RLS); draft forms only; audited (exam_item_reviews)", "yes", "yes", "examsim"},
	"POST /api/admin/exam/items/{id}/flag":              {"admin (RLS); audited", "yes", "yes", "examsim"},
	"POST /api/admin/exam/forms/{id}/validate":          {"admin (RLS); read-only dry run", "yes", "yes", "examsim"},
	"POST /api/admin/exam/forms/{id}/publish":           {"admin (RLS); DB trigger refuses unless every item is key-checked", "yes", "yes", "examsim"},
	"POST /api/admin/exam/forms/{id}/archive":           {"admin (RLS)", "yes", "yes", "examsim"},
	"POST /api/admin/exam/items/{id}/errata":            {"admin; published items only; audited; rescore job", "yes", "yes", "examsim"},
	"PATCH /api/admin/exams/{code}":                     {"admin (RLS); is_live / tools", "yes", "yes", "examsim"},
	"GET /api/cron/exam":                                {"cron (CRON_SECRET)", "no", "yes", "examsim"},
}

func init() {
	for k, v := range examPolicies {
		routePolicies[k] = v
	}
}
