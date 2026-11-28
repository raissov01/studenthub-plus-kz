// Package groups serves study groups and the group timetable (FEATURE_GROUPS, on by default):
// a starosta creates a group (university + name, a join code), classmates join by code or link,
// the starosta publishes the weekly timetable (numerator / denominator weeks from the semester
// start), changes or cancels a class for one day, and posts short announcements. Members get one
// notification per change through notify (inbox + bot + web push, quiet hours, daily budget).
//
// API reference and privacy rules: docs/groups.md. Migration: 20261114000300_study_groups.sql.
package groups

import (
	"context"
	"crypto/rand"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

// Limits. Variables so tests can reach them without creating hundreds of rows.
var (
	MaxMembers       = 300 // a group (a few academic groups sharing one stream fit)
	MaxGroupsPerUser = 5   // memberships of one student
	MaxEntries       = 120 // weekly classes of one group
	MaxBroadcasts    = 10  // announcements of one group per 24 hours
	JoinAttempts     = 10  // join-by-code attempts per user per 15 minutes (brute-force limit)
	JoinAttemptsIP   = 30  // the same per IP
	CreatePerDay     = 5   // groups one student creates per day
)

// Now is the clock (tests move it).
var Now = time.Now

var (
	MsgNoGroup     = httpx.Msg{KK: "Топ табылмады.", RU: "Группа не найдена."}
	MsgNotStarosta = httpx.Msg{KK: "Мұны тек топ старостасы жасай алады.", RU: "Это может сделать только староста группы."}
	MsgConsent     = httpx.Msg{KK: "Алдымен деректерді өңдеуге келісім беріңіз.", RU: "Сначала дайте согласие на обработку данных."}
	MsgBadCode     = httpx.Msg{KK: "Мұндай кодпен топ жоқ. Кодты старостадан тексеріңіз.", RU: "Группы с таким кодом нет. Уточните код у старосты."}
	MsgTooMany     = httpx.Msg{KK: "Тым көп әрекет. 15 минуттан кейін қайталаңыз.", RU: "Слишком много попыток. Повторите через 15 минут."}
	MsgFull        = httpx.Msg{KK: "Топ толы: қатысушы саны шегіне жетті.", RU: "Группа заполнена: достигнут лимит участников."}
	MsgMaxGroups   = httpx.Msg{KK: "Ең көбі 5 топқа қосыла аласыз.", RU: "Можно состоять не более чем в 5 группах."}
	MsgGroup       = httpx.Msg{KK: "Университет (2–160 таңба) мен топ атауын (2–40 таңба) жазыңыз.", RU: "Укажите университет (2–160 символов) и название группы (2–40 символов)."}
	MsgDate        = httpx.Msg{KK: "Күн ЖЖЖЖ-АА-КК форматында болуы керек.", RU: "Дата должна быть в формате ГГГГ-ММ-ДД."}
	MsgEntry       = httpx.Msg{KK: "Сабақ дұрыс толтырылмаған: пән, күн, басталуы мен аяқталуы (ҚҚ:ММ) керек.", RU: "Пара заполнена неверно: нужны предмет, день, начало и конец (ЧЧ:ММ)."}
	MsgMaxEntries  = httpx.Msg{KK: "Кестеде ең көбі 120 сабақ болады.", RU: "В расписании не больше 120 пар."}
	MsgNoEntry     = httpx.Msg{KK: "Сабақ табылмады.", RU: "Пара не найдена."}
	MsgOverride    = httpx.Msg{KK: "Бұл күні бұл сабақ жоқ не өткен күн таңдалды.", RU: "В этот день этой пары нет, или выбрана прошедшая дата."}
	MsgHandOver    = httpx.Msg{KK: "Алдымен старосталықты басқа қатысушыға беріңіз.", RU: "Сначала передайте роль старосты другому участнику."}
	MsgNotMember   = httpx.Msg{KK: "Бұл адам топта жоқ.", RU: "Этого человека нет в группе."}
	MsgBroadcast   = httpx.Msg{KK: "Хабарлама 1–1000 таңба; сілтеме https:// болуы керек.", RU: "Объявление — 1–1000 символов; ссылка должна начинаться с https://."}
	MsgBroadcastRL = httpx.Msg{KK: "Тәулігіне ең көбі 10 хабарлама.", RU: "Не больше 10 объявлений в сутки."}
	MsgCreateRL    = httpx.Msg{KK: "Бүгін тым көп топ құрылды. Ертең қайталаңыз.", RU: "Сегодня создано слишком много групп. Повторите завтра."}
)

func init() {
	me.RegisterExport("studyGroups", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select m.group_id, g.university, g.name, m.role, m.joined_at from study_group_members m
			join study_groups g on g.id = m.group_id where m.user_id = app_user_id() order by m.group_id`)
	})
	me.RegisterExport("groupBroadcasts", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, "select id, group_id, body, due_date, link_url, created_at from group_broadcasts where author_id = app_user_id() order by id")
	})
	me.RegisterExport("groupPollVotes", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, "select broadcast_id, group_id, idx, created_at from group_poll_votes where user_id = app_user_id() order by created_at")
	})
}

// Routes wires /api/groups/*, all behind the "groups" switch.
func Routes(mux httpx.Router) {
	h := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, features.Require("groups", fn)) }
	h("GET /api/groups/mine", auth.Need(mine))
	h("POST /api/groups", auth.Write(auth.Need(create)))
	h("POST /api/groups/join", auth.Write(auth.Need(join)))
	h("GET /api/groups/{id}", auth.Need(detail))
	h("PATCH /api/groups/{id}", auth.Write(auth.Need(edit)))
	h("POST /api/groups/{id}/code", auth.Write(auth.Need(newCode)))
	h("POST /api/groups/{id}/leave", auth.Write(auth.Need(leave)))
	h("POST /api/groups/{id}/starosta", auth.Write(auth.Need(handOver)))
	h("DELETE /api/groups/{id}/members/{userId}", auth.Write(auth.Need(removeMember)))
	h("POST /api/groups/{id}/entries", auth.Write(auth.Need(addEntries)))
	h("PATCH /api/groups/{id}/entries/{entryId}", auth.Write(auth.Need(editEntry)))
	h("DELETE /api/groups/{id}/entries/{entryId}", auth.Write(auth.Need(deleteEntry)))
	h("PUT /api/groups/{id}/entries/{entryId}/overrides/{date}", auth.Write(auth.Need(putOverride)))
	h("DELETE /api/groups/{id}/entries/{entryId}/overrides/{date}", auth.Write(auth.Need(deleteOverride)))
	h("POST /api/groups/{id}/broadcasts", auth.Write(auth.Need(broadcast)))
	h("POST /api/groups/{id}/broadcasts/{bid}/vote", auth.Write(auth.Need(vote)))
	h("GET /api/groups/{id}/verifications", auth.Need(verifyRequests))
}

// ---------- model ----------

// Group is the API shape.
type Group struct {
	ID            int64   `json:"id"`
	University    string  `json:"university"`
	Name          string  `json:"name"`
	JoinCode      string  `json:"join_code"`
	SemesterStart *string `json:"semester_start"`
	Role          string  `json:"role"` // member | starosta
	Members       int     `json:"members"`
}

// Broadcast is one starosta announcement.
type Broadcast struct {
	ID        int64     `json:"id"`
	GroupID   int64     `json:"group_id"`
	Body      string    `json:"body"`
	DueDate   *string   `json:"due_date"`
	LinkURL   *string   `json:"link_url"`
	CreatedAt time.Time `json:"created_at"`
	Poll      *Poll     `json:"poll,omitempty"`
}

// Member is a row of the starosta's member list.
type Member struct {
	UserID   int64     `json:"user_id"`
	Name     *string   `json:"name"`
	Username *string   `json:"username"`
	Role     string    `json:"role"`
	JoinedAt time.Time `json:"joined_at"`
}

const groupCols = `g.id, g.university, g.name, g.join_code, to_char(g.semester_start, 'YYYY-MM-DD'), m.role,
	(select count(*) from study_group_members x where x.group_id = g.id)`

func scanGroup(row pgx.Row) (Group, error) {
	var g Group
	err := row.Scan(&g.ID, &g.University, &g.Name, &g.JoinCode, &g.SemesterStart, &g.Role, &g.Members)
	return g, err
}

const entryCols = `id, group_id, weekday, to_char(starts, 'HH24:MI'), to_char(ends, 'HH24:MI'), subject, room, teacher, kind, parity, subgroup`

func scanEntry(row pgx.Row) (Entry, error) {
	var e Entry
	err := row.Scan(&e.ID, &e.GroupID, &e.Weekday, &e.Starts, &e.Ends, &e.Subject, &e.Room, &e.Teacher, &e.Kind, &e.Parity, &e.Subgroup)
	return e, err
}

const overrideCols = `entry_id, group_id, to_char(on_date, 'YYYY-MM-DD'), cancelled, room, to_char(starts, 'HH24:MI'), to_char(ends, 'HH24:MI'), note`

func scanOverride(row pgx.Row) (Override, error) {
	var o Override
	err := row.Scan(&o.EntryID, &o.GroupID, &o.Date, &o.Cancelled, &o.Room, &o.Starts, &o.Ends, &o.Note)
	return o, err
}

func fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("groups: %s: %v", what, err)
	httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
}

func pgCode(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

func pathInt(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	return id, err == nil && id > 0
}

func cleanText(s string, min, max int) (string, bool) {
	s = strings.TrimSpace(s)
	if strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) >= 0 || !utf8.ValidString(s) {
		return "", false
	}
	n := utf8.RuneCountInString(s)
	return s, n <= max && n >= min
}

// cleanLine is cleanText for a one-line field (no newlines or tabs either).
func cleanLine(s string, min, max int) (string, bool) {
	s = strings.Join(strings.Fields(s), " ")
	return cleanText(s, min, max)
}

var reHM = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
var reHTTPS = regexp.MustCompile(`^https://[^\s<>"']{3,490}$`)

// today is the Almaty calendar date as a UTC-midnight time (the form ParseDate returns).
func today() time.Time {
	l := Now().In(Almaty)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
}

const codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // no I, O, 0, 1

func newJoinCode() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = codeAlphabet[int(b[i])%len(codeAlphabet)] // 256 % 32 == 0: uniform
	}
	return string(b)
}

// NormCode turns what a student typed or pasted («abcd-efgh», a link ending in the code) into a code.
func NormCode(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexAny(s, "=/_"); i >= 0 {
		s = s[i+1:]
	}
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(s))
	if len(s) != 8 {
		return ""
	}
	for _, c := range s {
		if !strings.ContainsRune(codeAlphabet, c) {
			return ""
		}
	}
	return s
}

