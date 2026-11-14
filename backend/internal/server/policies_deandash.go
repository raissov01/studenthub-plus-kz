package server

// Security review of internal/deandash (university dashboard), merged into routePolicies.
func init() {
	for k, v := range map[string]RoutePolicy{
		"GET /api/console/university/dashboard":     {"admin (any university); university_staff (bound university only, another is 403); aggregates only, cells under 5 hidden", "yes (60/user/min)", "yes", "deandash"},
		"GET /api/console/university/dashboard.csv": {"admin (any university); university_staff (bound university only, another is 403); the same aggregates, no row per student", "yes (60/user/min)", "yes", "deandash"},
	} {
		routePolicies[k] = v
	}
}
