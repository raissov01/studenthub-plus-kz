package lessonremind

import (
	"strings"
	"testing"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/groups"
)

// almaty is a wall-clock moment in Asia/Almaty.
func almaty(y int, m time.Month, d, h, min, s int) time.Time {
	return time.Date(y, m, d, h, min, s, 0, groups.Almaty)
}

func occ(date, start, subject string) groups.Occurrence {
	return groups.Occurrence{Entry: groups.Entry{Starts: start, Ends: "23:59", Subject: subject, Room: "1-305"}, Date: date}
}

func TestDueWindowAndMinutesLeft(t *testing.T) {
	day := []groups.Occurrence{occ("2026-12-01", "10:00", "Математика")}
	for _, c := range []struct {
		now     time.Time
		minutes int
		left    int // 0 = nothing due
	}{
		{almaty(2026, 12, 1, 9, 44, 59), 15, 0}, // a second early
		{almaty(2026, 12, 1, 9, 45, 0), 15, 15}, // exactly start − 15
		{almaty(2026, 12, 1, 9, 52, 30), 15, 8}, // a late run still reminds, with the true minutes
		{almaty(2026, 12, 1, 9, 59, 59), 15, 1}, // the last second
		{almaty(2026, 12, 1, 10, 0, 0), 15, 0},  // the class began: never after the start
		{almaty(2026, 12, 1, 9, 30, 0), 30, 30}, // 30 minutes
		{almaty(2026, 12, 1, 9, 49, 0), 10, 0},  // 10 minutes: not yet
		{almaty(2026, 12, 1, 9, 50, 0), 10, 10}, //
		{almaty(2026, 12, 1, 9, 45, 0), 7, 15},  // an invalid choice reads as the default 15
		{almaty(2026, 11, 30, 9, 45, 0), 15, 0}, // another day
	} {
		got := Due(day, c.now, c.minutes)
		if c.left == 0 {
			if len(got) != 0 {
				t.Errorf("%s/%d: unexpected %+v", c.now, c.minutes, got)
			}
			continue
		}
		if len(got) != 1 || got[0].Left != c.left || got[0].Subject != "Математика" || got[0].Starts != "10:00" {
			t.Errorf("%s/%d: got %+v, want %d minutes left", c.now, c.minutes, got, c.left)
		}
	}
}

func TestAlmatyHasNoDST(t *testing.T) {
	// Asia/Almaty is UTC+5 all year (since 2024-03-01): an 08:00 class fires at 02:45 UTC in winter and in summer,
	// including the days Europe changes its clocks
	for _, d := range []string{"2026-12-01", "2027-03-28", "2027-07-06", "2027-10-31"} {
		day := []groups.Occurrence{occ(d, "08:00", "X")}
		utc, _ := time.Parse("2006-01-02 15:04", d+" 02:45")
		if got := Due(day, utc, 15); len(got) != 1 || got[0].Left != 15 || got[0].At.UTC().Hour() != 3 {
			t.Errorf("%s: %+v", d, got)
		}
		if got := Due(day, utc.Add(-time.Second), 15); len(got) != 0 {
			t.Errorf("%s: early %+v", d, got)
		}
	}
}

func TestDueSkipsCancelledAndCollapsesSameStart(t *testing.T) {
	c := occ("2026-12-01", "10:00", "Тарих")
	c.Cancelled = true
	day := []groups.Occurrence{c, occ("2026-12-01", "12:00", "Физика"), occ("2026-12-01", "12:00", "Физика (2)")}
	if got := Due(day, almaty(2026, 12, 1, 9, 50, 0), 15); len(got) != 0 {
		t.Fatalf("cancelled class reminded: %+v", got)
	}
	if got := Due(day, almaty(2026, 12, 1, 11, 50, 0), 15); len(got) != 1 || got[0].Subject != "Физика" {
		t.Fatalf("same start: %+v", got)
	}
}

