package community

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/moderation"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
)

// fakeVerifier stands in for the verification branch's studentVerified.
type fakeVerifier struct {
	sync.Mutex
	ok map[int64]bool
}

func (f *fakeVerifier) IsVerified(_ context.Context, id int64) (bool, error) {
	f.Lock()
	defer f.Unlock()
	return f.ok[id], nil
}

var verified = &fakeVerifier{ok: map[int64]bool{}}

var digests = struct {
	sync.Mutex
	msgs map[int64][]string
}{msgs: map[int64][]string{}}

// campusOn switches the feed on with the real gate (CAMPUS_REQUIRE_VERIFIED default) and the fake
// verifier, and records batched notes.
func campusOn(t *testing.T) {
	t.Helper()
	t.Setenv("FEATURE_CAMPUS", "on")
	CampusVerifier = verified
	NotifyDigest = func(ctx context.Context, uid int64, text string) error {
		digests.Lock()
		digests.msgs[uid] = append(digests.msgs[uid], text)
		digests.Unlock()
		return nil
	}
	t.Cleanup(func() { CampusVerifier = nil; Now = time.Now })
}

// student creates a verified (or not) student of uni.
func student(t *testing.T, uni string, isVerified bool) int64 {
	t.Helper()
	uid := newUser(t, userOpt{university: uni})
	verified.Lock()
	verified.ok[uid] = isVerified
	verified.Unlock()
	return uid
}

func cpBody(over map[string]any) map[string]any {
	b := map[string]any{"kind": "question", "topic": "dorm", "title": "Жатақханада кір жуатын бөлме қай қабатта?", "body": "Жаңа келдім, көмектесіңіздер", "rules": true}
	for k, v := range over {
		b[k] = v
	}
	return b
}

func newPost(t *testing.T, uid int64, over map[string]any) int64 {
	t.Helper()
	return id(t, must(t, do(t, "POST", "/api/campus/posts", uid, cpBody(over)), 201), "post")
}

func TestCampusSwitchedOff(t *testing.T) {
	t.Setenv("FEATURE_CAMPUS", "off")
	u := newUser(t, userOpt{})
	if r := do(t, "GET", "/api/campus/posts", u, nil); r.Code != 404 {
		t.Fatalf("switched off: %d", r.Code)
	}
}

func TestCampusTextFilter(t *testing.T) {
	bad := []string{"ты сука", "Бля, опять пары", "это пиздец", "НАХУЙ это", "xуйня какая-то", "ахуеть", "еблан", "қотақ", "сігейін сені", "амыңа", "заебали"}
	for _, s := range bad {
		if !HasProfanity(s) {
			t.Errorf("not caught: %q", s)
		}
	}
	good := []string{"Есік ашық па?", "сукно пальто", "бляха ремня", "учеба на кафедре", "купить хлеба", "небо синее", "Оқытушы сабақты түсінікті береді",
		"Мұғалім емтиханға дейін консультация өткізе ме?", "Расписание экзаменов", "страхуемся заранее", "Дебаты в 3 корпусе", "ребалансировка", "художественный клуб"}
	for _, s := range good {
		if HasProfanity(s) {
			t.Errorf("false positive: %q", s)
		}
	}
	contact := []string{"звони +7 701 123 45 67", "пиши @aruzhan_k", "https://example.com", "kaznu.kz/schedule", "mail me a.b@mail.ru", "8 (701) 123-45-67", "t.me/somebody"}
	for _, s := range contact {
		if campusTextProblem(s) != "has_contact" {
			t.Errorf("contact not caught: %q", s)
		}
	}
	if campusTextProblem("Асхана сағат 8-де ашыла ма?") != "" {
		t.Error("clean text refused")
	}
}

func TestCampusVerifierGate(t *testing.T) {
	campusOn(t)
	if ok, _ := campusVerified(ctx(), 1); ok {
		t.Fatal("unknown user verified")
	}
	CampusVerifier = nil
	if ok, _ := campusVerified(ctx(), 1); ok {
		t.Fatal("no verifier wired must mean unverified while CAMPUS_REQUIRE_VERIFIED is on")
	}
	t.Setenv("CAMPUS_REQUIRE_VERIFIED", "false")
	u := newUser(t, userOpt{university: "GATE-U"})
	newPost(t, u, nil) // dev / tests: everyone posts
}

