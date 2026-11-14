package server

import (
	"encoding/json"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/reqstats"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

// The admin health page shows the database round trip and this process's last 15 minutes of answers.
func TestAdminHealthShowsDBLatencyAndErrorRate(t *testing.T) {
	allFeatures(t)
	testdb.Need(t)
	reqstats.Reset()
	admin := launchUser(t, "admin")
	student := launchUser(t, "student")
	// two answers that count: a 404 (not an error) and a 401 (not an error)
	if w := launchRequest(t, "GET", "/api/definitely-not-a-route", "", 0); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := launchRequest(t, "GET", "/api/groups/mine", "", 0); w.Code != 401 {
		t.Fatal(w.Code)
	}
	// a student never sees it
	if w := launchRequest(t, "GET", "/api/admin/health", "", student); w.Code != 403 && w.Code != 404 {
		t.Fatal("student read admin health", w.Code)
	}
	if w := launchRequest(t, "GET", "/api/admin/health", "", 0); w.Code != 401 {
		t.Fatal("anonymous read admin health", w.Code)
	}
	reqstats.Record(500, 0) // as if a handler had failed
	w := launchRequest(t, "GET", "/api/admin/health", "", admin)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	var h struct {
		DBLatencyMs *float64 `json:"dbLatencyMs"`
		API         struct {
			WindowMinutes int     `json:"windowMinutes"`
			Requests      int64   `json:"requests"`
			Errors5xx     int64   `json:"errors5xx"`
			ErrorRate     float64 `json:"errorRate"`
		} `json:"api"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &h); err != nil {
		t.Fatal(err)
	}
	if h.DBLatencyMs == nil || *h.DBLatencyMs < 0 || *h.DBLatencyMs > 3000 {
		t.Fatalf("db latency: %s", w.Body)
	}
	// 404 + 401 + student 403 + anonymous 401 + the injected 500 (the admin's own request is still being answered)
	if h.API.WindowMinutes != 15 || h.API.Requests != 5 || h.API.Errors5xx != 1 || h.API.ErrorRate != 0.2 {
		t.Fatalf("api stats: %s", w.Body)
	}
	// the public health check stays tiny: no numbers for anyone
	if w := launchRequest(t, "GET", "/api/health", "", 0); w.Code != 200 || w.Body.String() != "{\"status\":\"ok\"}\n" {
		t.Fatalf("public health: %d %q", w.Code, w.Body)
	}
}
