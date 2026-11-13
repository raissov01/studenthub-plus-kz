package groups

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

var (
	ctx = context.Background()
	seq atomic.Int64
	mux = func() *http.ServeMux { m := http.NewServeMux(); Routes(m); return m }()
)

func TestMain(m *testing.M) {
	os.Setenv("SESSION_SECRET", strings.Repeat("g", 48))
	os.Setenv("RATE_WRITE_PER_MIN", "100000")
	os.Setenv("DB_MAX_CONNS", "8")
	os.Setenv("BOT_TOKEN", "") // notify keeps the inbox row; nothing leaves the machine
	Async = func(fn func()) { fn() }
	// a fixed Almaty Friday, 2026-11-13 10:00, so «today» never depends on when the tests run
	Now = func() time.Time { return time.Date(2026, 11, 13, 10, 0, 0, 0, Almaty) }
	os.Exit(testdb.Main(m, "groups"))
}

// ---------- pure: parity and the day's classes ----------

func d(s string) time.Time {
	t, ok := ParseDate(s)
	if !ok {
		panic(s)
	}
	return t
}

func TestWeekParity(t *testing.T) {
	cases := []struct{ start, day, want string }{
		{"2026-09-01", "2026-08-31", "num"}, // Monday of the start week (start is a Tuesday)
		{"2026-09-01", "2026-09-06", "num"}, // Sunday of the start week
		{"2026-09-01", "2026-09-07", "den"}, // next Monday
		{"2026-09-01", "2026-09-14", "num"},
		{"2026-09-01", "2026-08-30", "den"}, // the Sunday before: previous week
		{"2026-09-01", "2026-08-17", "num"}, // two weeks before
		{"2026-09-01", "2026-08-24", "den"},
		{"2026-09-06", "2026-08-31", "num"}, // start on a Sunday: its Monday is the 31st
		{"2026-09-01", "2026-12-28", "den"}, // 17 weeks later, across the year end
		{"2026-09-01", "2027-01-03", "den"}, // Sunday in the new year, same week
		{"2026-09-01", "2027-01-04", "num"},
		{"2027-01-12", "2027-01-05", "den"}, // spring start: the week before, back across the year
		{"2027-01-12", "2026-12-28", "num"},
		{"2027-01-12", "2026-12-31", "num"},
		{"2028-02-28", "2028-03-06", "den"}, // leap year: Feb 29 inside the week
		{"2028-02-28", "2028-02-29", "num"},
	}
	for _, c := range cases {
		if got := WeekParity(d(c.start), d(c.day)); got != c.want {
			t.Errorf("start %s day %s: %s, want %s", c.start, c.day, got, c.want)
		}
	}
	// a date with a clock and another zone reads as its calendar date
	if WeekParity(d("2026-09-01"), time.Date(2026, 9, 7, 0, 30, 0, 0, Almaty)) != "den" {
		t.Fatal("Almaty Monday 00:30 belongs to the second week")
	}
}

