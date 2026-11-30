package auth

// «Platonus арқылы кіру» (docs/PLATONUS.md): sign in with the university's Platonus account.
//
//	POST /api/auth/platonus {university, login, password, lang?, ref?} -> {user, needsConsent} + session cookie
//	POST /api/me/platonus   {university, login, password}              -> {user}: link Platonus to the signed-in account
//
// Platonus has no OAuth or OIDC. Its only public sign-in is POST <host>/rest/api/login with the login and password
// (200 + login_status "success" on success, HTTP 400 + "invalid" on a wrong pair; Accept: application/json makes
// Tomcat answer 406, so we send Accept: */*). The bridge is therefore unofficial and the password passes through
// this server, which sets every rule below:
//   - FEATURE_PLATONUS_LOGIN (off by default), or every route answers 404 like an unknown one;
//   - the Platonus address comes only from platonusRegistry (code, https), never from the request; PLATONUS_UNIVERSITIES
//     narrows the registry further (default "kazatu");
//   - one outgoing request per attempt: 10 s timeout, redirects never followed (a 3xx is "unavailable"), TLS verified
//     (Go's default), the answer read up to 64 KiB;
//   - the password lives only in that request: it is not stored, not logged, not put into an error, and the request
//     body bytes are zeroed after the call (the Go string itself cannot be wiped; it is dropped with the request);
//   - the account key is platonus_subject = HMAC-SHA256(server key, "<host>:<lower-cased login>"): the login itself is not stored;
//     the first successful sign-in creates the account (no email; the consent screen follows), marked as a verified
//     student of that university;
//   - throttles: per (university, login) 5 / 15 min (before Platonus locks the student's own account), per IP 60 /
//     15 min (a campus shares one NAT), per university 300 / 15 min (we must not become a hammer on their system).

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

// PlatonusUniversity is one university whose Platonus the bridge may call.
type PlatonusUniversity struct {
	ID string `json:"id"`
	// Name is the short Kazakh name; Names has it per interface language.
	Name  string            `json:"name"`
	Names map[string]string `json:"names"`
	// BaseURL: https only, from this file. Checked with GET /rest/api/version (Platonus 6.26.10, 2026-11-07):
	// platonus.kazatu.kz answers, platonus.kazatu.edu.kz does not.
	BaseURL string `json:"-"`
}

// Host is the hostname of BaseURL, part of the platonus_subject hash.
func (p PlatonusUniversity) Host() string {
	h := strings.TrimPrefix(strings.TrimPrefix(p.BaseURL, "https://"), "http://")
	h, _, _ = strings.Cut(h, "/")
	return strings.ToLower(h)
}

// platonusRegistry: the only addresses a password may ever be sent to. A variable only so that tests can point
// it at a fake Platonus (httptest); never set from the environment or a request.
var platonusRegistry = []PlatonusUniversity{{
	ID: "kazatu", Name: "ҚазАТЗУ",
	Names:   map[string]string{"kk": "ҚазАТЗУ", "ru": "КазАТИУ", "en": "KazATRU"},
	BaseURL: "https://platonus.kazatu.kz",
}}

const (
	platonusLoginPath   = "/rest/api/login"
	platonusVersionPath = "/rest/api/version"
	// platonusAccept: "application/json" makes Platonus' Tomcat answer 406 Not Acceptable.
	platonusAccept    = "*/*"
	platonusLoginCap  = 64 << 10
	platonusLoginMax  = 120
	platonusPassMax   = 256
	platonusVerifyVia = "platonus"
)

// platonusTimeout bounds the one login call (a variable for the timeout test only).
var platonusTimeout = 10 * time.Second

