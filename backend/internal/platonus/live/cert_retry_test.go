package live

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/ssc"
)

const certPath = "/api/me/platonus/certificates"

func TestCertificateRetryAfterInterruptedPreflight(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	m.listFailOnce.Store(true)
	m.statusAfterSubmit.Store(ssc.StatusIssued)
	const key = "preflight-retry"
	first := call(t, http.MethodPost, certPath, uid, certBodyOK(), IdempotencyHeader, key)
	if first.Code != 502 || m.creates.Load() != 0 || m.submits.Load() != 0 {
		t.Fatalf("failed preflight: %d %s", first.Code, first.Body)
	}
	if state := scalar[string](t, `select state from platonus_cert_requests where user_id = $1`, uid); state != "preflight" {
		t.Fatal(state)
	}
	changed := certBodyOK()
	changed["orgName"] = "Changed recipient"
	if w := call(t, http.MethodPost, certPath, uid, changed, IdempotencyHeader, key); w.Code != 409 || w.code() != "cert_idempotency_mismatch" {
		t.Fatalf("changed request: %d %s", w.Code, w.Body)
	}
	w := call(t, http.MethodPost, certPath, uid, certBodyOK(), IdempotencyHeader, key)
	if w.Code != 201 || w.json(t)["state"] != "ready" || m.creates.Load() != 1 || m.submits.Load() != 1 {
		t.Fatalf("retry: %d %s, creates %d submits %d", w.Code, w.Body, m.creates.Load(), m.submits.Load())
	}
	if n := scalar[int](t, `select count(*) from platonus_cert_requests where user_id = $1`, uid); n != 1 {
		t.Fatalf("reservations %d", n)
	}
}

