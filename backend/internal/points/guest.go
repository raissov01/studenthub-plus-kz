package points

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
)

// Guest XP («endowed progress», frontend lib/guestxp.ts): a signed-out student earns a little XP on the device for the
// first useful actions. After sign-in the device sends the action names once; the server decides the XP from its own
// table, pays an account at most once (unique xp_events row guest_claim/guest/once), never more than GuestCap and
// never coins, and only while the account is young (GuestClaimWindow) — an old account was never a guest.

// GuestXP is what each first action is worth. The device shows the same table but its numbers are never trusted.
var GuestXP = map[string]int{"class": 10, "task": 10, "save": 10, "quiz": 15}

const (
	GuestCap         = 100
	GuestClaimWindow = 30 * 24 * time.Hour
	maxGuestActions  = 8
)

// GuestAmount sums the known actions (each counted once) and caps the total. Unknown names are an error, so a
// tampered request is refused rather than half-paid.
func GuestAmount(actions []string) (int, bool) {
	if len(actions) == 0 || len(actions) > maxGuestActions {
		return 0, false
	}
	seen := map[string]bool{}
	sum := 0
	for _, a := range actions {
		xp, ok := GuestXP[a]
		if !ok {
			return 0, false
		}
		if seen[a] {
			continue
		}
		seen[a] = true
		sum += xp
	}
	return min(sum, GuestCap), sum > 0
}

// POST /api/points/guest {"key": "<idempotency key>", "actions": ["class", "save"]}
func guestClaim(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if !consented(w, r, u) || limited(w, r, "guest", u, "POINTS_GUEST_PER_HOUR", 5, time.Hour) {
		return
	}
	var body struct {
		Key     string   `json:"key"`
		Actions []string `json:"actions"`
	}
	if err := httpx.Decode(r, &body, 1<<10); err != nil || !reKey.MatchString(body.Key) {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	xp, ok := GuestAmount(body.Actions)
	if !ok {
		httpx.Error(w, r, http.StatusBadRequest, "bad_claim", MsgBadClaim)
		return
	}
	if Now().Sub(u.CreatedAt) > GuestClaimWindow {
		httpx.Error(w, r, http.StatusConflict, "guest_claim_closed", MsgGuestOld)
		return
	}
	a, err := grantNow(r.Context(), Earn{UserID: u.ID, Reason: ReasonGuestClaim, RefType: "guest", RefID: "once", XP: xp, Coins: -1})
	if err != nil {
		fail(w, r, "guest", err)
		return
	}
	awardReply(w, r, u, a)
}

// profileReady: the «3 қадам» checklist as the server sees it — a university, a faculty and a course on the
// account, and a live student verification or a linked Telegram.
func profileReady(ctx context.Context, u *auth.User) (bool, error) {
	if u.University == nil || strings.TrimSpace(*u.University) == "" || u.Faculty == nil || strings.TrimSpace(*u.Faculty) == "" || u.Course == nil || *u.Course <= 0 {
		return false, nil
	}
	if u.TelegramID != nil {
		return true, nil
	}
	if me.StudentStatus == nil {
		return false, nil
	}
	ok, _, err := me.StudentStatus(ctx, u.ID)
	return ok, err
}
