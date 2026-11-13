// Package docreq is the справка (document) request with status (FEATURE_DOCREQ, off by default: it needs the
// university's own staff to process the queue; docs/DOCREQ.md).
//
// A student asks their university for a document (справка с места учёбы, for the military office, for social
// benefits, a transcript copy — the list is per university, edited by an admin or that university's staff),
// with a purpose and a number of copies. The university's staff (university_staff bound to that university;
// admins see every university) move it through
//
//	requested → in_progress → ready (pickup place / time) → collected
//	requested | in_progress → rejected (reason)
//
// and the student may cancel while it is still «requested». Every change is kept in doc_request_events and
// reaches the student through notify. Only verified students may ask (internal/verify); with FEATURE_VERIFY
// off, any signed-in student whose profile names the university. At most 5 requests per student per day.
package docreq

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/notify"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/verify"
)

// Feature is the switch name (FEATURE_DOCREQ, off unless set).
const Feature = "docreq"

// PerDay caps the requests of one student per 24 hours.
const PerDay = 5

// MaxTypes caps a university's list.
const MaxTypes = 20

// Statuses in display order.
var Statuses = []string{"requested", "in_progress", "ready", "collected", "rejected", "cancelled"}

// next lists the moves the university's staff may make from each status.
var next = map[string][]string{
	"requested":   {"in_progress", "rejected"},
	"in_progress": {"ready", "rejected"},
	"ready":       {"collected"},
}

// CanMove reports whether staff may move a request from one status to another.
func CanMove(from, to string) bool { return slices.Contains(next[from], to) }

// Type is one document a university's students may request.
type Type struct {
	Code    string `json:"code"`
	TitleKK string `json:"titleKk"`
	TitleRU string `json:"titleRu"`
	Active  bool   `json:"active"`
}

// Defaults is offered while a university has no list of its own.
var Defaults = []Type{
	{"study", "Оқу орнынан анықтама", "Справка с места учёбы", true},
	{"military", "Әскери комиссариатқа анықтама", "Справка для военкомата", true},
	{"social", "Әлеуметтік төлемге анықтама", "Справка для социальных выплат", true},
	{"transcript", "Транскрипт көшірмесі", "Копия транскрипта", true},
}

// Now is the clock; tests move it.
var Now = time.Now

// Verified reports a live student verification; tests replace it.
var Verified = func(ctx context.Context, userID int64) (bool, error) {
	ok, _, err := verify.Status(ctx, userID)
	return ok, err
}

// Notify tells the student about a change; tests replace it.
var Notify = func(ctx context.Context, userID int64, key, text string) error {
	_, err := notify.Send(ctx, userID, notify.CatModeration, text, notify.Opts{Key: key, Link: "/docs"})
	return err
}

var reCode = regexp.MustCompile(`^[a-z0-9_]{2,32}$`)

