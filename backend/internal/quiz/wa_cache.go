package quiz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/quizjob"
)

type cachedWAQuiz struct {
	result WAResult
	at     time.Time
	uid    int64
}

var waQuizCache = struct {
	sync.Mutex
	items map[string]cachedWAQuiz
}{items: map[string]cachedWAQuiz{}}

func WAQuiz(ctx context.Context, u *auth.User, in WARequest) WAResult {
	if _, durable := quizjob.From(ctx); durable {
		return waQuiz(ctx, u, in)
	}
	if !WAReady() {
		return waQuiz(ctx, u, in)
	}
	uid := int64(0)
	if u != nil {
		uid = u.ID
		if u.NeedsConsent() {
			return waQuiz(ctx, u, in)
		}
	}
	material, _ := json.Marshal(struct {
		Owner                string
		UID                  int64
		Topic, Source, Lang  string
		Count                int
		Parts, PerPart       int
		Notes                bool
		ReadyOnly            bool
		AskCount             bool
		Playable             bool
		FirstAnswerConfirmed bool
		LanguageExplicit     bool
		Data                 []byte
	}{in.OwnerKey, uid, strings.ToLower(strings.Join(strings.Fields(in.Topic), " ")), in.Source, in.Lang, in.Count, in.Parts, in.PerPart, in.Notes, in.ReadyOnly, in.AskCount, in.Playable, in.FirstAnswerConfirmed, in.LanguageExplicit, in.Data})
	sum := sha256.Sum256(material)
	key := hex.EncodeToString(sum[:])
	waQuizCache.Lock()
	entry, ok := waQuizCache.items[key]
	waQuizCache.Unlock()
	if ok && !in.Force && time.Since(entry.at) < time.Hour {
		valid := false
		switch {
		case strings.HasPrefix(entry.result.URL, "/quiz/guest/"):
			_, valid = getGuest(strings.TrimPrefix(entry.result.URL, "/quiz/guest/"))
		case strings.HasPrefix(entry.result.URL, "/quiz/new?import="):
			readyDrafts.Lock()
			v, exists := readyDrafts.items[strings.TrimPrefix(entry.result.URL, "/quiz/new?import=")]
			valid = exists && v.user == uid && time.Since(v.at) < 15*time.Minute
			readyDrafts.Unlock()
		default:
			var id int64
			_, _ = fmt.Sscanf(entry.result.URL, "/quiz/%d/edit", &id)
			if id > 0 && uid > 0 {
				meta, err := loadMeta(ctx, id, uid)
				valid = err == nil && meta.OwnerID == uid && meta.Version == 1 && !meta.Hidden
			}
		}
		if valid {
			return entry.result
		}
	}
	if in.Progress != nil {
		in.Progress()
	}
	result := waQuiz(ctx, u, in)
	if result.Error == "" && result.URL != "" {
		waQuizCache.Lock()
		defer waQuizCache.Unlock()
		now := time.Now()
		for k, v := range waQuizCache.items {
			if now.Sub(v.at) >= time.Hour {
				delete(waQuizCache.items, k)
			}
		}
		if len(waQuizCache.items) >= 256 {
			oldest := ""
			var at time.Time
			for k, v := range waQuizCache.items {
				if oldest == "" || v.at.Before(at) {
					oldest = k
					at = v.at
				}
			}
			delete(waQuizCache.items, oldest)
		}
		waQuizCache.items[key] = cachedWAQuiz{result: result, at: now, uid: uid}
	}
	return result
}
