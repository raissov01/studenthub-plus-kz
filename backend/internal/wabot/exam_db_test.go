package wabot

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func examDate(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t
}

// seedExams writes a source with the given rows for one code (cleaned up after the test).
func seedExams(t *testing.T, code, lang string, rows ...examEntry) {
	t.Helper()
	testdb.Need(t)
	ctx := context.Background()
	var sid int64
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `insert into katu_exam_sources (kind, ref, sha256) values ('file', $1, 'x') returning id`, "test-"+code+"-"+t.Name()).Scan(&sid); err != nil {
			return err
		}
		for _, e := range rows {
			if _, err := tx.Exec(ctx, `insert into katu_exam_entries (source_id, code, base_code, acad_year, term, exam_date, subject, slot, room, teacher, format, lang, raw, show_raw)
				values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`, sid, code, strings.SplitN(code, " ", 2)[0], e.Year, e.Term, e.Date, e.Subject, e.Slot, e.Room, e.Teacher, e.Format, lang, e.Raw, e.ShowRaw); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Tx(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `delete from katu_exam_sources where id = $1`, sid)
			return err
		})
	})
}

func fixClock(t *testing.T, day string) {
	t.Helper()
	old := Now
	d, _ := time.ParseInLocation("2006-01-02 15:04", day+" 10:00", almaty)
	Now = func() time.Time { return d }
	t.Cleanup(func() { Now = old })
}

var winterExams = []examEntry{
	{Date: examDate("2026-12-14"), Subject: "C / C ++ бағдарламалау", Slot: "1,2", Room: "2408", Teacher: "Алтынов Ж.", Format: "Тест", Year: 2026, Term: 1},
	{Date: examDate("2026-12-17"), Subject: "Философия", Slot: "1,2", Room: "2501", Teacher: "Сапарова С.К.", Format: "Тест", Year: 2026, Term: 1},
	{Date: examDate("2026-12-21"), Subject: "Python тілінде программалау", Slot: "7,8", Room: "2408", Year: 2026, Term: 1},
}

func TestFormatGroupExams(t *testing.T) {
	es := make([]examEntry, len(winterExams))
	for i, e := range winterExams {
		e.Code = "06-057-25-11"
		es[i] = e
	}
	// during the session: the upcoming ones first, the past ones after
	got := strings.Join(formatGroupExams("kk", "06-057-25-11", es, examDate("2026-12-16")), "\n\n")
	want := "🎓 *06-057-25-11 · емтихан кестесі*\n(қысқы сессия 2026–2027)\n\n" +
		"🗓 *1-апта* (14.12 – 17.12)\n\n" +
		"📅 *17.12, бейсенбі*\n📚 Философия\n🕐 08:00–09:50 · 🏫 ауд. 2501\n👤 Сапарова С.К. · 📝 Тест\n\n" +
		"🗓 *2-апта* (21.12)\n\n" +
		"📅 *21.12, дүйсенбі*\n📚 Python тілінде программалау\n🕐 14:00–15:50 · 🏫 ауд. 2408\n\n" +
		"✅ Өтіп кеткен:\n14.12 — C / C ++ бағдарламалау"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	// Russian, before the session
	got = strings.Join(formatGroupExams("ru", "06-057-25-11", es, examDate("2026-12-04")), "\n\n")
	if !strings.HasPrefix(got, "🎓 *06-057-25-11 · расписание экзаменов*\n(зимняя сессия 2026–2027)\n\n🗓 *1-я неделя* (14.12 – 17.12)\n\n📅 *14.12, понедельник*\n📚 C / C ++ бағдарламалау\n🕐 08:00–09:50 · 🏫 ауд. 2408\n👤 Алтынов Ж. · 📝 Тест") || strings.Contains(got, "Уже прошли") {
		t.Fatalf("ru:\n%s", got)
	}
	// after the session: said so, the list kept short
	got = strings.Join(formatGroupExams("en", "06-057-25-11", es, examDate("2026-12-28")), "\n\n")
	if !strings.Contains(got, "The session is over: the last exam was on 21.12.2026.") || !strings.Contains(got, "\n14.12 — C / C ++ бағдарламалау\n17.12 — Философия\n21.12 — Python") {
		t.Fatalf("en:\n%s", got)
	}
	// nothing marks the data as unofficial or preliminary
	for _, w := range []string{"ресми емес", "алдын ала", "неофициал", "предварит", "unofficial", "preliminary"} {
		if strings.Contains(strings.ToLower(got+strings.Join(formatGroupExams("kk", "x", es, examDate("2026-12-01")), "\n\n")), w) {
			t.Fatalf("label %q in the reply", w)
		}
	}
}

