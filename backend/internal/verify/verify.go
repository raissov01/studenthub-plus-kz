// Package verify is verified student status and the live student card (FEATURE_VERIFY, docs/VERIFY.md).
//
// A student is verified for one university until the end of the academic year (1 September, Almaty) by:
//   - google_workspace: signing in with (or linking) a Google account whose verified ID token carries an
//     hd claim or email domain in the university's list (auth.OnGoogleIdentity, google.go);
//   - email: a 6-digit code sent to an address in the university's list (email.go);
//   - manual: an admin, or the university's own staff, approves a request from the console queue,
//     optionally with a student-ID photo that is private and deleted right after the decision (manual.go).
//
// The card (card.go) is a QR with a server-signed token for a 30-second window; partners and organizers
// check it with POST /api/card/check. Verified status is a badge only: nothing is hard-blocked for
// unverified students yet (marketplace, roommates, lost & found and employer applications show the badge).
package verify

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/cronrun"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
)

// Feature is the switch name (FEATURE_VERIFY, on unless set to off).
const Feature = "verify"

// RemindBefore: the re-verify reminder goes out this long before expires_at.
const RemindBefore = 14 * 24 * time.Hour

// Now is the clock; tests replace it.
var Now = time.Now

// Domains lists the email domains (and their subdomains) that prove a student of each university.
// Keys are the exact university names used in users.university (frontend/src/lib/universities.ts).
// KazATU: student logins are <id>@kazatu.edu.kz (Google Workspace, MX aspmx.l.google.com), older
// addresses @kazatu.kz; stud.kazatu.edu.kz is covered as a subdomain. Other universities are empty until
// their domains are confirmed; VERIFY_DOMAINS_JSON ({"University": ["domain", ...]}) adds or replaces lists
// without a code change.
var Domains = map[string][]string{
	"Сейфуллин университеті": {"kazatu.edu.kz", "kazatu.kz"},
}

// DomainsFor returns the allowed domains of a university (env overrides included).
func DomainsFor(university string) []string {
	if raw := config.Str("VERIFY_DOMAINS_JSON", ""); raw != "" {
		var extra map[string][]string
		if err := json.Unmarshal([]byte(raw), &extra); err != nil {
			log.Printf("verify: VERIFY_DOMAINS_JSON ignored: %v", err)
		} else if d, ok := extra[university]; ok {
			return normDomains(d)
		}
	}
	return Domains[university]
}

// AllDomains is every university with a non-empty list.
func AllDomains() map[string][]string {
	out := map[string][]string{}
	for u := range Domains {
		if d := DomainsFor(u); len(d) > 0 {
			out[u] = d
		}
	}
	if raw := config.Str("VERIFY_DOMAINS_JSON", ""); raw != "" {
		var extra map[string][]string
		if json.Unmarshal([]byte(raw), &extra) == nil {
			for u := range extra {
				if d := DomainsFor(u); len(d) > 0 {
					out[u] = d
				} else {
					delete(out, u)
				}
			}
		}
	}
	return out
}

func normDomains(in []string) []string {
	out := []string{}
	for _, d := range in {
		d = strings.Trim(strings.ToLower(strings.TrimSpace(d)), ".")
		if strings.Contains(d, ".") && !strings.ContainsAny(d, "@/ ") {
			out = append(out, d)
		}
	}
	return out
}

// domainMatches: the host is the domain itself or a subdomain of it, compared by labels
// (evilkazatu.kz is not kazatu.kz).
func domainMatches(host, domain string) bool {
	host, domain = strings.ToLower(strings.TrimSuffix(host, ".")), strings.ToLower(domain)
	return host == domain || strings.HasSuffix(host, "."+domain)
}

// EmailDomain is the part after the last @, lower case.
func EmailDomain(email string) string {
	i := strings.LastIndexByte(email, '@')
	if i < 0 {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(email[i+1:]))
}

// UniversityAllows reports whether host is in the university's list.
func UniversityAllows(university, host string) bool {
	if host == "" {
		return false
	}
	for _, d := range DomainsFor(university) {
		if domainMatches(host, d) {
			return true
		}
	}
	return false
}

