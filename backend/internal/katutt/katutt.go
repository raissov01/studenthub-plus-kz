// Package katutt imports the official KATU (S. Seifullin Kazakh Agrotechnical Research University) lesson
// timetables (FEATURE_KATU_TIMETABLE, off by default; docs/KATU_TIMETABLE.md): it finds the per-institute ZIP
// links on the university's bachelor page, downloads an archive only when its link or date changed, parses every
// sheet of every workbook (parse.go) and upserts each group's classes into the group timetable as an official
// group (source katu_official) without touching any starosta's group. Changes reach only the students who follow
// that group and turned its alerts on.
package katutt

import (
	"time"
	_ "time/tzdata" // Asia/Almaty must resolve in minimal images
)

// Feature is the switch (FEATURE_KATU_TIMETABLE).
const Feature = "katu_timetable"

// Almaty is the clock of «today» (which period sheet applies, the report dates).
var Almaty = func() *time.Location {
	if l, err := time.LoadLocation("Asia/Almaty"); err == nil {
		return l
	}
	return time.FixedZone("Asia/Almaty", 5*3600)
}()
