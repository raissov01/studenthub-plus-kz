package server

// Security review of internal/subjectreviews («Пәндерге пікір», FEATURE_SUBJECT_REVIEWS), merged into routePolicies.
func init() {
	for k, v := range map[string]RoutePolicy{
		"GET /api/subject-reviews":         {"signed-in; snapshot aggregates (refreshed after 5 distinct changes, count bucketed) and moderated tips by random key, only from 5 reviews, never an author; own review under RLS", "SUBJECT_REVIEWS_READS_PER_MIN per student", "yes", "subject_reviews"},
		"GET /api/subject-reviews/summary": {"signed-in; bucketed counts and snapshot averages of subjects with 5+ reviews only (≤ 40 codes)", "SUBJECT_REVIEWS_READS_PER_MIN per student", "yes", "subject_reviews"},
		"PUT /api/subject-reviews":         {"signed-in (consented; active Platonus link; the subject in own transcript or gradebook); one per subject; tip filtered (teacher names, personal data, obscenity) and queued for moderation", "yes (+ SUBJECT_REVIEWS_PER_DAY per student)", "yes", "subject_reviews"},
		"DELETE /api/subject-reviews":      {"signed-in (own review only; its queue item and reports go too)", "yes", "yes", "subject_reviews"},
	} {
		routePolicies[k] = v
	}
}