// UniversityForDomain returns the university whose list holds host (the most specific match), or "".
func UniversityForDomain(host string) string {
	best, bestLen := "", 0
	for u, ds := range AllDomains() {
		for _, d := range ds {
			if domainMatches(host, d) && len(d) > bestLen {
				best, bestLen = u, len(d)
			}
		}
	}
	return best
}

// AcademicYearEnd is the next 1 September 00:00 Almaty after now; within 30 days of it (a student
// verifying in August) the following year's.
func AcademicYearEnd(now time.Time) time.Time {
	loc := almaty()
	t := now.In(loc)
	end := time.Date(t.Year(), time.September, 1, 0, 0, 0, 0, loc)
	if !t.Before(end) {
		end = end.AddDate(1, 0, 0)
	}
	if end.Sub(t) < 30*24*time.Hour {
		end = end.AddDate(1, 0, 0)
	}
	return end
}

func almaty() *time.Location {
	if loc, err := time.LoadLocation("Asia/Almaty"); err == nil {
		return loc
	}
	return time.FixedZone("Asia/Almaty", 5*3600)
}

// ---------- state ----------

// State is GET /api/me/verification.
type State struct {
	// none | pending | verified | expired | rejected
	Status        string     `json:"status"`
	Method        *string    `json:"method"`
	University    *string    `json:"university"`
	Email         *string    `json:"email,omitempty"` // masked
	VerifiedAt    *time.Time `json:"verifiedAt"`
	VerifiedUntil *time.Time `json:"verifiedUntil"`
	ExpiringSoon  bool       `json:"expiringSoon"`
	Reason        *string    `json:"reason"`
	HasPhoto      bool       `json:"hasPhoto"`
	RequestedAt   *time.Time `json:"requestedAt,omitempty"`
	// universities with a domain list, for the email and Google paths
	Domains map[string][]string `json:"domains"`
}

// q is what both pools and transactions can do.
type q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

// LoadState reads the user's latest verification.
func LoadState(ctx context.Context, tx q, userID int64) (State, error) {
	st := State{Status: "none", Domains: AllDomains()}
	var status, method, university string
	var email, reason, photo *string
	var verifiedAt, expiresAt *time.Time
	var created time.Time
	err := tx.QueryRow(ctx, `select status, method, university, email, reason, photo, verified_at, expires_at, created_at
		from student_verifications where user_id = $1 and status in ('pending', 'verified', 'rejected', 'revoked')
		order by (status in ('pending', 'verified')) desc, id desc limit 1`, userID).
		Scan(&status, &method, &university, &email, &reason, &photo, &verifiedAt, &expiresAt, &created)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	st.Method, st.University, st.Reason = &method, &university, reason
	st.HasPhoto = photo != nil
	if email != nil {
		m := maskEmail(*email)
		st.Email = &m
	}
	now := Now()
	switch status {
	case "verified":
		st.VerifiedAt, st.VerifiedUntil = verifiedAt, expiresAt
		if expiresAt.After(now) {
			st.Status = "verified"
			st.ExpiringSoon = expiresAt.Sub(now) <= 30*24*time.Hour
		} else {
			st.Status = "expired"
		}
	case "pending":
		st.Status, st.RequestedAt = "pending", &created
	default: // rejected, revoked
		st.Status = "rejected"
	}
	return st, nil
}

func maskEmail(e string) string {
	i := strings.LastIndexByte(e, '@')
	if i <= 0 {
		return "***"
	}
	local := []rune(e[:i])
	return string(local[0]) + "***" + e[i:]
}

// Status reports the badge for one user (false while the switch is off).
func Status(ctx context.Context, userID int64) (bool, *time.Time, error) {
	if !features.Enabled(Feature) {
		return false, nil, nil
	}
	var until *time.Time
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `select expires_at from student_verifications
			where user_id = $1 and status = 'verified' and expires_at > $2`, userID, Now()).Scan(&until)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	return until != nil, until, err
}