func TestDayAppliesParityAndOverrides(t *testing.T) {
	start := d("2026-09-01")
	starts := map[int64]*time.Time{1: &start}
	room := "412"
	t1, t2 := "11:30", "12:50"
	entries := []Entry{
		{ID: 1, GroupID: 1, Weekday: 4, Starts: "10:00", Ends: "11:20", Subject: "Math", Room: "305", Kind: "lecture", Parity: "every"},
		{ID: 2, GroupID: 1, Weekday: 4, Starts: "08:00", Ends: "09:20", Subject: "Physics", Kind: "lab", Parity: "num"},
		{ID: 3, GroupID: 1, Weekday: 4, Starts: "08:00", Ends: "09:20", Subject: "Chemistry", Kind: "lab", Parity: "den"},
		{ID: 4, GroupID: 1, Weekday: 2, Starts: "08:00", Ends: "09:20", Subject: "Wednesday"},
	}
	// 2026-11-13 is a Friday; the week of Nov 9 is week 10 from Aug 31 → num
	overrides := []Override{
		{EntryID: 1, Date: "2026-11-13", Room: &room},
		{EntryID: 2, Date: "2026-11-13", Cancelled: true, Room: &room},
		{EntryID: 1, Date: "2026-11-20", Starts: &t1, Ends: &t2},
	}
	got := Day(entries, overrides, d("2026-11-13"), starts)
	if len(got) != 2 || got[0].Subject != "Physics" || !got[0].Cancelled || got[1].Subject != "Math" || got[1].Room != "412" || !got[1].Changed || got[1].Starts != "10:00" {
		t.Fatalf("num Friday: %+v", got)
	}
	got = Day(entries, overrides, d("2026-11-20"), starts)
	if len(got) != 2 || got[0].Subject != "Chemistry" || got[1].Subject != "Math" || got[1].Starts != "11:30" || got[1].Room != "305" {
		t.Fatalf("den Friday: %+v", got)
	}
	// no semester start: both numerator and denominator classes are listed
	if got := Day(entries, nil, d("2026-11-20"), nil); len(got) != 3 {
		t.Fatalf("unknown parity: %+v", got)
	}
	// a cancelled class keeps its place in the list (the UI strikes it through)
	text := TodayText("kk", time.Date(2026, 11, 13, 7, 0, 0, 0, Almaty), Day(entries, overrides, d("2026-11-13"), starts), []string{"ВТ-21-1"}, "num")
	if !strings.Contains(text, "жұма") || !strings.Contains(text, "алым апта") || !strings.Contains(text, "<s>08:00 Physics") || !strings.Contains(text, "ауд. 412") {
		t.Fatalf("today text: %s", text)
	}
	if text := TodayText("ru", time.Date(2026, 11, 15, 7, 0, 0, 0, Almaty), nil, nil, ""); !strings.Contains(text, "Сегодня пар нет") {
		t.Fatalf("empty day: %s", text)
	}
}