var (
	msgUniversity  = httpx.Msg{KK: "Профильде университетіңізді көрсетіңіз.", RU: "Укажите университет в профиле."}
	msgVerify      = httpx.Msg{KK: "Анықтама сұрау үшін студент мәртебесін растаңыз.", RU: "Чтобы заказать справку, подтвердите статус студента."}
	msgStudent     = httpx.Msg{KK: "Анықтаманы тек студент сұрай алады.", RU: "Справку может заказать только студент."}
	msgType        = httpx.Msg{KK: "Құжат түрін тізімнен таңдаңыз.", RU: "Выберите тип документа из списка."}
	msgPurpose     = httpx.Msg{KK: "Мақсаты 300 таңбадан аспайды.", RU: "Цель — не больше 300 символов."}
	msgCopies      = httpx.Msg{KK: "Дана саны 1-ден 5-ке дейін.", RU: "Количество экземпляров — от 1 до 5."}
	msgNotFound    = httpx.Msg{KK: "Өтініш табылмады.", RU: "Заявка не найдена."}
	msgStatus      = httpx.Msg{KK: "Мұндай күй жоқ.", RU: "Такого статуса нет."}
	msgTransition  = httpx.Msg{KK: "Өтініш бұл күйге ауыса алмайды.", RU: "Заявку нельзя перевести в этот статус."}
	msgPickup      = httpx.Msg{KK: "Қайдан және қашан алуға болатынын жазыңыз (200 таңбаға дейін).", RU: "Укажите, где и когда забрать (до 200 символов)."}
	msgReason      = httpx.Msg{KK: "Бас тарту себебін жазыңыз (300 таңбаға дейін).", RU: "Укажите причину отказа (до 300 символов)."}
	msgOwn         = httpx.Msg{KK: "Өз өтінішіңізді өңдей алмайсыз.", RU: "Нельзя обрабатывать собственную заявку."}
	msgNotCancel   = httpx.Msg{KK: "Өңделіп жатқан өтінішті тоқтату мүмкін емес.", RU: "Заявку, которая уже в работе, отменить нельзя."}
	msgTypes       = httpx.Msg{KK: "Тізім дұрыс емес: код (латын әріптері), екі тілде атауы, ең көбі 20.", RU: "Неверный список: код (латиница), название на двух языках, не больше 20."}
	msgUnivStaff   = httpx.Msg{KK: "Университетті көрсетіңіз.", RU: "Укажите университет."}
	textStatusKK   = map[string]string{"in_progress": "«%s» анықтамаңыз дайындалып жатыр.", "ready": "«%s» анықтамаңыз дайын. Алу: %s", "collected": "«%s» анықтамасы берілді.", "rejected": "«%s» анықтамасы бойынша өтініш қабылданбады. Себебі: %s"}
	textStatusRU   = map[string]string{"in_progress": "Справка «%s» готовится.", "ready": "Справка «%s» готова. Где забрать: %s", "collected": "Справка «%s» выдана.", "rejected": "Заявка на справку «%s» отклонена. Причина: %s"}
	errForbidden   = errors.New("forbidden")
	errOwn         = errors.New("own")
	errTransition  = errors.New("transition")
	errNotFound    = errors.New("not found")
	errNotCancel   = errors.New("not cancellable")
	errUnknownType = errors.New("type")
)

