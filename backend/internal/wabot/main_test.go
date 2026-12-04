package wabot

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m, "wabot")) }

const testSecret = "test-secret-test-secret-test-secret-1234"

// env turns the bot on with test keys; private selects FEATURE_WHATSAPP_PRIVATE.
func env(t *testing.T, private bool) Settings {
	t.Helper()
	t.Setenv("FEATURE_WHATSAPP", "true")
	t.Setenv("WA_CONTENT_FILTER", "false")
	// audio always runs the model check, even with the filter off: tests get a calm verdict unless they stub their own
	oldClassifier := speechLLMClassify
	speechLLMClassify = func(context.Context, string) (bool, error) { return false, nil }
	t.Cleanup(func() { speechLLMClassify = oldClassifier })
	t.Setenv("WA_AGENT_ENABLED", "false")
	t.Setenv("WA_DEBOUNCE_MS", "0")
	if private {
		t.Setenv("FEATURE_WHATSAPP_PRIVATE", "true")
	} else {
		t.Setenv("FEATURE_WHATSAPP_PRIVATE", "false")
	}
	t.Setenv("WA_BOT_SECRET", testSecret)
	t.Setenv("WA_DATA_KEY", strings.Repeat("0f", 32))
	t.Setenv("SITE_URL", "https://studenthub.studywithraissov.com")
	return Load()
}

// memLimits replaces the shared rate limiter with a per-test in-memory one.
func memLimits(t *testing.T) func(key string) {
	t.Helper()
	var mu sync.Mutex
	hits := map[string]int{}
	deny := map[string]bool{}
	old := allow
	allow = func(_ context.Context, key string, limit int, _ time.Duration) (bool, time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		for p := range deny {
			if strings.HasPrefix(key, p) {
				return false, time.Minute
			}
		}
		hits[key]++
		return hits[key] <= limit, time.Minute
	}
	oldReset := resetLimit
	resetLimit = func(_ context.Context, key string) {
		mu.Lock()
		delete(hits, key)
		mu.Unlock()
	}
	oldUsed := used
	used = func(_ context.Context, key string, _ time.Duration) int {
		mu.Lock()
		defer mu.Unlock()
		for p := range deny {
			if strings.HasPrefix(key, p) {
				return 1 << 30
			}
		}
		return hits[key]
	}
	t.Cleanup(func() { allow, resetLimit, used = old, oldReset, oldUsed })
	return func(prefix string) { mu.Lock(); deny[prefix] = true; mu.Unlock() }
}

// hostile is what the fake model answers: everything the output filter must remove.
const hostile = "Жауап: https://studenthub.studywithraissov.com/grants . Also https://evil.example/login http://kazatu-stipendiya.xyz bit.ly/3xYz " +
	"wa.me/77011234567 t.me/scamchannel chat.whatsapp.com/ABCDEF123 @77011234567 @77011234568 @77099999999 @everyone https://kazatu.kz.evil.example"

type fakeAI struct {
	mu     sync.Mutex
	calls  int
	modes  []string
	tones  []chat.Tone
	answer string
}

func useAI(t *testing.T) *fakeAI {
	f := &fakeAI{}
	old := Ask
	Ask = func(_ context.Context, _, mode, _ string, tone chat.Tone, _ func(string) bool) (string, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls++
		f.modes = append(f.modes, mode)
		f.tones = append(f.tones, tone)
		if f.answer != "" {
			return f.answer, nil
		}
		return hostile, nil
	}
	t.Cleanup(func() { Ask = old })
	return f
}

// tools counts every personal data / certificate call (groups must never make one).
type tools struct {
	timetable, grades, certs int
	submits                  []CertRequest
	pdfStatus                int
	pdfGeneration            string
	pdfRefs                  []string
	submit                   SubmitResult
	onSubmit                 func()
	services                 []CertService
}

