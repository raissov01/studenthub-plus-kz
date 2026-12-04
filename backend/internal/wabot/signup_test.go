package wabot

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func signupEnv(t *testing.T) Settings {
	t.Helper()
	_ = env(t, true)
	t.Setenv("FEATURE_WA_SIGNUP", "true")
	t.Setenv("SESSION_SECRET", strings.Repeat("s", 40))
	t.Setenv("RATE_WRITE_PER_MIN", "10000")
	memLimits(t)
	testdb.Need(t)
	return Load()
}

func say(t *testing.T, s Settings, chat, msg string) string {
	t.Helper()
	return joined(Handle(context.Background(), s, Incoming{Chat: chat, Sender: chat, Text: msg}))
}

func count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func registered(t *testing.T, s Settings, chat string) int64 {
	t.Helper()
	uid, err := LinkedUser(context.Background(), s, chat)
	if err != nil {
		t.Fatal(err)
	}
	return uid
}

// signUp walks the whole dialog and returns the new account id.
func signUp(t *testing.T, s Settings, chat, name string) int64 {
	t.Helper()
	if out := say(t, s, chat, "тіркелу"); !strings.Contains(out, "аккаунтыңыз бар ма") {
		t.Fatalf("offer: %q", out)
	}
	if out := say(t, s, chat, "2"); !strings.Contains(out, "Атыңызды") {
		t.Fatalf("name prompt: %q", out)
	}
	if out := say(t, s, chat, name); !strings.Contains(out, "Тобыңызды") {
		t.Fatalf("group prompt: %q", out)
	}
	if out := say(t, s, chat, "өткізу"); !strings.Contains(out, "Келісесіз бе") {
		t.Fatalf("consent prompt: %q", out)
	}
	if out := say(t, s, chat, "иә"); !strings.Contains(out, "аккаунтыңыз ашылды") {
		t.Fatalf("done: %q", out)
	}
	uid := registered(t, s, chat)
	if uid == 0 {
		t.Fatal("no account bound")
	}
	return uid
}

func TestSignupDialogOpensAndBindsAccount(t *testing.T) {
	s := signupEnv(t)
	chat := nextChat(false)
	uid := signUp(t, s, chat, "Айгерім Нұрланқызы")
	var name string
	var consent, wa *time.Time
	var tg *int64
	var email *string
	if err := db.QueryRow(context.Background(), `select name, consent_at, wa_signup_at, telegram_id, email from users where id=$1`, uid).Scan(&name, &consent, &wa, &tg, &email); err != nil {
		t.Fatal(err)
	}
	if name != "Айгерім Нұрланқызы" || consent == nil || wa == nil || tg != nil || email != nil {
		t.Fatalf("account: %q %v %v %v %v", name, consent, wa, tg, email)
	}
	if got, err := chatOf(context.Background(), s, uid); err != nil || got != chat {
		t.Fatalf("bound chat %q %v", got, err)
	}
	if n := count(t, `select count(*) from wa_signups where chat_hash=$1`, s.Hash("chat", chat)); n != 0 {
		t.Fatal("the dialog is not cleaned up")
	}
	if n := count(t, `select count(*) from audit_log where action='wa_signup' and target_id=$1`, uid); n != 1 {
		t.Fatal("no audit row")
	}
	// the new account has the private menu now; a second sign-up is not offered
	if out := say(t, s, chat, "мәзір"); !strings.Contains(out, "SIVA мәзірі") {
		t.Fatalf("menu: %q", out)
	}
}

func TestSignupExistingAccountGoesToLinkCode(t *testing.T) {
	s := signupEnv(t)
	chat := nextChat(false)
	before := count(t, `select count(*) from users`)
	if out := say(t, s, chat, "менің бағаларым"); !strings.Contains(out, "аккаунтыңыз бар ма") {
		t.Fatalf("a personal request offers sign-up: %q", out)
	}
	out := say(t, s, chat, "1")
	if !strings.Contains(out, "WhatsApp қосу") || strings.Contains(out, "Атыңызды") {
		t.Fatalf("existing-account answer: %q", out)
	}
	if count(t, `select count(*) from users`) != before || registered(t, s, chat) != 0 {
		t.Fatal("an account appeared for a student who already has one")
	}
	if n := count(t, `select count(*) from wa_signups where chat_hash=$1`, s.Hash("chat", chat)); n != 0 {
		t.Fatal("dialog left open")
	}
	// the old flow still works from there
	uid := newUser(t, "kk")
	code, _, _ := IssueCode(context.Background(), s, uid)
	if out := say(t, s, chat, code); !strings.Contains(out, "байланды") {
		t.Fatalf("link code: %q", out)
	}
}

func TestSignupNeverInGroups(t *testing.T) {
	s := signupEnv(t)
	ctx := context.Background()
	useAI(t)
	g, a := nextChat(true), nextChat(false)
	users := count(t, `select count(*) from users`)
	for _, msg := range []string{"Сива, тіркелу", "Сива, зарегистрируй меня", "Сива, sign up", "иә", "2"} {
		_ = Handle(ctx, s, Incoming{Chat: g, Sender: a, Group: true, Text: msg})
	}
	// even a direct call is refused
	if r, ok := handleSignup(ctx, s, Incoming{Chat: g, Sender: a, Group: true}, "x", "тіркелу", "kk", true); ok || r != nil {
		t.Fatal("the group guard did not stop handleSignup")
	}
	if count(t, `select count(*) from users`) != users || count(t, `select count(*) from wa_signups`) != 0 || count(t, `select count(*) from wa_links where chat_hash=$1`, s.Hash("chat", g)) != 0 {
		t.Fatal("a group started the sign-up flow")
	}
}

