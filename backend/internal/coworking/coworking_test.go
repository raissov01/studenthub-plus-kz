package coworking

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

var seq atomic.Int64

func TestMain(m *testing.M) {
	os.Setenv("SESSION_SECRET", strings.Repeat("w", 48))
	os.Setenv("RATE_WRITE_PER_MIN", "100000")
	os.Setenv("COWORKING_WRITES_PER_HOUR", "100000")
	os.Setenv("COWORKING_QR_PER_MIN", "100000")
	os.Setenv("FEATURE_COWORKING", "true")
	os.Setenv("DB_MAX_CONNS", "8")
	os.Exit(testdb.Main(m, "coworking"))
}

var ctx = context.Background()

var mux = func() *http.ServeMux { m := http.NewServeMux(); Routes(m); return m }()

// at sets the clock to an Almaty wall time («2026-12-10 09:30») for the rest of the test.
func at(t *testing.T, wall string) time.Time {
	t.Helper()
	tm, err := time.ParseInLocation("2006-01-02 15:04", wall, Almaty)
	if err != nil {
		t.Fatal(err)
	}
	Now = func() time.Time { return tm }
	t.Cleanup(func() { Now = time.Now })
	return tm
}

func iso(wall string) string {
	tm, err := time.ParseInLocation("2006-01-02 15:04", wall, Almaty)
	if err != nil {
		panic(err)
	}
	return tm.Format(time.RFC3339)
}

func newUser(t *testing.T, role string) int64 {
	t.Helper()
	testdb.Need(t)
	var id int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `insert into users (telegram_id, name, role, university, consent_at)
			values ($1, $2, $3::user_role, 'Test University', now()) returning id`, 80000+seq.Add(1), fmt.Sprintf("Secret Name %d", seq.Load()), role).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

type fixture struct {
	space  int64
	slug   string
	seats  []int64
	tokens []string
}

// newSpace makes an open 9–18 space with one seat per capacity given.
func newSpace(t *testing.T, capacities ...int) fixture {
	t.Helper()
	testdb.Need(t)
	f := fixture{slug: fmt.Sprintf("test-space-%d", seq.Add(1))}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `insert into coworking_spaces (slug, name_kk, name_ru, location, open_hour, close_hour)
			values ($1, 'Тест кеңістік', 'Тест пространство', 'Корпус 1, 2-қабат', 9, 18) returning id`, f.slug).Scan(&f.space); err != nil {
			return err
		}
		for i, c := range capacities {
			tok, _ := newToken()
			var id int64
			if err := tx.QueryRow(ctx, `insert into coworking_seats (space_id, label, capacity, x, y, w, h, qr_token)
				values ($1, $2, $3, $4, 10, 40, 40, $5) returning id`, f.space, fmt.Sprintf("A%d", i+1), c, 50*i, tok).Scan(&id); err != nil {
				return err
			}
			f.seats, f.tokens = append(f.seats, id), append(f.tokens, tok)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func do(t *testing.T, method, path string, uid int64, body any) *httptest.ResponseRecorder {
	t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	r.Header.Set("Origin", "https://studenthub-plus-kz.vercel.app")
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
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %q: %v", w.Body, err)
	}
	return out
}

func wantErr(t *testing.T, w *httptest.ResponseRecorder, code int, errCode string) {
	t.Helper()
	out := want(t, w, code)
	e, _ := out["error"].(map[string]any)
	if e == nil || e["code"] != errCode {
		t.Fatalf("want error %q, got %v", errCode, out)
	}
}

func book(t *testing.T, uid, seat int64, wall string, hours, party int) *httptest.ResponseRecorder {
	t.Helper()
	return do(t, "POST", "/api/coworking/bookings", uid, map[string]any{"seat_id": seat, "starts_at": iso(wall), "hours": hours, "party_size": party})
}

func bookingOf(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	return want(t, w, 201)["booking"].(map[string]any)
}

func TestConcurrentDoubleBooking(t *testing.T) {
	at(t, "2026-12-10 09:30")
	f := newSpace(t, 1)
	for round := 0; round < 5; round++ {
		users := []int64{newUser(t, "student"), newUser(t, "student")}
		codes := make([]int, 2)
		bodies := make([]string, 2)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range users {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				w := book(t, users[i], f.seats[0], fmt.Sprintf("2026-12-1%d 10:00", round+1), 1, 1)
				codes[i], bodies[i] = w.Code, w.Body.String()
			}(i)
		}
		close(start)
		wg.Wait()
		won, lost := 0, 0
		for i := range codes {
			switch {
			case codes[i] == 201:
				won++
			case codes[i] == 409 && strings.Contains(bodies[i], `"seat_taken"`):
				lost++
			default:
				t.Fatalf("round %d: unexpected %d %s", round, codes[i], bodies[i])
			}
		}
		if won != 1 || lost != 1 {
			t.Fatalf("round %d: won %d lost %d", round, won, lost)
		}
	}
}

func TestAdjacentSlotsAndOverlap(t *testing.T) {
	at(t, "2026-12-10 09:30")
	f := newSpace(t, 1)
	a, b, c := newUser(t, "student"), newUser(t, "student"), newUser(t, "student")
	bk := bookingOf(t, book(t, a, f.seats[0], "2026-12-10 10:00", 1, 1))
	if bk["starts_at"] != "2026-12-10T10:00:00+05:00" || bk["ends_at"] != "2026-12-10T11:00:00+05:00" ||
		bk["checkin_deadline"] != "2026-12-10T10:15:00+05:00" || bk["status"] != "booked" || bk["seat_label"] != "A1" ||
		bk["space_slug"] != f.slug || bk["space_name_ru"] != "Тест пространство" || bk["checked_in_at"] != nil {
		t.Fatalf("booking: %v", bk)
	}
	bookingOf(t, book(t, b, f.seats[0], "2026-12-10 11:00", 1, 1))
	wantErr(t, book(t, c, f.seats[0], "2026-12-10 10:00", 2, 1), 409, "seat_taken")
	wantErr(t, book(t, c, f.seats[0], "2026-12-10 09:00", 2, 1), 409, "seat_taken")
	bookingOf(t, book(t, c, f.seats[0], "2026-12-10 12:00", 2, 1))
}