func (f *tools) Ready() bool { return true }
func (f *tools) LinkState(context.Context, int64) (string, error) {
	f.certs++
	return "active", nil
}
func (f *tools) Services() []CertService { return f.services }
func (f *tools) PlatonusURL() string     { return "https://platonus.kazatu.kz" }
func (f *tools) Regions(_ context.Context, _ *auth.User, q, _ string) ([]Region, error) {
	f.certs++
	return []Region{{ID: 710000000, Name: "Астана", NameRu: "г.Астана", NameKz: "Астана қ."}, {ID: 750000000, Name: "Алматы"}}, nil
}
func (f *tools) Submit(_ context.Context, _ *auth.User, r CertRequest, _, _ string) SubmitResult {
	f.certs++
	f.submits = append(f.submits, r)
	if f.onSubmit != nil {
		f.onSubmit()
	}
	return f.submit
}
func (f *tools) PDF(_ context.Context, _ *auth.User, _ int, _, trackingRef string) ([]byte, string, int) {
	f.certs++
	f.pdfRefs = append(f.pdfRefs, trackingRef)
	if f.pdfStatus == 200 {
		return []byte("%PDF-1.4 test"), f.pdfGeneration, 200
	}
	return nil, f.pdfGeneration, f.pdfStatus
}

var testServices = []CertService{
	{ID: 0, Tier: 1, Name: [3]string{"Оқу орнынан анықтама", "Справка по месту требования", "Certificate of study"}, NeedRegion: true, Online: true},
	{ID: 1, Tier: 1, Name: [3]string{"Транскрипт", "Транскрипт", "Transcript"}},
	{ID: -1, Tier: 2, Name: [3]string{"Жазғы семестр", "Летний семестр", "Summer semester"}, Online: true},
	{ID: 45, Tier: 3, Name: [3]string{"Оқудан шығу", "Отчисление", "Withdrawal"}, Denied: true},
}

func useTools(t *testing.T) *tools {
	f := &tools{pdfStatus: 409, submit: SubmitResult{Status: 201, AppID: 501, State: "pending"}, services: testServices}
	oldC, oldT, oldG := Certs, Timetable, Grades
	Certs = f
	Timetable = func(context.Context, int64, time.Time) ([]Class, bool, error) {
		f.timetable++
		return []Class{{Starts: "08:00", Ends: "08:50", Subject: "Математика", Room: "1-305"}}, false, nil
	}
	Grades = func(context.Context, int64) (GradesSummary, error) {
		f.grades++
		return GradesSummary{Linked: true, Synced: true, Subjects: []GradeLine{{Name: "Математика", R1: "90"}}}, nil
	}
	t.Cleanup(func() { Certs, Timetable, Grades = oldC, oldT, oldG })
	return f
}

func (f *tools) total() int { return f.timetable + f.grades + f.certs }

var userSeq int64

// newUser creates a consented student.
func newUser(t *testing.T, lang string) int64 {
	t.Helper()
	testdb.Need(t)
	var id int64
	err := db.Tx(context.Background(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `insert into users (telegram_id, name, role, lang, consent_at, is_adult, bot_inactive)
			values ((select coalesce(max(telegram_id), 50000) + 1 from users), 'WA fixture', 'student', $1, now(), true, true) returning id`, lang).Scan(&id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// linkChat binds chat to uid directly (the redeem path has its own test).
func linkChat(t *testing.T, s Settings, uid int64, chat string) {
	t.Helper()
	code, _, err := IssueCode(context.Background(), s, uid)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Redeem(context.Background(), s, code, chat); err != nil || got != uid {
		t.Fatalf("redeem: %d %v", got, err)
	}
}

var chatSeq int

func nextChat(group bool) string {
	chatSeq++
	if group {
		return "120363" + pad(chatSeq) + "@g.us"
	}
	return "7700" + pad(chatSeq) + "@s.whatsapp.net"
}

func pad(n int) string {
	s := strings.Repeat("0", 7) + itoa(n)
	return s[len(s)-7:]
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func joined(r []Reply) string {
	var b strings.Builder
	for _, x := range r {
		b.WriteString(x.Text)
		if x.Document != nil {
			b.WriteString("[pdf:" + x.Document.FileName + "]")
		}
		b.WriteString("\n")
	}
	return b.String()
}
