// Package features holds the feature switches. Each one is off (except defaultOn) unless the environment
// says otherwise (FEATURE_EVENTS=true, FEATURE_MARKET=on, ...), so turning a feature on or
// off is an env change plus redeploy, never a code change. A few safe ones (DefaultOn) are on
// until the environment turns them off (FEATURE_ASSIGNMENTS=false).
package features

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/mail"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/webpush"
)

// Names lists every switch in display order.
var Names = []string{"events", "ambassador", "mentors", "market", "portfolio", "b2b", "quiz", "points", "cafe", "print", "surveys", "feedback", "wellbeing", "lostfound", "courseqa", "roommates", "clubs", "feeds", "streak", "fairs", "assignments", "verify", "groups", "campus", "studyai", "alerts", "docreq", "quizhw", "offline", "deandash", "feed", "journey", "reader", "examsim", "examsim_ai", "examsim_speaking", "notebook", "subject_reviews", "katu_timetable", "whatsapp", "whatsapp_private", "wa_signup", "focus", "studylog", "mistakecards", "weakspots", "social_feed", "social_rec", "coworking"}

// DefaultOn lists the switches that are on when their variable is unset: additive features that
// only touch the student's own data (spec 02 assignment reminders, saved-search alerts).
var DefaultOn = map[string]bool{"assignments": true, "verify": true, "groups": true, "studyai": true, "alerts": true, "quizhw": true, "offline": true, "journey": true, "reader": true}

// Enabled reports whether the named feature is on. Unknown names are off.
func Enabled(name string) bool {
	for _, n := range Names {
		if n == name {
			return config.Bool("FEATURE_"+strings.ToUpper(name), DefaultOn[name])
		}
	}
	return false
}

// SocialPreviewUsers is SOCIAL_FEED_PREVIEW_USERS, the accounts the social feed is limited to while it is previewed:
// nil when the feed is open to everyone. internal/social hides its routes from everyone else; internal/notify hides
// the feed's notification category from them.
func SocialPreviewUsers() map[int64]bool {
	raw := strings.TrimSpace(config.Str("SOCIAL_FEED_PREVIEW_USERS", ""))
	if raw == "" {
		return nil
	}
	out := map[int64]bool{}
	for _, part := range strings.Split(raw, ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil && id > 0 {
			out[id] = true
		}
	}
	return out
}

// SocialFeedFor reports whether the social feed is on for the account: FEATURE_SOCIAL_FEED and, while a preview list
// is set, the account is on it.
func SocialFeedFor(userID int64) bool {
	if !Enabled("social_feed") {
		return false
	}
	list := SocialPreviewUsers()
	return list == nil || list[userID]
}

// All returns the state of every switch.
func All() map[string]bool {
	out := make(map[string]bool, len(Names))
	for _, n := range Names {
		out[n] = Enabled(n)
	}
	return out
}

// Require serves h only while the feature is on; otherwise it answers exactly like an
// unknown route, so a switched-off feature is indistinguishable from a missing one.
func Require(name string, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !Enabled(name) {
			httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// RequireFunc is Require for a handler function.
func RequireFunc(name string, h http.HandlerFunc) http.Handler { return Require(name, h) }

// Routes wires GET /api/config: public settings the frontend needs at runtime.
func Routes(mux httpx.Router) {
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=60")
		httpx.JSON(w, http.StatusOK, map[string]any{
			"features":       All(),
			"botUsername":    strings.TrimPrefix(config.Str("BOT_USERNAME", ""), "@"),
			"reportUrl":      config.Str("REPORT_URL", ""),
			"suggestFormUrl": config.Str("SUGGEST_FORM_URL", ""),
			// sample («demo») cafés and print shops are listed only in an explicit demo build (SHOW_SAMPLE_SHOPS=true);
			// real students see «coming soon» until a real partner joins
			"sampleShops": config.Bool("SHOW_SAMPLE_SHOPS", false),
			// email + password sign-in is offered only when codes can actually be delivered
			"emailAuth": mail.Enabled(),
			// «Sign in with Google» (FEATURE_GOOGLE_LOGIN + GOOGLE_CLIENT_ID/SECRET): only this boolean, never the ids
			"googleLogin": auth.GoogleEnabled(),
			// «Platonus арқылы кіру» (FEATURE_PLATONUS_LOGIN, docs/PLATONUS.md): the switch and the allowed
			// universities {id, name, names}; Platonus addresses stay server-side
			"platonusLogin":        auth.PlatonusEnabled(),
			"platonusUniversities": platonusList(),
			// the Platonus session is kept (FEATURE_PLATONUS_IMPORT + PLATONUS_SESSION_KEY, docs/PLATONUS.md): the profile card
			"platonusConnect": auth.PlatonusConnectEnabled(),
			// null unless MARKET_SEASON is set and the range is current or upcoming
			"marketSeason": MarketSeason(time.Now()),
			// {"enabled":false} unless FEATURE_WEBPUSH and the VAPID keys are set
			"webPush": webpush.PublicConfig(),
			// the campus map's satellite layer (docs/CAMPUS_MAP.md): null unless MAP_SATELLITE_TILES is set; the URL may
			// carry a browser key the provider restricts to our domain (never a secret key)
			"mapSatellite": MapSatellite(),
			// the WhatsApp bot's own public contact number (students message it): only while FEATURE_WHATSAPP is on and
			// WA_BOT_NUMBER is set in prod env (never committed); "" otherwise. The wa.me button reads config.botNumber.
			"botNumber": whatsAppNumber(),
			// the social feed's write kill switch (SOCIAL_WRITE_ENABLED, default true; docs/SOCIAL.md): false hides the
			// composer and the reaction buttons, reading stays (internal/social answers 503 writes_paused)
			"socialWrite": config.Bool("SOCIAL_WRITE_ENABLED", true),
		})
	})
}

// platonusList: the universities the Platonus button offers; empty while the bridge is off.
func platonusList() []auth.PlatonusUniversity {
	if !auth.PlatonusEnabled() {
		return []auth.PlatonusUniversity{}
	}
	return auth.PlatonusUniversities()
}

// SatelliteConfig is the campus map's satellite raster source.
type SatelliteConfig struct {
	Tiles       string `json:"tiles"`
	Attribution string `json:"attribution"`
	MaxZoom     int    `json:"maxzoom"`
}

// MapSatellite reads MAP_SATELLITE_TILES (an https URL template with {z}, {x}, {y}), MAP_SATELLITE_ATTRIBUTION
// (required: the provider's credit) and MAP_SATELLITE_MAXZOOM (default 19, 1–22); nil when not set or invalid.
func MapSatellite() *SatelliteConfig {
	t := strings.TrimSpace(config.Str("MAP_SATELLITE_TILES", ""))
	a := strings.TrimSpace(config.Str("MAP_SATELLITE_ATTRIBUTION", ""))
	if !strings.HasPrefix(t, "https://") || a == "" || !strings.Contains(t, "{z}") || !strings.Contains(t, "{x}") || !strings.Contains(t, "{y}") {
		return nil
	}
	z := config.Int("MAP_SATELLITE_MAXZOOM", 19)
	if z < 1 || z > 22 {
		z = 19
	}
	return &SatelliteConfig{Tiles: t, Attribution: a, MaxZoom: z}
}

// whatsAppNumber is WA_BOT_NUMBER (digits only, for a wa.me link) while FEATURE_WHATSAPP is on; "" otherwise.
func whatsAppNumber() string {
	if !Enabled("whatsapp") {
		return ""
	}
	var b strings.Builder
	for _, r := range config.Str("WA_BOT_NUMBER", "") {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
