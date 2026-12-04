// Package auth signs students in with Telegram (Mini App initData or Login Widget) or with
// email + password (email.go), keeps them signed in with an HMAC-signed cookie and guards
// state-changing requests (origin check + rate limits). Role and deleted_at are re-read from the database on every
// request, so a revoked role or a deleted account takes effect at once.
package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

// User is an account as the API returns it. GPA and phone are never stored server-side.
type User struct {
	ID             int64   `json:"id"`
	TelegramID     *int64  `json:"telegramId"` // null for an email-only account
	Email          *string `json:"email"`      // null until an email sign-in is set up
	EmailVerified  bool    `json:"emailVerified"`
	GoogleLinked   bool    `json:"googleLinked"`   // a Google account is linked (users.google_sub); the sub itself stays server-side
	PlatonusLinked bool    `json:"platonusLinked"` // a Platonus account is linked (users.platonus_subject, a hash); platonus.go
	// UniversityVerified: the university confirmed the student (Platonus sign-in); nil otherwise. Server-only columns,
	// so editing the free-text University does not touch it.
	UniversityVerified *VerifiedUniversity `json:"universityVerified"`
	StudyGroup         *string             `json:"studyGroup"`        // imported from Platonus (FEATURE_PLATONUS_IMPORT)
	Speciality         *string             `json:"speciality"`        // imported from Platonus
	ProfileSource      *string             `json:"profileSource"`     // "platonus" while imported profile data is kept
	ProfileImportedAt  *time.Time          `json:"profileImportedAt"` // when it was imported
	Username           *string             `json:"username"`
	Name               *string             `json:"name"`
	Lang               string              `json:"lang"`
	University         *string             `json:"university"`
	Faculty            *string             `json:"faculty"`
	Course             *int16              `json:"course"`
	City               *string             `json:"city"`
	Role               string              `json:"role"`
	ConsentAt          *time.Time          `json:"consentAt"`
	IsAdult            *bool               `json:"isAdult"`
	CreatedAt          time.Time           `json:"createdAt"`
	SessionVersion     int                 `json:"-"`
	DeletedAt          *time.Time          `json:"-"`
	// Scopes are the scoped admin rights of admin_grants ("moderator"); Blocked is a user_blocks row.
	// Both are read with the session on every request (lookup); ScanUser leaves them empty.
	Scopes  []string `json:"scopes"`
	Blocked bool     `json:"blocked"`
	// StudentVerified: a live student verification (internal/verify, spec 05). GET /api/me fills it
	// from verify.Status; the digital student card shows «Расталмаған» until it is true.
	StudentVerified bool `json:"studentVerified"`
}

// VerifiedUniversity is users.university_verified_*: which university confirmed the student, how and when.
type VerifiedUniversity struct {
	ID   string    `json:"id"`
	Name string    `json:"name"`
	Via  string    `json:"via"`
	At   time.Time `json:"at"`
}

// Scope names of admin_grants.
const ScopeModerator = "moderator"

// Can reports whether the user holds the scoped admin right; an admin holds every scope.
func (u *User) Can(scope string) bool {
	return u != nil && (u.Role == "admin" || slices.Contains(u.Scopes, scope))
}

// NeedsConsent is true until the student accepts the consent screen.
func (u *User) NeedsConsent() bool { return u.ConsentAt == nil }

// UserColumns matches ScanUser.
const UserColumns = `id, telegram_id, email, email_verified_at is not null, tg_username, name, lang,
	university, faculty, course, city, role::text, consent_at, is_adult, created_at, session_version, deleted_at, google_sub is not null,
	platonus_subject is not null, university_verified_id, university_verified_via, university_verified_at,
	study_group, speciality, profile_source, profile_imported_at`

