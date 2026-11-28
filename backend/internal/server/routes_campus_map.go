package server

import (
	"github.com/raissov01/studenthub-plus-kz/backend/internal/campusmap"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// «Қате бар» on the campus map: reports go to the moderation queue, approved corrections are an overlay on the
// app's static map data (docs/CAMPUS_MAP.md).
func init() {
	register(func(mux httpx.Router) { campusmap.Routes(mux) })
}
