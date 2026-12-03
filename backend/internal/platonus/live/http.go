package live

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/legacy"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/safego"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/cronrun"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/me"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/ssc"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

//	GET  /api/me/platonus/data                    -> {status, sync, data: {kind: {data, fetchedAt}}}
//	POST /api/me/platonus/sync                    -> 202 {running: true} (1 per 10 min per student)
//	GET  /api/me/platonus/certificates            -> the student service centre applications + limits
//	POST /api/me/platonus/certificates            -> {languages, regionCatoID, regionName, orgType, orgName, confirm: true}
//	GET  /api/me/platonus/certificates/{id}/pdf   -> the issued PDF, streamed (?lang=kz|ru|en)
//	GET  /api/me/platonus/regions?q=              -> CATO localities [{id, name}]
//	GET  /api/cron/platonus                       -> the daily sync batch (Authorization: Bearer CRON_SECRET)
//
// Behind FEATURE_PLATONUS_LOGIN + FEATURE_PLATONUS_IMPORT (404 otherwise, like an unknown route); signed in; writes
// same-origin (auth.Write); 503 platonus_not_configured without PLATONUS_SESSION_KEY.

// ManualEvery: one «Жаңарту» per student in this window.
const ManualEvery = 10 * time.Minute

var (
	msgExpired         = httpx.Msg{KK: "Platonus сессиясы аяқталды: Параметрлерде Platonus-қа қайта кіріңіз.", RU: "Сессия Platonus истекла: войдите в Platonus снова в Параметрах."}
	msgPasswordChanged = httpx.Msg{KK: "Platonus паролі өзгерген: Параметрлерде жаңа парольмен қайта кіріңіз.", RU: "Пароль Platonus изменён: войдите снова с новым паролем в Параметрах."}
	msgNotConnected    = httpx.Msg{KK: "Алдымен Параметрлерде Platonus-ты қосыңыз.", RU: "Сначала подключите Platonus в Параметрах."}
	msgUnavailable     = httpx.Msg{KK: "Platonus қазір жауап бермей тұр. Кейінірек қайталаңыз.", RU: "Platonus сейчас не отвечает. Повторите позже."}
	msgNotConfig       = httpx.Msg{KK: "Platonus байланысы серверде бапталмаған.", RU: "Подключение Platonus не настроено на сервере."}
	msgSyncSoon        = httpx.Msg{KK: "Жаңарту 10 минутта бір рет қана болады.", RU: "Обновлять можно раз в 10 минут."}
)

func init() {
	auth.OnPlatonusSessionStored = startInitial
	me.RegisterExport("platonusData", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select kind, data, semester_key, fetched_at from platonus_snapshots where user_id = app_user_id() order by kind`)
	})
	me.RegisterExport("platonusSync", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select daily_at, semester_at, semester_key, last_status, last_error from platonus_sync where user_id = app_user_id()`)
	})
	me.RegisterExport("platonusProfileFill", func(ctx context.Context, tx pgx.Tx, _ int64) (any, error) {
		return me.Rows(ctx, tx, `select field, value, set_at from platonus_profile_fill where user_id = app_user_id() order by field`)
	})
}

// On: the bridge and the import switch are on (the key is checked per request).
func On() bool { return auth.PlatonusEnabled() && config.Bool("FEATURE_PLATONUS_IMPORT", false) }

func gate(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !On() {
			httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
			return
		}
		h(w, r)
	}
}

func keyed(h auth.Handler) auth.Handler {
	return func(w http.ResponseWriter, r *http.Request, u *auth.User) {
		if auth.PlatonusSessionKey() == nil {
			httpx.Error(w, r, http.StatusServiceUnavailable, "platonus_not_configured", msgNotConfig)
			return
		}
		h(w, r, u)
	}
}

// Routes wires the student endpoints and the cron.
func Routes(mux httpx.Router) {
	mux.HandleFunc("GET /api/me/platonus/data", gate(auth.Need(keyed(getData))))
	mux.HandleFunc("POST /api/me/platonus/sync", gate(auth.Write(auth.Need(keyed(postSync)))))
	mux.HandleFunc("GET /api/me/platonus/certificates", gate(auth.Need(keyed(listCertificates))))
	mux.HandleFunc("POST /api/me/platonus/certificates", gate(auth.Write(auth.Need(keyed(createCertificate)))))
	mux.HandleFunc("GET /api/me/platonus/certificates/{id}/pdf", gate(auth.Need(keyed(certificatePDF))))
	mux.HandleFunc("GET /api/me/platonus/regions", gate(auth.Need(keyed(regions))))
	mux.HandleFunc("GET /api/me/platonus/services", gate(auth.Need(keyed(listServices))))
	mux.HandleFunc("GET /api/me/platonus/gradebook", gate(auth.Need(keyed(gradebookTerm))))
	mux.HandleFunc("GET /api/cron/platonus", gate(cronHandler))
}

