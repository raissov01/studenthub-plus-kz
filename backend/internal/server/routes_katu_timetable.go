package server

import (
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/katutt"
)

// The official KATU lesson timetables: daily import into the group timetable, the student's picker, the admin report
// (FEATURE_KATU_TIMETABLE, off by default; docs/KATU_TIMETABLE.md).
func init() {
	register(func(mux httpx.Router) { katutt.Routes(mux) })
}
