package wabot

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func TestCodeIssueRedeemExpirySingleUse(t *testing.T) {
	s := env(t, true)
	ctx := context.Background()
	a, b := newUser(t, "kk"), newUser(t, "ru")
	chatA, chatB := nextChat(false), nextChat(false)

	code, exp, err := IssueCode(ctx, s, a)
	if err != nil || len(code) != CodeLen || time.Until(exp) > CodeTTL+time.Second {
		t.Fatalf("issue: %q %v %v", code, exp, err)
	}
	var stored int
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from wa_link_codes where code_hash = convert_to($1, 'UTF8')`, code).Scan(&stored)
	})
	if stored != 0 {
		t.Fatal("the code itself is stored")
	}
	// a second code kills the first
	code2, _, _ := IssueCode(ctx, s, a)
	if _, err := Redeem(ctx, s, code, chatA); !errors.Is(err, errCodeInvalid) {
		t.Fatalf("an old code redeemed: %v", err)
	}
	if uid, err := Redeem(ctx, s, code2, chatA); err != nil || uid != a {
		t.Fatalf("redeem: %d %v", uid, err)
	}
	if uid, _ := LinkedUser(ctx, s, chatA); uid != a {
		t.Fatalf("linked user %d", uid)
	}
	// single use
	if _, err := Redeem(ctx, s, code2, chatB); !errors.Is(err, errCodeInvalid) {
		t.Fatalf("a used code redeemed again: %v", err)
	}
	// expiry
	old := Now
	t.Cleanup(func() { Now = old })
	code3, _, _ := IssueCode(ctx, s, b)
	Now = func() time.Time { return old().Add(CodeTTL + time.Minute) }
	if _, err := Redeem(ctx, s, code3, chatB); !errors.Is(err, errCodeInvalid) {
		t.Fatalf("an expired code redeemed: %v", err)
	}
	Now = old
	// a chat bound to A cannot be taken by B's code; the code is used up anyway
	code4, _, _ := IssueCode(ctx, s, b)
	if _, err := Redeem(ctx, s, code4, chatA); !errors.Is(err, errChatTaken) {
		t.Fatalf("chat taken: %v", err)
	}
	if _, err := Redeem(ctx, s, code4, chatB); !errors.Is(err, errCodeInvalid) {
		t.Fatalf("the refused code still works: %v", err)
	}
	// the stored chat is encrypted and opens to the same id
	if got, err := chatOf(ctx, s, a); err != nil || got != chatA {
		t.Fatalf("chatOf: %q %v", got, err)
	}
	var enc string
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select chat_enc from wa_links where user_id = $1`, a).Scan(&enc)
	})
	if strings.Contains(enc, strings.TrimSuffix(chatA, "@s.whatsapp.net")) {
		t.Fatal("the phone number is stored in plain text")
	}
	// own row through RLS; the switch; unlink
	if l, err := LoadLink(ctx, a); err != nil || !l.Linked || l.RemindLessons {
		t.Fatalf("load link: %+v %v", l, err)
	}
	if ok, _ := SetRemindLessons(ctx, a, true); !ok {
		t.Fatal("remind")
	}
	if ok, _ := SetRemindLessons(ctx, b, true); ok {
		t.Fatal("remind for an unlinked student")
	}
	if l, _ := LoadLink(ctx, b); l.Linked {
		t.Fatal("b sees a link")
	}
	if err := Unlink(ctx, a); err != nil {
		t.Fatal(err)
	}
	if uid, _ := LinkedUser(ctx, s, chatA); uid != 0 {
		t.Fatal("still linked")
	}
}

func TestPrivateLinkingAndStop(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	useAI(t)
	tl := useTools(t)
	ctx := context.Background()
	uid := newUser(t, "kk")
	chat := nextChat(false)
	msg := func(text string) string {
		return joined(Handle(ctx, s, Incoming{Chat: chat, Sender: chat, Text: text}))
	}
	if out := msg("кесте"); !strings.Contains(out, "WhatsApp қосу") || tl.timetable != 0 {
		t.Fatalf("unlinked: %q", out)
	}
	if out := msg("менің паролім qwerty123"); strings.Contains(out, "qwerty123") || !strings.Contains(out, "құпиясөз") {
		t.Fatalf("password: %q", out)
	}
	code, _, _ := IssueCode(ctx, s, uid)
	if out := msg(strings.ToLower(code[:3]) + "-" + code[3:]); !strings.Contains(out, "байланды") {
		t.Fatalf("redeem: %q", out)
	}
	if out := msg("1"); !strings.Contains(out, "Математика") || tl.timetable != 1 {
		t.Fatalf("timetable: %q", out)
	}
	if out := msg("бағалар"); !strings.Contains(out, "1-рейтинг: *90*") {
		t.Fatalf("grades: %q", out)
	}
	if out := msg("тоқтат"); !strings.Contains(out, "ажыратылды") {
		t.Fatalf("stop: %q", out)
	}
	if id, _ := LinkedUser(ctx, s, chat); id != 0 {
		t.Fatal("stop did not unlink")
	}
}