func fail(w http.ResponseWriter, r *http.Request, what string, err error) {
	switch {
	case errors.Is(err, ErrExpired) || errors.Is(err, auth.ErrSessionExpired):
		reason := "session"
		if u := auth.Current(r); u != nil {
			if _, why, _ := linkState(r.Context(), u.ID); why != "" {
				reason = why
			}
		}
		m := msgExpired
		if reason == "password_changed" {
			m = msgPasswordChanged
		}
		httpx.JSON(w, http.StatusConflict, map[string]any{"error": map[string]any{"code": "platonus_expired", "message": msgText(r, m), "reason": reason}})
	case errors.Is(err, auth.ErrPlatonusNotConnected):
		httpx.Error(w, r, http.StatusConflict, "platonus_not_connected", msgNotConnected)
	case errors.Is(err, auth.ErrPlatonusNotConfigured):
		httpx.Error(w, r, http.StatusServiceUnavailable, "platonus_not_configured", msgNotConfig)
	case errors.Is(err, context.DeadlineExceeded) || isPlatonusFailure(err):
		log.Printf("platonus live: %s: %s", what, errClass(err))
		httpx.Error(w, r, http.StatusBadGateway, "platonus_unavailable", msgUnavailable)
	default:
		log.Printf("platonus live: %s: %s", what, errClass(err)) // the class only: an error may quote Platonus
		httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
	}
}

// isPlatonusFailure: the error came from talking to Platonus (not from our database).
func isPlatonusFailure(err error) bool {
	var pe *ssc.PlatonusError
	return errClass(err) != "error" || errors.As(err, &pe) || errors.Is(err, ssc.ErrTimeout)
}

/* ---------- data ---------- */

type dataBody struct {
	Status string `json:"status"` // none | active | expired
	// Reason of an expired link: "session" | "password_changed"
	Reason string              `json:"reason,omitempty"`
	Sync   syncState           `json:"sync"`
	Data   map[string]Snapshot `json:"data"`
	// ManualEvery: seconds between two «Жаңарту»
	ManualEvery int `json:"manualEvery"`
}

// getData: everything cached, also while the link is expired (the screen shows it with «Қайта кіру»).
func getData(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	st, err := statusOf(ctx, u.ID)
	if err != nil {
		fail(w, r, "data status", err)
		return
	}
	out := dataBody{Status: st, Data: map[string]Snapshot{}, ManualEvery: int(ManualEvery.Seconds())}
	if st == "expired" {
		_, out.Reason, _ = linkState(ctx, u.ID)
	}
	if st != "none" {
		if out.Sync, err = loadState(ctx, u.ID); err != nil {
			fail(w, r, "data state", err)
			return
		}
		if out.Data, err = loadSnapshots(ctx, u.ID); err != nil {
			fail(w, r, "data", err)
			return
		}
	}
	httpx.JSON(w, http.StatusOK, out)
}

// postSync starts a manual refresh in the background; the screen polls GET data while sync.running.
func postSync(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	st, err := statusOf(ctx, u.ID)
	switch {
	case err != nil:
		fail(w, r, "sync status", err)
		return
	case st == "none":
		fail(w, r, "sync", auth.ErrPlatonusNotConnected)
		return
	case st == "expired" && !canRelogin(ctx, u.ID):
		fail(w, r, "sync", ErrExpired)
		return
	}
	if cur, err := loadState(ctx, u.ID); err == nil && cur.Running {
		httpx.JSON(w, http.StatusAccepted, map[string]bool{"running": true})
		return
	}
	if ok, retry := ratelimit.Allow(ctx, "platonus:sync:"+strconv.FormatInt(u.ID, 10), 1, ManualEvery); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", msgSyncSoon)
		return
	}
	if err := claimCheck(ctx, u.ID); err != nil {
		fail(w, r, "sync claim", err)
		return
	}
	startManual(u.ID)
	httpx.JSON(w, http.StatusAccepted, map[string]bool{"running": true})
}

