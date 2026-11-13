package server

import (
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/verify"
)

// Verified student status and the live student card: FEATURE_VERIFY (on unless switched off).
func init() { register(func(mux httpx.Router) { verify.Routes(mux) }) }