func TestDailyLimit(t *testing.T) {
	at(t, "2026-12-10 09:30")
	f := newSpace(t, 1, 1)
	u := newUser(t, "student")
	first := bookingOf(t, book(t, u, f.seats[0], "2026-12-10 10:00", 1, 1))
	wantErr(t, book(t, u, f.seats[1], "2026-12-10 14:00", 2, 1), 409, "daily_limit")
	bookingOf(t, book(t, u, f.seats[1], "2026-12-11 14:00", 2, 1)) // another day is fine
	want(t, do(t, "DELETE", fmt.Sprintf("/api/coworking/bookings/%v", first["id"]), u, nil), 200)
	bookingOf(t, book(t, u, f.seats[1], "2026-12-10 14:00", 1, 1)) // cancelled frees the day
	// the database refuses a second active row for the day even when the Go check is bypassed
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into coworking_bookings (seat_id, user_id, starts_at, ends_at, booking_date, party_size, checkin_deadline)
			values ($1, $2, '2026-12-10 16:00+05', '2026-12-10 17:00+05', '2026-12-10', 1, '2026-12-10 16:15+05')`, f.seats[0], u)
		return err
	})
	if code, constraint := pgCode(err); code != "23505" || constraint != "coworking_bookings_one_per_day" {
		t.Fatalf("db daily limit: %v", err)
	}
}

func TestTimeValidation(t *testing.T) {
	at(t, "2026-12-10 11:30")
	f := newSpace(t, 1, 1, 1, 1, 1, 1)
	bad := []struct {
		name  string
		start string
		hours int
	}{
		{"not on the hour", iso("2026-12-10 12:30"), 1},
		{"before opening", iso("2026-12-10 08:00"), 1},
		{"ends after closing", iso("2026-12-10 17:00"), 2},
		{"at closing", iso("2026-12-10 18:00"), 1},
		{"past hour", iso("2026-12-10 10:00"), 1},
		{"past hour, 2 hours", iso("2026-12-10 10:00"), 2},
		{"yesterday", iso("2026-12-09 12:00"), 1},
		{"beyond 6 days", iso("2026-12-17 10:00"), 1},
		{"3 hours", iso("2026-12-10 13:00"), 3},
		{"0 hours", iso("2026-12-10 13:00"), 0},
		{"not RFC 3339", "2026-12-10 13:00", 1},
		{"seconds", "2026-12-10T13:00:30+05:00", 1},
	}
	u := newUser(t, "student")
	for _, c := range bad {
		w := do(t, "POST", "/api/coworking/bookings", u, map[string]any{"seat_id": f.seats[0], "starts_at": c.start, "hours": c.hours, "party_size": 1})
		if w.Code != 422 || !strings.Contains(w.Body.String(), `"invalid_time"`) {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body)
		}
	}
	good := []struct {
		name  string
		start string
		hours int
	}{
		{"running hour (walk-in)", iso("2026-12-10 11:00"), 1},
		{"last hour", iso("2026-12-11 17:00"), 1},
		{"6 days ahead", iso("2026-12-16 09:00"), 2},
		{"UTC offset on the hour", "2026-12-12T08:00:00Z", 1}, // 13:00 Almaty
		{"tomorrow 2h", iso("2026-12-13 16:00"), 2},
	}
	for i, c := range good {
		w := do(t, "POST", "/api/coworking/bookings", newUser(t, "student"), map[string]any{"seat_id": f.seats[i+1], "starts_at": c.start, "hours": c.hours, "party_size": 1})
		if w.Code != 201 {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body)
		}
	}
	// a walk-in gets 15 minutes from booking time, not from the slot start
	at(t, "2026-12-10 11:40")
	bk := bookingOf(t, book(t, newUser(t, "student"), f.seats[0], "2026-12-10 11:00", 1, 1))
	if bk["checkin_deadline"] != "2026-12-10T11:55:00+05:00" {
		t.Fatalf("walk-in deadline: %v", bk["checkin_deadline"])
	}
	// bad body and unknown seat
	wantErr(t, do(t, "POST", "/api/coworking/bookings", u, "nope"), 400, "bad_request")
	wantErr(t, book(t, u, 999999999, "2026-12-11 10:00", 1, 1), 404, "seat_not_found")
	wantErr(t, book(t, 0, f.seats[0], "2026-12-11 10:00", 1, 1), 401, "unauthorized")
}

func TestInactiveSeatOrSpace(t *testing.T) {
	at(t, "2026-12-10 09:30")
	f := newSpace(t, 1, 1)
	u := newUser(t, "student")
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update coworking_seats set active = false where id = $1`, f.seats[0])
		return err
	}); err != nil {
		t.Fatal(err)
	}
	wantErr(t, book(t, u, f.seats[0], "2026-12-10 10:00", 1, 1), 404, "seat_not_found")
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update coworking_spaces set active = false where id = $1`, f.space)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	wantErr(t, book(t, u, f.seats[1], "2026-12-10 10:00", 1, 1), 404, "seat_not_found")
	want(t, do(t, "GET", "/api/coworking/spaces/"+f.slug, 0, nil), 404)
	wantErr(t, do(t, "GET", "/api/coworking/seat/"+f.tokens[1], 0, nil), 404, "seat_not_found")
}

func TestNoShowReleasesSeat(t *testing.T) {
	at(t, "2026-12-10 09:30")
	f := newSpace(t, 1)
	a, b := newUser(t, "student"), newUser(t, "student")
	first := bookingOf(t, book(t, a, f.seats[0], "2026-12-10 10:00", 1, 1))
	at(t, "2026-12-10 10:15") // the deadline itself still holds the seat
	wantErr(t, book(t, b, f.seats[0], "2026-12-10 10:00", 1, 1), 409, "seat_taken")
	at(t, "2026-12-10 10:16")
	d := want(t, do(t, "GET", "/api/coworking/spaces/"+f.slug, 0, nil), 200)
	if busy := d["seats"].([]any)[0].(map[string]any)["busy"].([]any); len(busy) != 0 {
		t.Fatalf("no-show still busy: %v", busy)
	}
	if d["space"].(map[string]any)["seats_free_now"].(float64) != 1 {
		t.Fatalf("free now: %v", d["space"])
	}
	q := want(t, do(t, "GET", "/api/coworking/seat/"+f.tokens[0], 0, nil), 200)
	if q["state"] != "free" || q["free_until"] != "2026-12-10T18:00:00+05:00" || q["busy_until"] != nil {
		t.Fatalf("seat after no-show: %v", q)
	}
	mine := want(t, do(t, "GET", "/api/coworking/bookings/mine", a, nil), 200)["bookings"].([]any)
	if len(mine) != 1 || mine[0].(map[string]any)["status"] != "no_show" {
		t.Fatalf("mine after no-show: %v", mine)
	}
	// someone else takes the running hour as a walk-in; the stored row becomes no_show
	bookingOf(t, book(t, b, f.seats[0], "2026-12-10 10:00", 1, 1))
	var st string
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select status from coworking_bookings where id = $1`, int64(first["id"].(float64))).Scan(&st)
	}); err != nil || st != "no_show" {
		t.Fatalf("stored status %q %v", st, err)
	}
	// the seat went to someone else, but the no-show closes that day for a (any seat); other days stay open
	wantErr(t, book(t, a, f.seats[0], "2026-12-10 14:00", 1, 1), 409, "no_show_limit")
	bookingOf(t, book(t, a, f.seats[0], "2026-12-11 14:00", 1, 1))
}