func TestNormCode(t *testing.T) {
	for in, want := range map[string]string{"abcd-efgh": "ABCDEFGH", " ABCD EFGH ": "ABCDEFGH", "https://x.kz/group?join=abcdefgh": "ABCDEFGH",
		"https://t.me/bot?start=group_ABCDEFGH": "ABCDEFGH", "ABCDEFG": "", "ABCDEFGI": "", "ABCDEFG0": "", "": "", "ЖЖЖЖЖЖЖЖ": ""} {
		if got := NormCode(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	for i := 0; i < 50; i++ {
		if c := newJoinCode(); NormCode(c) != c {
			t.Fatalf("generated code %q does not normalize to itself", c)
		}
	}
}

// ---------- HTTP ----------

func newUser(t *testing.T, lang string) int64 {
	t.Helper()
	testdb.Need(t)
	var id int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `insert into users (telegram_id, name, role, university, consent_at, lang)
			values ($1, $2, 'student', 'Сейфуллин университеті', now(), $3) returning id`, 80000+seq.Add(1), fmt.Sprintf("Student %d", seq.Load()), lang).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func do(t *testing.T, method, path string, uid int64, body any) *httptest.ResponseRecorder {
	t.Helper()
	var b []byte
	switch v := body.(type) {
	case nil:
	case string:
		b = []byte(v)
	default:
		b, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	r.Header.Set("Origin", "https://studenthub-plus-kz.vercel.app")
	r.Header.Set("X-Real-IP", fmt.Sprintf("10.9.%d.%d", uid/250, uid%250))
	if uid != 0 {
		tok, _ := auth.Sign(auth.Claims{UserID: uid, Version: 1, Exp: time.Now().Add(time.Hour).Unix()})
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func want(t *testing.T, w *httptest.ResponseRecorder, code int) map[string]any {
	t.Helper()
	if w.Code != code {
		t.Fatalf("want %d, got %d: %s", code, w.Code, w.Body)
	}
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

func count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Tx(ctx, func(tx pgx.Tx) error { return tx.QueryRow(ctx, q, args...).Scan(&n) }); err != nil {
		t.Fatal(err)
	}
	return n
}

type group struct {
	id   int64
	code string
}

func newGroup(t *testing.T, uid int64, name, start string) group {
	t.Helper()
	body := map[string]any{"university": "Сейфуллин университеті", "name": name}
	if start != "" {
		body["semester_start"] = start
	}
	g := want(t, do(t, "POST", "/api/groups", uid, body), 201)["group"].(map[string]any)
	if g["role"] != "starosta" || g["members"] != float64(1) {
		t.Fatalf("created: %v", g)
	}
	return group{int64(g["id"].(float64)), g["join_code"].(string)}
}

func joinGroup(t *testing.T, uid int64, code string) {
	t.Helper()
	g := want(t, do(t, "POST", "/api/groups/join", uid, map[string]any{"code": strings.ToLower(code[:4]) + "-" + code[4:]}), 200)["group"].(map[string]any)
	if g["role"] != "member" {
		t.Fatalf("joined: %v", g)
	}
}

func inbox(t *testing.T, uid int64) []string {
	t.Helper()
	var out []string
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select text || ' ' || coalesce(link, '') from notifications where user_id = $1 and category = 'groups' order by id`, uid)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func entry(wd int, start, end, subject, parity string) map[string]any {
	return map[string]any{"wd": wd, "t": start, "end": end, "subject": subject, "room": "305", "teacher": "Ахметов А.", "kind": "lecture", "parity": parity}
}

func TestGroupLifecycleAndPermissions(t *testing.T) {
	star, mem, outsider := newUser(t, "kk"), newUser(t, "ru"), newUser(t, "kk")
	g := newGroup(t, star, "ВТ-21-1", "2026-09-01")
	path := fmt.Sprintf("/api/groups/%d", g.id)

	// auth missing
	want(t, do(t, "GET", "/api/groups/mine", 0, nil), 401)
	want(t, do(t, "POST", "/api/groups", 0, map[string]any{"university": "X Uni", "name": "A-1"}), 401)
	// bad input
	want(t, do(t, "POST", "/api/groups", star, map[string]any{"university": "X", "name": "A-1"}), 400)
	want(t, do(t, "POST", "/api/groups", star, map[string]any{"university": "X Uni", "name": strings.Repeat("Я", 41)}), 400)
	want(t, do(t, "POST", "/api/groups", star, map[string]any{"university": "X Uni", "name": "A-1", "semester_start": "2026-13-01"}), 400)
	want(t, do(t, "POST", "/api/groups", star, `{"university": 5}`), 400)
	want(t, do(t, "POST", "/api/groups", star, `{"university":"X Uni\u0000","name":"A-1"}`), 400)
	want(t, do(t, "POST", "/api/groups", star, `not json`), 400)
	want(t, do(t, "POST", "/api/groups/join", mem, map[string]any{"code": "short"}), 404)

	// outsider: the group does not exist for them, reads and writes alike
	want(t, do(t, "GET", path, outsider, nil), 404)
	want(t, do(t, "POST", path+"/entries", outsider, map[string]any{"entries": []any{entry(0, "08:00", "09:20", "Math", "every")}}), 404)
	want(t, do(t, "GET", "/api/groups/abc", star, nil), 404)

	joinGroup(t, mem, g.code)
	joinGroup(t, mem, g.code) // idempotent
	if n := count(t, `select count(*) from study_group_members where group_id = $1`, g.id); n != 2 {
		t.Fatalf("members: %d", n)
	}
	// a member reads but does not write
	got := want(t, do(t, "GET", path, mem, nil), 200)
	if _, ok := got["members"]; ok {
		t.Fatal("member list leaked to a member")
	}
	want(t, do(t, "POST", path+"/entries", mem, map[string]any{"entries": []any{entry(0, "08:00", "09:20", "Math", "every")}}), 403)
	want(t, do(t, "PATCH", path, mem, map[string]any{"name": "Hacked"}), 403)
	want(t, do(t, "POST", path+"/broadcasts", mem, map[string]any{"body": "hi"}), 403)
	want(t, do(t, "POST", path+"/code", mem, nil), 403)
	want(t, do(t, "DELETE", fmt.Sprintf("%s/members/%d", path, star), mem, nil), 403)
	// the starosta sees the member list
	if ms := want(t, do(t, "GET", path, star, nil), 200)["members"].([]any); len(ms) != 2 {
		t.Fatalf("members: %v", ms)
	}

	// RLS holds without the Go checks: a member cannot insert, an outsider cannot read
	err := db.WithUser(ctx, mem, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into group_timetable_entries (group_id, weekday, starts, ends, subject) values ($1, 0, '08:00', '09:00', 'x')`, g.id)
		return err
	})
	if err == nil || pgCode(err) != "42501" {
		t.Fatalf("member insert under RLS: %v", err)
	}
	var seen int
	_ = db.WithUser(ctx, outsider, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from study_groups where id = $1`, g.id).Scan(&seen)
	})
	if seen != 0 {
		t.Fatal("outsider reads the group under RLS")
	}

	// a starosta with members cannot leave; hand-over first
	want(t, do(t, "POST", path+"/leave", star, nil), 409)
	want(t, do(t, "POST", path+"/starosta", star, map[string]any{"user_id": outsider}), 400)
	want(t, do(t, "POST", path+"/starosta", star, map[string]any{"user_id": "x"}), 400)
	want(t, do(t, "POST", path+"/starosta", star, map[string]any{"user_id": mem}), 200)
	want(t, do(t, "POST", path+"/entries", star, map[string]any{"entries": []any{entry(0, "08:00", "09:20", "Math", "every")}}), 403)
	want(t, do(t, "POST", path+"/entries", mem, map[string]any{"entries": []any{entry(0, "08:00", "09:20", "Math", "every")}}), 201)
	want(t, do(t, "POST", path+"/leave", star, nil), 200)
	want(t, do(t, "GET", path, star, nil), 404)

	// a new code: the old one stops working
	code := want(t, do(t, "POST", path+"/code", mem, nil), 200)["join_code"].(string)
	if code == g.code || NormCode(code) != code {
		t.Fatalf("new code %q", code)
	}
	want(t, do(t, "POST", "/api/groups/join", outsider, map[string]any{"code": g.code}), 404)
	joinGroup(t, outsider, code)
	want(t, do(t, "DELETE", fmt.Sprintf("%s/members/%d", path, outsider), mem, nil), 200)
	want(t, do(t, "DELETE", fmt.Sprintf("%s/members/%d", path, outsider), mem, nil), 404)
	// the last member (the starosta) leaving deletes the group
	if out := want(t, do(t, "POST", path+"/leave", mem, nil), 200); out["deleted"] != true {
		t.Fatalf("leave: %v", out)
	}
	if count(t, `select count(*) from study_groups where id = $1`, g.id) != 0 {
		t.Fatal("empty group survived")
	}
}

func TestJoinLimits(t *testing.T) {
	star := newUser(t, "kk")
	g := newGroup(t, star, "ЭК-22-2", "")
	// brute force: wrong codes count against the per-user budget
	guesser := newUser(t, "kk")
	for i := 0; i < JoinAttempts; i++ {
		want(t, do(t, "POST", "/api/groups/join", guesser, map[string]any{"code": "AAAAAAAA"}), 404)
	}
	want(t, do(t, "POST", "/api/groups/join", guesser, map[string]any{"code": g.code}), 429)

	// size cap
	old := MaxMembers
	MaxMembers = 2
	defer func() { MaxMembers = old }()
	joinGroup(t, newUser(t, "kk"), g.code)
	want(t, do(t, "POST", "/api/groups/join", newUser(t, "kk"), map[string]any{"code": g.code}), 409)

	// groups created per day
	oldC := CreatePerDay
	CreatePerDay = 1
	fast := newUser(t, "kk")
	newGroup(t, fast, "R-1", "")
	want(t, do(t, "POST", "/api/groups", fast, map[string]any{"university": "X Uni", "name": "R-2"}), 429)
	CreatePerDay = 100
	defer func() { CreatePerDay = oldC }()
	// groups per student
	many := newUser(t, "kk")
	for i := 0; i < MaxGroupsPerUser; i++ {
		newGroup(t, many, fmt.Sprintf("G-%d", i), "")
	}
	want(t, do(t, "POST", "/api/groups", many, map[string]any{"university": "X Uni", "name": "G-x"}), 409)
	// consent
	nc := newUser(t, "kk")
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update users set consent_at = null where id = $1`, nc)
		return err
	})
	want(t, do(t, "POST", "/api/groups/join", nc, map[string]any{"code": g.code}), 403)
}