func init() {
	me.RegisterExport("docRequests", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select id, university, doc_type, title_kk, title_ru, purpose, copies, status, pickup, reason,
			created_at, updated_at from doc_requests where user_id = app_user_id() order by id`)
	})
}

// Routes wires the student and console endpoints behind FEATURE_DOCREQ.
func Routes(mux httpx.Router) {
	h := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, features.RequireFunc(Feature, fn)) }
	h("GET /api/me/doc-requests", auth.Need(mine))
	h("POST /api/me/doc-requests", auth.Write(auth.Need(create)))
	h("POST /api/me/doc-requests/{id}/cancel", auth.Write(auth.Need(cancel)))
	h("GET /api/console/doc-requests", auth.Need(queue))
	h("POST /api/console/doc-requests/{id}", auth.Write(auth.Need(move)))
	h("GET /api/console/doc-types", auth.Need(getTypes))
	h("PUT /api/console/doc-types", auth.Write(auth.Need(putTypes)))
}

func fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("docreq: %s: %v", what, err)
	httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
}

func clean(s string, max int) (string, bool) {
	s = strings.TrimSpace(s)
	return s, len([]rune(s)) <= max && !strings.ContainsRune(s, 0)
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

// TypesFor is the university's list (its own rows, else Defaults); only active ones unless all.
func TypesFor(ctx context.Context, tx pgx.Tx, university string, all bool) ([]Type, bool, error) {
	rows, err := tx.Query(ctx, `select code, title_kk, title_ru, active from doc_types where university = $1 order by sort, id`, university)
	if err != nil {
		return nil, false, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Type, error) {
		var t Type
		err := row.Scan(&t.Code, &t.TitleKK, &t.TitleRU, &t.Active)
		return t, err
	})
	if err != nil {
		return nil, false, err
	}
	custom := len(list) > 0
	if !custom {
		list = slices.Clone(Defaults)
	}
	if all {
		return list, custom, nil
	}
	out := []Type{}
	for _, t := range list {
		if t.Active {
			out = append(out, t)
		}
	}
	return out, custom, nil
}

// ---------- student ----------

// Event is one step of a request's history.
type Event struct {
	Status string    `json:"status"`
	Note   *string   `json:"note"`
	At     time.Time `json:"at"`
}

// Request is one request as the student and the staff see it.
type Request struct {
	ID         int64     `json:"id"`
	University string    `json:"university"`
	Type       string    `json:"type"`
	TitleKK    string    `json:"titleKk"`
	TitleRU    string    `json:"titleRu"`
	Purpose    string    `json:"purpose"`
	Copies     int       `json:"copies"`
	Status     string    `json:"status"`
	Pickup     *string   `json:"pickup"`
	Reason     *string   `json:"reason"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
	History    []Event   `json:"history,omitempty"`
	// staff only
	Name    *string `json:"name,omitempty"`
	Faculty *string `json:"faculty,omitempty"`
	Course  *int16  `json:"course,omitempty"`
}

const reqCols = `r.id, r.university, r.doc_type, r.title_kk, r.title_ru, r.purpose, r.copies, r.status, r.pickup, r.reason, r.created_at, r.updated_at`

func scanReq(row pgx.Row, staff bool) (Request, error) {
	var q Request
	dst := []any{&q.ID, &q.University, &q.Type, &q.TitleKK, &q.TitleRU, &q.Purpose, &q.Copies, &q.Status, &q.Pickup, &q.Reason, &q.CreatedAt, &q.UpdatedAt}
	if staff {
		dst = append(dst, &q.Name, &q.Faculty, &q.Course)
	}
	return q, row.Scan(dst...)
}

func history(ctx context.Context, tx pgx.Tx, list []Request) error {
	if len(list) == 0 {
		return nil
	}
	ids := make([]int64, len(list))
	at := map[int64]int{}
	for i, q := range list {
		ids[i] = q.ID
		at[q.ID] = i
		list[i].History = []Event{}
	}
	rows, err := tx.Query(ctx, `select request_id, status, note, at from doc_request_events where request_id = any($1) order by id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var e Event
		if err := rows.Scan(&id, &e.Status, &e.Note, &e.At); err != nil {
			return err
		}
		list[at[id]].History = append(list[at[id]].History, e)
	}
	return rows.Err()
}

// eligibility: the university the student may ask, and why not (an error code) when they may not.
func eligibility(ctx context.Context, u *auth.User) (string, string, error) {
	if u.Role != "student" && u.Role != "ambassador" {
		return "", "not_student", nil
	}
	univ := ""
	if u.University != nil {
		univ = strings.TrimSpace(*u.University)
	}
	if univ == "" {
		return "", "no_university", nil
	}
	if features.Enabled(verify.Feature) {
		ok, err := Verified(ctx, u.ID)
		if err != nil {
			return "", "", err
		}
		if !ok {
			return univ, "not_verified", nil
		}
	}
	return univ, "", nil
}

// mine: GET /api/me/doc-requests — own requests with history, the university's types and whether a new
// request is possible (blocked: not_student | no_university | not_verified).
func mine(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	univ, blocked, err := eligibility(ctx, u)
	if err != nil {
		fail(w, r, "eligibility", err)
		return
	}
	list := []Request{}
	types := []Type{}
	err = db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select `+reqCols+` from doc_requests r where r.user_id = $1 order by r.created_at desc, r.id desc limit 100`, u.ID)
		if err != nil {
			return err
		}
		for rows.Next() {
			q, err := scanReq(rows, false)
			if err != nil {
				rows.Close()
				return err
			}
			list = append(list, q)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		return history(ctx, tx, list)
	})
	if err == nil && univ != "" {
		err = db.Tx(ctx, func(tx pgx.Tx) error {
			var err error
			types, _, err = TypesFor(ctx, tx, univ, false)
			return err
		})
	}
	if err != nil {
		fail(w, r, "mine", err)
		return
	}
	var b *string
	if blocked != "" {
		b = &blocked
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": list, "types": types, "university": univ, "blocked": b, "perDay": PerDay})
}

func limited(w http.ResponseWriter, r *http.Request, key string, n int, window time.Duration) bool {
	ok, retry := ratelimit.Allow(r.Context(), key, n, window)
	if !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
	}
	return !ok
}