// ScanUser reads one row selected with UserColumns.
func ScanUser(row pgx.Row) (*User, error) {
	var u User
	var vID, vVia *string
	var vAt *time.Time
	err := row.Scan(&u.ID, &u.TelegramID, &u.Email, &u.EmailVerified, &u.Username, &u.Name, &u.Lang, &u.University, &u.Faculty,
		&u.Course, &u.City, &u.Role, &u.ConsentAt, &u.IsAdult, &u.CreatedAt, &u.SessionVersion, &u.DeletedAt, &u.GoogleLinked,
		&u.PlatonusLinked, &vID, &vVia, &vAt, &u.StudyGroup, &u.Speciality, &u.ProfileSource, &u.ProfileImportedAt)
	if err != nil {
		return nil, err
	}
	if vID != nil && vVia != nil && vAt != nil {
		u.UniversityVerified = &VerifiedUniversity{ID: *vID, Name: universityName(*vID), Via: *vVia, At: *vAt}
	}
	return &u, nil
}

var (
	MsgOrigin  = httpx.Msg{KK: "Бұл сұраныс тек SIVA сайтынан қабылданады.", RU: "Этот запрос принимается только с сайта SIVA."}
	MsgTGBad   = httpx.Msg{KK: "Telegram деректері расталмады. Қайта кіріп көріңіз.", RU: "Не удалось проверить данные Telegram. Попробуйте войти снова."}
	MsgTGOld   = httpx.Msg{KK: "Кіру сілтемесінің мерзімі өтті. Қайта кіріңіз.", RU: "Срок входа истёк. Войдите снова."}
	MsgOff     = httpx.Msg{KK: "Кіру уақытша қолжетімсіз.", RU: "Вход временно недоступен."}
	MsgDeleted = httpx.Msg{KK: "Бұл аккаунт бұғатталған.", RU: "Этот аккаунт заблокирован."}
	MsgBlocked = httpx.Msg{
		KK: "Аккаунтыңыз әкімші шешімімен шектелген: жазу, жариялау және тапсырыс беру уақытша жабық. Сұрақ болса, қолдауға жазыңыз.",
		RU: "Ваш аккаунт ограничен администратором: писать, публиковать и оформлять заказы временно нельзя. По вопросам напишите в поддержку.",
	}
	MsgTGTaken = httpx.Msg{
		KK: "Бұл Telegram басқа SIVA аккаунтына байланған. Аккаунттар біріктірілмейді: шығып, Telegram арқылы кіріңіз немесе аккаунттардың бірін өшіріңіз.",
		RU: "Этот Telegram уже привязан к другому аккаунту SIVA. Аккаунты не объединяются: выйдите и войдите через Telegram или удалите один из аккаунтов.",
	}
	MsgTGTakenBot = httpx.Msg{
		KK: "Бұл Telegram бұрын тек ботта қолданылған. Ботқа /stop жіберіп, бот деректерін өшіріңіз, содан кейін Telegram-ды қайта қосыңыз.",
		RU: "Этот Telegram уже использовался в боте. Отправьте боту /stop, чтобы удалить данные бота, затем привяжите Telegram снова.",
	}
)

type ctxKey struct{}

type cached struct {
	u                          *User
	claims                     Claims
	bearer                     bool // the token came in "Authorization: Bearer", not the cookie
	platonusConnectionRevision int64
}

// Current returns the signed-in user or nil. The token's session_version must match the
// database and the account must not be deleted. The lookup runs through db.WithUser.
func Current(r *http.Request) *User {
	if c, ok := r.Context().Value(ctxKey{}).(*cached); ok {
		return c.u
	}
	return lookup(r).u
}

