package live

import (
	"testing"
	"time"
)

func TestGradeHistoryBaselineTransitionsDaysAndOwnStudent(t *testing.T) {
	m := newMini(t)
	_ = m
	uid := student(t, true, "business")
	other := student(t, true, "business")
	t.Cleanup(func() { exec(t, `delete from platonus_links where user_id in ($1,$2)`, uid, other) })
	oldNow := Now
	now := time.Date(2026, 11, 30, 18, 59, 0, 0, time.UTC)
	Now = func() time.Time { return now }
	t.Cleanup(func() { Now = oldNow })
	book := Gradebook{Year: 2026, Term: 1, Subjects: []GradeSubject{{Name: "Математика", Groups: []GradeGroup{{Code: "test-pr", Weeks: map[string]string{"1": "85", "2": ""}}}}}}
	if err := observeGradebook(ctx(), uid, book); err != nil {
		t.Fatal(err)
	}
	dayStart := time.Date(2026, 11, 29, 19, 0, 0, 0, time.UTC)
	history, since, err := WAGradeHistory(ctx(), uid, 2026, 1, dayStart, dayStart.Add(24*time.Hour))
	if err != nil || len(history) != 0 || since.IsZero() {
		t.Fatal("initial journal falsely reported as new", err)
	}
	book.Subjects[0].Groups[0].Weeks["2"] = "0"
	if err := observeGradebook(ctx(), uid, book); err != nil {
		t.Fatal(err)
	}
	if err := observeGradebook(ctx(), uid, book); err != nil {
		t.Fatal(err)
	}
	history, _, err = WAGradeHistory(ctx(), uid, 2026, 1, dayStart, dayStart.Add(24*time.Hour))
	if err != nil || len(history) != 1 || history[0].New != "0" || history[0].Column != "2" {
		t.Fatal("zero lost or duplicate read created events", history, err)
	}
	now = now.Add(2 * time.Minute)
	book.Subjects[0].Groups[0].Weeks["2"] = "90"
	if err := observeGradebook(ctx(), uid, book); err != nil {
		t.Fatal(err)
	}
	today, _, err := WAGradeHistory(ctx(), uid, 2026, 1, dayStart.Add(24*time.Hour), dayStart.Add(48*time.Hour))
	if err != nil || len(today) != 1 || today[0].Old != "0" || today[0].New != "90" {
		t.Fatal("local-day boundary or changed mark wrong", today, err)
	}
	own, _, err := WAGradeHistory(ctx(), other, 2026, 1, dayStart, dayStart.Add(48*time.Hour))
	if err != nil || len(own) != 0 {
		t.Fatal("another student's marks leaked", err)
	}
	// Reverts are genuine transitions, while unchanged reads remain idempotent.
	book.Subjects[0].Groups[0].Weeks["2"] = "0"
	if err := observeGradebook(ctx(), uid, book); err != nil {
		t.Fatal(err)
	}
	all, _, err := WAGradeHistory(ctx(), uid, 2026, 1, dayStart, dayStart.Add(48*time.Hour))
	if err != nil || len(all) != 3 {
		t.Fatal("repeated transition was lost", err)
	}
}
