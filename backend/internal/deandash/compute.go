package deandash

import (
	"context"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
)

// WellbeingKeys are the feedback recipients whose tickets count as wellbeing requests (a university creates a
// recipient with one of these keys for its psychologist). Mood check-ins never leave the device (docs/UNIVOICE.md).
var WellbeingKeys = []string{"wellbeing", "psychologist"}

// head: $1 university, $2 now, $3 weeks. Weeks start on Monday 00:00 Asia/Almaty; win.from_ts is that instant.
// Students: consented, not deleted, role student or ambassador, of the university.
const head = `with p as (
	select ($2::timestamptz at time zone 'Asia/Almaty')::date as today,
	       date_trunc('week', $2::timestamptz at time zone 'Asia/Almaty')::date as wk0),
win as (
	select wk0 - 7 * ($3::int - 1) as from_day, today, wk0,
	       ((wk0 - 7 * ($3::int - 1))::timestamp at time zone 'Asia/Almaty') as from_ts
	from p),
st as (
	select u.id, u.faculty, u.course, (u.created_at at time zone 'Asia/Almaty')::date as joined
	from users u
	where u.university = $1 and u.deleted_at is null and u.consent_at is not null
	  and u.role in ('student', 'ambassador') and u.created_at <= $2)
`

// almatyDay is the Asia/Almaty calendar day of t.
func almatyDay(t time.Time) time.Time {
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		loc = time.FixedZone("Asia/Almaty", 5*3600)
	}
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// WeekStart is the Monday (Asia/Almaty) of the week holding t.
func WeekStart(t time.Time) time.Time {
	d := almatyDay(t)
	return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
}

// Compute builds the dashboard of univ for the `weeks` Almaty weeks ending with the current one.
func Compute(ctx context.Context, univ string, weeks int, now time.Time) (Dashboard, error) {
	wk0 := WeekStart(now)
	d := Dashboard{
		University: univ, Weeks: weeks, MinGroup: K,
		From: wk0.AddDate(0, 0, -7*(weeks-1)).Format(time.DateOnly), Today: almatyDay(now).Format(time.DateOnly),
		Weekly: []Week{}, Voice: Voice{Surveys: []Survey{}},
		Engagement: Engagement{ByFaculty: []Row{}, ByCourse: []Row{}},
	}
	if univ == "" {
		return d, nil
	}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		for _, step := range []func(context.Context, pgx.Tx, string, time.Time, int, *Dashboard) error{
			weekly, engagement, breakdowns, groups, docreq, surveys, feedback, careers,
		} {
			if err := step(ctx, tx, univ, now, weeks, &d); err != nil {
				return err
			}
		}
		return nil
	})
	// weekly cells add up to totals shown elsewhere: keep the difference from isolating 1–4 people
	for _, pick := range []func(*Week) *Cell{
		func(w *Week) *Cell { return &w.NewStudents }, func(w *Week) *Cell { return &w.Groups },
		func(w *Week) *Cell { return &w.Announcements }, func(w *Week) *Cell { return &w.Applications },
	} {
		cells := make([]*Cell, len(d.Weekly))
		for i := range d.Weekly {
			cells[i] = pick(&d.Weekly[i])
		}
		SuppressSeries(cells)
	}
	return d, err
}