func lookup(r *http.Request) *cached {
	tok, bearer := tokenFrom(r)
	if tok == "" {
		return &cached{}
	}
	now := time.Now()
	c, err := Parse(tok, now)
	if err != nil {
		return &cached{}
	}
	var u *User
	var revoked bool
	var platonusRevision int64
	err = db.WithUser(r.Context(), c.UserID, func(tx pgx.Tx) error {
		// one round trip (columns in ScanUser order, then the session checks): every signed-in request runs this,
		// and the 9:00 rush is bound by database round trips, not CPU (scripts/load)
		var x User
		var vID, vVia *string
		var vAt *time.Time
		err := tx.QueryRow(r.Context(), "select "+UserColumns+`,
				exists(select 1 from revoked_sessions where sid = $1),
				exists(select 1 from user_blocks where user_id = app_user_id()),
				array(select scope from admin_grants where user_id = app_user_id() order by scope), platonus_connection_revision
			from users where id = app_user_id()`, c.sid()).
			Scan(&x.ID, &x.TelegramID, &x.Email, &x.EmailVerified, &x.Username, &x.Name, &x.Lang, &x.University, &x.Faculty,
				&x.Course, &x.City, &x.Role, &x.ConsentAt, &x.IsAdult, &x.CreatedAt, &x.SessionVersion, &x.DeletedAt, &x.GoogleLinked,
				&x.PlatonusLinked, &vID, &vVia, &vAt, &x.StudyGroup, &x.Speciality, &x.ProfileSource, &x.ProfileImportedAt,
				&revoked, &x.Blocked, &x.Scopes, &platonusRevision)
		if err != nil {
			return err
		}
		if vID != nil && vVia != nil && vAt != nil {
			x.UniversityVerified = &VerifiedUniversity{ID: *vID, Name: universityName(*vID), Via: *vVia, At: *vAt}
		}
		u = &x
		return nil
	})
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) && !errors.Is(err, db.ErrNoDB) {
			log.Printf("auth: load user %d: %v", c.UserID, err)
		}
		return &cached{}
	}
	if revoked || u.DeletedAt != nil || u.SessionVersion != c.Version || !c.validFor(u.Role, now) {
		return &cached{}
	}
	recordActive(r.Context(), u.ID, now)
	return &cached{u: u, claims: c, bearer: bearer, platonusConnectionRevision: platonusRevision}
}

// attach resolves the user once and caches it in the request context.
func attach(r *http.Request) *http.Request {
	if _, ok := r.Context().Value(ctxKey{}).(*cached); ok {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), ctxKey{}, lookup(r)))
}

var errSessionEnded = errors.New("auth: session ended")

// lockSessionUser serializes a credential change with unlink and logout, then checks
// the session that originally authorized the request.
func lockSessionUser(ctx context.Context, tx pgx.Tx) error {
	c, _ := ctx.Value(ctxKey{}).(*cached)
	if c == nil || c.u == nil {
		return errSessionEnded
	}
	var version int
	err := tx.QueryRow(ctx, `select session_version from users where id = $1 and deleted_at is null for no key update`, c.u.ID).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return errSessionEnded
	}
	if err != nil {
		return err
	}
	if version != c.claims.Version {
		return errSessionEnded
	}
	// A separate statement sees a revocation committed while the row lock was blocked.
	var revoked bool
	if err := tx.QueryRow(ctx, `select exists(select 1 from revoked_sessions where sid = $1 and user_id = $2)`, c.claims.sid(), c.u.ID).Scan(&revoked); err != nil {
		return err
	}
	if revoked {
		return errSessionEnded
	}
	return nil
}

// Touch resolves the signed-in user (nil when signed out) and slides the session: a
// student's or ambassador's token older than half its lifetime (and at least
// RefreshMinInterval old) is re-issued with a fresh expiry — as the cookie when it came in
// the cookie, and in the X-Session-Token response header when it came as a Bearer token.
// session_version is kept, so "log out everywhere" still ends the refreshed token. The
// returned request carries the cached user. Call it before writing the response.
func Touch(w http.ResponseWriter, r *http.Request) (*http.Request, *User) {
	r = attach(r)
	c, _ := r.Context().Value(ctxKey{}).(*cached)
	if c == nil || c.u == nil {
		return r, nil
	}
	now := time.Now()
	if c.claims.needsRefresh(c.u.Role, now) {
		next := c.claims
		next.Issued = now.Unix()
		next.Auth = c.claims.authAt().Unix()
		next.Exp = now.Add(SessionTTLFor(c.u.Role)).Unix()
		if tok, err := Sign(next); err == nil {
			if c.bearer {
				w.Header().Set(TokenHeader, tok)
				w.Header().Add("Access-Control-Expose-Headers", TokenHeader)
			} else {
				setCookie(w, r, tok, int(SessionTTLFor(c.u.Role).Seconds()))
			}
			w.Header().Add("Vary", "Cookie, Authorization")
			c.claims = next
		}
	}
	return r, c.u
}