func TestCampusPermissions(t *testing.T) {
	campusOn(t)
	uni := "PERM-U"
	a := student(t, uni, true)
	unv := student(t, uni, false)
	other := student(t, "OTHER-U", true)
	pid := newPost(t, a, nil)

	// signed out
	if r := do(t, "GET", "/api/campus/posts", 0, nil); r.Code != 401 {
		t.Fatalf("signed out list: %d", r.Code)
	}
	if r := do(t, "POST", "/api/campus/posts", 0, cpBody(nil)); r.Code != 401 {
		t.Fatalf("signed out post: %d", r.Code)
	}
	if m := must(t, do(t, "GET", "/api/campus/me", 0, nil), 200); m["block"] != "signin" {
		t.Fatalf("me signed out: %v", m)
	}
	// no university
	nouni := newUser(t, userOpt{})
	exec(t, `update users set university = null where id = $1`, nouni)
	if r := do(t, "GET", "/api/campus/posts", nouni, nil); r.Code != 403 || r.code() != "no_university" {
		t.Fatalf("no university: %d %s", r.Code, r.Body)
	}
	// unverified: reads, cannot write
	m := must(t, do(t, "GET", "/api/campus/posts", unv, nil), 200)
	if len(m["posts"].([]any)) != 1 {
		t.Fatalf("unverified member reads: %v", m)
	}
	if me := must(t, do(t, "GET", "/api/campus/me", unv, nil), 200); me["block"] != "unverified" || me["canPost"] != false {
		t.Fatalf("me unverified: %v", me)
	}
	for _, c := range []struct {
		path string
		body any
	}{
		{"/api/campus/posts", cpBody(nil)},
		{"/api/campus/posts/" + itoa(pid) + "/answers", map[string]any{"body": "Үшінші қабатта"}},
		{"/api/campus/vote", map[string]any{"kind": "post", "id": pid, "up": true}},
		{"/api/campus/posts/" + itoa(pid) + "/poll", map[string]any{"option": 0}},
	} {
		if r := do(t, "POST", c.path, unv, c.body); r.Code != 403 || r.code() != "unverified" {
			t.Fatalf("unverified %s: %d %s", c.path, r.Code, r.Body)
		}
	}
	// another university: invisible (404), and not in its list
	if r := do(t, "GET", "/api/campus/posts/"+itoa(pid), other, nil); r.Code != 404 {
		t.Fatalf("other university read: %d", r.Code)
	}
	if r := do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/answers", other, map[string]any{"body": "Білмеймін"}); r.Code != 404 {
		t.Fatalf("other university answer: %d", r.Code)
	}
	if r := do(t, "POST", "/api/campus/vote", other, map[string]any{"kind": "post", "id": pid, "up": true}); r.Code != 404 {
		t.Fatalf("other university vote: %d", r.Code)
	}
	if m := must(t, do(t, "GET", "/api/campus/posts", other, nil), 200); len(m["posts"].([]any)) != 0 {
		t.Fatalf("other university list leaks: %v", m)
	}
	if r := do(t, "GET", "/api/campus/posts?university="+uni, other, nil); strings.Contains(r.Body.String(), "кір жуатын") {
		t.Fatal("?university= must be moderators only")
	}
	// a moderator reads any university
	mod := newUser(t, userOpt{university: "MOD-U"})
	exec(t, `insert into admin_grants (user_id, scope, reason) values ($1, 'moderator', 'тест модераторы')`, mod)
	if m := must(t, do(t, "GET", "/api/campus/posts?university="+uni, mod, nil), 200); len(m["posts"].([]any)) != 1 {
		t.Fatalf("moderator list: %v", m)
	}
	must(t, do(t, "GET", "/api/campus/posts/"+itoa(pid), mod, nil), 200)
	// blocked account (user_blocks, the existing ban)
	banned := student(t, uni, true)
	exec(t, `insert into user_blocks (user_id, reason) values ($1, 'спам жазды')`, banned)
	if r := do(t, "POST", "/api/campus/posts", banned, cpBody(nil)); r.Code != 403 || r.code() != "account_restricted" {
		t.Fatalf("banned post: %d %s", r.Code, r.Body)
	}
	if r := do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/answers", banned, map[string]any{"body": "Жауап"}); r.Code != 403 {
		t.Fatalf("banned answer: %d", r.Code)
	}
	if me := must(t, do(t, "GET", "/api/campus/me", banned, nil), 200); me["block"] != "blocked" {
		t.Fatalf("me banned: %v", me)
	}
	// no consent
	nc := student(t, uni, true)
	exec(t, `update users set consent_at = null where id = $1`, nc)
	if r := do(t, "POST", "/api/campus/posts", nc, cpBody(nil)); r.Code != 403 || r.code() != "consent_required" {
		t.Fatalf("no consent: %d %s", r.Code, r.Body)
	}
	// someone else's post cannot be deleted
	if r := do(t, "DELETE", "/api/campus/posts/"+itoa(pid), other, nil); r.Code != 404 {
		t.Fatalf("delete other's: %d", r.Code)
	}
	// admin routes: a student is refused
	if r := do(t, "POST", "/api/admin/campus/moderate", a, map[string]any{"kind": "post", "id": pid, "hidden": true, "reason": "тексеру"}); r.Code != 403 {
		t.Fatalf("student moderates: %d", r.Code)
	}
}