// role is the caller's role in the group ("" when not a member). Runs under RLS.
func role(ctx context.Context, tx pgx.Tx, gid int64) (string, error) {
	var r string
	err := tx.QueryRow(ctx, `select role from study_group_members where group_id = $1 and user_id = app_user_id()`, gid).Scan(&r)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return r, err
}

// starosta runs fn as app_user after checking the caller is the group's starosta: 404 for a
// non-member (a group's existence is not revealed), 403 for a member. It reports whether it answered.
func starosta(w http.ResponseWriter, r *http.Request, u *auth.User, gid int64, fn func(tx pgx.Tx) error) (bool, error) {
	ctx := r.Context()
	answered := false
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		ro, err := role(ctx, tx, gid)
		if err != nil {
			return err
		}
		switch ro {
		case "":
			httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoGroup)
			answered = true
			return nil
		case "member":
			httpx.Error(w, r, http.StatusForbidden, "not_starosta", MsgNotStarosta)
			answered = true
			return nil
		}
		return fn(tx)
	})
	if pgCode(err) == "42501" && !answered {
		httpx.Error(w, r, http.StatusForbidden, "not_starosta", MsgNotStarosta)
		return true, nil
	}
	return answered, err
}

// ---------- reads ----------

// Mine is everything the personal timetable needs: the student's groups, their weekly classes,
// one-day changes from yesterday on, and announcements of the last 30 days or still due.
type Mine struct {
	Groups     []Group     `json:"groups"`
	Entries    []Entry     `json:"entries"`
	Overrides  []Override  `json:"overrides"`
	Broadcasts []Broadcast `json:"broadcasts"`
	Today      string      `json:"today"`
	// the official KATU timetable (FEATURE_KATU_TIMETABLE, official.go): the followed official group, also listed in
	// Groups with role "official"; nil when none applies
	Official *Official `json:"official,omitempty"`
	// the student's Platonus group code when it names more than one official group (subgroups): the picker offers them
	OfficialMatch string `json:"official_match,omitempty"`
}