func TestLoadGroupExamsLatestPeriodAndSuffix(t *testing.T) {
	ctx := context.Background()
	old := examEntry{Date: examDate("2026-05-25"), Subject: "Ескі емтихан", Year: 2025, Term: 2}
	seedExams(t, "06-057-25-12", "kk", append([]examEntry{old}, winterExams...)...)
	seedExams(t, "06-057-25-12 а", "ru", examEntry{Date: examDate("2026-12-15"), Subject: "Химия", Year: 2026, Term: 1})
	fixClock(t, "2026-12-10")
	es, err := loadGroupExams(ctx, "06-057-25-12")
	if err != nil || len(es) != 4 {
		t.Fatalf("%d %v", len(es), err)
	}
	for _, e := range es {
		if e.Subject == "Ескі емтихан" {
			t.Fatal("an older session was shown")
		}
	}
	if es, _ := loadGroupExams(ctx, "06-057-25-12 а"); len(es) != 1 || es[0].Subject != "Химия" {
		t.Fatalf("subgroup letter: %+v", es)
	}
	if es, _ := loadGroupExams(ctx, "06-057-25-12 ру"); len(es) != 1 || es[0].Lang != "ru" {
		t.Fatalf("language suffix: %+v", es)
	}
	if es, err := loadGroupExams(ctx, "06-057-25-99"); err != nil || len(es) != 0 {
		t.Fatalf("unknown group: %+v %v", es, err)
	}
	// two codes under one base code: one reply per code
	r, _, ok := examFromDB(ctx, "06-057-25-12", "kk")
	if !ok || len(r) != 2 || !strings.HasPrefix(r[0].Text, "🎓 *06-057-25-12 · ") || !strings.HasPrefix(r[1].Text, "🎓 *06-057-25-12 а · ") || !strings.Contains(r[1].Text, "Химия") {
		t.Fatalf("%+v", r)
	}
}

// the agent's exam tool for a code with imported entries: the reply comes from the database, no model answer and no
// web search; the code becomes the chat's known code
func TestV2ExamToolAnswersFromTheDatabase(t *testing.T) {
	s := v2env(t, true)
	useLiveMemory(t)
	ask := useExamAsk(t)
	fixClock(t, "2026-12-16")
	seedExams(t, "06-057-25-11", "kk", winterExams...)
	who := nextChat(false)
	m := useModel(t, callStep("exam_schedule", `{"request":"сессия кестесі","code":"06-057-25-11"}`))
	out := Handle(context.Background(), s, Incoming{ID: "exdb-1", Chat: who, Text: "06-057-25-11 сессия кестесі"})
	if m.calls() != 1 || len(out) != 1 || !strings.HasPrefix(out[0].Text, "🎓 *06-057-25-11 · емтихан кестесі*") || !strings.Contains(out[0].Text, "📅 *17.12, бейсенбі*\n📚 Философия\n🕐 08:00–09:50 · 🏫 ауд. 2501") {
		t.Fatalf("replies %+v calls %d", out, m.calls())
	}
	if got := ask.got(); len(got) != 0 {
		t.Fatalf("the web search ran for a group with entries: %v", got)
	}
	th, err := loadAgentThread(context.Background(), s, s.HashHex("chat", who))
	if err != nil || th.Exam.known(time.Now()) != "06-057-25-11" {
		t.Fatalf("known code after the database answer: %+v %v", th.Exam, err)
	}
	// a group without entries: the existing web-search fallback
	useModel(t, callStep("exam_schedule", `{"request":"сессия кестесі","code":"06-057-25-02"}`))
	out = Handle(context.Background(), s, Incoming{ID: "exdb-2", Chat: who, Text: "06-057-25-02 сессия кестесі"})
	if len(out) != 1 || !strings.Contains(out[0].Text, "Сессия кестесі: 06-057-25-02") {
		t.Fatalf("fallback replies %+v", out)
	}
	if got := ask.got(); len(got) != 1 || got[0] != "06-057-25-02" {
		t.Fatalf("fallback lookups %v", got)
	}
}

// the bare code after the bot's «which group?» question: answered from the database with no model call at all
func TestV2PrivateExamCodeFollowUpFromTheDatabase(t *testing.T) {
	s := v2env(t, true)
	useLiveMemory(t)
	ask := useExamAsk(t)
	fixClock(t, "2026-12-28")
	seedExams(t, "06-057-25-11", "kk", winterExams...)
	who := nextChat(false)
	m := useModel(t, callStep("exam_schedule", `{"request":"сессия кестесі"}`))
	out := Handle(context.Background(), s, Incoming{ID: "exdb-3", Chat: who, Text: "сессия кестесі керек"})
	if len(out) != 1 || !strings.Contains(out[0].Text, "Қай топтың") {
		t.Fatalf("replies %+v", out)
	}
	out = Handle(context.Background(), s, Incoming{ID: "exdb-4", Chat: who, Text: "06-057-25-11"})
	if m.calls() != 1 || len(out) != 1 || !strings.Contains(out[0].Text, "Сессия аяқталды: соңғы емтихан 21.12.2026 болды.") {
		t.Fatalf("bare code: replies %+v model calls %d", out, m.calls())
	}
	if len(ask.got()) != 0 {
		t.Fatalf("web search ran: %v", ask.got())
	}
}

// the old private path (agent off) answers from the database too
func TestPublicExamScheduleFromTheDatabase(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ask := useExamAsk(t)
	fixClock(t, "2026-12-04")
	seedExams(t, "06-057-25-11", "kk", winterExams...)
	got := Handle(context.Background(), s, Incoming{ID: "exdb-5", Chat: nextChat(false), Text: "Емтихан кестесін жібер 06-057-25-11"})
	if len(got) != 1 || !strings.Contains(got[0].Text, "📅 *14.12, дүйсенбі*\n📚 C / C ++ бағдарламалау") || len(ask.got()) != 0 {
		t.Fatalf("%+v lookups %v", got, ask.got())
	}
}