// platonusHTTP: TLS verified (default transport), no redirects, 10 s. Tests swap it for the fake's client.
var platonusHTTP = &http.Client{
	Timeout:       15 * time.Second, // the context deadline (platonusTimeout) is the real bound
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

var (
	platonusPerLogin = limit{5, 15 * time.Minute}
	platonusPerIP    = limit{60, 15 * time.Minute}
	platonusPerUni   = limit{300, 15 * time.Minute}
)

var (
	MsgPlatonusCreds = httpx.Msg{
		KK: "Platonus логині немесе құпия сөзі қате. Platonus-қа кіретін деректерді жазыңыз.",
		RU: "Неверный логин или пароль Platonus. Введите данные, с которыми входите в Platonus.",
	}
	MsgPlatonusDown = httpx.Msg{
		KK: "Platonus қазір жауап бермей тұр. Біраздан кейін қайталаңыз.",
		RU: "Platonus сейчас не отвечает. Попробуйте чуть позже.",
	}
	MsgPlatonusSlow = httpx.Msg{
		KK: "Platonus арқылы кіру әрекеті тым көп. 15 минуттан кейін қайталаңыз.",
		RU: "Слишком много попыток входа через Platonus. Повторите через 15 минут.",
	}
	MsgPlatonusUnexpected = httpx.Msg{
		KK: "Platonus күтпеген жауап қайтарды. Біраздан кейін қайталаңыз.",
		RU: "Platonus вернул неожиданный ответ. Попробуйте чуть позже.",
	}
	MsgPlatonusNotConfigured = httpx.Msg{
		KK: "Platonus-ты қосу бұл серверде бапталмаған.",
		RU: "Подключение Platonus на этом сервере не настроено.",
	}
	MsgPlatonusUni = httpx.Msg{
		KK: "Бұл университет үшін Platonus арқылы кіру әлі қосылмаған.",
		RU: "Для этого университета вход через Platonus пока не подключён.",
	}
	MsgPlatonusTaken = httpx.Msg{
		KK: "Бұл Platonus аккаунты басқа SIVA аккаунтына байланған. Аккаунттар біріктірілмейді.",
		RU: "Этот аккаунт Platonus уже привязан к другому аккаунту SIVA. Аккаунты не объединяются.",
	}
	MsgPlatonusMismatch = httpx.Msg{
		KK: "Бұл аккаунтқа басқа Platonus аккаунты байланған.",
		RU: "К этому аккаунту уже привязан другой аккаунт Platonus.",
	}
)

// PlatonusEnabled: FEATURE_PLATONUS_LOGIN and at least one allowed university.
func PlatonusEnabled() bool {
	return config.Bool("FEATURE_PLATONUS_LOGIN", false) && len(PlatonusUniversities()) > 0
}

// PlatonusUniversities: the registry narrowed by PLATONUS_UNIVERSITIES (comma list of ids, default "kazatu").
// An id that is not in the registry is ignored: the environment can switch a university off, never add an address.
func PlatonusUniversities() []PlatonusUniversity {
	allowed := config.List("PLATONUS_UNIVERSITIES", "kazatu")
	var out []PlatonusUniversity
	for _, u := range platonusRegistry {
		if slices.ContainsFunc(allowed, func(id string) bool { return strings.EqualFold(strings.TrimSpace(id), u.ID) }) {
			out = append(out, u)
		}
	}
	return out
}

func platonusUniversity(id string) (PlatonusUniversity, bool) {
	for _, u := range PlatonusUniversities() {
		if u.ID == id {
			return u, true
		}
	}
	return PlatonusUniversity{}, false
}

// universityName is the short name of a verified university id for the API.
func universityName(id string) string {
	for _, u := range platonusRegistry {
		if u.ID == id {
			return u.Name
		}
	}
	return id
}

func platonusRoutes(mux httpx.Router) {
	mux.HandleFunc("POST /api/auth/platonus", platonusOnly(Write(platonusSignIn)))
	mux.HandleFunc("POST /api/me/platonus", platonusOnly(Write(Need(platonusLink))))
	platonusImportRoutes(mux)
}

// platonusOnly answers exactly like an unknown route while the bridge is off.
func platonusOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !PlatonusEnabled() {
			httpx.Error(w, r, http.StatusNotFound, "not_found", httpx.MsgNotFound)
			return
		}
		h(w, r)
	}
}

/* ---------- the call to Platonus ---------- */

var (
	errPlatonusCreds = errors.New("platonus: wrong login or password")
	errPlatonusDown  = errors.New("platonus: unavailable")
	// errPlatonusUnexpected: Platonus answered, but not in a way we know (not JSON, a new login_status, a 4xx
	// other than "wrong password", no session tokens). Never taken for a success.
	errPlatonusUnexpected = errors.New("platonus: unexpected answer")
)

// platonusSession is what a successful login hands back. It is never logged or returned to the browser; with
// FEATURE_PLATONUS_IMPORT and PLATONUS_SESSION_KEY the sid and authToken are stored encrypted
// (platonus_session.go), nothing else is kept.
type platonusSession struct {
	sid       string
	authToken string
	login     string // normalized login, in memory only: for the masked display and the account key
	cookies   []*http.Cookie
	// password: a copy for the encrypted store (platonus_password.go), zeroed once stored or dropped
	password []byte
}