// LoadMine reads Mine as the student (RLS limits every query to their groups).
func LoadMine(ctx context.Context, tx pgx.Tx) (*Mine, error) {
	t := today()
	out := &Mine{Groups: []Group{}, Entries: []Entry{}, Overrides: []Override{}, Broadcasts: []Broadcast{}, Today: t.Format("2006-01-02")}
	rows, err := tx.Query(ctx, `select `+groupCols+` from study_group_members m join study_groups g on g.id = m.group_id
		where m.user_id = app_user_id() order by m.joined_at, g.id`)
	if err != nil {
		return nil, err
	}
	if out.Groups, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Group, error) { return scanGroup(r) }); err != nil {
		return nil, err
	}
	if out.Groups == nil {
		out.Groups = []Group{}
	}
	if err := loadOfficial(ctx, tx, out, t); err != nil {
		return nil, err
	}
	if len(out.Groups) == 0 {
		out.Groups = []Group{}
		return out, nil
	}
	ids := make([]int64, len(out.Groups))
	for i, g := range out.Groups {
		ids[i] = g.ID
	}
	rows, err = tx.Query(ctx, `select `+entryCols+` from group_timetable_entries where group_id = any($1) order by weekday, starts, id`, ids)
	if err != nil {
		return nil, err
	}
	if out.Entries, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Entry, error) { return scanEntry(r) }); err != nil {
		return nil, err
	}
	if out.Official != nil {
		// the student's subgroup (subgroup.go): the other subgroup's classes go, the chooser's data comes from all of them
		c, err := LoadSubgroupChoice(ctx, tx, out.Official.GroupID)
		if err != nil {
			return nil, err
		}
		if out.Official.Active { // no chooser over an empty timetable (the period is not today's)
			out.Official.Subgroup = OfficialSubgroupInfo(out.Entries, out.Official.GroupID, c)
		}
		out.Entries = FilterSubgroup(out.Entries, out.Official.GroupID, c)
	}
	out.Entries = officialPrecedence(out.Entries, out.Official)
	rows, err = tx.Query(ctx, `select `+overrideCols+` from group_timetable_overrides where group_id = any($1) and on_date >= $2::date - 1
		order by on_date, entry_id limit 500`, ids, t)
	if err != nil {
		return nil, err
	}
	if out.Overrides, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Override, error) { return scanOverride(r) }); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `select id, group_id, body, to_char(due_date, 'YYYY-MM-DD'), link_url, created_at from group_broadcasts
		where group_id = any($1) and (created_at > now() - interval '30 days' or due_date >= $2::date) order by created_at desc limit 100`, ids, t)
	if err != nil {
		return nil, err
	}
	out.Broadcasts, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Broadcast, error) {
		var b Broadcast
		err := r.Scan(&b.ID, &b.GroupID, &b.Body, &b.DueDate, &b.LinkURL, &b.CreatedAt)
		return b, err
	})
	if err == nil {
		err = attachPolls(ctx, tx, out.Broadcasts)
	}
	if out.Entries == nil {
		out.Entries = []Entry{}
	}
	if out.Overrides == nil {
		out.Overrides = []Override{}
	}
	if out.Broadcasts == nil {
		out.Broadcasts = []Broadcast{}
	}
	return out, err
}

