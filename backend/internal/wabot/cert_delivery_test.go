package wabot

import (
	"context"
	"net/http"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
)

const testCertificateTrackingRef = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const otherCertificateTrackingRef = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func certDeliveryLink(t *testing.T, uid int64) string {
	t.Helper()
	var generation string
	err := db.QueryRow(context.Background(), `insert into platonus_links(user_id, host, login_mask, session_ciphertext)
		values ($1,'platonus.kazatu.kz','x.***li','v1:fixture:fixture') returning link_generation::text`, uid).Scan(&generation)
	if err != nil {
		t.Fatal(err)
	}
	return generation
}

func testPendingCount(t *testing.T, uid int64) int {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(), `select count(*) from wa_cert_pending where user_id=$1`, uid).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPendingCertificateDropsUnboundAndWrongAccount(t *testing.T) {
	ctx := context.Background()
	s := env(t, true)
	uid := newUser(t, "ru")
	linkChat(t, s, uid, nextChat(false))
	certDeliveryLink(t, uid)
	f := useTools(t)
	f.pdfStatus = http.StatusGone
	agentFixtureExec(t, `insert into wa_cert_pending(user_id, application_id, next_at)
		values ($1, 17, now()-interval '1 second')`, uid)
	if err := addPending(ctx, uid, 18, "", testCertificateTrackingRef); err != nil {
		t.Fatal(err)
	}
	agentFixtureExec(t, `update wa_cert_pending set next_at=now()-interval '1 second' where user_id=$1`, uid)
	for _, m := range pendingCerts(ctx, s) {
		if m.privateUserID == uid {
			t.Fatalf("wrong account released a certificate: %+v", m)
		}
	}
	if len(f.pdfRefs) != 1 || f.pdfRefs[0] != testCertificateTrackingRef || testPendingCount(t, uid) != 0 {
		t.Fatalf("PDF checks %v or rows remained", f.pdfRefs)
	}
}

func TestPendingCertificateRetryAndOutboxLinkGeneration(t *testing.T) {
	for _, tc := range []struct {
		name                                     string
		relinkBeforeEnqueue, relinkBeforeHandoff bool
	}{
		{name: "routine refresh keeps delivery"},
		{name: "relink after fetch", relinkBeforeEnqueue: true},
		{name: "relink after enqueue", relinkBeforeHandoff: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			s := env(t, true)
			uid := newUser(t, "ru")
			address := nextChat(false)
			linkChat(t, s, uid, address)
			f := useTools(t)
			f.pdfGeneration = certDeliveryLink(t, uid)
			if err := addPending(ctx, uid, 17, "ru", testCertificateTrackingRef); err != nil {
				t.Fatal(err)
			}
			due := func() {
				agentFixtureExec(t, `update wa_cert_pending set next_at=now()-interval '1 second' where user_id=$1`, uid)
			}
			f.pdfStatus = http.StatusBadGateway
			due()
			for _, m := range pendingCerts(ctx, s) {
				if m.privateUserID == uid {
					t.Fatal("transient failure produced a delivery")
				}
			}
			if testPendingCount(t, uid) != 1 {
				t.Fatal("transient provider failure dropped the pending row")
			}

			f.pdfStatus = http.StatusOK
			due()
			var fetched []OutMsg
			for _, m := range pendingCerts(ctx, s) {
				if m.privateUserID == uid {
					fetched = append(fetched, m)
				}
			}
			if len(fetched) != 2 || fetched[1].Document == nil || testPendingCount(t, uid) != 0 {
				t.Fatalf("expected a document and notice from retried fetch, got %d messages", len(fetched))
			}
			if len(f.pdfRefs) != 2 || f.pdfRefs[0] != testCertificateTrackingRef || f.pdfRefs[1] != testCertificateTrackingRef {
				t.Fatalf("retry did not keep the original application binding: %v", f.pdfRefs)
			}
			relink := func() {
				agentFixtureExec(t, `update platonus_links set link_generation=gen_random_uuid() where user_id=$1`, uid)
			}
			if tc.relinkBeforeEnqueue {
				relink()
			}
			if err := enqueue(ctx, s, fetched); err != nil {
				t.Fatal(err)
			}
			if tc.relinkBeforeHandoff {
				relink()
			} else if !tc.relinkBeforeEnqueue {
				agentFixtureExec(t, `update platonus_links set session_ciphertext='v1:fixture:refreshed' where user_id=$1`, uid)
			}
			var delivered []OutMsg
			for _, m := range deliverable(ctx, s) {
				if m.Chat == address {
					delivered = append(delivered, m)
				}
			}
			switch {
			case tc.relinkBeforeEnqueue || tc.relinkBeforeHandoff:
				if len(delivered) != 0 {
					t.Fatal("relinked account received the prior provider's delivery")
				}
			case len(delivered) != 2 || delivered[1].Document == nil:
				t.Fatalf("same-account refresh lost the delivery: %d messages", len(delivered))
			}
		})
	}
}

func TestPendingCertificateScopesRepeatedApplicationNumbers(t *testing.T) {
	ctx := context.Background()
	uid := newUser(t, "ru")
	for _, ref := range []string{testCertificateTrackingRef, otherCertificateTrackingRef, testCertificateTrackingRef} {
		if err := addPending(ctx, uid, 17, "ru", ref); err != nil {
			t.Fatal(err)
		}
	}
	if n := testPendingCount(t, uid); n != 2 {
		t.Fatalf("expected one check per provider binding, got %d", n)
	}
	var originalID string
	if err := db.QueryRow(ctx, `select id::text from wa_cert_pending where user_id=$1 and tracking_ref=$2`,
		uid, testCertificateTrackingRef).Scan(&originalID); err != nil {
		t.Fatal(err)
	}
	drop(ctx, pendingRow{id: originalID})
	var ref string
	if err := db.QueryRow(ctx, `select tracking_ref from wa_cert_pending where user_id=$1 and application_id=17`, uid).Scan(&ref); err != nil || ref != otherCertificateTrackingRef {
		t.Fatalf("old pending check removed the other provider binding: %q, %v", ref, err)
	}
}