func TestCheckInWindow(t *testing.T) {
	at(t, "2026-12-10 09:30")
	f := newSpace(t, 1, 1)
	a, b, c := newUser(t, "student"), newUser(t, "student"), newUser(t, "student")
	bookingOf(t, book(t, a, f.seats[0], "2026-12-10 11:00", 1, 1))
	bookingOf(t, book(t, b, f.seats[1], "2026-12-10 12:00", 1, 1))
	ci := func(uid int64, tok string) *httptest.ResponseRecorder {
		return do(t, "POST", "/api/coworking/seat/"+tok+"/check-in", uid, nil)
	}
	at(t, "2026-12-10 10:49")
	wantErr(t, ci(a, f.tokens[0]), 409, "too_early")
	q := want(t, do(t, "GET", "/api/coworking/seat/"+f.tokens[0], a, nil), 200)
	if q["can_check_in"] != false || q["my_booking"] == nil {
		t.Fatalf("before window: %v", q)
	}
	at(t, "2026-12-10 10:50")
	q = want(t, do(t, "GET", "/api/coworking/seat/"+f.tokens[0], a, nil), 200)
	if q["can_check_in"] != true {
		t.Fatalf("window open: %v", q)
	}
	wantErr(t, ci(c, f.tokens[0]), 404, "no_booking") // no booking of c's on this seat
	wantErr(t, ci(a, f.tokens[1]), 404, "no_booking") // a's booking is on another seat
	wantErr(t, ci(a, "not-a-real-token-xxxxxxx"), 404, "no_booking")
	bk := want(t, ci(a, f.tokens[0]), 200)["booking"].(map[string]any)
	if bk["status"] != "checked_in" || bk["checked_in_at"] != "2026-12-10T10:50:00+05:00" {
		t.Fatalf("checked in: %v", bk)
	}
	want(t, ci(a, f.tokens[0]), 200) // repeated scan answers the same booking
	at(t, "2026-12-10 11:10")
	q = want(t, do(t, "GET", "/api/coworking/seat/"+f.tokens[0], 0, nil), 200)
	if q["state"] != "occupied" || q["busy_until"] != "2026-12-10T12:00:00+05:00" || q["free_until"] != nil {
		t.Fatalf("occupied: %v", q)
	}
	// b misses the 12:15 deadline
	at(t, "2026-12-10 12:16")
	wantErr(t, ci(b, f.tokens[1]), 409, "expired")
	wantErr(t, ci(b, f.tokens[1]), 409, "expired")
	// checked in stays occupied until the end even after the deadline
	at(t, "2026-12-10 11:59")
	q = want(t, do(t, "GET", "/api/coworking/seat/"+f.tokens[0], 0, nil), 200)
	if q["state"] != "occupied" {
		t.Fatalf("still occupied: %v", q)
	}
}

func TestSeatStates(t *testing.T) {
	at(t, "2026-12-10 09:30")
	f := newSpace(t, 1)
	a, b := newUser(t, "student"), newUser(t, "student")
	bookingOf(t, book(t, a, f.seats[0], "2026-12-10 13:00", 1, 1))
	bookingOf(t, book(t, b, f.seats[0], "2026-12-10 14:00", 2, 1))
	q := want(t, do(t, "GET", "/api/coworking/seat/"+f.tokens[0], 0, nil), 200)
	if q["state"] != "free" || q["free_until"] != "2026-12-10T13:00:00+05:00" || q["my_booking"] != nil || q["can_check_in"] != false {
		t.Fatalf("free: %v", q)
	}
	if s := q["seat"].(map[string]any); s["label"] != "A1" || s["capacity"].(float64) != 1 {
		t.Fatalf("seat: %v", s)
	}
	if sp := q["space"].(map[string]any); sp["slug"] != f.slug || sp["open_hour"].(float64) != 9 || sp["close_hour"].(float64) != 18 {
		t.Fatalf("space: %v", sp)
	}
	at(t, "2026-12-10 13:05")
	q = want(t, do(t, "GET", "/api/coworking/seat/"+f.tokens[0], 0, nil), 200)
	if q["state"] != "booked" || q["busy_until"] != "2026-12-10T16:00:00+05:00" || q["free_until"] != nil {
		t.Fatalf("booked: %v", q)
	}
	at(t, "2026-12-10 08:59")
	if q = want(t, do(t, "GET", "/api/coworking/seat/"+f.tokens[0], 0, nil), 200); q["state"] != "closed" {
		t.Fatalf("closed: %v", q)
	}
	at(t, "2026-12-10 18:00")
	if q = want(t, do(t, "GET", "/api/coworking/seat/"+f.tokens[0], 0, nil), 200); q["state"] != "closed" {
		t.Fatalf("closed: %v", q)
	}
	wantErr(t, do(t, "GET", "/api/coworking/seat/"+strings.Repeat("z", 22), 0, nil), 404, "seat_not_found")
	wantErr(t, do(t, "GET", "/api/coworking/seat/short", 0, nil), 404, "seat_not_found")
}

func TestCancelRules(t *testing.T) {
	at(t, "2026-12-10 09:30")
	f := newSpace(t, 1, 1)
	a, b := newUser(t, "student"), newUser(t, "student")
	bk := bookingOf(t, book(t, a, f.seats[0], "2026-12-10 10:00", 1, 1))
	path := fmt.Sprintf("/api/coworking/bookings/%v", bk["id"])
	wantErr(t, do(t, "DELETE", path, b, nil), 404, "not_found") // not b's
	out := want(t, do(t, "DELETE", path, a, nil), 200)["booking"].(map[string]any)
	if out["status"] != "cancelled" {
		t.Fatalf("cancelled: %v", out)
	}
	wantErr(t, do(t, "DELETE", path, a, nil), 409, "not_cancellable")
	wantErr(t, do(t, "DELETE", "/api/coworking/bookings/999999999", a, nil), 404, "not_found")
	// a checked-in booking may be cancelled (leaving early) until it ends
	bk = bookingOf(t, book(t, b, f.seats[1], "2026-12-10 10:00", 2, 1))
	at(t, "2026-12-10 10:05")
	want(t, do(t, "POST", "/api/coworking/seat/"+f.tokens[1]+"/check-in", b, nil), 200)
	at(t, "2026-12-10 11:30")
	out = want(t, do(t, "DELETE", fmt.Sprintf("/api/coworking/bookings/%v", bk["id"]), b, nil), 200)["booking"].(map[string]any)
	if out["status"] != "cancelled" {
		t.Fatalf("checked-in cancel: %v", out)
	}
	// once a booking ended (or became a no-show) it cannot be cancelled
	c := newUser(t, "student")
	bk = bookingOf(t, book(t, c, f.seats[0], "2026-12-10 12:00", 1, 1))
	at(t, "2026-12-10 12:20")
	wantErr(t, do(t, "DELETE", fmt.Sprintf("/api/coworking/bookings/%v", bk["id"]), c, nil), 409, "not_cancellable")
}