func mine(w http.ResponseWriter, r *http.Request, u *auth.User) {
	var out *Mine
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error { var e error; out, e = LoadMine(r.Context(), tx); return e })
	if err != nil {
		fail(w, r, "mine", err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.JSON(w, http.StatusOK, out)
}

func detail(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	gid, ok := pathInt(r, "id")
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoGroup)
		return
	}
	var out struct {
		Group      Group       `json:"group"`
		Entries    []Entry     `json:"entries"`
		Overrides  []Override  `json:"overrides"`
		Broadcasts []Broadcast `json:"broadcasts"`
		Members    []Member    `json:"members,omitempty"`
	}
	found := true
	err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		g, err := scanGroup(tx.QueryRow(ctx, `select `+groupCols+` from study_groups g join study_group_members m on m.group_id = g.id and m.user_id = app_user_id() where g.id = $1`, gid))
		if errors.Is(err, pgx.ErrNoRows) {
			found = false
			return nil
		}
		if err != nil {
			return err
		}
		out.Group = g
		all, err := LoadMine(ctx, tx)
		if err != nil {
			return err
		}
		out.Entries, out.Overrides, out.Broadcasts = []Entry{}, []Override{}, []Broadcast{}
		for _, e := range all.Entries {
			if e.GroupID == gid {
				out.Entries = append(out.Entries, e)
			}
		}
		for _, o := range all.Overrides {
			if o.GroupID == gid {
				out.Overrides = append(out.Overrides, o)
			}
		}
		for _, b := range all.Broadcasts {
			if b.GroupID == gid {
				out.Broadcasts = append(out.Broadcasts, b)
			}
		}
		return nil
	})
	if err == nil && found && out.Group.Role == "starosta" {
		// names live in users (RLS: own row only), so the owner reads them once the role is confirmed
		err = db.Tx(ctx, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `select m.user_id, u.name, u.tg_username, m.role, m.joined_at from study_group_members m
				join users u on u.id = m.user_id where m.group_id = $1 order by m.role desc, m.joined_at, m.user_id`, gid)
			if err != nil {
				return err
			}
			out.Members, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Member, error) {
				var m Member
				err := r.Scan(&m.UserID, &m.Name, &m.Username, &m.Role, &m.JoinedAt)
				return m, err
			})
			return err
		})
	}
	if err != nil {
		fail(w, r, "detail", err)
		return
	}
	if !found {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoGroup)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.JSON(w, http.StatusOK, out)
}

