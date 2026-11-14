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
// Nil here: admins and the university's staff review. Wired in internal/server (glue_verify_starosta.go): a verified
// starosta for the members of their own group whose request names the group's university. A decision through it
// is recorded with method 'starosta', counts against StarostaQuota and never shows the student-ID photo.
var ExtraReviewer func(ctx context.Context, reviewer *auth.User, studentID int64) bool

// StarostaQuota is how many students one starosta may confirm per semester (SemesterStart).
var StarostaQuota = 60

// SemesterStart is the start of the semester now falls in (Almaty): 1 September for September–January,
// 1 February for February–August.
func SemesterStart(now time.Time) time.Time {
	l := now.In(almaty())
	y := l.Year()
	switch {
	case l.Month() >= time.September:
		return time.Date(y, time.September, 1, 0, 0, 0, 0, almaty())
	case l.Month() == time.January:
		return time.Date(y-1, time.September, 1, 0, 0, 0, 0, almaty())
	}
	return time.Date(y, time.February, 1, 0, 0, 0, 0, almaty())
}

// StarostaUsed counts the confirmations a starosta made this semester (revoked ones included, so revoking does
// not hand the slot back).
func StarostaUsed(ctx context.Context, tx pgx.Tx, reviewerID int64, now time.Time) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `select count(*) from student_verifications where method = 'starosta' and reviewer_id = $1
		and verified_at >= $2`, reviewerID, SemesterStart(now)).Scan(&n)
	return n, err
}

