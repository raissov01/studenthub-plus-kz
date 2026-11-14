package server

import (
	"context"
	"log"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/groups"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/verify"
)

// Starosta as verifier (docs/VERIFY.md, docs/groups.md): a verified starosta confirms the pending manual requests
// of their own group's members (same university), at most verify.StarostaQuota per semester, audited, revocable by
// admins. Off with FEATURE_GROUPS or FEATURE_VERIFY.
func init() {
	verify.ExtraReviewer = func(ctx context.Context, reviewer *auth.User, studentID int64) bool {
		if !features.Enabled("groups") || !features.Enabled(verify.Feature) {
			return false
		}
		ok, err := groups.StarostaCanVerify(ctx, reviewer.ID, studentID)
		if err != nil {
			log.Printf("glue: starosta verifier %d → %d: %v", reviewer.ID, studentID, err)
		}
		return ok && err == nil
	}
	groups.VerifyQuota = func(ctx context.Context, reviewerID int64) (int, int, error) {
		if !features.Enabled(verify.Feature) {
			return 0, 0, nil // limit 0: the starosta queue answers like an unknown route
		}
		var used int
		err := db.Tx(ctx, func(tx pgx.Tx) error {
			var err error
			used, err = verify.StarostaUsed(ctx, tx, reviewerID, verify.Now())
			return err
		})
		return used, verify.StarostaQuota, err
	}
}
