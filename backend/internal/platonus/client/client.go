// Package client is a pure HTTP client for the Platonus student REST API
// (platonus.kazatu.kz). It has no storage and no HTTP handlers: callers pass
// credentials in and get typed structs (or typed errors) back.
package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	// ErrUnauthorized means the session is dead: the health check
	// (GET /rest/api/person/personID) itself was refused with 401/403.
	ErrUnauthorized = errors.New("platonus: session unauthorized")
	// ErrNotFound means the path does not exist (404, or Platonus' 403 with an
	// nginx "404" HTML body for unknown paths).
	ErrNotFound = errors.New("platonus: not found")
	// ErrForbidden means the session is alive but this resource is refused.
	ErrForbidden = errors.New("platonus: forbidden for this account")
	// ErrUnexpected means a non-JSON body, an unexpected status or a schema mismatch.
	ErrUnexpected = errors.New("platonus: unexpected response")
	// ErrUnavailable means a network failure or a 5xx/429 answer.
	ErrUnavailable = errors.New("platonus: unavailable")
)

const (
	maxBody        = 2 << 20 // 2 MB
	requestTimeout = 15 * time.Second
	// healthPath: the session check. /rest/api/person/personID answers 200 WITHOUT any session (verified live
	// 2026-11-24: no sid/token, sid only, a bad token: all 200), so it proves nothing; the student card needs the
	// token and answers 401 when it is missing or expired.
	healthPath = "/rest/integralGpa/selfStudentCard/ru"
	personPath = "/rest/api/person/personID"
)

// Creds are the values obtained at Platonus login.
type Creds struct {
	SID, Token string
	Cookies    []*http.Cookie
}

// Client talks to one Platonus host on behalf of one student session.
type Client struct {
	BaseURL string
	HTTP    *http.Client
	Lang    string // ru | kz | en (kk is accepted and mapped to kz)

	creds Creds
}

// New validates baseURL (must be https) and builds a client with a 15s timeout
// that never follows redirects.
func New(baseURL string, creds Creds) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("platonus: base URL must be https: %q", baseURL)
	}
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		HTTP: &http.Client{
			Timeout: requestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		Lang:  "ru",
		creds: creds,
	}, nil
}

func (c *Client) lang() string {
	switch strings.ToLower(c.Lang) {
	case "kz", "kk":
		return "kz"
	case "en":
		return "en"
	default:
		return "ru"
	}
}

type response struct {
	status int
	body   []byte
}

// raw performs one request and returns status+body without interpreting them.
// Tokens are never included in returned errors.
func (c *Client) raw(ctx context.Context, method, path string, body any) (*response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("%w: encode body: %v", ErrUnexpected, err)
		}
		rd = strings.NewReader(string(b))
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rd)
	if err != nil {
		return nil, fmt.Errorf("%w: build request: %v", ErrUnexpected, err)
	}
	req.Header.Set("sid", c.creds.SID)
	req.Header.Set("token", c.creds.Token)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", c.lang())
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, ck := range c.creds.Cookies {
		req.AddCookie(ck)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// url.Error carries only method+URL+cause, never request headers.
		return nil, fmt.Errorf("%w: %s %s: %v", ErrUnavailable, method, path, errors.Unwrap(err))
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read body: %v", ErrUnavailable, err)
	}
	if len(b) > maxBody {
		return nil, fmt.Errorf("%w: body over %d bytes", ErrUnexpected, maxBody)
	}
	return &response{status: resp.StatusCode, body: b}, nil
}

// looksLikeNginx404 recognises Platonus' answer for unknown paths.
func looksLikeNginx404(b []byte) bool {
	s := strings.ToLower(string(b))
	return strings.Contains(s, "<html") && (strings.Contains(s, "404") || strings.Contains(s, "nginx"))
}

// getJSON sends the request and decodes the JSON body into out.
func (c *Client) getJSON(ctx context.Context, method, path string, body, out any) error {
	r, err := c.raw(ctx, method, path, body)
	if err != nil {
		return err
	}
	switch {
	case r.status >= 200 && r.status < 300:
		if err := json.Unmarshal(r.body, out); err != nil {
			return fmt.Errorf("%w: %s: %v", ErrUnexpected, path, err)
		}
		return nil
	case r.status == http.StatusNotFound:
		return fmt.Errorf("%w: %s", ErrNotFound, path)
	case r.status == http.StatusUnauthorized || r.status == http.StatusForbidden:
		if r.status == http.StatusForbidden && looksLikeNginx404(r.body) {
			return fmt.Errorf("%w: %s", ErrNotFound, path)
		}
		if path == healthPath {
			return fmt.Errorf("%w: HTTP %d", ErrUnauthorized, r.status)
		}
		// 401/403 on a data call: only the health check decides whether the
		// session is dead.
		if herr := c.Check(ctx); herr != nil {
			return herr
		}
		return fmt.Errorf("%w: %s", ErrForbidden, path)
	case r.status >= 500 || r.status == http.StatusTooManyRequests:
		return fmt.Errorf("%w: %s: HTTP %d", ErrUnavailable, path, r.status)
	default: // includes 3xx (redirects are not followed) and other 4xx
		return fmt.Errorf("%w: %s: HTTP %d", ErrUnexpected, path, r.status)
	}
}

// Check is the session health check: GET /rest/integralGpa/selfStudentCard/ru (token required).
// It returns ErrUnauthorized only when that call itself answers 401/403.
func (c *Client) Check(ctx context.Context) error {
	var v json.RawMessage
	return c.getJSON(ctx, http.MethodGet, healthPath, nil, &v)
}

// PersonID returns the Platonus person (student) ID of the session owner. The path answers without a session too
// (then personID may be another value or 0), so it is NOT a session check: use Check.
func (c *Client) PersonID(ctx context.Context) (int64, error) {
	var v struct {
		PersonID int64 `json:"personID"`
	}
	if err := c.getJSON(ctx, http.MethodGet, personPath, nil, &v); err != nil {
		return 0, err
	}
	if v.PersonID == 0 {
		return 0, fmt.Errorf("%w: personID missing", ErrUnexpected)
	}
	return v.PersonID, nil
}