func TestWeekParityAndOneDayChanges(t *testing.T) {
	sem, _ := groups.ParseDate("2026-09-01") // a Tuesday: the numerator week
	starts := map[int64]*time.Time{7: &sem}
	entries := []groups.Entry{
		{ID: 1, GroupID: 7, Weekday: 1, Starts: "14:00", Ends: "14:50", Subject: "Алым", Parity: "num"},
		{ID: 2, GroupID: 7, Weekday: 1, Starts: "16:00", Ends: "16:50", Subject: "Бөлім", Parity: "den"},
		{ID: 3, GroupID: 7, Weekday: 1, Starts: "08:00", Ends: "08:50", Subject: "Ауысқан", Parity: "every"},
	}
	moved, room := "09:00", "5-101"
	ov := []groups.Override{{EntryID: 3, GroupID: 7, Date: "2026-12-01", Starts: &moved, Ends: &moved, Room: &room}}
	for _, c := range []struct {
		date      string
		y, m, d   int
		wantAlym  bool
		wantBolim bool
	}{
		{"2026-12-01", 2026, 12, 1, groups.WeekParity(sem, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) == "num", groups.WeekParity(sem, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) == "den"},
		{"2026-12-08", 2026, 12, 8, groups.WeekParity(sem, time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)) == "num", groups.WeekParity(sem, time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)) == "den"},
	} {
		day := groups.Day(entries, ov, time.Date(c.y, time.Month(c.m), c.d, 0, 0, 0, 0, time.UTC), starts)
		alym := len(Due(day, almaty(c.y, time.Month(c.m), c.d, 13, 45, 0), 15)) == 1
		bolim := len(Due(day, almaty(c.y, time.Month(c.m), c.d, 15, 45, 0), 15)) == 1
		if alym != c.wantAlym || bolim != c.wantBolim || alym == bolim {
			t.Errorf("%s: numerator %v denominator %v", c.date, alym, bolim)
		}
	}
	// 2026-12-01 and 12-08 are different weeks: exactly one of them has the numerator class
	day1 := groups.Day(entries, ov, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), starts)
	// the one-day change moved the 08:00 class to 09:00 in another room: reminded for 09:00, not 08:00
	if got := Due(day1, almaty(2026, 12, 1, 7, 45, 0), 15); len(got) != 0 {
		t.Fatalf("reminded the old time: %+v", got)
	}
	if got := Due(day1, almaty(2026, 12, 1, 8, 45, 0), 15); len(got) != 1 || got[0].Room != "5-101" {
		t.Fatalf("moved class: %+v", got)
	}
	// on another Tuesday the class is at its usual 08:00
	day2 := groups.Day(entries, ov, time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), starts)
	if got := Due(day2, almaty(2026, 12, 8, 7, 45, 0), 15); len(got) != 1 || got[0].Starts != "08:00" {
		t.Fatalf("usual time: %+v", got)
	}
	// a Wednesday has none of these Tuesday classes
	if got := groups.Day(entries, ov, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), starts); len(got) != 0 {
		t.Fatalf("weekday: %+v", got)
	}
}

func TestDayClassesPrecedenceAfterOneDayChanges(t *testing.T) {
	const official = 50
	tue := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	entries := []groups.Entry{
		{ID: 1, GroupID: official, Weekday: 1, Starts: "10:00", Ends: "10:50", Subject: "Химия"},   // under an own class
		{ID: 2, GroupID: official, Weekday: 1, Starts: "12:00", Ends: "12:50", Subject: "Физика"},  // moved under an own class today
		{ID: 3, GroupID: 9, Weekday: 1, Starts: "14:00", Ends: "14:50", Subject: "Тарих"},          // a starosta's group
		{ID: 4, GroupID: official, Weekday: 1, Starts: "16:00", Ends: "16:50", Subject: "Ағылшын"}, // moved away from an own class
		{ID: 5, GroupID: 9, Weekday: 1, Starts: "08:00", Ends: "08:50", Subject: "Алгебра"},        // moved to 09:00 today
	}
	nine, nineEnd, seventeen, seventeenEnd := "09:00", "09:50", "17:00", "17:50"
	thirteen, thirteenEnd := "13:00", "13:50"
	ov := []groups.Override{
		{EntryID: 2, GroupID: official, Date: "2026-12-01", Starts: &thirteen, Ends: &thirteenEnd},
		{EntryID: 4, GroupID: official, Date: "2026-12-01", Starts: &seventeen, Ends: &seventeenEnd},
		{EntryID: 5, GroupID: 9, Date: "2026-12-01", Starts: &nine, Ends: &nineEnd},
	}
	own := []OwnEntry{
		{Wd: 1, T: "10:15", End: "11:00", Name: "Математика"}, // hides the official 10:00
		{Wd: 1, T: "13:00", End: "13:50", Name: "Өз сабағым"}, // hides the official class moved here
		{Wd: 1, T: "16:00", End: "16:50", Name: "Спорт"},      // the official 16:00 moved to 17:00: both happen
		{Wd: 1, T: "14:00", End: "14:50", Name: "  ТАРИХ "},   // the group's class: shown once
		{Wd: 1, T: "08:00", End: "08:50", Name: "Алгебра"},    // the group's 08:00 moved to 09:00: the own 08:00 is a class of its own
		{Wd: 2, T: "10:00", End: "10:50", Name: "Сәрсенбі"},   // another weekday
	}
	got := DayClasses(groups.Day(entries, ov, tue, nil), official, own, "2026-12-01", 1)
	var names []string
	for _, o := range got {
		names = append(names, o.Starts+" "+o.Subject)
	}
	want := []string{"08:00 Алгебра", "09:00 Алгебра", "10:15 Математика", "13:00 Өз сабағым", "14:00 Тарих", "16:00 Спорт", "17:00 Ағылшын"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v\nwant %v", names, want)
	}
	if NormName(" Ёлка  ЕЛКА") != "елка елка" {
		t.Fatal(NormName(" Ёлка  ЕЛКА"))
	}
	// «ё» and «е» name the same class
	got = DayClasses([]groups.Occurrence{{Entry: groups.Entry{ID: 7, GroupID: 9, Starts: "09:00", Ends: "09:50", Subject: "Учёт"}, Date: "2026-12-01"}},
		0, []OwnEntry{{Wd: 1, T: "09:00", End: "09:50", Name: "учет"}}, "2026-12-01", 1)
	if len(got) != 1 || got[0].ID != 7 {
		t.Fatalf("ё/е: %+v", got)
	}
	// a cancelled group class keeps its own copy from being reminded
	got = DayClasses([]groups.Occurrence{{Entry: groups.Entry{ID: 7, GroupID: 9, Starts: "09:00", Ends: "09:50", Subject: "Тарих"}, Date: "2026-12-01", Cancelled: true}},
		0, []OwnEntry{{Wd: 1, T: "09:00", End: "09:50", Name: "Тарих"}}, "2026-12-01", 1)
	if len(Due(got, almaty(2026, 12, 1, 8, 50, 0), 15)) != 0 {
		t.Fatal("a cancelled class reminded through its own copy")
	}
}