var (
	MsgQuota   = httpx.Msg{KK: "Осы семестрдегі растау лимиті таусылды (60). Деканатқа жүгініңіз.", RU: "Лимит подтверждений на этот семестр исчерпан (60). Обратитесь в деканат."}
	MsgRevoked = httpx.Msg{KK: "Тек расталған мәртебені қайтарып алуға болады.", RU: "Отозвать можно только подтверждённый статус."}
)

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
	// Method: manual (console) or starosta (confirmed by the student's group starosta, revocable by admins)
	Method   string  `json:"method"`
	Reviewer *string `json:"reviewer"`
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
				v.photo is not null, v.reason, v.created_at, v.method, rv.name
			from student_verifications v join users u on u.id = v.user_id and u.deleted_at is null
			left join users rv on rv.id = v.reviewer_id
			where v.method in ('manual', 'starosta') and v.status = $1 and ($2 = '' or v.university = $2)
			order by case when $1 = 'pending' then v.created_at end asc, v.id desc limit 200`, status, scope)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var it QueueItem
			if err := rows.Scan(&it.ID, &it.Status, &it.University, &it.Name, &it.Faculty, &it.Course, &it.Note, &it.HasPhoto, &it.Reason, &it.CreatedAt, &it.Method, &it.Reviewer); err != nil {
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
	sql := `select user_id, status, university, photo from student_verifications where id = $1 and method in ('manual', 'starosta')`
	if lock {
		sql += " for update"
	}
	err := tx.QueryRow(ctx, sql, id).Scan(&rr.userID, &rr.status, &rr.university, &rr.photo)
	return rr, err
}

// canReview: the reviewer's scope covers the request, and it is not their own.
func canReview(ctx context.Context, u *auth.User, rr reqRow, scope string, scoped bool) bool {
	return inScope(rr, scope, scoped) || viaExtra(ctx, u, rr)
}

func inScope(rr reqRow, scope string, scoped bool) bool {
	return scoped && (scope == "" || scope == rr.university)
}

func viaExtra(ctx context.Context, u *auth.User, rr reqRow) bool {
	return ExtraReviewer != nil && rr.userID != u.ID && ExtraReviewer(ctx, u, rr.userID)
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

// servePhoto: GET /api/console/verifications/{id}/photo — the reviewer only, never cached.
func servePhoto(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	// the console reviewers only: a starosta (ExtraReviewer) never sees the student-ID photo
	scope, scoped, err := reviewerScope(ctx, u)
	if err != nil {
		fail(w, r, "scope", err)
		return
	}
	if !scoped {
		httpx.Error(w, r, http.StatusForbidden, "forbidden", httpx.MsgForbid)
		return
	}
	id, ok := pathID(r)
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNotFound)
		return
	}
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
	// the student-ID photo is for the dean's office / admins only, never for a starosta (a classmate)
	if !inScope(rr, scope, scoped) || rr.userID == u.ID {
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
	errForbid, errOwn, errDecided, errQuota := errors.New("forbid"), errors.New("own"), errors.New("decided"), errors.New("quota")
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if rr, err = loadRequest(ctx, tx, id, true); err != nil {
			return err
		}
		if rr.userID == u.ID {
			return errOwn
		}
		starosta := false
		if !inScope(rr, scope, scoped) {
			if !viaExtra(ctx, u, rr) {
				return errForbid
			}
			starosta = true
		}
		if rr.status != "pending" {
			return errDecided
		}
		method := "manual"
		if starosta && *body.Approve {
			// one starosta's confirmations are serialized, so two parallel approvals cannot pass the quota together
			if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended('verify:starosta:' || $1::text, 0))`, u.ID); err != nil {
				return err
			}
			used, err := StarostaUsed(ctx, tx, u.ID, now)
			if err != nil {
				return err
			}
			if used >= StarostaQuota {
				return errQuota
			}
			method = "starosta"
		}
		if *body.Approve {
			exp = AcademicYearEnd(now)
			_, err = tx.Exec(ctx, `update student_verifications set status = 'verified', photo = null, reviewer_id = $2,
				reason = nullif($3, ''), verified_at = $4, expires_at = $5, decided_at = $4, method = $6 where id = $1`, id, u.ID, reason, now, exp, method)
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
		if starosta {
			action = strings.Replace(action, "student_verify_", "student_verify_starosta_", 1)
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
	case errors.Is(err, errQuota):
		httpx.Error(w, r, http.StatusTooManyRequests, "starosta_quota", MsgQuota)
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

var (
	textRevokedKK = "Студент мәртебеңізді растау кері қайтарылды. Себебі: %s. Профильде басқа жолмен қайта растауға болады."
	textRevokedRU = "Подтверждение вашего статуса студента отозвано. Причина: %s. Подтвердить заново можно в профиле."
)

// revoke: POST /api/console/verifications/{id}/revoke {reason} — an admin withdraws a verified status (for instance
// a starosta's confirmation that turned out wrong). Audited; the student is told why.
func revoke(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	id, ok := pathID(r)
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNotFound)
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if err := httpx.Decode(r, &body, 2<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	reason, okReason := cleanNote(body.Reason, 300)
	if !okReason || reason == "" {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_reason", MsgReason)
		return
	}
	var student int64
	var status, method string
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `select user_id, status, method from student_verifications where id = $1 for update`, id).Scan(&student, &status, &method); err != nil {
			return err
		}
		if status != "verified" {
			return nil
		}
		if _, err := tx.Exec(ctx, `update student_verifications set status = 'revoked', reason = $2, decided_at = $3 where id = $1`, id, reason, Now()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `insert into audit_log (actor_id, action, target_id, reason, meta) values ($1, 'student_verify_revoke', $2, $3,
			jsonb_build_object('verification', $4::bigint, 'method', $5::text))`, u.ID, student, reason, id, method)
		return err
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Error(w, r, http.StatusNotFound, "not_found", MsgNotFound)
		return
	case err != nil:
		fail(w, r, "revoke", err)
		return
	case status != "verified":
		httpx.Error(w, r, http.StatusConflict, "not_verified", MsgRevoked)
		return
	}
	text := fmt.Sprintf(textRevokedKK, reason)
	if userLang(ctx, student) == "ru" {
		text = fmt.Sprintf(textRevokedRU, reason)
	}
	if err := Notify(ctx, student, "verify-revoke:"+strconv.FormatInt(id, 10), text); err != nil {
		log.Printf("verify: notify revoke %d: %v", id, err)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "status": "revoked"})
}
