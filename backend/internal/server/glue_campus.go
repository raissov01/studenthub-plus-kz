package server

import (
	"context"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/community"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/verify"
)

// Campus feed (FEATURE_CAMPUS) — the verified-student gate: writes (post, answer, vote) need a live
// student verification (internal/verify). CAMPUS_REQUIRE_VERIFIED=false still lets every member
// write (dev, pilot).
func init() {
	community.CampusVerifier = community.VerifierFunc(func(ctx context.Context, userID int64) (bool, error) {
		ok, _, err := verify.Status(ctx, userID)
		return ok, err
	})
}
