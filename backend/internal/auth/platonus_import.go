package auth

import (
	"context"
	"log"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// Phase 2 (FEATURE_PLATONUS_IMPORT, docs/PLATONUS.md): keeping the Platonus session, encrypted
// (platonus_session.go). The data itself (transcript, grades, certificates) is internal/platonus/live.
//
//	GET    /api/me/platonus  -> {connected, status, university, loginMask, connectedAt, lastCheckedAt}
//	DELETE /api/me/platonus  -> forgets the stored session
//
// DELETE is not behind the switches or the key: it only deletes the caller's own row (the encrypted session and
// password) and calls nobody, so a student can remove stored credentials while the bridge is switched off.
func platonusImportRoutes(mux httpx.Router) {
	mux.HandleFunc("GET /api/me/platonus", platonusImportOnly(Need(platonusKeyed(platonusStatus))))
	mux.HandleFunc("DELETE /api/me/platonus", Write(Need(platonusDisconnect)))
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

// OnPlatonusSessionStored runs after the identity and session commit. The live package uses it to start the first
// full sync in the background. Set from init only.
var OnPlatonusSessionStored func(userID int64)

// platonusKeepKind is the opt-in in the request body ("import": ["session"]): the student asked to keep the session.
const platonusKeepKind = "session"

// A plain sign-in verifies the identity without creating or refreshing a data connection.
func wantsSessionKept(kinds []string) bool {
	return platonusImportOn() && slices.Contains(kinds, platonusKeepKind)
}

type platonusImportResult struct {
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
	LoginMask string `json:"loginMask,omitempty"`
}

// keepPlatonusSession writes the opted-in connection under the identity transaction's user row lock.
// The savepoint lets a storage error roll back the connection while the identity can still commit.
func keepPlatonusSession(ctx context.Context, tx pgx.Tx, u *User, uni PlatonusUniversity, sess platonusSession, kinds []string) *platonusImportResult {
	if !wantsSessionKept(kinds) {
		return nil
	}
	if u.NeedsConsent() {
		return &platonusImportResult{Status: "skipped", Reason: "consent"}
	}
	if err := pgx.BeginFunc(ctx, tx, func(savepoint pgx.Tx) error {
		return storePlatonusSession(ctx, savepoint, u.ID, uni, sess)
	}); err != nil {
		log.Printf("auth: platonus: keep session for user %d: %v", u.ID, err) // the error carries no token or ciphertext
		return &platonusImportResult{Status: "error"}
	}
	return &platonusImportResult{Status: "active", LoginMask: maskPlatonusLogin(sess.login)}
}

func finishPlatonusImport(ctx context.Context, resp map[string]any, u *User, result *platonusImportResult) {
	if result == nil {
		return
	}
	resp["platonusImport"] = result
	if result.Status == "active" && OnPlatonusSessionStored != nil {
		OnPlatonusSessionStored(u.ID)
	}
	if fresh, err := reloadUser(ctx, u.ID); err == nil {
		resp["user"] = fresh
	}
}
