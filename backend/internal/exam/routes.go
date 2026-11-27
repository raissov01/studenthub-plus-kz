// Package exam is the exam simulator (FEATURE_EXAMSIM): full timed mocks of Digital SAT and IELTS Academic
// built from a content bank that admins import as exam-bundle/1 JSON and publish only after a human key check.
// Design: docs/exam-sim.md (and replica-studenthub/sim/*). Slice 1 = the shared engine for linear
// module-based forms (one timed module per section); SAT adaptivity and IELTS audio/writing/speaking build on it.
//
// Time authority is the server: a module run's clock starts when its content is served (POST /runs/{id}/start),
// deadline_at = started_at + duration, writable_until = deadline_at + offline grace. Every attempt-scoped request
// first runs expireDue (lazy auto-submit); GET /api/cron/exam sweeps attempts nobody is looking at.
//
// Students read content through db.WithUser (RLS: items only of a started module) and never read keys: grading,
// timers, routing and the review endpoints run in db.Tx after explicit ownership checks.
package exam

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

// Feature switches: FEATURE_EXAMSIM (everything), FEATURE_EXAMSIM_AI (W/S AI scoring, slice 3),
// FEATURE_EXAMSIM_SPEAKING (recordings, slice 4). All off by default.
const (
	Feature         = "examsim"
	FeatureAI       = "examsim_ai"
	FeatureSpeaking = "examsim_speaking"
)

// SessionHeader carries the tab session id on every attempt-scoped write.
const SessionHeader = "X-Exam-Session"

