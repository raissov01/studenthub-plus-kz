package verify

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/market"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
)

var (
	MsgPending    = httpx.Msg{KK: "Өтінішіңіз қаралуда.", RU: "Ваша заявка уже на рассмотрении."}
	MsgVerified   = httpx.Msg{KK: "Сіз әлдеқашан расталғансыз.", RU: "Вы уже подтверждены."}
	MsgNoRequest  = httpx.Msg{KK: "Қаралып жатқан өтініш жоқ.", RU: "Нет заявки на рассмотрении."}
	MsgPhoto      = httpx.Msg{KK: "Фото ашылмады. JPEG, PNG не WebP, 600 КБ дейін жіберіңіз.", RU: "Фото не открылось. Пришлите JPEG, PNG или WebP до 600 КБ."}
	MsgReason     = httpx.Msg{KK: "Бас тарту себебін жазыңыз (300 таңбаға дейін).", RU: "Укажите причину отказа (до 300 символов)."}
	MsgNote       = httpx.Msg{KK: "Түсініктеме 300 таңбадан аспайды.", RU: "Комментарий — не больше 300 символов."}
	MsgNotFound   = httpx.Msg{KK: "Өтініш табылмады.", RU: "Заявка не найдена."}
	MsgDecided    = httpx.Msg{KK: "Бұл өтініш бойынша шешім қабылданған.", RU: "По этой заявке уже есть решение."}
	MsgOwnRequest = httpx.Msg{KK: "Өз өтінішіңізді қарай алмайсыз.", RU: "Нельзя рассматривать собственную заявку."}
)

// ExtraReviewer lets another feature (a group's starosta, spec 01) approve requests of its own students.
// Nil here: admins and the university's staff review.
var ExtraReviewer func(ctx context.Context, reviewer *auth.User, studentID int64) bool

var photoRe = regexp.MustCompile(`^[0-9a-f]{32}\.jpg$`)

// PhotoDir holds student-ID photos: $UPLOAD_DIR/verify, never served publicly.
func PhotoDir() string { return filepath.Join(config.Str("UPLOAD_DIR", "./uploads"), "verify") }

func removePhotos(names []string) {
	for _, n := range names {
		if !photoRe.MatchString(n) {
			continue
		}
		if err := os.Remove(filepath.Join(PhotoDir(), n)); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("verify: remove photo %s: %v", n, err)
		}
	}
}

func deletePhotos(ctx context.Context, tx pgx.Tx, userID int64) error {
	rows, err := tx.Query(ctx, `select photo from student_verifications where user_id = $1 and photo is not null`, userID)
	if err != nil {
		return err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, n := range names {
		if !photoRe.MatchString(n) {
			return fmt.Errorf("invalid verification photo name")
		}
		if err := os.Remove(filepath.Join(PhotoDir(), n)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("delete verification photo: %w", err)
		}
	}
	return nil
}

func cleanNote(s string, max int) (string, bool) {
	s = strings.TrimSpace(s)
	return s, len([]rune(s)) <= max && !strings.ContainsRune(s, 0)
}

// createRequest: POST /api/me/verification/request {university?, note?} — asks the university's staff /
// an admin to confirm. University defaults to the profile's.
func createRequest(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if u.NeedsConsent() {
		httpx.Error(w, r, http.StatusForbidden, "consent_required", me.MsgConsent)
		return
	}
	var body struct {
		University string `json:"university"`
		Note       string `json:"note"`
	}
	if err := httpx.Decode(r, &body, 4<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	university := strings.TrimSpace(body.University)
	if university == "" && u.University != nil {
		university = strings.TrimSpace(*u.University)
	}
	if university == "" || len([]rune(university)) > 120 {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_university", MsgUniversity)
		return
	}
	note, ok := cleanNote(body.Note, 300)
	if !ok {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_note", MsgNote)
		return
	}
	if limited(w, r, "sv:req:u:"+strconv.FormatInt(u.ID, 10), 5, 24*time.Hour) {
		return
	}
	ctx := r.Context()
	errLive := errors.New("live")
	var status string
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `select case when status = 'verified' and expires_at <= $2 then 'expired' else status end
			from student_verifications where user_id = $1 and status in ('pending', 'verified')`, u.ID, Now()).Scan(&status)
		switch {
		case err == nil && status != "expired":
			return errLive
		case err == nil:
			if _, err := tx.Exec(ctx, `update student_verifications set status = 'replaced' where user_id = $1 and status = 'verified'`, u.ID); err != nil {
				return err
			}
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		_, err = tx.Exec(ctx, `insert into student_verifications (user_id, method, status, university, note) values ($1, 'manual', 'pending', $2, nullif($3, ''))`,
			u.ID, university, note)
		return err
	})
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, errLive) && status == "pending", errors.As(err, &pgErr) && pgErr.Code == "23505":
		httpx.Error(w, r, http.StatusConflict, "already_pending", MsgPending)
		return
	case errors.Is(err, errLive):
		httpx.Error(w, r, http.StatusConflict, "already_verified", MsgVerified)
		return
	case err != nil:
		fail(w, r, "request", err)
		return
	}
	writeState(w, r, u, http.StatusCreated)
}

