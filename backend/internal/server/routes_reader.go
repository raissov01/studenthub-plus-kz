package server

import (
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/reader"
)

// The in-app book reader: a student's own marks and reading position per library book (FEATURE_READER, on unless
// switched off; docs/READER.md).
func init() {
	register(func(mux httpx.Router) { reader.Routes(mux) })
}
