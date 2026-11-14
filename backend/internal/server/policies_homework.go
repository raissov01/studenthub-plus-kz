package server

// Security review of quiz homework (internal/quiz/homework.go), the starosta verifier (internal/groups/verifyreq.go,
// internal/verify revoke) and group announcement polls (internal/groups/polls.go), merged into routePolicies.
var homeworkPolicies = map[string]RoutePolicy{
	"POST /api/quiz/quizzes/{id}/homework":        {"quiz owner (consented, RLS); for a group only its starosta (RLS app_is_group_starosta); group members notified once (notify key)", "yes (+ 20/owner/day)", "yes", "quiz+quizhw"},
	"GET /api/quiz/homework/mine":                 {"signed-in (RLS: own, own groups', opened links)", "no", "no (no input)", "quiz+quizhw"},
	"GET /api/quiz/homework/{id}/report":          {"homework owner (RLS); aggregates only, no student's answers", "no", "yes", "quiz+quizhw"},
	"DELETE /api/quiz/homework/{id}":              {"homework owner (RLS)", "yes", "yes", "quiz+quizhw"},
	"GET /api/quiz/hw/{code}":                     {"owner; group member (group homework) or any signed-in student (link); questions without keys", "no", "yes", "quiz+quizhw"},
	"POST /api/quiz/hw/{code}/join":               {"signed-in (consented); link homework only adds a taker row", "yes", "yes", "quiz+quizhw"},
	"POST /api/quiz/hw/{code}/attempts":           {"group member / link taker (consented), not the owner; before the deadline; attempts limit under an advisory lock; result without keys", "yes", "yes", "quiz+quizhw"},
	"POST /api/groups/{id}/broadcasts/{bid}/vote": {"group member (RLS app_is_group_member); one final vote (primary key); before closing", "yes", "yes", "groups"},
	"GET /api/groups/{id}/verifications":          {"group starosta (RLS role check); members' pending requests (no photo) only when the starosta is verified for the group's university", "no", "yes", "groups+verify"},
	"POST /api/console/verifications/{id}/revoke": {"admin; audited; student notified", "yes", "yes", "verify"},
}

func init() {
	for k, v := range homeworkPolicies {
		routePolicies[k] = v
	}
}
