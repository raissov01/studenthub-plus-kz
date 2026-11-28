package server

// Security review of internal/katutt (official KATU timetables, FEATURE_KATU_TIMETABLE), merged into routePolicies.
func init() {
	for k, v := range map[string]RoutePolicy{
		"GET /api/katu-timetable/catalog":       {"signed-in; public university data (official groups: code, institute, course, programme), the same for everyone, under RLS", "no", "no (no input)", "katu_timetable"},
		"PUT /api/katu-timetable/follow":        {"signed-in (consented; own katu_tt_follow row, RLS); the group must be an official one; alerts stay off unless sent", "yes", "yes", "katu_timetable"},
		"PUT /api/katu-timetable/subgroup":      {"signed-in (consented; own katu_tt_subgroup rows, RLS, at most 60); the group must be an official one; the subgroup is A, B, C, 1-4 or empty", "yes", "yes", "katu_timetable"},
		"GET /api/admin/katu-timetable":         {"admin; import report (runs, page links, problems, counts): no personal data", "no", "no (no input)", "katu_timetable"},
		"POST /api/admin/katu-timetable/import": {"admin; starts one background import (process mutex + one running row in the database)", "yes", "yes", "katu_timetable"},
		"GET /api/cron/katu-timetable":          {"cron (CRON_SECRET)", "no", "no (no input)", "katu_timetable"},
	} {
		routePolicies[k] = v
	}
}
