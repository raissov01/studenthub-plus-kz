package server

import (
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/live"
)

// Platonus data live in SIVA (FEATURE_PLATONUS_LOGIN + FEATURE_PLATONUS_IMPORT, docs/PLATONUS.md «Деректер»):
// cached snapshots, the daily sync cron and the «справка по месту требования» flow.
func init() { register(func(mux httpx.Router) { live.Routes(mux) }) }
