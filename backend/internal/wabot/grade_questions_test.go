package wabot

import (
	"context"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"strings"
	"testing"
	"time"
)

func gradeFixture(t *testing.T, uid int64) {
	t.Helper()
	old := Grades
	Grades = func(_ context.Context, got int64) (GradesSummary, error) {
		if got != uid {
			t.Fatalf("read another student's journal: %d", got)
		}
		return GradesSummary{Linked: true, Synced: true, FetchedAt: time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC), Subjects: []GradeLine{
			{Name: "Жоғары математика", R1: "87", Groups: []GradeLesson{
				{Kind: "practice", Weeks: map[string]string{"1": "85", "2": "0", "3": "н.п.", "4": ""}},
				{Kind: "lecture", Weeks: map[string]string{"1": "", "2": ""}},
			}},
			{Name: "Дискретная математика", Groups: []GradeLesson{{Kind: "practice", Weeks: map[string]string{"1": "95"}}}},
		}}, nil
	}
	t.Cleanup(func() { Grades = old })
}
func TestPrivateSubjectGradesAndFollowup(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	voiceCalls, _ := setupVoice(t, 200)
	uid := newUser(t, "kk")
	who := nextChat(false)
	linkChat(t, s, uid, who)
	gradeFixture(t, uid)
	send := func(q string) string {
		return joined(Handle(context.Background(), s, Incoming{Chat: who, Sender: who, Text: q}))
	}
	result := send("Сива, жоғары математикадан практикадан қанша алдым?")
	for _, part := range []string{"Жоғары математика", "Практика", "1-апта — *85*", "2-апта — *0*", "н.п.", "Баға күтіледі", "Platonus-та тексерілгені:"} {
		if !strings.Contains(result, part) {
			t.Errorf("missing %q: %s", part, result)
		}
	}
	if strings.Contains(result, "Дәріс:") || strings.Contains(result, "Дискретная") {
		t.Fatal("wrong subject/lesson shown")
	}
	result = send("ал лекциядан 2 аптада ше?")
	if !strings.Contains(result, "2-апта — әлі баға қойылмаған") || strings.Contains(result, "Практика:") {
		t.Fatal(result)
	}
	result = send("ал практикадан 2 аптада ше?")
	if !strings.Contains(result, "2-апта — 0") {
		t.Fatal("zero lost: " + result)
	}
	result = send("математикадан зертханадан қанша алдым?")
	if !strings.Contains(result, "пәнді таңдаңыз") {
		t.Fatal("ambiguous subject guessed: " + result)
	}
	result = send("1")
	if !strings.Contains(result, "сабақ түрінің жолы журналда табылмады") {
		t.Fatal("missing lesson fabricated or filter lost: " + result)
	}
	if ai.calls != 0 || *voiceCalls != 0 {
		t.Fatal("private marks sent to AI or TTS")
	}
	// A different topic must not be trapped by a subject-selection session.
	send("математикадан қанша алдым?")
	send("2+3 қанша?")
	if ai.calls != 1 {
		t.Fatal("grade selection swallowed unrelated question")
	}
}
func TestGradesNeedPrivateLinkedAccount(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	f := useTools(t)
	for _, group := range []bool{true, false} {
		who := nextChat(group)
		result := joined(Handle(context.Background(), s, Incoming{Chat: who, Sender: nextChat(false), Group: group, Text: "Сива, практикадан қанша алдым?"}))
		if result == "" {
			t.Fatal("private grade instructions missing")
		}
		if group && !strings.Contains(strings.ToLower(result), "жекеге") {
			t.Fatal(result)
		}
		if !group && !strings.Contains(result, "код") {
			t.Fatal(result)
		}
	}
	if ai.calls != 0 || f.total() != 0 {
		t.Fatal("unlinked or group question accessed personal data/model")
	}
}
func TestGradeAmbiguityWeekAndStaleCopy(t *testing.T) {
	env(t, true)
	gradeFixture(t, 77)
	u := &auth.User{ID: 77}
	replies, next := gradeReply(context.Background(), u, "kk", "математикадан практикадан 1 аптада қанша алдым?", nil)
	if next == nil || len(next.GradeChoices) != 2 || !strings.Contains(joined(replies), "пәнді таңдаңыз") {
		t.Fatal("ambiguous subject not clarified")
	}
	replies, _ = gradeReply(context.Background(), u, "kk", "2", next)
	if !strings.Contains(joined(replies), "1-апта — 95") {
		t.Fatal("selection lost lesson/week: " + joined(replies))
	}
	if gradeFollowup("Астана ауа райы", next) {
		t.Fatal("new topic trapped by grade flow")
	}
	result := joined(renderGradeSubject(GradeLine{Name: "Пән", Groups: []GradeLesson{{Kind: "lecture", Weeks: map[string]string{"1": "н.п."}}}}, GradesSummary{Stale: true, FetchedAt: time.Now()}, map[string]bool{"lecture": true}, "1", "kk"))
	if !strings.Contains(result, "қарастырылмаған") || !strings.Contains(result, "сақталған көшірме") {
		t.Fatal(result)
	}
	for code, want := range map[string]string{"01-077-26-24-lec": "lecture", "g-pr": "practice", "g-lb": "lab", "g-srs": "srsp", "unclassified": "other"} {
		if got := GradeLessonKind(code); got != want {
			t.Fatalf("%s: %s", code, got)
		}
	}
}

// Audit 2026-12-04 M3: while the Platonus switches are off the glue answers ErrPlatonusOff and the bot shows no
// stored marks, only that the feature is paused (kk/ru).
func TestGradesWhileSwitchedOff(t *testing.T) {
	env(t, true)
	old, oldH := Grades, GradesHistory
	Grades = func(context.Context, int64) (GradesSummary, error) { return GradesSummary{}, ErrPlatonusOff }
	GradesHistory = func(context.Context, int64, int, int, time.Time) (GradeHistorySummary, error) {
		return GradeHistorySummary{}, ErrPlatonusOff
	}
	t.Cleanup(func() { Grades, GradesHistory = old, oldH })
	u := &auth.User{ID: 78}
	for lang, want := range map[string]string{"kk": "уақытша қолжетімсіз", "ru": "временно недоступны"} {
		for _, q := range []string{"бағаларым", "математикадан қанша алдым?", "кешегі бағалар"} {
			out, next := gradeReply(context.Background(), u, lang, q, nil)
			if got := joined(out); !strings.Contains(got, want) || next != nil {
				t.Errorf("%s %q: %q", lang, q, got)
			}
		}
	}
	// the day view of a session opened before the switch-off says the same
	fixtureData := GradesSummary{Linked: true, Synced: true, Year: 2026, Term: 1, Subjects: []GradeLine{{Name: "Математика"}}}
	out, _ := gradeDayReply(context.Background(), u, fixtureData, "kk", "кешегі бағалар", time.Now().AddDate(0, 0, -1), 0)
	if got := joined(out); !strings.Contains(got, "уақытша қолжетімсіз") {
		t.Fatalf("day view: %q", got)
	}
}