// readPhoto accepts multipart/form-data (field "photo") or the raw image body, at most limit bytes.
func readPhoto(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, limit+64<<10)
	mt, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	var src io.Reader = r.Body
	if mt == "multipart/form-data" {
		mr, err := r.MultipartReader()
		if err != nil || params["boundary"] == "" {
			return nil, false
		}
		for {
			part, err := mr.NextPart()
			if err != nil {
				return nil, false
			}
			if part.FormName() == "photo" {
				src = part
				break
			}
			part.Close()
		}
	}
	data, err := io.ReadAll(io.LimitReader(src, limit+1))
	if err != nil || int64(len(data)) > limit || len(data) == 0 {
		return nil, false
	}
	return data, true
}

// uploadPhoto: POST /api/me/verification/request/photo — attaches (or replaces) the student-ID photo of
// the pending request. Re-encoded as JPEG (all metadata dropped), private, deleted after the decision.
func uploadPhoto(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if limited(w, r, "sv:photo:u:"+strconv.FormatInt(u.ID, 10), 10, time.Hour) {
		return
	}
	data, ok := readPhoto(w, r, int64(config.Int("MARKET_PHOTO_MAX_KB", 600))<<10)
	if !ok {
		httpx.Error(w, r, http.StatusBadRequest, "photo_invalid", MsgPhoto)
		return
	}
	ctx := r.Context()
	out, _, _, err := market.Process(ctx, data)
	if err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "photo_invalid", MsgPhoto)
		return
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		fail(w, r, "photo name", err)
		return
	}
	name := hex.EncodeToString(b[:]) + ".jpg"
	if err := os.MkdirAll(PhotoDir(), 0o750); err != nil {
		fail(w, r, "photo dir", err)
		return
	}
	if err := os.WriteFile(filepath.Join(PhotoDir(), name), out, 0o600); err != nil {
		fail(w, r, "photo save", err)
		return
	}
	var old *string
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `select id, photo from student_verifications where user_id = $1 and status = 'pending' for update`, u.ID).Scan(&id, &old)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `update student_verifications set photo = $2 where id = $1`, id, name)
		return err
	})
	if err != nil {
		removePhotos([]string{name})
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.Error(w, r, http.StatusNotFound, "no_request", MsgNoRequest)
			return
		}
		fail(w, r, "photo attach", err)
		return
	}
	if old != nil {
		removePhotos([]string{*old})
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"ok": true})
}