func discardSessionRefresh(w http.ResponseWriter) {
	w.Header().Del("Set-Cookie")
	w.Header().Del(TokenHeader)
}

// Handler receives the signed-in user.
type Handler func(w http.ResponseWriter, r *http.Request, u *User)

// Need answers 401 unless someone is signed in.
func Need(h Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r, u := Touch(w, r)
		if u == nil {
			httpx.Error(w, r, http.StatusUnauthorized, "unauthorized", httpx.MsgAuth)
			return
		}
		// Device queues can outlive the cookie they were opened with, including across tabs.
		// The optional owner is a precondition only. Touch supplies the authenticated identity.
		if owner := r.Header.Get("X-Siva-Account"); owner != "" && owner != strconv.FormatInt(u.ID, 10) {
			httpx.Error(w, r, http.StatusPreconditionFailed, "account_changed", httpx.MsgForbid)
			return
		}
		h(w, r, u)
	}
}

// NeedScope answers 401 when signed out and 403 unless the user is an admin or holds the scoped admin
// right (admin_grants), re-read from the database with the session.
func NeedScope(h Handler, scope string) http.HandlerFunc {
	return Need(func(w http.ResponseWriter, r *http.Request, u *User) {
		if !u.Can(scope) {
			httpx.Error(w, r, http.StatusForbidden, "forbidden", httpx.MsgForbid)
			return
		}
		h(w, r, u)
	})
}

// NeedRole answers 401 when signed out and 403 unless the user's current role is one of roles.
func NeedRole(h Handler, roles ...string) http.HandlerFunc {
	return Need(func(w http.ResponseWriter, r *http.Request, u *User) {
		if !slices.Contains(roles, u.Role) {
			httpx.Error(w, r, http.StatusForbidden, "forbidden", httpx.MsgForbid)
			return
		}
		h(w, r, u)
	})
}

// Write guards a state-changing endpoint: the Origin (or Referer) host must be in
// ALLOWED_HOSTS (CSRF defence on top of SameSite=Lax), then RATE_WRITE_PER_MIN (default 30)
// applies per IP and, when signed in, per user.
func Write(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !OriginAllowed(r) {
			httpx.Error(w, r, http.StatusForbidden, "bad_origin", MsgOrigin)
			return
		}
		limit := config.Int("RATE_WRITE_PER_MIN", 30)
		if !allow(w, r, "w:ip:"+httpx.ClientIP(r), limit) {
			return
		}
		r = attach(r)
		u := Current(r)
		if u != nil && !allow(w, r, "w:u:"+strconv.FormatInt(u.ID, 10), limit) {
			return
		}
		if u != nil && u.Blocked && !blockExempt(r) {
			httpx.Error(w, r, http.StatusForbidden, "account_restricted", MsgBlocked)
			return
		}
		h(w, r)
	}
}

func allow(w http.ResponseWriter, r *http.Request, key string, limit int) bool {
	ok, retry := ratelimit.Allow(r.Context(), key, limit, time.Minute)
	if !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		httpx.Error(w, r, http.StatusTooManyRequests, "rate_limited", httpx.MsgSlow)
	}
	return ok
}

// OriginAllowed is true for safe methods and for requests whose Origin (or, failing that,
// Referer) hostname is listed in ALLOWED_HOSTS. Requests with neither header are refused.
func OriginAllowed(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	src := r.Header.Get("Origin")
	if src == "" || src == "null" {
		src = r.Header.Get("Referer")
	}
	u, err := url.Parse(src)
	if err != nil || u.Hostname() == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	hosts := config.List("ALLOWED_HOSTS", "studenthub.studywithraissov.com,studenthub-plus-kz.vercel.app,studenthub-platform.vercel.app,localhost,127.0.0.1")
	for _, h := range hosts {
		if strings.EqualFold(h, host) {
			return true
		}
	}
	return false
}