// ---------- membership ----------

func create(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	if u.NeedsConsent() {
		httpx.Error(w, r, http.StatusForbidden, "consent_required", MsgConsent)
		return
	}
	var in struct {
		University    string `json:"university"`
		Name          string `json:"name"`
		SemesterStart string `json:"semester_start"`
	}
	if err := httpx.Decode(r, &in, 4<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_group", MsgGroup)
		return
	}
	uni, ok1 := cleanLine(in.University, 2, 160)
	name, ok2 := cleanLine(in.Name, 2, 40)
	if !ok1 || !ok2 {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_group", MsgGroup)
		return
	}
	var start any
	if in.SemesterStart != "" {
		if _, ok := ParseDate(in.SemesterStart); !ok {
			httpx.Error(w, r, http.StatusBadRequest, "invalid_date", MsgDate)
			return
		}
		start = in.SemesterStart
	}
	if ok, _ := ratelimit.Allow(ctx, "groups:create:"+strconv.FormatInt(u.ID, 10), CreatePerDay, 24*time.Hour); !ok {
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", MsgCreateRL)
		return
	}
	var gid int64
	tooMany := false
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		// serialize this student's joins and creations (the per-student cap)
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended('groups:user:' || $1::text, 0))`, u.ID); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from study_group_members where user_id = $1`, u.ID).Scan(&n); err != nil {
			return err
		}
		if n >= MaxGroupsPerUser {
			tooMany = true
			return nil
		}
		for i := 0; ; i++ {
			err := tx.QueryRow(ctx, `insert into study_groups (university, name, join_code, semester_start, created_by)
				values ($1, $2, $3, $4::date, $5) on conflict (join_code) do nothing returning id`, uni, name, newJoinCode(), start, u.ID).Scan(&gid)
			if err == nil {
				break
			}
			if !errors.Is(err, pgx.ErrNoRows) || i > 5 {
				return err
			}
		}
		_, err := tx.Exec(ctx, `insert into study_group_members (group_id, user_id, role) values ($1, $2, 'starosta')`, gid, u.ID)
		return err
	})
	if err != nil {
		fail(w, r, "create", err)
		return
	}
	if tooMany {
		httpx.Error(w, r, http.StatusConflict, "too_many_groups", MsgMaxGroups)
		return
	}
	var g Group
	err = db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		var e error
		g, e = scanGroup(tx.QueryRow(ctx, `select `+groupCols+` from study_groups g join study_group_members m on m.group_id = g.id and m.user_id = app_user_id() where g.id = $1`, gid))
		return e
	})
	if err != nil {
		fail(w, r, "create read", err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"group": g})
}

