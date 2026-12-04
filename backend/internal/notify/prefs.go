package notify

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
)

// Category says what a message is about; students switch categories on and off.
type Category string

const (
	CatDeadlines  Category = "deadlines"  // bot deadline reminders
	CatDigest     Category = "digest"     // weekly digest and generic one-per-day digests
	CatEvents     Category = "events"     // event registrations, waitlist, after-event asks
	CatMentors    Category = "mentors"    // matches, check-ins, pair lifecycle
	CatMarket     Category = "market"     // listing expiry, seasonal prompts
	CatJobs       Category = "jobs"       // b2b job offers
	CatCommunity  Category = "community"  // community updates and bot replies
	CatModeration Category = "moderation" // decisions about submissions and reports
	CatGroups     Category = "groups"     // study group: class changes and starosta announcements (internal/groups)
	CatGrades     Category = "grades"     // «Жаңа баға»: a new mark in the Platonus gradebook (internal/platonus/live)
	// CatSocial: «Студент ағыны: жауаптар», a reply to the student's comment or a comment on their post in the social
	// feed (internal/social). On by default (switched off in the settings); shown only while the feed is on for the student (ShownFor).
	CatSocial Category = "social"
	// CatCafe: café pre-order updates (internal/cafe). Transactional and never switchable: only Order sends it,
	// for an order the student placed (accepted, ready) or to the café's own staff (a new order).
	CatCafe Category = "cafe"
	// CatPrint: print shop job updates (internal/printshop): ready, a new price to approve, the shop's own staff
	// (a new job). Transactional like CatCafe and sent only through OrderIn.
	CatPrint Category = "print"
)

// transactional categories skip the switches, quiet hours and the daily cap (OrderIn only)
func (c Category) transactional() bool { return c == CatCafe || c == CatPrint }

// Categories lists every switchable category in display order.
var Categories = []Category{CatDeadlines, CatDigest, CatEvents, CatMentors, CatMarket, CatJobs, CatCommunity, CatModeration, CatGroups, CatGrades, CatSocial}

// optIn categories are off until the student asks for them (Defaults).
func (c Category) optIn() bool { return c == CatDigest }

// ShownFor lists the categories a settings screen offers the student: CatSocial only while the social feed is on for
// them (FEATURE_SOCIAL_FEED and, while SOCIAL_FEED_PREVIEW_USERS is set, the student is on that list).
func ShownFor(userID int64) []Category {
	out := make([]Category, 0, len(Categories))
	for _, c := range Categories {
		if c == CatSocial && !features.SocialFeedFor(userID) {
			continue
		}
		out = append(out, c)
	}
	return out
}

func (c Category) valid() bool {
	if c.transactional() {
		return true
	}
	for _, k := range Categories {
		if k == c {
			return true
		}
	}
	return false
}

// Prefs are one student's notification settings (defaults when no row exists).
type Prefs struct {
	On           map[Category]bool
	QuietEnabled bool
	QuietStart   int // minutes after Almaty midnight
	QuietEnd     int
	DailyCap     int
}

const (
	DefaultQuietStart = 22 * 60
	DefaultQuietEnd   = 8 * 60
	DefaultDailyCap   = 3
	MaxDailyCap       = 3
	// SocialDailyCap: the social feed's replies (CatSocial) a day, a budget of their own beside DailyCap
	SocialDailyCap = 3
)

// Defaults: everything on except the «new opportunities» digest (it is a mass mailing the student has to ask for:
// the weekly digest switch, or an alert on a saved search). The social feed's replies (CatSocial) are on: a reply is a
// personal answer, not a mailing. Quiet 22:00–08:00 Asia/Almaty, at most 3 messages a day.
func Defaults() Prefs {
	on := map[Category]bool{}
	for _, c := range Categories {
		on[c] = !c.optIn()
	}
	return Prefs{On: on, QuietEnabled: true, QuietStart: DefaultQuietStart, QuietEnd: DefaultQuietEnd, DailyCap: DefaultDailyCap}
}

// Allows reports whether the category is switched on.
func (p Prefs) Allows(c Category) bool {
	on, ok := p.On[c]
	return !ok || on
}

func almatyMinutes(t time.Time) int {
	l := t.In(almaty)
	return l.Hour()*60 + l.Minute()
}

// Quiet reports whether t falls into the student's quiet hours.
func (p Prefs) Quiet(t time.Time) bool {
	if !p.QuietEnabled || p.QuietStart == p.QuietEnd {
		return false
	}
	m := almatyMinutes(t)
	if p.QuietStart < p.QuietEnd {
		return m >= p.QuietStart && m < p.QuietEnd
	}
	return m >= p.QuietStart || m < p.QuietEnd // wraps midnight
}

// QuietEnds is the first moment after t when the quiet hours are over (t when not quiet).
func (p Prefs) QuietEnds(t time.Time) time.Time {
	if !p.Quiet(t) {
		return t
	}
	l := t.In(almaty)
	end := time.Date(l.Year(), l.Month(), l.Day(), p.QuietEnd/60, p.QuietEnd%60, 0, 0, almaty)
	if !end.After(t) {
		end = end.AddDate(0, 0, 1)
	}
	return end
}