func TestTimetableEntriesAndAlerts(t *testing.T) {
	star, kk, ru := newUser(t, "kk"), newUser(t, "kk"), newUser(t, "ru")
	g := newGroup(t, star, "ВТ-21-1", "2026-09-01")
	joinGroup(t, kk, g.code)
	joinGroup(t, ru, g.code)
	path := fmt.Sprintf("/api/groups/%d", g.id)

	// bulk add: Friday Math every week, Friday Physics numerator only
	out := want(t, do(t, "POST", path+"/entries", star, map[string]any{"entries": []any{
		entry(4, "10:00", "11:20", "Математика", "every"), entry(4, "08:00", "09:20", "Физика", "num"),
	}}), 201)["entries"].([]any)
	math := int64(out[0].(map[string]any)["id"].(float64))
	phys := int64(out[1].(map[string]any)["id"].(float64))
	// building the timetable is silent
	if len(inbox(t, kk)) != 0 {
		t.Fatal("adding classes notified members")
	}
	// bad rows: index of the first bad one
	bad := want(t, do(t, "POST", path+"/entries", star, map[string]any{"entries": []any{entry(1, "08:00", "09:20", "A", "every"), entry(1, "10:00", "09:00", "B", "every")}}), 400)
	if bad["error"].(map[string]any)["index"] != float64(1) {
		t.Fatalf("bad row: %v", bad)
	}
	for _, e := range []map[string]any{entry(7, "08:00", "09:00", "A", "every"), entry(1, "8:00", "09:00", "A", "every"), entry(1, "08:00", "09:00", "", "every"),
		entry(1, "08:00", "09:00", "A", "odd"), {"t": "08:00", "end": "09:00", "subject": "no day"}} {
		want(t, do(t, "POST", path+"/entries", star, map[string]any{"entries": []any{e}}), 400)
	}
	want(t, do(t, "POST", path+"/entries", star, map[string]any{"entries": []any{}}), 400)
	old := MaxEntries
	MaxEntries = 3
	want(t, do(t, "POST", path+"/entries", star, map[string]any{"entries": []any{entry(0, "08:00", "09:00", "A", "every"), entry(0, "10:00", "11:00", "B", "every")}}), 400)
	MaxEntries = old

	// a member's merged view
	mine := want(t, do(t, "GET", "/api/groups/mine", kk, nil), 200)
	if len(mine["groups"].([]any)) != 1 || len(mine["entries"].([]any)) != 2 || mine["today"] != "2026-11-13" {
		t.Fatalf("mine: %v", mine)
	}

	// one-day room change today (Friday, numerator week)
	want(t, do(t, "PUT", fmt.Sprintf("%s/entries/%d/overrides/2026-11-13", path, math), star, map[string]any{"room": "412"}), 200)
	msgs := inbox(t, kk)
	if len(msgs) != 1 || !strings.Contains(msgs[0], "ВТ-21-1: бүгін 10:00 Математика") || !strings.Contains(msgs[0], "305 → 412") || !strings.HasSuffix(msgs[0], "/timetable") {
		t.Fatalf("kk alert: %q", msgs)
	}
	if m := inbox(t, ru); len(m) != 1 || !strings.Contains(m[0], "сегодня") {
		t.Fatalf("ru alert: %q", m)
	}
	if len(inbox(t, star)) != 0 {
		t.Fatal("the starosta notified themselves")
	}
	// the same change again (double click, retry): no second notification
	want(t, do(t, "PUT", fmt.Sprintf("%s/entries/%d/overrides/2026-11-13", path, math), star, map[string]any{"room": "412"}), 200)
	if n := len(inbox(t, kk)); n != 1 {
		t.Fatalf("dedup: %d messages", n)
	}
	// a further change is a new message, and it says what changed from the previous state
	want(t, do(t, "PUT", fmt.Sprintf("%s/entries/%d/overrides/2026-11-13", path, math), star, map[string]any{"cancelled": true, "note": "Оқытушы ауырып қалды"}), 200)
	msgs = inbox(t, kk)
	if len(msgs) != 2 || !strings.Contains(msgs[1], "Математика — болмайды") || !strings.Contains(msgs[1], "ауырып") {
		t.Fatalf("cancel alert: %q", msgs)
	}
	// override precedence in the member's view: the cancelled override replaced the room change
	mine = want(t, do(t, "GET", "/api/groups/mine", kk, nil), 200)
	ovs := mine["overrides"].([]any)
	if len(ovs) != 1 || ovs[0].(map[string]any)["cancelled"] != true || ovs[0].(map[string]any)["room"] != nil {
		t.Fatalf("overrides: %v", ovs)
	}
	// override validation: a day the class does not occur on, the past, a denominator Friday for a numerator class
	want(t, do(t, "PUT", fmt.Sprintf("%s/entries/%d/overrides/2026-11-12", path, math), star, map[string]any{"room": "1"}), 400)
	want(t, do(t, "PUT", fmt.Sprintf("%s/entries/%d/overrides/2026-11-06", path, math), star, map[string]any{"room": "1"}), 400)
	want(t, do(t, "PUT", fmt.Sprintf("%s/entries/%d/overrides/2026-11-20", path, phys), star, map[string]any{"cancelled": true}), 400)
	want(t, do(t, "PUT", fmt.Sprintf("%s/entries/%d/overrides/2026-11-27", path, phys), star, map[string]any{"cancelled": true}), 200)
	want(t, do(t, "PUT", fmt.Sprintf("%s/entries/%d/overrides/2026-11-20", path, math), star, map[string]any{}), 400)
	want(t, do(t, "PUT", fmt.Sprintf("%s/entries/%d/overrides/2026-11-20", path, math), star, map[string]any{"t": "12:00"}), 400)
	want(t, do(t, "PUT", fmt.Sprintf("%s/entries/%d/overrides/2026-11-20", path, math), star, map[string]any{"t": "12:00", "end": "11:00"}), 400)
	want(t, do(t, "PUT", fmt.Sprintf("%s/entries/%d/overrides/bad-date", path, math), star, map[string]any{"room": "1"}), 400)
	want(t, do(t, "PUT", fmt.Sprintf("%s/entries/%d/overrides/2026-11-20", path, math), kk, map[string]any{"room": "1"}), 403)
	want(t, do(t, "PUT", fmt.Sprintf("%s/entries/999999/overrides/2026-11-20", path), star, map[string]any{"room": "1"}), 404)
	// next Friday: another time
	want(t, do(t, "PUT", fmt.Sprintf("%s/entries/%d/overrides/2026-11-20", path, math), star, map[string]any{"t": "11:30", "end": "12:50"}), 200)
	if m := inbox(t, kk); !strings.Contains(m[len(m)-1], "20.11, жұма") || !strings.Contains(m[len(m)-1], "10:00–11:20 → 11:30–12:50") {
		t.Fatalf("time alert: %q", m[len(m)-1])
	}
	// reverting today's cancellation tells members the class is on
	before := len(inbox(t, kk))
	want(t, do(t, "DELETE", fmt.Sprintf("%s/entries/%d/overrides/2026-11-13", path, math), star, nil), 200)
	if m := inbox(t, kk); len(m) != before+1 || !strings.Contains(m[len(m)-1], "әдеттегідей") {
		t.Fatalf("restore alert: %q", m)
	}
	want(t, do(t, "DELETE", fmt.Sprintf("%s/entries/%d/overrides/2026-11-13", path, math), star, nil), 404)

	// permanent change: one message naming the change
	before = len(inbox(t, kk))
	e := entry(4, "10:00", "11:20", "Математика", "every")
	e["room"] = "214"
	want(t, do(t, "PATCH", fmt.Sprintf("%s/entries/%d", path, math), star, e), 200)
	if m := inbox(t, kk); len(m) != before+1 || !strings.Contains(m[len(m)-1], "кесте өзгерді") || !strings.Contains(m[len(m)-1], "ауд. 305 → 214") {
		t.Fatalf("edit alert: %q", m)
	}
	// saving without a change, or with notify:false, is silent
	want(t, do(t, "PATCH", fmt.Sprintf("%s/entries/%d", path, math), star, e), 200)
	e["teacher"] = "Typo fix"
	e["notify"] = false
	want(t, do(t, "PATCH", fmt.Sprintf("%s/entries/%d", path, math), star, e), 200)
	if len(inbox(t, kk)) != before+1 {
		t.Fatal("silent edits notified")
	}
	want(t, do(t, "PATCH", fmt.Sprintf("%s/entries/%d", path, math), star, map[string]any{"wd": 9}), 400)
	want(t, do(t, "PATCH", fmt.Sprintf("%s/entries/999999", path), star, e), 404)
	// another group's starosta cannot touch this group's entries
	other := newUser(t, "kk")
	og := newGroup(t, other, "Other", "")
	want(t, do(t, "PATCH", fmt.Sprintf("/api/groups/%d/entries/%d", og.id, math), other, e), 404)
	want(t, do(t, "DELETE", fmt.Sprintf("/api/groups/%d/entries/%d", og.id, math), other, nil), 404)

	// removing a class
	want(t, do(t, "DELETE", fmt.Sprintf("%s/entries/%d", path, phys), star, nil), 200)
	if m := inbox(t, ru); !strings.Contains(m[len(m)-1], "пара убрана из расписания") || !strings.Contains(m[len(m)-1], "Физика") {
		t.Fatalf("delete alert: %q", m[len(m)-1])
	}
	if count(t, `select count(*) from group_timetable_overrides where entry_id = $1`, phys) != 0 {
		t.Fatal("overrides of a removed class survived")
	}

	// the category switch: off → inbox only (notify drops the delivery, keeps the row)
	if count(t, `select count(*) from notify_outbox where user_id = $1 and category = 'groups'`, kk) == 0 {
		t.Fatal("alerts did not go through the notify outbox")
	}
}