func TestCertificateDroppedCreateCannotAdoptIndependentApplications(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	m.dropCreateReply.Store(true)
	const key = "lost-create"
	assertUnknown := func(k string) {
		t.Helper()
		w := call(t, http.MethodPost, certPath, uid, certBodyOK(), IdempotencyHeader, k)
		if w.Code != 202 || w.json(t)["state"] != "unknown" || w.json(t)["applicationId"] != nil {
			t.Fatalf("ambiguous create: %d %s", w.Code, w.Body)
		}
		if m.creates.Load() != 1 || m.submits.Load() != 0 {
			t.Fatalf("unexpected retry: creates %d submits %d", m.creates.Load(), m.submits.Load())
		}
	}
	assertUnknown(key)
	assertUnknown("other-create")

	// The original POST has no receipt. A sole matching application made
	// directly in the portal cannot be attributed to SIVA, in any status.
	m.createdVisible.Store(true)
	for _, status := range []int{ssc.StatusSaved, ssc.StatusIssued} {
		m.independentStatus.Store(int32(status))
		assertUnknown(key)
		assertUnknown("other-create")
	}
	if state := scalar[string](t, `select state from platonus_cert_requests where user_id = $1`, uid); state != "creating" {
		t.Fatalf("fence released: %s", state)
	}
	other := student(t, false, "business")
	if err := db.WithUser(ctx(), other, func(tx pgx.Tx) error {
		var count int
		if err := tx.QueryRow(ctx(), `select count(*) from platonus_cert_requests where user_id = $1`, uid).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			t.Errorf("another SIVA account saw %d requests", count)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCertificateMalformedRefusalDoesNotReleaseCreateFence(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	m.listEmpty.Store(true)
	m.createReply.Store(`{"message":false,"messageType":1}`)
	for _, key := range []string{"malformed-create", "malformed-create", "separate-key"} {
		w := call(t, http.MethodPost, certPath, uid, certBodyOK(), IdempotencyHeader, key)
		if w.Code != 202 || w.json(t)["state"] != "unknown" || m.creates.Load() != 1 || m.submits.Load() != 0 {
			t.Fatalf("malformed refusal: %d %s", w.Code, w.Body)
		}
	}
}

func TestCertificateRetriesKnownDraftBeforeSubmit(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	m.statusAfterSubmit.Store(ssc.StatusAccepted)
	m.createdVisible.Store(true)
	m.draftLoadFail.Store(true)
	const key = "known-draft"
	w := call(t, http.MethodPost, certPath, uid, certBodyOK(), IdempotencyHeader, key)
	if w.Code != 502 || m.creates.Load() != 1 || m.submits.Load() != 0 {
		t.Fatalf("draft load: %d %s", w.Code, w.Body)
	}
	m.providerStudentID.Store(2002)
	for _, k := range []string{key, "takeover-draft"} {
		w = call(t, http.MethodPost, certPath, uid, certBodyOK(), IdempotencyHeader, k)
		if w.Code != 409 || w.code() != "cert_account_changed" || m.submits.Load() != 0 {
			t.Fatalf("draft belongs to original account: %d %s", w.Code, w.Body)
		}
	}
	m.providerStudentID.Store(0)
	w = call(t, http.MethodPost, certPath, uid, certBodyOK(), IdempotencyHeader, key)
	if w.Code != 201 || m.creates.Load() != 1 || m.submits.Load() != 1 {
		t.Fatalf("draft retry: %d %s", w.Code, w.Body)
	}
}

type rotateBeforeCertificateWrite struct {
	Session
	path   string
	rotate func()
}

func (s rotateBeforeCertificateWrite) Do(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, s.path) {
		s.rotate()
		return nil, &auth.PlatonusDispatchPrevented{Cause: auth.ErrSessionExpired}
	}
	return s.Session.Do(r)
}

func TestCertificateRestoresCheckpointAfterUnsentWrite(t *testing.T) {
	for _, tc := range []struct {
		path, checkpoint, restored string
		creates                    int32
	}{
		{"/create", "creating", "preflight", 0},
		{"/submit", "submitting", "draft", 1},
	} {
		t.Run(tc.restored, func(t *testing.T) {
			m := newMini(t)
			uid := readyStudent(t, m, "business")
			m.createdVisible.Store(true)
			m.statusAfterSubmit.Store(ssc.StatusIssued)
			openOriginal := openCertificateSession
			t.Cleanup(func() { openCertificateSession = openOriginal })
			openCertificateSession = func(ctx context.Context, userID int64) (Session, error) {
				s, err := openOriginal(ctx, userID)
				if err != nil {
					return nil, err
				}
				return rotateBeforeCertificateWrite{Session: s, path: tc.path, rotate: func() {
					if state := scalar[string](t, `select state from platonus_cert_requests where user_id = $1`, uid); state != tc.checkpoint {
						t.Fatalf("local pin checked before the durable checkpoint: %s", state)
					}
					exec(t, `update platonus_links set session_ciphertext = session_ciphertext || '-refreshed' where user_id = $1`, uid)
				}}, nil
			}
			const key = "local-pin-rotation"
			w := call(t, http.MethodPost, certPath, uid, certBodyOK(), IdempotencyHeader, key)
			if w.Code != 409 || w.code() != "platonus_expired" || m.creates.Load() != tc.creates || m.submits.Load() != 0 {
				t.Fatalf("blocked write: %d %s creates %d submits %d", w.Code, w.Body, m.creates.Load(), m.submits.Load())
			}
			if state := scalar[string](t, `select state from platonus_cert_requests where user_id = $1`, uid); state != tc.restored {
				t.Fatalf("checkpoint was not restored: %s", state)
			}
			openCertificateSession = openOriginal
			w = call(t, http.MethodPost, certPath, uid, certBodyOK(), IdempotencyHeader, key)
			if w.Code != 201 || m.creates.Load() != 1 || m.submits.Load() != 1 {
				t.Fatalf("resumed write: %d %s creates %d submits %d", w.Code, w.Body, m.creates.Load(), m.submits.Load())
			}
		})
	}
}

func TestCertificateDraftOnlyIsReconciledWithoutResubmission(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	before := certServiceProof(t)
	m.submitReply.Store(`{"message":`)
	m.statusAfterSubmit.Store(ssc.StatusSaved)
	const key = "draft-only"
	for _, k := range []string{key, key, "pending-new-key"} {
		w := call(t, http.MethodPost, certPath, uid, certBodyOK(), IdempotencyHeader, k)
		if w.Code != 202 || w.json(t)["state"] != "unknown" || w.json(t)["applicationId"] != float64(900777) {
			t.Fatalf("draft-only: %d %s", w.Code, w.Body)
		}
	}
	if got := certServiceProof(t); got != before {
		t.Fatalf("unconfirmed submission incremented proof: %d -> %d", before, got)
	}
	m.statusAfterSubmit.Store(ssc.StatusAccepted)
	// The web's list refresh can reconcile by ID even if the original form has closed.
	if w := call(t, http.MethodGet, certPath, uid, nil); w.Code != 200 {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	for i := 0; i < 2; i++ {
		w := call(t, http.MethodPost, certPath, uid, certBodyOK(), IdempotencyHeader, key)
		if w.Code != 201 || w.Header().Get("Idempotent-Replay") != "true" || w.json(t)["state"] != "pending" {
			t.Fatalf("confirmed replay: %d %s", w.Code, w.Body)
		}
	}
	if m.creates.Load() != 1 || m.submits.Load() != 1 || certServiceProof(t) != before+1 {
		t.Fatalf("creates %d submits %d proof %d (before %d)", m.creates.Load(), m.submits.Load(), certServiceProof(t), before)
	}
}

func TestCertificateReconciliationRequiresOriginalProviderOwner(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	before := certServiceProof(t)
	m.submitReply.Store(`{"message":{"messageType":1}}`)
	m.statusAfterSubmit.Store(ssc.StatusSaved)
	const key = "bound-submission"
	w := call(t, http.MethodPost, certPath, uid, certBodyOK(), IdempotencyHeader, key)
	ref := w.json(t)["trackingRef"]
	if w.Code != 202 || ref == nil || ref == "" {
		t.Fatalf("uncertain submission: %d %s", w.Code, w.Body)
	}
	m.providerStudentID.Store(2002)
	m.statusAfterSubmit.Store(ssc.StatusIssued)
	if w := call(t, http.MethodGet, certPath+"?trackApplication=900777", uid, nil); w.Code != 200 || w.json(t)["trackingRef"] == ref {
		t.Fatalf("other account list matched the original reference: %d %s", w.Code, w.Body)
	}
	if w := call(t, http.MethodPost, certPath, uid, certBodyOK(), IdempotencyHeader, key); w.Code != 409 || w.code() != "cert_account_changed" {
		t.Fatalf("other account reconciliation: %d %s", w.Code, w.Body)
	}
	if state := scalar[string](t, `select state from platonus_cert_requests where user_id = $1`, uid); state != "submitting" || certServiceProof(t) != before {
		t.Fatalf("other account resolved the ledger: %s", state)
	}
	m.providerStudentID.Store(0)
	w = call(t, http.MethodPost, certPath, uid, certBodyOK(), IdempotencyHeader, key)
	if w.Code != 201 || w.json(t)["state"] != "ready" || w.json(t)["trackingRef"] != ref || m.submits.Load() != 1 || certServiceProof(t) != before+1 {
		t.Fatalf("original account reconciliation: %d %s", w.Code, w.Body)
	}
}

func TestCertificateReplaysAfterDatabaseFailureFollowingSubmit(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	before := certServiceProof(t)
	m.statusAfterSubmit.Store(ssc.StatusIssued)
	exec(t, `create function test_fail_cert_resolution() returns trigger language plpgsql as $$
		begin raise exception 'test failure during certificate resolution'; end $$`)
	exec(t, `create trigger test_fail_cert_resolution before update on platonus_cert_requests
		for each row when (old.state = 'submitting' and new.state = 'ready') execute function test_fail_cert_resolution()`)
	t.Cleanup(func() { exec(t, `drop function test_fail_cert_resolution() cascade`) })
	const key = "write-failure"
	w := call(t, http.MethodPost, certPath, uid, certBodyOK(), IdempotencyHeader, key)
	if w.Code != 503 || w.code() != "cert_persistence_failed" || !strings.Contains(w.Body.String(), "№900777") || certServiceProof(t) != before {
		t.Fatalf("persistence failure: %d %s", w.Code, w.Body)
	}
	if id := scalar[int](t, `select application_id from platonus_cert_requests where user_id = $1 and state = 'submitting'`, uid); id != 900777 {
		t.Fatalf("checkpoint ID %d", id)
	}
	exec(t, `drop trigger test_fail_cert_resolution on platonus_cert_requests`)
	w = call(t, http.MethodPost, certPath, uid, certBodyOK(), IdempotencyHeader, key)
	if w.Code != 201 || w.json(t)["state"] != "ready" || m.creates.Load() != 1 || m.submits.Load() != 1 || certServiceProof(t) != before+1 {
		t.Fatalf("retry: %d %s, creates %d submits %d", w.Code, w.Body, m.creates.Load(), m.submits.Load())
	}
}

func TestCertificateLegacyZeroStatusIsUncertain(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	const key = "historical-error"
	exec(t, `insert into platonus_cert_requests (user_id, service_id, languages, idempotency_key, state, response, created_at)
		values ($1, 73, '{2}', $2, 'failed', '{"status":0,"body":null}', now()-interval '1 minute')`, uid, key)
	w := call(t, http.MethodPost, certPath, uid, certBodyOK(), IdempotencyHeader, key)
	if w.Code != 202 || w.json(t)["state"] != "unknown" || m.creates.Load() != 0 || m.submits.Load() != 0 {
		t.Fatalf("legacy ambiguity: %d %s", w.Code, w.Body)
	}
}

func certServiceProof(t *testing.T) int {
	t.Helper()
	return scalar[int](t, `select coalesce((select successes from platonus_service_success where service_id = 73), 0)`)
}

func TestApplicationViewRequiresRecognizedSubmissionStatus(t *testing.T) {
	for _, status := range []int{0, ssc.StatusSaved, 99} {
		if app := applicationView(ssc.Application{ID: 10, ServiceID: 73, StatusID: status}); app.State != "unknown" {
			t.Fatalf("unverified SSC status %d was presented as %s", status, app.State)
		}
	}
}