// claimCheck is a cheap read that the link still exists (the claim itself is taken by Sync).
func claimCheck(ctx context.Context, userID int64) error {
	var ok bool
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select exists (select 1 from platonus_links where user_id = $1)`, userID).Scan(&ok)
	})
	if err == nil && !ok {
		return auth.ErrPlatonusNotConnected
	}
	return err
}

// RunInBackground starts fn detached from the request; tests replace it to run inline.
var RunInBackground = func(fn func()) { safego.Go("platonus live: background sync", fn) }

func startManual(userID int64) {
	RunInBackground(func() {
		ctx, cancel := context.WithTimeout(context.Background(), initialTimeout)
		defer cancel()
		if _, err := Sync(ctx, userID, ModeManual); err != nil && !errors.Is(err, errBusy) && !errors.Is(err, errSyncSuperseded) {
			log.Printf("platonus live: user %d: manual sync: %s", userID, shortErr(err))
		}
	})
}

/* ---------- cron ---------- */

var (
	// CronBudget bounds one cron run; the students left over go first in the next run (oldest daily_at first).
	CronBudget = 4 * time.Minute
	// UserPause between two students of a cron run.
	UserPause = 2 * time.Second
	// DailyEvery: a student is due when the last daily run is older than this.
	DailyEvery = 20 * time.Hour
	// PartialRetryEvery: after a first partial run (a kind failed) the student is due again this soon.
	PartialRetryEvery = 3 * time.Hour
)

// CronBreaker: a run stops after this many students in a row found Platonus down.
var CronBreaker = 3

// CronResult counts one cron run.
type CronResult struct {
	// Busy: another run holds the cron lock; this one did nothing (and is not recorded as a success)
	Busy bool `json:"busy,omitempty"`
	// Stopped: the circuit breaker stopped the run (Platonus down); not recorded as a success
	Stopped bool `json:"stopped,omitempty"`
	Due     int  `json:"due"`
	Synced  int  `json:"synced"`
	Expired int  `json:"expired"`
	Failed  int  `json:"failed"`
	Left    int  `json:"left"`
}

// cronHandler: GET /api/cron/platonus with "Authorization: Bearer $CRON_SECRET" (hourly timer; a student is synced
// at most once a DailyEvery).
func cronHandler(w http.ResponseWriter, r *http.Request) {
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	secret := config.Str("CRON_SECRET", "")
	if !ok || secret == "" || subtle.ConstantTimeCompare([]byte(tok), []byte(secret)) != 1 {
		httpx.JSON(w, http.StatusUnauthorized, map[string]bool{"ok": false})
		return
	}
	if auth.PlatonusSessionKey() == nil {
		httpx.Error(w, r, http.StatusServiceUnavailable, "platonus_not_configured", msgNotConfig)
		return
	}
	res, err := RunCron(r.Context())
	if err != nil {
		log.Printf("platonus live: cron: %v", err)
		httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
		return
	}
	if !res.Busy && !res.Stopped {
		if err := cronrun.Success(r.Context(), "/api/cron/platonus"); err != nil {
			httpx.Error(w, r, http.StatusInternalServerError, "cron_record_failed", httpx.MsgInternal)
			return
		}
	}
	httpx.JSON(w, http.StatusOK, res)
}

// RunCron syncs the due students one after another (never two at once), with a pause between students, until
// the list or CronBudget runs out. A student whose session is rejected is marked expired and skipped from then on.
func RunCron(ctx context.Context) (*CronResult, error) {
	locked, release, err := sessionLock(ctx, "platonus-cron")
	if err != nil {
		return nil, err
	}
	if !locked {
		return &CronResult{Busy: true}, nil
	}
	defer release()
	// the budget is a deadline for everything inside, Platonus calls included, so a run never outlives it
	ctx, cancel := context.WithTimeout(ctx, CronBudget)
	defer cancel()
	var ids []int64
	err = db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select l.user_id from platonus_links l
			join users u on u.id = l.user_id and u.deleted_at is null
			left join platonus_sync s on s.user_id = l.user_id
			where (l.status = 'active' or (l.status = 'expired' and l.password_ciphertext is not null))
				and (s.daily_at is null or s.daily_at < now() - make_interval(secs => $1))
				and (s.running_since is null or s.running_since < now() - make_interval(secs => $2))
			order by s.daily_at nulls first, l.user_id limit 500`, DailyEvery.Seconds(), claimTTL.Seconds())
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[int64])
		return err
	})
	if err != nil {
		return nil, err
	}
	res := &CronResult{Due: len(ids)}
	down := 0
	for i, id := range ids {
		if ctx.Err() != nil {
			res.Left = len(ids) - i
			break
		}
		if i > 0 && UserPause > 0 {
			select {
			case <-ctx.Done():
			case <-time.After(UserPause):
			}
		}
		_, err := Sync(ctx, id, ModeDaily)
		if errors.Is(err, ErrDown) {
			down++
		} else {
			down = 0
		}
		switch {
		case err == nil:
			res.Synced++
		case errors.Is(err, ErrExpired):
			res.Expired++
		case errors.Is(err, errBusy), errors.Is(err, errSyncSuperseded):
		case ctx.Err() != nil:
			res.Left = len(ids) - i // cut by the budget: this student goes first next time
			return res, nil
		default:
			log.Printf("platonus live: cron: user %d: %s", id, shortErr(err))
			res.Failed++
		}
		if down >= CronBreaker {
			res.Stopped, res.Left = true, len(ids)-i-1
			log.Printf("platonus live: cron: Platonus down for %d students in a row, run stopped", down)
			break
		}
	}
	return res, nil
}

