package live

// «СПРАВКА по месту требования» through the student service centre (docs/PLATONUS_API.md, platonus/ssc). KATU
// issues it automatically ~2 minutes after the online submission.
//
//   - nothing is submitted without "confirm": true in the request (the AI path only ever returns a draft);
//   - at most CertPerDay requests per student per 24 hours, counted in platonus_cert_requests (written before
//     Platonus is called); audit_log gets the fact (service, languages, organisation type; never the name);
//   - a per-student advisory lock and durable checkpoints serialize SSC writes; an unresolved write is
//     reconciled from Platonus before any new write of that service;
//   - the request runs detached from the client's connection (CertCreateTimeout), waits at most CertWait
//     for «Выполнена/Выдана», and answers "unknown" when Platonus has not confirmed submission;
//   - the service (institute) comes from Platonus (an earlier certificate application) before the profile;
//   - the PDF is streamed from Platonus to the student and never written to our disk.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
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
	msgConfirm    = httpx.Msg{KK: "Жіберу алдында растаңыз.", RU: "Подтвердите перед отправкой."}
	msgCertBad    = httpx.Msg{KK: "Тексеріңіз: тіл (kz, ru, en), аймақ және қайда ұсынылатыны (200 таңбаға дейін).", RU: "Проверьте: язык (kz, ru, en), регион и куда предоставляется (до 200 символов)."}
	msgInstitute  = httpx.Msg{KK: "Профильде институтыңызды көрсетіңіз: анықтама институт бойынша беріледі.", RU: "Укажите институт в профиле: справка выдаётся по институту."}
	msgOpenApp    = httpx.Msg{KK: "Platonus-та бұл анықтамаға өтінім бар (статус: %s). Ол аяқталған соң қайта жіберіңіз.", RU: "В Platonus уже есть заявка на эту справку (статус: %s). Отправьте снова, когда она завершится."}
	msgIDsMissing = httpx.Msg{KK: "Platonus өтініште факультет пен мамандықты көрсетпеді, сондықтан ол жіберілмеді (жоба Platonus-та сақталды). Кейінірек қайталаңыз не ЦОО-ға хабарласыңыз.", RU: "Platonus не указал в заявке факультет и специальность, поэтому она не отправлена (черновик сохранён в Platonus). Повторите позже или обратитесь в ЦОО."}
	msgCertLimit  = httpx.Msg{KK: "Бір тәулікте ең көбі 3 анықтама сұрауға болады.", RU: "Не больше 3 справок в сутки."}
	msgRejected   = httpx.Msg{KK: "Platonus өтінішті қабылдамады.", RU: "Platonus не принял заявку."}
	msgNotReady   = httpx.Msg{KK: "Анықтама әлі дайын емес.", RU: "Справка ещё не готова."}
	msgNotFound   = httpx.Msg{KK: "Өтініш табылмады.", RU: "Заявка не найдена."}
	msgLang       = httpx.Msg{KK: "Бұл тілде анықтама сұралмаған.", RU: "Справка на этом языке не заказана."}
	msgRegionQ    = httpx.Msg{KK: "Елді мекен атауының кемінде 2 әрпін жазыңыз.", RU: "Введите хотя бы 2 буквы названия."}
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
	// ServiceID of the draft: 0 = «справка по месту требования»; only online tier-1 services are ever drafted
	ServiceID int `json:"serviceId,omitempty"`
}

