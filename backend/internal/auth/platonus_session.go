package auth

// The student's Platonus session at rest (docs/PLATONUS.md): the sid and auth_token Platonus returned for ONE
// login, AES-256-GCM encrypted under PLATONUS_SESSION_KEY (64 hex chars), the same scheme as
// cafe/payments/session.go, with one addition: the additional authenticated data is "v1:<user id>", so a row
// copied to another user does not decrypt. The password is not part of it and is never stored. Nothing here logs
// or returns the plaintext, the tokens or the ciphertext.
//
// Future fetchers (schedule, grades) use OpenPlatonusConn + (*PlatonusConn).Do: on 401/403 the link becomes
// 'expired' and ErrSessionExpired comes back, so the UI asks the student to sign in again. There is no silent
// re-login: the password is not kept.

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

var (
	// ErrPlatonusNotConfigured: PLATONUS_SESSION_KEY is missing or not 64 hex chars.
	ErrPlatonusNotConfigured = errors.New("platonus: session key not configured")
	// ErrSessionExpired: Platonus rejected the stored session (or the link is already marked expired).
	ErrSessionExpired = errors.New("platonus: session expired, the student signs in again")
	// ErrPlatonusNotConnected: the user has no stored Platonus session.
	ErrPlatonusNotConnected  = errors.New("platonus: not connected")
	errPlatonusBadCiphertext = errors.New("platonus: bad session ciphertext")
)

var reHexKey = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// PlatonusSessionKey is the configured key, or nil when it is missing or malformed.
func PlatonusSessionKey() []byte {
	h := config.Str("PLATONUS_SESSION_KEY", "")
	if !reHexKey.MatchString(h) {
		return nil
	}
	k, _ := hex.DecodeString(h)
	return k
}

// platonusImportOn: FEATURE_PLATONUS_IMPORT, the switch for keeping the session (phase 2 of the bridge).
func platonusImportOn() bool { return config.Bool("FEATURE_PLATONUS_IMPORT", false) }

// PlatonusConnectEnabled: the bridge is on, sessions are kept and the key is set; what /api/features offers.
func PlatonusConnectEnabled() bool {
	return PlatonusEnabled() && platonusImportOn() && PlatonusSessionKey() != nil
}

// storedSession is the plaintext inside the ciphertext.
type storedSession struct {
	Host      string `json:"host"`
	SID       string `json:"sid"`
	AuthToken string `json:"auth_token"`
	// Cookies: the login cookies the legacy JSP pages need (gradebook, IUP, calendar); only the names in
	// platonusKeptCookies. Optional.
	Cookies map[string]string `json:"cookies,omitempty"`
}

// platonusKeptCookies: the Platonus login cookies kept next to sid/token (plt_lang is not a credential).
var platonusKeptCookies = []string{"JSESSIONID", "plt_auth_cookie"}

func keptCookies(cs []*http.Cookie) map[string]string {
	var out map[string]string
	for _, c := range cs {
		for _, n := range platonusKeptCookies {
			if c.Name == n && c.Value != "" {
				if out == nil {
					out = map[string]string{}
				}
				out[n] = c.Value
			}
		}
	}
	return out
}

const platonusCipherVersion = "v1"

func platonusAAD(userID int64) []byte {
	return []byte(platonusCipherVersion + ":" + strconv.FormatInt(userID, 10))
}

func encryptPlatonusSession(userID int64, s storedSession, key []byte) (string, error) {
	if len(key) != 32 {
		return "", ErrPlatonusNotConfigured
	}
	plain, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	defer clear(plain)
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nil, nonce, plain, platonusAAD(userID))
	return platonusCipherVersion + ":" + base64.StdEncoding.EncodeToString(nonce) + ":" + base64.StdEncoding.EncodeToString(ct), nil
}