// cancelRequest: DELETE /api/me/verification/request — withdraws the pending request and its photo.
func cancelRequest(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	var photo *string
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `with old as (select id, photo from student_verifications where user_id = $1 and status = 'pending' for update)
			delete from student_verifications s using old where s.id = old.id returning old.photo`, u.ID).Scan(&photo)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, r, http.StatusNotFound, "no_request", MsgNoRequest)
		return
	}
	if err != nil {
		fail(w, r, "cancel", err)
		return
	}
	if photo != nil {
		removePhotos([]string{*photo})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------- console queue ----------

// reviewerScope: "" = every university (admin); a name = the bound university of a university_staff
// account. ok is false for anyone else.
func reviewerScope(ctx context.Context, u *auth.User) (string, bool, error) {
	if u.Role == "admin" {
		return "", true, nil
	}
	if u.Role != "university_staff" {
		return "", false, nil
	}
	var univ string
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select s.university from university_staff s join users u on u.id = s.user_id
			and u.deleted_at is null and u.role = 'university_staff' where s.user_id = $1`, u.ID).Scan(&univ)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return univ, err == nil && univ != "", err
}

// reviewer answers 403 (and false) unless u may review some requests at all.
func reviewer(w http.ResponseWriter, r *http.Request, u *auth.User) (string, bool, bool) {
	scope, scoped, err := reviewerScope(r.Context(), u)
	if err != nil {
		fail(w, r, "scope", err)
		return "", false, false
	}
	if !scoped && ExtraReviewer == nil {
		httpx.Error(w, r, http.StatusForbidden, "forbidden", httpx.MsgForbid)
		return "", false, false
	}
	return scope, scoped, true
}

// QueueItem is one request in the console queue: what a reviewer needs to recognise the student.
type QueueItem struct {
	ID         int64     `json:"id"`
	Status     string    `json:"status"`
	University string    `json:"university"`
	Name       string    `json:"name"`
	Faculty    *string   `json:"faculty"`
	Course     *int16    `json:"course"`
	Note       *string   `json:"note"`
	HasPhoto   bool      `json:"hasPhoto"`
	PhotoURL   *string   `json:"photoUrl"`
	Reason     *string   `json:"reason"`
	CreatedAt  time.Time `json:"createdAt"`
}

// queue: GET /api/console/verifications?status=pending|verified|rejected — admin (all) or university staff
// (their university).
func queue(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	scope, ok, err := reviewerScope(ctx, u)
	if err != nil {
		fail(w, r, "scope", err)
		return
	}
	if !ok {
		httpx.Error(w, r, http.StatusForbidden, "forbidden", httpx.MsgForbid)
		return
	}
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "pending"
	}
	if status != "pending" && status != "verified" && status != "rejected" {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	out := []QueueItem{}
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select v.id, v.status, v.university, coalesce(u.name, ''), u.faculty, u.course, v.note,
				v.photo is not null, v.reason, v.created_at
			from student_verifications v join users u on u.id = v.user_id and u.deleted_at is null
			where v.method = 'manual' and v.status = $1 and ($2 = '' or v.university = $2)
			order by case when $1 = 'pending' then v.created_at end asc, v.id desc limit 200`, status, scope)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var it QueueItem
			if err := rows.Scan(&it.ID, &it.Status, &it.University, &it.Name, &it.Faculty, &it.Course, &it.Note, &it.HasPhoto, &it.Reason, &it.CreatedAt); err != nil {
				return err
			}
			if it.HasPhoto {
				p := "/api/console/verifications/" + strconv.FormatInt(it.ID, 10) + "/photo"
				it.PhotoURL = &p
			}
			out = append(out, it)
		}
		return rows.Err()
	})
	if err != nil {
		fail(w, r, "queue", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out, "scope": scope})
}

type reqRow struct {
	userID     int64
	status     string
	university string
	photo      *string
}

func loadRequest(ctx context.Context, tx pgx.Tx, id int64, lock bool) (reqRow, error) {
	var rr reqRow
	sql := `select user_id, status, university, photo from student_verifications where id = $1 and method = 'manual'`
	if lock {
		sql += " for update"
	}
	err := tx.QueryRow(ctx, sql, id).Scan(&rr.userID, &rr.status, &rr.university, &rr.photo)
	return rr, err
}

// canReview: the reviewer's scope covers the request, and it is not their own.
func canReview(ctx context.Context, u *auth.User, rr reqRow, scope string, scoped bool) bool {
	if scoped && (scope == "" || scope == rr.university) {
		return true
	}
	return ExtraReviewer != nil && ExtraReviewer(ctx, u, rr.userID)
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

// servePhoto: GET /api/console/verifications/{id}/photo — the reviewer only, never cached.
func servePhoto(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	scope, scoped, ok := reviewer(w, r, u)
	if !ok {
		return
	}
	id, ok := pathID(r)
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNotFound)
		return
	}
	var err error
	var rr reqRow
	err = db.Tx(ctx, func(tx pgx.Tx) error { rr, err = loadRequest(ctx, tx, id, false); return err })
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (rr.photo == nil || !photoRe.MatchString(*rr.photo))) {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNotFound)
		return
	}
	if err != nil {
		fail(w, r, "photo", err)
		return
	}
	if !canReview(ctx, u, rr, scope, scoped) || rr.userID == u.ID {
		httpx.Error(w, r, http.StatusForbidden, "forbidden", httpx.MsgForbid)
		return
	}
	data, err := os.ReadFile(filepath.Join(PhotoDir(), *rr.photo))
	if err != nil {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNotFound)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	_, _ = w.Write(data)
}

