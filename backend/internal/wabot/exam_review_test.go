package wabot

import (
	"context"
	"strings"
	"testing"
)

// an acknowledgement is thanks or «ок» and nothing else: a code, a request or any other word after the thanks is not
func TestPrivateAckIsOnlyAnAcknowledgement(t *testing.T) {
	for _, q := range []string{"рахмет", "Рахмет!", "спасибо)", "көп рахмет", "большое спасибо!!", "рахмет 👍", "ок, рахмет", "жарайды", "жарайды рахмет",
		"хорошо", "понял", "түсіндім", "thanks!", "thank you", "👍", "иә", "ок"} {
		if !privateAck(q) {
			t.Errorf("%q is an acknowledgement", q)
		}
	}
	for _, q := range []string{"рахмет 06-057-25-02", "рахмет сессия кестесі", "спасибо скинь расписание", "рахмет, енді кестені жібер",
		"спасибо, а бағалар", "рахмет бірақ қате", "06-057-25-02", "рахмет?", "ок, а завтра"} {
		if privateAck(q) {
			t.Errorf("%q is not an acknowledgement", q)
		}
	}
}

// the period shown is the one of today, else the latest one before it: one row with a wrong year does not hide the
// schedule
func TestLoadGroupExamsPeriodByToday(t *testing.T) {
	ctx := context.Background()
	stray := examEntry{Date: examDate("2027-06-02"), Subject: "Қате жыл", Year: 2026, Term: 2}
	seedExams(t, "06-057-25-13", "kk", append([]examEntry{stray}, winterExams...)...)
	fixClock(t, "2026-12-10")
	es, err := loadGroupExams(ctx, "06-057-25-13")
	if err != nil || len(es) != 3 || es[0].Term != 1 {
		t.Fatalf("%+v %v", es, err)
	}
	// in March the winter session is the latest one before today
	seedExams(t, "06-057-25-14", "kk", winterExams...)
	fixClock(t, "2027-03-10")
	if es, err := loadGroupExams(ctx, "06-057-25-14"); err != nil || len(es) != 3 {
		t.Fatalf("%+v %v", es, err)
	}
	// only a period after today: shown (a schedule published early)
	fixClock(t, "2026-09-10")
	if es, err := loadGroupExams(ctx, "06-057-25-14"); err != nil || len(es) != 3 {
		t.Fatalf("%+v %v", es, err)
	}
}

// an entry whose cell could not be split shows the whole cell
func TestFormatGroupExamsShowsAWholeCell(t *testing.T) {
	cellText := "Химия Емтихан 1,2-сабақ 2408, 5,6-сабақ 2409"
	es := []examEntry{{Code: "06-057-25-11", Date: examDate("2026-12-17"), Subject: "Химия", Raw: cellText, ShowRaw: true, Year: 2026, Term: 1}}
	got := strings.Join(formatGroupExams("kk", "06-057-25-11", es, examDate("2026-12-16")), "\n\n")
	if !strings.Contains(got, "📅 *17.12, бейсенбі*\n📚 Химия\n"+cellText) {
		t.Fatalf("%s", got)
	}
	seedExams(t, "06-057-25-15", "kk", es[0])
	fixClock(t, "2026-12-16")
	r, _, ok := examFromDB(context.Background(), "06-057-25-15", "kk")
	if !ok || !strings.Contains(r[0].Text, cellText) {
		t.Fatalf("%+v", r)
	}
}
