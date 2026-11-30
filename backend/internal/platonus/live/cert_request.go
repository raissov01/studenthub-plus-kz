package live

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/ssc"
)

var (
	msgCertKeyReused = httpx.Msg{KK: "Бұл сұраныс кілті басқа өтінішке тиесілі.", RU: "Этот ключ запроса относится к другой заявке."}
	msgCertAccount   = httpx.Msg{
		KK: "Өтінішті тексеру үшін оны бастаған Platonus есептік жазбасын қосыңыз.",
		RU: "Чтобы проверить заявку, подключите учётную запись Platonus, в которой она была начата.",
	}
	msgCertPrevious = httpx.Msg{KK: "Алдыңғы өтініш Platonus-та табылды. Нөмірі: %d.", RU: "Предыдущая заявка найдена в Platonus. Номер: %d."}
)

var errCertCheckpoint = errors.New("platonus: certificate checkpoint failed")

type certRun struct {
	w     http.ResponseWriter
	r     *http.Request
	ctx   context.Context
	uid   int64
	in    instituteInfo
	row   *certRequest
	t     *tracked
	owner []byte
	cl    *ssc.Client
}

func runCertRequest(w http.ResponseWriter, r *http.Request, uid int64, key string, in instituteInfo, req ssc.CertificateRequest, row *certRequest) {
	if err := req.Validate(); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "invalid", msgCertBad)
		return
	}
	fingerprint := certFingerprint(uid, req)
	if row != nil && (row.service != req.ServiceID || (row.fingerprint != nil && !hmac.Equal(row.fingerprint, fingerprint))) {
		httpx.Error(w, r, http.StatusConflict, "cert_idempotency_mismatch", msgCertKeyReused)
		return
	}

	// Advisory locking covers all writes for the student. A durable unresolved row
	// also fences new keys for its service after the lock holder exits.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), CertCreateTimeout)
	defer cancel()
	original := row
	if row == nil || row.state == "preflight" {
		active, err := unresolvedCertRequest(ctx, uid, req.ServiceID)
		if err != nil {
			certPersistenceFailure(w, r, 0, err)
			return
		}
		if active != nil {
			row = active
		}
	}
	if row != nil && row.state == "reserved" && time.Since(row.started) < pendingBlock {
		httpx.Error(w, r, http.StatusConflict, "cert_in_progress", msgInProgress)
		return
	}
	c := certRun{w: w, r: r, ctx: ctx, uid: uid, in: in, row: row}
	if row != nil && row.providerOwner == nil {
		// Historical rows cannot establish which account an unfinished write affected.
		c.unknown(0)
		return
	}
	t, err := openCertificate(ctx, uid)
	if err != nil {
		fail(w, r, "cert open", err)
		return
	}
	c.t = t
	c.owner, err = certificateOwner(ctx, uid, t)
	if err != nil {
		c.upstreamFailure("cert owner", err)
		return
	}
	if (row != nil && !hmac.Equal(c.owner, row.providerOwner)) ||
		(original != nil && !hmac.Equal(c.owner, original.providerOwner)) {
		httpx.Error(w, r, http.StatusConflict, "cert_account_changed", msgCertAccount)
		return
	}
	if row != nil && row.state == "creating" {
		// The university has not returned an application ID. Its list has
		// no field linking an independently created application to this POST.
		c.unknown(0)
		return
	}
	c.cl = t.sscClient(platonusLang, ssc.WithPollInterval(CertPoll), ssc.WithBeforeSubmit(func(ctx context.Context, id int) error {
		if err := c.row.checkpoint(ctx, "submitting", id); err != nil {
			return fmt.Errorf("%w: %w", errCertCheckpoint, err)
		}
		return nil
	}))
	if c.row == nil {
		if !c.reserve(key, req, fingerprint, nil, nil, certResponse{}) {
			return
		}
		row = c.row
	}

	apps, err := c.cl.ListApplications(ctx)
	if err != nil {
		if row.state != "preflight" {
			c.unknown(row.appID)
		} else {
			c.upstreamFailure("cert list", err)
		}
		return
	}

	sameRequest := row.key == key && (key != "" || hmac.Equal(row.fingerprint, fingerprint))
	if row.state == "submitting" {
		c.reconcile(findCertApplication(apps, row.appID, row.service), sameRequest)
		return
	}

	if row.state == "draft" {
		a := findCertApplication(apps, row.appID, row.service)
		switch {
		case a.StatusID == ssc.StatusSaved:
			if !sameRequest {
				// A newly confirmed form may take over a draft whose submit never started.
				if !c.reserve(key, req, fingerprint, row, original, c.previous(a)) {
					return
				}
			}
		case ssc.SubmittedStatus(a.StatusID) || a.Failed():
			c.finish("rejected", a.ID, c.previous(a), 0)
			return
		default:
			c.unknown(row.appID)
			return
		}
		c.submit(req)
		return
	}

	if original != nil {
		used, err := certsToday(ctx, uid)
		if err != nil {
			certPersistenceFailure(w, r, 0, err)
			return
		}
		if used >= CertPerDay {
			c.dailyLimit()
			return
		}
	}
	if a, ok := openApplication(apps, in.Service); ok {
		if a.StatusID != ssc.StatusSaved {
			c.openApplication(a, "")
			return
		}
		if c.saveDraft(a.ID) {
			c.submit(req)
		}
		return
	}

	if err := c.row.checkpoint(ctx, "creating", 0); err != nil {
		certPersistenceFailure(w, r, 0, err)
		return
	}
	id, err := c.cl.CreateDraft(ctx, req.ServiceID)
	if err == nil {
		if c.saveDraft(id) {
			c.submit(req)
		}
		return
	}
	if ssc.DispatchPrevented(err) {
		c.restoreUnsent("preflight", 0, err)
		return
	}
	var pe *ssc.PlatonusError
	if errors.As(err, &pe) {
		// An application can appear between the preflight and the create POST.
		if fresh, err := c.cl.ListApplications(ctx); err == nil {
			if a, ok := openApplication(fresh, in.Service); ok {
				if a.StatusID != ssc.StatusSaved {
					c.openApplication(a, pe.Text)
				} else if c.saveDraft(a.ID) {
					c.submit(req)
				}
				return
			}
		}
		c.reject(0, pe.Text)
		return
	}
	c.unknown(0)
}

