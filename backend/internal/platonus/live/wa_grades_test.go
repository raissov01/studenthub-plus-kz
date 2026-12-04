package live

import (
	"fmt"
	"testing"
	"time"
)

func TestWAReadGradebookRefreshCacheAndIsolation(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	original, _, err := WAGrades(ctx(), uid)
	if err != nil || original == nil {
		t.Fatal("missing initial journal", err)
	}
	key := fmt.Sprintf("GB %d:%d", original.Year, original.Term)
	before := m.count(key)
	book, _, fetched, stale, err := WAReadGradebook(ctx(), uid)
	if err != nil || book == nil || fetched.IsZero() || stale || m.count(key) != before+1 {
		t.Fatalf("refresh: book=%v time=%v stale=%v err=%v calls=%d", book != nil, fetched, stale, err, m.count(key)-before)
	}
	_, _, _, _, err = WAReadGradebook(ctx(), uid)
	if err != nil || m.count(key) != before+1 {
		t.Fatal("per-student cache was bypassed")
	}
	other := student(t, true, "business")
	book, _, _, _, err = WAReadGradebook(ctx(), other)
	if err != nil || book != nil {
		t.Fatal("another student inherited cached journal")
	}
	if len(notesFor(uid)) != 0 {
		t.Fatal("read-only query announced new marks")
	}
}

func TestWAReadGradebookExpiredFallsBackToDatedSnapshot(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	original, _, err := WAGrades(ctx(), uid)
	if err != nil || original == nil {
		t.Fatal(err)
	}
	m.tokenExpired.Store(true)
	m.jspLogin.Store(true)
	book, _, fetched, stale, err := WAReadGradebook(ctx(), uid)
	if err != nil || book == nil || !stale || fetched.IsZero() || time.Since(fetched) > time.Minute || book.Year != original.Year {
		t.Fatalf("fallback lost own copy/date: %v %v %v %v", book != nil, fetched, stale, err)
	}
}

// Audit 2026-12-04 M3: the WhatsApp reads of stored marks refuse while the switches are off.
func TestWAGradesWhileSwitchedOff(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	t.Setenv("FEATURE_PLATONUS_IMPORT", "false")
	if b, c, err := WAGrades(ctx(), uid); err != ErrOff || b != nil || c != nil {
		t.Fatalf("WAGrades while off: %v %v %v", b != nil, c != nil, err)
	}
	if b, _, _, _, err := WAReadGradebook(ctx(), uid); err != ErrOff || b != nil {
		t.Fatalf("WAReadGradebook while off: %v %v", b != nil, err)
	}
	if ch, _, err := WAGradeHistory(ctx(), uid, 2026, 1, time.Now().AddDate(0, 0, -1), time.Now()); err != ErrOff || ch != nil {
		t.Fatalf("WAGradeHistory while off: %v %v", ch, err)
	}
}