// NormalizePlatonusLogin trims and lower-cases a login and checks it: 1–120 characters, no spaces or control
// characters. Platonus does not care about case; our key does.
func NormalizePlatonusLogin(raw string) (string, bool) {
	l := strings.ToLower(strings.TrimSpace(raw))
	if l == "" || utf8.RuneCountInString(l) > platonusLoginMax ||
		strings.ContainsFunc(l, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return "", false
	}
	return l, true
}

// platonusSubjectKey is the server key of the account key: PLATONUS_SUBJECT_KEY (64 hex chars, set it explicitly in
// production: changing it unlinks every Platonus account), else derived from SESSION_SECRET with a distinct label.
func platonusSubjectKey() ([]byte, error) {
	if h := config.Str("PLATONUS_SUBJECT_KEY", ""); reHexKey.MatchString(h) {
		return hex.DecodeString(h)
	}
	sec, err := secret()
	if err != nil {
		return nil, err
	}
	m := hmac.New(sha256.New, sec)
	m.Write([]byte("platonus-subject-key-v1"))
	return m.Sum(nil), nil
}

// PlatonusSubject is the account key: hex HMAC-SHA256(server key, "platonus-subject-v1:<host>:<login>"), login
// already normalized. A plain hash of a student email would be enumerable; without the key it is not.
func PlatonusSubject(host, login string) (string, error) {
	key, err := platonusSubjectKey()
	if err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, key)
	m.Write([]byte("platonus-subject-v1:" + strings.ToLower(host) + ":" + login))
	return hex.EncodeToString(m.Sum(nil)), nil
}

// platonusLogin calls POST <base>/rest/api/login once. Errors never carry the password, the login or Platonus'
// answer body: only the host and the status, for the log.
func platonusLogin(ctx context.Context, uni PlatonusUniversity, login, password string) (platonusSession, error) {
	body, err := json.Marshal(map[string]string{"login": login, "password": password})
	if err != nil {
		return platonusSession{}, fmt.Errorf("%w: encode", errPlatonusDown)
	}
	defer clear(body) // the request body was the only copy we made of the password
	ctx, cancel := context.WithTimeout(ctx, platonusTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, uni.BaseURL+platonusLoginPath, bytes.NewReader(body))
	if err != nil {
		return platonusSession{}, fmt.Errorf("%w: %s request", errPlatonusDown, uni.Host())
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", platonusAccept)
	resp, err := platonusHTTP.Do(req)
	if err != nil {
		// url.Error carries only the method and the URL (no body); keep the class, not the text
		return platonusSession{}, fmt.Errorf("%w: %s: %s", errPlatonusDown, uni.Host(), netReason(err))
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, platonusLoginCap+1))
	switch {
	case err != nil:
		return platonusSession{}, fmt.Errorf("%w: %s: read: %s", errPlatonusDown, uni.Host(), netReason(err))
	case len(raw) > platonusLoginCap:
		return platonusSession{}, fmt.Errorf("%w: %s: answer over %d bytes", errPlatonusDown, uni.Host(), platonusLoginCap)
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return platonusSession{}, fmt.Errorf("%w: %s redirected (%d), not followed", errPlatonusDown, uni.Host(), resp.StatusCode)
	case resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized:
		return platonusSession{}, errPlatonusCreds
	case resp.StatusCode >= 500:
		return platonusSession{}, fmt.Errorf("%w: %s answered %d", errPlatonusDown, uni.Host(), resp.StatusCode)
	case resp.StatusCode != http.StatusOK: // e.g. 406 (Accept) or 404 (not Platonus at all)
		return platonusSession{}, fmt.Errorf("%w: %s answered %d", errPlatonusUnexpected, uni.Host(), resp.StatusCode)
	}
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil {
		return platonusSession{}, fmt.Errorf("%w: %s: not JSON", errPlatonusUnexpected, uni.Host())
	}
	status := strings.ToLower(pickString(payload, "login_status", "loginStatus", "status"))
	// Fail closed: only login_status "success" with both session tokens is a success.
	sid, authToken := pickString(payload, "sid"), pickString(payload, "auth_token")
	switch {
	case status == "success" && sid != "" && authToken != "":
		return platonusSession{sid: sid, authToken: authToken, login: login, cookies: resp.Cookies()}, nil
	case status == "invalid":
		return platonusSession{}, errPlatonusCreds
	case status == "success":
		return platonusSession{}, fmt.Errorf("%w: %s: success without sid/auth_token", errPlatonusUnexpected, uni.Host())
	}
	// anything else: Platonus may have changed; never take it for a success
	return platonusSession{}, fmt.Errorf("%w: %s: unknown login_status", errPlatonusUnexpected, uni.Host())
}