func TestSignupOffByFlag(t *testing.T) {
	s := signupEnv(t)
	t.Setenv("FEATURE_WA_SIGNUP", "false")
	s = Load()
	useAI(t)
	chat := nextChat(false)
	users := count(t, `select count(*) from users`)
	if out := say(t, s, chat, "тіркелу"); strings.Contains(out, "аккаунтыңыз бар ма") {
		t.Fatalf("flag off but offered: %q", out)
	}
	_ = say(t, s, chat, "менің бағаларым")
	if count(t, `select count(*) from users`) != users || count(t, `select count(*) from wa_signups`) != 0 {
		t.Fatal("the flag is off but state was written")
	}
	mux := http.NewServeMux()
	Routes(mux)
	for _, p := range []string{"/api/auth/whatsapp/request", "/api/auth/whatsapp/verify", "/api/auth/whatsapp/link"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, p, strings.NewReader(`{}`))
		r.Header.Set("Origin", "http://localhost")
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s with the flag off: %d", p, w.Code)
		}
	}
}

func TestSignupPasswordInChatIsNeverStored(t *testing.T) {
	s := signupEnv(t)
	chat := nextChat(false)
	secret := "Hunter2Platonus"
	say(t, s, chat, "тіркелу")
	say(t, s, chat, "2")
	out := say(t, s, chat, "менің Platonus құпиясөзім "+secret)
	if !strings.Contains(out, "ешқашан") || strings.Contains(out, secret) {
		t.Fatalf("password reply: %q", out)
	}
	// the dialog did not take it as the name, and nothing stored it
	d, _ := loadSignup(context.Background(), s, chat)
	if d == nil || d.Step != "name" || d.Name != "" {
		t.Fatalf("dialog moved on: %+v", d)
	}
	// a bare secret at the name step is refused too (digits, not a name)
	if out := say(t, s, chat, secret+"123!"); strings.Contains(out, "Тобыңызды") {
		t.Fatalf("a password was taken as a name: %q", out)
	}
	if d, _ := loadSignup(context.Background(), s, chat); d == nil || d.Name != "" {
		t.Fatalf("name stored: %+v", d)
	}
	for _, q := range []string{`select count(*) from wa_signups where name ilike '%'||$1||'%' or study_group ilike '%'||$1||'%'`,
		`select count(*) from wa_sessions where state::text ilike '%'||$1||'%'`, `select count(*) from wa_outbox where body ilike '%'||$1||'%'`,
		`select count(*) from users where name ilike '%'||$1||'%'`} {
		if count(t, q, secret) != 0 {
			t.Fatalf("the password reached the database: %s", q)
		}
	}
	for _, m := range privateConversations.load(s.HashHex("chat", chat)) {
		if strings.Contains(fmt.Sprint(m.Content), secret) {
			t.Fatal("the password reached the conversation memory")
		}
	}
}

func TestSignupBadNamesAndCancel(t *testing.T) {
	s := signupEnv(t)
	chat := nextChat(false)
	before := count(t, `select count(*) from users`)
	say(t, s, chat, "регистрация")
	say(t, s, chat, "нет")
	for _, bad := range []string{"12345", "http://evil.example", "@admin", "a"} {
		if out := say(t, s, chat, bad); strings.Contains(out, "Тобыңызды") && !strings.Contains(out, "Напишите") {
			// the Kazakh prompt is not used for Russian dialogs: any step change is a failure
			t.Fatalf("%q accepted as a name: %q", bad, out)
		}
		if d, _ := loadSignup(context.Background(), s, chat); d != nil && d.Step != "name" {
			t.Fatalf("%q moved the dialog to %s", bad, d.Step)
		}
	}
	// three bad answers stopped it
	if d, _ := loadSignup(context.Background(), s, chat); d != nil {
		t.Fatalf("still open after repeated bad names: %+v", d)
	}
	chat2 := nextChat(false)
	say(t, s, chat2, "тіркелу")
	say(t, s, chat2, "2")
	say(t, s, chat2, "Данияр")
	if out := say(t, s, chat2, "болдырмау"); !strings.Contains(out, "тоқтатылды") {
		t.Fatalf("cancel: %q", out)
	}
	if count(t, `select count(*) from users`) != before {
		t.Fatal("a cancelled dialog opened an account")
	}
	// declining the consent opens nothing
	chat3 := nextChat(false)
	say(t, s, chat3, "тіркелу")
	say(t, s, chat3, "2")
	say(t, s, chat3, "Данияр")
	say(t, s, chat3, "06-057-25-02")
	if out := say(t, s, chat3, "жоқ"); !strings.Contains(out, "аккаунт ашылмады") || registered(t, s, chat3) != 0 {
		t.Fatalf("declined consent: %q", out)
	}
}

func TestSignupDialogExpires(t *testing.T) {
	s := signupEnv(t)
	chat := nextChat(false)
	say(t, s, chat, "тіркелу")
	say(t, s, chat, "2")
	old := Now
	t.Cleanup(func() { Now = old })
	Now = func() time.Time { return old().Add(SignupTTL + time.Minute) }
	useAI(t)
	if out := say(t, s, chat, "Данияр"); strings.Contains(out, "Тобыңызды") {
		t.Fatalf("an expired dialog went on: %q", out)
	}
}

func TestSignupRaceCreatesOneAccount(t *testing.T) {
	s := signupEnv(t)
	chat := nextChat(false)
	users := count(t, `select count(*) from users`)
	var wins, taken int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := CreateSignupAccount(context.Background(), s, chat, &signupDialog{Name: "Гүлнар", Lang: "kk"})
			switch {
			case err == nil:
				atomic.AddInt32(&wins, 1)
			case err == errSignupTaken:
				atomic.AddInt32(&taken, 1)
			default:
				t.Errorf("unexpected: %v", err)
			}
		}()
	}
	wg.Wait()
	if wins != 1 || taken != 7 {
		t.Fatalf("wins %d taken %d", wins, taken)
	}
	if count(t, `select count(*) from users`) != users+1 {
		t.Fatal("orphan accounts left by the losers")
	}
	// one number, one account: a second chat id for the same account is not created either
	if n := count(t, `select count(*) from wa_links where chat_hash=$1`, s.Hash("chat", chat)); n != 1 {
		t.Fatalf("links %d", n)
	}
}

