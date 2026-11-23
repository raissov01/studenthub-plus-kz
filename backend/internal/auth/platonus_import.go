package auth

import (
	"net/http"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// Phase 2 (FEATURE_PLATONUS_IMPORT) plugs in here.
func platonusImportRoutes(httpx.Router) {}

func platonusImportAfterLogin(*http.Request, *User, PlatonusUniversity, platonusSession, []string) any {
	return nil
}
