package auth

import (
	"log"
	"net/http"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// Phase 2 (FEATURE_PLATONUS_IMPORT, docs/PLATONUS.md): keeping the Platonus session, encrypted
// (platonus_session.go). Fetching the timetable and grades is not built yet (their endpoints are unknown).
//
//	GET    /api/me/platonus  -> {connected, status, university, loginMask, connectedAt, lastCheckedAt}
//	DELETE /api/me/platonus  -> forgets the stored session
func platonusImportRoutes(mux httpx.Router) {
	mux.HandleFunc("GET /api/me/platonus", platonusImportOnly(Need(platonusKeyed(platonusStatus))))
	mux.HandleFunc("DELETE /api/me/platonus", platonusImportOnly(Write(Need(platonusKeyed(platonusDisconnect)))))
}

// platonusImportOnly: 404 like an unknown route while the login bridge or the import switch is off.
func platonusImportOnly(h http.HandlerFunc) http.HandlerFunc {
	return platonusOnly(func(w http.ResponseWriter, r *http.Request) {
		if !platonusImportOn() {
			httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
			return
		}
		h(w, r)
	})
}

// platonusKeyed answers 503 platonus_not_configured when PLATONUS_SESSION_KEY is missing (after the sign-in and
// same-origin checks, like every other signed-in route).
func platonusKeyed(h Handler) Handler {
	return func(w http.ResponseWriter, r *http.Request, u *User) {
		if PlatonusSessionKey() == nil {
			httpx.Error(w, r, http.StatusServiceUnavailable, "platonus_not_configured", MsgPlatonusNotConfigured)
			return
		}
		h(w, r, u)
	}
}

// platonusImportAfterLogin keeps the session right after a successful sign-in or link; the answer goes into the
// response as "platonusImport": {"status": "active"} (or "error"). Nil while the import switch is off.
func platonusImportAfterLogin(r *http.Request, u *User, uni PlatonusUniversity, sess platonusSession, _ []string) any {
	if !platonusImportOn() {
		return nil
	}
	if err := storePlatonusSession(r.Context(), u.ID, uni, sess); err != nil {
		log.Printf("auth: platonus: keep session for user %d: %v", u.ID, err) // the error carries no token or ciphertext
		return map[string]any{"status": "error"}
	}
	return map[string]any{"status": "active", "loginMask": maskPlatonusLogin(sess.login)}
}