// decryptPlatonusSession fails on a wrong key, another user's id or a tampered row; the student signs in again.
func decryptPlatonusSession(userID int64, ciphertext string, key []byte) (*storedSession, error) {
	if len(key) != 32 {
		return nil, ErrPlatonusNotConfigured
	}
	parts := strings.Split(ciphertext, ":")
	if len(parts) != 3 || parts[0] != platonusCipherVersion {
		return nil, errPlatonusBadCiphertext
	}
	nonce, err1 := base64.StdEncoding.DecodeString(parts[1])
	ct, err2 := base64.StdEncoding.DecodeString(parts[2])
	if err1 != nil || err2 != nil {
		return nil, errPlatonusBadCiphertext
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, errPlatonusBadCiphertext
	}
	plain, err := gcm.Open(nil, nonce, ct, platonusAAD(userID))
	if err != nil {
		return nil, errPlatonusBadCiphertext
	}
	defer clear(plain)
	var s storedSession
	if err := json.Unmarshal(plain, &s); err != nil || s.Host == "" || s.SID == "" || s.AuthToken == "" {
		return nil, errPlatonusBadCiphertext
	}
	return &s, nil
}

// maskPlatonusLogin keeps the first character and the last two: "b.***li". Short logins show only the first.
func maskPlatonusLogin(login string) string {
	r := []rune(login)
	switch {
	case len(r) == 0:
		return "***"
	case len(r) <= 4:
		return string(r[:1]) + ".***"
	}
	return string(r[:1]) + ".***" + string(r[len(r)-2:])
}

// storePlatonusSession upserts the active link under the caller's user row lock, including the encrypted login
// and password when available for automatic re-login.
func storePlatonusSession(ctx context.Context, tx pgx.Tx, userID int64, uni PlatonusUniversity, sess platonusSession) error {
	ct, err := encryptPlatonusSession(userID, storedSession{Host: uni.Host(), SID: sess.sid, AuthToken: sess.authToken, Cookies: keptCookies(sess.cookies)}, PlatonusSessionKey())
	if err != nil {
		return err
	}
	var pw any
	if len(sess.password) > 0 && sess.login != "" {
		if key := PlatonusPasswordKey(); key != nil {
			p, err := encryptPlatonusCreds(userID, sess.login, sess.password, key)
			if err != nil {
				return err
			}
			pw = p
		}
	}
	_, err = tx.Exec(ctx, `insert into platonus_links (user_id, host, login_mask, session_ciphertext, status, connected_at, last_checked_at, password_ciphertext)
		values ($1, $2, $3, $4, 'active', now(), now(), $5)
		on conflict (user_id) do update set host = excluded.host, login_mask = excluded.login_mask,
			session_ciphertext = excluded.session_ciphertext, status = 'active', connected_at = now(),
			last_checked_at = now(), expires_hint = null, expired_reason = null,
			link_generation = excluded.link_generation, password_ciphertext = coalesce(excluded.password_ciphertext, platonus_links.password_ciphertext)`,
		userID, uni.Host(), maskPlatonusLogin(sess.login), ct, pw)
	if err != nil {
		return err
	}
	// An explicit connection starts a new generation. Release the previous generation's claim.
	_, err = tx.Exec(ctx, `update platonus_sync set running_since = null where user_id = $1 and running_since is not null`, userID)
	return err
}

/* ---------- the Client future fetchers use ---------- */

// PlatonusConn is a decrypted session of one user. Keep it for one request chain, not in a global.
type PlatonusConn struct {
	UserID     int64
	uni        PlatonusUniversity
	mu         sync.Mutex
	sid        string
	token      string
	cookie     string // "JSESSIONID=...; plt_auth_cookie=...", empty when none were kept
	ciphertext string // identifies the original link session for the pinned transport
	generation string // the explicit link this session belongs to
	// relogged: this connection already signed in again once (never twice in one request chain)
	relogged bool
}

// Host is the Platonus host the session belongs to (requests to any other host are refused).
func (c *PlatonusConn) Host() string { return c.uni.Host() }

// URL joins a path ("/rest/...") to the university's base address.
func (c *PlatonusConn) URL(path string) string { return c.uni.BaseURL + path }

// OpenPlatonusConn loads and decrypts the user's session. ErrPlatonusNotConnected: no row; ErrSessionExpired:
// the link is expired and no automatic re-login was possible now; ErrPlatonusNotConfigured: no key. An expired link
// with a stored password is signed in again first (relogin rules).
func OpenPlatonusConn(ctx context.Context, userID int64) (*PlatonusConn, error) {
	return openPlatonusConn(ctx, userID, true, "")
}

