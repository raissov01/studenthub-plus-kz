package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestKaspiWebhookFeatureSwitches(t *testing.T) {
	const secret = "fixture-kaspi-webhook-secret"
	// A valid signature and invalid operation ID reach the receiver without attempting a write.
	const body = `{"event":"payment.success","paymentId":"?"}`
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(body))
	signature := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	t.Setenv("CAFE_KASPI_WEBHOOK_SECRET", secret)
	t.Setenv("ALLOWED_HOSTS", "localhost")

	for _, scenario := range []struct {
		name, cafeOn, printOn string
		signed, unsigned      int
	}{
		{"both on", "true", "true", http.StatusBadRequest, http.StatusUnauthorized},
		{"print only", "false", "true", http.StatusBadRequest, http.StatusUnauthorized},
		{"cafe only", "true", "false", http.StatusBadRequest, http.StatusUnauthorized},
		{"both off", "false", "false", http.StatusNotFound, http.StatusNotFound},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			t.Setenv("FEATURE_CAFE", scenario.cafeOn)
			t.Setenv("FEATURE_PRINT", scenario.printOn)
			h := Handler()
			for _, attempt := range []struct {
				signature string
				expected  int
			}{
				{signature, scenario.signed},
				{"", scenario.unsigned},
			} {
				r := httptest.NewRequest(http.MethodPost, "http://localhost/api/cafe/kaspi/webhook", strings.NewReader(body))
				r.Header.Set("X-Webhook-Signature", attempt.signature)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != attempt.expected {
					t.Fatalf("signed=%t, status=%d, want %d: %s", attempt.signature != "", w.Code, attempt.expected, w.Body)
				}
			}
		})
	}
}
