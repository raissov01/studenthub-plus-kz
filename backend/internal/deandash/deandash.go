// Package deandash is the university / dean's office dashboard (FEATURE_DEANDASH, off unless set; sold to the
// university, docs/DEANDASH.md): engagement, study groups, student voice and careers for one university, as
// aggregates only. Every head count goes through Cell (1–4 → "< 5"), shares through Pair (hidden when the part,
// the whole or the rest is 1–4), breakdowns through Breakdown (small groups folded into "other" until nothing
// can be recovered by subtraction), medians need 5 values. No names, no per-student rows, no feedback text.
// university_staff see their bound university only; admins any.
package deandash

import (
	"context"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/univoice"
)

// Feature is the switch name (FEATURE_DEANDASH, off unless set).
const Feature = "deandash"

// Now is the clock (tests move it).
var Now = time.Now

const (
	defaultWeeks = 8
	minWeeks     = 4
	maxWeeks     = 26
)

// Routes wires the dashboard and its CSV.
func Routes(mux httpx.Router) {
	h := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, features.RequireFunc(Feature, fn)) }
	h("GET /api/console/university/dashboard", auth.Need(get))
	h("GET /api/console/university/dashboard.csv", auth.Need(getCSV))
}

// Week is one Asia/Almaty week (Monday 00:00 – Sunday 24:00).
type Week struct {
	Start         string `json:"start"` // Monday, YYYY-MM-DD
	Partial       bool   `json:"partial"`
	Active        Cell   `json:"active"`
	Planners      Cell   `json:"planners"` // Weekly Planning Students
	NewStudents   Cell   `json:"newStudents"`
	Groups        Cell   `json:"groups"`        // study groups created
	Announcements Cell   `json:"announcements"` // starosta announcements
	Applications  Cell   `json:"applications"`
}

type Engagement struct {
	Active      Pair  `json:"active"`   // students active at least once in the period / students
	Planners    Pair  `json:"planners"` // students with a planning action in the period / students
	NewStudents Cell  `json:"newStudents"`
	Day1        Pair  `json:"day1"` // new students back the next day / new students old enough
	Day7        Pair  `json:"day7"`
	ByFaculty   []Row `json:"byFaculty"`
	ByCourse    []Row `json:"byCourse"`
}

type Groups struct {
	Total            Cell     `json:"total"`
	Created          Cell     `json:"created"`
	WithTimetable    Pair     `json:"withTimetable"`
	Announcements    Cell     `json:"announcements"`
	AnnouncementsAvg *float64 `json:"announcementsPerWeek"` // null under 5 announcements
	Members          Pair     `json:"members"`              // students in a study group / students
	Verified         Pair     `json:"verified"`             // verified students / students
}

type DocReq struct {
	Open             Cell     `json:"open"`  // requested + in progress
	Ready            Cell     `json:"ready"` // waiting for pickup
	Collected        Cell     `json:"collected"`
	Rejected         Cell     `json:"rejected"`
	MedianHoursReady *float64 `json:"medianHoursToReady"`
}

type Survey struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Responses Pair   `json:"responses"` // responses / students in the audience
}

type Feedback struct {
	Tickets           Cell     `json:"tickets"`
	OnTime            Pair     `json:"onTime"` // first reply within the recipient's SLA / tickets whose SLA has run or were answered
	Overdue           Cell     `json:"overdue"`
	MedianHoursReply  *float64 `json:"medianHoursToReply"`
	WellbeingRequests Cell     `json:"wellbeingRequests"`
}

type Voice struct {
	Surveys   []Survey `json:"surveys"`
	Responses Pair     `json:"responses"`
	Feedback  Feedback `json:"feedback"`
}

type Careers struct {
	Applications Cell `json:"applications"`
	Applicants   Cell `json:"applicants"`
	Responded14  Pair `json:"responded14"` // employer answered within 14 days / applications at least 14 days old
	FairVisits   Cell `json:"fairVisits"`
	FairVisitors Cell `json:"fairVisitors"`
}

// Dashboard is the whole response.
type Dashboard struct {
	University   string     `json:"university"`
	Universities []string   `json:"universities,omitempty"` // admins: the universities they can pick
	Weeks        int        `json:"weeks"`
	From         string     `json:"from"`  // Monday of the first week
	Today        string     `json:"today"` // Almaty date
	MinGroup     int        `json:"minGroup"`
	Students     Cell       `json:"students"`
	Weekly       []Week     `json:"weekly"`
	Engagement   Engagement `json:"engagement"`
	Groups       Groups     `json:"groups"`
	DocReq       *DocReq    `json:"docreq"` // null while FEATURE_DOCREQ is off
	Voice        Voice      `json:"voice"`
	Careers      Careers    `json:"careers"`
}

var msgWeeks = httpx.Msg{KK: "Апта саны 4–26 аралығында болуы керек.", RU: "Число недель должно быть от 4 до 26."}

// request reads the scope and the window; it has answered when ok is false.
func request(w http.ResponseWriter, r *http.Request, u *auth.User) (univ string, list []string, weeks int, ok bool) {
	if a, _ := ratelimit.Allow(r.Context(), "dean:"+strconv.FormatInt(u.ID, 10), 60, time.Minute); !a {
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
		return "", nil, 0, false
	}
	sc, ok := univoice.StaffScope(w, r, u)
	if !ok {
		return "", nil, 0, false
	}
	q := r.URL.Query()
	weeks = defaultWeeks
	if s := q.Get("weeks"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < minWeeks || n > maxWeeks {
			univoice.Bad(w, r, "bad_weeks", msgWeeks)
			return "", nil, 0, false
		}
		weeks = n
	}
	want := strings.TrimSpace(q.Get("university"))
	if len([]rune(want)) > 160 || strings.IndexFunc(want, unicode.IsControl) >= 0 {
		univoice.Bad(w, r, "bad_university", httpx.MsgBad)
		return "", nil, 0, false
	}
	if !sc.Admin {
		if want != "" && want != sc.University {
			httpx.Error(w, r, http.StatusForbidden, "forbidden", httpx.MsgForbid)
			return "", nil, 0, false
		}
		return sc.University, nil, weeks, true
	}
	list, err := universities(r.Context())
	if err != nil {
		internal(w, r, "universities", err)
		return "", nil, 0, false
	}
	if want == "" && len(list) > 0 {
		want = list[0]
	}
	return want, list, weeks, true
}

// universities: where students or staff are, the largest first (admins pick one).
func universities(ctx context.Context) ([]string, error) {
	out := []string{}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select university from (
				select university, count(*) n from users where university is not null and university <> '' and deleted_at is null
					and role in ('student', 'ambassador') group by 1
				union all select university, 0 from university_staff) x
			group by 1 order by sum(n) desc, 1 limit 300`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				return err
			}
			out = append(out, s)
		}
		return rows.Err()
	})
	return out, err
}

func internal(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("deandash: %s: %v", what, err)
	httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
}

func get(w http.ResponseWriter, r *http.Request, u *auth.User) {
	univ, list, weeks, ok := request(w, r, u)
	if !ok {
		return
	}
	d, err := Compute(r.Context(), univ, weeks, Now())
	if err != nil {
		internal(w, r, "compute", err)
		return
	}
	d.Universities = list
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.JSON(w, http.StatusOK, d)
}