func TestPrivateOffMeansPublicOnly(t *testing.T) {
	s := env(t, false)
	memLimits(t)
	ai := useAI(t)
	tl := useTools(t)
	ctx := context.Background()
	uid := newUser(t, "kk")
	chat := nextChat(false)
	t.Setenv("FEATURE_WHATSAPP_PRIVATE", "true")
	linkChat(t, s, uid, chat)
	t.Setenv("FEATURE_WHATSAPP_PRIVATE", "false")
	for _, q := range []string{"1", "кесте", "справка", "мәзір", "тоқтат"} {
		out := joined(Handle(ctx, s, Incoming{Chat: chat, Sender: chat, Text: q}))
		if !strings.Contains(out, "жақында") && !strings.Contains(out, "скоро") {
			t.Errorf("%q: %q", q, out)
		}
	}
	code, _, _ := IssueCode(ctx, s, uid)
	_ = Handle(ctx, s, Incoming{Chat: chat, Sender: chat, Text: code})
	if tl.total() != 0 {
		t.Fatalf("tools called with private off: %d", tl.total())
	}
	if id, _ := LinkedUser(ctx, s, chat); id != uid {
		t.Fatal("«тоқтат» or a code changed the link while private is off")
	}
	out := joined(Handle(ctx, s, Incoming{Chat: chat, Sender: chat, Text: "Грантқа қалай өтінім беремін?"}))
	if ai.calls != 1 || ai.modes[0] != "public" || out == "" {
		t.Fatalf("general question: calls %d modes %v %q", ai.calls, ai.modes, out)
	}
	// the student endpoints are 404 while private is off
	w := httptest.NewRecorder()
	mux := http.NewServeMux()
	Routes(mux)
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/me/whatsapp", nil))
	if w.Code != 404 {
		t.Fatalf("GET /api/me/whatsapp with private off: %d", w.Code)
	}
}

func TestInternalSecretGuard(t *testing.T) {
	env(t, true)
	memLimits(t)
	useAI(t)
	mux := http.NewServeMux()
	Routes(mux)
	do := func(path, secret string, hdr map[string]string) int {
		r := httptest.NewRequest("POST", path, strings.NewReader(`{"chat":"120363000000000001@g.us","sender":"77000000001@s.whatsapp.net","group":true,"text":"привет"}`))
		if secret != "" {
			r.Header.Set(SecretHeader, secret)
		}
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code
	}
	for _, p := range []string{"/api/internal/wa/message", "/api/internal/wa/outbox"} {
		if c := do(p, "", nil); c != 401 {
			t.Errorf("%s no secret: %d", p, c)
		}
		if c := do(p, testSecret+"x", nil); c != 401 {
			t.Errorf("%s wrong secret: %d", p, c)
		}
		if c := do(p, testSecret, map[string]string{"X-Forwarded-For": "1.2.3.4"}); c != 404 {
			t.Errorf("%s through the proxy: %d", p, c)
		}
		if c := do(p, testSecret, map[string]string{"X-Real-IP": "1.2.3.4"}); c != 404 {
			t.Errorf("%s through the proxy (X-Real-IP): %d", p, c)
		}
		if c := do(p, testSecret, nil); c != 200 {
			t.Errorf("%s right secret: %d", p, c)
		}
	}
	t.Setenv("WA_DATA_KEY", "")
	if c := do("/api/internal/wa/message", testSecret, nil); c != 503 {
		t.Errorf("without WA_DATA_KEY: %d", c)
	}
	t.Setenv("FEATURE_WHATSAPP", "false")
	if c := do("/api/internal/wa/message", testSecret, nil); c != 404 {
		t.Errorf("switched off: %d", c)
	}
}

func TestGroupLimits(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	ctx := context.Background()
	t.Setenv("WA_GROUP_DAILY", "2")
	t.Setenv("WA_SENDER_COOLDOWN_SEC", "30")
	s = Load()
	g := nextChat(true)
	send := func(sender, text string) []Reply {
		return Handle(ctx, s, Incoming{Chat: g, Sender: sender, Group: true, Text: text})
	}
	a := nextChat(false)
	if r := send(a, "Сива, грант деген не?"); len(r) != 1 || !r[0].Quote {
		t.Fatalf("first: %+v", r)
	}
	if r := send(a, "Сива, стипендия қанша?"); r != nil {
		t.Fatalf("cooldown: %+v", r)
	}
	if r := send(nextChat(false), "Сива, грант деген не?"); len(r) != 1 {
		t.Fatalf("another sender: %+v", r)
	}
	r := send(nextChat(false), "Сива, жатақхана қайда?")
	if len(r) != 1 || !strings.Contains(r[0].Text, "лимит") {
		t.Fatalf("group cap note: %+v", r)
	}
	if r := send(nextChat(false), "Сива, кітапхана қайда?"); r != nil {
		t.Fatalf("after the cap: %+v", r)
	}
	if ai.calls != 2 {
		t.Fatalf("model calls %d", ai.calls)
	}
	long := "Сива, " + strings.Repeat("сұрақ ", s.MaxLen/6+2)
	g = nextChat(true) // a fresh group: the first one's budget is spent
	if r := send(nextChat(false), long); len(r) != 1 || !strings.Contains(r[0].Text, "ұзын") {
		t.Fatalf("length cap: %+v", r)
	}
	// the kill switch
	t.Setenv("WA_PAUSED", "true")
	if r := Handle(ctx, Load(), Incoming{Chat: nextChat(true), Sender: nextChat(false), Group: true, Text: "Сива, сәлем"}); r != nil {
		t.Fatalf("paused: %+v", r)
	}
}