// Routes wires the login and logout endpoints (Telegram, email and Google) and the signed-in
// password/email/Google settings.
func Routes(mux httpx.Router) {
	mux.HandleFunc("POST /api/auth/telegram/webapp", Write(webappLogin))
	mux.HandleFunc("POST /api/auth/telegram/widget", Write(widgetLogin))
	mux.HandleFunc("POST /api/auth/logout", Write(logout))
	mux.HandleFunc("GET "+FilesPath, filesCheck)
	emailRoutes(mux)
	googleRoutes(mux)
	platonusRoutes(mux)
}

func webappLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		InitData string `json:"initData"`
		Ref      string `json:"ref"` // optional stored ?ref= (amb_<code> / share), see CleanRef
	}
	if err := httpx.Decode(r, &body, 16<<10); err != nil || body.InitData == "" {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	tg, err := VerifyWebApp(body.InitData, config.Str("BOT_TOKEN", ""), time.Now())
	if !verified(w, r, err) {
		return
	}
	login(w, r, tg, true, CleanRef(body.Ref))
}

func widgetLogin(w http.ResponseWriter, r *http.Request) {
	raw := map[string]any{}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		httpx.Error(w, r, http.StatusBadRequest, "bad_request", httpx.MsgBad)
		return
	}
	// "ref" is ours, not Telegram's: it must not take part in the hash check.
	ref, _ := raw["ref"].(string)
	delete(raw, "ref")
	tg, err := VerifyWidget(raw, config.Str("BOT_TOKEN", ""), time.Now())
	if !verified(w, r, err) {
		return
	}
	login(w, r, tg, false, CleanRef(ref))
}

var reAmbRef = regexp.MustCompile(`^amb_[a-z0-9_-]{1,30}$`)

// CleanRef accepts "share" or "amb_<code>" (case-insensitive) and returns it lower-cased; "" otherwise.
// Same rule as analytics.CleanRef.
func CleanRef(ref string) string {
	ref = strings.ToLower(strings.TrimSpace(ref))
	if ref == "share" || reAmbRef.MatchString(ref) {
		return ref
	}
	return ""
}

func verified(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, ErrNoToken):
		log.Print("auth: BOT_TOKEN is not set")
		httpx.Error(w, r, http.StatusServiceUnavailable, "auth_off", MsgOff)
	case errors.Is(err, ErrExpired):
		httpx.Error(w, r, http.StatusUnauthorized, "telegram_expired", MsgTGOld)
	default:
		httpx.Error(w, r, http.StatusUnauthorized, "telegram_invalid", MsgTGBad)
	}
	return false
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	for utf8.RuneCountInString(s) > n {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	return s
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// login links the Telegram identity to its users row (the bot may have created it already),
// applies the ADMIN_TELEGRAM_IDS bootstrap and sets the session cookie. ref (already cleaned)
// is recorded as users.referred_by only at sign-up: while the account has no consent yet and
// no referral recorded.
//
// When the request already carries the session of an account without Telegram (signed up
// by email), the Telegram identity is attached to that account instead of signing in to
// (or creating) another one. A Telegram id that belongs to a different row is refused with
// 409 telegram_taken: accounts are never merged.
func login(w http.ResponseWriter, r *http.Request, tg TGUser, webapp bool, ref string) {
	ctx := r.Context()
	if cur := Current(r); cur != nil && cur.TelegramID == nil {
		linkTelegram(w, r, cur, tg, webapp)
		return
	}
	name := clip(tg.FirstName+" "+tg.LastName, 80)
	lang := "kk"
	if strings.HasPrefix(strings.ToLower(tg.LanguageCode), "ru") {
		lang = "ru"
	}
	var u *User
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		u, err = ScanUser(tx.QueryRow(ctx, `insert into users (telegram_id, tg_username, name, lang, last_seen_at)
			values ($1, $2, $3, $4, now())
			on conflict (telegram_id) do update set
				tg_username = coalesce(excluded.tg_username, users.tg_username),
				name = coalesce(users.name, excluded.name),
				last_seen_at = now()
			returning `+UserColumns, tg.ID, nullable(clip(tg.Username, 64)), nullable(name), lang))
		if err != nil || u.DeletedAt != nil {
			return err
		}
		if ref != "" && u.ConsentAt == nil {
			if _, err := tx.Exec(ctx, `update users set referred_by = $2 where id = $1 and referred_by is null`, u.ID, ref); err != nil {
				return err
			}
		}
		return bootstrapAdmin(ctx, tx, u)
	})
	if err != nil {
		log.Printf("auth: login %d: %v", tg.ID, err)
		httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
		return
	}
	startSession(w, r, u, webapp)
}