func TestSignupLIDChatIsSentToTheSite(t *testing.T) {
	s := signupEnv(t)
	useAI(t)
	users := count(t, `select count(*) from users`)
	out := say(t, s, "1234567890123@lid", "тіркелу")
	if !strings.Contains(out, "нөміріңізді анықтай алмадым") || count(t, `select count(*) from users`) != users {
		t.Fatalf("lid: %q", out)
	}
}

func TestSoleWhatsAppAccountCannotUnlink(t *testing.T) {
	s := signupEnv(t)
	chat := nextChat(false)
	uid := signUp(t, s, chat, "Асем")
	if out := say(t, s, chat, "тоқтат"); !strings.Contains(out, "жалғыз жолы") || registered(t, s, chat) != uid {
		t.Fatalf("unlinked the only login: %q", out)
	}
	// the site's DELETE is refused too
	mux := http.NewServeMux()
	Routes(mux)
	if sole, err := onlyLoginIsWhatsApp(context.Background(), uid); err != nil || !sole {
		t.Fatalf("sole=%v %v", sole, err)
	}
	// with another identity the student may unlink
	_ = db.Tx(context.Background(), func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `update users set email = 'asem'||id||'@example.test' where id = $1`, uid)
		return err
	})
	if out := say(t, s, chat, "тоқтат"); !strings.Contains(out, "ажыратылды") || registered(t, s, chat) != 0 {
		t.Fatalf("unlink with another identity: %q", out)
	}
}

// ---- Platonus link ----

func TestPlatonusLinkFromChat(t *testing.T) {
	s := signupEnv(t)
	useTools(t) // Platonus connect is on (Certs.Ready)
	chat := nextChat(false)
	uid := signUp(t, s, chat, "Мадина")
	out := say(t, s, chat, "Platonus қосу")
	i := strings.Index(out, "/wa-link#t=")
	if i < 0 {
		t.Fatalf("no link: %q", out)
	}
	tok := strings.Fields(out[i+len("/wa-link#t="):])[0]
	if len(tok) != 43 {
		t.Fatalf("token length %d (256 bits expected)", len(tok))
	}
	// only the hash is stored
	if count(t, `select count(*) from wa_web_links where token_hash = convert_to($1,'UTF8')`, tok) != 0 {
		t.Fatal("token stored in the clear")
	}
	if count(t, `select count(*) from wa_web_links where user_id=$1 and token_hash=$2 and used_at is null`, uid, s.Hash("weblink", tok)) != 1 {
		t.Fatal("hash row missing")
	}
	// rate limit: the 4th request within the window is refused
	for i := 0; i < 2; i++ {
		say(t, s, chat, "Platonus қосу")
	}
	if out := say(t, s, chat, "Platonus қосу"); strings.Contains(out, "/wa-link") {
		t.Fatalf("no rate limit: %q", out)
	}
	// the password is never asked for
	if strings.Contains(strings.ToLower(out), "жіберіңіз") && strings.Contains(strings.ToLower(out), "құпиясөз") && !strings.Contains(out, "жазбаңыз") {
		t.Fatalf("asks for a password: %q", out)
	}
}

// Audit 2026-12-04 M3: while the Platonus switches are off the bot hands out no connect link and does not suggest one.
func TestPlatonusLinkWhileSwitchedOff(t *testing.T) {
	s := signupEnv(t)
	old := Certs
	Certs = nil // live.WAReady() false: FEATURE_PLATONUS_LOGIN / IMPORT off
	t.Cleanup(func() { Certs = old })
	chat := nextChat(false)
	uid := signUp(t, s, chat, "Әлия")
	out := say(t, s, chat, "Platonus қосу")
	if strings.Contains(out, "/wa-link") || !strings.Contains(out, "уақытша қолжетімсіз") {
		t.Fatalf("connect link while off: %q", out)
	}
	if count(t, `select count(*) from wa_web_links where user_id=$1`, uid) != 0 {
		t.Fatal("a web link was issued while off")
	}
	if out := say(t, s, chat, "менің паролім қандай"); !strings.Contains(out, "ешқашан") || strings.Contains(out, "бір реттік сілтеме алу") {
		t.Fatalf("password answer suggests connecting: %q", out)
	}
}

