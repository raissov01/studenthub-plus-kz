package wabot

import (
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type cachedPhoto struct {
	doc Document
	at  time.Time
}

var privatePhotos = struct {
	sync.Mutex
	items map[string]cachedPhoto
}{items: map[string]cachedPhoto{}}

func quizPhoto(d *Document) bool {
	if d == nil {
		return false
	}
	e := strings.ToLower(filepath.Ext(d.FileName))
	return e == ".jpg" || e == ".jpeg" || e == ".png" || e == ".webp"
}
func rememberPhoto(key string, d *Document) {
	if quizPhoto(d) {
		rememberAttachment(key, d)
	}
}
func rememberAttachment(key string, d *Document) {
	if d == nil || d.Error != "" || len(d.Data) == 0 || len(d.Data) > 4<<20 {
		return
	}
	privatePhotos.Lock()
	defer privatePhotos.Unlock()
	now := time.Now()
	for k, v := range privatePhotos.items {
		if now.Sub(v.at) > 15*time.Minute {
			delete(privatePhotos.items, k)
		}
	}
	delete(privatePhotos.items, key)
	for {
		total := 0
		oldest := ""
		var at time.Time
		for k, v := range privatePhotos.items {
			total += len(v.doc.Data)
			if oldest == "" || v.at.Before(at) {
				oldest = k
				at = v.at
			}
		}
		if len(privatePhotos.items) < 32 && total+len(d.Data) <= 64<<20 {
			break
		}
		delete(privatePhotos.items, oldest)
	}
	value := *d
	value.Data = append([]byte(nil), d.Data...)
	privatePhotos.items[key] = cachedPhoto{doc: value, at: now}
}
func recalledPhoto(key string) *Document {
	privatePhotos.Lock()
	defer privatePhotos.Unlock()
	v, ok := privatePhotos.items[key]
	if !ok {
		return nil
	}
	if time.Since(v.at) > 15*time.Minute {
		delete(privatePhotos.items, key)
		return nil
	}
	d := v.doc
	return &d
}

func forgetAttachment(key string) {
	privatePhotos.Lock()
	delete(privatePhotos.items, key)
	privatePhotos.Unlock()
}