// OpenPlatonusConnForGeneration opens the link claimed by a background sync. The generation is selected before
// a possible re-login so a stale sync cannot refresh a replacement link.
func OpenPlatonusConnForGeneration(ctx context.Context, userID int64, generation string) (*PlatonusConn, error) {
	if generation == "" {
		return nil, ErrPlatonusNotConnected
	}
	return openPlatonusConn(ctx, userID, true, generation)
}

func openPlatonusConn(ctx context.Context, userID int64, refreshExpired bool, expectedGeneration string) (*PlatonusConn, error) {
	key := PlatonusSessionKey()
	if key == nil {
		return nil, ErrPlatonusNotConfigured
	}
	var ct, status, generation string
	var hasPw bool
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select session_ciphertext, status, password_ciphertext is not null, link_generation::text
			from platonus_links where user_id = $1 and ($2 = '' or link_generation::text = $2)`, userID, expectedGeneration).
			Scan(&ct, &status, &hasPw, &generation)
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, ErrPlatonusNotConnected
	case err != nil:
		return nil, err
	case status != "active" && (!refreshExpired || !hasPw):
		return nil, ErrSessionExpired
	}
	s, err := decryptPlatonusSession(userID, ct, key)
	if err != nil {
		return nil, err
	}
	for _, u := range PlatonusUniversities() { // a university switched off by PLATONUS_UNIVERSITIES is not used
		if u.Host() == s.Host {
			c := &PlatonusConn{UserID: userID, uni: u, sid: s.SID, token: s.AuthToken, cookie: cookieHeader(s.Cookies), ciphertext: ct, generation: generation}
			if status != "active" {
				if err := c.relogin(ctx); err != nil {
					return nil, err
				}
			}
			return c, nil
		}
	}
	return nil, ErrPlatonusNotConnected // the university left the registry
}

// PinnedPlatonusConn keeps the exact session that was opened for a certificate
// operation. It never replaces that session or replays a provider request.
type PinnedPlatonusConn struct{ conn *PlatonusConn }

func OpenPinnedPlatonusConn(ctx context.Context, userID int64) (*PinnedPlatonusConn, error) {
	return openPinnedPlatonusConn(ctx, userID, false)
}

// OpenPinnedPlatonusReadConn may refresh a previously expired link before
// pinning its new session. Each request in the connection still dispatches
// once. Certificate writes use OpenPinnedPlatonusConn.
func OpenPinnedPlatonusReadConn(ctx context.Context, userID int64) (*PinnedPlatonusConn, error) {
	return openPinnedPlatonusConn(ctx, userID, true)
}

func openPinnedPlatonusConn(ctx context.Context, userID int64, refreshExpired bool) (*PinnedPlatonusConn, error) {
	c, err := openPlatonusConn(ctx, userID, refreshExpired, "")
	if err != nil {
		return nil, err
	}
	return &PinnedPlatonusConn{c}, nil
}

func (p *PinnedPlatonusConn) URL(path string) string { return p.conn.URL(path) }

// LinkGeneration returns the explicit Platonus link used for this connection.
func (p *PinnedPlatonusConn) LinkGeneration() string { return p.conn.generation }

// PlatonusDispatchPrevented means the local pin check refused the request
// before the HTTP transport was invoked.
type PlatonusDispatchPrevented struct{ Cause error }

func (e *PlatonusDispatchPrevented) Error() string      { return e.Cause.Error() }
func (e *PlatonusDispatchPrevented) Unwrap() error      { return e.Cause }
func (e *PlatonusDispatchPrevented) DispatchPrevented() {}

func (p *PinnedPlatonusConn) Do(req *http.Request) (*http.Response, error) {
	ctx, c := req.Context(), p.conn
	var current bool
	if err := db.QueryRow(ctx, `select exists (select 1 from platonus_links
		where user_id = $1 and session_ciphertext = $2 and link_generation = $3::uuid and status = 'active')`,
		c.UserID, c.ciphertext, c.generation).Scan(&current); err != nil {
		return nil, &PlatonusDispatchPrevented{Cause: err}
	}
	if !current {
		return nil, &PlatonusDispatchPrevented{Cause: ErrSessionExpired}
	}
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		req = req.Clone(ctx)
		req.GetBody = nil
	}
	resp, err := c.send(req)
	if err != nil || (resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden) {
		return resp, err
	}
	if expired, _ := c.probeStatus(ctx); !expired {
		return resp, nil
	}
	resp.Body.Close()
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update platonus_links set status = 'expired', last_checked_at = now(),
			expired_reason = coalesce(expired_reason, 'session')
			where user_id = $1 and session_ciphertext = $2 and link_generation = $3::uuid`, c.UserID, c.ciphertext, c.generation)
		return err
	})
	return nil, ErrSessionExpired
}