type certBody struct {
	Languages  json.RawMessage `json:"languages"`
	RegionID   int             `json:"regionCatoID"`
	RegionName string          `json:"regionName"`
	// the region's Russian / Kazakh names (documentForRegionCatoRu / Kz) when the lookup gave them
	RegionNameRu string `json:"regionNameRu"`
	RegionNameKz string `json:"regionNameKz"`
	OrgType      int    `json:"orgType"`
	OrgName      string `json:"orgName"`
	Confirm      bool   `json:"confirm"`
	// ServiceID: which ЦОО service (Services); 0 or 72-78 = «справка по месту требования» (the institute picks the id)
	ServiceID int `json:"serviceId"`
	// ConfirmImportant: the second confirmation tier-2 services need (they change the study plan or personal data)
	ConfirmImportant bool `json:"confirmImportant"`
	// Reason: the submit reason text of services that show it (optional; Platonus keeps its default otherwise)
	Reason string `json:"reason"`
	// Agree: the student ticked «ознакомлен с текстом заявления и полностью согласен» (Platonus `agreement`, required on submit)
	Agree bool `json:"agree"`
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

// profileInstitute is the institute key the student chose in the profile (users.faculty) when it is a KATU institute.
func profileInstitute(u *auth.User) string {
	if u.Faculty == nil {
		return ""
	}
	k := strings.TrimSpace(*u.Faculty)
	if InstituteService[k] == 0 {
		return ""
	}
	return k
}

// instituteInfo: which institute's certificate service the student gets. Platonus decides when it can: an earlier
// certificate application of the student (services 72-78, one per institute) in the stored list. Otherwise the
// profile's institute (the student's own choice). Source is "platonus", "profile" or "" (none known).
type instituteInfo struct {
	Key     string `json:"institute"`
	Service int    `json:"serviceId"`
	Source  string `json:"instituteSource"`
	// Profile is the profile's institute when it differs from the one Platonus shows (the UI may say so)
	Profile string `json:"profileInstitute,omitempty"`
}

func certInstitute(ctx context.Context, u *auth.User) (instituteInfo, error) {
	prof := profileInstitute(u)
	var apps Applications
	if _, err := loadOne(ctx, u.ID, KindApplications, &apps); err != nil {
		return instituteInfo{}, err
	}
	for _, a := range apps.Items {
		if k := instituteOfService(a.ServiceID); k != "" {
			in := instituteInfo{Key: k, Service: a.ServiceID, Source: "platonus"}
			if prof != "" && prof != k {
				in.Profile = prof
			}
			return in, nil
		}
	}
	// Platonus's other signals (programme, learned facultyID) from the card snapshot
	var card Card
	if _, err := loadOne(ctx, u.ID, KindCard, &card); err != nil {
		return instituteInfo{}, err
	}
	if k := card.Institute; InstituteService[k] != 0 {
		in := instituteInfo{Key: k, Service: InstituteService[k], Source: "platonus"}
		if prof != "" && prof != k {
			in.Profile = prof
		}
		return in, nil
	}
	if prof != "" {
		return instituteInfo{Key: prof, Service: InstituteService[prof], Source: "profile"}, nil
	}
	return instituteInfo{}, nil
}

/* ---------- list ---------- */

var (
	// ListEvery: the certificate list is read live from Platonus at most once in this window per student; in between
	// the stored list is served (cached: true).
	ListEvery = 20 * time.Second
	// PDFPerWindow downloads per PDFWindow per student.
	PDFPerWindow = 10
	PDFWindow    = 10 * time.Minute
)

func listCertificates(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	used, err := certsToday(ctx, u.ID)
	if err != nil {
		fail(w, r, "cert count", err)
		return
	}
	out := map[string]any{"perDay": CertPerDay, "usedToday": used, "orgTypes": OrgTypes, "cached": false}
	var stored Applications
	had, err := loadOne(ctx, u.ID, KindApplications, &stored)
	if err != nil {
		fail(w, r, "cert list", err)
		return
	}
	live, _ := ratelimit.Allow(ctx, "platonus:certlist:"+strconv.FormatInt(u.ID, 10), 1, ListEvery)
	if live || !had {
		t, err := openCertificate(ctx, u.ID)
		if err == nil {
			var apps []ssc.Application
			apps, err = t.sscClient(platonusLang).ListApplications(ctx)
			if err == nil {
				stored, had = applicationsView(apps), true
				storeCertList(ctx, u.ID, stored)
				var owner []byte
				if trackID, _ := strconv.Atoi(r.URL.Query().Get("trackApplication")); trackID > 0 {
					// Only tag a fresh list from this same pinned session. Cached
					// data may predate an account change.
					owner, err = certificateOwner(ctx, u.ID, t)
					if err == nil {
						out["trackingRef"] = certTrackingReference(owner, trackID)
					}
				}
				reconcileListedCertificates(r, u.ID, t, owner, apps)
				out["cached"] = false
				goto done
			}
			if t.isExpired(err) {
				err = ErrExpired
			}
		}
		// Platonus is down or the session ended: the last stored list, marked as cached
		if !had {
			fail(w, r, "cert list", err)
			return
		}
		if errors.Is(err, ErrExpired) {
			out["expired"] = true
		}
	}
	out["cached"] = true
done:
	out["items"] = stored.Items
	in, err := certInstitute(ctx, u)
	if err != nil {
		fail(w, r, "cert institute", err)
		return
	}
	out["institute"], out["serviceId"], out["instituteSource"] = in.Key, in.Service, in.Source
	if in.Profile != "" {
		out["profileInstitute"] = in.Profile
	}
	httpx.JSON(w, http.StatusOK, out)
}

// counted: the requests the daily cap counts: the ones that made (or reused and submitted) an application in
// Platonus, and those still waiting for its answer. A request Platonus refused before any application existed
// (rejected/failed without an application id) is not a certificate and does not count.
const counted = `(application_id is not null or state in ('ready', 'pending', 'unknown', 'creating', 'draft', 'submitting')
	or (state = 'reserved' and created_at > now() - interval '10 minutes'))`

// certsToday counts the student's certificate requests in the last 24 hours (every accepted attempt).
func certsToday(ctx context.Context, userID int64) (int, error) {
	var n int
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select count(*) from platonus_cert_requests where user_id = $1 and created_at > now() - interval '24 hours' and `+counted+``, userID).Scan(&n)
	})
	return n, err
}

/* ---------- create ---------- */

const (
	// IdempotencyHeader: an optional client key (8-64 of A-Z a-z 0-9 _ -) per certificate request; a repeat with
	// the same key replays the first answer instead of creating another application.
	IdempotencyHeader = "Idempotency-Key"
	// pendingBlock is the grace period for an older writer's reservation.
	pendingBlock = 2 * time.Minute
)

var (
	// CertCreateTimeout bounds create+submit; it runs detached from the client's connection, so a closed tab never
	// leaves a half-made draft because of a cancelled context.
	CertCreateTimeout = 45 * time.Second
	reIdem            = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
	msgInProgress     = httpx.Msg{KK: "Алдыңғы анықтама өтініші әлі өңделіп жатыр. Біраздан соң тізімді қараңыз.", RU: "Предыдущая заявка на справку ещё обрабатывается. Проверьте список чуть позже."}
	msgIdem           = httpx.Msg{KK: "Idempotency-Key дұрыс емес.", RU: "Неверный Idempotency-Key."}
)

// errNotDraftable: the AI asked for a service the chat may not prepare (tier 2/3, or not online).
var errNotDraftable = errors.New("platonus: this service is not drafted by the chat")

func createCertificate(w http.ResponseWriter, r *http.Request, u *auth.User) {
	ctx := r.Context()
	if u.NeedsConsent() {
		httpx.Error(w, r, http.StatusForbidden, "consent_required", httpx.Msg{KK: "Алдымен деректер келісімін беріңіз.", RU: "Сначала дайте согласие на данные."})
		return
	}
	idem := strings.TrimSpace(r.Header.Get(IdempotencyHeader))
	if idem != "" && !reIdem.MatchString(idem) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_idempotency_key", msgIdem)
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
	if !b.Agree {
		httpx.Error(w, r, http.StatusBadRequest, "agreement_required", httpx.Msg{KK: "Өтініш мәтінімен таныстым және келісемін деген белгіні қойыңыз.", RU: "Отметьте, что ознакомлены с текстом заявления и согласны с ним."})
		return
	}

	if !serviceGate(w, r, b.ServiceID, b.ConfirmImportant) {
		return
	}
	// the region certificate (72-78, the institute picks the id) or another allowlisted online service by its schema
	generic := b.ServiceID != 0 && !ssc.IsCertificateService(b.ServiceID)
	svc, _ := ServiceInfo(b.ServiceID)
	needRegion := !generic || hasField(svc, FieldRegion)
	langs, okL := ParseLanguages(b.Languages)
	org, okO := cleanOrg(b.OrgName)
	if b.OrgType == 0 {
		b.OrgType = OrgTypeOther
	}
	regionName, regionRu, regionKz := strings.TrimSpace(b.RegionName), strings.TrimSpace(b.RegionNameRu), strings.TrimSpace(b.RegionNameKz)
	if !okL || (needRegion && (!okO || b.RegionID <= 0 || b.RegionID > 1<<30 || !slices.Contains(OrgTypes, b.OrgType) || utf8.RuneCountInString(regionName) > 200 ||
		utf8.RuneCountInString(regionRu) > 200 || utf8.RuneCountInString(regionKz) > 200 || (regionName == "" && regionRu == "" && regionKz == ""))) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid", msgCertBad)
		return
	}
	reason := strings.Join(strings.Fields(b.Reason), " ")
	if utf8.RuneCountInString(reason) > 500 || strings.IndexFunc(reason, unicode.IsControl) >= 0 {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_reason", msgReason)
		return
	}
	if !generic || !hasField(svc, FieldReason) {
		reason = ""
	}
	locked, release, err := sessionLock(ctx, certLockKey(u.ID))
	if err != nil {
		fail(w, r, "cert lock", err)
		return
	}
	if !locked {
		httpx.Error(w, r, http.StatusConflict, "cert_in_progress", msgInProgress)
		return
	}
	defer release()

	row, err := keyedCertRequest(ctx, u.ID, idem)
	if err != nil {
		certPersistenceFailure(w, r, 0, err)
		return
	}
	if row != nil && row.replay(w) {
		return
	}
	var in instituteInfo
	if generic {
		in = instituteInfo{Service: b.ServiceID}
	} else if in, err = certInstitute(ctx, u); err != nil {
		fail(w, r, "cert institute", err)
		return
	}
	if row != nil && !generic && ssc.IsCertificateService(row.service) {
		// The institute can be learned from a fresh list while the original request is pending.
		in.Key, in.Service = instituteOfService(row.service), row.service
	}
	if in.Service == 0 {
		httpx.Error(w, r, http.StatusConflict, "institute_required", msgInstitute)
		return
	}
	req := ssc.CertificateRequest{
		ServiceID: in.Service, Languages: langs, RegionCatoID: b.RegionID, RegionCato: regionName, RegionCatoRu: regionRu,
		RegionCatoKz: regionKz, OrgType: b.OrgType, OrgName: org, AnyService: generic, NoRegion: !needRegion,
		SubmitReason: reason, Agreement: b.Agree,
	}
	runCertRequest(w, r, u.ID, idem, in, req, row)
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

// openApplication: the student's newest unfinished application of the service (neither done nor failed).
func openApplication(apps []ssc.Application, service int) (ssc.Application, bool) {
	var best ssc.Application
	found := false
	for _, a := range apps {
		if a.ID <= 0 || a.ServiceID != service || a.Done() || a.Failed() {
			continue
		}
		if !found || a.ID > best.ID {
			best, found = a, true
		}
	}
	return best, found
}

/* ---------- PDF ---------- */

func certificatePDF(w http.ResponseWriter, r *http.Request, u *auth.User) {
	serveCertificatePDF(w, r, u, "", nil)
}

// A WA delivery must verify the original application reference through a
// pinned session. Interactive reads still address the currently linked account.
func serveCertificatePDF(w http.ResponseWriter, r *http.Request, u *auth.User, trackingRef string, generation *string) {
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
	if ok, retry := ratelimit.Allow(ctx, "platonus:pdf:"+strconv.FormatInt(u.ID, 10), PDFPerWindow, PDFWindow); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
		return
	}
	opener := open
	if generation != nil {
		if trackingRef == "" {
			httpx.Error(w, r, http.StatusGone, "cert_account_changed", msgCertAccount)
			return
		}
		opener = openCertificateReader
	}
	t, err := opener(ctx, u.ID)
	if err != nil {
		fail(w, r, "pdf open", err)
		return
	}
	cl := t.sscClient(platonusLang)
	var mine bool
	if generation != nil {
		owner, err := certificateOwner(ctx, u.ID, t)
		if err != nil {
			if t.isExpired(err) {
				err = ErrExpired
			}
			fail(w, r, "pdf owner", err)
			return
		}
		if certTrackingReference(owner, id) != trackingRef {
			httpx.Error(w, r, http.StatusGone, "cert_account_changed", msgCertAccount)
			return
		}
		link, ok := t.s.(interface{ LinkGeneration() string })
		if !ok || link.LinkGeneration() == "" {
			fail(w, r, "pdf owner", errors.New("missing Platonus link generation"))
			return
		}
		*generation = link.LinkGeneration()
		mine, err = liveCertificateOwnership(ctx, cl, id)
	} else {
		mine, err = ownsCertificate(ctx, u.ID, cl, id)
	}
	if err != nil {
		if t.isExpired(err) {
			if generation == nil {
				markExpired(ctx, u.ID)
			}
			err = ErrExpired
		}
		fail(w, r, "pdf list", err)
		return
	} else if !mine {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgNotFound)
		return
	}
	d, err := cl.GetApplication(ctx, id)
	if err != nil {
		var he *ssc.HTTPError
		switch {
		case t.isExpired(err):
			if generation == nil {
				markExpired(ctx, u.ID)
			}
			fail(w, r, "pdf", ErrExpired)
		case errors.As(err, &he) && (he.Status == 404 || he.Status == 403 || he.Status == 400):
			httpx.Error(w, r, http.StatusNotFound, "not_found", msgNotFound)
		default:
			fail(w, r, "pdf application", err)
		}
		return
	}
	if d.ID != id || !PDFService(d.ServiceID) {
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgNotFound)
		return
	}
	if generation != nil && !(ssc.Application{StatusID: d.StatusID}).Done() {
		httpx.Error(w, r, http.StatusConflict, "not_ready", msgNotReady)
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
			if generation == nil {
				markExpired(ctx, u.ID)
			}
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

func liveCertificateOwnership(ctx context.Context, cl *ssc.Client, id int) (bool, error) {
	apps, err := cl.ListApplications(ctx)
	if err != nil {
		return false, err
	}
	for _, a := range apps {
		if a.ID == id && PDFService(a.ServiceID) {
			return true, nil
		}
	}
	return false, nil
}

// ownsCertificate: the application id is in the student's own list and is a certificate service (72-78).
func ownsCertificate(ctx context.Context, userID int64, cl *ssc.Client, id int) (bool, error) {
	find := func(v Applications) bool {
		for _, a := range v.Items {
			if a.ID == id {
				return PDFService(a.ServiceID)
			}
		}
		return false
	}
	var stored Applications
	if had, err := loadOne(ctx, userID, KindApplications, &stored); err != nil {
		return false, err
	} else if had && find(stored) {
		return true, nil
	}
	apps, err := cl.ListApplications(ctx)
	if err != nil {
		return false, err
	}
	v := applicationsView(apps)
	_ = saveSnapshot(ctx, userID, KindApplications, v, "")
	return find(v), nil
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
		ServiceID int      `json:"serviceId"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return Draft{}, err
	}
	if a.ServiceID != 0 && !ssc.IsCertificateService(a.ServiceID) {
		// the chat never drafts tier 2/3 nor a service without a verified online form
		if svc, ok := ServiceInfo(a.ServiceID); !ok || svc.Tier != 1 || !svc.Online {
			return Draft{}, errNotDraftable
		}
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
	d.Institute = profileInstitute(u)
	if a.ServiceID != 0 && !ssc.IsCertificateService(a.ServiceID) {
		d.ServiceID = a.ServiceID
	}
	return d, nil
}

/* ---------- the other ЦОО services ---------- */

var (
	msgDenied        = httpx.Msg{KK: "Бұл өтінішті Platonus-та немесе ЦОО-да тапсырыңыз: SIVA арқылы берілмейді.", RU: "Это заявление подаётся в Platonus или в ЦОО: через SIVA его не отправить."}
	msgOffline       = httpx.Msg{KK: "Бұл қызметке SIVA-дан онлайн өтінім әзірге жоқ: Platonus-та немесе ЦОО-да тапсырыңыз.", RU: "Онлайн-заявки на эту услугу через SIVA пока нет: подайте в Platonus или в ЦОО."}
	msgImportant     = httpx.Msg{KK: "Бұл өтініш оқу жоспарыңызды не деректеріңізді өзгертеді: екінші растау керек.", RU: "Это заявление меняет учебный план или ваши данные: нужно второе подтверждение."}
	msgClosed        = httpx.Msg{KK: "Қазір өтінім қабылданбайды (Platonus мерзімі).", RU: "Сейчас заявки не принимаются (срок в Platonus)."}
	msgNeedsDocs     = httpx.Msg{KK: "Бұл өтінішке құжат көшірмелері керек: құжатпен ЦОО-ға барыңыз.", RU: "Для этого заявления нужны копии документов: обратитесь в ЦОО с документами."}
	msgReason        = httpx.Msg{KK: "Себеп мәтіні 500 таңбадан аспайды.", RU: "Причина — не больше 500 символов."}
	msgUnknownServic = httpx.Msg{KK: "Мұндай қызмет жоқ.", RU: "Такой услуги нет."}
)

// serviceGate applies the service rules before anything else happens: the denylist (403), the allowlist (404), the
// second confirmation of tier 2 (400) and the online forms (409 service_offline). True: the request may go on as
// a «справка по месту требования» (0 or 72-78), the only verified online form so far.
func serviceGate(w http.ResponseWriter, r *http.Request, id int, important bool) bool {
	if _, denied := Denied[id]; denied {
		httpx.Error(w, r, http.StatusForbidden, "service_denied", msgDenied)
		return false
	}
	if id == 0 || ssc.IsCertificateService(id) {
		return true
	}
	svc, ok := ServiceInfo(id)
	switch {
	case !ok:
		httpx.Error(w, r, http.StatusNotFound, "not_found", msgUnknownServic)
		return false
	case svc.Closed != "":
		httpx.JSON(w, http.StatusConflict, map[string]any{"error": map[string]any{"code": "service_closed",
			"message": msgText(r, msgClosed), "platonusMessage": svc.Closed}})
		return false
	case svc.NeedsDocs:
		httpx.Error(w, r, http.StatusConflict, "service_needs_documents", msgNeedsDocs)
		return false
	case !svc.Online:
		httpx.Error(w, r, http.StatusConflict, "service_offline", msgOffline)
		return false
	case svc.Tier >= 2 && !important:
		httpx.Error(w, r, http.StatusBadRequest, "confirm_important_required", msgImportant)
		return false
	}
	return true
}

func hasField(s Service, k FieldKind) bool { return slices.Contains(s.Fields, k) }

// provenServices: the services with at least one real successful submit through SIVA.
func provenServices(ctx context.Context) map[int]bool {
	out := map[int]bool{}
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select service_id from platonus_service_success`)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int32])
		for _, id := range ids {
			out[int(id)] = true
		}
		return err
	})
	return out
}

// PlatonusWeb is where the tier-3 services are filed (shown as a link).
const PlatonusWeb = "https://platonus.kazatu.kz"

// listServices: GET /api/me/platonus/services -> the allowlist (names, purposes, tiers, online/delivery) and the
// tier-3 services SIVA does not file, with the Platonus link.
func listServices(w http.ResponseWriter, r *http.Request, u *auth.User) {
	type deniedItem struct {
		ID   int `json:"id"`
		Name L   `json:"name"`
	}
	denied := []deniedItem{}
	for _, id := range []int{45, 15, 17, 19, 21, 27} {
		denied = append(denied, deniedItem{id, Denied[id]})
	}
	proven := provenServices(r.Context())
	list := make([]Service, len(Services))
	for i, s := range Services {
		s.Verified = s.Verified || proven[s.ID]
		list[i] = s
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"services": list, "denied": denied, "platonusUrl": PlatonusWeb, "perDay": CertPerDay})
}

// PDFService: the service's ready document is downloaded in SIVA: 72-78, or an allowlisted service whose recon shows
// online delivery (allowGetReadyDocOnline + templates). Nothing outside the allowlist.
func PDFService(id int) bool {
	if ssc.IsCertificateService(id) {
		return true
	}
	s, ok := ServiceInfo(id)
	return ok && s.Delivery == "pdf"
}