// create: POST /api/me/doc-requests {type, purpose, copies}.
func create(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if u.NeedsConsent() {
		httpx.Error(w, r, http.StatusForbidden, "consent_required", me.MsgConsent)
		return
	}
	var body struct {
		Type    string `json:"type"`
		Purpose string `json:"purpose"`
		Copies  *int   `json:"copies"`
	}
	if err := httpx.Decode(r, &body, 4<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	if !reCode.MatchString(body.Type) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_type", msgType)
		return
	}
	purpose, ok := clean(body.Purpose, 300)
	if !ok {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_purpose", msgPurpose)
		return
	}
	copies := 1
	if body.Copies != nil {
		copies = *body.Copies
	}
	if copies < 1 || copies > 5 {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_copies", msgCopies)
		return
	}
	ctx := r.Context()
	univ, blocked, err := eligibility(ctx, u)
	if err != nil {
		fail(w, r, "eligibility", err)
		return
	}
	switch blocked {
	case "not_student":
		httpx.Error(w, r, http.StatusForbidden, blocked, msgStudent)
		return
	case "no_university":
		httpx.Error(w, r, http.StatusBadRequest, blocked, msgUniversity)
		return
	case "not_verified":
		httpx.Error(w, r, http.StatusForbidden, blocked, msgVerify)
		return
	}
	var t Type
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		types, _, err := TypesFor(ctx, tx, univ, false)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(types, func(t Type) bool { return t.Code == body.Type })
		if i < 0 {
			return errUnknownType
		}
		t = types[i]
		return nil
	})
	if errors.Is(err, errUnknownType) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_type", msgType)
		return
	}
	if err != nil {
		fail(w, r, "types", err)
		return
	}
	if limited(w, r, "docreq:u:"+strconv.FormatInt(u.ID, 10), PerDay, 24*time.Hour) {
		return
	}
	var q Request
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		q, err = scanReq(tx.QueryRow(ctx, `insert into doc_requests (user_id, university, doc_type, title_kk, title_ru, purpose, copies)
			values ($1, $2, $3, $4, $5, $6, $7) returning `+strings.ReplaceAll(reqCols, "r.", ""), u.ID, univ, t.Code, t.TitleKK, t.TitleRU, purpose, copies), false)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into doc_request_events (request_id, status, actor_id) values ($1, 'requested', $2)`, q.ID, u.ID)
		q.History = []Event{{Status: "requested", At: q.CreatedAt}}
		return err
	})
	if err != nil {
		fail(w, r, "create", err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"item": q})
}

// cancel: POST /api/me/doc-requests/{id}/cancel — own request, only while «requested».
func cancel(w http.ResponseWriter, r *http.Request, u *auth.User) {
	id, ok := pathID(r)
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgNotFound)
		return
	}
	ctx := r.Context()
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `select status from doc_requests where id = $1 and user_id = $2 for update`, id, u.ID).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if status != "requested" {
			return errNotCancel
		}
		if _, err := tx.Exec(ctx, `update doc_requests set status = 'cancelled', updated_at = now() where id = $1`, id); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into doc_request_events (request_id, status, actor_id) values ($1, 'cancelled', $2)`, id, u.ID)
		return err
	})
	switch {
	case errors.Is(err, errNotFound):
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgNotFound)
	case errors.Is(err, errNotCancel):
		httpx.Error(w, r, http.StatusConflict, "not_cancellable", msgNotCancel)
	case err != nil:
		fail(w, r, "cancel", err)
	default:
		httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "status": "cancelled"})
	}
}

// ---------- console ----------

