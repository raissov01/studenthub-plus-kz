package verify

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
)

// googleIdentity is auth.OnGoogleIdentity: a Google sign-in or link whose ID token was fully verified
// (signature, iss, aud, exp, nonce, email_verified = true). The hd claim comes only from that token, never
// from the client. hd (the Workspace domain) wins; without it the verified email's domain counts. The
// university is the one whose list holds the domain, so a token of another university's Workspace maps to
// that university only. Each later sign-in with the same Google account renews the verification to the
// current academic year's end; after an unlink nothing renews it and it simply runs out at expires_at.
func googleIdentity(ctx context.Context, tx pgx.Tx, userID int64, g auth.GoogleIdentity) error {
	if !features.Enabled(Feature) || !g.EmailVerified || g.Sub == "" {
		return nil
	}
	host := g.HD
	if host == "" {
		host = EmailDomain(g.Email)
	}
	university := UniversityForDomain(host)
	if university == "" {
		return nil
	}
	// hd and the email must agree when both exist (an hd of one university with a mailbox elsewhere is odd)
	if g.HD != "" && UniversityForDomain(EmailDomain(g.Email)) != university {
		return nil
	}
	now := Now()
	var id int64
	var sub *string
	var uni string
	var exp time.Time
	err := tx.QueryRow(ctx, `select id, google_sub, university, expires_at from student_verifications
		where user_id = $1 and status = 'verified' and method = 'google_workspace' for update`, userID).Scan(&id, &sub, &uni, &exp)
	switch {
	case err == nil && sub != nil && *sub == g.Sub && uni == university:
		if next := AcademicYearEnd(now); next.After(exp) {
			_, err = tx.Exec(ctx, `update student_verifications set expires_at = $2, verified_at = $3, reminded_at = null where id = $1`, id, next, now)
		}
		return err
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	email := g.Email
	photos, _, err := markVerified(ctx, tx, userID, "google_workspace", university, &email, &g.Sub, now)
	if err == nil {
		removePhotos(photos)
	}
	return err
}
