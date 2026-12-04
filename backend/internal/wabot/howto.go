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

// How-to videos (docs/WHATSAPP_BOT.md «Нұсқаулық видеолар»): short fixed clips the agent may send when someone asks HOW
// to do one of a few things. WA_HOWTO_VIDEOS turns them on (off by default); WA_HOWTO_DIR holds <topic>.mp4 and an
// optional <topic>.jpg thumbnail. The model only picks a topic from the enum: it never names a path or a URL.
//
// The reply's Text is a plain 1–2 line answer for the topic: the transport sends it instead of the video when the
// upload fails, and an old transport that does not know the video field sends only it. The caption is Video.Caption.

// Video is a how-to clip sent as a WhatsApp video message; Data and Thumb are base64 in JSON.
type Video struct {
	Key     string `json:"key"`
	Caption string `json:"caption,omitempty"`
	Mime    string `json:"mime"`
	Data    []byte `json:"data"`
	Seconds uint32 `json:"seconds,omitempty"`
	Width   uint32 `json:"width,omitempty"`
	Height  uint32 `json:"height,omitempty"`
	Thumb   []byte `json:"thumb,omitempty"` // JPEG, at most howtoThumbMax
}

const (
	howtoMaxBytes = 8 << 20
	howtoThumbMax = 100 << 10
	howtoRepeat   = 6 * time.Hour
	// every clip is rendered 16:9 at 1920x1080 (docs/WHATSAPP_BOT.md)
	howtoWidth, howtoHeight = 1920, 1080
)

type howtoText struct{ kk, ru, en string }

func (t howtoText) in(lang string) string { return tr(lang, t.kk, t.ru, t.en) }

// howtoTopics: key, the memory note, the neutral caption and the plain-text answer (also the fallback).
var howtoTopics = []struct {
	key                     string
	note, caption, fallback howtoText
}{
	{"add_to_group",
		howtoText{"[видеонұсқаулық: топқа қосу]", "[видеоинструкция: добавление в группу]", "[video guide: adding to a group]"},
		howtoText{"Сиваны топқа қосу — қысқа нұсқаулық.", "Как добавить Сиву в группу — короткая инструкция.", "Adding Siva to a group — a short guide."},
		howtoText{"Бот нөмірін «Сива» деп сақтап, топ ақпаратында «Қатысушы қосу» арқылы Сиваны таңдаңыз. Топта хабарламаны «Сива» деп бастаңыз немесе ботты белгілеңіз.",
			"Сохраните номер бота как «Сива» и добавьте его в группе через «Добавить участника». В группе начинайте сообщение со слова «Сива» или отметьте бота.",
			"Save the bot's number as «Siva» and add it in the group info via «Add participant». In the group, start a message with «Siva» or mention the bot."}},
	{"exam_schedule",
		howtoText{"[видеонұсқаулық: сессия кестесі]", "[видеоинструкция: расписание сессии]", "[video guide: session schedule]"},
		howtoText{"Сессия кестесін сұрау — қысқа нұсқаулық.", "Как узнать расписание сессии — короткая инструкция.", "Getting the session schedule — a short guide."},
		howtoText{"«Сива, сессия кестесі» деп жазып, тобыңыздың толық кодын жіберіңіз (мысалы, 06-057-25-02) — бүкіл сессия бір хабарламада келеді.",
			"Напишите «Сива, расписание сессии» и отправьте полный код группы (например, 06-057-25-02) — вся сессия придёт одним сообщением.",
			"Write «Siva, session schedule» and send your full group code (e.g. 06-057-25-02): the whole session comes in one message."}},
	{"class_timetable",
		howtoText{"[видеонұсқаулық: сабақ кестесі]", "[видеоинструкция: расписание занятий]", "[video guide: class timetable]"},
		howtoText{"Топтағы сабақ кестесі — қысқа нұсқаулық.", "Расписание занятий в группе — короткая инструкция.", "The class timetable in a group — a short guide."},
		howtoText{"«Сива, 06-057-25-02 кестесі» деп жазыңыз; толық апта керек болса, соны сұраңыз. Күн сайын жіберу үшін әкімші «Сива, кестені жазып тұр <топ коды>» деп, «Сива, иә» деп растайды; тоқтату — «Сива, кестені тоқтат».",
			"Напишите «Сива, расписание 06-057-25-02»; нужна вся неделя — так и попросите. Для ежедневной отправки админ пишет «Сива, пиши расписание <код группы>» и подтверждает «Сива, да»; остановить — «Сива, останови расписание».",
			"Write «Siva, timetable 06-057-25-02»; ask for the full week if you need it. For a daily post an admin writes «Siva, post timetable <group code>» and confirms with «Siva, yes»; to stop: «Siva, stop timetable»."}},
	{"make_quiz",
		howtoText{"[видеонұсқаулық: квиз жасау]", "[видеоинструкция: создание квиза]", "[video guide: making a quiz]"},
		howtoText{"Сайтта квиз жасау — қысқа нұсқаулық.", "Как создать квиз на сайте — короткая инструкция.", "Making a quiz on the site — a short guide."},
		howtoText{"SIVA сайтында аккаунтқа кіріп, Квиз бетінде «Квиз жасау» батырмасын басыңыз: конспект, мәтін немесе дайын сұрақ файлын жүктеп, «Квиз құрастыру» басыңыз, тексеріп сақтаңыз.",
			"Войдите на сайте SIVA, на странице «Квиз» нажмите «Создать квиз»: загрузите конспект, текст или готовый файл с вопросами, нажмите «Собрать квиз», проверьте и сохраните.",
			"Sign in on the SIVA site and press «Create quiz» on the Quiz page: upload notes, text or a ready question file, press «Build quiz», check it and save."}},
}

