package live

// «СПРАВКА по месту требования» through the student service centre (docs/PLATONUS_API.md, platonus/ssc). KATU
// issues it automatically ~2 minutes after the online submission.
//
//   - nothing is submitted without "confirm": true in the request (the AI path only ever returns a draft);
//   - at most CertPerDay requests per student per 24 hours, counted in audit_log (the fact: service, languages,
//     organisation type; never the organisation name);
//   - exactly one ssc.CreateCertificate per accepted request, never retried; the request waits at most CertWait
//     for «Выполнена/Выдана» and otherwise answers "pending" (the screen polls the list);
//   - the PDF is streamed from Platonus to the student and never written to our disk.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/ssc"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

const (
	// CertPerDay caps certificate requests per student per 24 hours.
	CertPerDay = 3
	// OrgTypeOther is the only documentForRegionOrgType value seen in real data (UNVERIFIED meaning; shown as
	// «басқа ұйым» / «другая организация»).
	OrgTypeOther = 3
	auditAction  = "platonus_certificate"
)

var (
	// CertWait: how long a create request waits for the automatic issue before answering "pending".
	CertWait = 8 * time.Second
	// CertPoll: the list polling interval inside CertWait.
	CertPoll = 2 * time.Second
	// OrgTypes are the organisation types the API accepts: only the verified value.
	OrgTypes = []int{OrgTypeOther}
)

var (
	msgConfirm   = httpx.Msg{KK: "Жіберу алдында растаңыз.", RU: "Подтвердите перед отправкой."}
	msgCertBad   = httpx.Msg{KK: "Тексеріңіз: тіл (kz, ru, en), аймақ және қайда ұсынылатыны (200 таңбаға дейін).", RU: "Проверьте: язык (kz, ru, en), регион и куда предоставляется (до 200 символов)."}
	msgInstitute = httpx.Msg{KK: "Профильде институтыңызды көрсетіңіз: анықтама институт бойынша беріледі.", RU: "Укажите институт в профиле: справка выдаётся по институту."}
	msgCardIDs   = httpx.Msg{KK: "Platonus карточкасында факультет пен мамандық жоқ. «Жаңарту» басып, қайталаңыз.", RU: "В карточке Platonus нет факультета и специальности. Нажмите «Обновить» и повторите."}
	msgCertLimit = httpx.Msg{KK: "Бір тәулікте ең көбі 3 анықтама сұрауға болады.", RU: "Не больше 3 справок в сутки."}
	msgRejected  = httpx.Msg{KK: "Platonus өтінішті қабылдамады.", RU: "Platonus не принял заявку."}
	msgNotReady  = httpx.Msg{KK: "Анықтама әлі дайын емес.", RU: "Справка ещё не готова."}
	msgNotFound  = httpx.Msg{KK: "Өтініш табылмады.", RU: "Заявка не найдена."}
	msgLang      = httpx.Msg{KK: "Бұл тілде анықтама сұралмаған.", RU: "Справка на этом языке не заказана."}
	msgRegionQ   = httpx.Msg{KK: "Елді мекен атауының кемінде 2 әрпін жазыңыз.", RU: "Введите хотя бы 2 буквы названия."}
)

// Draft is a certificate request the student has not confirmed yet (the AI tool's output and the form's state).
type Draft struct {
	Languages   []int  `json:"languages"`
	OrgName     string `json:"orgName"`
	OrgType     int    `json:"orgType"`
	RegionQuery string `json:"regionQuery,omitempty"`
	RegionID    int    `json:"regionCatoID,omitempty"`
	RegionName  string `json:"regionName,omitempty"`
	Institute   string `json:"institute,omitempty"`
}

type certBody struct {
	Languages  json.RawMessage `json:"languages"`
	RegionID   int             `json:"regionCatoID"`
	RegionName string          `json:"regionName"`
	OrgType    int             `json:"orgType"`
	OrgName    string          `json:"orgName"`
	Confirm    bool            `json:"confirm"`
}

