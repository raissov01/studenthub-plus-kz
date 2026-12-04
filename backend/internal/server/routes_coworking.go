package server

import (
	"github.com/raissov01/studenthub-plus-kz/backend/internal/coworking"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// Coworking seat booking: /api/coworking/*, /api/admin/coworking/*, behind the "coworking" switch (docs/COWORKING.md).
func init() { register(func(mux httpx.Router) { coworking.Routes(mux) }) }
