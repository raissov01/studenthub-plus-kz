package server

import (
	"github.com/raissov01/studenthub-plus-kz/backend/internal/deandash"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// The university / dean's office dashboard (FEATURE_DEANDASH, off unless set): aggregates only.
func init() { register(func(mux httpx.Router) { deandash.Routes(mux) }) }