var (
	textApprovedKK = "Студент мәртебеңіз расталды (%s, %s дейін). Енді профиліңізде «Расталған» белгісі көрінеді."
	textApprovedRU = "Ваш статус студента подтверждён (%s, до %s). Теперь в профиле видна отметка «Подтверждён»."
	textRejectedKK = "Студент мәртебесін растау өтініші қабылданбады. Себебі: %s. Профильде қайта жіберуге болады."
	textRejectedRU = "Заявка на подтверждение статуса студента отклонена. Причина: %s. Её можно отправить заново в профиле."
)

func userLang(ctx context.Context, userID int64) string {
	lang := "kk"
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select lang from users where id = $1`, userID).Scan(&lang)
	})
	return lang
}

// Notify delivers decisions and reminders; tests replace it.
var Notify = func(ctx context.Context, userID int64, key, text string) error {
	_, err := notify.Send(ctx, userID, notify.CatModeration, text, notify.Opts{Key: key, Link: "/profile?verify=1"})
	return err
}

// decide: POST /api/console/verifications/{id} {approve, reason}. The photo is deleted either way.
func decide(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	scope, scoped, ok := reviewer(w, r, u)
	if !ok {
		return
	}
	id, ok := pathID(r)
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNotFound)
		return
	}
	var body struct {
		Approve *bool  `json:"approve"`
		Reason  string `json:"reason"`
	}
	if err := httpx.Decode(r, &body, 2<<10); err != nil || body.Approve == nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	reason, okReason := cleanNote(body.Reason, 300)
	if !okReason || (!*body.Approve && reason == "") {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_reason", MsgReason)
		return
	}
	var err error
	now := Now()
	var rr reqRow
	var exp time.Time
	errForbid, errOwn, errDecided := errors.New("forbid"), errors.New("own"), errors.New("decided")
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if rr, err = loadRequest(ctx, tx, id, true); err != nil {
			return err
		}
		if !canReview(ctx, u, rr, scope, scoped) {
			return errForbid
		}
		if rr.userID == u.ID {
			return errOwn
		}
		if rr.status != "pending" {
			return errDecided
		}
		if *body.Approve {
			exp = AcademicYearEnd(now)
			_, err = tx.Exec(ctx, `update student_verifications set status = 'verified', photo = null, reviewer_id = $2,
				reason = nullif($3, ''), verified_at = $4, expires_at = $5, decided_at = $4 where id = $1`, id, u.ID, reason, now, exp)
		} else {
			_, err = tx.Exec(ctx, `update student_verifications set status = 'rejected', photo = null, reviewer_id = $2,
				reason = $3, decided_at = $4 where id = $1`, id, u.ID, reason, now)
		}
		if err != nil {
			return err
		}
		action := "student_verify_reject"
		if *body.Approve {
			action = "student_verify_approve"
		}
		_, err = tx.Exec(ctx, `insert into audit_log (actor_id, action, target_id, reason, meta) values ($1, $2, $3, nullif($4, ''), jsonb_build_object('verification', $5::bigint))`,
			u.ID, action, rr.userID, reason, id)
		return err
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNotFound)
		return
	case errors.Is(err, errForbid):
		httpx.Error(w, r, http.StatusForbidden, "forbidden", httpx.MsgForbid)
		return
	case errors.Is(err, errOwn):
		httpx.Error(w, r, http.StatusForbidden, "own_request", MsgOwnRequest)
		return
	case errors.Is(err, errDecided):
		httpx.Error(w, r, http.StatusConflict, "already_decided", MsgDecided)
		return
	case err != nil:
		fail(w, r, "decide", err)
		return
	}
	if rr.photo != nil {
		removePhotos([]string{*rr.photo})
	}
	lang := userLang(ctx, rr.userID)
	var text string
	switch {
	case *body.Approve && lang == "ru":
		text = fmt.Sprintf(textApprovedRU, rr.university, exp.In(almaty()).Format("02.01.2006"))
	case *body.Approve:
		text = fmt.Sprintf(textApprovedKK, rr.university, exp.In(almaty()).Format("02.01.2006"))
	case lang == "ru":
		text = fmt.Sprintf(textRejectedRU, reason)
	default:
		text = fmt.Sprintf(textRejectedKK, reason)
	}
	if err := Notify(ctx, rr.userID, "verify-decision:"+strconv.FormatInt(id, 10), text); err != nil {
		log.Printf("verify: notify decision %d: %v", id, err)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "status": map[bool]string{true: "verified", false: "rejected"}[*body.Approve]})
}