func TestBroadcasts(t *testing.T) {
	star, mem := newUser(t, "kk"), newUser(t, "kk")
	g := newGroup(t, star, "ЮР-23-3", "")
	joinGroup(t, mem, g.code)
	path := fmt.Sprintf("/api/groups/%d/broadcasts", g.id)

	want(t, do(t, "POST", path, star, map[string]any{"body": ""}), 400)
	want(t, do(t, "POST", path, star, map[string]any{"body": strings.Repeat("a", 1001)}), 400)
	want(t, do(t, "POST", path, star, map[string]any{"body": "x", "link_url": "javascript:alert(1)"}), 400)
	want(t, do(t, "POST", path, star, map[string]any{"body": "x", "due_date": "tomorrow"}), 400)
	b := want(t, do(t, "POST", path, star, map[string]any{"body": "СӨЖ-ді <b>жұмаға</b> дейін тапсыру", "due_date": "2026-11-20", "link_url": "https://forms.gle/x"}), 201)["broadcast"].(map[string]any)
	if b["due_date"] != "2026-11-20" {
		t.Fatalf("broadcast: %v", b)
	}
	m := inbox(t, mem)
	if len(m) != 1 || !strings.Contains(m[0], "старостаның хабарламасы") || !strings.Contains(m[0], "<b>жұмаға</b>") || !strings.Contains(m[0], "20.11.2026") ||
		!strings.HasSuffix(m[0], fmt.Sprintf("/group?id=%d", g.id)) {
		t.Fatalf("broadcast inbox: %q", m)
	}
	mine := want(t, do(t, "GET", "/api/groups/mine", mem, nil), 200)
	if bs := mine["broadcasts"].([]any); len(bs) != 1 || bs[0].(map[string]any)["due_date"] != "2026-11-20" {
		t.Fatalf("mine broadcasts: %v", bs)
	}
	for i := 1; i < MaxBroadcasts; i++ {
		want(t, do(t, "POST", path, star, map[string]any{"body": fmt.Sprintf("n%d", i)}), 201)
	}
	want(t, do(t, "POST", path, star, map[string]any{"body": "one too many"}), 429)
}