var errTGTaken, errTGTakenBot = errors.New("auth: telegram id taken"), errors.New("auth: telegram id taken by bot-only user")

// linkTelegram attaches tg to the signed-in account cur, which has no Telegram yet.
func linkTelegram(w http.ResponseWriter, r *http.Request, cur *User, tg TGUser, webapp bool) {
	ctx := r.Context()
	var u *User
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		if err := lockSessionUser(ctx, tx); err != nil {
			return err
		}
		var otherID int64
		var otherConsent *time.Time
		var otherEmail *string
		err := tx.QueryRow(ctx, `select id, consent_at, email from users where telegram_id = $1`, tg.ID).
			Scan(&otherID, &otherConsent, &otherEmail)
		switch {
		case err == nil && otherConsent == nil && otherEmail == nil:
			return errTGTakenBot // a bot-only row: the student can remove it with /stop
		case err == nil:
			return errTGTaken
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		u, err = ScanUser(tx.QueryRow(ctx, `update users set telegram_id = $2,
				tg_username = coalesce($3, tg_username), name = coalesce(name, $4), last_seen_at = now()
			where id = $1 and telegram_id is null and deleted_at is null returning `+UserColumns,
			cur.ID, tg.ID, nullable(clip(tg.Username, 64)), nullable(clip(tg.FirstName+" "+tg.LastName, 80))))
		if errors.Is(err, pgx.ErrNoRows) {
			return errTGTaken // linked meanwhile by a parallel request
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `insert into audit_log (actor_id, action, target_id, reason, meta)
			values ($1, 'telegram_link', $1, null, '{}')`, u.ID); err != nil {
			return err
		}
		return bootstrapAdmin(ctx, tx, u)
	})
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, errTGTakenBot):
		httpx.Error(w, r, http.StatusConflict, "telegram_taken", MsgTGTakenBot)
		return
	case errors.Is(err, errTGTaken), errors.As(err, &pgErr) && pgErr.Code == "23505":
		httpx.Error(w, r, http.StatusConflict, "telegram_taken", MsgTGTaken)
		return
	case err != nil:
		fail(w, r, "link telegram", err)
		return
	}
	startSession(w, r, u, webapp)
}

// startSession answers a successful sign-in: 403 for a blocked account, otherwise the
// session cookie and {user, needsConsent} (+ token for the Mini App).
func startSession(w http.ResponseWriter, r *http.Request, u *User, webapp bool) {
	if u.DeletedAt != nil {
		httpx.Error(w, r, http.StatusForbidden, "account_blocked", MsgDeleted)
		return
	}
	tok, err := Sign(newClaims(u.ID, u.SessionVersion, u.Role, time.Now()))
	if err != nil {
		log.Printf("auth: %v", err)
		httpx.Error(w, r, http.StatusServiceUnavailable, "auth_off", MsgOff)
		return
	}
	setCookie(w, r, tok, int(SessionTTLFor(u.Role).Seconds()))
	resp := map[string]any{"user": u, "needsConsent": u.NeedsConsent()}
	if webapp {
		// Telegram Web opens Mini Apps in an iframe that may drop cookies; the Mini App keeps
		// this token in memory only and sends it as "Authorization: Bearer".
		resp["token"] = tok
	}
	httpx.JSON(w, http.StatusOK, resp)
}

// ErrSessionRole: the role may not sign in without its own credentials (see OpenSession).
var ErrSessionRole = errors.New("auth: role needs a stronger sign-in")