// Join adds userID to the group with this code (the site's POST /api/groups/join and the bot's
// /start group_<code>). Limits: attempts per user, group size, groups per student.
func Join(ctx context.Context, userID int64, code string) (Group, error) {
	var g Group
	if ok, _ := ratelimit.Allow(ctx, "groups:join:"+strconv.FormatInt(userID, 10), JoinAttempts, 15*time.Minute); !ok {
		return g, ErrRateLimited
	}
	code = NormCode(code)
	if code == "" {
		return g, ErrBadCode
	}
	var gid int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended('groups:user:' || $1::text, 0))`, userID); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `select id from study_groups where join_code = $1 and source = 'manual' for update`, code).Scan(&gid)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrBadCode
		}
		if err != nil {
			return err
		}
		var already bool
		var size, mineN int
		if err := tx.QueryRow(ctx, `select exists (select 1 from study_group_members where group_id = $1 and user_id = $2),
			(select count(*) from study_group_members where group_id = $1), (select count(*) from study_group_members where user_id = $2)`,
			gid, userID).Scan(&already, &size, &mineN); err != nil {
			return err
		}
		if already {
			return nil
		}
		if size >= MaxMembers {
			return ErrFull
		}
		if mineN >= MaxGroupsPerUser {
			return ErrMaxGroups
		}
		_, err = tx.Exec(ctx, `insert into study_group_members (group_id, user_id) values ($1, $2)`, gid, userID)
		return err
	})
	if err != nil {
		return g, err
	}
	err = db.WithUser(ctx, userID, func(tx pgx.Tx) error {
		var e error
		g, e = scanGroup(tx.QueryRow(ctx, `select `+groupCols+` from study_groups g join study_group_members m on m.group_id = g.id and m.user_id = app_user_id() where g.id = $1`, gid))
		return e
	})
	return g, err
}

var (
	ErrRateLimited = errors.New("groups: too many join attempts")
	ErrBadCode     = errors.New("groups: unknown join code")
	ErrFull        = errors.New("groups: group is full")
	ErrMaxGroups   = errors.New("groups: too many groups")
)

func join(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	if u.NeedsConsent() {
		httpx.Error(w, r, http.StatusForbidden, "consent_required", MsgConsent)
		return
	}
	var in struct {
		Code string `json:"code"`
	}
	if err := httpx.Decode(r, &in, 2<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_code", MsgBadCode)
		return
	}
	if ok, _ := ratelimit.Allow(ctx, "groups:join-ip:"+httpx.ClientIP(r), JoinAttemptsIP, 15*time.Minute); !ok {
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", MsgTooMany)
		return
	}
	g, err := Join(ctx, u.ID, in.Code)
	switch {
	case errors.Is(err, ErrRateLimited):
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", MsgTooMany)
	case errors.Is(err, ErrBadCode):
		httpx.Error(w, r, http.StatusNotFound, "invalid_code", MsgBadCode)
	case errors.Is(err, ErrFull):
		httpx.Error(w, r, http.StatusConflict, "group_full", MsgFull)
	case errors.Is(err, ErrMaxGroups):
		httpx.Error(w, r, http.StatusConflict, "too_many_groups", MsgMaxGroups)
	case err != nil:
		fail(w, r, "join", err)
	default:
		httpx.JSON(w, http.StatusOK, map[string]any{"group": g})
	}
}

func edit(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	gid, ok := pathInt(r, "id")
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoGroup)
		return
	}
	var in struct {
		Name          *string `json:"name"`
		SemesterStart *string `json:"semester_start"`
	}
	if err := httpx.Decode(r, &in, 4<<10); err != nil || (in.Name == nil && in.SemesterStart == nil) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_group", MsgGroup)
		return
	}
	var name, start any
	if in.Name != nil {
		n, ok := cleanLine(*in.Name, 2, 40)
		if !ok {
			httpx.Error(w, r, http.StatusBadRequest, "invalid_group", MsgGroup)
			return
		}
		name = n
	}
	clearStart := false
	if in.SemesterStart != nil {
		if *in.SemesterStart == "" {
			clearStart = true
		} else if _, ok := ParseDate(*in.SemesterStart); !ok {
			httpx.Error(w, r, http.StatusBadRequest, "invalid_date", MsgDate)
			return
		} else {
			start = *in.SemesterStart
		}
	}
	var g Group
	answered, err := starosta(w, r, u, gid, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `update study_groups set name = coalesce($2, name),
			semester_start = case when $4 then null else coalesce($3::date, semester_start) end, updated_at = now() where id = $1`,
			gid, name, start, clearStart); err != nil {
			return err
		}
		var e error
		g, e = scanGroup(tx.QueryRow(ctx, `select `+groupCols+` from study_groups g join study_group_members m on m.group_id = g.id and m.user_id = app_user_id() where g.id = $1`, gid))
		return e
	})
	if answered {
		return
	}
	if err != nil {
		fail(w, r, "edit", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"group": g})
}

// newCode replaces the join code (a leaked link stops working; members stay).
func newCode(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	gid, ok := pathInt(r, "id")
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoGroup)
		return
	}
	var code string
	answered, err := starosta(w, r, u, gid, func(tx pgx.Tx) error { return nil })
	if answered {
		return
	}
	if err == nil {
		// join_code has no app_user update grant: the owner writes it after the starosta check
		err = db.Tx(ctx, func(tx pgx.Tx) error {
			for i := 0; ; i++ {
				code = newJoinCode()
				tag, err := tx.Exec(ctx, `update study_groups set join_code = $2, updated_at = now() where id = $1
					and not exists (select 1 from study_groups where join_code = $2)`, gid, code)
				if err != nil || tag.RowsAffected() == 1 || i > 5 {
					return err
				}
			}
		})
	}
	if err != nil {
		fail(w, r, "code", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"join_code": code})
}

// leave: a member leaves; a starosta leaves only as the last member (the group is deleted then).
func leave(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	gid, ok := pathInt(r, "id")
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoGroup)
		return
	}
	status := 0
	deleted := false
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var ro string
		err := tx.QueryRow(ctx, `select m.role from study_groups g join study_group_members m on m.group_id = g.id and m.user_id = $2
			where g.id = $1 for update of g`, gid, u.ID).Scan(&ro)
		if errors.Is(err, pgx.ErrNoRows) {
			status = http.StatusNotFound
			return nil
		}
		if err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from study_group_members where group_id = $1`, gid).Scan(&n); err != nil {
			return err
		}
		if ro == "starosta" && n > 1 {
			status = http.StatusConflict
			return nil
		}
		if n == 1 {
			deleted = true
			_, err = tx.Exec(ctx, `delete from study_groups where id = $1`, gid)
			return err
		}
		_, err = tx.Exec(ctx, `delete from study_group_members where group_id = $1 and user_id = $2`, gid, u.ID)
		return err
	})
	switch {
	case err != nil:
		fail(w, r, "leave", err)
	case status == http.StatusNotFound:
		httpx.Error(w, r, status, "not_found", MsgNoGroup)
	case status == http.StatusConflict:
		httpx.Error(w, r, status, "hand_over_first", MsgHandOver)
	default:
		httpx.JSON(w, http.StatusOK, map[string]any{"left": true, "deleted": deleted})
	}
}

