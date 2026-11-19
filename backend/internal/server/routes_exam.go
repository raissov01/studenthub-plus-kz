package server

import (
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/exam"
)

// Exam simulators (NUET first, then Digital SAT and IELTS Academic): timed mocks, admin import with a human key
// check, results and review; FEATURE_EXAMSIM (docs/exam-sim.md).
func init() { register(func(mux httpx.Router) { exam.Routes(mux) }) }