func init() {
	me.RegisterExport("examAttempts", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select a.id, a.form_id, a.mode, a.status, a.started_at, a.finished_at,
			coalesce((select jsonb_agg(jsonb_build_object('section', s.section_kind, 'raw', s.raw, 'raw_max', s.raw_max,
				'scaled', s.scaled) order by s.id) from exam_scores s where s.attempt_id = a.id), '[]') as scores,
			coalesce((select jsonb_agg(jsonb_build_object('item_id', r.item_id, 'value', r.value, 'marked', r.marked,
				'credit', c.credit) order by r.item_id) from exam_responses r
				left join app_exam_finished_credits(a.id) c on c.item_id = r.item_id
				where r.attempt_id = a.id), '[]') as responses
			from exam_attempts a where a.user_id = app_user_id() order by a.id`)
	})
}

// Routes wires /api/exam/*, /api/admin/exam/* and GET /api/cron/exam; 404 while FEATURE_EXAMSIM is off.
func Routes(mux httpx.Router) {
	h := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, features.RequireFunc(Feature, fn)) }
	w := func(fn auth.Handler) http.HandlerFunc { return auth.Write(auth.Need(fn)) }
	admin := func(fn auth.Handler) http.HandlerFunc { return auth.NeedRole(fn, "admin") }
	adminW := func(fn auth.Handler) http.HandlerFunc { return auth.Write(auth.NeedRole(fn, "admin")) }

	// F01 catalogue, overview, attempts
	h("GET /api/exam/catalog", catalog)
	h("GET /api/exam/forms/{id}", formOverview)
	h("POST /api/exam/forms/{id}/attempts", w(createAttempt))
	h("GET /api/exam/attempts", auth.Need(history))
	h("GET /api/exam/attempts/{id}", auth.Need(attemptState))
	h("POST /api/exam/attempts/{id}/takeover", w(takeover))
	h("PATCH /api/exam/attempts/{id}/settings", w(settings))
	h("POST /api/exam/attempts/{id}/abandon", w(abandon))
	// F02–F09 running modules
	h("POST /api/exam/runs/{runId}/start", runnerWrite(startRun))
	h("GET /api/exam/runs/{runId}/content", auth.Need(runContent))
	h("POST /api/exam/attempts/{id}/sync", runnerWrite(syncOps))
	h("POST /api/exam/runs/{runId}/submit", runnerWrite(submitRun))
	// F13 results and review
	h("POST /api/exam/attempts/{id}/finish", w(finish))
	h("GET /api/exam/attempts/{id}/result", auth.Need(result))
	h("GET /api/exam/attempts/{id}/review", auth.Need(review))
	h("GET /api/exam/attempts/{id}/review/items/{itemId}", auth.Need(reviewItem))
	// A01–A04 admin
	h("GET /api/admin/exam/forms", admin(adminForms))
	h("POST /api/admin/exam/imports", adminW(importBundle))
	h("GET /api/admin/exam/imports/{id}", admin(importBatch))
	h("GET /api/admin/exam/forms/{id}", admin(adminFormTree))
	h("GET /api/admin/exam/forms/{id}/items", admin(adminItems))
	h("PATCH /api/admin/exam/items/{id}", adminW(adminEditItem))
	h("POST /api/admin/exam/items/{id}/key-check", adminW(keyCheck))
	h("POST /api/admin/exam/items/{id}/flag", adminW(flagItem))
	h("POST /api/admin/exam/forms/{id}/validate", adminW(validateForm))
	h("POST /api/admin/exam/forms/{id}/publish", adminW(publishForm))
	h("POST /api/admin/exam/forms/{id}/archive", adminW(archiveForm))
	h("POST /api/admin/exam/items/{id}/errata", adminW(errata))
	h("PATCH /api/admin/exams/{code}", adminW(patchExam))
	// jobs
	h("GET /api/cron/exam", cron)
}

// runnerWrite guards the high-frequency runner writes (start, sync, submit) without auth.Write's per-IP bucket, so a
// class behind one NAT is not throttled: allowed Origin (CSRF), signed in, not blocked, then a per-user budget
// exam:sync:u:<id> of EXAM_SYNC_PER_MIN (default 120) per minute.
func runnerWrite(fn auth.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !auth.OriginAllowed(r) {
			httpx.Error(w, r, http.StatusForbidden, "bad_origin", auth.MsgOrigin)
			return
		}
		auth.Need(func(w http.ResponseWriter, r *http.Request, u *auth.User) {
			if u.Blocked {
				httpx.Error(w, r, http.StatusForbidden, "account_restricted", auth.MsgBlocked)
				return
			}
			ok, retry := ratelimit.Allow(r.Context(), "exam:sync:u:"+strconv.FormatInt(u.ID, 10), config.Int("EXAM_SYNC_PER_MIN", 120), time.Minute)
			if !ok {
				w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
				httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
				return
			}
			fn(w, r, u)
		})(w, r)
	}
}

var msgs = map[string]httpx.Msg{
	"consent_required":    {KK: "Алдымен деректерді өңдеуге келісім беріңіз.", RU: "Сначала дайте согласие на обработку данных."},
	"form_not_found":      {KK: "Сынақ табылмады.", RU: "Пробный тест не найден."},
	"attempt_not_found":   {KK: "Сынақ әрекеті табылмады.", RU: "Попытка не найдена."},
	"item_not_found":      {KK: "Сұрақ табылмады.", RU: "Вопрос не найден."},
	"attempt_in_progress": {KK: "Бұл сынақ әлі аяқталмаған — соны жалғастырыңыз.", RU: "Этот тест ещё не завершён — продолжите его."},
	"session_taken":       {KK: "Сынақ басқа қойындыда не құрылғыда ашық. Осында жалғастыру үшін «Осында жалғастыру» басыңыз.", RU: "Тест открыт в другой вкладке или на другом устройстве. Нажмите «Продолжить здесь»."},
	"run_not_active":      {KK: "Бұл бөлім қазір белсенді емес.", RU: "Этот раздел сейчас не активен."},
	"run_locked":          {KK: "Алдымен алдыңғы бөлімді аяқтаңыз.", RU: "Сначала завершите предыдущий раздел."},
	"break_running":       {KK: "Үзіліс әлі бітпеді.", RU: "Перерыв ещё не закончился."},
	"deadline_passed":     {KK: "Уақыт бітті — жауап қабылданбады.", RU: "Время вышло — ответ не принят."},
	"offline_grace_over":  {KK: "Уақыт біткеннен кейін тым кеш жіберілді.", RU: "Отправлено слишком поздно после окончания времени."},
	"sync_pending":        {KK: "Жауаптар әлі сақталып жатыр. Сәл күтіп, қайталаңыз.", RU: "Ответы ещё сохраняются. Подождите и повторите."},
	"not_finished":        {KK: "Жауаптар мен шешімдер сынақ аяқталған соң ашылады.", RU: "Ответы и разборы откроются после завершения теста."},
	"attempt_closed":      {KK: "Бұл сынақ аяқталған.", RU: "Этот тест уже завершён."},
	"form_unreviewed":     {KK: "Барлық кілт тексерілмейінше жариялауға болмайды.", RU: "Нельзя опубликовать, пока не проверены все ключи."},
	"form_empty":          {KK: "Сынақта сұрақ жоқ.", RU: "В тесте нет вопросов."},
	"form_frozen":         {KK: "Жарияланған сынақтың мазмұны өзгермейді. Кілтті «errata» арқылы түзетіңіз.", RU: "Содержимое опубликованного теста не меняется. Исправьте ключ через «errata»."},
	"form_not_draft":      {KK: "Бұл әрекет тек жоба күйіндегі сынаққа.", RU: "Это действие только для черновика."},
	"form_exists":         {KK: "Мұндай slug және нұсқадағы сынақ бар.", RU: "Тест с таким slug и версией уже есть."},
	"bad_bundle":          {KK: "Импорт файлы дұрыс емес — қателер тізімін қараңыз.", RU: "Файл импорта некорректен — смотрите список ошибок."},
	"bundle_too_large":    {KK: "Импорт файлы тым үлкен (ең көбі 64 МБ).", RU: "Файл импорта слишком большой (максимум 64 МБ)."},
	"version_conflict":    {KK: "Сұрақ басқа жерде өзгертілген. Бетті жаңартыңыз.", RU: "Вопрос изменён в другом месте. Обновите страницу."},
	"bad_flag":            {KK: "Мұндай белгі жоқ.", RU: "Такой пометки нет."},
	"exam_not_live":       {KK: "Бұл емтихан әлі ашылмаған.", RU: "Этот экзамен ещё не открыт."},
	"too_many_attempts":   {KK: "Бүгін тым көп сынақ басталды. Ертең қайталаңыз.", RU: "Сегодня начато слишком много тестов. Попробуйте завтра."},
	"body_too_large":      {KK: "Бір жіберілім тым үлкен — бөліп жіберіңіз.", RU: "Слишком большой пакет — отправьте частями."},
	"too_many_ops":        {KK: "Бір жіберілімде тым көп өзгеріс.", RU: "Слишком много изменений за один раз."},
}

func fail(w http.ResponseWriter, r *http.Request, code string, status int) {
	m, ok := msgs[code]
	if !ok {
		m = httpx.MsgBad
	}
	httpx.Error(w, r, status, code, m)
}

func internal(w http.ResponseWriter, r *http.Request, what string, err error) {
	log.Printf("exam: %s: %v", what, err)
	httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
}

func bad(w http.ResponseWriter, r *http.Request) {
	httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
}

func pathID(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	return id, err == nil && id > 0
}

func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// pgCode returns the SQLSTATE and message of a Postgres error ("" when it is not one).
func pgCode(err error) (string, string) {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code, pe.Message
	}
	return "", ""
}

// apiError is a handler outcome that maps to a fail() response; returned from inside transactions.
type apiError struct {
	code   string
	status int
	extra  map[string]any
}

func (e *apiError) Error() string { return e.code }

func apiErr(code string, status int) error { return &apiError{code: code, status: status} }

// respond writes err as the matching JSON error, or 500.
func respond(w http.ResponseWriter, r *http.Request, what string, err error) {
	var ae *apiError
	if errors.As(err, &ae) {
		if ae.extra == nil {
			fail(w, r, ae.code, ae.status)
			return
		}
		m, ok := msgs[ae.code]
		if !ok {
			m = httpx.MsgBad
		}
		text := m.KK
		if httpx.Lang(r) == "ru" {
			text = m.RU
		}
		body := map[string]any{"error": map[string]string{"code": ae.code, "message": text}}
		for k, v := range ae.extra {
			body[k] = v
		}
		httpx.JSON(w, ae.status, body)
		return
	}
	if code, msg := pgCode(err); code == "P0001" {
		switch msg {
		case "exam_form_frozen":
			fail(w, r, "form_frozen", http.StatusConflict)
			return
		case "exam_form_unreviewed":
			fail(w, r, "form_unreviewed", http.StatusConflict)
			return
		case "exam_form_empty":
			fail(w, r, "form_empty", http.StatusConflict)
			return
		}
	}
	internal(w, r, what, err)
}

// serverNow is the timestamp every attempt-scoped response carries (RFC3339 with ms, UTC). Handlers that run a
// transaction pass the database clock (dbNow), the same one deadlines and RLS use.
func serverNow() string { return fmtNow(time.Now()) }

func fmtNow(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z07:00") }

// dbNow reads now() (transaction start, as RLS and the deadline updates see it).
func dbNow(ctx context.Context, tx pgx.Tx) (time.Time, error) {
	var t time.Time
	err := tx.QueryRow(ctx, "select now()").Scan(&t)
	return t, err
}

// formConfig is exam_forms.config.
type formConfig struct {
	OfflineGraceSec *int     `json:"offline_grace_sec,omitempty"`
	SectionOrder    string   `json:"section_order,omitempty"`
	RouteThreshold  *float64 `json:"route_threshold,omitempty"`
}

// DefaultGraceSec is how long after the deadline queued offline answers are still accepted.
const DefaultGraceSec = 900

func graceOf(raw []byte) int {
	var c formConfig
	if json.Unmarshal(raw, &c) == nil && c.OfflineGraceSec != nil {
		return *c.OfflineGraceSec
	}
	return DefaultGraceSec
}