// ParseLanguages accepts ids (1 ru, 2 kz, 3 en) or codes ("kz", "kk", "ru", "en"); unique, 1..3 of them.
func ParseLanguages(raw json.RawMessage) ([]int, bool) {
	var items []any
	if json.Unmarshal(raw, &items) != nil || len(items) == 0 || len(items) > 3 {
		return nil, false
	}
	var out []int
	for _, it := range items {
		id := 0
		switch v := it.(type) {
		case float64:
			if v == float64(int(v)) {
				id = int(v)
			}
		case string:
			id = ssc.LangID(strings.TrimSpace(v))
		}
		if id < ssc.LangRU || id > ssc.LangEN || slices.Contains(out, id) {
			return nil, false
		}
		out = append(out, id)
	}
	return out, true
}

// cleanOrg: trimmed, 1..200 characters, no control characters.
func cleanOrg(s string) (string, bool) {
	s = strings.Join(strings.Fields(s), " ")
	n := utf8.RuneCountInString(s)
	return s, n >= 1 && n <= 200 && strings.IndexFunc(s, unicode.IsControl) < 0
}

// institute of the student: the profile's institute key (users.faculty) when it is a KATU institute.
func institute(u *auth.User) (string, int) {
	if u.Faculty == nil {
		return "", 0
	}
	k := strings.TrimSpace(*u.Faculty)
	return k, InstituteService[k]
}

/* ---------- list ---------- */

func listCertificates(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	used, err := certsToday(ctx, u.ID)
	if err != nil {
		fail(w, r, "cert count", err)
		return
	}
	inst, svc := institute(u)
	out := map[string]any{"perDay": CertPerDay, "usedToday": used, "orgTypes": OrgTypes, "institute": inst, "serviceId": svc, "cached": false}
	t, err := open(ctx, u.ID)
	if err == nil {
		var apps []ssc.Application
		apps, err = t.sscClient(platonusLang).ListApplications(ctx)
		if err == nil {
			v := applicationsView(apps)
			_ = saveSnapshot(ctx, u.ID, KindApplications, v, "")
			out["items"] = v.Items
			httpx.JSON(w, http.StatusOK, out)
			return
		}
		if t.isExpired(err) {
			markExpired(ctx, u.ID)
			err = ErrExpired
		}
	}
	// Platonus is down or the session ended: the last stored list, marked as cached
	var v Applications
	had, lerr := loadOne(ctx, u.ID, KindApplications, &v)
	if lerr != nil || !had {
		fail(w, r, "cert list", err)
		return
	}
	out["items"], out["cached"] = v.Items, true
	if errors.Is(err, ErrExpired) {
		out["expired"] = true
	}
	httpx.JSON(w, http.StatusOK, out)
}

