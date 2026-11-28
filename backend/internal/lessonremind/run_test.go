package lessonremind

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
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
	"github.com/raissov01/studenthub-plus-kz/backend/internal/groups"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/webpush"
)

func TestMain(m *testing.M) {
	os.Setenv("SESSION_SECRET", strings.Repeat("t", 48))
	os.Setenv("RATE_WRITE_PER_MIN", "100000")
	os.Setenv("ALLOWED_HOSTS", "localhost")
	os.Setenv("CRON_SECRET", "cron-test-secret")
	os.Setenv("FEATURE_KATU_TIMETABLE", "true")
	HolidaysFile = "../../data/kz-holidays.json"
	os.Exit(testdb.Main(m, "lessonremind"))
}

var seq atomic.Int64

func bg() context.Context { return context.Background() }

func exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := db.Tx(bg(), func(tx pgx.Tx) error { _, err := tx.Exec(bg(), sql, args...); return err }); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Tx(bg(), func(tx pgx.Tx) error { return tx.QueryRow(bg(), sql, args...).Scan(&n) }); err != nil {
		t.Fatal(err)
	}
	return n
}

func id(t *testing.T, sql string, args ...any) int64 {
	t.Helper()
	var v int64
	if err := db.Tx(bg(), func(tx pgx.Tx) error { return tx.QueryRow(bg(), sql, args...).Scan(&v) }); err != nil {
		t.Fatal(err)
	}
	return v
}

func newUser(t *testing.T, lang, studyGroup string) int64 {
	t.Helper()
	testdb.Need(t)
	n := seq.Add(1)
	return id(t, `insert into users (telegram_id, name, role, university, consent_at, lang, study_group, bot_inactive)
		values ($1, $2, 'student', 'Сейфуллин университеті', now(), $3, nullif($4, ''), true) returning id`,
		880000+n, fmt.Sprintf("Студент%d", n), lang, studyGroup)
}

// ---------- a push service that decrypts what it receives, like a browser ----------

type delivered struct {
	path    string
	msg     webpush.Message
	ttl     string
	urgency string
}

type pushService struct {
	*httptest.Server
	mu     sync.Mutex
	status map[string]int
	keys   map[string]*ecdh.PrivateKey
	auth   map[string][]byte
	got    []delivered
	onHit  func(path string)
}

func newPushService(t *testing.T) *pushService {
	exec(t, `delete from push_subscriptions`) // students of other tests drop out of Run
	ResetCache()
	p := &pushService{status: map[string]int{}, keys: map[string]*ecdh.PrivateKey{}, auth: map[string][]byte{}}
	p.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.onHit != nil {
			p.onHit(r.URL.Path)
		}
		code := p.status[r.URL.Path]
		if code == 0 {
			code = 201
		}
		if code == 201 {
			var m webpush.Message
			if err := json.Unmarshal(decrypt(t, body, p.keys[r.URL.Path], p.auth[r.URL.Path]), &m); err != nil {
				t.Errorf("payload: %v", err)
			}
			p.got = append(p.got, delivered{r.URL.Path, m, r.Header.Get("TTL"), r.Header.Get("Urgency")})
		}
		w.WriteHeader(code)
	}))
	t.Cleanup(p.Close)
	pub, priv, _ := webpush.GenerateVAPID()
	v, err := webpush.ParseVAPID(pub, priv, "mailto:test@example.com")
	if err != nil {
		t.Fatal(err)
	}
	s := &webpush.Sender{VAPID: v, Client: p.Client()}
	prev := Sender
	Sender = func() *webpush.Sender { return s }
	t.Cleanup(func() { Sender = prev })
	return p
}

// subscribe stores a browser subscription of uid whose push service answers status.
func (p *pushService) subscribe(t *testing.T, uid int64, path string, status int) {
	t.Helper()
	priv, _ := ecdh.P256().GenerateKey(rand.Reader)
	secret := make([]byte, 16)
	_, _ = rand.Read(secret)
	p.mu.Lock()
	p.status[path], p.keys[path], p.auth[path] = status, priv, secret
	p.mu.Unlock()
	enc := base64.RawURLEncoding.EncodeToString
	k, err := webpush.ParseKeys(enc(priv.PublicKey().Bytes()), enc(secret))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Tx(bg(), func(tx pgx.Tx) error { return webpush.Save(bg(), tx, uid, p.URL+path, k, "test") }); err != nil {
		t.Fatal(err)
	}
}

func (p *pushService) setStatus(path string, status int) {
	p.mu.Lock()
	p.status[path] = status
	p.mu.Unlock()
}