func TestPartySize(t *testing.T) {
	at(t, "2026-12-10 09:30")
	f := newSpace(t, 1, 2)
	wantErr(t, book(t, newUser(t, "student"), f.seats[0], "2026-12-10 10:00", 1, 2), 422, "invalid_party")
	wantErr(t, book(t, newUser(t, "student"), f.seats[1], "2026-12-10 10:00", 1, 3), 422, "invalid_party")
	wantErr(t, book(t, newUser(t, "student"), f.seats[1], "2026-12-10 10:00", 1, -1), 422, "invalid_party")
	if bk := bookingOf(t, book(t, newUser(t, "student"), f.seats[1], "2026-12-10 10:00", 1, 2)); bk["party_size"].(float64) != 2 {
		t.Fatalf("party: %v", bk)
	}
	if bk := bookingOf(t, book(t, newUser(t, "student"), f.seats[1], "2026-12-10 11:00", 1, 1)); bk["party_size"].(float64) != 1 {
		t.Fatalf("party: %v", bk)
	}
	// omitted party_size means 1
	w := do(t, "POST", "/api/coworking/bookings", newUser(t, "student"), map[string]any{"seat_id": f.seats[0], "starts_at": iso("2026-12-10 12:00"), "hours": 1})
	if bk := bookingOf(t, w); bk["party_size"].(float64) != 1 {
		t.Fatalf("default party: %v", bk)
	}
	// a two-person table cannot shrink while a future booking is for two
	admin := newUser(t, "admin")
	wantErr(t, do(t, "PUT", fmt.Sprintf("/api/admin/coworking/seats/%d", f.seats[1]), admin, map[string]any{"capacity": 1}), 409, "seat_has_bookings")
}

func TestPrivacy(t *testing.T) {
	at(t, "2026-12-10 09:30")
	f := newSpace(t, 1)
	a, b := newUser(t, "student"), newUser(t, "student")
	bookingOf(t, book(t, a, f.seats[0], "2026-12-10 10:00", 1, 1))
	var name string
	if err := db.Tx(ctx, func(tx pgx.Tx) error { return tx.QueryRow(ctx, `select name from users where id = $1`, a).Scan(&name) }); err != nil {
		t.Fatal(err)
	}
	for _, viewer := range []int64{0, b} {
		for _, path := range []string{"/api/coworking/spaces/" + f.slug, "/api/coworking/spaces/" + f.slug + "?date=2026-12-10", "/api/coworking/seat/" + f.tokens[0], "/api/coworking/spaces"} {
			w := do(t, "GET", path, viewer, nil)
			body := w.Body.String()
			if w.Code != 200 || strings.Contains(body, name) || strings.Contains(body, "user") || strings.Contains(body, `"mine":true`) {
				t.Fatalf("viewer %d %s: %d %s", viewer, path, w.Code, body)
			}
		}
		q := want(t, do(t, "GET", "/api/coworking/seat/"+f.tokens[0], viewer, nil), 200)
		busy := q["busy"].([]any)
		if len(busy) != 1 || q["my_booking"] != nil {
			t.Fatalf("viewer %d: %v", viewer, q)
		}
		for k := range busy[0].(map[string]any) {
			if k != "starts_at" && k != "ends_at" && k != "state" && k != "mine" {
				t.Fatalf("busy leaks %q", k)
			}
		}
	}
	d := want(t, do(t, "GET", "/api/coworking/spaces/"+f.slug, a, nil), 200)
	busy := d["seats"].([]any)[0].(map[string]any)["busy"].([]any)
	if len(busy) != 1 || busy[0].(map[string]any)["mine"] != true || busy[0].(map[string]any)["state"] != "booked" {
		t.Fatalf("own busy: %v", busy)
	}
	if mine := want(t, do(t, "GET", "/api/coworking/bookings/mine", b, nil), 200)["bookings"].([]any); len(mine) != 0 {
		t.Fatalf("b sees a's booking: %v", mine)
	}
}

func TestSpacesListAndDetail(t *testing.T) {
	at(t, "2026-12-10 10:20")
	f := newSpace(t, 1, 2, 1)
	bookingOf(t, book(t, newUser(t, "student"), f.seats[0], "2026-12-10 10:00", 1, 1))
	out := want(t, do(t, "GET", "/api/coworking/spaces", 0, nil), 200)
	var mine map[string]any
	for _, s := range out["spaces"].([]any) {
		if s.(map[string]any)["slug"] == f.slug {
			mine = s.(map[string]any)
		}
	}
	if mine == nil || mine["seats_total"].(float64) != 3 || mine["seats_free_now"].(float64) != 2 || mine["location"] != "Корпус 1, 2-қабат" {
		t.Fatalf("list: %v", mine)
	}
	if _, ok := mine["layout_w"]; ok {
		t.Fatalf("list carries layout: %v", mine)
	}
	d := want(t, do(t, "GET", "/api/coworking/spaces/"+f.slug+"?date=2026-12-11", 0, nil), 200)
	if d["date"] != "2026-12-11" || d["now"] != "2026-12-10T10:20:00+05:00" {
		t.Fatalf("detail: %v", d)
	}
	sp := d["space"].(map[string]any)
	if sp["layout_w"].(float64) != 1000 || sp["layout_h"].(float64) != 600 || sp["seats_free_now"].(float64) != 2 {
		t.Fatalf("detail space: %v", sp)
	}
	seats := d["seats"].([]any)
	if len(seats) != 3 || len(seats[0].(map[string]any)["busy"].([]any)) != 0 || seats[1].(map[string]any)["capacity"].(float64) != 2 {
		t.Fatalf("detail seats: %v", seats)
	}
	wantErr(t, do(t, "GET", "/api/coworking/spaces/"+f.slug+"?date=2026-13-01", 0, nil), 400, "bad_request")
	wantErr(t, do(t, "GET", "/api/coworking/spaces/"+f.slug+"?date=2026-12-30", 0, nil), 400, "bad_request")
	want(t, do(t, "GET", "/api/coworking/spaces/no-such-space", 0, nil), 404)
	at(t, "2026-12-10 19:00")
	out = want(t, do(t, "GET", "/api/coworking/spaces", 0, nil), 200)
	for _, s := range out["spaces"].([]any) {
		if s.(map[string]any)["slug"] == f.slug && s.(map[string]any)["seats_free_now"].(float64) != 0 {
			t.Fatalf("closed space has free seats: %v", s)
		}
	}
}

func TestFeatureSwitchOff(t *testing.T) {
	t.Setenv("FEATURE_COWORKING", "false")
	u := newUser(t, "admin")
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/coworking/spaces"}, {"GET", "/api/coworking/spaces/x"}, {"POST", "/api/coworking/bookings"},
		{"GET", "/api/coworking/bookings/mine"}, {"DELETE", "/api/coworking/bookings/1"}, {"GET", "/api/coworking/seat/" + strings.Repeat("a", 22)},
		{"POST", "/api/coworking/seat/" + strings.Repeat("a", 22) + "/check-in"}, {"GET", "/api/admin/coworking/spaces"},
		{"POST", "/api/admin/coworking/spaces"}, {"GET", "/api/admin/coworking/bookings"},
	} {
		wantErr(t, do(t, c.method, c.path, u, map[string]any{}), 404, "not_found")
	}
}