// certsToday counts the student's certificate requests in the last 24 hours.
func certsToday(ctx context.Context, userID int64) (int, error) {
	var n int
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from audit_log where actor_id = $1 and action = $2 and created_at > now() - interval '24 hours'`,
			userID, auditAction).Scan(&n)
	})
	return n, err
}

// reserve records the request in audit_log under a per-student lock; false when the daily cap is reached.
func reserve(ctx context.Context, userID int64, service int, langs []int, orgType int) (bool, error) {
	ok := false
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended('platonus-cert:' || $1::text, 0))`, userID); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from audit_log where actor_id = $1 and action = $2 and created_at > now() - interval '24 hours'`,
			userID, auditAction).Scan(&n); err != nil {
			return err
		}
		if n >= CertPerDay {
			return nil
		}
		meta, _ := json.Marshal(map[string]any{"service": service, "languages": langs, "orgType": orgType})
		if _, err := tx.Exec(ctx, `insert into audit_log (actor_id, action, target_id, meta) values ($1, $2, $1, $3::jsonb)`, userID, auditAction, string(meta)); err != nil {
			return err
		}
		ok = true
		return nil
	})
	return ok, err
}

/* ---------- create ---------- */

func createCertificate(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	if u.NeedsConsent() {
		httpx.Error(w, r, http.StatusForbidden, "consent_required", httpx.Msg{KK: "Алдымен деректер келісімін беріңіз.", RU: "Сначала дайте согласие на данные."})
		return
	}
	var b certBody
	if err := httpx.Decode(r, &b, 4<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	if !b.Confirm {
		httpx.Error(w, r, http.StatusBadRequest, "confirm_required", msgConfirm)
		return
	}
	langs, okL := ParseLanguages(b.Languages)
	org, okO := cleanOrg(b.OrgName)
	if b.OrgType == 0 {
		b.OrgType = OrgTypeOther
	}
	regionName := strings.TrimSpace(b.RegionName)
	if !okL || !okO || b.RegionID <= 0 || b.RegionID > 1<<30 || !slices.Contains(OrgTypes, b.OrgType) || utf8.RuneCountInString(regionName) > 200 {
		httpx.Error(w, r, http.StatusBadRequest, "invalid", msgCertBad)
		return
	}
	_, service := institute(u)
	if service == 0 {
		httpx.Error(w, r, http.StatusConflict, "institute_required", msgInstitute)
		return
	}
	st, err := statusOf(ctx, u.ID)
	switch {
	case err != nil:
		fail(w, r, "cert status", err)
		return
	case st == "none":
		fail(w, r, "cert", auth.ErrPlatonusNotConnected)
		return
	case st == "expired":
		fail(w, r, "cert", ErrExpired)
		return
	}
	var card Card
	if had, err := loadOne(ctx, u.ID, KindCard, &card); err != nil {
		fail(w, r, "cert card", err)
		return
	} else if !had || card.FacultyID <= 0 || card.CafedraID <= 0 || card.ProfessionID <= 0 {
		httpx.Error(w, r, http.StatusConflict, "platonus_card_missing", msgCardIDs)
		return
	}
	t, err := open(ctx, u.ID)
	if err != nil {
		fail(w, r, "cert open", err)
		return
	}
	ok, err := reserve(ctx, u.ID, service, langs, b.OrgType)
	if err != nil {
		fail(w, r, "cert reserve", err)
		return
	}
	if !ok {
		w.Header().Set("Retry-After", "3600")
		httpx.Error(w, r, http.StatusTooManyRequests, "cert_daily_limit", msgCertLimit)
		return
	}
	cl := t.sscClient(platonusLang, ssc.WithPollInterval(CertPoll))
	res, err := cl.CreateCertificate(ctx, ssc.CertificateRequest{
		ServiceID: service, Languages: langs, RegionCatoID: b.RegionID, RegionCato: regionName, OrgType: b.OrgType, OrgName: org,
		FacultyID: card.FacultyID, CafedraID: card.CafedraID, ProfessionID: card.ProfessionID,
	})
	if err != nil {
		if t.isExpired(err) {
			markExpired(ctx, u.ID)
			fail(w, r, "cert create", ErrExpired)
			return
		}
		var pe *ssc.PlatonusError
		if errors.As(err, &pe) {
			// the university's own words to the student about their application (e.g. one is already open)
			httpx.JSON(w, http.StatusUnprocessableEntity, map[string]any{"error": map[string]any{
				"code": "platonus_rejected", "message": msgText(r, msgRejected), "platonusMessage": clip(pe.Text, 300), "applicationId": res.ApplicationID}})
			return
		}
		fail(w, r, "cert create", err)
		return
	}
	app := Application{ID: res.ApplicationID, ServiceID: service, StatusID: res.StatusID, Status: res.Status, State: "pending",
		Languages: langs, Certificate: true}
	wctx, cancel := context.WithTimeout(ctx, CertWait)
	a, werr := cl.WaitIssued(wctx, res.ApplicationID, CertWait)
	cancel()
	switch {
	case werr == nil:
		app = applicationView(a)
	case errors.Is(werr, ssc.ErrApplicationFailed):
		app = applicationView(a)
	case a.ID != 0:
		app = applicationView(a)
	}
	if apps, err := cl.ListApplications(ctx); err == nil {
		_ = saveSnapshot(ctx, u.ID, KindApplications, applicationsView(apps), "")
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"application": app, "state": app.State})
}

func msgText(r *http.Request, m httpx.Msg) string {
	if httpx.Lang(r) == "ru" {
		return m.RU
	}
	return m.KK
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

/* ---------- PDF ---------- */

func certificatePDF(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgNotFound)
		return
	}
	lang := 0
	if q := r.URL.Query().Get("lang"); q != "" {
		if lang = ssc.LangID(q); lang == 0 {
			httpx.Error(w, r, http.StatusBadRequest, "invalid_lang", msgLang)
			return
		}
	}
	t, err := open(ctx, u.ID)
	if err != nil {
		fail(w, r, "pdf open", err)
		return
	}
	cl := t.sscClient(platonusLang)
	d, err := cl.GetApplication(ctx, id)
	if err != nil {
		var he *ssc.HTTPError
		switch {
		case t.isExpired(err):
			markExpired(ctx, u.ID)
			fail(w, r, "pdf", ErrExpired)
		case errors.As(err, &he) && (he.Status == 404 || he.Status == 403 || he.Status == 400):
			httpx.Error(w, r, http.StatusNotFound, "not_found", msgNotFound)
		default:
			fail(w, r, "pdf application", err)
		}
		return
	}
	if d.ID != id || !ssc.IsCertificateService(d.ServiceID) {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgNotFound)
		return
	}
	if lang == 0 {
		if len(d.Languages) > 0 {
			lang = d.Languages[0]
		} else {
			lang = ssc.LangKZ
		}
	}
	doc, err := cl.DownloadReadyDoc(ctx, d, lang)
	switch {
	case errors.Is(err, ssc.ErrLanguageNotIssued):
		httpx.Error(w, r, http.StatusBadRequest, "invalid_lang", msgLang)
		return
	case errors.Is(err, ssc.ErrNoDocSource) || errors.Is(err, ssc.ErrNotPDF):
		httpx.Error(w, r, http.StatusConflict, "not_ready", msgNotReady)
		return
	case err != nil:
		if t.isExpired(err) {
			markExpired(ctx, u.ID)
			err = ErrExpired
		}
		fail(w, r, "pdf download", err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="spravka-%d-%s.pdf"`, id, ssc.LangCode(lang)))
	w.Header().Set("Content-Length", strconv.Itoa(len(doc.Data)))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(doc.Data)
	clear(doc.Data)
}

