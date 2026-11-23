package legacy

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Doer is an already authenticated HTTP client: it adds the login cookies (JSESSIONID,
// plt_auth_cookie) and, where useful, the sid/token headers.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// HTTPError is a non-200 answer from a JSP page.
type HTTPError struct {
	Path   string
	Status int
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("platonus legacy: GET %s: HTTP %d", e.Path, e.Status)
}

// FetchOption tunes a fetch.
type FetchOption func(*fetchOpts)

type fetchOpts struct {
	studentID string
	course    int
	term      int
	hasIUP    bool
}

// WithStudentID adds the studentID query parameter (the pages carry it as a hidden form field; whether
// the server requires it when the session already identifies the student is UNVERIFIED).
func WithStudentID(id string) FetchOption { return func(o *fetchOpts) { o.studentID = id } }

// WithIUPFilter selects course (0 = all) and term (0 = all, 1, 2, -1, -2) for FetchIUP.
func WithIUPFilter(course, term int) FetchOption {
	return func(o *fetchOpts) { o.course, o.term, o.hasIUP = course, term, true }
}

const maxPage = 8 << 20

func get(ctx context.Context, d Doer, base, path string, q url.Values) (string, error) {
	u := strings.TrimRight(base, "/") + "/" + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	resp, err := d.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return "", ErrSessionExpired
	}
	if resp.StatusCode != http.StatusOK {
		return "", &HTTPError{Path: path, Status: resp.StatusCode}
	}
	// a redirect to a login URL that the client followed
	if resp.Request != nil && resp.Request.URL != nil && strings.Contains(strings.ToLower(resp.Request.URL.Path), "login") {
		return "", ErrSessionExpired
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPage))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func apply(opts []FetchOption) fetchOpts {
	var o fetchOpts
	for _, f := range opts {
		f(&o)
	}
	return o
}

// FetchGradebook loads /current_progress_gradebook_student. year is the start year of the academic
// year (2026 = 2026-2027) and term 1, 2, -1 or -2; year == 0 requests the page's default selection.
func FetchGradebook(ctx context.Context, d Doer, base string, year, term int, opts ...FetchOption) (*Gradebook, error) {
	o := apply(opts)
	q := url.Values{}
	if o.studentID != "" {
		q.Set("studentID", o.studentID)
	}
	if year != 0 {
		q.Set("year", strconv.Itoa(year))
		q.Set("term", strconv.Itoa(term))
	}
	body, err := get(ctx, d, base, "current_progress_gradebook_student", q)
	if err != nil {
		return nil, err
	}
	return ParseGradebook(body)
}

// FetchIUP loads /indcur (all courses and periods unless WithIUPFilter is given).
func FetchIUP(ctx context.Context, d Doer, base string, opts ...FetchOption) (*IUP, error) {
	o := apply(opts)
	q := url.Values{}
	if o.studentID != "" {
		q.Set("studentID", o.studentID)
	}
	if o.hasIUP {
		q.Set("courseNumber", strconv.Itoa(o.course))
		q.Set("studyYear", "0")
		q.Set("termNumber", strconv.Itoa(o.term))
	}
	body, err := get(ctx, d, base, "indcur", q)
	if err != nil {
		return nil, err
	}
	return ParseIUP(body)
}

// FetchCalendar loads /calendarview.
func FetchCalendar(ctx context.Context, d Doer, base string) (*Calendar, error) {
	body, err := get(ctx, d, base, "calendarview", nil)
	if err != nil {
		return nil, err
	}
	return ParseCalendar(body)
}
