package server

// Security review of internal/social (the social feed, FEATURE_SOCIAL_FEED), merged into routePolicies. While
// SOCIAL_FEED_PREVIEW_USERS is set, every /api/social route answers 404 to anyone outside that list.
func init() {
	const read = "SOCIAL_READS_PER_MIN per account (per IP for a visitor)"
	for k, v := range map[string]RoutePolicy{
		"GET /api/social/topics":                        {"anonymous (own follows when signed in)", read, "no (no input)", "social_feed"},
		"GET /api/social/me":                            {"signed-in (own trust level, limits and hint only)", "SOCIAL_READS_PER_MIN per account", "no (no input)", "social_feed"},
		"POST /api/social/topics/{slug}/follow":         {"signed-in", "yes", "yes", "social_feed"},
		"DELETE /api/social/topics/{slug}/follow":       {"signed-in", "yes", "yes", "social_feed"},
		"GET /api/social/feed":                          {"anonymous (published posts; own pending posts and own reactions when signed in; no account ids or contacts)", read, "yes", "social_feed"},
		"GET /api/social/posts/{id}":                    {"anonymous (published; a pending post: its author and moderators; a removed one: moderators)", read, "yes", "social_feed"},
		"POST /api/social/posts":                        {"signed-in (consented); text caught by the profanity / threat filters is held for moderation", "yes (+ SOCIAL_POSTS_PER_DAY per student)", "yes", "social_feed"},
		"DELETE /api/social/posts/{id}":                 {"signed-in (author: deleted with its comments and images; moderator: marked removed, audited)", "yes", "yes", "social_feed"},
		"POST /api/social/images":                       {"signed-in (consented); magic-byte check, re-encoded JPEG without metadata, 5 MB", "yes (+ SOCIAL_IMAGES_PER_HOUR per student)", "yes", "social_feed"},
		"GET /api/social/images/{name}":                 {"anonymous (image of a published post); uploader or moderator otherwise", "SOCIAL_IMAGE_READS_PER_MIN per account (per IP for a visitor)", "yes", "social_feed"},
		"POST /api/social/posts/{id}/vote":              {"signed-in (published posts)", "yes", "yes", "social_feed"},
		"POST /api/social/posts/{id}/like":              {"signed-in (published posts)", "yes", "yes", "social_feed"},
		"POST /api/social/posts/{id}/save":              {"signed-in (published posts)", "yes", "yes", "social_feed"},
		"POST /api/social/posts/{id}/poll":              {"signed-in (published posts, one final vote)", "yes", "yes", "social_feed"},
		"POST /api/social/comments/{id}/vote":           {"signed-in (published comments)", "yes", "yes", "social_feed"},
		"POST /api/social/comments/{id}/like":           {"signed-in (published comments)", "yes", "yes", "social_feed"},
		"GET /api/social/posts/{id}/comments":           {"anonymous (published comments; own pending ones when signed in; hidden ones only as a «[deleted]» placeholder)", read, "yes", "social_feed"},
		"POST /api/social/posts/{id}/comments":          {"signed-in (consented); filtered like posts", "yes (+ SOCIAL_COMMENTS_PER_DAY per student)", "yes", "social_feed"},
		"DELETE /api/social/comments/{id}":              {"signed-in (author or moderator)", "yes", "yes", "social_feed"},
		"POST /api/social/report":                       {"signed-in (not the author); SOCIAL_REPORTS_HIDE distinct reporters hide the item", "yes (+ SOCIAL_REPORTS_PER_DAY per student)", "yes", "social_feed"},
		"GET /api/social/mutes":                         {"signed-in (own mutes only; a muted student is shown by name, never by account id)", read, "no (no input)", "social_feed"},
		"POST /api/social/mutes":                        {"signed-in; the author of a published post or comment, not your own; at most 500 per student", "yes", "yes", "social_feed"},
		"DELETE /api/social/mutes":                      {"signed-in (own mutes only)", "yes", "yes", "social_feed"},
		"GET /api/admin/social/queue":                   {"admin, moderator (admin_grants)", "no", "no (no input)", "social_feed"},
		"POST /api/admin/social/{target}/{id}/decision": {"admin, moderator (admin_grants)", "yes", "yes", "social_feed"},
		"GET /api/admin/social/experiment":              {"admin", "no", "yes", "social_feed"},
	} {
		routePolicies[k] = v
	}
}
