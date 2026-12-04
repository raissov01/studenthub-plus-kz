package server

// Security review of internal/social (the social feed, FEATURE_SOCIAL_FEED), merged into routePolicies. While
// SOCIAL_FEED_PREVIEW_USERS is set, every /api/social route answers 404 to anyone outside that list.
func init() {
	const read = "SOCIAL_READS_PER_MIN per account (per IP for a visitor)"
	for k, v := range map[string]RoutePolicy{
		"GET /api/social/topics":                  {"anonymous (own follows when signed in)", read, "no (no input)", "social_feed"},
		"GET /api/social/me":                      {"signed-in (own trust level, limits and hint only)", "SOCIAL_READS_PER_MIN per account", "no (no input)", "social_feed"},
		"POST /api/social/topics/{slug}/follow":   {"signed-in", "yes", "yes", "social_feed"},
		"DELETE /api/social/topics/{slug}/follow": {"signed-in", "yes", "yes", "social_feed"},
		"GET /api/social/feed":                    {"anonymous (published posts; own pending posts and own reactions when signed in; no account ids or contacts)", read, "yes", "social_feed"},
		"GET /api/social/posts/{id}":              {"anonymous (published; a pending post: its author and moderators; a removed one: moderators)", read, "yes", "social_feed"},
		"POST /api/social/posts":                  {"signed-in (consented); text caught by the profanity / threat / phone / ИИН filters is held for moderation; 503 while SOCIAL_WRITE_ENABLED=false", "yes (+ SOCIAL_POSTS_PER_DAY per student)", "yes", "social_feed"},
		"DELETE /api/social/posts/{id}":           {"signed-in (author: deleted with its comments and images; moderator: marked removed, audited)", "yes", "yes", "social_feed"},
		"POST /api/social/images":                 {"signed-in (consented, trust level 1+); magic-byte check, re-encoded JPEG without metadata, 5 MB", "yes (+ SOCIAL_IMAGES_PER_HOUR per student)", "yes", "social_feed"},
		"GET /api/social/images/{name}":           {"anonymous (image of a published post); uploader or moderator otherwise", "SOCIAL_IMAGE_READS_PER_MIN per account (per IP for a visitor)", "yes", "social_feed"},
		"POST /api/social/posts/{id}/vote":        {"signed-in (published posts)", "yes", "yes", "social_feed"},
		"POST /api/social/posts/{id}/like":        {"signed-in (published posts)", "yes", "yes", "social_feed"},
		"POST /api/social/posts/{id}/save":        {"signed-in (published posts)", "yes", "yes", "social_feed"},
		"POST /api/social/posts/{id}/poll":        {"signed-in (published posts, one final vote)", "yes", "yes", "social_feed"},
		"POST /api/social/comments/{id}/vote":     {"signed-in (published comments)", "yes", "yes", "social_feed"},
		"POST /api/social/comments/{id}/like":     {"signed-in (published comments)", "yes", "yes", "social_feed"},
		"GET /api/social/posts/{id}/comments":     {"anonymous (published comments; own pending ones when signed in; hidden ones only as a «[deleted]» placeholder)", read, "yes", "social_feed"},
		"POST /api/social/posts/{id}/comments":    {"signed-in (consented); filtered like posts", "yes (+ SOCIAL_COMMENTS_PER_DAY per student)", "yes", "social_feed"},
		"DELETE /api/social/comments/{id}":        {"signed-in (author or moderator)", "yes", "yes", "social_feed"},
		"POST /api/social/report":                 {"signed-in (not the author); counted reporters (account ≥ 7 days, trust-weighted) hide a student item at SOCIAL_REPORTS_HIDE, one urgent report at once only from a TL1+ reporter whose last 3 decided reports were not all rejected; channel posts are only flagged", "yes (+ SOCIAL_REPORTS_PER_DAY per student)", "yes", "social_feed"},
		"POST /api/social/appeal":                 {"signed-in (the author of an item a moderator removed or reports hid; once per item)", "yes", "yes", "social_feed"},
		"GET /api/social/mutes":                   {"signed-in (own mutes only; a muted student is shown by name, never by account id)", read, "no (no input)", "social_feed"},
		"POST /api/social/mutes":                  {"signed-in; the author of a published post or comment, not your own; at most 500 per student", "yes", "yes", "social_feed"},
		"DELETE /api/social/mutes":                {"signed-in (own mutes only)", "yes", "yes", "social_feed"},
		// «Сен үшін» (FEATURE_SOCIAL_REC on top of FEATURE_SOCIAL_FEED; docs/SOCIAL_REC.md): 404 while either is off
		"POST /api/social/impressions":                  {"signed-in, not blocked (own impressions only; another student's feed session is refused; position, source and reason come from the server's feed session; nothing stored with personalization off)", "own budget: SOCIAL_IMPRESSIONS_PER_MIN per student (not RATE_WRITE_PER_MIN, not per IP) + SOCIAL_IMPRESSIONS_PER_DAY rows", "yes", "social_feed"},
		"POST /api/social/posts/{id}/hide":              {"signed-in (published posts; «not interested» for the own personalized tab)", "yes", "yes", "social_feed"},
		"DELETE /api/social/posts/{id}/hide":            {"signed-in (own mark)", "yes", "yes", "social_feed"},
		"GET /api/social/settings":                      {"signed-in (own personalization switch)", read, "no (no input)", "social_feed"},
		"PUT /api/social/settings":                      {"signed-in (own switch; off deletes own impressions, affinities and feed sessions)", "yes", "yes", "social_feed"},
		"GET /api/cron/social-rec":                      {"cron (CRON_SECRET)", "no", "no (no input)", "social_feed"},
		"GET /api/admin/social/queue":                   {"admin, moderator (admin_grants)", "no", "no (no input)", "social_feed"},
		"POST /api/admin/social/{target}/{id}/decision": {"admin, moderator (admin_grants); not on an own item (own_submission); an admin's removal only by an admin", "yes", "yes", "social_feed"},
		"GET /api/admin/social/appeals":                 {"admin (open or decided appeals; report reasons and notes, never who reported)", "no", "yes", "social_feed"},
		"POST /api/admin/social/appeals/{id}/decision":  {"admin (not on an own item); optional note to the author ≤ 500", "yes", "yes", "social_feed"},
		"GET /api/admin/social/experiment":              {"admin", "no", "yes", "social_feed"},
	} {
		routePolicies[k] = v
	}
}