func (c *certRun) reserve(key string, req ssc.CertificateRequest, fingerprint []byte, take, resume *certRequest, replaced certResponse) bool {
	row, capped, err := reserveCert(c.ctx, c.uid, key, req, fingerprint, c.owner, take, resume, replaced)
	if err != nil {
		appID := 0
		if take != nil {
			appID = take.appID
		}
		certPersistenceFailure(c.w, c.r, appID, err)
		return false
	}
	if capped {
		c.dailyLimit()
		return false
	}
	c.row = row
	return true
}

func (c *certRun) dailyLimit() {
	c.w.Header().Set("Retry-After", "3600")
	httpx.Error(c.w, c.r, http.StatusTooManyRequests, "cert_daily_limit", msgCertLimit)
}

func certificateOwner(ctx context.Context, uid int64, t *tracked) ([]byte, error) {
	rest, err := t.restClient(platonusLang)
	if err != nil {
		return nil, err
	}
	card, err := rest.StudentCard(ctx)
	if err != nil {
		return nil, err
	}
	studentID := card.StudentID
	if studentID <= 0 {
		studentID, err = rest.PersonID(ctx)
		if err != nil {
			return nil, err
		}
		if studentID <= 0 {
			return nil, errors.New("platonus: certificate account identity missing")
		}
	}
	mac := hmac.New(sha256.New, auth.PlatonusSessionKey())
	fmt.Fprintf(mac, "platonus-certificate-owner-v1:%d:%s:%d", uid, t.Base(), studentID)
	return mac.Sum(nil), nil
}

func (c *certRun) saveDraft(id int) bool {
	if err := c.row.checkpoint(c.ctx, "draft", id); err != nil {
		certPersistenceFailure(c.w, c.r, id, err)
		return false
	}
	return true
}

