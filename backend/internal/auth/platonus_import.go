package auth

import (
	"log"
	"net/http"
	"slices"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// Phase 2 (FEATURE_PLATONUS_IMPORT, docs/PLATONUS.md): keeping the Platonus session, encrypted
// (platonus_session.go). The data itself (transcript, grades, certificates) is internal/platonus/live.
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

// OnPlatonusSessionStored runs after a session was kept (internal/platonus/live starts the first full sync in the
// background). Set from init only; nil in packages that do not import live.
var OnPlatonusSessionStored func(userID int64)

// platonusKeepKind is the opt-in in the request body ("import": ["session"]): the student asked to keep the session.
const platonusKeepKind = "session"

// wantsSessionKept: the import switch is on. Owner decision 2026-11-24: the session (and the encrypted password,
// for the automatic re-login) is kept for every connected student, no opt-in; the "import" field is still accepted.
func wantsSessionKept(kinds []string) bool {
	_ = slices.Contains(kinds, platonusKeepKind)
	return platonusImportOn()
}

// platonusImportAfterLogin keeps the session after a successful sign-in or link, only when the student opted in
// and has given the consent (a brand-new Platonus account has not yet: it connects later from Settings). The
// answer goes into the response as "platonusImport": {"status": "active" | "skipped" | "error"}. Nil without opt-in.
func platonusImportAfterLogin(r *http.Request, u *User, uni PlatonusUniversity, sess platonusSession, kinds []string) any {
	defer clear(sess.password)
	if !wantsSessionKept(kinds) {
		return nil
	}
	if u.NeedsConsent() {
		return map[string]any{"status": "skipped", "reason": "consent"}
	}
	if err := storePlatonusSession(r.Context(), u.ID, uni, sess); err != nil {
		log.Printf("auth: platonus: keep session for user %d: %v", u.ID, err) // the error carries no token or ciphertext
		return map[string]any{"status": "error"}
	}
	if OnPlatonusSessionStored != nil {
		OnPlatonusSessionStored(u.ID)
	}
	return map[string]any{"status": "active", "loginMask": maskPlatonusLogin(sess.login)}
}
