package server

// Security review of internal/coworking (coworking seat booking, FEATURE_COWORKING, docs/COWORKING.md), merged into
// routePolicies. No response to a student or an anonymous caller names a booker: busy slots carry only times, state
// and «mine» for the caller's own row. Overlaps and the daily limit are database constraints.
func init() {
	for k, v := range map[string]RoutePolicy{
		"GET /api/coworking/spaces":                      {"anonymous (active spaces; seat counts only)", "no", "no (no input)", "coworking"},
		"GET /api/coworking/spaces/{slug}":               {"anonymous (active seats and busy times, never a booker; «mine» on own rows when signed in)", "no", "yes (date window)", "coworking"},
		"POST /api/coworking/bookings":                   {"signed-in (consented); one active booking and at most 3 created per Almaty day, none after a no-show that day; seat overlap refused by an exclusion constraint", "yes (+ COWORKING_WRITES_PER_HOUR per student)", "yes", "coworking"},
		"GET /api/coworking/bookings/mine":               {"signed-in (own rows, RLS)", "no", "no (no input)", "coworking"},
		"DELETE /api/coworking/bookings/{id}":            {"signed-in (own booking, RLS; another's is 404)", "yes (+ COWORKING_WRITES_PER_HOUR per student)", "yes", "coworking"},
		"GET /api/coworking/seat/{token}":                {"anonymous (128-bit sticker token; seat state and busy times, never a booker; own booking when signed in)", "COWORKING_QR_PER_MIN per IP", "yes (token shape)", "coworking"},
		"POST /api/coworking/seat/{token}/check-in":      {"signed-in (own booking on that seat today, scoped by user_id; seat row locked)", "yes (+ COWORKING_WRITES_PER_HOUR per student)", "yes (token shape)", "coworking"},
		"GET /api/admin/coworking/spaces":                {"admin", "no", "no (no input)", "coworking"},
		"POST /api/admin/coworking/spaces":               {"admin", "yes", "yes", "coworking"},
		"PUT /api/admin/coworking/spaces/{id}":           {"admin", "yes", "yes", "coworking"},
		"DELETE /api/admin/coworking/spaces/{id}":        {"admin", "yes", "yes", "coworking"},
		"POST /api/admin/coworking/spaces/{id}/seats":    {"admin", "yes", "yes", "coworking"},
		"PUT /api/admin/coworking/seats/{id}":            {"admin", "yes", "yes", "coworking"},
		"DELETE /api/admin/coworking/seats/{id}":         {"admin", "yes", "yes", "coworking"},
		"POST /api/admin/coworking/seats/{id}/rotate-qr": {"admin", "yes", "yes", "coworking"},
		"GET /api/admin/coworking/bookings":              {"admin", "no", "yes", "coworking"},
		"POST /api/admin/coworking/bookings/{id}/cancel": {"admin", "yes", "yes", "coworking"},
	} {
		routePolicies[k] = v
	}
}