func TestCampusRulesAndBadInput(t *testing.T) {
	campusOn(t)
	a := student(t, "INPUT-U", true)
	if r := do(t, "POST", "/api/campus/posts", a, cpBody(map[string]any{"rules": false})); r.Code != 400 || r.code() != "rules_required" {
		t.Fatalf("first post without the rule card: %d %s", r.Code, r.Body)
	}
	if me := must(t, do(t, "GET", "/api/campus/me", a, nil), 200); me["rulesAccepted"] != false || me["canPost"] != true {
		t.Fatalf("me before rules: %v", me)
	}
	newPost(t, a, nil)
	newPost(t, a, map[string]any{"rules": false}) // accepted once is enough
	if me := must(t, do(t, "GET", "/api/campus/me", a, nil), 200); me["rulesAccepted"] != true {
		t.Fatalf("me after rules: %v", me)
	}
	cases := []struct {
		body any
		code string
	}{
		{cpBody(map[string]any{"kind": "story"}), "bad_request"},
		{cpBody(map[string]any{"topic": "politics"}), "bad_request"},
		{cpBody(map[string]any{"title": "қысқа"}), "bad_text"},
		{cpBody(map[string]any{"title": strings.Repeat("ұ", 151)}), "bad_text"},
		{cpBody(map[string]any{"body": strings.Repeat("а", 2001)}), "bad_text"},
		{cpBody(map[string]any{"title": "Сұрақ бар\x00 мұнда ма екен"}), "bad_request"},
		{cpBody(map[string]any{"title": "Сұрақ бар\u0007 мұнда ма екен"}), "bad_text"},
		{cpBody(map[string]any{"title": 12345}), "bad_request"},
		{cpBody(map[string]any{"options": "a,b"}), "bad_request"},
		{cpBody(map[string]any{"options": []string{"а", "б"}}), "bad_poll"},
		{cpBody(map[string]any{"kind": "poll", "options": []string{"жалғыз"}}), "bad_poll"},
		{cpBody(map[string]any{"kind": "poll", "options": []string{"1", "2", "3", "4", "5", "6", "7"}}), "bad_poll"},
		{cpBody(map[string]any{"kind": "poll", "options": []string{"Иә", "иә"}}), "bad_poll"},
		{cpBody(map[string]any{"kind": "poll", "options": []string{"Иә", "Жоқ"}, "days": 15}), "bad_poll"},
		{cpBody(map[string]any{"kind": "poll", "options": []string{"Иә", ""}}), "bad_poll"},
		{cpBody(map[string]any{"body": "маған жаз +7 701 555 44 33"}), "has_contact"},
		{cpBody(map[string]any{"body": "кесте мына жерде https://example.org/x"}), "has_contact"},
		{cpBody(map[string]any{"body": "бұл не бля"}), "profanity"},
		{cpBody(map[string]any{"kind": "poll", "options": []string{"Иә", "пиздец"}}), "profanity"},
	}
	for i, c := range cases {
		if r := do(t, "POST", "/api/campus/posts", a, c.body); r.Code != 400 || r.code() != c.code {
			t.Errorf("case %d: want 400 %s, got %d %s", i, c.code, r.Code, r.Body)
		}
	}
	// broken JSON, NUL bytes, huge body: 400, never 500
	for _, raw := range [][]byte{[]byte(`{"kind":`), []byte("\x00\x00"), bytes.Repeat([]byte("а"), 64<<10), []byte(`[]`)} {
		if r := send(t, "POST", "/api/campus/posts", a, "application/json", raw); r.Code != 400 {
			t.Errorf("raw body: %d %s", r.Code, r.Body)
		}
	}
	for _, q := range []string{"?topic=x", "?sort=hot", "?before=-1", "?before=abc", "?page=101", "?page=x"} {
		if r := do(t, "GET", "/api/campus/posts"+q, a, nil); r.Code != 400 {
			t.Errorf("list %s: %d", q, r.Code)
		}
	}
	for _, p := range []string{"/api/campus/posts/abc", "/api/campus/posts/0", "/api/campus/posts/99999999"} {
		if r := do(t, "GET", p, a, nil); r.Code != 404 {
			t.Errorf("get %s: %d", p, r.Code)
		}
	}
	for _, b := range []any{map[string]any{"kind": "post", "id": 1}, map[string]any{"kind": "x", "id": 1, "up": true}, map[string]any{"kind": "post", "id": "1", "up": true}} {
		if r := do(t, "POST", "/api/campus/vote", a, b); r.Code != 400 {
			t.Errorf("vote %v: %d", b, r.Code)
		}
	}
}

