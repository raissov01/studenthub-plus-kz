package deandash

import (
	"encoding/csv"
	"net/http"
	"strconv"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
)

func fmtF(f *float64) string {
	if f == nil {
		return Hidden
	}
	return strconv.FormatFloat(*f, 'f', 1, 64)
}

// safe neutralizes spreadsheet formula injection in staff-written text (survey titles, faculty names).
func safe(s string) string {
	if s != "" && (s[0] == '=' || s[0] == '+' || s[0] == '-' || s[0] == '@' || s[0] == '\t' || s[0] == '\r') {
		return "'" + s
	}
	return s
}

// Rows is the CSV: section, metric, key, value, of, rate — the same aggregates as the JSON, never a row per student.
func Rows(d Dashboard) [][]string {
	out := [][]string{{"section", "metric", "key", "value", "of", "rate_percent"}}
	add := func(sec, metric, key string, c Cell) {
		out = append(out, []string{sec, metric, safe(key), c.String(), "", ""})
	}
	addP := func(sec, metric, key string, p Pair) {
		out = append(out, []string{sec, metric, safe(key), p.Num.String(), p.Den.String(), p.RateString()})
	}
	out = append(out, []string{"meta", "university", "", safe(d.University), "", ""},
		[]string{"meta", "from", "", d.From, "", ""}, []string{"meta", "today", "", d.Today, "", ""},
		[]string{"meta", "weeks", "", strconv.Itoa(d.Weeks), "", ""}, []string{"meta", "min_group", "", strconv.Itoa(d.MinGroup), "", ""})
	add("engagement", "students", "", d.Students)
	for _, w := range d.Weekly {
		k := w.Start
		if w.Partial {
			k += " (partial)"
		}
		add("weekly", "active_students", k, w.Active)
		add("weekly", "weekly_planning_students", k, w.Planners)
		add("weekly", "new_students", k, w.NewStudents)
		add("weekly", "groups_created", k, w.Groups)
		add("weekly", "starosta_announcements", k, w.Announcements)
		add("weekly", "applications", k, w.Applications)
	}
	e := d.Engagement
	addP("engagement", "active_in_period", "", e.Active)
	addP("engagement", "planning_in_period", "", e.Planners)
	add("engagement", "new_students", "", e.NewStudents)
	addP("engagement", "retention_d1", "", e.Day1)
	addP("engagement", "retention_d7", "", e.Day7)
	for _, r := range e.ByFaculty {
		add("faculty", "students", r.Key, r.Students)
		add("faculty", "active", r.Key, r.Active)
		add("faculty", "planning", r.Key, r.Planners)
	}
	for _, r := range e.ByCourse {
		add("course", "students", r.Key, r.Students)
		add("course", "active", r.Key, r.Active)
		add("course", "planning", r.Key, r.Planners)
	}
	g := d.Groups
	add("groups", "total", "", g.Total)
	add("groups", "created_in_period", "", g.Created)
	addP("groups", "with_timetable", "", g.WithTimetable)
	add("groups", "starosta_announcements", "", g.Announcements)
	out = append(out, []string{"groups", "announcements_per_week", "", fmtF(g.AnnouncementsAvg), "", ""})
	addP("groups", "students_in_groups", "", g.Members)
	addP("groups", "verified_students", "", g.Verified)
	if q := d.DocReq; q != nil {
		add("docreq", "open", "", q.Open)
		add("docreq", "ready", "", q.Ready)
		add("docreq", "collected_in_period", "", q.Collected)
		add("docreq", "rejected_in_period", "", q.Rejected)
		out = append(out, []string{"docreq", "median_hours_to_ready", "", fmtF(q.MedianHoursReady), "", ""})
	}
	for _, s := range d.Voice.Surveys {
		addP("surveys", "responses", "#"+strconv.FormatInt(s.ID, 10)+" "+s.Title, s.Responses)
	}
	addP("surveys", "responses_total", "", d.Voice.Responses)
	f := d.Voice.Feedback
	add("feedback", "tickets", "", f.Tickets)
	addP("feedback", "first_reply_within_sla", "", f.OnTime)
	add("feedback", "overdue_now", "", f.Overdue)
	out = append(out, []string{"feedback", "median_hours_to_reply", "", fmtF(f.MedianHoursReply), "", ""})
	add("wellbeing", "requests", "", f.WellbeingRequests)
	c := d.Careers
	add("careers", "applications", "", c.Applications)
	add("careers", "applicants", "", c.Applicants)
	addP("careers", "employer_response_14d", "", c.Responded14)
	add("careers", "fair_visits", "", c.FairVisits)
	add("careers", "fair_visitors", "", c.FairVisitors)
	return out
}

func getCSV(w http.ResponseWriter, r *http.Request, u *auth.User) {
	univ, _, weeks, ok := request(w, r, u)
	if !ok {
		return
	}
	d, err := Compute(r.Context(), univ, weeks, Now())
	if err != nil {
		internal(w, r, "csv", err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="university-dashboard.csv"`)
	w.Header().Set("Cache-Control", "private, no-store")
	c := csv.NewWriter(w)
	_ = c.WriteAll(Rows(d))
}
