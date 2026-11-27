package server

import (
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notebook"
)

// «Кітаптан сұра»: answers only from one book with page citations, study outputs, own uploads (FEATURE_NOTEBOOK,
// off by default; docs/NOTEBOOK.md).
func init() {
	register(func(mux httpx.Router) { notebook.Routes(mux) })
}