func weekly(ctx context.Context, tx pgx.Tx, univ string, now time.Time, weeks int, d *Dashboard) error {
	rows, err := tx.Query(ctx, head+`
select g.d,
	(select count(distinct a.user_id) from user_active_days a join st on st.id = a.user_id where a.day between g.d and g.d + 6 and a.day <= win.today),
	(select count(distinct a.user_id) from user_planning_days a join st on st.id = a.user_id where a.day between g.d and g.d + 6 and a.day <= win.today),
	(select count(*) from st where st.joined between g.d and g.d + 6),
	(select count(*) from study_groups sg where sg.university = $1 and sg.source = 'manual' and sg.created_at <= $2
		and (sg.created_at at time zone 'Asia/Almaty')::date between g.d and g.d + 6),
	(select count(*) from group_broadcasts b join study_groups sg on sg.id = b.group_id where sg.university = $1 and sg.source = 'manual' and b.created_at <= $2
		and (b.created_at at time zone 'Asia/Almaty')::date between g.d and g.d + 6),
	(select count(*) from applications ap join st on st.id = ap.user_id where ap.created_at <= $2
		and (ap.created_at at time zone 'Asia/Almaty')::date between g.d and g.d + 6)
from win, lateral (select gd::date as d from generate_series(win.from_day::timestamp, win.wk0::timestamp, interval '7 days') gd) g
order by g.d`, univ, now, weeks)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var start time.Time
		var a, p, n, g, b, ap int
		if err := rows.Scan(&start, &a, &p, &n, &g, &b, &ap); err != nil {
			return err
		}
		d.Weekly = append(d.Weekly, Week{
			Start: start.Format(time.DateOnly), Active: cell(a), Planners: cell(p), NewStudents: cell(n),
			Groups: cell(g), Announcements: cell(b), Applications: cell(ap),
		})
	}
	if len(d.Weekly) > 0 {
		d.Weekly[len(d.Weekly)-1].Partial = true
	}
	return rows.Err()
}

func engagement(ctx context.Context, tx pgx.Tx, univ string, now time.Time, weeks int, d *Dashboard) error {
	var students, active, planners, joined, e1, r1, e7, r7 int
	// D1/D7: the day after (7 days after) the first day must be over before a new student counts
	err := tx.QueryRow(ctx, head+`
select (select count(*) from st),
	(select count(distinct a.user_id) from user_active_days a join st on st.id = a.user_id where a.day between win.from_day and win.today),
	(select count(distinct a.user_id) from user_planning_days a join st on st.id = a.user_id where a.day between win.from_day and win.today),
	(select count(*) from st where st.joined between win.from_day and win.today),
	(select count(*) from st where st.joined >= win.from_day and st.joined + 1 < win.today),
	(select count(*) from st where st.joined >= win.from_day and st.joined + 1 < win.today
		and exists (select 1 from user_active_days a where a.user_id = st.id and a.day = st.joined + 1)),
	(select count(*) from st where st.joined >= win.from_day and st.joined + 7 < win.today),
	(select count(*) from st where st.joined >= win.from_day and st.joined + 7 < win.today
		and exists (select 1 from user_active_days a where a.user_id = st.id and a.day = st.joined + 7))
from win`, univ, now, weeks).Scan(&students, &active, &planners, &joined, &e1, &r1, &e7, &r7)
	if err != nil {
		return err
	}
	d.Students = cell(students)
	d.Engagement.Active, d.Engagement.Planners = pair(active, students), pair(planners, students)
	d.Engagement.NewStudents = cell(joined)
	d.Engagement.Day1, d.Engagement.Day7 = pair(r1, e1), pair(r7, e7)
	return nil
}