func issueLink(t *testing.T, s Settings, uid int64, chat string) string {
	t.Helper()
	tok, _, err := IssueWebLink(context.Background(), s, uid, chat)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// confirmCode asks the bot to send the confirmation code of the link and reads it the way the transport would.
func confirmCode(t *testing.T, s Settings, tok string) (to, code string) {
	t.Helper()
	clearOutbox(t)
	if err := SendLinkCode(context.Background(), s, tok); err != nil {
		t.Fatalf("send code: %v", err)
	}
	return pendingCode(t, s)
}

func TestWebLinkNeedsTheChatCode(t *testing.T) {
	s := signupEnv(t)
	ctx := context.Background()
	chat := nextChat(false)
	uid := signUp(t, s, chat, "Ерлан")
	tok := issueLink(t, s, uid, chat)

	// peek spends nothing and says whose account it is
	info, err := PeekWebLink(ctx, s, tok)
	if err != nil || info.UserID != uid || info.Name != "Ерлан" || info.Tail != chat[len(chat)-len(privateSuffix)-2:len(chat)-len(privateSuffix)] {
		t.Fatalf("peek: %+v %v", info, err)
	}
	if _, err := PeekWebLink(ctx, s, strings.Repeat("A", 43)); err != errLinkInvalid {
		t.Fatalf("peek of an unknown token: %v", err)
	}
	// the token alone opens nothing, and a failed try before any code was asked does not burn it
	if _, err := ConsumeWebLink(ctx, s, tok, "12345678"); err != errLinkCodeWrong {
		t.Fatalf("token without a code: %v", err)
	}
	to, code := confirmCode(t, s, tok)
	if to != chat {
		t.Fatalf("the code went to %q, not to the bound chat", to)
	}
	if count(t, `select count(*) from wa_web_links where code_hash = convert_to($1,'UTF8')`, code) != 0 || count(t, `select count(*) from wa_outbox where body like '%'||$1||'%'`, code) != 0 {
		t.Fatal("the code is stored in the clear")
	}
	u, err := ConsumeWebLink(ctx, s, tok, code)
	if err != nil || u == nil || u.ID != uid {
		t.Fatalf("consume with the code: %v %v", u, err)
	}
	if _, err := ConsumeWebLink(ctx, s, tok, code); err != errLinkInvalid {
		t.Fatalf("reuse: %v", err)
	}
	if count(t, `select count(*) from wa_outbox where delivery_kind='link_code' and private_user_id=$1`, uid) != 0 {
		t.Fatal("the code delivery outlived the link")
	}
	if _, err := ConsumeWebLink(ctx, s, "short", "12345678"); err != errLinkInvalid {
		t.Fatalf("malformed: %v", err)
	}
}

func TestWebLinkWrongCodesBurnItAndResendIsLimited(t *testing.T) {
	s := signupEnv(t)
	ctx := context.Background()
	chat := nextChat(false)
	uid := signUp(t, s, chat, "Дана")
	tok := issueLink(t, s, uid, chat)
	_, code := confirmCode(t, s, tok)
	// a second send right away is refused, and does not replace the first code
	if err := SendLinkCode(ctx, s, tok); err != errLinkWait {
		t.Fatalf("resend: %v", err)
	}
	wrong := "11111111"
	if code == wrong {
		wrong = "22222222"
	}
	for i := 0; i < LinkCodeMaxAttempts; i++ {
		if _, err := ConsumeWebLink(ctx, s, tok, wrong); err != errLinkCodeWrong {
			t.Fatalf("wrong try %d: %v", i, err)
		}
	}
	if _, err := ConsumeWebLink(ctx, s, tok, code); err != errLinkInvalid {
		t.Fatalf("a burned link worked: %v", err)
	}
	// the limit of sends per link
	tok = issueLink(t, s, uid, chat)
	for i := 0; i < LinkMaxSends; i++ {
		resetSendsTime(t)
		if err := SendLinkCode(ctx, s, tok); err != nil {
			t.Fatalf("send %d: %v", i, err)
		}
	}
	resetSendsTime(t)
	if err := SendLinkCode(ctx, s, tok); err != errLinkWait {
		t.Fatalf("send over the limit: %v", err)
	}
}

func resetSendsTime(t *testing.T) {
	t.Helper()
	_ = db.Tx(context.Background(), func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `update wa_web_links set code_sent_at = now() - interval '1 hour'`)
		return err
	})
}

func TestWebLinkCodeExpiryAndOtherLinkCode(t *testing.T) {
	s := signupEnv(t)
	ctx := context.Background()
	chat := nextChat(false)
	uid := signUp(t, s, chat, "Мадина")
	tok := issueLink(t, s, uid, chat)
	_, code := confirmCode(t, s, tok)
	old := Now
	Now = func() time.Time { return old().Add(LinkCodeTTL + time.Second) }
	_, err := ConsumeWebLink(ctx, s, tok, code)
	Now = old
	if err != errLinkCodeWrong {
		t.Fatalf("expired code: %v", err)
	}
	// the code of one link does not open another (a victim's link with the attacker's code, and the reverse)
	other := nextChat(false)
	otherUID := signUp(t, s, other, "Дос")
	t1, t2 := issueLink(t, s, uid, chat), issueLink(t, s, otherUID, other)
	_, c2 := confirmCode(t, s, t2)
	if _, err := ConsumeWebLink(ctx, s, t1, c2); err != errLinkCodeWrong {
		t.Fatalf("a code of another link worked: %v", err)
	}
	if u, err := ConsumeWebLink(ctx, s, t2, c2); err != nil || u.ID != otherUID {
		t.Fatalf("own code: %v %v", u, err)
	}
}