// Verified live 2026-11-23 (docs/PLATONUS_API.md): authenticated REST calls carry the headers `sid: <sid>` and
// `token: <auth_token>`; the legacy JSP pages (/current_progress_gradebook_student, /indcur, /calendarview) want the
// login cookies JSESSIONID and plt_auth_cookie instead, which Do sends as well when they were kept.
const (
	platonusSIDHeader   = "sid"
	platonusTokenHeader = "token"
	// PlatonusHealthPath: the session check, a cheap call that needs the token: the student's own card. NOT
	// /rest/api/person/personID: verified live 2026-11-24 it answers 200 with no session at all (no sid, no token, a
	// bad token), while the card and the student service centre answer 401 once the token expires.
	PlatonusHealthPath = "/rest/integralGpa/selfStudentCard/ru"
)

func cookieHeader(m map[string]string) string {
	var parts []string
	for _, n := range platonusKeptCookies {
		if v, ok := m[n]; ok {
			parts = append(parts, n+"="+v)
		}
	}
	return strings.Join(parts, "; ")
}

// Do sends req to the user's Platonus with the session attached. The request must be https to the session's own
// host (the tokens never go anywhere else); redirects are not followed. A 401/403 alone does not expire the
// session: Platonus answers 403 (an nginx "404" body) for unknown paths. Do then runs the health check
// (PlatonusHealthPath, the student card: it needs the token). When that is refused too, the server signs in again
// with the stored password (relogin, at most once per connection and once per user in 10 minutes) and sends the
// request once more with the new session; without that the link is marked expired and ErrSessionExpired returned.
// A healthy session hands the original answer back as it was. The caller closes the response body.
func (c *PlatonusConn) Do(req *http.Request) (*http.Response, error) {
	resp, err := c.send(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden {
		return resp, nil
	}
	expired, herr := c.probe(req.Context())
	if herr != nil || !expired {
		return resp, nil
	}
	resp.Body.Close()
	if err := c.relogin(req.Context()); err != nil {
		return nil, err
	}
	again := req.Clone(req.Context())
	if req.Body != nil && req.Body != http.NoBody {
		if req.GetBody == nil {
			return nil, ErrSessionExpired // the body is gone; the next call has the new session
		}
		b, err := req.GetBody()
		if err != nil {
			return nil, ErrSessionExpired
		}
		again.Body = b
	}
	resp, err = c.send(again)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		if exp, _ := c.probe(req.Context()); exp {
			resp.Body.Close()
			c.markExpired(req.Context(), "session")
			return nil, ErrSessionExpired
		}
	}
	return resp, nil
}

// send: one request with the session attached, no expiry handling.
func (c *PlatonusConn) send(req *http.Request) (*http.Response, error) {
	if req.URL == nil || req.URL.Scheme != "https" || !strings.EqualFold(req.URL.Host, c.uni.Host()) {
		return nil, errors.New("platonus: request is not for the session's host")
	}
	c.mu.Lock()
	sid, token, cookie := c.sid, c.token, c.cookie
	c.mu.Unlock()
	req = req.Clone(req.Context())
	req.Header.Set(platonusSIDHeader, sid)
	req.Header.Set(platonusTokenHeader, token)
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", platonusAccept)
	}
	resp, err := platonusHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %s", errPlatonusDown, c.uni.Host(), netReason(err))
	}
	return resp, nil
}

// probe runs the health check: expired when Platonus refuses the session (401/403); 2xx stamps last_checked_at;
// anything else is an error that says nothing about the session.
func (c *PlatonusConn) probe(ctx context.Context) (bool, error) {
	expired, err := c.probeStatus(ctx)
	if err == nil && !expired {
		_ = db.Tx(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `update platonus_links set last_checked_at = now() where user_id = $1 and link_generation = $2::uuid`,
				c.UserID, c.generation)
			return err
		})
	}
	return expired, err
}

