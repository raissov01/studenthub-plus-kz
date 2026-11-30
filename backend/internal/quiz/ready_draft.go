package quiz

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

// A WhatsApp file's review is temporary and private. Unknown answers are never filled to make a quiz save.
type cachedReady struct {
	user int64
	data []byte
	at   time.Time
}

var readyDrafts = struct {
	sync.Mutex
	items map[string]cachedReady
}{items: map[string]cachedReady{}}

func storeReadyDraft(uid int64, name string, result readyResult) (string, error) {
	data, err := json.Marshal(struct {
		readyResult
		Name string `json:"name"`
	}{result, clip(clean(name, false), 200)})
	if err != nil || len(data) > 8<<20 {
		return "", errors.New("ready preview too large")
	}
	var bytes [16]byte
	if _, err = rand.Read(bytes[:]); err != nil {
		return "", err
	}
	token := hex.EncodeToString(bytes[:])
	readyDrafts.Lock()
	defer readyDrafts.Unlock()
	now := time.Now()
	total, own := 0, 0
	for k, v := range readyDrafts.items {
		if now.Sub(v.at) > 15*time.Minute {
			delete(readyDrafts.items, k)
		} else {
			total += len(v.data)
			if v.user == uid {
				own++
			}
		}
	}
	for len(readyDrafts.items) >= 32 || total+len(data) > 64<<20 || own >= 2 {
		oldest := ""
		var at time.Time
		for k, v := range readyDrafts.items {
			if own >= 2 && v.user != uid {
				continue
			}
			if oldest == "" || v.at.Before(at) {
				oldest = k
				at = v.at
			}
		}
		if oldest == "" {
			break
		}
		v := readyDrafts.items[oldest]
		total -= len(v.data)
		if v.user == uid {
			own--
		}
		delete(readyDrafts.items, oldest)
	}
	readyDrafts.items[token] = cachedReady{uid, data, now}
	return token, nil
}
func getReadyDraft(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if !needConsent(w, r, u) {
		return
	}
	readyDrafts.Lock()
	value, ok := readyDrafts.items[r.PathValue("code")]
	expired := ok && time.Since(value.at) > 15*time.Minute
	if expired {
		delete(readyDrafts.items, r.PathValue("code"))
	}
	readyDrafts.Unlock()
	if !ok || expired || value.user != u.ID {
		httpx.Error(w, r, 404, "ready_expired", httpx.Msg{KK: "Алдын ала қарау аяқталған не бұл аккаунтқа тиесілі емес. Файлды қайта жүктеңіз.", RU: "Предпросмотр истёк или принадлежит другому аккаунту. Загрузите файл снова."})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(value.data)
}
