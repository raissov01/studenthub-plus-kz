package server

// Security review of internal/campusmap («Қате бар» on the campus map), merged into routePolicies.
func init() {
	for k, v := range map[string]RoutePolicy{
		"POST /api/campus-map/reports": {"signed-in (consented, not an employer); building/place id by shape, reason from a fixed list, text ≤ 300; queued for moderation (kind campus_map_fix)", "yes (+ CAMPUS_MAP_REPORTS_PER_DAY per student per Almaty day)", "yes", "—"},
		"GET /api/campus-map/fixes":    {"anonymous (approved corrections only: no reporter, no report text)", "no", "no (no input)", "—"},
	} {
		routePolicies[k] = v
	}
}
