package groups

// Starosta as verifier (spec 01 × internal/verify): a group's starosta who is a verified student of the group's
// university may confirm the pending manual verification requests of their group's members that name the same
// university. The decision goes through POST /api/console/verifications/{id} (internal/verify, ExtraReviewer wired
// in internal/server/glue_verify_starosta.go), which records method 'starosta', counts the quota and writes the
// audit log. The starosta never sees the student-ID photo.

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// VerifyQuota reports a starosta's confirmations this semester and the limit; wired to internal/verify in
// internal/server. Nil, or a limit of 0 (FEATURE_VERIFY off): the queue answers like an unknown route.
var VerifyQuota func(ctx context.Context, reviewerID int64) (used, limit int, err error)

// StarostaCanVerify: reviewer is the starosta of a group where student is a member, the reviewer holds a live
// verification for that group's university, and the student's pending manual request names the same university.
func StarostaCanVerify(ctx context.Context, reviewerID, studentID int64) (bool, error) {
	if reviewerID == studentID {
		return false, nil
	}
	ok := false
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select exists (
			select 1 from study_group_members s
			join study_groups g on g.id = s.group_id
			join study_group_members m on m.group_id = g.id and m.user_id = $2 and m.role = 'member'
			join student_verifications rv on rv.user_id = $1 and rv.status = 'verified' and rv.expires_at > now() and rv.university = g.university
			join student_verifications sv on sv.user_id = $2 and sv.status = 'pending' and sv.method = 'manual' and sv.university = g.university
			where s.user_id = $1 and s.role = 'starosta')`, reviewerID, studentID).Scan(&ok)
	})
	return ok, err
}

// VerifyRequest is a member's pending request as the starosta sees it: name, note and when (no photo).
type VerifyRequest struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	Name      *string   `json:"name"`
	Note      *string   `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

// verifyRequests: GET /api/groups/{id}/verifications — the starosta: whether they may confirm at all (verified
// for the group's university), the quota and the members' pending requests.
func verifyRequests(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if VerifyQuota == nil {
		httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
		return
	}
	ctx := r.Context()
	gid, ok := pathInt(r, "id")
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNoGroup)
		return
	}
	var university string
	answered, err := starosta(w, r, u, gid, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select university from study_groups where id = $1`, gid).Scan(&university)
	})
	if answered {
		return
	}
	if err != nil {
		fail(w, r, "verify requests", err)
		return
	}
	out := struct {
		CanVerify bool            `json:"can_verify"`
		Used      int             `json:"used"`
		Limit     int             `json:"limit"`
		Requests  []VerifyRequest `json:"requests"`
	}{Requests: []VerifyRequest{}}
	out.Used, out.Limit, err = VerifyQuota(ctx, u.ID)
	if err == nil && out.Limit == 0 {
		httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
		return
	}
	if err == nil {
		// the names and requests of other students are read by the server after the starosta check above
		err = db.Tx(ctx, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `select exists (select 1 from student_verifications where user_id = $1 and status = 'verified'
				and expires_at > now() and university = $2)`, u.ID, university).Scan(&out.CanVerify); err != nil {
				return err
			}
			if !out.CanVerify {
				return nil
			}
			rows, err := tx.Query(ctx, `select v.id, v.user_id, u.name, v.note, v.created_at from student_verifications v
				join study_group_members m on m.user_id = v.user_id and m.group_id = $1 and m.role = 'member'
				join users u on u.id = v.user_id and u.deleted_at is null
				where v.status = 'pending' and v.method = 'manual' and v.university = $2 order by v.created_at limit 300`, gid, university)
			if err != nil {
				return err
			}
			out.Requests, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (VerifyRequest, error) {
				var x VerifyRequest
				err := r.Scan(&x.ID, &x.UserID, &x.Name, &x.Note, &x.CreatedAt)
				return x, err
			})
			return err
		})
	}
	if err != nil {
		fail(w, r, "verify requests", err)
		return
	}
	if out.Requests == nil {
		out.Requests = []VerifyRequest{}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.JSON(w, http.StatusOK, out)
}
