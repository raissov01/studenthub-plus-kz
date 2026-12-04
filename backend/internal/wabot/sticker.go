package wabot

// Stickers (docs/WHATSAPP_BOT.md «Стикерлер»): the agent may send one sticker from a fixed set when a sticker is the
// natural human reply (a greeting, thanks, luck before an exam, praise, an apology for the bot's own mistake). WA_STICKERS
// turns the sticker tool on (off by default); WA_STICKER_DIR holds <key>.webp (512x512 WebP, ideally ≤ 100 KB, accepted
// up to 500 KB). A key is offered only when its file is ready. Like the react tool it is offered only in turns the agent
// already handles where the bot was called — never to a keyword-only match or a dry (shadow) run. Memory, replay and
// logs keep only a localized note («[стикер: Сәлем!]») or the key, never the bytes.

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
)

// Sticker is a WebP sticker for the transport; Data is base64 in JSON. Only Key is ever logged or stored.
type Sticker struct {
	Key  string `json:"key"`
	Mime string `json:"mime"`
	Data []byte `json:"data"`
}

const (
	stickerMaxBytes = 500 << 10
	stickerPerHour  = 3
	stickerRepeat   = 6 * time.Hour
)

// stickerSet: key and the label (the note) in each language, in the order the tool lists them.
var stickerSet = []struct {
	key   string
	label howtoText
}{
	{"hello", howtoText{"Сәлем!", "Привет!", "Hello!"}},
	{"thanks", howtoText{"Рахмет!", "Спасибо!", "Thanks!"}},
	{"done", howtoText{"Дайын!", "Готово!", "Done!"}},
	{"wait", howtoText{"Күте тұр...", "Подожди...", "Hold on..."}},
	{"luck", howtoText{"Сәттілік!", "Удачи!", "Good luck!"}},
	{"bravo", howtoText{"Жарайсың!", "Молодец!", "Well done!"}},
	{"oops", howtoText{"Ой, қате кетті", "Ой, ошибка", "Oops, my mistake"}},
	{"wake", howtoText{"Ұйықтап қалма!", "Не проспи!", "Don't oversleep!"}},
}

func stickerIndex(key string) int {
	return slices.IndexFunc(stickerSet, func(s struct {
		key   string
		label howtoText
	}) bool {
		return s.key == key
	})
}

// stickersOn: WA_STICKERS (default off).
func stickersOn() bool { return config.Bool("WA_STICKERS", false) }

// stickerNote is what the history keeps for a sent sticker.
func stickerNote(key, lang string) string {
	i := stickerIndex(key)
	if i < 0 {
		return ""
	}
	return tr(lang, "[стикер: ", "[стикер: ", "[sticker: ") + stickerSet[i].label.in(lang) + "]"
}

// stickerPath is the file of a known key, "" when the feature is off, the directory unset or the key unknown.
func stickerPath(key string) string {
	dir := config.Str("WA_STICKER_DIR", "")
	if stickerIndex(key) < 0 || dir == "" || !stickersOn() {
		return ""
	}
	return filepath.Join(dir, key+".webp")
}

// stickerReady: the key's file is a regular, non-empty file within the cap.
func stickerReady(key string) bool {
	p := stickerPath(key)
	if p == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Size() > 0 && st.Size() <= stickerMaxBytes
}

// stickersAvailable: the keys whose file is ready, in the set's order.
func stickersAvailable() []string {
	var out []string
	for _, s := range stickerSet {
		if stickerReady(s.key) {
			out = append(out, s.key)
		}
	}
	return out
}

