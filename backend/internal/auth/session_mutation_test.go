package auth

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

// finishAfterUserLock commits a pending account write after the request has authenticated
// and its credential transaction is waiting on the user row.
func finishAfterUserLock(t *testing.T, write func(context.Context, pgx.Tx) error, send func() *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pool, err := db.Pool(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var request sync.WaitGroup
	defer func() {
		_ = tx.Rollback(context.Background())
		request.Wait()
	}()
	if err := write(ctx, tx); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	request.Add(1)
	go func() {
		defer request.Done()
		done <- send()
	}()
	for {
		var waiting bool
		if err := pool.QueryRow(ctx, `select exists(select from pg_stat_activity where datname = current_database()
			and query like 'select session_version from users %' and $1 = any(pg_blocking_pids(pid)))`, tx.Conn().PgConn().PID()).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case w := <-done:
			t.Fatalf("request completed before the user row unlocked: %d %s", w.Code, w.Body)
		case <-ctx.Done():
			t.Fatal("request did not reach the user row lock")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case w := <-done:
		return w
	case <-ctx.Done():
		t.Fatal("request did not finish")
		return nil
	}
}

func TestCredentialChangesRecheckSessionAfterWaitingForUnlink(t *testing.T) {
	testdb.Need(t)
	g := newGoogle(t)
	in := fakeResend(t)
	newPlatonus(t).use(t)
	for _, tc := range []struct {
		name, path  string
		requestBody func(*testing.T, *http.Cookie) map[string]string
	}{
		{"telegram", "/api/auth/telegram/webapp", func(t *testing.T, _ *http.Cookie) map[string]string {
			return map[string]string{"initData": SignWebApp(webappFields(7_000_000+subSeq.Add(1), time.Now()), testBot)}
		}},
		{"platonus", "/api/me/platonus", func(t *testing.T, _ *http.Cookie) map[string]string {
			return map[string]string{"university": "testuni", "login": fmt.Sprintf("linkrace%d", tgSeq.Add(1)), "password": testPlatonusPass}
		}},
		{"email confirmation", "/api/me/email/confirm", func(t *testing.T, session *http.Cookie) map[string]string {
			nextEmail := strings.ToLower(newEmail())
			if w := post(t, "/api/me/email", map[string]string{"email": nextEmail, "currentPassword": goodPw}, withCookie(session)); w.Code != http.StatusOK {
				t.Fatalf("request email change: %d %s", w.Code, w.Body)
			}
			return map[string]string{"code": in.code(t, nextEmail)}
		}},
		{"password", "/api/me/password", func(t *testing.T, _ *http.Cookie) map[string]string {
			return map[string]string{"currentPassword": goodPw, "newPassword": "another-password-2026"}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			email := strings.ToLower(newEmail())
			_, id := signUp(t, in, email, goodPw)
			session, loc := g.login(t, "/", newSub(), email)
			if loc != "/?google=ok" || whoami(session) != fmt.Sprint(id) {
				t.Fatalf("Google sign-in: %s", loc)
			}
			payload := tc.requestBody(t, session)
			// Give Need a session that would slide if the credential write could commit.
			now := time.Now()
			claims, err := Parse(session.Value, now)
			if err != nil {
				t.Fatal(err)
			}
			claims.Issued = now.Add(-StudentSessionTTL/2 - time.Hour).Unix()
			claims.Auth = claims.Issued
			session.Value, err = Sign(claims)
			if err != nil {
				t.Fatal(err)
			}
			w := finishAfterUserLock(t, func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `update users set google_sub = null, google_unlinked = true,
					session_version = session_version + 1 where id = $1`, id)
				return err
			}, func() *httptest.ResponseRecorder { return post(t, tc.path, payload, withCookie(session)) })
			if w.Code != http.StatusUnauthorized || errCode(w) != "unauthorized" || cookieNamed(w, CookieName) != nil || body(w)["token"] != nil {
				t.Fatalf("credential change after unlink: %d %s", w.Code, w.Body)
			}
			if count(t, `select count(*) from users where id = $1 and google_unlinked and telegram_id is null
				and platonus_subject is null and email = $2`, id, email) != 1 {
				t.Fatal("the request changed a sign-in method")
			}
			if tc.path == "/api/me/email/confirm" && count(t, `select count(*) from auth_codes where user_id = $1 and purpose = 'change_email'`, id) != 1 {
				t.Fatal("the expired session consumed the confirmation code")
			}
			w = post(t, "/api/auth/email/login", map[string]string{"email": email, "password": goodPw}, nil)
			if w.Code != http.StatusOK || whoami(sessionCookie(t, w)) != fmt.Sprint(id) {
				t.Fatalf("sign in with the remaining method: %d %s", w.Code, w.Body)
			}
		})
	}
}