/* ---------- regions ---------- */

func regions(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if n := utf8.RuneCountInString(q); n < 2 || n > 60 || strings.IndexFunc(q, unicode.IsControl) >= 0 {
		httpx.Error(w, r, http.StatusBadRequest, "invalid", msgRegionQ)
		return
	}
	if ok, retry := ratelimit.Allow(ctx, "platonus:regions:"+strconv.FormatInt(u.ID, 10), 30, time.Minute); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
		return
	}
	t, err := open(ctx, u.ID)
	if err != nil {
		fail(w, r, "regions open", err)
		return
	}
	list, err := t.sscClient(platonusLang).Regions(ctx, q)
	if err != nil {
		if t.isExpired(err) {
			markExpired(ctx, u.ID)
			err = ErrExpired
		}
		fail(w, r, "regions", err)
		return
	}
	if len(list) > 20 {
		list = list[:20]
	}
	if list == nil {
		list = []ssc.Region{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": list})
}

/* ---------- AI chat: draft only ---------- */

// ToolState says whether the AI may offer the certificate tool to this student: signed in with an active link.
func ToolState(ctx context.Context, u *auth.User) (active bool, linked bool) {
	if u == nil || !On() || auth.PlatonusSessionKey() == nil {
		return false, false
	}
	st, err := statusOf(ctx, u.ID)
	if err != nil {
		return false, false
	}
	return st == "active", st != "none"
}

// DraftFromTool turns the model's prepare_certificate arguments into a draft. It never calls Platonus and never
// submits: the student confirms the draft on the card, which posts to POST /api/me/platonus/certificates.
func DraftFromTool(u *auth.User, args json.RawMessage) (Draft, error) {
	var a struct {
		Languages []string `json:"languages"`
		OrgName   string   `json:"orgName"`
		Region    string   `json:"region"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return Draft{}, err
	}
	d := Draft{OrgType: OrgTypeOther, Languages: []int{}}
	for _, l := range a.Languages {
		if id := ssc.LangID(strings.TrimSpace(l)); id != 0 && !slices.Contains(d.Languages, id) && len(d.Languages) < 3 {
			d.Languages = append(d.Languages, id)
		}
	}
	if org, ok := cleanOrg(a.OrgName); ok {
		d.OrgName = org
	}
	if rq := strings.Join(strings.Fields(a.Region), " "); rq != "" && utf8.RuneCountInString(rq) <= 60 && strings.IndexFunc(rq, unicode.IsControl) < 0 {
		d.RegionQuery = rq
	}
	d.Institute, _ = institute(u)
	return d, nil
}