func isWebP(b []byte) bool {
	return len(b) >= 12 && bytes.Equal(b[:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP"))
}

func loadSticker(key string) (*Sticker, error) {
	p := stickerPath(key)
	if p == "" {
		return nil, errHowto
	}
	data, err := readCapped(p, stickerMaxBytes)
	if err != nil || !isWebP(data) {
		return nil, errHowto
	}
	return &Sticker{Key: key, Mime: "image/webp", Data: data}, nil
}

func stickerMark(s Settings, chatID, key string) string {
	return "wa:sticker:" + s.HashHex("chat", chatID) + ":" + key
}

// stickerOffered: the flag is on, the turn is real and the bot was called (private chats always are).
func (e *v2Turn) stickerOffered(ctx context.Context) bool {
	return stickersOn() && !e.dry && !softGuarded(ctx) && (!e.group || e.called)
}

func (e *v2Turn) stickerHourKey() string { return "wa:stickers:" + e.s.HashHex("chat", e.in.Chat) }

func (e *v2Turn) stickerTool(keys []string) (string, map[string]any) {
	next := "send it with your text answer, or alone and then call no_reply"
	if !e.group {
		next = "a question or a request ALWAYS gets a text answer with it; only thanks, ok, a greeting, praise or an emoji may get the sticker alone (then reply with just no_reply)"
	}
	var meaning []string
	for _, k := range keys {
		meaning = append(meaning, k+" = «"+stickerSet[stickerIndex(k)].label.kk+"»")
	}
	desc := "Send ONE sticker, rarely: only when a sticker is the natural human reply — a greeting, thanks, wishing luck before an exam, praise, an apology for your own mistake (oops), a reminder not to oversleep before tomorrow's class (wake). Use it never instead of information the person asked for, and at most one per message. It does not answer by itself: " + next + ". Stickers: " + strings.Join(meaning, ", ") + "."
	return desc, map[string]any{"key": pEnum("Which sticker.", keys...)}
}

// runSticker records the turn's sticker. It never ends the turn: the model answers or stays silent after it.
func (e *v2Turn) runSticker(ctx context.Context, raw json.RawMessage) (chat.AgentToolResult, error) {
	var a struct {
		Key string `json:"key"`
	}
	if json.Unmarshal(raw, &a) != nil || stickerIndex(a.Key) < 0 {
		return chat.AgentToolResult{Output: "not sent: unknown sticker"}, nil
	}
	e.kinds = append(e.kinds, "sticker")
	if e.dry || !e.stickerOffered(ctx) {
		return chat.AgentToolResult{Output: "(dry-run) no sticker"}, nil
	}
	if e.sticker != nil {
		return chat.AgentToolResult{Output: "already sent a sticker for this message; do not send another"}, nil
	}
	unavailable := chat.AgentToolResult{Output: "The sticker is unavailable: no sticker is sent. Answer in words if the message needs words."}
	if !stickerReady(a.Key) {
		log.Printf("wabot: sticker unavailable key=%s", a.Key)
		return unavailable, nil
	}
	notNow := chat.AgentToolResult{Output: "not now: no sticker is sent. Answer in words only if the message needs words, otherwise stay silent."}
	// only looked at here: the marks are taken when the sticker really goes out (finishReplies)
	if used(ctx, stickerMark(e.s, e.in.Chat, a.Key), stickerRepeat) > 0 || used(ctx, e.stickerHourKey(), time.Hour) >= stickerPerHour {
		return notNow, nil
	}
	st, err := loadSticker(a.Key)
	if err != nil {
		log.Printf("wabot: sticker unavailable key=%s", a.Key)
		return unavailable, nil
	}
	log.Printf("wabot: sticker key=%s size=%d", st.Key, len(st.Data))
	e.sticker = st
	return chat.AgentToolResult{Output: "The sticker will be sent."}, nil
}

// withSticker puts the turn's sticker after the last plain text reply (the transport sends the text first, then the
// sticker), or on a reply of its own (quoting the question in a group) when there is no such reply.
func withSticker(replies []Reply, st *Sticker, quote bool) []Reply {
	if st == nil {
		return replies
	}
	if n := len(replies); n > 0 {
		if r := &replies[n-1]; r.Text != "" && r.Audio == nil && r.Document == nil && r.Video == nil && r.Sticker == nil {
			r.Sticker = st
			return replies
		}
	}
	return append(replies, Reply{Sticker: st, Quote: quote})
}

// finishReplies adds the turn's sticker and reaction to the replies that are about to be returned. Only here are the
// limiter marks taken (the tools only look), so a reaction or sticker that is dropped on the way costs nothing; one that
// loses a race for the last slot is dropped.
func (e *v2Turn) finishReplies(ctx context.Context, replies []Reply) []Reply {
	if e.sticker != nil {
		mark := stickerMark(e.s, e.in.Chat, e.sticker.Key)
		if !noticeOnce(ctx, mark, stickerRepeat) {
			e.sticker = nil
		} else if ok, _ := allow(ctx, e.stickerHourKey(), stickerPerHour, time.Hour); !ok {
			resetLimit(ctx, mark)
			e.sticker = nil
		}
	}
	if e.reaction != "" {
		if ok, _ := allow(ctx, e.reactKey(), reactPerHour, time.Hour); !ok {
			e.reaction = ""
		}
	}
	return withReaction(withSticker(replies, e.sticker, e.group), e.reaction)
}

// dropExtras forgets the turn's reaction and sticker (nothing of them is sent).
func (e *v2Turn) dropExtras() { e.reaction, e.sticker = "", nil }

// toolReplies are the replies of a turn a tool answered. A tool that produced nothing leaves none (the caller says it
// could not answer) and the reaction or sticker is dropped with it: never a bare 👍 instead of an answer.
func (e *v2Turn) toolReplies(ctx context.Context) []Reply {
	if len(e.replies) == 0 {
		e.dropExtras()
		return nil
	}
	return e.finishReplies(ctx, e.replies)
}

// textWithNote is the history of a text answer: the text itself, with the sticker's note after it.
func (e *v2Turn) textWithNote(lang, out string) string {
	if e.sticker == nil {
		return out
	}
	return out + "\n" + stickerNote(e.sticker.Key, lang)
}

// expressive: the turn chose a sticker or a reaction, so a silence after it is not an empty answer.
func (e *v2Turn) expressive() bool { return e.reaction != "" || e.sticker != nil }
