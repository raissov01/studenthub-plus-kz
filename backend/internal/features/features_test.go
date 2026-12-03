package features_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/server"
)

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	return w
}

func TestRequireOffLooksLikeUnknownRoute(t *testing.T) {
	for _, n := range features.Names {
		t.Setenv("FEATURE_"+strings.ToUpper(n), "")
	}
	gated := features.RequireFunc("market", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("market list")) })
	unknown := get(server.Handler(), "/api/definitely-not-a-route")

	off := get(gated, "/api/market")
	if off.Code != 404 || off.Body.String() != unknown.Body.String() || unknown.Code != 404 {
		t.Fatalf("off: %d %q vs unknown %d %q", off.Code, off.Body, unknown.Code, unknown.Body)
	}
	for _, v := range []string{"true", "on", "1"} {
		t.Setenv("FEATURE_MARKET", v)
		if on := get(gated, "/api/market"); on.Code != 200 || on.Body.String() != "market list" {
			t.Fatalf("FEATURE_MARKET=%s: %d %s", v, on.Code, on.Body)
		}
	}
	t.Setenv("FEATURE_MARKET", "off")
	if get(gated, "/api/market").Code != 404 {
		t.Fatal("FEATURE_MARKET=off still routed")
	}
	if features.Enabled("nonexistent") {
		t.Fatal("unknown feature enabled")
	}
}

func TestConfigEndpoint(t *testing.T) {
	t.Setenv("FEATURE_EVENTS", "true")
	t.Setenv("FEATURE_B2B", "")
	t.Setenv("BOT_USERNAME", "@studenthub_kz_bot")
	t.Setenv("REPORT_URL", "https://forms.gle/report")
	t.Setenv("SUGGEST_FORM_URL", "https://forms.gle/suggest")
	w := get(server.Handler(), "/api/config")
	var out struct {
		Features       map[string]bool
		BotUsername    string
		ReportURL      string `json:"reportUrl"`
		SuggestFormURL string `json:"suggestFormUrl"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
		t.Fatalf("config: %d %s", w.Code, w.Body)
	}
	if len(out.Features) != len(features.Names) || !out.Features["events"] || out.Features["b2b"] || out.Features["market"] {
		t.Fatalf("features: %v", out.Features)
	}
	if out.BotUsername != "studenthub_kz_bot" || out.ReportURL == "" || out.SuggestFormURL == "" {
		t.Fatalf("config: %+v", out)
	}
}

func TestConfigEmailAuth(t *testing.T) {
	read := func() bool {
		var out struct{ EmailAuth *bool }
		w := get(server.Handler(), "/api/config")
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.EmailAuth == nil {
			t.Fatalf("config: %s", w.Body)
		}
		return *out.EmailAuth
	}
	t.Setenv("RESEND_API_KEY", "")
	t.Setenv("MAIL_FROM", "")
	t.Setenv("MAIL_DEV_LOG", "")
	if read() {
		t.Fatal("emailAuth true without mail")
	}
	t.Setenv("RESEND_API_KEY", "re_x")
	if read() {
		t.Fatal("emailAuth true without MAIL_FROM")
	}
	t.Setenv("MAIL_FROM", "SIVA <noreply@x.kz>")
	if !read() {
		t.Fatal("emailAuth false with Resend configured")
	}
	t.Setenv("RESEND_API_KEY", "")
	t.Setenv("MAIL_DEV_LOG", "true")
	if !read() {
		t.Fatal("emailAuth false with MAIL_DEV_LOG")
	}
}

// sampleShops: off unless SHOW_SAMPLE_SHOPS says so; the app then hides demo cafés and print shops
func TestConfigSampleShops(t *testing.T) {
	read := func() bool {
		var out struct{ SampleShops *bool }
		w := get(server.Handler(), "/api/config")
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.SampleShops == nil {
			t.Fatalf("config: %s", w.Body)
		}
		return *out.SampleShops
	}
	t.Setenv("SHOW_SAMPLE_SHOPS", "")
	if read() {
		t.Fatal("sample shops shown by default")
	}
	t.Setenv("SHOW_SAMPLE_SHOPS", "true")
	if !read() {
		t.Fatal("SHOW_SAMPLE_SHOPS=true ignored")
	}
}

// socialWrite: the social feed's write kill switch, on unless SOCIAL_WRITE_ENABLED=false (the composer hides)
func TestConfigSocialWrite(t *testing.T) {
	read := func() bool {
		var out struct{ SocialWrite *bool }
		w := get(server.Handler(), "/api/config")
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.SocialWrite == nil {
			t.Fatalf("config: %s", w.Body)
		}
		return *out.SocialWrite
	}
	t.Setenv("SOCIAL_WRITE_ENABLED", "")
	if !read() {
		t.Fatal("writes off by default")
	}
	t.Setenv("SOCIAL_WRITE_ENABLED", "false")
	if read() {
		t.Fatal("SOCIAL_WRITE_ENABLED=false ignored")
	}
}

func TestMapSatellite(t *testing.T) {
	t.Setenv("MAP_SATELLITE_TILES", "")
	if features.MapSatellite() != nil {
		t.Fatal("satellite without config")
	}
	t.Setenv("MAP_SATELLITE_TILES", "https://tiles.example.com/{z}/{y}/{x}?token=browser")
	t.Setenv("MAP_SATELLITE_ATTRIBUTION", "")
	if features.MapSatellite() != nil {
		t.Fatal("satellite without attribution")
	}
	t.Setenv("MAP_SATELLITE_ATTRIBUTION", "Esri, Maxar, Earthstar Geographics")
	t.Setenv("MAP_SATELLITE_MAXZOOM", "99")
	s := features.MapSatellite()
	if s == nil || s.MaxZoom != 19 || s.Attribution == "" {
		t.Fatalf("satellite: %+v", s)
	}
	t.Setenv("MAP_SATELLITE_TILES", "http://insecure.example/{z}/{x}/{y}")
	if features.MapSatellite() != nil {
		t.Fatal("http accepted")
	}
}

func TestWhatsAppNumberInConfig(t *testing.T) {
	read := func() string {
		w := get(server.Handler(), "/api/config")
		var out struct {
			BotNumber string `json:"botNumber"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
			t.Fatalf("config: %d %s", w.Code, w.Body)
		}
		return out.BotNumber
	}
	t.Setenv("FEATURE_WHATSAPP", "true")
	t.Setenv("WA_BOT_NUMBER", "+7 701 123 45 67")
	if got := read(); got != "77011234567" {
		t.Fatalf("botNumber with the switch on: %q", got)
	}
	t.Setenv("FEATURE_WHATSAPP", "false")
	if got := read(); got != "" {
		t.Fatalf("botNumber leaked while the switch is off: %q", got)
	}
}