func (p *pushService) take() []delivered {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.got
	p.got = nil
	return out
}

// decrypt is the browser's half of RFC 8291 aes128gcm.
func decrypt(t *testing.T, msg []byte, ua *ecdh.PrivateKey, authSecret []byte) []byte {
	if ua == nil || len(msg) < 86 || msg[20] != 65 {
		t.Errorf("bad push body")
		return nil
	}
	salt, asPubRaw, ct := msg[:16], msg[21:86], msg[86:]
	asPub, err := ecdh.P256().NewPublicKey(asPubRaw)
	if err != nil {
		t.Error(err)
		return nil
	}
	secret, _ := ua.ECDH(asPub)
	info := append(append([]byte("WebPush: info\x00"), ua.PublicKey().Bytes()...), asPubRaw...)
	ikm, _ := hkdf.Key(sha256.New, secret, authSecret, string(info), 32)
	cek, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil || len(plain) == 0 {
		t.Error("decrypt:", err)
		return nil
	}
	return bytes.TrimRight(plain[:len(plain)-1], "\x00")
}

// ---------- clocks ----------

func at(t *testing.T, tm time.Time) Stats {
	t.Helper()
	prevG := groups.Now
	groups.Now = func() time.Time { return tm }
	defer func() { groups.Now = prevG }()
	st, err := Run(bg(), tm)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// officialGroup is an imported KATU group with Tuesday classes, valid from..to.
func officialGroup(t *testing.T, code, from, to string) int64 {
	t.Helper()
	g := id(t, `insert into study_groups (university, name, join_code, source) values ('Сейфуллин университеті', $1, $2, 'katu_official') returning id`,
		code, joinCode())
	exec(t, `insert into katu_tt_groups (group_id, code, base_code, institute, source_url, content_hash, valid_from, valid_to)
		values ($1, $2, $2, 'ИИТ', 'https://kazatu.edu.kz/x.zip', 'h', $3::date, $4::date)`, g, code, from, to)
	exec(t, `insert into group_timetable_entries (group_id, weekday, starts, ends, subject, room, source, source_key) values
		($1, 1, '10:00', '10:50', 'Химия', '3-110', 'katu_official', '1|10:00'),
		($1, 1, '12:00', '12:50', 'Физика', '1-305', 'katu_official', '1|12:00')`, g)
	return g
}

// joinCode is a fresh study group join code (A–Z without I/O, 2–9).
func joinCode() string {
	const abc = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	n := seq.Add(1) + 1000
	b := []byte("JC")
	for i := 0; i < 6; i++ {
		b = append(b, abc[n%32])
		n /= 32
	}
	return string(b)
}

func codeFor(n int64) string { return fmt.Sprintf("06-057-26-%02d", n%100) }

func TestRunRemindsOnceFromEveryTimetable(t *testing.T) {
	testdb.Need(t)
	p := newPushService(t)
	code := codeFor(seq.Add(1))
	officialGroup(t, code, "2026-11-01", "2026-12-31")
	uid := newUser(t, "kk", code)
	p.subscribe(t, uid, "/a", 201)
	// the device timetable: an own Tuesday 10:15 class that hides the official 10:00 one
	exec(t, `insert into lesson_remind_prefs (user_id, own_entries) values ($1, '[{"wd":1,"t":"10:15","end":"11:00","name":"Математика","room":"2-101"}]')`, uid)
	// a starosta's group with numerator / denominator classes
	sg := id(t, `insert into study_groups (university, name, join_code, semester_start) values ('Сейфуллин университеті', 'ВТ-21-1', $1, '2026-09-01') returning id`,
		joinCode())
	exec(t, `insert into study_group_members (group_id, user_id, role) values ($1, $2, 'starosta')`, sg, uid)
	exec(t, `insert into group_timetable_entries (group_id, weekday, starts, ends, subject, parity) values
		($1, 1, '14:00', '14:50', 'Алым', 'num'), ($1, 1, '16:00', '16:50', 'Бөлім', 'den')`, sg)

	tue := func(h, m int) time.Time { return almaty(2026, 12, 1, h, m, 0) }
	if st := at(t, tue(9, 59)); st.Sent != 0 || len(p.take()) != 0 {
		t.Fatalf("09:59: official 10:00 class hidden by the own one, own one not due yet: %+v", st)
	}
	if st := at(t, tue(10, 0)); st.Sent != 1 {
		t.Fatalf("10:00: %+v", st)
	}
	got := p.take()
	if len(got) != 1 || got[0].msg.Title != "Сабаққа 15 минут қалды" || got[0].msg.Body != "Математика, 2-101" || got[0].msg.URL != "/timetable" ||
		got[0].msg.Tag != "lesson-2026-12-01-1015" || got[0].urgency != "high" || got[0].ttl != "900" {
		t.Fatalf("own class push: %+v", got)
	}
	// never twice, also from a later (late) run
	for _, m := range []int{1, 5, 14} {
		if st := at(t, tue(10, m)); st.Sent != 0 || len(p.take()) != 0 {
			t.Fatalf("10:%02d: sent again %+v", m, st)
		}
	}
	if st := at(t, tue(11, 45)); st.Sent != 1 || p.take()[0].msg.Body != "Физика, 1-305" {
		t.Fatalf("official class: %+v", st)
	}
	// exactly one of the numerator / denominator classes happens this week
	week := groups.WeekParity(time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	num := at(t, tue(13, 45)).Sent
	den := at(t, tue(15, 45)).Sent
	if (week == "num") != (num == 1 && den == 0) || (week == "den") != (den == 1 && num == 0) {
		t.Fatalf("parity %s: numerator %d denominator %d", week, num, den)
	}
	p.take()
	if n := count(t, `select count(*) from lesson_remind_sends where user_id = $1`, uid); n != 3 {
		t.Fatalf("sends log %d", n)
	}
	// Wednesday: none of the Tuesday classes
	if st := at(t, almaty(2026, 12, 2, 11, 45, 0)); st.Sent != 0 {
		t.Fatalf("wednesday: %+v", st)
	}
}

func TestRunRespectsSwitchesPeriodsAndHolidays(t *testing.T) {
	testdb.Need(t)
	p := newPushService(t)
	tue := almaty(2026, 12, 1, 11, 45, 0)

	// switched off: nothing
	code := codeFor(seq.Add(1))
	officialGroup(t, code, "2026-11-01", "2026-12-31")
	off := newUser(t, "ru", code)
	p.subscribe(t, off, "/off", 201)
	exec(t, `insert into lesson_remind_prefs (user_id, enabled) values ($1, false)`, off)

	// no browser subscription (never allowed notifications): nothing, although reminders are on by default
	never := newUser(t, "kk", code)

	// the official timetable's period ended: its classes are not today's
	old := codeFor(seq.Add(1))
	officialGroup(t, old, "2026-09-01", "2026-11-20")
	ended := newUser(t, "kk", old)
	p.subscribe(t, ended, "/ended", 201)

	// a «Каникулы» period in the student's Platonus academic calendar covers the day
	holiday := newUser(t, "kk", code)
	p.subscribe(t, holiday, "/holiday", 201)
	exec(t, `insert into platonus_links (user_id, host, login_mask, session_ciphertext) values ($1, 'platonus.kazatu.kz', 'x', 'v1:x:y')`, holiday)
	exec(t, `insert into platonus_snapshots (user_id, kind, data) values ($1, 'calendar', $2::jsonb)`, holiday,
		`{"events":[{"kind":"holiday","name":"Каникулы","start":"2026-11-30","end":"2026-12-06"}]}`)

	// 30 minutes, Russian
	early := newUser(t, "ru", code)
	p.subscribe(t, early, "/early", 201)
	exec(t, `insert into lesson_remind_prefs (user_id, minutes) values ($1, 30)`, early)

	st := at(t, almaty(2026, 12, 1, 11, 30, 0))
	got := p.take()
	if st.Sent != 1 || len(got) != 1 || got[0].path != "/early" || got[0].msg.Title != "До пары 30 минут" {
		t.Fatalf("11:30: %+v %+v", st, got)
	}
	if st.Holiday < 1 {
		t.Fatalf("holiday not counted: %+v", st)
	}
	st = at(t, tue)
	for _, d := range p.take() {
		if d.path != "/early" {
			t.Fatalf("sent to %s (switched off / period ended / holiday)", d.path)
		}
	}
	_ = never
	if n := count(t, `select count(*) from lesson_remind_sends where user_id = any($1)`, []int64{off, never, ended, holiday}); n != 0 {
		t.Fatalf("claimed %d classes for students who must get none", n)
	}
	// a public day off (16 December is a Wednesday in 2026): nothing for anyone
	if st := at(t, almaty(2026, 12, 16, 11, 45, 0)); st.Sent != 0 {
		t.Fatalf("public holiday: %+v", st)
	}
}

func TestRunCleansUpGoneSubscriptionsAndRetries(t *testing.T) {
	testdb.Need(t)
	p := newPushService(t)
	code := codeFor(seq.Add(1))
	officialGroup(t, code, "2026-11-01", "2026-12-31")

	// one browser unsubscribed (410), one expired (404), one works: the dead ones are deleted, the class is sent once
	uid := newUser(t, "kk", code)
	p.subscribe(t, uid, "/gone410", 410)
	p.subscribe(t, uid, "/gone404", 404)
	p.subscribe(t, uid, "/ok", 201)
	if st := at(t, almaty(2026, 12, 1, 11, 45, 0)); st.Sent != 1 {
		t.Fatalf("%+v", st)
	}
	if n := count(t, `select count(*) from push_subscriptions where user_id = $1`, uid); n != 1 {
		t.Fatalf("subscriptions left %d, want only the working one", n)
	}
	p.take()

	// the push service is down (503): the next minute tries once more and delivers
	flaky := newUser(t, "kk", code)
	p.subscribe(t, flaky, "/flaky", 503)
	if st := at(t, almaty(2026, 12, 1, 11, 46, 0)); st.Sent != 0 || st.Failed != 1 {
		t.Fatalf("503: %+v", st)
	}
	if n := count(t, `select count(*) from lesson_remind_sends where user_id = $1 and state = 'retry' and attempts = 1`, flaky); n != 1 {
		t.Fatal("a transient failure is not left for one more attempt")
	}
	p.setStatus("/flaky", 201)
	if st := at(t, almaty(2026, 12, 1, 11, 47, 0)); st.Sent != 1 {
		t.Fatalf("retry: %+v", st)
	}
	if got := p.take(); len(got) != 1 || got[0].path != "/flaky" || got[0].msg.Title != "Сабаққа 13 минут қалды" {
		t.Fatalf("retry push %+v", got)
	}

	// every browser gone: no subscription is left, the student drops out of the next runs
	lost := newUser(t, "kk", code)
	p.subscribe(t, lost, "/lost", 410)
	at(t, almaty(2026, 12, 1, 11, 48, 0))
	if n := count(t, `select count(*) from push_subscriptions where user_id = $1`, lost); n != 0 {
		t.Fatal("gone subscription kept")
	}
	// old log rows are pruned
	exec(t, `insert into lesson_remind_sends (user_id, on_date, starts, subject, sent_at) values ($1, '2026-11-01', '08:00', 'x', $2)`, uid, almaty(2026, 11, 1, 7, 45, 0))
	if st := at(t, almaty(2026, 12, 1, 18, 0, 0)); st.Pruned < 1 {
		t.Fatalf("prune: %+v", st)
	}
}

// A long push service outage (503 every minute of the lesson window) must not delete a working subscription, and a
// class is tried at most MaxAttempts times.
func TestRepeated503KeepsSubscriptionAndStopsAfterTwoAttempts(t *testing.T) {
	testdb.Need(t)
	p := newPushService(t)
	code := codeFor(seq.Add(1))
	officialGroup(t, code, "2026-11-01", "2026-12-31")
	uid := newUser(t, "kk", code)
	p.subscribe(t, uid, "/down", 503)
	exec(t, `insert into lesson_remind_prefs (user_id, minutes) values ($1, 30)`, uid)
	var tries int
	p.onHit = func(path string) {
		if path == "/down" {
			tries++
		}
	}
	for m := 30; m < 60; m++ { // 11:30 … 11:59, the whole window of the 12:00 class
		at(t, almaty(2026, 12, 1, 11, m, 0))
	}
	if tries != MaxAttempts {
		t.Fatalf("push attempts %d, want %d", tries, MaxAttempts)
	}
	if n := count(t, `select count(*) from push_subscriptions where user_id = $1 and failures = 0`, uid); n != 1 {
		t.Fatal("a transient outage deleted (or counted against) the subscription")
	}
	if n := count(t, `select count(*) from lesson_remind_sends where user_id = $1 and state = 'failed' and attempts = 2`, uid); n != 1 {
		t.Fatal("the class was not given up after two attempts")
	}
	// the service is back: the next class is delivered as usual (16:00 has no class here; the 10:00 one was before)
	p.setStatus("/down", 201)
	exec(t, `insert into group_timetable_entries (group_id, weekday, starts, ends, subject, source, source_key)
		select group_id, 1, '15:00', '15:50', 'Тарих', 'katu_official', '1|15:00' from katu_tt_groups where code = $1`, code)
	ResetCache()
	if st := at(t, almaty(2026, 12, 1, 14, 30, 0)); st.Sent != 1 {
		t.Fatalf("after the outage: %+v", st)
	}
}

// Two runs at the same minute (a slow run overlapping the next timer tick): one push.
func TestConcurrentRunsSendOnce(t *testing.T) {
	testdb.Need(t)
	p := newPushService(t)
	code := codeFor(seq.Add(1))
	officialGroup(t, code, "2026-11-01", "2026-12-31")
	for i := 0; i < 5; i++ {
		uid := newUser(t, "kk", code)
		p.subscribe(t, uid, fmt.Sprintf("/c%d", i), 201)
	}
	now := almaty(2026, 12, 1, 11, 45, 0)
	prevG := groups.Now
	groups.Now = func() time.Time { return now }
	defer func() { groups.Now = prevG }()
	var wg sync.WaitGroup
	sent := make([]int, 4)
	for i := range sent {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			st, err := Run(bg(), now)
			if err != nil {
				t.Error(err)
			}
			sent[i] = st.Sent
		}(i)
	}
	wg.Wait()
	if total := sent[0] + sent[1] + sent[2] + sent[3]; total != 5 {
		t.Fatalf("sent %v, want 5 in total (one per student)", sent)
	}
	if got := p.take(); len(got) != 5 {
		t.Fatalf("pushes %d, want 5", len(got))
	}
}

// ---------- the settings API ----------

func call(t *testing.T, method, path string, uid int64, body any) *httptest.ResponseRecorder {
	t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	r.Header.Set("Origin", "http://localhost")
	if uid != 0 {
		tok, err := auth.Sign(auth.Claims{UserID: uid, Version: 1, Exp: time.Now().Add(time.Hour).Unix()})
		if err != nil {
			t.Fatal(err)
		}
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
	}
	m := http.NewServeMux()
	Routes(m)
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	return w
}

func TestSettingsAPI(t *testing.T) {
	testdb.Need(t)
	newPushService(t)
	uid := newUser(t, "kk", "")
	w := call(t, "GET", "/api/me/lesson-reminders", uid, nil)
	var p Prefs
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	if w.Code != 200 || !p.Enabled || p.Minutes != 15 || len(p.Choices) != 3 || p.OwnCount != 0 || p.OwnSyncedAt != nil {
		t.Fatalf("defaults: %d %s", w.Code, w.Body)
	}
	w = call(t, "PUT", "/api/me/lesson-reminders", uid, map[string]any{"minutes": 30, "own": []OwnEntry{{Wd: 0, T: "08:00", End: "08:50", Name: "Алгебра", Room: "305"}}})
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	if w.Code != 200 || p.Minutes != 30 || !p.Enabled || p.OwnCount != 1 || p.OwnSyncedAt == nil {
		t.Fatalf("put: %d %s", w.Code, w.Body)
	}
	w = call(t, "PUT", "/api/me/lesson-reminders", uid, map[string]any{"enabled": false})
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	if w.Code != 200 || p.Enabled || p.Minutes != 30 || p.OwnCount != 0 || p.OwnSyncedAt != nil {
		t.Fatalf("switch off keeps the minutes and drops the device timetable copy: %d %s", w.Code, w.Body)
	}
	for _, bad := range []map[string]any{{"minutes": 20}, {"own": []OwnEntry{{Wd: 9, T: "08:00", End: "08:50", Name: "x"}}}} {
		if w := call(t, "PUT", "/api/me/lesson-reminders", uid, bad); w.Code != 400 {
			t.Fatalf("bad %v: %d", bad, w.Code)
		}
	}
	if w := call(t, "GET", "/api/me/lesson-reminders", 0, nil); w.Code != 401 {
		t.Fatalf("signed out: %d", w.Code)
	}
	// another student cannot see or change this row (RLS): their own GET shows defaults
	other := newUser(t, "kk", "")
	w = call(t, "GET", "/api/me/lesson-reminders", other, nil)
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	if !p.Enabled || p.Minutes != 15 {
		t.Fatalf("other: %s", w.Body)
	}
	// the cron needs its secret
	if w := call(t, "GET", "/api/cron/lessons", 0, nil); w.Code != 401 {
		t.Fatalf("cron without secret: %d", w.Code)
	}
	// Web Push off: every route answers like an unknown one
	Sender = func() *webpush.Sender { return nil }
	if w := call(t, "GET", "/api/me/lesson-reminders", uid, nil); w.Code != 404 {
		t.Fatalf("push off: %d", w.Code)
	}
}