func breakdowns(ctx context.Context, tx pgx.Tx, univ string, now time.Time, weeks int, d *Dashboard) error {
	rows, err := tx.Query(ctx, head+`,
fl as (
	select coalesce(nullif(st.faculty, ''), '—') as fac, coalesce(st.course::text, '—') as course,
		exists (select 1 from user_active_days a where a.user_id = st.id and a.day between win.from_day and win.today) as act,
		exists (select 1 from user_planning_days a where a.user_id = st.id and a.day between win.from_day and win.today) as pl
	from st, win)
select 'f', fac, count(*), count(*) filter (where act), count(*) filter (where pl) from fl group by fac
union all
select 'c', course, count(*), count(*) filter (where act), count(*) filter (where pl) from fl group by course`, univ, now, weeks)
	if err != nil {
		return err
	}
	defer rows.Close()
	fac, course := map[string]counts{}, map[string]counts{}
	for rows.Next() {
		var kind, key string
		var c counts
		if err := rows.Scan(&kind, &key, &c.students, &c.active, &c.planners); err != nil {
			return err
		}
		if kind == "f" {
			fac[key] = c
		} else {
			course[key] = c
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	d.Engagement.ByFaculty, d.Engagement.ByCourse = Breakdown(fac), Breakdown(course)
	return nil
}

func groups(ctx context.Context, tx pgx.Tx, univ string, now time.Time, weeks int, d *Dashboard) error {
	var students, total, created, timetable, ann, members, verified int
	err := tx.QueryRow(ctx, head+`,
gs as (select id, created_at from study_groups where university = $1 and source = 'manual' and created_at <= $2)
select (select count(*) from st),
	(select count(*) from gs),
	(select count(*) from gs where gs.created_at >= win.from_ts),
	(select count(*) from gs where exists (select 1 from group_timetable_entries e where e.group_id = gs.id)),
	(select count(*) from group_broadcasts b join gs on gs.id = b.group_id where b.created_at >= win.from_ts and b.created_at <= $2),
	(select count(*) from st where exists (select 1 from study_group_members m join gs on gs.id = m.group_id where m.user_id = st.id)),
	(select count(*) from st where exists (select 1 from student_verifications v where v.user_id = st.id
		and v.status = 'verified' and (v.expires_at is null or v.expires_at > $2)))
from win`, univ, now, weeks).Scan(&students, &total, &created, &timetable, &ann, &members, &verified)
	if err != nil {
		return err
	}
	g := Groups{Total: cell(total), Created: cell(created), WithTimetable: pair(timetable, total), Announcements: cell(ann),
		Members: pair(members, students), Verified: pair(verified, students)}
	if ann >= K {
		v := math.Round(float64(ann)*10/float64(weeks)) / 10
		g.AnnouncementsAvg = &v
	}
	d.Groups = g
	return nil
}

func docreq(ctx context.Context, tx pgx.Tx, univ string, now time.Time, weeks int, d *Dashboard) error {
	if !features.Enabled("docreq") {
		return nil
	}
	var open, ready, collected, rejected int
	err := tx.QueryRow(ctx, head+`
select count(*) filter (where status in ('requested', 'in_progress')),
	count(*) filter (where status = 'ready'),
	count(*) filter (where status = 'collected' and updated_at >= win.from_ts),
	count(*) filter (where status = 'rejected' and updated_at >= win.from_ts)
from doc_requests, win where university = $1 and created_at <= $2`, univ, now, weeks).Scan(&open, &ready, &collected, &rejected)
	if err != nil {
		return err
	}
	hours, err := floats(ctx, tx, head+`
select extract(epoch from (min(e.at) - r.created_at)) / 3600
from doc_requests r join doc_request_events e on e.request_id = r.id and e.status = 'ready', win
where r.university = $1 and r.created_at >= win.from_ts and e.at <= $2
group by r.id, r.created_at`, univ, now, weeks)
	if err != nil {
		return err
	}
	d.DocReq = &DocReq{Open: cell(open), Ready: cell(ready), Collected: cell(collected), Rejected: cell(rejected), MedianHoursReady: median(hours)}
	return nil
}

func floats(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]float64, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []float64
	for rows.Next() {
		var f float64
		if err := rows.Scan(&f); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// surveys: the latest 20 surveys published or open in the period; the audience is counted the way
// internal/surveys decides who may answer (faculties, courses, groups).
func surveys(ctx context.Context, tx pgx.Tx, univ string, now time.Time, weeks int, d *Dashboard) error {
	rows, err := tx.Query(ctx, head+`
select s.id, s.title, s.status,
	(select count(*) from survey_responses r where r.survey_id = s.id),
	(select count(*) from st join users u on u.id = st.id where
		(jsonb_array_length(coalesce(s.audience->'faculties', '[]')) = 0 or s.audience->'faculties' ? u.faculty)
		and (jsonb_array_length(coalesce(s.audience->'courses', '[]')) = 0 or s.audience->'courses' @> to_jsonb(u.course::int))
		and (jsonb_array_length(coalesce(s.audience->'groups', '[]')) = 0
			or s.audience->'groups' ? (select upper(w.study_group) from points_wallets w where w.user_id = u.id)))
from surveys s, win
where s.university = $1 and s.status in ('published', 'closed') and coalesce(s.published_at, s.created_at) <= $2
	and (s.closes_at is null or s.closes_at >= win.from_ts)
order by coalesce(s.published_at, s.created_at) desc, s.id desc limit 20`, univ, now, weeks)
	if err != nil {
		return err
	}
	defer rows.Close()
	var resp, elig int
	for rows.Next() {
		var s Survey
		var n, e int
		if err := rows.Scan(&s.ID, &s.Title, &s.Status, &n, &e); err != nil {
			return err
		}
		if n > e {
			n = e
		}
		s.Responses = pair(n, e)
		resp, elig = resp+n, elig+e
		d.Voice.Surveys = append(d.Voice.Surveys, s)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	d.Voice.Responses = pair(resp, elig)
	// the total minus the shown surveys must not give away a hidden survey's 1–4 answers
	hidden := 0
	for _, s := range d.Voice.Surveys {
		if !s.Responses.Num.Shown() {
			hidden += s.Responses.Num.n
		}
	}
	if small(hidden) {
		d.Voice.Responses.Num.hide, d.Voice.Responses.Rate = true, nil
	}
	return nil
}

func feedback(ctx context.Context, tx pgx.Tx, univ string, now time.Time, weeks int, d *Dashboard) error {
	const tickets = `,
t as (
	select t.created_at, t.status, t.sla_due_at, fr.sla_hours, fr.key,
		(select min(m.created_at) from feedback_messages m where m.ticket_id = t.id and m.from_staff and m.created_at <= $2) as first_reply
	from feedback_tickets t join feedback_recipients fr on fr.id = t.recipient_id
	where fr.university = $1 and t.created_at <= $2),
tw as (select t.* from t, win where t.created_at >= win.from_ts)
`
	var n, onTime, due, overdue, wellbeing int
	err := tx.QueryRow(ctx, head+tickets+`
select (select count(*) from tw where status <> 'held'),
	(select count(*) from tw where status <> 'held' and first_reply is not null and first_reply <= created_at + sla_hours * interval '1 hour'),
	(select count(*) from tw where status <> 'held' and (first_reply is not null or created_at + sla_hours * interval '1 hour' <= $2)),
	(select count(*) from t where status in ('new', 'in_progress') and sla_due_at < $2),
	(select count(*) from tw where key = any($4))`, univ, now, weeks, WellbeingKeys).Scan(&n, &onTime, &due, &overdue, &wellbeing)
	if err != nil {
		return err
	}
	hours, err := floats(ctx, tx, head+tickets+`
select extract(epoch from (first_reply - created_at)) / 3600 from tw where status <> 'held' and first_reply is not null`, univ, now, weeks)
	if err != nil {
		return err
	}
	d.Voice.Feedback = Feedback{Tickets: cell(n), OnTime: pair(onTime, due), Overdue: cell(overdue), MedianHoursReply: median(hours), WellbeingRequests: cell(wellbeing)}
	return nil
}

func careers(ctx context.Context, tx pgx.Tx, univ string, now time.Time, weeks int, d *Dashboard) error {
	var c struct{ apps, applicants, resp, due, visits, visitors int }
	err := tx.QueryRow(ctx, head+`,
ap as (select ap.user_id, ap.created_at, ap.responded_at from applications ap join st on st.id = ap.user_id, win
	where ap.created_at >= win.from_ts and ap.created_at <= $2),
bc as (select bc.user_id from booth_checkins bc join st on st.id = bc.user_id, win where bc.at >= win.from_ts and bc.at <= $2)
select (select count(*) from ap), (select count(distinct user_id) from ap),
	(select count(*) from ap where ap.created_at <= $2::timestamptz - interval '14 days'
		and ap.responded_at is not null and ap.responded_at <= ap.created_at + interval '14 days'),
	(select count(*) from ap where ap.created_at <= $2::timestamptz - interval '14 days'),
	(select count(*) from bc), (select count(distinct user_id) from bc)`, univ, now, weeks).
		Scan(&c.apps, &c.applicants, &c.resp, &c.due, &c.visits, &c.visitors)
	if err != nil {
		return err
	}
	d.Careers = Careers{Applications: cell(c.apps), Applicants: cell(c.applicants), Responded14: pair(c.resp, c.due),
		FairVisits: cell(c.visits), FairVisitors: cell(c.visitors)}
	return nil
}
