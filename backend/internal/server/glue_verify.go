package server

import (
	"context"
	"strconv"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/events"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/verify"
)

// Verify × events: an organizer may check a student in by scanning the student card QR (POST
// /api/events/{id}/checkin/manual {"card": "sc..."}) while FEATURE_VERIFY is on. The scan is logged in
// card_scans (purpose event).
func init() {
	events.CardUser = func(ctx context.Context, token string, eventID, scanner int64) (int64, bool, error) {
		if !features.Enabled(verify.Feature) {
			return 0, false, nil
		}
		res, uid, err := verify.Check(ctx, token, "event", strconv.FormatInt(eventID, 10), &scanner)
		if err != nil || res.Result != "valid" {
			return 0, false, err
		}
		return uid, true, nil
	}
}