func TestWebLinkExpiryBindingRoleAndRace(t *testing.T) {
	s := signupEnv(t)
	ctx := context.Background()
	chat := nextChat(false)
	uid := signUp(t, s, chat, "Ерлан")

	// expired
	tok := issueLink(t, s, uid, chat)
	_, code := confirmCode(t, s, tok)
	old := Now
	Now = func() time.Time { return old().Add(WebLinkTTL + time.Second) }
	_, err := ConsumeWebLink(ctx, s, tok, code)
	_, perr := PeekWebLink(ctx, s, tok)
	Now = old
	if err != errLinkInvalid || perr != errLinkInvalid {
		t.Fatalf("expired: %v %v", err, perr)
	}

	// the number was re-bound to another chat after the link was issued: useless
	tok = issueLink(t, s, uid, chat)
	_, code = confirmCode(t, s, tok)
	moved := nextChat(false)
	rc, _, _ := IssueCode(ctx, s, uid)
	if got, err := Redeem(ctx, s, rc, moved); err != nil || got != uid {
		t.Fatalf("rebind: %d %v", got, err)
	}
	if _, err := ConsumeWebLink(ctx, s, tok, code); err != errLinkInvalid {
		t.Fatalf("a link of the old number worked: %v", err)
	}
	chat = moved

	// staff roles are refused
	adminChat := nextChat(false)
	adminUID := signUp(t, s, adminChat, "Админ")
	tok = issueLink(t, s, adminUID, adminChat)
	_, code = confirmCode(t, s, tok)
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update users set role='admin' where id=$1`, adminUID)
		return err
	})
	if _, err := ConsumeWebLink(ctx, s, tok, code); err != errLinkInvalid {
		t.Fatalf("admin opened a session through WhatsApp: %v", err)
	}

	// race: eight parallel consumers with the right code, exactly one wins
	tok = issueLink(t, s, uid, chat)
	_, code = confirmCode(t, s, tok)
	var wins int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if u, err := ConsumeWebLink(ctx, s, tok, code); err == nil && u != nil {
				atomic.AddInt32(&wins, 1)
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("%d parallel consumers won", wins)
	}
}

func TestParallelIssueLeavesOneValidLink(t *testing.T) {
	s := signupEnv(t)
	ctx := context.Background()
	chat := nextChat(false)
	uid := signUp(t, s, chat, "Айдар")
	for round := 0; round < 5; round++ {
		toks := make([]string, 6)
		var wg sync.WaitGroup
		for i := range toks {
			wg.Add(1)
			go func() {
				defer wg.Done()
				toks[i], _, _ = IssueWebLink(ctx, s, uid, chat)
			}()
		}
		wg.Wait()
		valid := 0
		for _, tk := range toks {
			if tk != "" {
				if _, err := PeekWebLink(ctx, s, tk); err == nil {
					valid++
				}
			}
		}
		if valid != 1 || count(t, `select count(*) from wa_web_links where user_id=$1`, uid) != 1 {
			t.Fatalf("round %d: %d valid links", round, valid)
		}
	}
}

func TestSignupExpiryDoesNotSlideAndExpiredRowsAreRemoved(t *testing.T) {
	s := signupEnv(t)
	ctx := context.Background()
	chat := nextChat(false)
	say(t, s, chat, "тіркелу")
	var first time.Time
	_ = db.QueryRow(ctx, `select expires_at from wa_signups where chat_hash=$1`, s.Hash("chat", chat)).Scan(&first)
	say(t, s, chat, "2")
	say(t, s, chat, "Данияр")
	var later time.Time
	_ = db.QueryRow(ctx, `select expires_at from wa_signups where chat_hash=$1`, s.Hash("chat", chat)).Scan(&later)
	if first.IsZero() || !first.Equal(later) {
		t.Fatalf("the expiry moved: %v -> %v", first, later)
	}
	// somebody else looks after it expired: the name is gone from the table without a new save of this chat
	old := Now
	Now = func() time.Time { return old().Add(SignupTTL + time.Minute) }
	t.Cleanup(func() { Now = old })
	if d, _ := loadSignup(ctx, s, nextChat(false)); d != nil {
		t.Fatal("unexpected dialog")
	}
	if n := count(t, `select count(*) from wa_signups where chat_hash=$1`, s.Hash("chat", chat)); n != 0 {
		t.Fatal("an expired dialog (a name) stayed in the table")
	}
	// a restart after expiry gets a fresh dialog
	Now = old
	say(t, s, chat, "тіркелу")
	if d, _ := loadSignup(ctx, s, chat); d == nil || d.Step != "ask_exists" {
		t.Fatalf("restart: %+v", d)
	}
}

func post(mux http.Handler, path, body string, cookie ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("Origin", "http://localhost")
	r.Header.Set("Content-Type", "application/json")
	for _, c := range cookie {
		r.AddCookie(&http.Cookie{Name: "sh_session", Value: c})
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func sessionOf(w *httptest.ResponseRecorder) string {
	for _, c := range w.Result().Cookies() {
		if c.Name == "sh_session" && c.Value != "" {
			return c.Value
		}
	}
	return ""
}

func TestWebLinkHTTPFlow(t *testing.T) {
	s := signupEnv(t)
	chat := nextChat(false)
	uid := signUp(t, s, chat, "Айдос")
	mux := http.NewServeMux()
	Routes(mux)
	tok := issueLink(t, s, uid, chat)

	w := post(mux, "/api/auth/whatsapp/link/peek", `{"token":"`+tok+`"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"Айдос"`) || sessionOf(w) != "" {
		t.Fatalf("peek: %d %s", w.Code, w.Body)
	}
	// without a code the token opens nothing and no session is set
	w = post(mux, "/api/auth/whatsapp/link", `{"token":"`+tok+`","code":"12345678"}`)
	if w.Code != 400 || sessionOf(w) != "" {
		t.Fatalf("no code asked: %d %s", w.Code, w.Body)
	}
	clearOutbox(t)
	if w := post(mux, "/api/auth/whatsapp/link/code", `{"token":"`+tok+`"}`); w.Code != 200 {
		t.Fatalf("code: %d %s", w.Code, w.Body)
	}
	if w := post(mux, "/api/auth/whatsapp/link/code", `{"token":"`+tok+`"}`); w.Code != 429 {
		t.Fatalf("immediate resend: %d", w.Code)
	}
	_, code := pendingCode(t, s)
	w = post(mux, "/api/auth/whatsapp/link", `{"token":"`+tok+`","code":"`+code+`"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"redirect":"/grades?t=platonus"`) || sessionOf(w) == "" {
		t.Fatalf("link: %d %s", w.Code, w.Body)
	}
	if w := post(mux, "/api/auth/whatsapp/link", `{"token":"`+tok+`","code":"`+code+`"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "invalid_link") {
		t.Fatalf("reuse: %d %s", w.Code, w.Body)
	}
	if w := post(mux, "/api/auth/whatsapp/link/peek", `{"token":"`+strings.Repeat("A", 43)+`"}`); w.Code != 400 {
		t.Fatalf("unknown token: %d", w.Code)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/auth/whatsapp/link", strings.NewReader(`{"token":"x"}`))
	r.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	if rec.Code != 403 {
		t.Fatalf("origin: %d", rec.Code)
	}
}

func TestWebLinkDoesNotReplaceAnotherSessionSilently(t *testing.T) {
	s := signupEnv(t)
	victimChat, attackerChat := nextChat(false), nextChat(false)
	victim := signUp(t, s, victimChat, "Жәбірленуші")
	attacker := signUp(t, s, attackerChat, "Шабуылдаушы")
	_ = victim
	mux := http.NewServeMux()
	Routes(mux)
	// the victim is signed in (WhatsApp code), then opens the attacker's link
	clearOutbox(t)
	_ = RequestLoginCode(context.Background(), s, strings.TrimSuffix(victimChat, privateSuffix))
	_, lc := pendingCode(t, s)
	w := post(mux, "/api/auth/whatsapp/verify", `{"phone":"`+strings.TrimSuffix(victimChat, privateSuffix)+`","code":"`+lc+`"}`)
	cookie := sessionOf(w)
	if cookie == "" {
		t.Fatalf("victim sign-in: %d %s", w.Code, w.Body)
	}
	tok := issueLink(t, s, attacker, attackerChat)
	_, code := confirmCode(t, s, tok)
	w = post(mux, "/api/auth/whatsapp/link", `{"token":"`+tok+`","code":"`+code+`"}`, cookie)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "session_conflict") || sessionOf(w) != "" {
		t.Fatalf("a foreign session was replaced silently: %d %s", w.Code, w.Body)
	}
	// nothing was spent: with an explicit confirmation it goes through
	w = post(mux, "/api/auth/whatsapp/link", `{"token":"`+tok+`","code":"`+code+`","replace":true}`, cookie)
	if w.Code != 200 || sessionOf(w) == "" {
		t.Fatalf("explicit replace: %d %s", w.Code, w.Body)
	}
}

// ---- sign-in by WhatsApp ----

func TestNormalizePhone(t *testing.T) {
	for in, want := range map[string]string{"+7 701 123 45 67": "77011234567", "8 (701) 123-45-67": "77011234567", "7011234567": "77011234567", "77011234567": "77011234567"} {
		if got, ok := NormalizePhone(in); !ok || got != want {
			t.Errorf("%q -> %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{"", "123", "abc", "+7 701 123 45 6a", "0000000000", strings.Repeat("7", 16), "7701123456; drop table"} {
		if _, ok := NormalizePhone(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

// pendingCode reads the code the outbox would deliver (the way the transport gets it).
func pendingCode(t *testing.T, s Settings) (chat, code string) {
	t.Helper()
	for _, m := range deliverable(context.Background(), s) {
		if i := strings.Index(m.Text, "*"); i >= 0 {
			rest := m.Text[i+1:]
			if j := strings.Index(rest, "*"); j == LoginCodeLen {
				return m.Chat, rest[:LoginCodeLen]
			}
		}
	}
	t.Fatal("no login code in the outbox")
	return
}

func clearOutbox(t *testing.T) {
	t.Helper()
	_ = db.Tx(context.Background(), func(tx pgx.Tx) error { _, err := tx.Exec(context.Background(), `delete from wa_outbox`); return err })
}

func TestLoginCodeFlow(t *testing.T) {
	s := signupEnv(t)
	ctx := context.Background()
	clearOutbox(t)
	chat := nextChat(false)
	uid := signUp(t, s, chat, "Томирис")
	digits := strings.TrimSuffix(chat, privateSuffix)

	if err := RequestLoginCode(ctx, s, digits); err != nil {
		t.Fatal(err)
	}
	to, code := pendingCode(t, s)
	if to != chat || len(code) != LoginCodeLen {
		t.Fatalf("delivered to %q code %q", to, code)
	}
	// stored as a hash, never the code or its text
	if count(t, `select count(*) from wa_login_codes where code_hash = convert_to($1,'UTF8')`, code) != 0 ||
		count(t, `select count(*) from wa_outbox where body like '%'||$1||'%'`, code) != 0 {
		t.Fatal("the code is stored in the clear")
	}
	if _, err := VerifyLoginCode(ctx, s, digits, "00000000"); err != errCodeWrong && code != "00000000" {
		t.Fatalf("wrong code: %v", err)
	}
	u, err := VerifyLoginCode(ctx, s, digits, code)
	if err != nil || u == nil || u.ID != uid {
		t.Fatalf("verify: %v %v", u, err)
	}
	if _, err := VerifyLoginCode(ctx, s, digits, code); err != errCodeWrong {
		t.Fatalf("a used code worked again: %v", err)
	}
	if count(t, `select count(*) from wa_outbox where delivery_kind='login_code' and private_user_id=$1`, uid) != 0 {
		t.Fatal("the delivery stayed in the outbox after sign-in")
	}
}

func TestLoginCodeExpiryAndBurn(t *testing.T) {
	s := signupEnv(t)
	ctx := context.Background()
	clearOutbox(t)
	chat := nextChat(false)
	signUp(t, s, chat, "Әлия")
	digits := strings.TrimSuffix(chat, privateSuffix)

	_ = RequestLoginCode(ctx, s, digits)
	_, code := pendingCode(t, s)
	old := Now
	Now = func() time.Time { return old().Add(LoginCodeTTL + time.Second) }
	_, err := VerifyLoginCode(ctx, s, digits, code)
	Now = old
	if err != errCodeWrong {
		t.Fatalf("expired: %v", err)
	}

	// five wrong tries burn the code: the right one no longer works
	clearOutbox(t)
	_ = db.Tx(ctx, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, `delete from wa_login_codes`); return err })
	_ = RequestLoginCode(ctx, s, digits)
	_, code = pendingCode(t, s)
	wrong := "11111111"
	if code == wrong {
		wrong = "22222222"
	}
	for i := 0; i < LoginMaxAttempts; i++ {
		if _, err := VerifyLoginCode(ctx, s, digits, wrong); err != errCodeWrong {
			t.Fatalf("wrong try %d: %v", i, err)
		}
	}
	if _, err := VerifyLoginCode(ctx, s, digits, code); err != errCodeWrong {
		t.Fatalf("a burned code worked: %v", err)
	}
}

func TestLoginCodeRaceAndOtherNumber(t *testing.T) {
	s := signupEnv(t)
	ctx := context.Background()
	clearOutbox(t)
	chat, other := nextChat(false), nextChat(false)
	signUp(t, s, chat, "Бекзат")
	signUp(t, s, other, "Сымбат")
	digits, otherDigits := strings.TrimSuffix(chat, privateSuffix), strings.TrimSuffix(other, privateSuffix)
	_ = RequestLoginCode(ctx, s, digits)
	_, code := pendingCode(t, s)
	// the code is of this number only
	if _, err := VerifyLoginCode(ctx, s, otherDigits, code); err != errCodeWrong {
		t.Fatalf("a code of another number worked: %v", err)
	}
	var wins int32
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if u, err := VerifyLoginCode(ctx, s, digits, code); err == nil && u != nil {
				atomic.AddInt32(&wins, 1)
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("%d parallel verifications won", wins)
	}
}

func TestLoginThrottles(t *testing.T) {
	s := signupEnv(t)
	ctx := context.Background()
	clearOutbox(t)
	chat := nextChat(false)
	signUp(t, s, chat, "Жандос")
	digits := strings.TrimSuffix(chat, privateSuffix)
	// requests: 3 per hour per number, for a registered and an unregistered number alike
	ghost := "77999" + pad(chatSeq)[:6]
	for _, d := range []string{digits, ghost} {
		for i := 0; i < 3; i++ {
			if err := RequestLoginCode(ctx, s, d); err != nil {
				t.Fatalf("%s request %d: %v", d, i, err)
			}
		}
		if err := RequestLoginCode(ctx, s, d); err != errThrottled {
			t.Fatalf("%s: 4th request not throttled: %v", d, err)
		}
	}
	// verification: 8 per window, a correct code does not help once throttled
	for i := 0; i < 8; i++ {
		_, _ = VerifyLoginCode(ctx, s, digits, "12345678")
	}
	if _, err := VerifyLoginCode(ctx, s, digits, "12345678"); err != errThrottled {
		t.Fatalf("verify not throttled: %v", err)
	}
	if _, err := VerifyLoginCode(ctx, s, ghost, "12345678"); err != errCodeWrong {
		t.Fatalf("an untried unregistered number: %v", err)
	}
}

func TestLoginHTTPNoEnumeration(t *testing.T) {
	s := signupEnv(t)
	clearOutbox(t)
	chat := nextChat(false)
	signUp(t, s, chat, "Нұрсұлтан")
	digits := strings.TrimSuffix(chat, privateSuffix)
	ghost := "77888" + pad(chatSeq + 1)[:6]
	mux := http.NewServeMux()
	Routes(mux)

	known := post(mux, "/api/auth/whatsapp/request", `{"phone":"+`+digits+`"}`)
	unknown := post(mux, "/api/auth/whatsapp/request", `{"phone":"+`+ghost+`"}`)
	if known.Code != 200 || known.Code != unknown.Code || known.Body.String() != unknown.Body.String() {
		t.Fatalf("request differs: %d %s / %d %s", known.Code, known.Body, unknown.Code, unknown.Body)
	}
	if post(mux, "/api/auth/whatsapp/request", `{"phone":"abc"}`).Code != 400 {
		t.Fatal("a malformed number was accepted")
	}
	// the code reaches the registered number only
	to, code := pendingCode(t, s)
	if len(code) != LoginCodeLen || to != chat {
		t.Fatal("no code for the registered number")
	}
	// verify: the same error for a wrong code on a registered number and for a number nobody has
	a := post(mux, "/api/auth/whatsapp/verify", `{"phone":"`+digits+`","code":"999999"}`)
	b := post(mux, "/api/auth/whatsapp/verify", `{"phone":"`+ghost+`","code":"999999"}`)
	if a.Code != 400 || a.Code != b.Code || a.Body.String() != b.Body.String() {
		t.Fatalf("verify differs: %d %s / %d %s", a.Code, a.Body, b.Code, b.Body)
	}
	// success: cookie + user
	w := post(mux, "/api/auth/whatsapp/verify", `{"phone":"`+digits+`","code":"`+code+`"}`)
	var out struct {
		User         struct{ ID int64 } `json:"user"`
		NeedsConsent bool               `json:"needsConsent"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	hasCookie := false
	for _, c := range w.Result().Cookies() {
		hasCookie = hasCookie || (c.Name == "sh_session" && c.Value != "")
	}
	if w.Code != 200 || out.User.ID == 0 || out.NeedsConsent || !hasCookie {
		t.Fatalf("sign-in: %d %s", w.Code, w.Body)
	}
}

func TestLoginStaffRoleCannotUseWhatsApp(t *testing.T) {
	s := signupEnv(t)
	ctx := context.Background()
	clearOutbox(t)
	chat := nextChat(false)
	uid := signUp(t, s, chat, "Модератор")
	digits := strings.TrimSuffix(chat, privateSuffix)
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update users set role='admin' where id=$1`, uid)
		return err
	})
	_ = RequestLoginCode(ctx, s, digits)
	if got := deliverable(ctx, s); len(got) != 0 {
		t.Fatalf("a code was sent to an admin's number: %+v", got)
	}
}

func TestLoginCodeNotDeliveredAfterUnlink(t *testing.T) {
	s := signupEnv(t)
	ctx := context.Background()
	clearOutbox(t)
	chat := nextChat(false)
	uid := signUp(t, s, chat, "Ғалымжан")
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update users set email='g'||id||'@example.test' where id=$1`, uid)
		return err
	})
	_ = RequestLoginCode(ctx, s, strings.TrimSuffix(chat, privateSuffix))
	if err := Unlink(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if got := deliverable(ctx, s); len(got) != 0 {
		t.Fatalf("a code outlived the binding: %+v", got)
	}
	if count(t, `select count(*) from wa_login_codes where user_id=$1`, uid) != 0 {
		t.Fatal("code rows outlived the binding")
	}
}

// Unlink and the sending of a link's confirmation code used to take their locks in opposite orders (deadlock, 40P01).
func TestUnlinkParallelWithSendLinkCodeDoesNotDeadlock(t *testing.T) {
	s := signupEnv(t)
	ctx := context.Background()
	for round := 0; round < 20; round++ {
		chat := nextChat(false)
		uid := signUp(t, s, chat, "Бақыт")
		_ = db.Tx(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `update users set email='b'||id||'@example.test' where id=$1`, uid)
			return err
		})
		tok := issueLink(t, s, uid, chat)
		var wg sync.WaitGroup
		var sendErr, unlinkErr error
		wg.Add(2)
		go func() { defer wg.Done(); sendErr = SendLinkCode(ctx, s, tok) }()
		go func() { defer wg.Done(); unlinkErr = Unlink(ctx, uid) }()
		wg.Wait()
		if unlinkErr != nil {
			t.Fatalf("round %d: unlink: %v", round, unlinkErr)
		}
		if sendErr != nil && sendErr != errLinkInvalid {
			t.Fatalf("round %d: send: %v", round, sendErr)
		}
		if registered(t, s, chat) != 0 || count(t, `select count(*) from wa_web_links where user_id=$1`, uid) != 0 {
			t.Fatalf("round %d: the binding or the link survived", round)
		}
	}
}

func TestLoginCodeIsEightDigits(t *testing.T) {
	for i := 0; i < 50; i++ {
		c, err := newLoginCode()
		if err != nil || len(c) != 8 || strings.Trim(c, "0123456789") != "" {
			t.Fatalf("code %q: %v", c, err)
		}
	}
	s := signupEnv(t)
	ctx := context.Background()
	clearOutbox(t)
	chat := nextChat(false)
	signUp(t, s, chat, "Айбек")
	digits := strings.TrimSuffix(chat, privateSuffix)
	if err := RequestLoginCode(ctx, s, digits); err != nil {
		t.Fatal(err)
	}
	_, code := pendingCode(t, s)
	if len(code) != 8 {
		t.Fatalf("the delivered code has %d digits", len(code))
	}
	// a six-digit guess cannot even reach the comparison as a valid code
	if _, err := VerifyLoginCode(ctx, s, digits, code[:6]); err != errCodeWrong {
		t.Fatalf("a short code: %v", err)
	}
	if _, err := VerifyLoginCode(ctx, s, digits, code); err != nil {
		t.Fatalf("the real code: %v", err)
	}
}

func TestLoginVerifyHasPerNumberDailyCapAndNoGlobalCounter(t *testing.T) {
	s := signupEnv(t)
	ctx := context.Background()
	seen := map[string]bool{}
	old := allow
	allow = func(c context.Context, key string, limit int, w time.Duration) (bool, time.Duration) {
		for _, p := range []string{"wa:login:ver:", "wa:login:verday:", "wa:login:verall", "wa:login:verwrong"} {
			if strings.HasPrefix(key, p) {
				seen[p] = true
			}
		}
		return old(c, key, limit, w)
	}
	t.Cleanup(func() { allow = old })
	for i := 0; i < 130; i++ {
		if _, err := VerifyLoginCode(ctx, s, "7766"+pad(1000+i), "12345678"); err == errThrottled {
			t.Fatalf("number %d was throttled by something global", i)
		}
	}
	if !seen["wa:login:ver:"] || !seen["wa:login:verday:"] {
		t.Errorf("the per-number limits were not consulted: %v", seen)
	}
	if seen["wa:login:verall"] || seen["wa:login:verwrong"] {
		t.Errorf("a global counter is back: %v", seen)
	}
}

// pendingCodeFor reads the login code the outbox would deliver to one number.
func pendingCodeFor(t *testing.T, s Settings, digits string) (string, string) {
	t.Helper()
	for _, m := range deliverable(context.Background(), s) {
		if m.Chat != loginChat(digits) {
			continue
		}
		if i := strings.Index(m.Text, "*"); i >= 0 {
			rest := m.Text[i+1:]
			if j := strings.Index(rest, "*"); j == LoginCodeLen {
				return m.Chat, rest[:LoginCodeLen]
			}
		}
	}
	t.Fatal("no login code for the number in the outbox")
	return "", ""
}

// Audit 2026-12-04 M6: anonymous code requests are capped per number a day, per IP an hour and a day, and the codes
// actually sent service-wide a day, so a list of student numbers cannot make the bot spam them.
func TestLoginRequestCaps(t *testing.T) {
	s := signupEnv(t)
	ctx := context.Background()
	clearOutbox(t)
	chat := nextChat(false)
	signUp(t, s, chat, "Дана")
	digits := strings.TrimSuffix(chat, privateSuffix)
	hourKey := "wa:login:req:" + s.HashHex("loginphone", loginChat(digits))
	// per number: 3 an hour, LoginRequestsPerNumberDay a day even when the hours pass
	allowed := 0
	for hour := 0; hour < 4; hour++ {
		for i := 0; i < 3; i++ {
			if RequestLoginCode(ctx, s, digits) == nil {
				allowed++
			}
		}
		resetLimit(ctx, hourKey)
	}
	if allowed != LoginRequestsPerNumberDay {
		t.Fatalf("requests allowed in a day: %d, want %d", allowed, LoginRequestsPerNumberDay)
	}

	// service-wide: once the day's codes are sent, a registered number gets none (and the answer is the same)
	t.Setenv("WA_LOGIN_CODES_PER_DAY", "1")
	resetLimit(ctx, "wa:login:sent:all")
	clearOutbox(t)
	a, b := nextChat(false), nextChat(false)
	signUp(t, s, a, "Ерасыл")
	signUp(t, s, b, "Мейір")
	ad, bd := strings.TrimSuffix(a, privateSuffix), strings.TrimSuffix(b, privateSuffix)
	if err := RequestLoginCode(ctx, s, ad); err != nil {
		t.Fatal(err)
	}
	if err := RequestLoginCode(ctx, s, bd); err != nil {
		t.Fatalf("a capped request must answer like any other: %v", err)
	}
	if _, code := pendingCodeFor(t, s, ad); code == "" {
		t.Fatal("the first code was not sent")
	}
	for _, m := range deliverable(ctx, s) {
		if m.Chat == loginChat(bd) {
			t.Fatal("a code was sent over the daily cap")
		}
	}

	// per IP: an hour and a day
	mux := http.NewServeMux()
	Routes(mux)
	req := func(ip string) int {
		r := httptest.NewRequest(http.MethodPost, "/api/auth/whatsapp/request", strings.NewReader(`{"phone":"+77777`+pad(chatSeq + 50)[:6]+`"}`))
		r.Header.Set("Origin", "http://localhost")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Real-Ip", ip)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code
	}
	for i := 0; i < loginRequestsPerIPHour; i++ {
		allow(ctx, "wa:login:ip:203.0.113.5", loginRequestsPerIPHour, time.Hour)
	}
	if c := req("203.0.113.5"); c != 429 {
		t.Fatalf("per-IP hour cap: %d", c)
	}
	for i := 0; i < loginRequestsPerIPDay; i++ {
		allow(ctx, "wa:login:ipday:203.0.113.6", loginRequestsPerIPDay, 24*time.Hour)
	}
	if c := req("203.0.113.6"); c != 429 {
		t.Fatalf("per-IP day cap: %d", c)
	}
	if c := req("203.0.113.7"); c != 200 {
		t.Fatalf("another IP: %d", c)
	}
}
