package server

import (
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/wabot"
)

// The WhatsApp bot (FEATURE_WHATSAPP, off by default; docs/WHATSAPP_BOT.md): linking from settings, the owner's
// switches, and the internal endpoints the wabot container calls with WA_BOT_SECRET.
func init() { register(func(mux httpx.Router) { wabot.Routes(mux) }) }