func TestAdminCRUD(t *testing.T) {
	at(t, "2026-12-10 09:30")
	admin, student := newUser(t, "admin"), newUser(t, "student")
	slug := fmt.Sprintf("admin-space-%d", seq.Add(1))
	space := map[string]any{"slug": slug, "name_kk": "Коворкинг", "name_ru": "Коворкинг", "location": "Корпус", "open_hour": 8, "close_hour": 20}
	wantErr(t, do(t, "POST", "/api/admin/coworking/spaces", student, space), 403, "forbidden")
	for field, v := range map[string]any{"slug": "Bad Slug", "name_kk": "x", "name_ru": "", "open_hour": 25, "close_hour": 8, "layout_w": 10, "name_en": "x"} {
		bad := map[string]any{}
		for k, x := range space {
			bad[k] = x
		}
		bad[field] = v
		w := do(t, "POST", "/api/admin/coworking/spaces", admin, bad)
		if w.Code != 400 || !strings.Contains(w.Body.String(), `"invalid_input"`) {
			t.Errorf("bad %s: %d %s", field, w.Code, w.Body)
		}
	}
	wantErr(t, do(t, "POST", "/api/admin/coworking/spaces", admin, map[string]any{"slug": "only-slug"}), 400, "invalid_input")
	wantErr(t, do(t, "POST", "/api/admin/coworking/spaces", admin, map[string]any{"slug": 5}), 400, "invalid_input")
	sp := want(t, do(t, "POST", "/api/admin/coworking/spaces", admin, space), 201)["space"].(map[string]any)
	if sp["layout_w"].(float64) != 1000 || sp["active"] != true || sp["name_en"] != nil {
		t.Fatalf("created: %v", sp)
	}
	wantErr(t, do(t, "POST", "/api/admin/coworking/spaces", admin, space), 409, "slug_taken")
	spaceID := int64(sp["id"].(float64))
	sp = want(t, do(t, "PUT", fmt.Sprintf("/api/admin/coworking/spaces/%d", spaceID), admin, map[string]any{"name_en": "Coworking", "close_hour": 22}), 200)["space"].(map[string]any)
	if sp["name_en"] != "Coworking" || sp["close_hour"].(float64) != 22 || sp["open_hour"].(float64) != 8 {
		t.Fatalf("edited: %v", sp)
	}
	wantErr(t, do(t, "PUT", fmt.Sprintf("/api/admin/coworking/spaces/%d", spaceID), admin, map[string]any{"close_hour": 8}), 400, "invalid_input")
	wantErr(t, do(t, "PUT", "/api/admin/coworking/spaces/999999999", admin, map[string]any{}), 404, "not_found")

	seatsPath := fmt.Sprintf("/api/admin/coworking/spaces/%d/seats", spaceID)
	seat := map[string]any{"label": "T1", "capacity": 2, "x": 100, "y": 100, "w": 80, "h": 40, "has_socket": true}
	for field, v := range map[string]any{"capacity": 3, "x": 990, "y": -1, "w": 0, "label": ""} {
		bad := map[string]any{}
		for k, x := range seat {
			bad[k] = x
		}
		bad[field] = v
		w := do(t, "POST", seatsPath, admin, bad)
		if w.Code != 400 || !strings.Contains(w.Body.String(), `"invalid_input"`) {
			t.Errorf("bad seat %s: %d %s", field, w.Code, w.Body)
		}
	}
	wantErr(t, do(t, "POST", "/api/admin/coworking/spaces/999999999/seats", admin, seat), 404, "not_found")
	st := want(t, do(t, "POST", seatsPath, admin, seat), 201)["seat"].(map[string]any)
	token := st["qr_token"].(string)
	if len(token) != 22 || st["has_socket"] != true || st["capacity"].(float64) != 2 {
		t.Fatalf("seat: %v", st)
	}
	wantErr(t, do(t, "POST", seatsPath, admin, seat), 409, "label_taken")
	seatID := int64(st["id"].(float64))
	seat2 := want(t, do(t, "POST", seatsPath, admin, map[string]any{"label": "T2", "capacity": 1, "x": 0, "y": 0, "w": 40, "h": 40}), 201)["seat"].(map[string]any)
	st = want(t, do(t, "PUT", fmt.Sprintf("/api/admin/coworking/seats/%d", seatID), admin, map[string]any{"x": 200, "has_socket": false}), 200)["seat"].(map[string]any)
	if st["x"].(float64) != 200 || st["has_socket"] != false || st["label"] != "T1" {
		t.Fatalf("seat edit: %v", st)
	}
	list := want(t, do(t, "GET", "/api/admin/coworking/spaces", admin, nil), 200)["spaces"].([]any)
	found := false
	for _, s := range list {
		if s.(map[string]any)["slug"] == slug {
			found = true
			seats := s.(map[string]any)["seats"].([]any)
			if len(seats) != 2 || seats[0].(map[string]any)["qr_token"] != token {
				t.Fatalf("admin list seats: %v", seats)
			}
		}
	}
	if !found {
		t.Fatal("admin list misses the space")
	}
	want(t, do(t, "GET", "/api/coworking/seat/"+token, 0, nil), 200)
	rot := want(t, do(t, "POST", fmt.Sprintf("/api/admin/coworking/seats/%d/rotate-qr", seatID), admin, nil), 200)
	newTok := rot["qr_token"].(string)
	if newTok == token || rot["seat"].(map[string]any)["qr_token"] != newTok {
		t.Fatalf("rotate: %v", rot)
	}
	wantErr(t, do(t, "GET", "/api/coworking/seat/"+token, 0, nil), 404, "seat_not_found")
	want(t, do(t, "GET", "/api/coworking/seat/"+newTok, 0, nil), 200)
	wantErr(t, do(t, "POST", "/api/admin/coworking/seats/999999999/rotate-qr", admin, nil), 404, "not_found")

	// bookings of the day, with the user for the admin only
	bk := bookingOf(t, book(t, student, seatID, "2026-12-10 10:00", 1, 2))
	day := want(t, do(t, "GET", fmt.Sprintf("/api/admin/coworking/bookings?space_id=%d&date=2026-12-10", spaceID), admin, nil), 200)
	rows := day["bookings"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["user"].(map[string]any)["id"].(float64) != float64(student) || rows[0].(map[string]any)["seat_label"] != "T1" {
		t.Fatalf("admin bookings: %v", day)
	}
	wantErr(t, do(t, "GET", "/api/admin/coworking/bookings?space_id=x", admin, nil), 400, "invalid_input")
	wantErr(t, do(t, "GET", fmt.Sprintf("/api/admin/coworking/bookings?space_id=%d&date=10.12.2026", spaceID), admin, nil), 400, "invalid_input")
	wantErr(t, do(t, "GET", fmt.Sprintf("/api/admin/coworking/bookings?space_id=%d", spaceID), student, nil), 403, "forbidden")
	out := want(t, do(t, "POST", fmt.Sprintf("/api/admin/coworking/bookings/%v/cancel", bk["id"]), admin, nil), 200)["booking"].(map[string]any)
	if out["status"] != "cancelled" {
		t.Fatalf("admin cancel: %v", out)
	}
	wantErr(t, do(t, "POST", fmt.Sprintf("/api/admin/coworking/bookings/%v/cancel", bk["id"]), admin, nil), 409, "not_cancellable")
	wantErr(t, do(t, "POST", "/api/admin/coworking/bookings/999999999/cancel", admin, nil), 404, "not_found")

	// delete: hard without bookings, soft (inactive) with
	d := want(t, do(t, "DELETE", fmt.Sprintf("/api/admin/coworking/seats/%v", seat2["id"]), admin, nil), 200)
	if d["soft"] != false {
		t.Fatalf("seat delete: %v", d)
	}
	d = want(t, do(t, "DELETE", fmt.Sprintf("/api/admin/coworking/seats/%d", seatID), admin, nil), 200)
	if d["soft"] != true {
		t.Fatalf("seat soft delete: %v", d)
	}
	wantErr(t, do(t, "GET", "/api/coworking/seat/"+newTok, 0, nil), 404, "seat_not_found")
	d = want(t, do(t, "DELETE", fmt.Sprintf("/api/admin/coworking/spaces/%d", spaceID), admin, nil), 200)
	if d["soft"] != true {
		t.Fatalf("space soft delete: %v", d)
	}
	want(t, do(t, "GET", "/api/coworking/spaces/"+slug, 0, nil), 404)
	empty := want(t, do(t, "POST", "/api/admin/coworking/spaces", admin, map[string]any{"slug": slug + "-e", "name_kk": "Бос", "name_ru": "Пусто", "open_hour": 9, "close_hour": 18}), 201)["space"].(map[string]any)
	if d = want(t, do(t, "DELETE", fmt.Sprintf("/api/admin/coworking/spaces/%v", empty["id"]), admin, nil), 200); d["soft"] != false {
		t.Fatalf("space delete: %v", d)
	}
	wantErr(t, do(t, "DELETE", fmt.Sprintf("/api/admin/coworking/spaces/%v", empty["id"]), admin, nil), 404, "not_found")
}

func TestDailySweep(t *testing.T) {
	f := newSpace(t, 1)
	u := newUser(t, "student")
	var id int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `insert into coworking_bookings (seat_id, user_id, starts_at, ends_at, booking_date, party_size, checkin_deadline)
			values ($1, $2, now() - interval '3 hours', now() - interval '2 hours', current_date, 1, now() - interval '165 minutes') returning id`, f.seats[0], u).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	var st string
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		if err := sweep(ctx, tx); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `select status from coworking_bookings where id = $1`, id).Scan(&st)
	})
	if err != nil || st != "no_show" {
		t.Fatalf("sweep: %q %v", st, err)
	}
}