// dayStart is Almaty midnight of t's day.
func dayStart(t time.Time) time.Time {
	l := t.In(almaty)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, almaty)
}

// Clock formats minutes after midnight as "HH:MM".
func Clock(m int) string { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

// ParseClock reads "HH:MM" (00:00–23:59).
func ParseClock(s string) (int, bool) {
	h, m, ok := strings.Cut(s, ":")
	if !ok || len(h) != 2 || len(m) != 2 {
		return 0, false
	}
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, false
	}
	return hh*60 + mm, true
}

// Querier is what pgxpool.Pool and pgx.Tx have in common; the bot passes its own pool.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

const prefsColumns = `deadlines, digest, events, mentors, market, jobs, community, moderation, groups, grades, social, quiet_enabled,
	to_char(quiet_start, 'HH24:MI'), to_char(quiet_end, 'HH24:MI'), daily_cap`

func scanPrefs(row pgx.Row) (Prefs, error) {
	p := Defaults()
	var on [11]bool
	var qs, qe string
	var cap int16
	err := row.Scan(&on[0], &on[1], &on[2], &on[3], &on[4], &on[5], &on[6], &on[7], &on[8], &on[9], &on[10], &p.QuietEnabled, &qs, &qe, &cap)
	if errors.Is(err, pgx.ErrNoRows) {
		return Defaults(), nil
	}
	if err != nil {
		return p, err
	}
	for i, c := range Categories {
		p.On[c] = on[i]
	}
	p.QuietStart, _ = ParseClock(qs)
	p.QuietEnd, _ = ParseClock(qe)
	p.DailyCap = min(int(cap), MaxDailyCap)
	return p, nil
}

// LoadPrefs reads a student's preferences (defaults when they never changed them). With a
// WithUser transaction RLS limits it to the student's own row.
func LoadPrefs(ctx context.Context, q Querier, userID int64) (Prefs, error) {
	return scanPrefs(q.QueryRow(ctx, `select `+prefsColumns+` from notify_prefs where user_id = $1`, userID))
}

// SavePrefs writes the full preference row.
func SavePrefs(ctx context.Context, q Querier, userID int64, p Prefs) error {
	_, err := q.Exec(ctx, `insert into notify_prefs (user_id, deadlines, digest, events, mentors, market, jobs, community, moderation,
			groups, grades, social, quiet_enabled, quiet_start, quiet_end, daily_cap, updated_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14::time, $15::time, $16, now())
		on conflict (user_id) do update set deadlines = excluded.deadlines, digest = excluded.digest,
			events = excluded.events, mentors = excluded.mentors, market = excluded.market, jobs = excluded.jobs, community = excluded.community, moderation = excluded.moderation, groups = excluded.groups, grades = excluded.grades, social = excluded.social,
			quiet_enabled = excluded.quiet_enabled, quiet_start = excluded.quiet_start, quiet_end = excluded.quiet_end,
			daily_cap = excluded.daily_cap, updated_at = now()`,
		userID, p.Allows(CatDeadlines), p.Allows(CatDigest), p.Allows(CatEvents), p.Allows(CatMentors),
		p.Allows(CatMarket), p.Allows(CatJobs), p.Allows(CatCommunity), p.Allows(CatModeration), p.Allows(CatGroups), p.Allows(CatGrades), p.Allows(CatSocial), p.QuietEnabled, Clock(p.QuietStart), Clock(p.QuietEnd), p.DailyCap)
	return err
}

// EnableCategory switches one category on for a student who asked for it explicitly (an alert on a saved search),
// keeping the rest of their preferences. With a WithUser transaction RLS limits it to the student's own row.
func EnableCategory(ctx context.Context, q Querier, userID int64, c Category) error {
	p, err := LoadPrefs(ctx, q, userID)
	if err != nil {
		return err
	}
	if p.Allows(c) {
		return nil
	}
	p.On[c] = true
	return SavePrefs(ctx, q, userID, p)
}

// sentToday counts direct deliveries and reservations on the Almaty day in one budget: the social feed's replies
// (CatSocial, their own SocialDailyCap) or everything else (the student's DailyCap).
func sentToday(ctx context.Context, q Querier, userID int64, t time.Time, social bool) (int, error) {
	start := dayStart(t)
	var n int
	err := q.QueryRow(ctx, `select count(*) from notify_sends where user_id = $1 and kind = 'direct' and sent_at >= $2 and sent_at < $3
		and (category = 'social') = $4`,
		userID, start, start.AddDate(0, 0, 1), social).Scan(&n)
	return n, err
}

// capOf is the daily budget category c draws from: replies in the social feed have their own SocialDailyCap, so a
// busy thread cannot crowd deadline reminders out of the student's DailyCap (and the other way round).
func (p Prefs) capOf(c Category) int {
	if c == CatSocial {
		return SocialDailyCap
	}
	return min(p.DailyCap, MaxDailyCap)
}

// RecordSend is retained for imports of historical direct sends. Dispatch reserves sends itself.
func RecordSend(ctx context.Context, q Querier, userID int64, c Category, at time.Time) error {
	_, err := q.Exec(ctx, `insert into notify_sends (user_id, category, sent_at) values ($1, $2, $3)`, userID, string(c), at)
	return err
}