func TestHolidays(t *testing.T) {
	HolidaysFile = "../../data/kz-holidays.json"
	d := func(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v }
	for _, h := range []string{
		"2026-12-16", "2027-01-01", "2027-01-07", "2027-03-08", "2027-03-22", "2027-05-10", // fixed; 9 May 2027 is a Sunday: 10 May
		"2026-03-09",               // 8 March 2026 is a Sunday
		"2026-03-24", "2026-03-25", // Nauryz 21–22 March 2026 on the weekend
		"2026-05-11", "2026-08-31", "2026-10-26", // 9 May, 30 August, 25 October 2026 on the weekend
		"2027-01-04", // 2 January 2027 is a Saturday
		"2026-05-27", // Kurban ait, from data/kz-holidays.json
	} {
		if !Holiday(d(h), nil) {
			t.Errorf("%s is a day off", h)
		}
	}
	for _, w := range []string{"2026-12-01", "2026-03-26", "2027-01-05", "2027-01-08", "2027-05-17"} {
		if Holiday(d(w), nil) {
			t.Errorf("%s is a working day (Christmas and Kurban ait never move)", w)
		}
	}
	winter := []Period{{From: d("2026-12-28"), To: d("2027-01-10")}}
	if !Holiday(d("2027-01-05"), winter) || !Holiday(d("2026-12-28"), winter) || !Holiday(d("2027-01-10"), winter) || Holiday(d("2027-01-11"), winter) {
		t.Error("academic calendar holidays (inclusive)")
	}
}

func TestTextsAndPlurals(t *testing.T) {
	r := Reminder{Subject: "Математика", Room: "1-305", Left: 15}
	if got := Line("kk", r); got != "Сабаққа 15 минут қалды: Математика, 1-305" {
		t.Fatal(got)
	}
	if got := Line("ru", r); got != "До пары 15 минут: Математика, 1-305" {
		t.Fatal(got)
	}
	r.Left, r.Room = 1, ""
	if got := Line("en", r); got != "Class in 1 minute: Математика" {
		t.Fatal(got)
	}
	r.Left = 2
	if got, _ := Text("ru", r); got != "До пары 2 минуты" {
		t.Fatal(got)
	}
	r.Left = 21
	if got, _ := Text("ru", r); got != "До пары 21 минута" {
		t.Fatal(got)
	}
	if got, _ := Text("xx", r); got != "Сабаққа 21 минут қалды" {
		t.Fatal(got)
	}
}

func TestCleanOwn(t *testing.T) {
	ok := []OwnEntry{{Wd: 0, T: "08:00", End: "08:50", Name: "  Алгебра   1 ", Room: " 305 "}}
	got, valid := CleanOwn(ok)
	if !valid || got[0].Name != "Алгебра 1" || got[0].Room != "305" {
		t.Fatalf("%v %+v", valid, got)
	}
	for _, bad := range []OwnEntry{
		{Wd: 7, T: "08:00", End: "08:50", Name: "x"},
		{Wd: 0, T: "8:00", End: "08:50", Name: "x"},
		{Wd: 0, T: "09:00", End: "08:50", Name: "x"},
		{Wd: 0, T: "08:00", End: "08:50", Name: " "},
		{Wd: 0, T: "08:00", End: "08:50", Name: "x", Room: string(make([]rune, 41))},
	} {
		if _, valid := CleanOwn([]OwnEntry{bad}); valid {
			t.Errorf("accepted %+v", bad)
		}
	}
	if _, valid := CleanOwn(make([]OwnEntry, MaxOwn+1)); valid {
		t.Error("too many")
	}
}
