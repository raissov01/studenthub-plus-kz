package live

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/platonus/legacy"
)

type refreshSession struct {
	refreshed int
	fail      error
}

func (s *refreshSession) Do(*http.Request) (*http.Response, error) { return nil, errors.New("unused") }
func (s *refreshSession) Base() string                             { return "https://example.invalid" }
func (s *refreshSession) Refresh(context.Context) error            { s.refreshed++; return s.fail }

func TestLegacyRetryRefreshesOnceOnUnrecognisedPage(t *testing.T) {
	s := &refreshSession{}
	tr := &tracked{s: s}
	calls := 0
	err := legacyRetry(context.Background(), tr, func() error {
		calls++
		if calls == 1 {
			return legacy.ErrUnrecognizedPage
		}
		return nil
	})
	if err != nil || calls != 2 || s.refreshed != 1 {
		t.Fatalf("err=%v calls=%d refreshed=%d", err, calls, s.refreshed)
	}
	// refresh fails: the original error, no second fetch
	s2 := &refreshSession{fail: errors.New("limit")}
	calls = 0
	err = legacyRetry(context.Background(), &tracked{s: s2}, func() error { calls++; return legacy.ErrSessionExpired })
	if !errors.Is(err, legacy.ErrSessionExpired) || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
	// other errors pass through untouched
	calls = 0
	boom := errors.New("boom")
	if err := legacyRetry(context.Background(), &tracked{s: &refreshSession{}}, func() error { calls++; return boom }); err != boom || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}