func TestCrisisRepeatsAndBudget(t *testing.T) {
	s := env(t, false)
	memLimits(t)
	useAI(t)
	ctx := context.Background()
	t.Setenv("WA_GROUP_DAILY", "3")
	s = Load()
	g, a := nextChat(true), nextChat(false)
	send := func(sender, text string) string {
		return joined(Handle(ctx, s, Incoming{Chat: g, Sender: sender, Group: true, Text: text}))
	}
	if out := send(a, "Сива, өзімді өлтіремін"); !strings.Contains(out, "112") {
		t.Fatalf("first crisis answer: %q", out)
	}
	for i := 0; i < 5; i++ {
		if out := send(a, "Сива, өзімді өлтіремін "+strings.Repeat("!", i+1)); out != "" {
			t.Fatalf("crisis repeat %d answered: %q", i, out)
		}
	}
	// deterministic replies spend the group budget: 3 per day here, the crisis answer took one
	if out := send(nextChat(false), "Сива, менің бағам қандай?"); !strings.Contains(out, "жеке") {
		t.Fatalf("hint: %q", out)
	}
	if out := send(nextChat(false), "Сива, мой GPA?"); out == "" {
		t.Fatal("third reply")
	}
	if out := send(nextChat(false), "Сива, менің кестем"); !strings.Contains(out, "лимит") {
		t.Fatalf("over the budget: %q", out)
	}
	if out := send(nextChat(false), "Сива, менің справкам"); out != "" {
		t.Fatalf("after the note: %q", out)
	}
}

func TestOutboxAtLeastOnce(t *testing.T) {
	s := env(t, false)
	ctx := context.Background()
	testdb.Need(t)
	_ = db.Tx(ctx, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, `delete from wa_outbox`); return err })
	chat := nextChat(true)
	if err := enqueue(ctx, s, []OutMsg{{Chat: chat, Text: "a"}, {Chat: chat, Document: &Document{FileName: "x.pdf", Mime: "application/pdf", Data: []byte("%PDF")}}}); err != nil {
		t.Fatal(err)
	}
	first := deliverable(ctx, s)
	if len(first) != 2 || first[0].ID == "" || first[0].Chat != chat || first[1].Document == nil {
		t.Fatalf("first: %+v", first)
	}
	if again := deliverable(ctx, s); len(again) != 0 {
		t.Fatalf("offered twice within RetryAfter: %+v", again)
	}
	// not acknowledged: offered again after RetryAfter
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update wa_outbox set next_at = now() - interval '1 second'`)
		return err
	})
	if again := deliverable(ctx, s); len(again) != 2 {
		t.Fatalf("not offered again: %+v", again)
	}
	if err := Ack(ctx, []string{first[0].ID, first[1].ID, "not-a-uuid"}); err != nil {
		t.Fatal(err)
	}
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update wa_outbox set next_at = now() - interval '1 second'`)
		return err
	})
	if left := deliverable(ctx, s); len(left) != 0 {
		t.Fatalf("acknowledged messages offered again: %+v", left)
	}
}

func TestToolAllowGate(t *testing.T) {
	s := env(t, false)
	memLimits(t)
	t.Setenv("WEB_SEARCH_DAILY", "2")
	t.Setenv("WA_SENDER_COOLDOWN_SEC", "30")
	s = Load()
	ctx := context.Background()
	// a fresh sender: weather/currency allowed several times a minute, web_search capped per day and by cooldown
	gate := toolAllow(ctx, s, "sender-a")
	for i := 0; i < 3; i++ {
		if !gate("weather") {
			t.Fatalf("weather blocked on call %d", i)
		}
	}
	if !gate("web_search") {
		t.Fatal("first web_search blocked")
	}
	if gate("web_search") {
		t.Fatal("second web_search within the cooldown was allowed")
	}
	// another sender hits the per-day cap (2 total)
	if gate2 := toolAllow(ctx, s, "sender-b"); gate2("web_search") {
		t.Fatal("web_search past the daily cap was allowed")
	}
}