func init() {
	me.StudentStatus = Status
	me.RegisterExport("studentVerifications", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select id, method, status, university, email, photo is not null as had_photo, note, reason,
			verified_at, expires_at, decided_at, reminded_at, created_at from student_verifications where user_id = app_user_id() order by id`)
	})
	me.RegisterExport("cardScans", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select purpose, ref, verified, at from card_scans where user_id = app_user_id() order by id`)
	})
	me.RegisterDeleteHook(deletePhotos)
	cronrun.OnDaily(func(ctx context.Context, tx pgx.Tx) error {
		if !features.Enabled(Feature) {
			return nil
		}
		_, err := Remind(ctx, tx, Now())
		return err
	})
	auth.OnGoogleIdentity = googleIdentity
}

// Routes wires every verification and card endpoint behind FEATURE_VERIFY.
func Routes(mux httpx.Router) {
	h := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, features.RequireFunc(Feature, fn)) }
	h("GET /api/me/verification", auth.Need(getState))
	h("POST /api/me/verification/email", auth.Write(auth.Need(sendEmailCode)))
	h("POST /api/me/verification/email/confirm", auth.Write(auth.Need(confirmEmailCode)))
	h("POST /api/me/verification/request", auth.Write(auth.Need(createRequest)))
	h("POST /api/me/verification/request/photo", auth.Write(auth.Need(uploadPhoto)))
	h("DELETE /api/me/verification/request", auth.Write(auth.Need(cancelRequest)))
	h("GET /api/console/verifications", auth.Need(queue))
	h("GET /api/console/verifications/{id}/photo", auth.Need(servePhoto))
	h("POST /api/console/verifications/{id}", auth.Write(auth.Need(decide)))
	h("POST /api/console/verifications/{id}/revoke", auth.Write(auth.NeedRole(revoke, "admin")))
	h("GET /api/card/token", auth.Need(cardToken))
	h("POST /api/card/check", auth.Write(checkCard))
}

func fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("verify: %s: %v", what, err)
	httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
}

func pick(r *http.Request, m httpx.Msg) string {
	if httpx.Lang(r) == "ru" {
		return m.RU
	}
	return m.KK
}

func getState(w http.ResponseWriter, r *http.Request, u *auth.User) {
	writeState(w, r, u, http.StatusOK)
}

func writeState(w http.ResponseWriter, r *http.Request, u *auth.User, code int) {
	var st State
	err := db.WithUser(r.Context(), u.ID, func(tx pgx.Tx) error {
		var err error
		st, err = LoadState(r.Context(), tx, u.ID)
		return err
	})
	if err != nil {
		fail(w, r, "state", err)
		return
	}
	httpx.JSON(w, code, map[string]any{"verification": st, "mailEnabled": mailEnabled(), "googleLogin": auth.GoogleEnabled()})
}

// replaceLive retires the user's live rows (a new verification supersedes them) and returns photos to delete.
func replaceLive(ctx context.Context, tx pgx.Tx, userID int64) ([]string, error) {
	rows, err := tx.Query(ctx, `select photo from student_verifications where user_id = $1 and status = 'pending' and photo is not null for update`, userID)
	if err != nil {
		return nil, err
	}
	photos, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `update student_verifications set status = 'replaced', photo = null, decided_at = coalesce(decided_at, now())
		where user_id = $1 and status in ('pending', 'verified')`, userID)
	return photos, err
}

// markVerified inserts a verified row (replacing live ones) and returns photos to delete.
func markVerified(ctx context.Context, tx pgx.Tx, userID int64, method, university string, email, googleSub *string, now time.Time) ([]string, time.Time, error) {
	photos, err := replaceLive(ctx, tx, userID)
	if err != nil {
		return nil, time.Time{}, err
	}
	exp := AcademicYearEnd(now)
	_, err = tx.Exec(ctx, `insert into student_verifications (user_id, method, status, university, email, google_sub, verified_at, expires_at, decided_at)
		values ($1, $2, 'verified', $3, $4, $5, $6, $7, $6)`, userID, method, university, email, googleSub, now, exp)
	if err != nil {
		return nil, time.Time{}, err
	}
	_, err = tx.Exec(ctx, `insert into audit_log (actor_id, action, target_id, reason, meta) values ($1, 'student_verified', $1, null, jsonb_build_object('method', $2::text))`, userID, method)
	return photos, exp, err
}