func setClock(t *testing.T, fn func(*http.Request) time.Time) {
	t.Helper()
	clock = fn
	t.Cleanup(func() { clock = func(*http.Request) time.Time { return Now() } })
}

func dbStatus(t *testing.T, id any) string {
	t.Helper()
	var st string
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select status from coworking_bookings where id = $1`, int64(id.(float64))).Scan(&st)
	}); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestNoShowRebookCycleRefused(t *testing.T) {
	at(t, "2026-12-10 09:30")
	f := newSpace(t, 1, 1)
	u := newUser(t, "student")
	bookingOf(t, book(t, u, f.seats[0], "2026-12-10 10:00", 1, 1))
	at(t, "2026-12-10 10:16") // no check-in: the booking lapses; rebooking the running hour with a fresh deadline is refused
	wantErr(t, book(t, u, f.seats[0], "2026-12-10 10:00", 1, 1), 409, "no_show_limit")
	wantErr(t, book(t, u, f.seats[1], "2026-12-10 12:00", 1, 1), 409, "no_show_limit")
	// order: an invalid time or party still answers first
	wantErr(t, book(t, u, f.seats[1], "2026-12-10 12:30", 1, 1), 422, "invalid_time")
	wantErr(t, book(t, u, f.seats[1], "2026-12-10 12:00", 1, 2), 422, "invalid_party")
}

func TestCancelRebookStopsAtThree(t *testing.T) {
	at(t, "2026-12-10 09:30")
	f := newSpace(t, 1, 1, 1, 1, 1)
	u := newUser(t, "student")
	for i := 0; i < 3; i++ {
		bk := bookingOf(t, book(t, u, f.seats[0], "2026-12-10 10:00", 1, 1))
		if i < 2 {
			want(t, do(t, "DELETE", fmt.Sprintf("/api/coworking/bookings/%v", bk["id"]), u, nil), 200)
		} else {
			want(t, do(t, "DELETE", fmt.Sprintf("/api/coworking/bookings/%v", bk["id"]), u, nil), 200)
		}
	}
	wantErr(t, book(t, u, f.seats[0], "2026-12-10 10:00", 1, 1), 409, "daily_limit")
	bookingOf(t, book(t, u, f.seats[0], "2026-12-11 10:00", 1, 1)) // another day has its own 3

	// concurrent attempts after two cancellations: exactly one more booking is created
	v := newUser(t, "student")
	for i := 0; i < 2; i++ {
		bk := bookingOf(t, book(t, v, f.seats[1], "2026-12-12 10:00", 1, 1))
		want(t, do(t, "DELETE", fmt.Sprintf("/api/coworking/bookings/%v", bk["id"]), v, nil), 200)
	}
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i] = book(t, v, f.seats[1+i], "2026-12-12 11:00", 1, 1).Code
		}(i)
	}
	wg.Wait()
	ok := 0
	for _, c := range codes {
		if c == 201 {
			ok++
		} else if c != 409 {
			t.Fatalf("codes %v", codes)
		}
	}
	var made int
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from coworking_bookings where user_id = $1 and booking_date = '2026-12-12'`, v).Scan(&made)
	}); err != nil {
		t.Fatal(err)
	}
	if ok != 1 || made != 3 {
		t.Fatalf("concurrent: %d created, %d rows (%v)", ok, made, codes)
	}
}