func TestToday(t *testing.T) {
	star, mem, lonely := newUser(t, "kk"), newUser(t, "ru"), newUser(t, "kk")
	g := newGroup(t, star, "ВТ-21-1", "2026-09-01")
	joinGroup(t, mem, g.code)
	path := fmt.Sprintf("/api/groups/%d", g.id)
	out := want(t, do(t, "POST", path+"/entries", star, map[string]any{"entries": []any{
		entry(4, "10:00", "11:20", "Математика", "every"), entry(4, "08:00", "09:20", "Физика", "num"), entry(4, "12:00", "13:20", "Химия", "den"),
	}}), 201)["entries"].([]any)
	want(t, do(t, "PUT", fmt.Sprintf("%s/entries/%d/overrides/2026-11-13", path, int64(out[0].(map[string]any)["id"].(float64))), star, map[string]any{"room": "412"}), 200)

	text, ok, err := Today(ctx, mem, "ru", Now())
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if !strings.Contains(text, "числитель") || !strings.Contains(text, "08:00 Физика") || !strings.Contains(text, "ауд. 412 (изменено)") || strings.Contains(text, "Химия") {
		t.Fatalf("today: %s", text)
	}
	if _, ok, err := Today(ctx, lonely, "kk", Now()); ok || err != nil {
		t.Fatal("a student without a group got a timetable", ok, err)
	}
	t.Setenv("FEATURE_GROUPS", "off")
	if _, ok, _ := Today(ctx, mem, "ru", Now()); ok {
		t.Fatal("switch off")
	}
	want(t, do(t, "GET", "/api/groups/mine", mem, nil), 404)
}

