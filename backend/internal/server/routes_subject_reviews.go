package server

import (
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/subjectreviews"
)

// «Пәндерге пікір»: anonymous ratings and moderated tips about a subject from students who took it
// (FEATURE_SUBJECT_REVIEWS, off by default; docs/SUBJECT_REVIEWS.md).
func init() {
	register(func(mux httpx.Router) { subjectreviews.Routes(mux) })
}
