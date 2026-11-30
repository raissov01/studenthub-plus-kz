// Package live makes a connected student's Platonus data live in SIVA (docs/PLATONUS.md «Деректер»): it builds the
// pure Platonus clients (platonus/client, platonus/ssc, platonus/legacy) on top of the stored session
// (auth.OpenPlatonusConn), keeps the last answer of each screen in platonus_snapshots, syncs on a polite cadence
// (daily: transcript, card, exams, gradebook, applications; once a semester: IUP and the academic calendar), tells
// the student about new marks, fills a few profile fields, and serves the student's own endpoints and the
// «справка по месту требования» flow.
//
// Rules that hold everywhere in this package:
//   - never more than one sync of a student at a time (platonus_sync.running_since claim), never parallel students
//     in the cron, a pause between Platonus calls;
//   - a rejected session (auth.ErrSessionExpired, legacy login page confirmed by the REST health check,
//     client.ErrUnauthorized) stops the student's sync, marks the link expired and the API answers 409
//     platonus_expired;
//   - Platonus messages, tokens and response bodies are never logged or returned; only short codes.
//   - the class timetable is not fetched (KATU does not keep it in Platonus); client.Schedule stays unused.
package live

import (
	"context"
	"errors"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/legacy"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/client"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/ssc"
)

// Session is an authenticated Platonus session of one student: Do adds the session (headers, cookies) and only
// talks to the session's own host; Base is that host's https origin.
type Session interface {
	Do(*http.Request) (*http.Response, error)
	Base() string
}

// Open loads the student's stored session. auth.ErrPlatonusNotConnected, auth.ErrSessionExpired and
// auth.ErrPlatonusNotConfigured pass through. Tests replace it with a session pointing at a mini-Platonus.
var Open = func(ctx context.Context, userID int64) (Session, error) {
	c, err := auth.OpenPlatonusConn(ctx, userID)
	if err != nil {
		return nil, err
	}
	return connSession{c}, nil
}

var openSyncSession = func(ctx context.Context, link syncLink) (Session, error) {
	c, err := auth.OpenPlatonusConnForGeneration(ctx, link.userID, link.generation)
	if err != nil {
		return nil, err
	}
	return connSession{c}, nil
}

var openCertificateSession = func(ctx context.Context, userID int64) (Session, error) {
	c, err := auth.OpenPinnedPlatonusConn(ctx, userID)
	if err != nil {
		return nil, err
	}
	return pinnedCertificateSession{c}, nil
}

var openCertificateReadSession = func(ctx context.Context, userID int64) (Session, error) {
	c, err := auth.OpenPinnedPlatonusReadConn(ctx, userID)
	if err != nil {
		return nil, err
	}
	return pinnedCertificateSession{c}, nil
}

type pinnedCertificateSession struct{ *auth.PinnedPlatonusConn }

func (s pinnedCertificateSession) Base() string { return strings.TrimRight(s.URL(""), "/") }

type connSession struct{ c *auth.PlatonusConn }

func (s connSession) Do(r *http.Request) (*http.Response, error) { return s.c.Do(r) }
func (s connSession) Base() string                               { return strings.TrimRight(s.c.URL(""), "/") }

// tracked wraps a Session and remembers whether Platonus rejected it. The REST client turns transport errors into
// its own ErrUnavailable (the cause is formatted, not wrapped), so the flag is the reliable signal.
type tracked struct {
	s       Session
	expired atomic.Bool
	calls   atomic.Int32
}

func (t *tracked) Do(r *http.Request) (*http.Response, error) {
	t.calls.Add(1)
	resp, err := t.s.Do(r)
	if errors.Is(err, auth.ErrSessionExpired) {
		t.expired.Store(true)
	}
	return resp, err
}

func (t *tracked) Base() string { return t.s.Base() }

// refresher is implemented by auth.PlatonusConn (tests' mini sessions may not).
type refresher interface{ Refresh(context.Context) error }

// legacyRetry runs a JSP fetch; when the page comes back as a login page or unrecognised (the Tomcat cookie
// expired while the REST token is still valid) it signs in again once and repeats the fetch once.
func legacyRetry(ctx context.Context, t *tracked, fetch func() error) error {
	err := fetch()
	if !errors.Is(err, legacy.ErrSessionExpired) && !errors.Is(err, legacy.ErrUnrecognizedPage) {
		return err
	}
	r, ok := t.s.(refresher)
	if !ok {
		return err
	}
	if rerr := r.Refresh(ctx); rerr != nil {
		return err
	}
	return fetch()
}

// RoundTrip lets the REST client's http.Client use the session.
func (t *tracked) RoundTrip(r *http.Request) (*http.Response, error) { return t.Do(r) }

// ErrExpired: Platonus rejected the session; the link is marked expired.
var ErrExpired = errors.New("platonus: session expired")

// isExpired classifies an error of any of the three clients (with the tracker's flag).
func (t *tracked) isExpired(err error) bool {
	if t.expired.Load() {
		return true
	}
	return errors.Is(err, auth.ErrSessionExpired) || errors.Is(err, client.ErrUnauthorized) || errors.Is(err, ErrExpired)
}

// health runs the cheap authenticated REST call; nil while the session works, ErrExpired when it is rejected.
func (t *tracked) health(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.Base()+auth.PlatonusHealthPath, nil)
	if err != nil {
		return err
	}
	resp, err := t.Do(req)
	if err != nil {
		if t.isExpired(err) {
			return ErrExpired
		}
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		t.expired.Store(true)
		return ErrExpired
	}
	if resp.StatusCode/100 != 2 {
		return errors.New("platonus: health check failed")
	}
	return nil
}

// restClient is the REST client over the session (no credentials of its own: the session adds them).
func (t *tracked) restClient(lang string) (*client.Client, error) {
	c, err := client.New(t.Base(), client.Creds{})
	if err != nil {
		return nil, err
	}
	c.HTTP = &http.Client{
		Transport:     t,
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	c.Lang = lang
	return c, nil
}

// sscClient is the student service centre client over the session.
func (t *tracked) sscClient(lang string, opts ...ssc.Option) *ssc.Client {
	return ssc.New(t, t.Base(), append([]ssc.Option{ssc.WithLang(lang)}, opts...)...)
}

// markExpired sets the link to expired (auth does it as well when its own health check fails; this covers the
// legacy login page and test sessions). Idempotent.
func markExpired(ctx context.Context, userID int64) {
	ctx = context.WithoutCancel(ctx)
	_ = db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update platonus_links set status = 'expired', last_checked_at = now(), expired_reason = coalesce(expired_reason, 'session')
			where user_id = $1 and status <> 'expired'`, userID)
		return err
	})
}

// open returns the tracked session or a classified error (ErrExpired, auth.ErrPlatonusNotConnected, ...).
func open(ctx context.Context, userID int64) (*tracked, error) {
	return track(Open(ctx, userID))
}

func openCertificate(ctx context.Context, userID int64) (*tracked, error) {
	return track(openCertificateSession(ctx, userID))
}

func openCertificateReader(ctx context.Context, userID int64) (*tracked, error) {
	return track(openCertificateReadSession(ctx, userID))
}

func track(s Session, err error) (*tracked, error) {
	if errors.Is(err, auth.ErrSessionExpired) {
		return nil, ErrExpired
	}
	if err != nil {
		return nil, err
	}
	return &tracked{s: s}, nil
}