func (c *certRun) submit(req ssc.CertificateRequest) {
	row := c.row
	res, err := c.cl.SubmitDraft(c.ctx, req, row.appID)
	if err != nil {
		var pe *ssc.PlatonusError
		switch {
		case errors.As(err, &pe):
			c.reject(row.appID, pe.Text)
		case errors.Is(err, errCertCheckpoint):
			certPersistenceFailure(c.w, c.r, row.appID, err)
		case ssc.DispatchPrevented(err) && row.state == "submitting":
			c.restoreUnsent("draft", row.appID, err)
		case errors.Is(err, ssc.ErrStudentIDsMissing):
			// No submit was sent. Retry the same known draft if the university
			// fills in the missing information later.
			httpx.JSON(c.w, http.StatusConflict, map[string]any{"error": map[string]any{
				"code": "platonus_student_ids_missing", "message": msgText(c.r, msgIDsMissing), "applicationId": row.appID}})
		case errors.Is(err, ssc.ErrNotDraft):
			if apps, err := c.cl.ListApplications(c.ctx); err == nil {
				if a := findCertApplication(apps, row.appID, row.service); ssc.SubmittedStatus(a.StatusID) || a.Failed() {
					c.finish("rejected", a.ID, c.previous(a), 0)
					return
				}
			}
			c.unknown(row.appID)
		case errors.Is(err, ssc.ErrSubmissionUnconfirmed):
			if apps, err := c.cl.ListApplications(c.ctx); err == nil {
				storeCertList(c.ctx, c.uid, applicationsView(apps))
				c.reconcile(findCertApplication(apps, row.appID, row.service), true)
			} else {
				c.unknown(row.appID)
			}
		default:
			c.upstreamFailure("cert draft", err)
		}
		return
	}

	app := applicationView(ssc.Application{ID: row.appID, ServiceID: row.service, Languages: row.languages})
	app.State = "pending" // SSC explicitly acknowledged submission even if the status has not caught up.
	if ssc.SubmittedStatus(res.StatusID) {
		app = applicationView(ssc.Application{ID: row.appID, ServiceID: row.service, Languages: row.languages, Status: res.Status, StatusID: res.StatusID})
	}
	if !app.Downloadable {
		a, _ := c.cl.WaitIssued(c.ctx, row.appID, CertWait)
		if a.ServiceID == row.service {
			if a.Failed() {
				c.reject(a.ID, a.Status)
				return
			}
			if ssc.SubmittedStatus(a.StatusID) {
				app = applicationView(a)
			}
		}
	}
	if apps, err := c.cl.ListApplications(c.ctx); err == nil {
		storeCertList(c.ctx, c.uid, applicationsView(apps))
		a := findCertApplication(apps, row.appID, row.service)
		if a.Failed() {
			c.reject(a.ID, a.Status)
			return
		}
		if ssc.SubmittedStatus(a.StatusID) {
			app = applicationView(a)
		}
	}
	c.finish(app.State, app.ID, certResult(http.StatusCreated, app, c.in, row.providerOwner), row.service)
}

func (c *certRun) restoreUnsent(state string, appID int, dispatchErr error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.ctx), 5*time.Second)
	defer cancel()
	if err := c.row.checkpoint(ctx, state, appID); err != nil {
		certPersistenceFailure(c.w, c.r, appID, err)
		return
	}
	if c.t.isExpired(dispatchErr) {
		c.upstreamFailure("cert dispatch", dispatchErr)
		return
	}
	certPersistenceFailure(c.w, c.r, appID, dispatchErr)
}

func (c *certRun) upstreamFailure(what string, err error) {
	if c.t.isExpired(err) {
		fail(c.w, c.r, what, ErrExpired)
		return
	}
	log.Printf("platonus live: %s: %s", what, errClass(err))
	httpx.Error(c.w, c.r, http.StatusBadGateway, "platonus_unavailable", msgUnavailable)
}

func findCertApplication(apps []ssc.Application, id, service int) ssc.Application {
	for _, a := range apps {
		if a.ID > 0 && a.ID == id && a.ServiceID == service {
			return a
		}
	}
	return ssc.Application{}
}

func (c *certRun) reconcile(a ssc.Application, sameKey bool) {
	state, response, proven, confirmed := reconciledCertOutcome(c.r, c.row, a, c.in)
	if !confirmed {
		c.unknown(c.row.appID)
		return
	}
	if err := c.row.resolve(c.ctx, state, a.ID, response, proven); err != nil {
		certPersistenceFailure(c.w, c.r, a.ID, err)
		return
	}
	if !sameKey {
		response = c.previous(a)
	}
	httpx.JSON(c.w, response.Status, response.Body)
}

func reconciledCertOutcome(r *http.Request, row *certRequest, a ssc.Application, in instituteInfo) (state string, response certResponse, proven int, confirmed bool) {
	switch {
	case a.Failed():
		return "rejected", certRejection(r, a.ID, a.Status), 0, true
	case ssc.SubmittedStatus(a.StatusID):
		app := applicationView(a)
		if row.state == "submitting" {
			proven = row.service
		}
		return app.State, certResult(http.StatusCreated, app, in, row.providerOwner), proven, true
	}
	return "", certResponse{}, 0, false
}

func (c *certRun) previous(a ssc.Application) certResponse {
	return respondCert(http.StatusConflict, map[string]any{"error": map[string]any{
		"code": "platonus_open_application", "message": fmt.Sprintf(msgText(c.r, msgCertPrevious), a.ID), "applicationId": a.ID,
		"statusId": a.StatusID, "status": clip(a.Status, 60)}})
}