func TestCampusAnonymityNeverLeaks(t *testing.T) {
	campusOn(t)
	uni := "ANON-U"
	author := student(t, uni, true)
	exec(t, `update users set name = 'Жасырынбек Құпиясов' where id = $1`, author)
	reader := student(t, uni, true)
	pid := newPost(t, author, map[string]any{"anonymous": true, "topic": "teachers", "title": "Оқытушы емтиханда не сұрайды?"})
	poll := newPost(t, author, map[string]any{"anonymous": true, "kind": "poll", "options": []string{"Иә", "Жоқ"}, "title": "Асханадағы баға қымбат па?"})
	must(t, do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/answers", author, map[string]any{"body": "Өзім де білгім келеді", "anonymous": true}), 201)
	must(t, do(t, "POST", "/api/campus/vote", reader, map[string]any{"kind": "post", "id": pid, "up": true}), 200)
	authorID := strconv.FormatInt(author, 10)
	check := func(what string, r resp) {
		t.Helper()
		if r.Code != 200 && r.Code != 201 {
			t.Fatalf("%s: %d %s", what, r.Code, r.Body)
		}
		raw := r.Body.String()
		for _, leak := range []string{"authorId", "user_id", "userId", "Жасырынбек", "Құпиясов", "Жасырынбек Қ."} {
			if strings.Contains(raw, leak) {
				t.Fatalf("%s leaks %q: %s", what, leak, raw)
			}
		}
		for _, needle := range []string{`"author":` + authorID, `:` + authorID + `,`, `:` + authorID + `}`} {
			if strings.Contains(raw, needle) {
				t.Fatalf("%s carries the author id: %s", what, raw)
			}
		}
		if !strings.Contains(raw, `"author":null`) {
			t.Fatalf("%s: anonymous author not null: %s", what, raw)
		}
	}
	check("list", do(t, "GET", "/api/campus/posts", reader, nil))
	check("top", do(t, "GET", "/api/campus/posts?sort=top", reader, nil))
	check("detail", do(t, "GET", "/api/campus/posts/"+itoa(pid), reader, nil))
	check("poll detail", do(t, "GET", "/api/campus/posts/"+itoa(poll), reader, nil))
	check("own detail", do(t, "GET", "/api/campus/posts/"+itoa(pid), author, nil))
	if r := do(t, "GET", "/api/campus/me", reader, nil); strings.Contains(r.Body.String(), "Жасырынбек") || strings.Contains(r.Body.String(), "authorId") {
		t.Fatalf("me leaks: %s", r.Body)
	}
	// the pinned post of the day is anonymous too
	if m := must(t, do(t, "GET", "/api/campus/posts", reader, nil), 200); m["pinned"] == nil {
		t.Fatal("voted post not pinned")
	}
	// moderators see who wrote it
	mod := newUser(t, userOpt{university: uni})
	exec(t, `insert into admin_grants (user_id, scope, reason) values ($1, 'moderator', 'тест модераторы')`, mod)
	r := do(t, "GET", "/api/campus/posts/"+itoa(pid), mod, nil)
	if !strings.Contains(r.Body.String(), `"authorId":`+authorID) {
		t.Fatalf("moderator does not see the author: %s", r.Body)
	}
	if strings.Contains(r.Body.String(), "Жасырынбек") {
		t.Fatal("anonymous name shown even to moderators: id is enough")
	}
	// a named post shows the short name only
	named := student(t, uni, true)
	exec(t, `update users set name = 'Аружан Тестова' where id = $1`, named)
	nid := newPost(t, named, map[string]any{"title": "Кітапхана сенбіде ашық па?"})
	r = do(t, "GET", "/api/campus/posts/"+itoa(nid), reader, nil)
	if !strings.Contains(r.Body.String(), `"name":"Аружан Т."`) || strings.Contains(r.Body.String(), "Тестова") {
		t.Fatalf("named author: %s", r.Body)
	}
}

func TestCampusRateLimits(t *testing.T) {
	campusOn(t)
	t.Setenv("CAMPUS_DAILY_POSTS", "2")
	t.Setenv("CAMPUS_HOURLY_ANSWERS", "2")
	uni := "RATE-U"
	a := student(t, uni, true)
	b := student(t, uni, true)
	pid := newPost(t, a, nil)
	newPost(t, a, nil)
	if r := do(t, "POST", "/api/campus/posts", a, cpBody(nil)); r.Code != 429 || r.code() != "daily_limit" {
		t.Fatalf("third post: %d %s", r.Code, r.Body)
	}
	for i := 0; i < 2; i++ {
		must(t, do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/answers", b, map[string]any{"body": "Жауап нөмір " + itoa(int64(i))}), 201)
	}
	if r := do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/answers", b, map[string]any{"body": "Тағы бір жауап"}); r.Code != 429 || r.code() != "hourly_limit" {
		t.Fatalf("third answer in an hour: %d %s", r.Code, r.Body)
	}
	later := time.Now().Add(61 * time.Minute)
	Now = func() time.Time { return later }
	must(t, do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/answers", b, map[string]any{"body": "Бір сағаттан кейін"}), 201)
	// the asker got one batched note for the post, not one per answer (the key folds them)
	deadline := time.Now().Add(3 * time.Second)
	for {
		digests.Lock()
		n := len(digests.msgs[a])
		digests.Unlock()
		if n >= 3 || time.Now().After(deadline) {
			if n == 0 {
				t.Fatal("asker not told about answers")
			}
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	digests.Lock()
	got := digests.msgs[a][0]
	digests.Unlock()
	if !strings.Contains(got, "кір жуатын") {
		t.Fatalf("digest text: %q", got)
	}
}

func TestCampusDigestKeyBatchesAnswers(t *testing.T) {
	// The real dispatcher folds items with one delivery key: several answers to one post on one day
	// are one inbox row and one digest line.
	campusOn(t)
	t.Setenv("FEATURE_CAMPUS", "on")
	uni := "DIGEST-U"
	a := student(t, uni, true)
	b := student(t, uni, true)
	NotifyDigest = func(ctx context.Context, uid int64, text string) error {
		_, err := notify.DigestAs(ctx, uid, notify.CatCommunity, Now(), text)
		return err
	}
	pid := newPost(t, a, nil)
	for i := 0; i < 3; i++ {
		must(t, do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/answers", b, map[string]any{"body": "Жауап " + itoa(int64(i))}), 201)
	}
	deadline := time.Now().Add(3 * time.Second)
	n := 0
	for time.Now().Before(deadline) {
		n = scalar[int](t, `select count(*)::int from notify_outbox where user_id = $1 and kind = 'digest'`, a)
		if n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	n = scalar[int](t, `select count(*)::int from notify_outbox where user_id = $1 and kind = 'digest'`, a)
	if n != 1 {
		t.Fatalf("want one batched digest item, got %d", n)
	}
}

func TestCampusPollFlow(t *testing.T) {
	campusOn(t)
	uni := "POLL-U"
	a := student(t, uni, true)
	b := student(t, uni, true)
	c := student(t, uni, true)
	pid := newPost(t, a, map[string]any{"kind": "poll", "topic": "food", "title": "Асханада қай тамақ дәмді?", "body": "", "options": []string{"Палау", "Манты", "Лағман"}, "days": 2})
	post := must(t, do(t, "GET", "/api/campus/posts/"+itoa(pid), b, nil), 200)["post"].(map[string]any)
	pl := post["poll"].(map[string]any)
	if pl["total"] != nil || pl["options"].([]any)[0].(map[string]any)["votes"] != nil {
		t.Fatalf("results before voting: %v", pl)
	}
	if len(pl["options"].([]any)) != 3 || pl["closed"] != false {
		t.Fatalf("poll: %v", pl)
	}
	res := must(t, do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/poll", b, map[string]any{"option": 1}), 200)["poll"].(map[string]any)
	if res["total"].(float64) != 1 || res["myVote"].(float64) != 1 {
		t.Fatalf("after vote: %v", res)
	}
	if r := do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/poll", b, map[string]any{"option": 0}); r.Code != 409 || r.code() != "already_voted" {
		t.Fatalf("double vote: %d %s", r.Code, r.Body)
	}
	if r := do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/poll", c, map[string]any{"option": 5}); r.Code != 400 || r.code() != "bad_poll" {
		t.Fatalf("missing option: %d %s", r.Code, r.Body)
	}
	if r := do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/poll", c, map[string]any{"option": "1"}); r.Code != 400 {
		t.Fatalf("option as string: %d", r.Code)
	}
	if scalar[int](t, `select votes from campus_poll_options where post_id = $1 and idx = 1`, pid) != 1 {
		t.Fatal("double vote counted")
	}
	// the author sees counts without voting
	own := must(t, do(t, "GET", "/api/campus/posts/"+itoa(pid), a, nil), 200)["post"].(map[string]any)["poll"].(map[string]any)
	if own["total"].(float64) != 1 {
		t.Fatalf("author view: %v", own)
	}
	// not a poll
	q := newPost(t, a, nil)
	if r := do(t, "POST", "/api/campus/posts/"+itoa(q)+"/poll", b, map[string]any{"option": 0}); r.Code != 400 || r.code() != "bad_poll" {
		t.Fatalf("vote on a question: %d %s", r.Code, r.Body)
	}
	// closed after N days: no votes, results for everyone
	later := time.Now().Add(49 * time.Hour)
	Now = func() time.Time { return later }
	if r := do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/poll", c, map[string]any{"option": 0}); r.Code != 409 || r.code() != "poll_closed" {
		t.Fatalf("closed poll: %d %s", r.Code, r.Body)
	}
	closed := must(t, do(t, "GET", "/api/campus/posts/"+itoa(pid), c, nil), 200)["post"].(map[string]any)["poll"].(map[string]any)
	if closed["closed"] != true || closed["total"].(float64) != 1 {
		t.Fatalf("closed view: %v", closed)
	}
	// who voted for what is never in the JSON
	if r := do(t, "GET", "/api/campus/posts/"+itoa(pid), c, nil); strings.Contains(r.Body.String(), strconv.FormatInt(b, 10)+",") {
		t.Fatalf("voter id in poll JSON: %s", r.Body)
	}
}

func TestCampusBestAnswerAndVotes(t *testing.T) {
	campusOn(t)
	uni := "BEST-U"
	asker := student(t, uni, true)
	helper := student(t, uni, true)
	stranger := student(t, uni, true)
	pid := newPost(t, asker, nil)
	aid := id(t, must(t, do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/answers", helper, map[string]any{"body": "Үшінші қабатта, 305 бөлме"}), 201), "answer")
	own := id(t, must(t, do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/answers", asker, map[string]any{"body": "Өзім таптым"}), 201), "answer")

	// only the asker marks the best answer
	if r := do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/best", stranger, map[string]any{"answerId": aid}); r.Code != 404 {
		t.Fatalf("stranger marks best: %d", r.Code)
	}
	if r := do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/best", helper, map[string]any{"answerId": aid}); r.Code != 404 {
		t.Fatalf("answerer marks own best: %d", r.Code)
	}
	m := must(t, do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/best", asker, map[string]any{"answerId": aid}), 200)
	if aw, _ := m["award"].(map[string]any); aw == nil || aw["xp"].(float64) != 10 {
		t.Fatalf("award: %v", m)
	}
	waitSent(t, helper, "үздік")
	d := must(t, do(t, "GET", "/api/campus/posts/"+itoa(pid), stranger, nil), 200)
	first := d["answers"].([]any)[0].(map[string]any)
	if first["id"].(float64) != float64(aid) || first["best"] != true {
		t.Fatalf("best answer first: %v", d["answers"])
	}
	// own answer: no award; switching back takes the earlier award away
	m = must(t, do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/best", asker, map[string]any{"answerId": own}), 200)
	if m["award"] != nil {
		t.Fatalf("self award: %v", m)
	}
	if n := scalar[int64](t, `select coalesce(sum(delta), 0) from xp_events where user_id = $1 and reason like $2 || '%'`, helper, ReasonCampusBest); n != 0 {
		t.Fatalf("award not reversed: %d", n)
	}
	// a discussion has no best answer
	disc := newPost(t, asker, map[string]any{"kind": "discussion", "title": "Жатақханадағы интернет туралы талқылайық"})
	dAns := id(t, must(t, do(t, "POST", "/api/campus/posts/"+itoa(disc)+"/answers", helper, map[string]any{"body": "Кешке баяулайды"}), 201), "answer")
	if r := do(t, "POST", "/api/campus/posts/"+itoa(disc)+"/best", asker, map[string]any{"answerId": dAns}); r.Code != 400 || r.code() != "not_question" {
		t.Fatalf("best on a discussion: %d %s", r.Code, r.Body)
	}
	// the daily cap of the points rule: 3 awards a day
	t.Setenv("CAMPUS_DAILY_POSTS", "20")
	for i := 0; i < 4; i++ {
		p := newPost(t, asker, map[string]any{"title": "Сұрақ нөмірі " + itoa(int64(i)) + " кампус туралы"})
		a := id(t, must(t, do(t, "POST", "/api/campus/posts/"+itoa(p)+"/answers", helper, map[string]any{"body": "Жауап беремін"}), 201), "answer")
		must(t, do(t, "POST", "/api/campus/posts/"+itoa(p)+"/best", asker, map[string]any{"answerId": a}), 200)
	}
	if n := scalar[int64](t, `select count(*) from xp_events where user_id = $1 and reason = $2 and delta > 0`, helper, ReasonCampusBest); n > 3 {
		t.Fatalf("daily cap broken: %d awards", n)
	}
	// votes: toggle, not own, counted once
	if r := do(t, "POST", "/api/campus/vote", asker, map[string]any{"kind": "post", "id": pid, "up": true}); r.Code != 400 || r.code() != "own_item" {
		t.Fatalf("own vote: %d %s", r.Code, r.Body)
	}
	for i := 0; i < 2; i++ {
		must(t, do(t, "POST", "/api/campus/vote", stranger, map[string]any{"kind": "answer", "id": aid, "up": true}), 200)
	}
	if s := scalar[int](t, `select score from campus_answers where id = $1`, aid); s != 1 {
		t.Fatalf("score after two upvotes by one person: %d", s)
	}
	if m := must(t, do(t, "POST", "/api/campus/vote", stranger, map[string]any{"kind": "answer", "id": aid, "up": false}), 200); m["score"].(float64) != 0 {
		t.Fatalf("unvote: %v", m)
	}
}

func TestCampusPostOfTheDay(t *testing.T) {
	campusOn(t)
	uni := "POTD-U"
	a := student(t, uni, true)
	voters := []int64{student(t, uni, true), student(t, uni, true), student(t, uni, true)}
	old := newPost(t, a, map[string]any{"title": "Кешегі ең танымал сұрақ осы"})
	p1 := newPost(t, a, map[string]any{"title": "Бірінші жаңа сұрақ кампуста"})
	p2 := newPost(t, a, map[string]any{"title": "Екінші жаңа сұрақ кампуста"})
	p3 := newPost(t, a, map[string]any{"title": "Үшінші жаңа сұрақ кампуста"})
	exec(t, `update campus_posts set created_at = now() - interval '30 hours' where id = $1`, old)
	vote := func(pid int64, n int) {
		for _, v := range voters[:n] {
			must(t, do(t, "POST", "/api/campus/vote", v, map[string]any{"kind": "post", "id": pid, "up": true}), 200)
		}
	}
	pinned := func() int64 {
		m := must(t, do(t, "GET", "/api/campus/posts", a, nil), 200)
		if m["pinned"] == nil {
			return 0
		}
		return int64(m["pinned"].(map[string]any)["id"].(float64))
	}
	if got := pinned(); got != 0 {
		t.Fatalf("pinned with no votes: %d", got)
	}
	vote(old, 3) // older than 24h: never pinned
	vote(p2, 2)
	vote(p3, 2)
	if got := pinned(); got != p2 {
		t.Fatalf("tie on score: want the older %d, got %d", p2, got)
	}
	must(t, do(t, "POST", "/api/campus/posts/"+itoa(p3)+"/answers", voters[0], map[string]any{"body": "Жауап бар"}), 201)
	if got := pinned(); got != p3 {
		t.Fatalf("tie on score: want more answers %d, got %d", p3, got)
	}
	vote(p1, 3)
	if got := pinned(); got != p1 {
		t.Fatalf("top score: want %d, got %d", p1, got)
	}
	if me := must(t, do(t, "GET", "/api/campus/me", a, nil), 200); me["pinned"].(map[string]any)["id"].(float64) != float64(p1) || me["recent"].(float64) != 4 {
		t.Fatalf("me pinned/recent: %v", me)
	}
	// topic counts and filter
	m := must(t, do(t, "GET", "/api/campus/posts?topic=dorm", a, nil), 200)
	if m["topics"].(map[string]any)["dorm"].(float64) != 4 || m["total"].(float64) != 4 || m["pinned"] != nil {
		t.Fatalf("topics: %v", m)
	}
	if m := must(t, do(t, "GET", "/api/campus/posts?topic=food", a, nil), 200); len(m["posts"].([]any)) != 0 {
		t.Fatalf("topic filter: %v", m)
	}
	top := must(t, do(t, "GET", "/api/campus/posts?sort=top", a, nil), 200)["posts"].([]any)
	if int64(top[0].(map[string]any)["id"].(float64)) != old && int64(top[0].(map[string]any)["id"].(float64)) != p1 {
		t.Fatalf("top sort: %v", top[0])
	}
	// a day later nothing from today qualifies any more
	later := time.Now().Add(25 * time.Hour)
	Now = func() time.Time { return later }
	if got := pinned(); got != 0 {
		t.Fatalf("stale post of the day: %d", got)
	}
}

// campusMux is Routes plus the shared moderation routes (POST /api/reports, the queue).
func campusSend(t *testing.T, method, path string, uid int64, body string) resp {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Origin", "https://studenthub-plus-kz.vercel.app")
	r.Header.Set("Content-Type", "application/json")
	if uid != 0 {
		tok, err := auth.Sign(auth.Claims{UserID: uid, Version: 1, Exp: time.Now().Add(time.Hour).Unix()})
		if err != nil {
			t.Fatal(err)
		}
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok})
	}
	m := http.NewServeMux()
	Routes(m)
	moderation.Routes(m, func(h http.Handler) http.Handler { return h })
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	return resp{w}
}

func TestCampusReportAutoHideAndModeration(t *testing.T) {
	campusOn(t)
	t.Setenv("REPORT_HIDE_AFTER", "2")
	uni := "REPORT-U"
	author := student(t, uni, true)
	reader := student(t, uni, true)
	pid := newPost(t, author, map[string]any{"anonymous": true, "topic": "teachers", "title": "Оқытушы туралы жеке әңгіме"})
	rep := func(uid int64, kind string, id int64) resp {
		return campusSend(t, "POST", "/api/reports", uid, `{"kind":"`+kind+`","id":"`+itoa(id)+`","reason":"Жеке шабуыл"}`)
	}
	// a student of another university can't confirm the post exists by reporting it
	if r := rep(student(t, "OTHER-U", true), TargetCampusPost, pid); r.Code != 404 {
		t.Fatalf("report from another university: %d %s", r.Code, r.Body)
	}
	if r := rep(reader, TargetCampusPost, pid); r.Code != 200 || strings.Contains(r.Body.String(), `"hidden":true`) {
		t.Fatalf("first report: %d %s", r.Code, r.Body)
	}
	rep(reader, TargetCampusPost, pid) // the same reporter twice counts once
	if scalar[string](t, `select status from campus_posts where id = $1`, pid) != "active" {
		t.Fatal("hidden by one person's repeated reports")
	}
	if r := rep(student(t, uni, true), TargetCampusPost, pid); !strings.Contains(r.Body.String(), `"hidden":true`) {
		t.Fatalf("second distinct report: %s", r.Body)
	}
	if r := do(t, "GET", "/api/campus/posts/"+itoa(pid), reader, nil); r.Code != 404 {
		t.Fatal("hidden post visible to students")
	}
	if m := must(t, do(t, "GET", "/api/campus/posts", reader, nil), 200); len(m["posts"].([]any)) != 0 {
		t.Fatal("hidden post in the feed")
	}
	must(t, do(t, "GET", "/api/campus/posts/"+itoa(pid), author, nil), 200) // the author still sees it
	var by int64
	if err := db.Tx(ctx(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx(), `select submitted_by from submissions where kind = $1 and payload->>'kind' = $2 and payload->>'id' = $3`,
			KindHidden, TargetCampusPost, itoa(pid)).Scan(&by)
	}); err != nil {
		t.Fatal(err)
	}
	if by != author {
		t.Fatal("queue lost the anonymous author")
	}
	// answers are reportable too
	other := newPost(t, author, nil)
	aid := id(t, must(t, do(t, "POST", "/api/campus/posts/"+itoa(other)+"/answers", reader, map[string]any{"body": "Жауап мәтіні"}), 201), "answer")
	if r := rep(author, TargetCampusAnswer, aid); r.Code != 200 {
		t.Fatalf("report answer: %d %s", r.Code, r.Body)
	}
	// moderators: edit (shows «edited by a moderator») and hide; audited
	mod := newUser(t, userOpt{university: uni})
	exec(t, `insert into admin_grants (user_id, scope, reason) values ($1, 'moderator', 'тест модераторы')`, mod)
	must(t, do(t, "POST", "/api/admin/campus/edit", mod, map[string]any{"kind": "post", "id": other, "body": "Модератор өңдеді: оқыту туралы ғана", "reason": "жеке тұлға туралы"}), 200)
	d := must(t, do(t, "GET", "/api/campus/posts/"+itoa(other), reader, nil), 200)["post"].(map[string]any)
	if d["editedByMod"] != true || !strings.Contains(d["body"].(string), "оқыту туралы") {
		t.Fatalf("edit: %v", d)
	}
	if r := do(t, "POST", "/api/admin/campus/edit", mod, map[string]any{"kind": "answer", "id": aid, "title": "Тақырып атауы ұзын", "body": "x", "reason": "себебі"}); r.Code != 400 {
		t.Fatalf("edit answer with a title: %d", r.Code)
	}
	if r := do(t, "POST", "/api/admin/campus/edit", mod, map[string]any{"kind": "post", "id": other, "body": "мәтін", "reason": ""}); r.Code != 400 {
		t.Fatalf("edit without reason: %d", r.Code)
	}
	must(t, do(t, "POST", "/api/admin/campus/moderate", mod, map[string]any{"kind": "answer", "id": aid, "hidden": true, "reason": "дөрекі жауап"}), 200)
	if scalar[string](t, `select status from campus_answers where id = $1`, aid) != "hidden" {
		t.Fatal("moderator hide failed")
	}
	if n := scalar[int64](t, `select count(*) from audit_log where actor_id = $1 and action in ('campus_edit', 'community_hide')`, mod); n != 2 {
		t.Fatalf("audit rows: %d", n)
	}
}

func TestCampusDeleteAndExport(t *testing.T) {
	campusOn(t)
	uni := "DEL-U"
	a := student(t, uni, true)
	b := student(t, uni, true)
	pid := newPost(t, a, nil)
	aid := id(t, must(t, do(t, "POST", "/api/campus/posts/"+itoa(pid)+"/answers", b, map[string]any{"body": "Жауап"}), 201), "answer")
	if r := do(t, "DELETE", "/api/campus/answers/"+itoa(aid), a, nil); r.Code != 404 {
		t.Fatalf("delete other's answer: %d", r.Code)
	}
	must(t, do(t, "DELETE", "/api/campus/answers/"+itoa(aid), b, nil), 200)
	if n := scalar[int](t, `select answers from campus_posts where id = $1`, pid); n != 0 {
		t.Fatalf("answer count after delete: %d", n)
	}
	must(t, do(t, "DELETE", "/api/campus/posts/"+itoa(pid), a, nil), 200)
	if r := do(t, "GET", "/api/campus/posts/"+itoa(pid), a, nil); r.Code != 404 {
		t.Fatalf("deleted post readable: %d", r.Code)
	}
	// app_user (RLS) sees only its own rows
	var n int
	if err := db.WithUser(ctx(), b, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx(), `select count(*) from campus_posts`).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("RLS: another student's posts visible to app_user: %d", n)
	}
}