// OpenSession signs u in on this browser (the session cookie, nothing written to the body) for sign-in paths that
// belong to other packages and prove the person themselves (WhatsApp: a one-time code or link delivered to the bound
// number). Only students and ambassadors: a staff role (admin, university staff, employer) never opens a session
// this way, because a phone number alone is a weaker proof than the staff sign-ins.
func OpenSession(w http.ResponseWriter, r *http.Request, u *User) error {
	if u == nil || u.DeletedAt != nil {
		return errSessionEnded
	}
	if !Sliding(u.Role) {
		return ErrSessionRole
	}
	tok, err := Sign(newClaims(u.ID, u.SessionVersion, u.Role, time.Now()))
	if err != nil {
		return err
	}
	setCookie(w, r, tok, int(SessionTTLFor(u.Role).Seconds()))
	return nil
}

// bootstrapAdmin makes ADMIN_TELEGRAM_IDS (Telegram id) and ADMIN_EMAILS (verified email, case-insensitive)
// admins on login. The grant is audited when the role actually changes, so it is logged once.
func bootstrapAdmin(ctx context.Context, tx pgx.Tx, u *User) error {
	if u.Role == "admin" {
		return nil
	}
	source := ""
	switch {
	case u.TelegramID != nil && slices.Contains(config.List("ADMIN_TELEGRAM_IDS", ""), strconv.FormatInt(*u.TelegramID, 10)):
		source = "ADMIN_TELEGRAM_IDS bootstrap"
	case u.Email != nil && u.EmailVerified && adminEmail(*u.Email):
		source = "ADMIN_EMAILS bootstrap"
	default:
		return nil
	}
	if _, err := tx.Exec(ctx, `update users set role = 'admin' where id = $1`, u.ID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `insert into audit_log (actor_id, action, target_id, reason, meta)
		values (null, 'role_grant', $1, $3, jsonb_build_object('from', $2::text, 'to', 'admin'))`, u.ID, u.Role, source)
	u.Role = "admin"
	return err
}

// adminEmail: email is listed in ADMIN_EMAILS (comma list, compared trimmed and lower-cased).
func adminEmail(email string) bool {
	e := strings.ToLower(strings.TrimSpace(email))
	if e == "" {
		return false
	}
	for _, x := range config.List("ADMIN_EMAILS", "") {
		if strings.ToLower(strings.TrimSpace(x)) == e {
			return true
		}
	}
	return false
}

func logout(w http.ResponseWriter, r *http.Request) {
	var body struct {
		All bool `json:"all"`
	}
	_ = httpx.Decode(r, &body, 1<<10) // body is optional
	r = attach(r)
	if c, _ := r.Context().Value(ctxKey{}).(*cached); c != nil && c.u != nil {
		u := c.u
		ctx := r.Context()
		err := db.WithUser(ctx, u.ID, func(tx pgx.Tx) error {
			if err := lockSessionUser(ctx, tx); err != nil {
				if errors.Is(err, errSessionEnded) {
					return nil
				}
				return err
			}
			if body.All {
				// "Log out everywhere": every token carries the old session_version and stops working.
				_, err := tx.Exec(ctx, `update users set session_version = session_version + 1 where id = app_user_id()`)
				return err
			}
			// This device only: the session id is revoked on the server, so a copy of the token
			// (or a refreshed X-Session-Token of the same session) gets 401 from now on.
			if _, err := tx.Exec(ctx, `delete from revoked_sessions where user_id = app_user_id() and expires_at < now()`); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `insert into revoked_sessions (sid, user_id, expires_at)
				values ($1, app_user_id(), now() + make_interval(secs => $2)) on conflict (sid) do nothing`,
				c.claims.sid(), int64(StudentSessionTTL.Seconds()))
			return err
		})
		if err != nil {
			log.Printf("auth: logout %d (all=%v): %v", u.ID, body.All, err)
			httpx.Error(w, r, http.StatusInternalServerError, "internal", httpx.MsgInternal)
			return
		}
		// the library files (/files/*) stop at once here too, not after filesOKFor
		filesOK.reset()
	}
	ClearCookie(w, r)
	httpx.JSON(w, http.StatusOK, map[string]bool{"ok": true})
}
