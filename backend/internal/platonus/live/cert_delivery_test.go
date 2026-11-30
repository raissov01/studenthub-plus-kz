package live

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/ssc"
)

type deliveryFixtureSession struct {
	Session
	generation string
}

func (s deliveryFixtureSession) LinkGeneration() string { return s.generation }

func TestWACertificatePDFRejectsRelinkWithCollidingApplicationID(t *testing.T) {
	m := newMini(t)
	uid := readyStudent(t, m, "business")
	u := &auth.User{ID: uid}
	originalRead := openCertificateReadSession
	t.Cleanup(func() { openCertificateReadSession = originalRead })
	openCertificateReadSession = func(ctx context.Context, userID int64) (Session, error) {
		session, err := openCertificateSession(ctx, userID)
		if err != nil {
			return nil, err
		}
		generation := scalar[string](t, `select link_generation::text from platonus_links where user_id = $1`, userID)
		return deliveryFixtureSession{Session: session, generation: generation}, nil
	}
	t0, err := openCertificateReader(ctx(), uid)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := certificateOwner(ctx(), uid, t0)
	if err != nil {
		t.Fatal(err)
	}
	const appID = 900001 // the mock lists this issued certificate for either account
	ref := certTrackingReference(owner, appID)
	generation := t0.s.(deliveryFixtureSession).generation
	exec(t, `update platonus_links set link_generation=gen_random_uuid() where user_id=$1`, uid)
	m.providerStudentID.Store(2002)
	beforeDetail := m.appGets.Load()
	beforePDF := m.count("GET /rest/student_service_centre/ssc_application_card/downloadReadyDoc/")
	for _, trackingRef := range []string{"", ref} {
		res := WACertificatePDF(ctx(), u, appID, "kz", trackingRef)
		if res.Status != http.StatusGone || res.LinkGeneration != "" || m.appGets.Load() != beforeDetail ||
			m.count("GET /rest/student_service_centre/ssc_application_card/downloadReadyDoc/") != beforePDF {
			t.Fatalf("wrong provider or missing binding reached the PDF: status %d", res.Status)
		}
	}
	m.providerStudentID.Store(0)
	for _, status := range []int32{ssc.StatusSaved, ssc.StatusInWork, 99} {
		m.pdfDetailStatus.Store(status)
		res := WACertificatePDF(ctx(), u, appID, "kz", ref)
		if res.Status != http.StatusConflict || m.count("GET /rest/student_service_centre/ssc_application_card/downloadReadyDoc/") != beforePDF {
			t.Fatalf("status %d reached the PDF preview: %d", status, res.Status)
		}
	}
	m.pdfDetailStatus.Store(0)
	// Reconnecting the original provider allows a new fetch with its current
	// generation. It cannot authorize the old generation already in outbox.
	res := WACertificatePDF(ctx(), u, appID, "kz", ref)
	if res.Status != http.StatusOK || res.LinkGeneration == "" || res.LinkGeneration == generation || !strings.HasPrefix(string(res.Body), "%PDF-") {
		t.Fatalf("restored account could not fetch bound PDF: status %d, generation %q", res.Status, res.LinkGeneration)
	}
	exec(t, `update platonus_links set session_ciphertext='v1:fixture:refreshed' where user_id=$1`, uid)
	refreshed := WACertificatePDF(ctx(), u, appID, "kz", ref)
	if refreshed.Status != http.StatusOK || refreshed.LinkGeneration != res.LinkGeneration {
		t.Fatalf("routine refresh changed the delivery binding: status %d", refreshed.Status)
	}
}
