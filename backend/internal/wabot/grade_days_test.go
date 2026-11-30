package wabot

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestTodayGradesAcrossSubjectsAndDailyFollowup(t *testing.T) {
	s := env(t, true)
	memLimits(t)
	ai := useAI(t)
	uid := newUser(t, "kk")
	who := nextChat(false)
	linkChat(t, s, uid, who)
	gradeFixture(t, uid)
	old := GradesHistory
	t.Cleanup(func() { GradesHistory = old })
	now := Now().In(almaty)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, almaty)
	var days []time.Time
	GradesHistory = func(_ context.Context, got int64, year, term int, requestDay time.Time) (GradeHistorySummary, error) {
		if got != uid {
			t.Fatal("wrong journal owner")
		}
		days = append(days, requestDay)
		h := GradeHistorySummary{Since: day.AddDate(0, 0, -2)}
		for i := 0; i < 7; i++ {
			h.Entries = append(h.Entries, GradeChange{Subject: fmt.Sprintf("Пән %d", i+1), Kind: "practice", Column: "13", New: fmt.Sprint(80 + i), At: day.Add(10 * time.Hour)})
		}
		return h, nil
	}
	send := func(q string) string {
		return joined(Handle(context.Background(), s, Incoming{Chat: who, Sender: who, Text: q}))
	}
	result := send("Бүгін маған жаңадан қойылған бағалар бар ма?")
	if strings.Contains(result, "пәнді таңдаңыз") || !strings.Contains(result, "Пән 1") || !strings.Contains(result, "Пән 5") || strings.Contains(result, "Пән 6") || !strings.Contains(result, "келесі") {
		t.Fatal("daily request became a subject picker or pagination failed", result)
	}
	if len(days) != 1 || !days[0].Equal(day) {
		t.Fatal("not today's local date")
	}
	result = send("келесі")
	if !strings.Contains(result, "Пән 6") || !strings.Contains(result, "Пән 7") || strings.Contains(result, "Пән 1") {
		t.Fatal("next daily page failed", result)
	}
	send("кешегі бағалар")
	if !days[len(days)-1].Equal(day.AddDate(0, 0, -1)) {
		t.Fatal("yesterday ignored")
	}
	if ai.calls != 0 {
		t.Fatal("private daily marks reached a model")
	}
}

func TestGradeDateParsingAndClearWeeklyFormatting(t *testing.T) {
	if gradeFollowup("Бүгін ауа райы қандай?", &Session{Flow: "grades", Step: "daily"}) {
		t.Fatal("daily history swallowed a weather question")
	}
	if _, ok := requestedGradeDay("математикадан 85.5 балл"); ok {
		t.Fatal("decimal mark mistaken for a date")
	}
	for _, q := range []string{"бүгінгі бағалар", "күндік бағалар", "новые оценки сегодня", "grades today", "бағалар 30.11.2026", "grades 2026-11-30"} {
		if day, ok := requestedGradeDay(q); !ok || day.IsZero() {
			t.Fatal(q)
		}
	}
	if day, ok := requestedGradeDay("бағалар 31.02.2026"); !ok || !day.IsZero() {
		t.Fatal("invalid date accepted")
	}
	result := joined(renderGradeSubject(GradeLine{Name: "Философия", Final: "0", Letter: "F", Groups: []GradeLesson{{Kind: "lecture", Weeks: map[string]string{"1": "н.п.", "2": "0", "3": "90", "4": "", "5": ""}}}}, GradesSummary{}, nil, "", "kk"))
	for _, part := range []string{"📚", "🎓", "2-апта — *0*", "3-апта — *90*", "4–5"} {
		if !strings.Contains(result, part) {
			t.Fatal("unclear/missing grade", part, result)
		}
	}
	if strings.Contains(result, "1-апта — н.п.") || strings.Contains(result, "0 F") {
		t.Fatal("placeholder clutter mistaken for a result")
	}
	var many []GradeLine
	for i := 0; i < 30; i++ {
		many = append(many, GradeLine{Name: strings.Repeat("Ұзын пән атауы ", 6) + fmt.Sprint(i)})
	}
	replies := gradeSubjectMenu(many, GradesSummary{}, "kk")
	for _, r := range replies {
		if len([]rune(r.Text)) > MaxReply {
			t.Fatal("oversized grade reply")
		}
	}
	if !strings.Contains(joined(replies), "29") {
		t.Fatal("subjects silently dropped")
	}
}
