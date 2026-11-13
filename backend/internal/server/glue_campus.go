package server

// Campus feed (FEATURE_CAMPUS) — the verified-student gate.
//
// community.CampusVerifier is the only hook. Until the verification branch (studentVerified) is
// merged it stays nil, which means «unverified» for everyone: with CAMPUS_REQUIRE_VERIFIED=true
// (default) the feed is read-only; CAMPUS_REQUIRE_VERIFIED=false lets every member write (dev, pilot).
//
// At merge, wire it here, e.g.:
//
//	func init() {
//		community.CampusVerifier = community.VerifierFunc(func(ctx context.Context, userID int64) (bool, error) {
//			return verify.StudentVerified(ctx, userID) // the verification package's check
//		})
//	}
