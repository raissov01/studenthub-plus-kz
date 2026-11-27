package server

import (
	"github.com/raissov01/studenthub-plus-kz/backend/internal/doccheck"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// «Құжаттарды дайындау»: the server copy of the student's document checklists (own rows only).
func init() { register(func(mux httpx.Router) { doccheck.Routes(mux) }) }