func handOver(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	gid, ok := pathInt(r, "id")
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoGroup)
		return
	}
	var in struct {
		UserID int64 `json:"user_id"`
	}
	if err := httpx.Decode(r, &in, 1<<10); err != nil || in.UserID <= 0 {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_user", MsgNotMember)
		return
	}
	answered, err := starosta(w, r, u, gid, func(tx pgx.Tx) error { return nil })
	if answered {
		return
	}
	notMember := false
	if err == nil {
		err = db.Tx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `select 1 from study_groups where id = $1 for update`, gid); err != nil {
				return err
			}
			var ro string
			err := tx.QueryRow(ctx, `select role from study_group_members where group_id = $1 and user_id = $2`, gid, in.UserID).Scan(&ro)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && ro != "member") {
				notMember = true
				return nil
			}
			if err != nil {
				return err
			}
			// still the starosta under the lock (a concurrent hand-over loses)
			tag, err := tx.Exec(ctx, `update study_group_members set role = 'member' where group_id = $1 and user_id = $2 and role = 'starosta'`, gid, u.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				notMember = true
				return nil
			}
			_, err = tx.Exec(ctx, `update study_group_members set role = 'starosta' where group_id = $1 and user_id = $2`, gid, in.UserID)
			return err
		})
	}
	if err != nil {
		fail(w, r, "hand over", err)
		return
	}
	if notMember {
		httpx.Error(w, r, http.StatusBadRequest, "not_member", MsgNotMember)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"starosta": in.UserID})
}

func removeMember(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	gid, ok1 := pathInt(r, "id")
	uid, ok2 := pathInt(r, "userId")
	if !ok1 || !ok2 {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoGroup)
		return
	}
	removed := false
	answered, err := starosta(w, r, u, gid, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `delete from study_group_members where group_id = $1 and user_id = $2`, gid, uid)
		removed = err == nil && tag.RowsAffected() == 1
		return err
	})
	if answered {
		return
	}
	if err != nil {
		fail(w, r, "remove", err)
		return
	}
	if !removed {
		httpx.Error(w, r, http.StatusNotFound, "not_member", MsgNotMember)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"removed": uid})
}
