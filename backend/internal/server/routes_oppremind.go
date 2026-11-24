package server

import (
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/oppremind"
)

// «Дедлайнды еске сал» on an opportunity or a vacancy: the student's own deadline reminders (opt-in only).
func init() { register(func(mux httpx.Router) { oppremind.Routes(mux) }) }