func (c *certRun) openApplication(a ssc.Application, platonusMsg string) {
	body := map[string]any{"code": "platonus_open_application", "message": fmt.Sprintf(msgText(c.r, msgOpenApp), clip(a.Status, 60)),
		"applicationId": a.ID, "statusId": a.StatusID, "status": clip(a.Status, 60)}
	if platonusMsg != "" {
		body["platonusMessage"] = clip(platonusMsg, 300)
	}
	c.finish("rejected", 0, respondCert(http.StatusConflict, map[string]any{"error": body}), 0)
}

func certResult(status int, app Application, in instituteInfo, owner []byte) certResponse {
	return respondCert(status, map[string]any{"application": app, "state": app.State, "applicationId": app.ID, "institute": in,
		"trackingRef": certTrackingReference(owner, app.ID)})
}

func certRejection(r *http.Request, appID int, msg string) certResponse {
	return respondCert(http.StatusUnprocessableEntity, map[string]any{"error": map[string]any{
		"code": "platonus_rejected", "message": msgText(r, msgRejected), "platonusMessage": clip(msg, 300), "applicationId": appID}})
}

func (c *certRun) reject(appID int, msg string) {
	c.finish("rejected", appID, certRejection(c.r, appID, msg), 0)
}

func (c *certRun) unknown(appID int) {
	body := map[string]any{"state": "unknown", "institute": c.in}
	if appID > 0 {
		a := applicationView(ssc.Application{ID: appID, ServiceID: c.row.service, Languages: c.row.languages})
		a.State = "unknown"
		body["application"], body["applicationId"] = a, appID
		body["trackingRef"] = certTrackingReference(c.row.providerOwner, appID)
	}
	httpx.JSON(c.w, http.StatusAccepted, body)
}

func (c *certRun) finish(state string, appID int, resp certResponse, proven int) {
	if err := c.row.resolve(c.ctx, state, appID, resp, proven); err != nil {
		certPersistenceFailure(c.w, c.r, appID, err)
		return
	}
	httpx.JSON(c.w, resp.Status, resp.Body)
}

func storeCertList(ctx context.Context, uid int64, apps Applications) {
	if err := saveSnapshot(ctx, uid, KindApplications, apps, ""); err != nil {
		log.Printf("platonus live: cert snapshot: %s", errClass(err))
	}
}

// Only a fresh provider list can advance an uncertain submission. The same
// lock serializes this with POST replay and keeps service proof exactly once.
func reconcileListedCertificates(r *http.Request, uid int64, t *tracked, owner []byte, apps []ssc.Application) {
	ids := make([]int, 0, len(apps))
	for _, a := range apps {
		if a.ID > 0 && (ssc.SubmittedStatus(a.StatusID) || a.Failed()) {
			ids = append(ids, a.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	locked, release, err := sessionLock(ctx, certLockKey(uid))
	if err != nil {
		log.Printf("platonus live: cert reconciliation lock: %s", errClass(err))
		return
	}
	if !locked {
		return
	}
	defer release()
	pool, err := db.Pool(ctx)
	if err != nil {
		log.Printf("platonus live: cert reconciliation: %s", errClass(err))
		return
	}
	rows, err := pool.Query(ctx, `select `+certRequestColumns+` from platonus_cert_requests
		where user_id = $1 and state = 'submitting' and provider_owner is not null and application_id = any($2)`, uid, ids)
	if err != nil {
		log.Printf("platonus live: cert reconciliation: %s", errClass(err))
		return
	}
	pending, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*certRequest, error) {
		return scanCertRequest(row)
	})
	if err != nil {
		log.Printf("platonus live: cert reconciliation: %s", errClass(err))
		return
	}
	if len(pending) == 0 {
		return
	}
	if len(owner) == 0 {
		owner, err = certificateOwner(ctx, uid, t)
		if err != nil {
			log.Printf("platonus live: cert reconciliation owner: %s", errClass(err))
			return
		}
	}
	for _, row := range pending {
		if !hmac.Equal(owner, row.providerOwner) {
			continue
		}
		a := findCertApplication(apps, row.appID, row.service)
		in := instituteInfo{Key: instituteOfService(row.service), Service: row.service}
		state, response, proven, confirmed := reconciledCertOutcome(r, row, a, in)
		if confirmed {
			if err := row.resolve(ctx, state, a.ID, response, proven); err != nil {
				log.Printf("platonus live: cert reconciliation: %s", errClass(err))
			}
		}
	}
}
