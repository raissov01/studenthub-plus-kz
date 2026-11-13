package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

// hookCalls records OnGoogleIdentity calls for the hd tests (internal/verify decides what they mean).
func hookCalls(t *testing.T) func() []GoogleIdentity {
	t.Helper()
	var mu sync.Mutex
	var got []GoogleIdentity
	old := OnGoogleIdentity
	OnGoogleIdentity = func(ctx context.Context, tx pgx.Tx, userID int64, g GoogleIdentity) error {
		mu.Lock()
		defer mu.Unlock()
		if userID == 0 {
			t.Error("hook without a user")
		}
		got = append(got, g)
		return nil
	}
	t.Cleanup(func() { OnGoogleIdentity = old })
	return func() []GoogleIdentity { mu.Lock(); defer mu.Unlock(); return append([]GoogleIdentity(nil), got...) }
}

// The hd claim reaches the verification hook only from a fully verified ID token.
func TestGoogleHDOnlyFromVerifiedToken(t *testing.T) {
	testdb.Need(t)
	g := newGoogle(t)
	calls := hookCalls(t)

	// genuine Workspace token: hook gets hd, sub and the verified email
	rd := g.start(t, "next=/profile", nil)
	sub := newSub()
	c := g.claims(rd.nonce, sub, "25B78922@Kazatu.edu.kz")
	c["hd"] = "Kazatu.EDU.kz"
	if w, loc := g.finish(t, rd, g.idToken(c), nil); cookieNamed(w, CookieName) == nil || !strings.HasSuffix(loc, "google=ok") {
		t.Fatalf("sign-in: %s", loc)
	}
	got := calls()
	if len(got) != 1 || got[0].HD != "kazatu.edu.kz" || got[0].Sub != sub || got[0].Email != "25b78922@kazatu.edu.kz" || !got[0].EmailVerified {
		t.Fatalf("hook: %+v", got)
	}

	// hd spoofed into a token signed by someone else's key: rejected before any hook
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	rd = g.start(t, "", nil)
	c = g.claims(rd.nonce, newSub(), "x@gmail.com")
	c["hd"] = "kazatu.edu.kz"
	if w, loc := g.finish(t, rd, g.sign(map[string]any{"alg": "RS256", "kid": g.kid}, c, other), nil); cookieNamed(w, CookieName) != nil || !strings.Contains(loc, "google=invalid") {
		t.Fatalf("forged token: %s", loc)
	}
	// hd with email_verified = false: rejected before any hook
	rd = g.start(t, "", nil)
	c = g.claims(rd.nonce, newSub(), "y@kazatu.edu.kz")
	c["hd"], c["email_verified"] = "kazatu.edu.kz", false
	if _, loc := g.finish(t, rd, g.idToken(c), nil); !strings.Contains(loc, "google=email_unverified") {
		t.Fatalf("unverified: %s", loc)
	}
	// the client cannot add hd anywhere else: a query parameter on the callback is ignored
	rd = g.start(t, "", nil)
	code := "4/code-hd-param"
	g.mu.Lock()
	g.codes[code] = fakeCode{challenge: rd.challenge, idToken: g.idToken(g.claims(rd.nonce, newSub(), "z@gmail.com"))}
	g.mu.Unlock()
	get("/api/auth/google/callback?hd=kazatu.edu.kz&state="+url.QueryEscape(rd.state)+"&code="+url.QueryEscape(code), rd.flow)
	got = calls()
	if len(got) != 2 || got[1].HD != "" || got[1].Email != "z@gmail.com" {
		t.Fatalf("after forged/unverified/param: %+v", got)
	}
}

// Linking Google from settings runs the hook for the signed-in account too.
func TestGoogleLinkRunsHook(t *testing.T) {
	testdb.Need(t)
	g := newGoogle(t)
	calls := hookCalls(t)
	w, _ := loginWebApp(t, 7_100_000+subSeq.Add(1))
	cookie := sessionCookie(t, w)
	rd := g.start(t, "link=1&next=/profile", cookie)
	c := g.claims(rd.nonce, newSub(), "linked@kazatu.edu.kz")
	c["hd"] = "kazatu.edu.kz"
	if _, loc := g.finish(t, rd, g.idToken(c), cookie); !strings.Contains(loc, "google=linked") {
		t.Fatalf("link: %s", loc)
	}
	got := calls()
	if len(got) != 1 || got[0].HD != "kazatu.edu.kz" || got[0].Email != "linked@kazatu.edu.kz" {
		t.Fatalf("hook on link: %+v", got)
	}
}