func allowLimit(ctx context.Context, key string, l limit) (bool, time.Duration) {
	return ratelimit.Allow(ctx, key, l.n, l.window)
}

// netReason: a short class of a transport error, without the URL or anything the server sent.
func netReason(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "Client.Timeout"):
		return "timeout"
	case strings.Contains(err.Error(), "certificate") || strings.Contains(err.Error(), "x509") || strings.Contains(err.Error(), "tls"):
		return "tls"
	}
	return "network"
}

// pickString: the first non-empty string (or number) under one of names, case-insensitive, at the top level.
func pickString(m map[string]any, names ...string) string {
	for _, n := range names {
		for k, v := range m {
			if !strings.EqualFold(k, n) {
				continue
			}
			switch x := v.(type) {
			case string:
				if s := strings.TrimSpace(x); s != "" {
					return clip(s, 512)
				}
			case float64:
				return fmt.Sprint(x)
			}
		}
	}
	return ""
}

/* ---------- handlers ---------- */

type platonusBody struct {
	University string   `json:"university"`
	Login      string   `json:"login"`
	Password   string   `json:"password"`
	Lang       string   `json:"lang"`
	Ref        string   `json:"ref"`
	Import     []string `json:"import"` // phase 2 (FEATURE_PLATONUS_IMPORT): the kinds the student ticked
}

// platonusAttempt decodes, throttles and calls Platonus. On false the answer is written.
func platonusAttempt(w http.ResponseWriter, r *http.Request) (platonusBody, PlatonusUniversity, string, platonusSession, bool) {
	var body platonusBody
	if err := httpx.Decode(r, &body, 4<<10); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return body, PlatonusUniversity{}, "", platonusSession{}, false
	}
	password := body.Password
	body.Password = "" // from here on only the local variable holds it, until the call below returns
	uni, ok := platonusUniversity(strings.TrimSpace(body.University))
	if !ok {
		httpx.Error(w, r, http.StatusBadRequest, "platonus_university", MsgPlatonusUni)
		return body, uni, "", platonusSession{}, false
	}
	login, ok := NormalizePlatonusLogin(body.Login)
	body.Login = ""
	if !ok || password == "" || utf8.RuneCountInString(password) > platonusPassMax {
		httpx.Error(w, r, http.StatusUnauthorized, "platonus_invalid", MsgPlatonusCreds)
		return body, uni, "", platonusSession{}, false
	}
	if _, err := secret(); err != nil {
		log.Printf("auth: %v", err)
		httpx.Error(w, r, http.StatusServiceUnavailable, "auth_off", MsgOff)
		return body, uni, "", platonusSession{}, false
	}
	if wantsSessionKept(body.Import) && PlatonusSessionKey() == nil {
		// the student asked for a connection we could not keep: refuse before the password leaves the server
		httpx.Error(w, r, http.StatusServiceUnavailable, "platonus_not_configured", MsgPlatonusNotConfigured)
		return body, uni, "", platonusSession{}, false
	}
	// Three counters; the login is keyed by an HMAC so rate_limits does not hold Platonus logins in clear. The
	// university counter comes last: it is only bumped by an attempt that passed the IP and per-login limits, i.e.
	// one that really reaches Platonus (a flood on one login must not exhaust the university's budget).
	for _, c := range []struct {
		key string
		l   limit
	}{
		{"p:ip:" + httpx.ClientIP(r), platonusPerIP},
		{"p:login:" + uni.ID + ":" + emailKey(uni.Host()+":"+login), platonusPerLogin},
		{"p:uni:" + uni.ID, platonusPerUni},
	} {
		if ok, retry := allowLimit(r.Context(), c.key, c.l); !ok {
			w.Header().Set("Retry-After", fmt.Sprint(int(retry.Seconds())+1))
			httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", MsgPlatonusSlow)
			return body, uni, "", platonusSession{}, false
		}
	}
	sess, err := platonusLogin(r.Context(), uni, login, password)
	switch {
	case errors.Is(err, errPlatonusCreds):
		httpx.Error(w, r, http.StatusUnauthorized, "platonus_invalid", MsgPlatonusCreds)
		return body, uni, "", platonusSession{}, false
	case errors.Is(err, errPlatonusUnexpected):
		log.Printf("auth: platonus: %v", err)
		httpx.Error(w, r, http.StatusBadGateway, "platonus_unexpected", MsgPlatonusUnexpected)
		return body, uni, "", platonusSession{}, false
	case err != nil:
		log.Printf("auth: platonus: %v", err) // host + class only (platonusLogin)
		httpx.Error(w, r, http.StatusServiceUnavailable, "platonus_unavailable", MsgPlatonusDown)
		return body, uni, "", platonusSession{}, false
	}
	// a correct login clears the per-account counter (the wrong tries before it must not lock the student out)
	ratelimit.Reset(r.Context(), "p:login:"+uni.ID+":"+emailKey(uni.Host()+":"+login))
	subject, err := PlatonusSubject(uni.Host(), login)
	if err != nil {
		log.Printf("auth: %v", err)
		httpx.Error(w, r, http.StatusServiceUnavailable, "auth_off", MsgOff)
		return body, uni, "", platonusSession{}, false
	}
	if wantsSessionKept(body.Import) {
		sess.password = []byte(password) // the caller clears this copy
	}
	return body, uni, subject, sess, true
}