// staffScope: "" = every university (admin); a name = the bound university of a university_staff account.
// ok is false for anyone else. Same rule as the verification queue (internal/verify).
func staffScope(ctx context.Context, u *auth.User) (string, bool, error) {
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

func staff(w http.ResponseWriter, r *http.Request, u *auth.User) (string, bool) {
	scope, ok, err := staffScope(r.Context(), u)
	if err != nil {
		fail(w, r, "scope", err)
		return "", false
	}
	if !ok {
		httpx.Error(w, r, http.StatusForbidden, "forbidden", httpx.MsgForbid)
		return "", false
	}
	return scope, true
}

// queue: GET /api/console/doc-requests?status=open|done|<status> — open = requested, in progress, ready.
func queue(w http.ResponseWriter, r *http.Request, u *auth.User) {
	scope, ok := staff(w, r, u)
	if !ok {
		return
	}
	st := r.URL.Query().Get("status")
	var want []string
	switch {
	case st == "" || st == "open":
		want = []string{"requested", "in_progress", "ready"}
	case st == "done":
		want = []string{"collected", "rejected", "cancelled"}
	case slices.Contains(Statuses, st):
		want = []string{st}
	default:
		httpx.Error(w, r, http.StatusBadRequest, "invalid_status", msgStatus)
		return
	}
	ctx := r.Context()
	list := []Request{}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select `+reqCols+`, u.name, u.faculty, u.course from doc_requests r
			join users u on u.id = r.user_id and u.deleted_at is null
			where r.status = any($1) and ($2 = '' or r.university = $2)
			order by case r.status when 'requested' then 0 when 'in_progress' then 1 when 'ready' then 2 else 3 end, r.created_at asc, r.id
			limit 300`, want, scope)
		if err != nil {
			return err
		}
		for rows.Next() {
			q, err := scanReq(rows, true)
			if err != nil {
				rows.Close()
				return err
			}
			list = append(list, q)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		return history(ctx, tx, list)
	})
	if err != nil {
		fail(w, r, "queue", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": list, "scope": scope})
}

// move: POST /api/console/doc-requests/{id} {status, pickup?, reason?} — the university's staff or an admin.
// An unknown status is 400; a move the status machine does not allow (or a repeat) is 409.
func move(w http.ResponseWriter, r *http.Request, u *auth.User) {
	scope, ok := staff(w, r, u)
	if !ok {
		return
	}
	id, ok := pathID(r)
	if !ok {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgNotFound)
		return
	}
	var body struct {
		Status string `json:"status"`
		Pickup string `json:"pickup"`
		Reason string `json:"reason"`
	}
	if err := httpx.Decode(r, &body, 4<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	if !slices.Contains(Statuses, body.Status) || body.Status == "requested" || body.Status == "cancelled" {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_status", msgStatus)
		return
	}
	pickup, okP := clean(body.Pickup, 200)
	reason, okR := clean(body.Reason, 300)
	if body.Status == "ready" && (!okP || pickup == "") {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_pickup", msgPickup)
		return
	}
	if body.Status == "rejected" && (!okR || reason == "") {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_reason", msgReason)
		return
	}
	ctx := r.Context()
	var owner int64
	var title [2]string
	var lang string
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var univ, status string
		err := tx.QueryRow(ctx, `select r.user_id, r.university, r.status, r.title_kk, r.title_ru, u.lang from doc_requests r
			join users u on u.id = r.user_id where r.id = $1 for update of r`, id).Scan(&owner, &univ, &status, &title[0], &title[1], &lang)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if scope != "" && scope != univ {
			// another university's request reads as missing
			return errNotFound
		}
		if owner == u.ID {
			return errOwn
		}
		if !CanMove(status, body.Status) {
			return errTransition
		}
		var note *string
		switch body.Status {
		case "ready":
			note = &pickup
		case "rejected":
			note = &reason
		}
		if _, err := tx.Exec(ctx, `update doc_requests set status = $2, updated_at = now(), handler_id = $3,
			pickup = case when $2 = 'ready' then $4 else pickup end, reason = case when $2 = 'rejected' then $5 else reason end
			where id = $1`, id, body.Status, u.ID, pickup, reason); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `insert into doc_request_events (request_id, status, note, actor_id) values ($1, $2, $3, $4)`, id, body.Status, note, u.ID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into audit_log (actor_id, action, target_id, reason, meta) values ($1, 'docreq_status', $2, $3,
			jsonb_build_object('request', $4::bigint, 'status', $5::text))`, u.ID, owner, note, id, body.Status)
		return err
	})
	switch {
	case errors.Is(err, errNotFound):
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgNotFound)
		return
	case errors.Is(err, errOwn):
		httpx.Error(w, r, http.StatusForbidden, "own_request", msgOwn)
		return
	case errors.Is(err, errTransition):
		httpx.Error(w, r, http.StatusConflict, "illegal_transition", msgTransition)
		return
	case err != nil:
		fail(w, r, "move", err)
		return
	}
	texts, name := textStatusKK, title[0]
	if lang == "ru" {
		texts, name = textStatusRU, title[1]
	}
	text := texts[body.Status]
	switch body.Status {
	case "ready":
		text = fmt.Sprintf(text, name, pickup)
	case "rejected":
		text = fmt.Sprintf(text, name, reason)
	default:
		text = fmt.Sprintf(text, name)
	}
	if err := Notify(ctx, owner, "docreq:"+strconv.FormatInt(id, 10)+":"+body.Status, text); err != nil {
		log.Printf("docreq: notify %d: %v", id, err)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"ok": true, "status": body.Status})
}

