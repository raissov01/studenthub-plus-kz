package server

import (
	"github.com/raissov01/studenthub-plus-kz/backend/internal/alerts"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/docreq"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// Saved searches with new-match alerts (FEATURE_ALERTS, on unless switched off) and справка requests with
// status (FEATURE_DOCREQ, off until a university's staff process the queue).
func init() {
	register(func(mux httpx.Router) { alerts.Routes(mux) })
	register(func(mux httpx.Router) { docreq.Routes(mux) })
}
