package lessonremind

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/content"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/groups"
)

// Kazakhstan's days off for the reminders:
//   - fixed public holidays (law «О праздниках»; Labour Code art. 84): when one falls on a Saturday or Sunday, the next
//     working day is off instead (Nauryz 21–23 March 2026 = Sat–Mon → 24 and 25 March off too). Orthodox Christmas
//     (7 January) and Kurban ait are religious days off and never move;
//   - data/kz-holidays.json: movable and one-off days off (Kurban ait, a government transfer), editable without code.

// fixedHolidays: month, day → moves to the next working day when on a weekend
var fixedHolidays = []struct {
	m, d  int
	moves bool
}{
	{1, 1, true}, {1, 2, true}, {1, 7, false}, {3, 8, true}, {3, 21, true}, {3, 22, true}, {3, 23, true},
	{5, 1, true}, {5, 7, true}, {5, 9, true}, {7, 6, true}, {8, 30, true}, {10, 25, true}, {12, 16, true},
}

// HolidaysFile is the data file (tests point it at the repository copy); "" = data/kz-holidays.json.
var HolidaysFile = ""

var (
	yearsMu sync.Mutex
	years   = map[int]map[string]bool{} // computed fixed days off per year
	fileMu  sync.Mutex
	fileAt  time.Time
	fileOff map[string]bool
)

// publicDaysOff is the set of fixed public days off of year y (YYYY-MM-DD), transfers applied.
func publicDaysOff(y int) map[string]bool {
	yearsMu.Lock()
	defer yearsMu.Unlock()
	if s, ok := years[y]; ok {
		return s
	}
	off := map[string]bool{}
	var moving []time.Time
	for _, h := range fixedHolidays {
		d := time.Date(y, time.Month(h.m), h.d, 0, 0, 0, 0, time.UTC)
		off[d.Format("2006-01-02")] = true
		if h.moves && (d.Weekday() == time.Saturday || d.Weekday() == time.Sunday) {
			moving = append(moving, d)
		}
	}
	for _, d := range moving { // in date order (fixedHolidays is sorted)
		n := d.AddDate(0, 0, 1)
		for n.Weekday() == time.Saturday || n.Weekday() == time.Sunday || off[n.Format("2006-01-02")] {
			n = n.AddDate(0, 0, 1)
		}
		off[n.Format("2006-01-02")] = true
	}
	years[y] = off
	return off
}

// fileDaysOff reads data/kz-holidays.json again when it changed; a missing or broken file is logged and ignored.
func fileDaysOff() map[string]bool {
	path := HolidaysFile
	if path == "" {
		path = filepath.Join(content.DataDir(), "kz-holidays.json")
	}
	fileMu.Lock()
	defer fileMu.Unlock()
	st, err := os.Stat(path)
	if err != nil {
		if fileOff == nil {
			log.Printf("lessonremind: %s: %v (only the fixed holidays apply)", path, err)
			fileOff = map[string]bool{}
		}
		return fileOff
	}
	if fileOff != nil && st.ModTime().Equal(fileAt) {
		return fileOff
	}
	fileAt = st.ModTime()
	fileOff = map[string]bool{}
	raw, err := os.ReadFile(path)
	var f struct {
		DaysOff []struct{ Date string } `json:"days_off"`
	}
	if err == nil {
		err = json.Unmarshal(raw, &f)
	}
	if err != nil {
		log.Printf("lessonremind: %s: %v (only the fixed holidays apply)", path, err)
		return fileOff
	}
	for _, d := range f.DaysOff {
		if t, ok := groups.ParseDate(d.Date); ok {
			fileOff[t.Format("2006-01-02")] = true
		}
	}
	return fileOff
}

// Holiday reports whether the calendar date d (year, month, day; the clock is ignored) is a day off in Kazakhstan or
// inside one of the university's holiday periods.
func Holiday(d time.Time, periods []Period) bool {
	day := date(d)
	key := day.Format("2006-01-02")
	if publicDaysOff(day.Year())[key] || fileDaysOff()[key] {
		return true
	}
	for _, p := range periods {
		if !day.Before(date(p.From)) && !day.After(date(p.To)) {
			return true
		}
	}
	return false
}

func date(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