// typesUniversity: staff edit their own university's list; an admin names one (?university= / body).
func typesUniversity(w http.ResponseWriter, r *http.Request, scope, asked string) (string, bool) {
	asked = strings.TrimSpace(asked)
	if scope != "" {
		if asked != "" && asked != scope {
			httpx.Error(w, r, http.StatusForbidden, "forbidden", httpx.MsgForbid)
			return "", false
		}
		return scope, true
	}
	if asked == "" || len([]rune(asked)) > 120 || strings.ContainsRune(asked, 0) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_university", msgUnivStaff)
		return "", false
	}
	return asked, true
}

// getTypes: GET /api/console/doc-types?university= — the full list (inactive ones too).
func getTypes(w http.ResponseWriter, r *http.Request, u *auth.User) {
	scope, ok := staff(w, r, u)
	if !ok {
		return
	}
	univ, ok := typesUniversity(w, r, scope, r.URL.Query().Get("university"))
	if !ok {
		return
	}
	getTypesFor(w, r, univ)
}

// putTypes: PUT /api/console/doc-types {university?, types: [{code, titleKk, titleRu, active}]} replaces the
// list (an empty list goes back to the built-in one). Requests already made keep their titles.
func putTypes(w http.ResponseWriter, r *http.Request, u *auth.User) {
	scope, ok := staff(w, r, u)
	if !ok {
		return
	}
	var body struct {
		University string `json:"university"`
		Types      []Type `json:"types"`
	}
	if err := httpx.Decode(r, &body, 16<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	univ, ok := typesUniversity(w, r, scope, body.University)
	if !ok {
		return
	}
	if len(body.Types) > MaxTypes {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_types", msgTypes)
		return
	}
	seen := map[string]bool{}
	for i := range body.Types {
		t := &body.Types[i]
		var okK, okR bool
		t.TitleKK, okK = clean(t.TitleKK, 120)
		t.TitleRU, okR = clean(t.TitleRU, 120)
		if !reCode.MatchString(t.Code) || seen[t.Code] || !okK || !okR || t.TitleKK == "" || t.TitleRU == "" {
			httpx.Error(w, r, http.StatusBadRequest, "invalid_types", msgTypes)
			return
		}
		seen[t.Code] = true
	}
	ctx := r.Context()
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `delete from doc_types where university = $1`, univ); err != nil {
			return err
		}
		for i, t := range body.Types {
			if _, err := tx.Exec(ctx, `insert into doc_types (university, code, title_kk, title_ru, active, sort, updated_by) values ($1, $2, $3, $4, $5, $6, $7)`,
				univ, t.Code, t.TitleKK, t.TitleRU, t.Active, i, u.ID); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `insert into audit_log (actor_id, action, meta) values ($1, 'docreq_types', jsonb_build_object('university', $2::text, 'count', $3::int))`,
			u.ID, univ, len(body.Types))
		return err
	})
	if err != nil {
		fail(w, r, "put types", err)
		return
	}
	getTypesFor(w, r, univ)
}

func getTypesFor(w http.ResponseWriter, r *http.Request, univ string) {
	var list []Type
	var custom bool
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		var err error
		list, custom, err = TypesFor(r.Context(), tx, univ, true)
		return err
	})
	if err != nil {
		fail(w, r, "types", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"university": univ, "types": list, "custom": custom})
}