func (c *PlatonusConn) probeStatus(ctx context.Context) (bool, error) {
	hc, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL(PlatonusHealthPath), nil)
	if err != nil {
		return false, err
	}
	resp, err := c.send(hc)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, platonusLoginCap))
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return true, nil
	case resp.StatusCode/100 != 2:
		return false, fmt.Errorf("%w: %s health answered %d", errPlatonusUnexpected, c.uni.Host(), resp.StatusCode)
	}
	return false, nil
}

// Health checks the session with GET PlatonusHealthPath: nil while it works (also after an automatic re-login),
// ErrSessionExpired (and the link marked expired) when Platonus rejects it and no re-login was possible.
func (c *PlatonusConn) Health(ctx context.Context) error {
	expired, err := c.probe(ctx)
	if err != nil || !expired {
		return err
	}
	return c.relogin(ctx)
}

// ErrPlatonusPasswordChanged: the automatic re-login was refused (wrong login/password): the stored password is
// deleted, the link is expired with reason password_changed. It is an ErrSessionExpired too.
var ErrPlatonusPasswordChanged = fmt.Errorf("%w (the Platonus password changed)", ErrSessionExpired)

// reloginEvery: at most one automatic re-login per user in this window.
var reloginEvery = 10 * time.Minute

// relogin signs in again with the stored login + password (POST /rest/api/login, once) and keeps the new session.
// ErrSessionExpired (link marked expired): no stored password, this connection or this user (10 min) already
// tried, or the per-login / per-university limits are reached. ErrPlatonusPasswordChanged: Platonus refused the
// pair. A network failure or 5xx comes back as it is and leaves the link alone.
func (c *PlatonusConn) relogin(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.relogged {
		c.markExpired(ctx, "session")
		return ErrSessionExpired
	}
	c.relogged = true
	key := PlatonusPasswordKey()
	var pw *string
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select password_ciphertext from platonus_links where user_id = $1 and link_generation = $2::uuid`,
			c.UserID, c.generation).Scan(&pw)
	})
	if err != nil || pw == nil || key == nil {
		c.markExpired(ctx, "session")
		return ErrSessionExpired
	}
	login, password, err := decryptPlatonusCreds(c.UserID, *pw, key)
	if err != nil {
		c.markExpired(ctx, "session")
		return ErrSessionExpired
	}
	defer clear(password)
	uid := strconv.FormatInt(c.UserID, 10)
	for _, k := range []struct {
		key string
		l   limit
	}{
		{"p:relogin:" + uid, limit{1, reloginEvery}},
		{"p:login:" + c.uni.ID + ":" + emailKey(c.uni.Host()+":"+login), platonusPerLogin},
		{"p:uni:" + c.uni.ID, platonusPerUni},
	} {
		if ok, _ := allowLimit(ctx, k.key, k.l); !ok {
			c.markExpired(ctx, "session")
			return ErrSessionExpired
		}
	}
	sess, err := platonusLogin(ctx, c.uni, login, string(password))
	switch {
	case errors.Is(err, errPlatonusCreds):
		wctx := context.WithoutCancel(ctx)
		_ = db.Tx(wctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(wctx, `update platonus_links set password_ciphertext = null, status = 'expired', expired_reason = 'password_changed',
				last_checked_at = now() where user_id = $1 and link_generation = $2::uuid`, c.UserID, c.generation)
			return err
		})
		log.Printf("auth: platonus: user %d: automatic re-login refused", c.UserID)
		return ErrPlatonusPasswordChanged
	case err != nil:
		log.Printf("auth: platonus: user %d: automatic re-login: %v", c.UserID, err) // host + class only
		return err
	}
	ct, err := encryptPlatonusSession(c.UserID, storedSession{Host: c.uni.Host(), SID: sess.sid, AuthToken: sess.authToken, Cookies: keptCookies(sess.cookies)}, PlatonusSessionKey())
	if err != nil {
		return err
	}
	wctx := context.WithoutCancel(ctx)
	if err := db.Tx(wctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(wctx, `update platonus_links set session_ciphertext = $2, status = 'active', expired_reason = null,
			last_checked_at = now(), relogin_at = now() where user_id = $1 and link_generation = $3::uuid`, c.UserID, ct, c.generation)
		if err == nil && tag.RowsAffected() != 1 {
			return ErrSessionExpired
		}
		return err
	}); err != nil {
		return err
	}
	ratelimit.Reset(ctx, "p:login:"+c.uni.ID+":"+emailKey(c.uni.Host()+":"+login))
	c.sid, c.token, c.cookie = sess.sid, sess.authToken, cookieHeader(keptCookies(sess.cookies))
	c.ciphertext = ct
	return nil
}

// Refresh signs in again with the stored password (same limits as the automatic re-login). The JSP pages
// (gradebook, IUP, calendar) live on a Tomcat session cookie that expires much sooner than the REST token, so a
// legacy page that comes back unrecognised is retried once after Refresh.
func (c *PlatonusConn) Refresh(ctx context.Context) error {
	c.mu.Lock()
	c.relogged = false
	c.mu.Unlock()
	return c.relogin(ctx)
}

func (c *PlatonusConn) markExpired(ctx context.Context, reason string) {
	if ctx.Err() != nil {
		ctx = context.WithoutCancel(ctx)
	}
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update platonus_links set status = 'expired', last_checked_at = now(),
			expired_reason = coalesce(nullif(expired_reason, 'session'), $2)
			where user_id = $1 and link_generation = $3::uuid`, c.UserID, reason, c.generation)
		return err
	})
	if err != nil {
		log.Printf("auth: platonus: mark expired user %d: %v", c.UserID, err)
	}
}