/* ---------- gradebook of another term ---------- */

// GradebookEvery: one live gradebook fetch per student in this window; the stored copy otherwise.
var GradebookEvery = 20 * time.Second

// gradebookTerm: GET /api/me/platonus/gradebook?year=<start year>&term=<1|2|-1|-2> -> {data, fetchedAt, cached}.
// Read live from the JSP page (the same parser as the daily sync), kept as 'gradebook:<year>:<term>'. No «new mark»
// messages from here.
func gradebookTerm(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	year, err1 := strconv.Atoi(r.URL.Query().Get("year"))
	term, err2 := strconv.Atoi(r.URL.Query().Get("term"))
	if err1 != nil || err2 != nil || year < 2000 || year > 2100 || (term != 1 && term != 2 && term != -1 && term != -2) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid", httpx.Msg{KK: "Жыл мен семестрді тізімнен таңдаңыз.", RU: "Выберите год и семестр из списка."})
		return
	}
	kind := fmt.Sprintf("gradebook:%d:%d", year, term)
	cached, had, err := loadSnap(ctx, u.ID, kind)
	if err != nil {
		fail(w, r, "gradebook cache", err)
		return
	}
	serveCached := func(extra map[string]any) {
		out := map[string]any{"data": cached.Data, "fetchedAt": cached.FetchedAt, "cached": true}
		for k, v := range extra {
			out[k] = v
		}
		httpx.JSON(w, http.StatusOK, out)
	}
	if ok, retry := ratelimit.Allow(ctx, "platonus:gb:"+strconv.FormatInt(u.ID, 10), 1, GradebookEvery); !ok {
		if had {
			serveCached(nil)
			return
		}
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
		return
	}
	t, err := open(ctx, u.ID)
	if err != nil {
		if had && errors.Is(err, ErrExpired) {
			serveCached(map[string]any{"expired": true})
			return
		}
		fail(w, r, "gradebook open", err)
		return
	}
	var opts []legacy.FetchOption
	var card Card
	if ok, _ := loadOne(ctx, u.ID, KindCard, &card); ok && card.StudentID > 0 {
		opts = append(opts, legacy.WithStudentID(strconv.FormatInt(card.StudentID, 10)))
	}
	var g *legacy.Gradebook
	err = legacyRetry(ctx, t, func() (e error) { g, e = legacy.FetchGradebook(ctx, t, t.Base(), year, term, opts...); return e })
	if errors.Is(err, legacy.ErrSessionExpired) {
		if herr := t.health(ctx); errors.Is(herr, ErrExpired) {
			err = ErrExpired
		}
	}
	if err != nil {
		if t.isExpired(err) || errors.Is(err, ErrExpired) {
			markExpired(ctx, u.ID)
			err = ErrExpired
		}
		if had {
			extra := map[string]any{}
			if errors.Is(err, ErrExpired) {
				extra["expired"] = true
			}
			serveCached(extra)
			return
		}
		fail(w, r, "gradebook", err)
		return
	}
	v := gradebookView(g)
	if err := observeGradebook(ctx, u.ID, v); err != nil {
		fail(w, r, "grade history", err)
		return
	}
	if err := saveSnapshot(ctx, u.ID, kind, v, ""); err != nil {
		fail(w, r, "gradebook save", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"data": v, "fetchedAt": time.Now().UTC(), "cached": false})
}
