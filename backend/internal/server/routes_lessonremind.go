package server

import (
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/lessonremind"
)

// «Сабаққа 15 минут қалды» (GET/PUT /api/me/lesson-reminders, GET /api/cron/lessons), with Web Push.
func init() { register(func(mux httpx.Router) { lessonremind.Routes(mux) }) }
