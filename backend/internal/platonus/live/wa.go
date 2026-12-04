package live

// The WhatsApp bot's door into the certificate flow (internal/wabot, docs/WHATSAPP_BOT.md). The bot does not get a
// second implementation: every call runs the very handler the web form uses (createCertificate, certificatePDF,
// regions) in-process for the linked student, so the consent check, the service gate (tier 2 second confirmation,
// tier 3 refused, offline forms refused), the daily cap, the per-student lock, the idempotency replay and the audit
// stay exactly as they are. The bot passes Agree (Platonus `agreement`) only after the student's explicit «иә».

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
)

// WAReady: the certificate features are on and the session key is configured.
func WAReady() bool { return On() && auth.PlatonusSessionKey() != nil }

// WAResult is one in-process call: the HTTP status and body the web form would have received.
type WAResult struct {
	Status         int
	Body           []byte
	Type           string
	LinkGeneration string // only set for a certificate read bound to the provider account
}

// WACert is the body of POST /api/me/platonus/certificates as the bot sends it.
type WACert struct {
	ServiceID        int    `json:"serviceId"`
	Languages        []int  `json:"languages"`
	RegionID         int    `json:"regionCatoID"`
	RegionName       string `json:"regionName"`
	RegionNameRu     string `json:"regionNameRu"`
	RegionNameKz     string `json:"regionNameKz"`
	OrgType          int    `json:"orgType"`
	OrgName          string `json:"orgName"`
	Confirm          bool   `json:"confirm"`
	ConfirmImportant bool   `json:"confirmImportant"`
	Agree            bool   `json:"agree"`
}

func waLangHeader(r *http.Request, lang string) {
	if lang == "ru" {
		r.Header.Set("Accept-Language", "ru")
	}
}

func waRun(h auth.Handler, r *http.Request, u *auth.User) WAResult {
	if !WAReady() {
		return WAResult{Status: http.StatusNotFound, Body: []byte(`{"error":{"code":"not_found"}}`)}
	}
	w := httptest.NewRecorder()
	h(w, r, u)
	return WAResult{Status: w.Code, Body: w.Body.Bytes(), Type: w.Header().Get("Content-Type")}
}

// WASubmitCertificate runs the web form's submit for u. idem is the Idempotency-Key (one per confirmed draft).
func WASubmitCertificate(ctx context.Context, u *auth.User, b WACert, idem, lang string) WAResult {
	raw, _ := json.Marshal(b)
	r, _ := http.NewRequestWithContext(ctx, http.MethodPost, "/api/me/platonus/certificates", bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	if idem != "" {
		r.Header.Set(IdempotencyHeader, idem)
	}
	waLangHeader(r, lang)
	return waRun(createCertificate, r, u)
}

// WACertificatePDF downloads the ready PDF only from the provider account that issued the tracking reference.
func WACertificatePDF(ctx context.Context, u *auth.User, id int, lang, trackingRef string) WAResult {
	q := url.Values{}
	if lang != "" {
		q.Set("lang", lang)
	}
	r, _ := http.NewRequestWithContext(ctx, http.MethodGet, "/api/me/platonus/certificates/"+strconv.Itoa(id)+"/pdf?"+q.Encode(), nil)
	r.SetPathValue("id", strconv.Itoa(id))
	var generation string
	out := waRun(func(w http.ResponseWriter, r *http.Request, u *auth.User) {
		serveCertificatePDF(w, r, u, trackingRef, &generation)
	}, r, u)
	out.LinkGeneration = generation
	return out
}

// WARegions is the CATO place search of the form (2–60 characters).
func WARegions(ctx context.Context, u *auth.User, q, lang string) WAResult {
	r, _ := http.NewRequestWithContext(ctx, http.MethodGet, "/api/me/platonus/regions?q="+url.QueryEscape(q), nil)
	waLangHeader(r, lang)
	return waRun(regions, r, u)
}

// ErrOff: the WhatsApp grade reads refuse while the Platonus switches are off, like the web routes (404).
var ErrOff = errors.New("platonus: switched off")

// WALinkState: "active", "expired" or "none" for the student's Platonus link.
func WALinkState(ctx context.Context, userID int64) (string, error) { return statusOf(ctx, userID) }

// WAGrades is the stored gradebook and card of the student (the daily sync's copy; nothing is fetched live).
func WAGrades(ctx context.Context, userID int64) (*Gradebook, *Card, error) {
	if !On() {
		return nil, nil, ErrOff
	}
	var g Gradebook
	var c Card
	hadG, err := loadOne(ctx, userID, KindGradebook, &g)
	if err != nil {
		return nil, nil, err
	}
	hadC, err := loadOne(ctx, userID, KindCard, &c)
	if err != nil {
		return nil, nil, err
	}
	var gp *Gradebook
	var cp *Card
	if hadG {
		gp = &g
	}
	if hadC {
		cp = &c
	}
	return gp, cp, nil
}

// WAReadGradebook uses the same read-only, rate-limited gradebook handler as the web. A failed refresh keeps the
// dated snapshot rather than inventing missing marks. No background full sync or notification is triggered.
func WAReadGradebook(ctx context.Context, userID int64) (*Gradebook, *Card, time.Time, bool, error) {
	book, card, err := WAGrades(ctx, userID)
	if err != nil || book == nil {
		return book, card, time.Time{}, false, err
	}
	snap, had, err := loadSnap(ctx, userID, KindGradebook)
	if err != nil {
		return nil, nil, time.Time{}, false, err
	}
	var fetched time.Time
	if had {
		fetched = snap.FetchedAt
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	query := url.Values{"year": {strconv.Itoa(book.Year)}, "term": {strconv.Itoa(book.Term)}}
	req, _ := http.NewRequestWithContext(cctx, http.MethodGet, "/api/me/platonus/gradebook?"+query.Encode(), nil)
	res := waRun(gradebookTerm, req, &auth.User{ID: userID})
	if res.Status != http.StatusOK {
		return book, card, fetched, true, nil
	}
	var response struct {
		Data      Gradebook `json:"data"`
		FetchedAt time.Time `json:"fetchedAt"`
		Expired   bool      `json:"expired"`
	}
	if err := json.Unmarshal(res.Body, &response); err != nil {
		return book, card, fetched, true, nil
	}
	return &response.Data, card, response.FetchedAt, response.Expired || time.Since(response.FetchedAt) > 2*time.Minute, nil
}
