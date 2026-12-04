package wabot

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
)

// How-to videos (docs/WHATSAPP_HOWTO_VIDEOS.md): short fixed clips the agent may send when someone asks HOW to do one of
// a few things. WA_HOWTO_VIDEOS turns them on (off by default); WA_HOWTO_DIR holds <topic>.mp4. The model only picks a
// topic from the enum: it never names a path or a URL.

// Video is a how-to clip sent as a WhatsApp video message; Data is base64 in JSON.
type Video struct {
	Key     string `json:"key"`
	Mime    string `json:"mime"`
	Data    []byte `json:"data"`
	Seconds uint32 `json:"seconds,omitempty"`
}

const (
	howtoMaxBytes = 16 << 20
	howtoRepeat   = 6 * time.Hour
)

// howtoTopics: key, the memory note (Kazakh, like the voice notes) and the caption in kk / ru / en.
var howtoTopics = []struct{ key, note, kk, ru, en string }{
	{"add_to_group", "топқа қосу", "Сиваны WhatsApp тобына қосу жолы — қысқа видео.", "Как добавить Сиву в группу WhatsApp — короткое видео.", "How to add Siva to a WhatsApp group — a short video."},
	{"exam_schedule", "сессия кестесі", "Сессия кестесін қалай сұрауға болады — қысқа видео.", "Как узнать расписание сессии — короткое видео.", "How to get the session schedule — a short video."},
	{"class_timetable", "сабақ кестесі", "Топта сабақ кестесін сұрау, толық апта және күнделікті жіберуді қосу/өшіру — қысқа видео.", "Расписание занятий в группе: запрос, вся неделя, ежедневная отправка — короткое видео.", "Class timetable in a group: asking, the full week, the daily post on/off — a short video."},
	{"make_quiz", "квиз жасау", "Сайтта квиз жасау жолы — қысқа видео.", "Как создать квиз на сайте — короткое видео.", "How to make a quiz on the site — a short video."},
}

func howtoTopic(key string) (int, bool) {
	i := slices.IndexFunc(howtoTopics, func(t struct{ key, note, kk, ru, en string }) bool { return t.key == key })
	return i, i >= 0
}

func howtoCaption(key, lang string) string {
	i, ok := howtoTopic(key)
	if !ok {
		return ""
	}
	t := howtoTopics[i]
	return tr(lang, t.kk, t.ru, t.en)
}

func howtoNote(key string) string {
	i, _ := howtoTopic(key)
	return "[видеонұсқаулық: " + howtoTopics[i].note + "]"
}

// howtoPath is the file of a known topic, "" when the feature is off, the directory unset or the key unknown.
func howtoPath(key string) string {
	dir := config.Str("WA_HOWTO_DIR", "")
	if _, ok := howtoTopic(key); !ok || dir == "" || !config.Bool("WA_HOWTO_VIDEOS", false) {
		return ""
	}
	return filepath.Join(dir, key+".mp4")
}

// howtoTopicsAvailable: the topics whose file exists and fits the cap.
func howtoTopicsAvailable() []string {
	var out []string
	for _, t := range howtoTopics {
		if p := howtoPath(t.key); p != "" {
			if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Size() > 0 && st.Size() <= howtoMaxBytes {
				out = append(out, t.key)
			}
		}
	}
	return out
}

var errHowto = errors.New("how-to video unavailable")

func loadHowto(key string) (*Video, error) {
	p := howtoPath(key)
	if p == "" {
		return nil, errHowto
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, errHowto
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, howtoMaxBytes+1))
	if err != nil || len(data) == 0 || len(data) > howtoMaxBytes {
		return nil, errHowto
	}
	return &Video{Key: key, Mime: "video/mp4", Data: data, Seconds: mp4Seconds(data)}, nil
}

// mp4Seconds reads the duration from the top-level moov/mvhd box, 0 when it cannot.
func mp4Seconds(b []byte) uint32 {
	find := func(b []byte, kind string) []byte {
		for len(b) >= 8 {
			n := int(binary.BigEndian.Uint32(b))
			if n < 8 || n > len(b) {
				return nil
			}
			if string(b[4:8]) == kind {
				return b[8:n]
			}
			b = b[n:]
		}
		return nil
	}
	m := find(find(b, "moov"), "mvhd")
	var scale, dur uint64
	switch {
	case len(m) >= 20 && m[0] == 0:
		scale, dur = uint64(binary.BigEndian.Uint32(m[12:])), uint64(binary.BigEndian.Uint32(m[16:]))
	case len(m) >= 32 && m[0] == 1:
		scale, dur = uint64(binary.BigEndian.Uint32(m[20:])), binary.BigEndian.Uint64(m[24:])
	}
	if scale == 0 || dur/scale > 600 {
		return 0
	}
	return uint32(dur / scale)
}

// runHowto sends one how-to video. A repeat within 6 hours in the same chat, a missing file or the tool limit hand the
// question back to the model for a short text answer.
func (e *v2Turn) runHowto(ctx context.Context, raw json.RawMessage) (chat.AgentToolResult, error) {
	var a struct {
		Topic string `json:"topic"`
	}
	if json.Unmarshal(raw, &a) != nil {
		return chat.AgentToolResult{Output: "invalid arguments"}, nil
	}
	if _, ok := howtoTopic(a.Topic); !ok {
		return chat.AgentToolResult{Output: "unknown topic: answer the question in text"}, nil
	}
	e.kinds = append(e.kinds, "howto_video")
	if e.dry {
		return chat.AgentToolResult{Output: "(dry-run) executed", Final: true}, nil
	}
	v, err := loadHowto(a.Topic)
	if err != nil {
		log.Printf("wabot: howto video unavailable key=%s", a.Topic)
		return chat.AgentToolResult{Output: "The video is unavailable: answer the question in text, briefly."}, nil
	}
	if !toolAllow(ctx, e.s, e.senderKey)("howto_video") {
		return chat.AgentToolResult{Output: "Too many requests: answer the question in text, briefly."}, nil
	}
	if !noticeOnce(ctx, "wa:howto:"+e.s.HashHex("chat", e.in.Chat)+":"+a.Topic, howtoRepeat) {
		return chat.AgentToolResult{Output: "This video was already sent in this chat a short while ago: answer in one or two lines of text and say the video is above in the chat."}, nil
	}
	log.Printf("wabot: howto video key=%s size=%d", v.Key, len(v.Data))
	e.executed++
	e.replies = append(e.replies, Reply{Text: howtoCaption(a.Topic, e.lang), Video: v})
	e.summaries = append(e.summaries, "A how-to video was sent.")
	return chat.AgentToolResult{Output: "The how-to video was sent to the chat.", Final: true}, nil
}