var (
	errPlatonusTaken             = errors.New("platonus: linked to another user")
	errPlatonusMismatch          = errors.New("platonus: user linked to another Platonus account")
	errPlatonusBlocked           = errors.New("platonus: account deleted")
	errPlatonusConnectionChanged = errors.New("platonus: connection changed during authentication")
)

func platonusFail(w http.ResponseWriter, r *http.Request, what string, err error) {
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, errPlatonusTaken), errors.As(err, &pgErr) && pgErr.Code == "23505":
		httpx.Error(w, r, http.StatusConflict, "platonus_taken", MsgPlatonusTaken)
	case errors.Is(err, errPlatonusMismatch):
		httpx.Error(w, r, http.StatusConflict, "platonus_mismatch", MsgPlatonusMismatch)
	case errors.Is(err, errPlatonusBlocked):
		httpx.Error(w, r, http.StatusForbidden, "account_blocked", MsgDeleted)
	case errors.Is(err, errPlatonusConnectionChanged):
		httpx.Error(w, r, http.StatusConflict, "platonus_connection_changed", httpx.Msg{
			KK: "Platonus байланысы өзгерді. Баптауларды жаңартып, қайталап көріңіз.",
			RU: "Подключение Platonus изменилось. Обновите настройки и попробуйте снова.",
		})
	default:
		fail(w, r, what, err)
	}
}

// markVerified sets the verified-student columns (and the university name while the profile has none).
func markVerified(ctx context.Context, tx pgx.Tx, userID int64, uni PlatonusUniversity) (*User, error) {
	return ScanUser(tx.QueryRow(ctx, `update users set university_verified_id = $2, university_verified_via = $3,
			university_verified_at = now(), university = coalesce(nullif(university, ''), $4), last_seen_at = now()
		where id = $1 returning `+UserColumns, userID, uni.ID, platonusVerifyVia, uni.Name))
}

// POST /api/auth/platonus: sign in, or sign up on the first successful login.
func platonusSignIn(w http.ResponseWriter, r *http.Request) {
	body, uni, subject, sess, ok := platonusAttempt(w, r)
	if !ok {
		return
	}
	defer clear(sess.password)
	var u *User
	var result *platonusImportResult
	var err error
	// two first sign-ins of one Platonus account at once: the loser hits the unique key (23505); its second pass
	// finds the row the winner made, so it signs in rather than answering "taken"
	for attempt := 0; attempt < 2; attempt++ {
		if u, result, err = platonusSignInTx(r, body, uni, subject, sess); !isUniqueViolation(err) {
			break
		}
	}
	if err != nil {
		platonusFail(w, r, "platonus sign-in", err)
		return
	}
	finishPlatonusSignIn(w, r, u, result)
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func platonusSignInTx(r *http.Request, body platonusBody, uni PlatonusUniversity, subject string, sess platonusSession) (*User, *platonusImportResult, error) {
	ctx := r.Context()
	var u *User
	var result *platonusImportResult
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var id int64
		var deleted *time.Time
		err := tx.QueryRow(ctx, `select id, deleted_at from users where platonus_subject = $1 for update`, subject).Scan(&id, &deleted)
		switch {
		case err == nil && deleted != nil:
			return errPlatonusBlocked
		case err == nil:
		case errors.Is(err, pgx.ErrNoRows):
			// first sign-in = registration: no email (none is needed, nothing synthetic is shown), consent follows
			if err := tx.QueryRow(ctx, `insert into users (platonus_subject, lang, referred_by, last_seen_at)
				values ($1, $2, $3, now()) returning id`, subject, pickLang(body.Lang, r), nullable(CleanRef(body.Ref))).Scan(&id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `insert into audit_log (actor_id, action, target_id, reason, meta)
				values ($1, 'platonus_signup', $1, null, jsonb_build_object('university', $2::text))`, id, uni.ID); err != nil {
				return err
			}
		default:
			return err
		}
		if u, err = markVerified(ctx, tx, id, uni); err != nil {
			return err
		}
		if err := bootstrapAdmin(ctx, tx, u); err != nil {
			return err
		}
		result = keepPlatonusSession(ctx, tx, u, uni, sess, body.Import)
		if result != nil && result.Status == "active" {
			return advancePlatonusConnectionRevision(ctx, tx, u.ID)
		}
		return nil
	})
	return u, result, err
}