func howtoTopic(key string) (int, bool) {
	i := slices.IndexFunc(howtoTopics, func(t struct {
		key                     string
		note, caption, fallback howtoText
	}) bool {
		return t.key == key
	})
	return i, i >= 0
}

func howtoCaption(key, lang string) string {
	if i, ok := howtoTopic(key); ok {
		return howtoTopics[i].caption.in(lang)
	}
	return ""
}

func howtoFallback(key, lang string) string {
	if i, ok := howtoTopic(key); ok {
		return howtoTopics[i].fallback.in(lang)
	}
	return ""
}

func howtoNote(key, lang string) string {
	if i, ok := howtoTopic(key); ok {
		return howtoTopics[i].note.in(lang)
	}
	return ""
}

// howtoPath is the file of a known topic, "" when the feature is off, the directory unset or the key unknown.
func howtoPath(key, ext string) string {
	dir := config.Str("WA_HOWTO_DIR", "")
	if _, ok := howtoTopic(key); !ok || dir == "" || !config.Bool("WA_HOWTO_VIDEOS", false) {
		return ""
	}
	return filepath.Join(dir, key+ext)
}

// howtoReady: the topic's video is a regular, non-empty file within the cap.
func howtoReady(key string) bool {
	p := howtoPath(key, ".mp4")
	if p == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Size() > 0 && st.Size() <= howtoMaxBytes
}

// howtoTopicsAvailable: the topics whose file is ready.
func howtoTopicsAvailable() []string {
	var out []string
	for _, t := range howtoTopics {
		if howtoReady(t.key) {
			out = append(out, t.key)
		}
	}
	return out
}

var errHowto = errors.New("how-to video unavailable")

func readCapped(p string, max int) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, errHowto
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(max)+1))
	if err != nil || len(data) == 0 || len(data) > max {
		return nil, errHowto
	}
	return data, nil
}

func loadHowto(key, lang string) (*Video, error) {
	p := howtoPath(key, ".mp4")
	if p == "" {
		return nil, errHowto
	}
	data, err := readCapped(p, howtoMaxBytes)
	if err != nil {
		return nil, errHowto
	}
	v := &Video{Key: key, Caption: howtoCaption(key, lang), Mime: "video/mp4", Data: data, Seconds: mp4Seconds(data), Width: howtoWidth, Height: howtoHeight}
	if thumb, err := readCapped(howtoPath(key, ".jpg"), howtoThumbMax); err == nil {
		v.Thumb = thumb // optional: a missing or oversized thumbnail only leaves the preview blank
	}
	return v, nil
}

// mp4Seconds reads the duration from the top-level moov/mvhd box, 0 when it cannot.
func mp4Seconds(b []byte) uint32 {
	find := func(b []byte, kind string) []byte {
		for len(b) >= 8 {
			n := uint64(binary.BigEndian.Uint32(b))
			if n < 8 || n > uint64(len(b)) {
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

func howtoMark(s Settings, chatID, key string) string {
	return "wa:howto:" + s.HashHex("chat", chatID) + ":" + key
}

// runHowto sends one how-to video. A repeat within 6 hours in the same chat, a missing file or the tool limit hand the
// question back to the model for a short text answer; the cheap checks come before the file is read.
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
	unavailable := chat.AgentToolResult{Output: "The video is unavailable: answer the question in text, briefly."}
	if !howtoReady(a.Topic) {
		log.Printf("wabot: howto video unavailable key=%s", a.Topic)
		return unavailable, nil
	}
	if !toolAllow(ctx, e.s, e.senderKey)("howto_video") {
		return chat.AgentToolResult{Output: "Too many requests: answer the question in text, briefly."}, nil
	}
	mark := howtoMark(e.s, e.in.Chat, a.Topic)
	if !noticeOnce(ctx, mark, howtoRepeat) {
		return chat.AgentToolResult{Output: "This video was sent recently in this chat: answer briefly in text (one or two lines). Do not claim the user can see it. If they say they did not get it, apologise briefly and explain in text."}, nil
	}
	v, err := loadHowto(a.Topic, e.lang)
	if err != nil {
		resetLimit(ctx, mark)
		log.Printf("wabot: howto video unavailable key=%s", a.Topic)
		return unavailable, nil
	}
	log.Printf("wabot: howto video key=%s size=%d thumb=%d", v.Key, len(v.Data), len(v.Thumb))
	e.executed++
	e.replies = append(e.replies, Reply{Text: howtoFallback(a.Topic, e.lang), Video: v})
	e.summaries = append(e.summaries, "A how-to video was sent.")
	return chat.AgentToolResult{Output: "The how-to video was sent to the chat.", Final: true}, nil
}