func TestHugeAndHostileInput(t *testing.T) {
	star := newUser(t, "kk")
	g := newGroup(t, star, "Q-1", "")
	path := fmt.Sprintf("/api/groups/%d", g.id)
	big := `{"entries":[` + strings.Repeat(`{"wd":1,"t":"08:00","end":"09:00","subject":"x"},`, 3000) + `{}]}`
	if w := do(t, "POST", path+"/entries", star, big); w.Code != 400 {
		t.Fatalf("huge body: %d", w.Code)
	}
	for _, body := range []string{`{"entries":"x"}`, `{"entries":[{"wd":"1"}]}`, `{"entries":[{"wd":1,"t":"08:00","end":"09:00","subject":"a\u0000"}]}`, `[`, `null`} {
		if w := do(t, "POST", path+"/entries", star, body); w.Code != 400 {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	for _, body := range []string{`{"name":5}`, `{}`, `{"semester_start":"x"}`, `{"name":"a\u0000b"}`} {
		if w := do(t, "PATCH", path, star, body); w.Code != 400 {
			t.Errorf("patch %s: %d", body, w.Code)
		}
	}
	want(t, do(t, "PATCH", path, star, map[string]any{"semester_start": "2027-01-12", "name": "Q-2"}), 200)
	if g := want(t, do(t, "PATCH", path, star, map[string]any{"semester_start": ""}), 200)["group"].(map[string]any); g["semester_start"] != nil || g["name"] != "Q-2" {
		t.Fatalf("clear start: %v", g)
	}
	for _, body := range []string{`{"code":5}`, `{"code":"` + strings.Repeat("A", 5000) + `"}`, `{"code":"\u0000"}`} {
		if w := do(t, "POST", "/api/groups/join", newUser(t, "kk"), body); w.Code != 400 && w.Code != 404 {
			t.Errorf("join %s: %d", body[:min(len(body), 20)], w.Code)
		}
	}
	if w := do(t, "PUT", path+"/entries/1/overrides/2026-11-20", star, `{"room":"`+strings.Repeat("я", 41)+`"}`); w.Code != 400 && w.Code != 404 {
		t.Errorf("long room: %d", w.Code)
	}
	if w := do(t, "POST", path+"/broadcasts", star, `{"body":["x"]}`); w.Code != 400 {
		t.Errorf("broadcast array: %d", w.Code)
	}
}