func finishPlatonusSignIn(w http.ResponseWriter, r *http.Request, u *User, result *platonusImportResult) {
	tok, err := Sign(newClaims(u.ID, u.SessionVersion, u.Role, time.Now()))
	if err != nil {
		log.Printf("auth: %v", err)
		httpx.Error(w, r, http.StatusServiceUnavailable, "auth_off", MsgOff)
		return
	}
	setCookie(w, r, tok, int(SessionTTLFor(u.Role).Seconds()))
	resp := map[string]any{"user": u, "needsConsent": u.NeedsConsent()}
	finishPlatonusImport(r.Context(), resp, u, result)
	httpx.JSON(w, http.StatusOK, resp)
}

// POST /api/me/platonus: link Platonus to the signed-in account, which becomes a verified student. The same
// Platonus account again refreshes the verification (and runs the import the student ticked).
func platonusLink(w http.ResponseWriter, r *http.Request, cur *User) {
	ctx := r.Context()
	// Need captured this revision during SIVA authentication, before the provider request.
	revision := ctx.Value(ctxKey{}).(*cached).platonusConnectionRevision
	body, uni, subject, sess, ok := platonusAttempt(w, r)
	if !ok {
		return
	}
	defer clear(sess.password)
	var u *User
	var result *platonusImportResult
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if err := lockSessionUser(ctx, tx); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `update users set platonus_connection_revision = platonus_connection_revision + 1
			where id = $1 and platonus_connection_revision = $2`, cur.ID, revision)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errPlatonusConnectionChanged
		}
		var owner int64
		err = tx.QueryRow(ctx, `select id from users where platonus_subject = $1`, subject).Scan(&owner)
		switch {
		case err == nil && owner != cur.ID:
			return errPlatonusTaken
		case err == nil: // already linked: refresh
		case errors.Is(err, pgx.ErrNoRows):
			tag, err := tx.Exec(ctx, `update users set platonus_subject = $2 where id = $1 and platonus_subject is null
				and deleted_at is null`, cur.ID, subject)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return errPlatonusMismatch
			}
			if _, err := tx.Exec(ctx, `insert into audit_log (actor_id, action, target_id, reason, meta)
				values ($1, 'platonus_link', $1, null, jsonb_build_object('university', $2::text))`, cur.ID, uni.ID); err != nil {
				return err
			}
		default:
			return err
		}
		if u, err = markVerified(ctx, tx, cur.ID, uni); err != nil {
			return err
		}
		if err := bootstrapAdmin(ctx, tx, u); err != nil {
			return err
		}
		result = keepPlatonusSession(ctx, tx, u, uni, sess, body.Import)
		return nil
	})
	if err != nil {
		platonusFail(w, r, "platonus link", err)
		return
	}
	resp := map[string]any{"user": u}
	finishPlatonusImport(ctx, resp, u, result)
	httpx.JSON(w, http.StatusOK, resp)
}

func advancePlatonusConnectionRevision(ctx context.Context, tx pgx.Tx, userID int64) error {
	_, err := tx.Exec(ctx, `update users set platonus_connection_revision = platonus_connection_revision + 1 where id = $1`, userID)
	return err
}

func reloadUser(ctx context.Context, id int64) (*User, error) {
	var u *User
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		u, err = ScanUser(tx.QueryRow(ctx, `select `+UserColumns+` from users where id = $1`, id))
		return err
	})
	return u, err
}