/* ---------- status and disconnect ---------- */

type platonusStatusBody struct {
	Connected     bool       `json:"connected"`
	Status        string     `json:"status"` // "active", "expired" or "none"
	University    string     `json:"university,omitempty"`
	LoginMask     string     `json:"loginMask,omitempty"`
	ConnectedAt   *time.Time `json:"connectedAt"`
	LastCheckedAt *time.Time `json:"lastCheckedAt"`
	// Reason of an expired link: "session" or "password_changed" (the UI asks to sign in with the new password)
	Reason *string `json:"reason,omitempty"`
}

// GET /api/me/platonus: never the ciphertext or the tokens.
func platonusStatus(w http.ResponseWriter, r *http.Request, u *User) {
	out := platonusStatusBody{Status: "none"}
	var host string
	err := db.Tx(r.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(r.Context(), `select host, login_mask, status, connected_at, last_checked_at, case when status = 'expired' then expired_reason end
			from platonus_links where user_id = $1`, u.ID).Scan(&host, &out.LoginMask, &out.Status, &out.ConnectedAt, &out.LastCheckedAt, &out.Reason)
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		fail(w, r, "platonus status", err)
		return
	default:
		out.Connected = out.Status == "active"
		for _, uni := range platonusRegistry {
			if uni.Host() == host {
				out.University = uni.ID
			}
		}
	}
	httpx.JSON(w, http.StatusOK, out)
}

// DELETE /api/me/platonus: forgets the stored session (always) and, when the account has another way in
// (Telegram, Google, or a verified email with a password), also unlinks Platonus as a sign-in method and clears the
// verified-student mark. A Platonus-only account keeps the link (it is its only identity): the answer says
// signInKept. No Platonus logout call: no logout endpoint is known (the session times out there).
func platonusDisconnect(w http.ResponseWriter, r *http.Request, u *User) {
	ctx := r.Context()
	kept := false
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if err := lockSessionUser(ctx, tx); err != nil {
			return err
		}
		if err := advancePlatonusConnectionRevision(ctx, tx, u.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from platonus_links where user_id = $1`, u.ID); err != nil {
			return err
		}
		var linked, other bool
		err := tx.QueryRow(ctx, `select platonus_subject is not null,
				telegram_id is not null or google_sub is not null
				or (email is not null and email_verified_at is not null and exists(select 1 from user_passwords p where p.user_id = users.id))
			from users where id = $1`, u.ID).Scan(&linked, &other)
		if err != nil || !linked {
			return err
		}
		if !other {
			kept = true
			return nil
		}
		if _, err := tx.Exec(ctx, `update users set platonus_subject = null, university_verified_id = null,
				university_verified_via = null, university_verified_at = null, study_group = null, speciality = null,
				profile_source = null, profile_imported_at = null where id = $1`, u.ID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into audit_log (actor_id, action, target_id, reason, meta)
			values ($1, 'platonus_unlink', $1, null, '{}'::jsonb)`, u.ID)
		return err
	})
	if err != nil {
		fail(w, r, "platonus disconnect", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"connected": false, "status": "none", "signInKept": kept})
}
