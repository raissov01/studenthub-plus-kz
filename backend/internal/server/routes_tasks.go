package server

import (
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/tasks"
)

// Spec 02 «Тапсырмалар»: the server copy of an assignment's reminder (title + due moment) and the
// 10-minute reminder cron GET /api/cron/tasks; FEATURE_ASSIGNMENTS (on by default).
func init() { register(func(mux httpx.Router) { tasks.Routes(mux) }) }