func TestDeactivationCancelsLiveBookings(t *testing.T) {
	at(t, "2026-12-10 09:30")
	admin := newUser(t, "admin")

	// seat set inactive: its live bookings go, an ended one and another seat's stay
	f := newSpace(t, 1, 1)
	ended := bookingOf(t, book(t, newUser(t, "student"), f.seats[0], "2026-12-10 09:00", 1, 1))
	at(t, "2026-12-10 10:30")
	live := bookingOf(t, book(t, newUser(t, "student"), f.seats[0], "2026-12-11 10:00", 1, 1))
	other := bookingOf(t, book(t, newUser(t, "student"), f.seats[1], "2026-12-11 10:00", 1, 1))
	out := want(t, do(t, "PUT", fmt.Sprintf("/api/admin/coworking/seats/%d", f.seats[0]), admin, map[string]any{"active": false}), 200)
	if out["cancelled_bookings"].(float64) != 1 || dbStatus(t, live["id"]) != "cancelled" || dbStatus(t, other["id"]) != "booked" || dbStatus(t, ended["id"]) == "cancelled" {
		t.Fatalf("seat inactive: %v", out)
	}
	if out = want(t, do(t, "PUT", fmt.Sprintf("/api/admin/coworking/seats/%d", f.seats[1]), admin, map[string]any{"x": 60}), 200); out["cancelled_bookings"].(float64) != 0 {
		t.Fatalf("plain edit: %v", out)
	}
	var audits int
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from audit_log where action = 'coworking_booking_cancel' and meta->>'booking' = $1`, fmt.Sprint(live["id"])).Scan(&audits)
	}); err != nil || audits != 1 {
		t.Fatalf("audit %d %v", audits, err)
	}

	// seat soft delete
	out = want(t, do(t, "DELETE", fmt.Sprintf("/api/admin/coworking/seats/%d", f.seats[1]), admin, nil), 200)
	if out["soft"] != true || out["cancelled_bookings"].(float64) != 1 || dbStatus(t, other["id"]) != "cancelled" {
		t.Fatalf("seat delete: %v", out)
	}

	// hours change: only bookings that no longer fit go; a checked-in running one inside the hours stays
	g := newSpace(t, 1, 1, 1)
	early := bookingOf(t, book(t, newUser(t, "student"), g.seats[0], "2026-12-11 09:00", 1, 1))
	late := bookingOf(t, book(t, newUser(t, "student"), g.seats[1], "2026-12-11 16:00", 2, 1))
	runner := newUser(t, "student")
	running := bookingOf(t, book(t, runner, g.seats[2], "2026-12-10 10:00", 1, 1))
	want(t, do(t, "POST", "/api/coworking/seat/"+g.tokens[2]+"/check-in", runner, nil), 200)
	path := fmt.Sprintf("/api/admin/coworking/spaces/%d", g.space)
	out = want(t, do(t, "PUT", path, admin, map[string]any{"open_hour": 10, "close_hour": 17}), 200)
	if out["cancelled_bookings"].(float64) != 2 || dbStatus(t, early["id"]) != "cancelled" || dbStatus(t, late["id"]) != "cancelled" || dbStatus(t, running["id"]) != "checked_in" {
		t.Fatalf("hours: %v", out)
	}
	if out = want(t, do(t, "PUT", path, admin, map[string]any{"name_en": "Hall"}), 200); out["cancelled_bookings"].(float64) != 0 {
		t.Fatalf("rename: %v", out)
	}
	// space set inactive: everything live goes, the running checked-in one too
	out = want(t, do(t, "PUT", path, admin, map[string]any{"active": false}), 200)
	if out["cancelled_bookings"].(float64) != 1 || dbStatus(t, running["id"]) != "cancelled" {
		t.Fatalf("space inactive: %v", out)
	}

	// space soft delete
	h := newSpace(t, 1)
	hb := bookingOf(t, book(t, newUser(t, "student"), h.seats[0], "2026-12-12 10:00", 1, 1))
	out = want(t, do(t, "DELETE", fmt.Sprintf("/api/admin/coworking/spaces/%d", h.space), admin, nil), 200)
	if out["soft"] != true || out["cancelled_bookings"].(float64) != 1 || dbStatus(t, hb["id"]) != "cancelled" {
		t.Fatalf("space delete: %v", out)
	}
}

func TestCloseHour24AndMidnight(t *testing.T) {
	at(t, "2026-12-10 22:10")
	testdb.Need(t)
	f := newSpace(t, 1, 1)
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update coworking_spaces set open_hour = 0, close_hour = 24 where id = $1`, f.space)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	u := newUser(t, "student")
	wantErr(t, book(t, u, f.seats[0], "2026-12-10 23:00", 2, 1), 422, "invalid_time")
	bk := bookingOf(t, book(t, u, f.seats[0], "2026-12-10 23:00", 1, 1))
	if bk["ends_at"] != "2026-12-11T00:00:00+05:00" {
		t.Fatalf("23:00: %v", bk)
	}
	// 00:00 Almaty on the 11th is 19:00 UTC on the 10th: the booking belongs to the 11th (its own daily limit)
	mid := bookingOf(t, do(t, "POST", "/api/coworking/bookings", u, map[string]any{"seat_id": f.seats[0], "starts_at": "2026-12-10T19:00:00Z", "hours": 2, "party_size": 1}))
	if mid["starts_at"] != "2026-12-11T00:00:00+05:00" {
		t.Fatalf("midnight: %v", mid)
	}
	var date string
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select booking_date::text from coworking_bookings where id = $1`, int64(mid["id"].(float64))).Scan(&date)
	}); err != nil || date != "2026-12-11" {
		t.Fatalf("booking_date %q %v", date, err)
	}
	wantErr(t, book(t, u, f.seats[1], "2026-12-11 05:00", 1, 1), 409, "daily_limit")
	// the seat page of the 11th shows it; the 10th shows only 23:00
	d := want(t, do(t, "GET", "/api/coworking/spaces/"+f.slug+"?date=2026-12-11", 0, nil), 200)
	if busy := d["seats"].([]any)[0].(map[string]any)["busy"].([]any); len(busy) != 1 {
		t.Fatalf("11th: %v", busy)
	}
	at(t, "2026-12-10 23:30")
	q := want(t, do(t, "GET", "/api/coworking/seat/"+f.tokens[1], 0, nil), 200)
	if q["state"] != "free" || q["free_until"] != "2026-12-11T00:00:00+05:00" {
		t.Fatalf("free until midnight: %v", q)
	}
}

// A check-in at its last second and a walk-in booking one second after the deadline race: the release in createBooking
// and the check-in lock the same row, so exactly one of them wins.
func TestCheckInRacesNoShowRelease(t *testing.T) {
	for round := 0; round < 8; round++ {
		clock = func(*http.Request) time.Time { return Now() }
		at(t, "2026-12-10 09:30")
		f := newSpace(t, 1)
		owner, walker := newUser(t, "student"), newUser(t, "student")
		bk := bookingOf(t, book(t, owner, f.seats[0], "2026-12-10 10:00", 1, 1))
		deadline := time.Date(2026, 12, 10, 10, 15, 0, 0, Almaty)
		setClock(t, func(r *http.Request) time.Time {
			if strings.HasSuffix(r.URL.Path, "/check-in") {
				return deadline
			}
			return deadline.Add(time.Second)
		})
		var wg sync.WaitGroup
		var ci, cr *httptest.ResponseRecorder
		start := make(chan struct{})
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			ci = do(t, "POST", "/api/coworking/seat/"+f.tokens[0]+"/check-in", owner, nil)
		}()
		go func() {
			defer wg.Done()
			<-start
			cr = book(t, walker, f.seats[0], "2026-12-10 10:00", 1, 1)
		}()
		close(start)
		wg.Wait()
		st := dbStatus(t, bk["id"])
		switch {
		case ci.Code == 200 && cr.Code == 409 && strings.Contains(cr.Body.String(), "seat_taken") && st == "checked_in":
		case ci.Code == 409 && strings.Contains(ci.Body.String(), "expired") && cr.Code == 201 && st == "no_show":
		default:
			t.Fatalf("round %d: check-in %d %s, booking %d %s, stored %s", round, ci.Code, ci.Body, cr.Code, cr.Body, st)
		}
		var blocking int
		if err := db.Tx(ctx, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `select count(*) from coworking_bookings where seat_id = $1 and status in ('booked', 'checked_in')`, f.seats[0]).Scan(&blocking)
		}); err != nil || blocking != 1 {
			t.Fatalf("round %d: %d blocking rows %v", round, blocking, err)
		}
	}
}

func TestServerClockInResponses(t *testing.T) {
	at(t, "2026-12-10 09:30")
	f := newSpace(t, 1)
	u := newUser(t, "student")
	if out := want(t, do(t, "GET", "/api/coworking/spaces", 0, nil), 200); out["now"] != "2026-12-10T09:30:00+05:00" {
		t.Fatalf("spaces now: %v", out["now"])
	}
	if out := want(t, do(t, "GET", "/api/coworking/bookings/mine", u, nil), 200); out["now"] != "2026-12-10T09:30:00+05:00" {
		t.Fatalf("mine now: %v", out["now"])
	}
	at(t, "2026-12-10 23:59") // the device may already think it is tomorrow; the server's today wins
	if out := want(t, do(t, "GET", "/api/coworking/spaces/"+f.slug, 0, nil), 200); out["date"] != "2026-12-10" {
		t.Fatalf("default date: %v", out["date"])
	}
}

func TestAdminCancelsDoNotUseUpTheDay(t *testing.T) {
	at(t, "2026-12-10 09:30")
	f := newSpace(t, 1)
	admin, u := newUser(t, "admin"), newUser(t, "student")
	for i := 0; i < 3; i++ {
		bk := bookingOf(t, book(t, u, f.seats[0], "2026-12-10 10:00", 1, 1))
		out := want(t, do(t, "POST", fmt.Sprintf("/api/admin/coworking/bookings/%v/cancel", bk["id"]), admin, nil), 200)
		if out["booking"].(map[string]any)["status"] != "cancelled" {
			t.Fatalf("admin cancel: %v", out)
		}
		if strings.Contains(fmt.Sprint(out), "by_admin") {
			t.Fatalf("admin flag leaks: %v", out)
		}
	}
	// three admin cancels, plus one by the student and the student still has creations left
	bk := bookingOf(t, book(t, u, f.seats[0], "2026-12-10 10:00", 1, 1))
	want(t, do(t, "DELETE", fmt.Sprintf("/api/coworking/bookings/%v", bk["id"]), u, nil), 200)
	mine := want(t, do(t, "GET", "/api/coworking/bookings/mine", u, nil), 200)
	if strings.Contains(fmt.Sprint(mine), "by_admin") {
		t.Fatalf("mine leaks the admin flag: %v", mine)
	}
	bookingOf(t, book(t, u, f.seats[0], "2026-12-10 11:00", 1, 1))
	var byAdmin, all int
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) filter (where cancelled_by_admin), count(*) from coworking_bookings where user_id = $1`, u).Scan(&byAdmin, &all)
	}); err != nil || byAdmin != 3 || all != 5 {
		t.Fatalf("rows: %d by admin of %d (%v)", byAdmin, all, err)
	}
	// a deactivation counts as an admin cancel too
	g := newSpace(t, 1)
	v := newUser(t, "student")
	vb := bookingOf(t, book(t, v, g.seats[0], "2026-12-10 12:00", 1, 1))
	want(t, do(t, "PUT", fmt.Sprintf("/api/admin/coworking/seats/%d", g.seats[0]), admin, map[string]any{"active": false}), 200)
	var flag bool
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select cancelled_by_admin from coworking_bookings where id = $1`, int64(vb["id"].(float64))).Scan(&flag)
	}); err != nil || !flag {
		t.Fatalf("deactivation flag %v %v", flag, err)
	}
}

func TestRotateQRCancelsUnconfirmedBookings(t *testing.T) {
	at(t, "2026-12-10 09:30")
	f := newSpace(t, 1, 1)
	admin := newUser(t, "admin")
	a, b, c := newUser(t, "student"), newUser(t, "student"), newUser(t, "student")
	confirmed := bookingOf(t, book(t, a, f.seats[0], "2026-12-10 09:00", 1, 1))
	want(t, do(t, "POST", "/api/coworking/seat/"+f.tokens[0]+"/check-in", a, nil), 200)
	later := bookingOf(t, book(t, b, f.seats[0], "2026-12-10 14:00", 1, 1))
	other := bookingOf(t, book(t, c, f.seats[1], "2026-12-10 14:00", 1, 1))
	out := want(t, do(t, "POST", fmt.Sprintf("/api/admin/coworking/seats/%d/rotate-qr", f.seats[0]), admin, nil), 200)
	if out["cancelled_bookings"].(float64) != 1 || out["qr_token"] == f.tokens[0] || out["seat"].(map[string]any)["qr_token"] != out["qr_token"] {
		t.Fatalf("rotate: %v", out)
	}
	if dbStatus(t, confirmed["id"]) != "checked_in" || dbStatus(t, later["id"]) != "cancelled" || dbStatus(t, other["id"]) != "booked" {
		t.Fatal("rotate cancelled the wrong bookings")
	}
	var audits int
	if err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from audit_log where action = 'coworking_booking_cancel' and meta->>'reason' = 'qr_rotated'
			and target_id = $1`, b).Scan(&audits)
	}); err != nil || audits != 1 {
		t.Fatalf("audit %d %v", audits, err)
	}
	// b is not stuck: the cancel is the admin's, so b can book again the same day (no no_show_limit)
	bookingOf(t, book(t, b, f.seats[0], "2026-12-10 15:00", 1, 1))
	if out = want(t, do(t, "POST", fmt.Sprintf("/api/admin/coworking/seats/%d/rotate-qr", f.seats[1]), admin, nil), 200); out["cancelled_bookings"].(float64) != 1 {
		t.Fatalf("second rotate: %v", out)
	}
}
