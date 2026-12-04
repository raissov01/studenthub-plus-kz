package auth

import (
	"crypto/sha256"
	"net/http"
	"sync"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// FilesPath is the check the edge Caddy asks before serving the licensed library under /files/* (forward_auth,
// docs/READER.md «Файлдарға кіру»): the books of «Файлдар кітапханасы» are for signed-in accounts only.
const FilesPath = "/api/auth/files"

// MsgFilesBlocked answers an account restricted by an admin (user_blocks).
var MsgFilesBlocked = httpx.Msg{
	KK: "Аккаунтыңыз әкімші шешімімен шектелген: кітапхана файлдары уақытша жабық. Сұрақ болса, қолдауға жазыңыз.",
	RU: "Ваш аккаунт ограничен администратором: файлы библиотеки временно недоступны. По вопросам напишите в поддержку.",
}

// filesCheck answers 204 when the request carries a valid session (the sh_session cookie, or the Mini App's
// "Authorization: Bearer"), 401 when it does not and 403 for a restricted account. Caddy copies the original
// request's headers (Cookie, Authorization) into this call; on 204 it serves the file itself (Range included), on any
// other status it returns this answer to the browser. The session is only read (the same single lookup every
// signed-in request makes, no write besides the once-a-day activity mark): no sliding refresh, because Caddy does not
// pass a 2xx answer's headers back to the browser. A pdf.js range read asks once per 256 KB chunk, so a token that
// passed is remembered for filesOKFor (filesOK): a sign-out, block or deletion reaches /files within that time.
func filesCheck(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	tok, _ := tokenFrom(r)
	// captured before the lookup: a logout that resets filesOK while this check runs makes the add below a no-op,
	// so a token revoked mid-check is not remembered as passed (filesOK.add)
	gen := filesOK.generation()
	if tok != "" && filesOK.has(tok, time.Now()) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	u := Current(r)
	if u == nil {
		httpx.Error(w, r, http.StatusUnauthorized, "unauthorized", httpx.MsgAuth)
		return
	}
	if u.Blocked {
		httpx.Error(w, r, http.StatusForbidden, "account_restricted", MsgFilesBlocked)
		return
	}
	filesOK.add(tok, gen, time.Now())
	w.WriteHeader(http.StatusNoContent)
}

// filesOKFor is how long a session that passed filesCheck is trusted without another database lookup.
const filesOKFor = 30 * time.Second

// filesOKMax bounds the memory of filesOK: when full it starts over (the next checks look the sessions up again).
const filesOKMax = 4096

// filesOK remembers which session tokens (by SHA-256, never the token itself) passed filesCheck, and until when.
var filesOK = &okCache{m: map[[32]byte]time.Time{}}

// okCache: gen counts the resets (logout). A check reads the generation before it looks the session up and add writes
// only if no reset happened since, so a check racing a logout cannot put the just-revoked token back.
type okCache struct {
	mu  sync.Mutex
	m   map[[32]byte]time.Time
	gen uint64
}

func (c *okCache) generation() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.gen
}

func (c *okCache) has(tok string, now time.Time) bool {
	k := sha256.Sum256([]byte(tok))
	c.mu.Lock()
	defer c.mu.Unlock()
	until, ok := c.m[k]
	if ok && now.After(until) {
		delete(c.m, k)
		return false
	}
	return ok
}

func (c *okCache) add(tok string, gen uint64, now time.Time) {
	k := sha256.Sum256([]byte(tok))
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen != c.gen {
		return // a reset (logout) happened after this check began: do not remember a pass that may be revoked
	}
	if len(c.m) >= filesOKMax {
		clear(c.m)
	}
	c.m[k] = now.Add(filesOKFor)
}

func (c *okCache) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.m)
	c.gen++
}
