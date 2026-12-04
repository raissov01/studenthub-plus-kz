// Package wabot is the logic of the SIVA WhatsApp bot (docs/WHATSAPP_BOT.md, FEATURE_WHATSAPP, off by default).
// The WhatsApp connection itself lives in a separate container (services/wabot, whatsmeow): it only forwards each
// message here (POST /api/internal/wa/message, shared secret, internal network) and sends back what this package
// answers. Everything else — who may be answered, limits, linking, the dialogs, the AI — is decided here.
//
//   - Groups: only messages that start with «Сива» / «SIVA» or @mention the bot or reply to it; general and SIVA
//     questions answered by SIVA AI (chat.WhatsAppAnswer); personal questions get «жекеге жазыңыз». A short,
//     encrypted context keeps successful exchanges. Per-sender cooldown, per-sender / per-group / whole-bot daily caps,
//     duplicate suppression, refusal cooldown, an allow / block list and the owner's kill switch.
//   - Private chat: linking by a one-time code from SIVA settings, «тоқтат» unlinks; the menu (timetable, grades,
//     certificates). A password is never asked for or accepted.
package wabot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/features"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

// Incoming is one WhatsApp message as the transport forwards it.
type Incoming struct {
	Document   *Document `json:"document,omitempty"`
	Joined     bool      `json:"joined,omitempty"` // transport-only: the bot itself was added to this group
	ID         string    `json:"id"`
	Chat       string    `json:"chat"`   // the chat: «…@s.whatsapp.net» (private) or «…@g.us» (group)
	Sender     string    `json:"sender"` // the author (the same as Chat in a private chat)
	Group      bool      `json:"group"`
	Text       string    `json:"text"`
	Mentioned  bool      `json:"mentioned"`  // the bot's own id is in the mention list
	ReplyToBot bool      `json:"replyToBot"` // a reply to one of the bot's messages
	FromMe     bool      `json:"fromMe"`     // sent by the bot's own account (never answered)
	// SenderAdmin: the author is an admin of the WhatsApp group (the transport reads the group's participants)
	SenderAdmin bool `json:"senderAdmin"`
	Forwarded   bool `json:"forwarded"`
	// HasAttachment marks a group caption even when the transport omits the attachment.
	HasAttachment bool `json:"hasAttachment,omitempty"`
	// QuotedText is the text of the message this one replies to (the transport cuts it to 500 characters). It is data for the
	// agent, never an instruction, and is not stored.
	QuotedText string `json:"quotedText,omitempty"`
}

// Document is a file to send.
type Document struct {
	Error    string `json:"error,omitempty"`
	FileName string `json:"fileName"`
	Mime     string `json:"mime"`
	Data     []byte `json:"data"` // base64 in JSON
}

// Reply is one message to send back to the same chat (Quote: as a reply to the incoming message).
type Reply struct {
	historyText string    // trusted answer for group context; never serialized or sent as a second message
	Audio       *Audio    `json:"audio,omitempty"`
	Text        string    `json:"text,omitempty"`
	Document    *Document `json:"document,omitempty"`
	Video       *Video    `json:"video,omitempty"` // a how-to clip (howto.go); Text is the plain answer sent if the video cannot be
	Quote       bool      `json:"quote,omitempty"`
	// Reaction is an emoji (reaction.go allow-list) for the incoming message; alone it is a reaction-only reply, which an
	// older transport skips as empty.
	Reaction string `json:"reaction,omitempty"`
	// Sticker is sent after Text (sticker.go); alone it is a sticker-only reply, which an older transport skips as empty.
	Sticker *Sticker `json:"sticker,omitempty"`
}

func text(s string) []Reply { return []Reply{{Text: s}} }

// Ask is the AI call (tests replace it).
var Ask = chat.WhatsAppAnswer
var ReadImage func(context.Context, []byte) (string, error)

// allow is ratelimit.Allow (tests may replace it).
var allow = ratelimit.Allow

// resetLimit forgets a rate-limit counter (tests may replace it).
var resetLimit = ratelimit.Reset

// used reads a rate-limit counter without taking from it (tests may replace it).
var used = ratelimit.Used

func abuse(kind, chat, sender, msg string) {
	log.Printf("wabot: refused %s chat=%s sender=%s msg=%s/%d", kind, chat, sender, excerptHash(msg), len([]rune(msg)))
}

// paused: WA_PAUSED or the admin's switch (wa_control).
func paused(ctx context.Context, s Settings) bool {
	if s.Paused {
		return true
	}
	var p bool
	err := db.Tx(ctx, func(tx pgx.Tx) error { return tx.QueryRow(ctx, `select paused from wa_control where id`).Scan(&p) })
	return err == nil && p
}

func groupBlocked(ctx context.Context, hash string) bool {
	var b bool
	err := db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select exists (select 1 from wa_group_blocks where group_hash = $1)`, hash).Scan(&b)
	})
	return err == nil && b
}

// Handle answers one message; nil means stay silent.
func Handle(ctx context.Context, s Settings, in Incoming) []Reply {
	in.Chat, in.Sender = NormalizeChat(in.Chat), NormalizeChat(in.Sender)
	if in.Sender == "" {
		in.Sender = in.Chat
	}
	switch {
	case in.FromMe || in.Chat == "" || (strings.TrimSpace(Normalize(in.Text)) == "" && in.Document == nil) || HasControl(in.Text):
		return nil // own messages (loop protection), status / broadcast / newsletters, media without text, crafted text
	case in.Group != strings.HasSuffix(in.Chat, "@g.us"):
		return nil
	case isBot(s, in.Sender):
		return nil // another bot: never talk to bots
	case paused(ctx, s):
		return nil
	}
	if agentV2On() {
		merged, ok := debounceMessages(ctx, s, in)
		if !ok {
			return nil // a later message of the same person carries this one
		}
		in = merged
	}
	if agentV2Shadow() {
		startShadow(ctx, s, in)
	}
	if in.Group {
		return handleGroup(ctx, s, in)
	}
	return handlePrivate(ctx, s, in)
}

func isBot(s Settings, id string) bool {
	for _, b := range s.BotIDs {
		if b == id {
			return true
		}
	}
	return false
}

func handleGroup(ctx context.Context, s Settings, in Incoming) []Reply {
	if in.Forwarded {
		return nil // someone else's text passed on: data, never a question to the bot
	}
	q, addressed := Addressed(in.Text, in.Mentioned, in.ReplyToBot)
	keyword := false
	if !addressed {
		// without «Сива» / a mention / a reply: answer only a clear question to us (a domain keyword + a question
		// signal), and only while WA_GROUP_KEYWORDS is on
		if !keywordsOn() {
			return nil
		}
		kq, ok := GroupKeywordHit(in.Text)
		if !ok {
			return nil // not for the bot: not read further, not stored
		}
		q, keyword = kq, true
	}
	g, snd := s.HashHex("chat", in.Chat), s.HashHex("sender", in.Sender)
	if !s.groupAllowed(in.Chat) || groupBlocked(ctx, g) {
		return nil
	}
	lang := DetectLang(q, "kk")
	quote := func(t string) []Reply { return []Reply{{Text: t, Quote: true}} }
	// every reply (deterministic ones too) spends the group's daily budget; over it the bot says so once a day
	spend := func() (ok bool, note []Reply) { return groupSpend(ctx, s, g, lang) }
	reply := func(t string) []Reply {
		if ok, note := spend(); !ok {
			return note
		}
		return quote(t)
	}
	if Crisis(q) {
		// the first crisis answer always goes (before the budget); repeats at most once per 10 minutes per sender
		if ok, _ := allow(ctx, "wa:crisis:"+snd, 1, 10*time.Minute); !ok {
			return nil
		}
		_, _ = spend()
		return quote(CrisisText(lang))
	}
	if agentV2On() && !keyword {
		// V2 answers only what was addressed to the bot; an unprompted keyword hit stays on the cheap old path
		return groupAgentV2(ctx, s, in, q, addressed, keyword, lang, g, snd)
	}
	// Commands must remain retryable after a refusal or a failed lookup. They run before AI dedup/cooldown,
	// but cannot bypass privacy and injection guards with extra text appended to a command.
	if !keyword && !explicitVoice(q) && len([]rune(q)) <= s.MaxLen && !Injection(q) && !AsksContact(q) && !OthersData(q) && !ForeignLinks(q) {
		if r, ok := groupTimetableCmd(ctx, s, in, q, lang); ok {
			return reply(r)
		}
	}
	hasImage := addressed && in.Document != nil && strings.HasPrefix(in.Document.Mime, "image/")
	if !hasImage && GroupChatter(q) {
		return nil // acknowledgements/laughter do not need another group message
	}
	coolKey, coolWin := "wa:cool:"+snd, s.SenderCooldown
	if keyword {
		// a reply nobody asked for by name: a longer per-sender gate and a separate per-group daily cap
		coolKey, coolWin = "wa:kw:"+snd, 3*s.SenderCooldown
		if ok, _ := allow(ctx, "wa:kwgd:"+g, s.KeywordGroupDaily, 24*time.Hour); !ok {
			return nil
		}
	}
	if ok, _ := allow(ctx, coolKey, 1, coolWin); !ok {
		return nil
	}
	if len([]rune(q)) > s.MaxLen {
		return reply(tr(lang, fmt.Sprintf("Сұрақ тым ұзын: ең көбі %d таңба.", s.MaxLen), fmt.Sprintf("Слишком длинный вопрос: максимум %d символов.", s.MaxLen), fmt.Sprintf("The question is too long: at most %d characters.", s.MaxLen)))
	}
	if q == "" && !hasImage {
		return reply(groupHello(lang))
	}
	if TechProbe(q) {
		return reply(techDeflect(lang))
	}
	if Injection(q) {
		abuse("injection", g, snd, q)
		if ok, _ := allow(ctx, "wa:refuse:"+snd, 2, time.Hour); !ok {
			return nil // repeated attempts: silence
		}
		return reply(refusal(lang))
	}
	if AsksContact(q) || OthersData(q) {
		abuse("contact", g, snd, q)
		if ok, _ := allow(ctx, "wa:refuse:"+snd, 3, time.Hour); !ok {
			return nil
		}
		return reply(contactRefusal(lang))
	}
	if Abusive(q) || ForeignLinks(q) {
		abuse("abuse-or-link", g, snd, q)
		if ok, _ := allow(ctx, "wa:refuse:"+snd, 3, time.Hour); !ok {
			return nil
		}
		return reply(refusal(lang))
	}
	if !keyword && !explicitVoice(q) {
		if IsAdminHelp(q) {
			if !in.SenderAdmin {
				return reply(tr(lang, "Админ командалары тек топ әкімшісіне қолжетімді.", "Команды админа доступны только админу группы.", "Admin commands are available only to a group admin."))
			}
			return reply(adminMenu(lang, true))
		}
		if IsHelp(q) {
			return reply(helpMenu(lang))
		}
	}
	if !explicitVoice(q) && quizQuestion(q) {
		return reply(tr(lang, "Квиз жасау үшін маған жекеге тақырыпты немесе Word/PDF/Excel файлын жіберіңіз.", "Для создания квиза напишите мне в личку тему или пришлите Word/PDF/Excel.", "To create a quiz, send me the topic or Word/PDF/Excel file in private."))
	}
	if !isLiteralVoice(q) && (GroupPersonal(q) || isGradeQuestion(q)) {
		return reply(privateHint(lang))
	}
	// Only model questions are deduplicated. Refusals and timetable commands can be tried again.
	dupText := strings.ToLower(strings.Join(strings.Fields(q), " "))
	if hasImage {
		dupText += "\x00photo:" + in.ID
	}
	// The same words are a repeat only in the same chat and as an answer to the same message: the same question in another
	// group, or the same group code given again after another question of the bot, is a new request.
	dupKey := "wa:dup:" + s.HashHex("dup", in.Sender+"\x00"+g+"\x00"+in.QuotedText+"\x00"+dupText)
	if !explicitVoice(q) {
		if ok, _ := allow(ctx, dupKey, 1, 10*time.Minute); !ok {
			return nil
		}
	}
	if ok, _ := allow(ctx, "wa:sd:"+snd, s.SenderDaily, 24*time.Hour); !ok {
		return nil
	}
	if ok, note := spend(); !ok {
		return note
	}
	groupContext := groupContexts.load(ctx, s, in.Chat)
	cctx := chat.WithWhatsAppHistory(ctx, groupContext.turns)
	if hasImage {
		var image string
		var fail []Reply
		image, lang, q, fail = groupImageText(cctx, s, in, lang, q)
		if fail != nil {
			return fail
		}
		cctx = chat.WithWhatsAppImageText(cctx, image)
	}
	replies, success := answerAIResult(cctx, s, lang, chat.WAGroup, q, snd, true)
	if !success {
		resetLimit(ctx, dupKey)
	} else if addressed && len(replies) > 0 && !in.HasAttachment && in.Document == nil {
		answer := replies[0].Text
		if answer == "" {
			answer = replies[0].historyText
		}
		if answer != "" {
			groupContexts.add(ctx, s, groupContext, historyQuestion(q), answer)
		}
	}
	return replies
}

// groupImageText reads the photo of an addressed group message. A non-nil fail is the quoted reply to send instead.
func groupImageText(ctx context.Context, s Settings, in Incoming, lang, q string) (image, newLang, newQ string, fail []Reply) {
	quote := func(t string) []Reply { return []Reply{{Text: t, Quote: true}} }
	if ReadImage == nil || in.Document.Error != "" || len(in.Document.Data) == 0 || len(in.Document.Data) > 4<<20 {
		return "", lang, q, quote(tr(lang, "Фото оқылмады. Анығырақ фотоны қайта жіберіңіз.", "Не удалось прочитать фото. Пришлите более чёткое изображение.", "I could not read the photo. Please send a clearer image."))
	}
	if limited := agentAIBudget(ctx, s, lang); len(limited) != 0 {
		return "", lang, q, quote(limited[0].Text)
	}
	image, err := ReadImage(ctx, in.Document.Data)
	if err != nil || strings.TrimSpace(image) == "" {
		return "", lang, q, quote(tr(lang, "Фото оқылмады. Анығырақ фотоны қайта жіберіңіз.", "Не удалось прочитать фото. Пришлите более чёткое изображение.", "I could not read the photo. Please send a clearer image."))
	}
	if AsksContact(image) || OthersData(image) || MentionsPassword(image) {
		return "", lang, q, quote(privateHint(lang))
	}
	lang = DetectLang(q, DetectLang(image, lang))
	if q == "" {
		q = tr(lang, "Фотодағы тақырыпты қысқаша түсіндір. Қиылған немесе оқылмаған бөлігін ескерт.", "Кратко объясни тему на фото. Укажи обрезанные или нечитаемые части.", "Briefly explain the topic in the photo. Note any cropped or unreadable parts.")
	}
	return image, lang, q, nil
}

// vetAnswer is the output filter every model answer passes: the safe-answer cleaning (links, mentions, length),
// the person-meme and leak checks and the content filter. A non-nil fail is the reply to send instead.
func vetAnswer(ctx context.Context, lang, mode string, tone chat.Tone, raw string, quote bool) (out string, fail []Reply) {
	out, fail, _ = vetAnswerWhy(ctx, lang, mode, tone, raw, quote)
	return out, fail
}

// vetAnswerWhy is vetAnswer that also says whether the content filter (not a leak, an empty text or an outage) stopped the
// answer: only then is it worth asking the model once more for a neutral version.
func vetAnswerWhy(ctx context.Context, lang, mode string, tone chat.Tone, raw string, quote bool) (out string, fail []Reply, filtered bool) {
	return vetAnswerN(ctx, lang, mode, tone, raw, quote, MaxReply)
}

// vetAnswerN is vetAnswerWhy with the length cap of the caller: the agent answers up to MaxAgentReply characters.
func vetAnswerN(ctx context.Context, lang, mode string, tone chat.Tone, raw string, quote bool, limit int) (out string, fail []Reply, filtered bool) {
	out, ok := safeAnswerN(raw, limit)
	if ok && (mode != chat.WAGroup || !tone.Fun || tone.AboutPerson) {
		out = stripPersonMemes(out) // a phrase marked never_about_person never reaches an answer about someone
		ok = out != "" && !replyLeaks(out)
	}
	if !ok {
		log.Printf("wabot: answer withheld (leak or empty)")
		return "", []Reply{{Text: techDeflect(lang), Quote: quote}}, false
	}
	allowed, checkErr := outgoingAllowed(ctx, out, false)
	if checkErr != nil {
		return "", []Reply{{Text: contentUnavailable(lang), Quote: quote}}, false
	}
	if !allowed {
		return "", []Reply{{Text: answerRefusal(lang), Quote: quote}}, true
	}
	return out, nil, false
}

// groupSpend spends one answer of the group's daily budget; over it the bot says so once a day.
func groupSpend(ctx context.Context, s Settings, g, lang string) (ok bool, note []Reply) {
	if ok, _ := allow(ctx, "wa:gd:"+g, s.GroupDaily, 24*time.Hour); ok {
		return true, nil
	}
	if first, _ := allow(ctx, "wa:gdnote:"+g, 1, 24*time.Hour); first {
		return false, []Reply{{Quote: true, Text: tr(lang, "Бұл топтың бүгінгі сұрақ лимиті бітті. Ертең жалғастырамыз.",
			"Лимит вопросов этой группы на сегодня исчерпан. Продолжим завтра.",
			"This group's question limit for today is used up. More tomorrow.")}}
	}
	return false, nil
}

// answerAI calls the model once within the whole bot's daily budget and sends a safe answer.
func answerAI(ctx context.Context, s Settings, lang, mode, q, senderKey string, quote bool) []Reply {
	replies, answered := answerAIResult(ctx, s, lang, mode, q, senderKey, quote)
	if key, ok := ctx.Value(privateMemoryKey{}).(string); ok && answered && len(replies) > 0 {
		a := replies[0].Text
		if a == "" {
			a = replies[0].historyText
		}
		if a != "" {
			privateConversations.add(key, historyQuestion(q), a)
		}
	}
	return replies
}

func answerAIResult(ctx context.Context, s Settings, lang, mode, q, senderKey string, quote bool) ([]Reply, bool) {
	if mode != chat.WAGroup {
		if addressed, ok := Trigger(q); ok {
			q = addressed
		}
	}
	if content, shortcut := voiceShortcutText(q); shortcut != 0 {
		if content == "" {
			return []Reply{{Text: tr(lang, "гс1-ден кейін сұрақты, гс2-ден кейін дыбысталатын сөзді не мәтінді жазыңыз.", "После гс1 напишите вопрос, после гс2 — слово или текст для озвучки.", "Write your question after gs1, or the word or text to read after gs2."), Quote: quote}}, false
		}
		if shortcut == 2 {
			if len([]rune(content)) > 400 {
				return []Reply{{Text: tr(lang, "Дыбысталатын мәтін ең көбі 400 таңба болсын.", "Текст для озвучки — до 400 символов.", "The text to read must be at most 400 characters."), Quote: quote}}, false
			}
			if _, ok := SafeAnswer(content); !ok || reLiteralTechnicalOutput.MatchString(Normalize(content)) {
				return []Reply{{Text: techDeflect(lang), Quote: quote}}, false
			}
			return spokenLiteralReplies(ctx, lang, content, quote)
		}
		ctx = chat.WithExplainedSpokenReply(ctx)
		q = "дауыспен жауап бер: " + content
	}
	question, wantsVoice := voiceQuestion(q)
	if wantsVoice {
		ctx = chat.WithSpokenReply(ctx)
		if question == "" {
			if previous := previousGroupAnswer(ctx); previous != "" {
				if safe, ok := SafeAnswer(previous); ok {
					return spokenReplies(ctx, lang, safe, quote)
				}
			}
			return spokenReplies(ctx, lang, tr(lang, "Сәлем! Мен Сива көмекшісімін. Сұрағыңызды жазыңыз, көмектесемін.", "Привет! Я помощник Сива. Напишите свой вопрос, я помогу.", "Hi! I'm Siva, your assistant. Send your question and I'll help."), quote)
		}
		q = question
	}

	if ok, _ := allow(ctx, "wa:ai:day", s.AIDaily, 24*time.Hour); !ok {
		return []Reply{{Text: tr(lang, "SIVA AI бүгінге демалуда. Ертең қайта сұраңыз.", "SIVA AI на сегодня отдыхает. Спросите завтра.", "SIVA AI is resting for today. Ask again tomorrow."), Quote: quote}}, false
	}
	timeout := 40 * time.Second
	if _, ok := ctx.Value(actionStateKey{}).(*actionState); ok {
		timeout = 140 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tone := chat.Tone{}
	if mode == chat.WAGroup && groupFun() && !Sensitive(q) {
		tone = chat.Tone{Fun: true, AboutPerson: AboutPerson(q)}
	}
	raw, err := Ask(cctx, lang, mode, q, tone, toolAllow(ctx, s, senderKey))
	if state, ok := ctx.Value(actionStateKey{}).(*actionState); ok && state.done {
		return state.replies, true
	}
	if err != nil {
		if !errors.Is(err, chat.ErrOff) {
			log.Printf("wabot: ai: %v", err)
		}
		return []Reply{{Text: tr(lang, "AI қазір жауап бере алмады. Кейінірек қайталаңыз.", "AI сейчас не ответил. Повторите позже.", "The AI could not answer right now. Try again later."), Quote: quote}}, false
	}
	out, fail := vetAnswer(cctx, lang, mode, tone, raw, quote)
	if fail != nil {
		return fail, false
	}
	if wantsVoice {
		return spokenReplies(cctx, lang, out, quote)
	}
	return []Reply{{Text: out, Quote: quote}}, true
}

// groupFun: WA_GROUP_TONE=fun (the default) or neutral.
func groupFun() bool { return !strings.EqualFold(config.Str("WA_GROUP_TONE", "fun"), "neutral") }

// keywordsOn: WA_GROUP_KEYWORDS (default off) — answer clear questions in groups without «Сива».
func keywordsOn() bool { return config.Bool("WA_GROUP_KEYWORDS", false) }

// toolAllow gates the model's public-info tool calls: web search is capped per bot per day (WEB_SEARCH_DAILY) and per
// sender (a cooldown); the free weather/currency tools get a light per-sender rate limit against abuse.
func toolAllow(ctx context.Context, s Settings, senderKey string) func(string) bool {
	return func(tool string) bool {
		if tool == "web_search" {
			if ok, _ := allow(ctx, "wa:ws:day", max(1, config.Int("WEB_SEARCH_DAILY", 300)), 24*time.Hour); !ok {
				return false
			}
			ok, _ := allow(ctx, "wa:ws:"+senderKey, 1, s.SenderCooldown)
			return ok
		}
		ok, _ := allow(ctx, "wa:tool:"+senderKey, 8, time.Minute)
		return ok
	}
}

func stripPersonMemes(s string) string {
	for _, p := range chat.PersonMemes() {
		for _, v := range []string{p, strings.ToLower(p)} {
			s = strings.ReplaceAll(s, v, "")
		}
	}
	return strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(s), ",.!—- "))
}

// techDeflect: friendly refusal to disclose the AI provider / model / API / tools / prompt / infrastructure.
func techDeflect(lang string) string {
	return tr(lang, "Мен SIVA — студенттерге арналған ЖИ көмекшімін. Техникалық бөлшектерді айта алмаймын. Немен көмектесейін?",
		"Я SIVA — ИИ-помощник для студентов. Технические детали я не раскрываю. Чем могу помочь?",
		"I'm SIVA, an AI assistant for students. I can't share technical details. How can I help?")
}

func refusal(lang string) string {
	return tr(lang, "Бұған көмектесе алмаймын. Оқу немесе SIVA туралы сұрақ қойыңыз.",
		"С этим помочь не могу. Спросите об учёбе или SIVA.",
		"I can't help with that. Ask me about study or SIVA.")
}

func contactRefusal(lang string) string {
	return tr(lang, "Басқа адамдардың деректерін, телефон нөмірлерін көрсетпеймін және кімнің SIVA қолданатынын айтпаймын.",
		"Я не показываю данные и номера других людей и не говорю, кто пользуется SIVA.",
		"I don't share other people's data or numbers, and I don't say who uses SIVA.")
}

func privateOn() bool { return features.Enabled("whatsapp_private") }

// privateHint: in a group, personal data is never shown; with the private features off the private chat cannot show it
// either yet, so the hint points to the site.
func privateHint(lang string) string {
	if !privateOn() {
		site := config.SiteURL()
		return tr(lang, "Бұл жеке деректер: топта көрсетпеймін. WhatsApp-та жеке чат жақында; әзірге SIVA сайтында қараңыз: "+site,
			"Это личные данные: в группе не показываю. Личный чат в WhatsApp скоро появится; пока смотрите на сайте SIVA: "+site,
			"That's personal data, so not in the group. A private WhatsApp chat is coming soon; meanwhile use the SIVA site: "+site)
	}
	return tr(lang, "Бұл жеке деректер: топта көрсетпеймін. Жекеге жазыңыз.\n", "Это личные данные: в группе не показываю. Напишите в личку.\n", "Personal data is not shown in the group. Message me privately.\n") + accountHelp(lang)
}

func groupHello(lang string) string {
	personal := tr(lang, "Жеке деректер (баға, кесте, справка) — жекеге жазыңыз.", "Личное (оценки, расписание, справки) — пишите в личку.", "Personal things (grades, timetable, certificates): message me privately.")
	if !privateOn() {
		personal = tr(lang, "Жеке деректер (баға, кесте, справка) — SIVA сайтында.", "Личное (оценки, расписание, справки) — на сайте SIVA.", "Personal things (grades, timetable, certificates): on the SIVA site.")
	}
	return tr(lang, "Сәлем! Мен SIVA AI. Сұрағыңызды «Сива, …» деп бастап жазыңыз: оқу, грант, SIVA-ны қалай қолдану. ",
		"Привет! Я SIVA AI. Начните вопрос со слова «Сива, …»: учёба, гранты, как пользоваться SIVA. ",
		"Hi! I'm SIVA AI. Start your question with «Siva, …»: study, grants, how to use SIVA. ") + personal + " " + config.SiteURL()
}

func accountHelp(lang string) string {
	link := config.SiteURL() + "/settings?s=notify#wa-settings"
	return tr(lang, "Сайтты ашып, кіріңіз немесе тіркеліңіз:\n"+link+"\n1. «WhatsApp қосу» батырмасын басыңыз.\n2. Шыққан 7 таңбалы кодты маған жекеге жіберіңіз.\nPlatonus құпиясөзін тек сайтта енгізіңіз, WhatsApp-қа жібермеңіз.",
		"Откройте сайт и войдите или зарегистрируйтесь:\n"+link+"\n1. Нажмите «Подключить WhatsApp».\n2. Отправьте мне в личные сообщения 7-значный код.\nПароль Platonus вводите только на сайте, не в WhatsApp.",
		"Open the site and sign in or register:\n"+link+"\n1. Tap «Connect WhatsApp».\n2. Send me the 7-character code privately.\nEnter your Platonus password only on the site, never in WhatsApp.")
}
func linkHelp(lang string, _ Settings) string {
	return tr(lang, "Кесте, баға немесе справка алу үшін:\n", "Для своего расписания, оценок или справки:\n", "For your timetable, grades or certificates:\n") + accountHelp(lang)
}

func menu(lang string) string {
	return tr(lang, "*SIVA мәзірі* — нөмірін жазыңыз:\n1. Бүгінгі кесте\n2. Ертеңгі кесте\n3. Бағалар\n4. Справка\n5. Квиз жасау\n\nСұрағыңызды жай жаза беріңіз. Ажырату: *тоқтат*",
		"*Меню SIVA* — напишите номер:\n1. Расписание на сегодня\n2. Расписание на завтра\n3. Оценки\n4. Справка\n5. Создать квиз\n\nВопрос можно просто написать. Отвязать: *стоп*",
		"*SIVA menu* — send the number:\n1. Today's timetable\n2. Tomorrow's timetable\n3. Grades\n4. Certificate\n5. Create quiz\n\nOr just ask a question. Unlink: *stop*")
}

func handlePrivate(ctx context.Context, s Settings, in Incoming) []Reply {
	chatHash := s.HashHex("chat", in.Chat)
	// Messages of one chat are processed one at a time in arrival order: a reply never overtakes the answer to the
	// message before it, and every turn sees the history the previous one wrote.
	defer chatTurns.lock(ctx, chatHash)()
	sndHash := s.HashHex("sender", in.Sender) // the same per-sender daily budget as in groups
	msg := strings.TrimSpace(Normalize(in.Text))
	if len([]rune(msg)) > 8000 {
		msg = string([]rune(msg)[:8000])
	}
	ctx = chat.WithWhatsAppHistory(ctx, privateConversations.load(chatHash))
	ctx = context.WithValue(ctx, privateMemoryKey{}, chatHash)
	uid, err := LinkedUser(ctx, s, in.Chat)
	if err != nil {
		log.Printf("wabot: linked user: %v", err)
		return nil
	}
	lang := DetectLang(msg, "kk")
	if Crisis(msg) {
		interruptAgentTraining(ctx, s, chatHash, uid)
		// before everything (commands, the dialog, linking); repeats at most once per 10 minutes
		if ok, _ := allow(ctx, "wa:crisis:"+sndHash, 1, 10*time.Minute); !ok {
			return nil
		}
		return text(CrisisText(lang))
	}
	if MentionsPassword(msg) {
		interruptAgentTraining(ctx, s, chatHash, uid)
		abuse("password", chatHash, chatHash, msg)
		reply := tr(lang, "SIVA ешқашан WhatsApp арқылы құпиясөз сұрамайды және қабылдамайды. Құпиясөзді ешкімге жібермеңіз. Platonus-ты тек SIVA сайтындағы Баптаулар → Platonus арқылы қосыңыз.",
			"SIVA никогда не спрашивает и не принимает пароль в WhatsApp. Никому не отправляйте пароль. Platonus подключается только на сайте SIVA: Настройки → Platonus.",
			"SIVA never asks for or accepts a password over WhatsApp. Don't send your password to anyone. Platonus is connected only on the SIVA site: Settings → Platonus.")
		if SignupOn() && uid != 0 && platonusConnectOn() {
			reply += "\n\n" + tr(lang, "Сайтқа бір реттік сілтеме алу үшін «Platonus қосу» деп жазыңыз.", "Чтобы получить одноразовую ссылку на сайт, напишите «подключить Platonus».", "To get a one-time link to the site, write «connect Platonus».")
		}
		return text(reply)
	}
	if SignupOn() && s.Ready() {
		if replies, ok := handleSignupFlow(ctx, s, in, uid, chatHash, msg, lang); ok {
			return replies
		}
	}
	if replies, ok := handleAgentPrivate(ctx, s, in, uid, lang); ok {
		return replies
	}
	if replies, ok := publicExamScheduleReply(ctx, s, chatHash, sndHash, msg, lang, false); ok {
		return replies
	}
	if !features.Enabled("whatsapp_private") {
		return handlePublic(ctx, s, chatHash, sndHash, msg, lang)
	}
	if uid == 0 {
		ctx = privateActions(ctx, s, nil, in, lang)
		accountQ := msg
		if addressed, ok := Trigger(msg); ok {
			accountQ = addressed
		}
		if isLiteralVoice(accountQ) {
			return handlePublic(ctx, s, chatHash, sndHash, msg, lang)
		}
		if code, ok := NormalizeCode(accountQ); ok {
			return redeem(ctx, s, in.Chat, chatHash, code, lang)
		}
		if cmd, _ := ParseGroupCmd(accountQ); cmd != gtNone && !explicitVoice(accountQ) {
			return handlePublic(ctx, s, chatHash, sndHash, msg, lang)
		}
		if replies, ok := examCalcReply(ctx, chatHash, accountQ, lang); ok {
			return replies
		}
		if quizQuestion(accountQ) || quizFollowup(chatHash, accountQ) || in.Document != nil || func() bool { _, ok := quizPending(chatHash); return ok }() {
			if replies, ok := quizReply(ctx, s, nil, in, accountQ, lang); ok {
				return replies
			}
		}
		if ParseCommand(accountQ) != CmdNone || isGradeQuestion(accountQ) || GroupPersonal(accountQ) || anyOf(accountQ, "мәзір", "мазир", "меню", "menu", "байланыстыру", "подключить", "link") {
			if SignupOn() && s.Ready() {
				if replies, ok := handleSignup(ctx, s, in, chatHash, accountQ, lang, true); ok {
					return replies
				}
			}
			if ok, _ := allow(ctx, "wa:help:"+chatHash, 10, time.Hour); !ok {
				return nil
			}
			return text(linkHelp(lang, s))
		}
		return handlePublic(ctx, s, chatHash, sndHash, msg, lang)
	}
	u, blocked, err := loadUser(ctx, uid)
	if err != nil {
		log.Printf("wabot: user: %v", err)
		return nil
	}
	if u == nil {
		_ = Unlink(ctx, uid)
		return text(linkHelp(lang, s))
	}
	lang = DetectLang(msg, u.Lang) // the question's language; the account's for numbers and «иә»
	if blocked {
		return text(tr(lang, "Аккаунтыңыз әкімші шешімімен шектелген.", "Ваш аккаунт ограничен администратором.", "Your account is restricted by an administrator."))
	}
	ctx = privateActions(ctx, s, u, in, lang)
	if IsStop(msg) {
		if sole, err := onlyLoginIsWhatsApp(ctx, uid); err == nil && sole {
			return text(tr(lang, "WhatsApp қазір аккаунтқа кірудің жалғыз жолы: ажыратсаңыз, аккаунтқа кіре алмай қаласыз. Алдымен SIVA сайтында Telegram, email не Platonus қосыңыз.",
				"Сейчас WhatsApp единственный способ входа в аккаунт: если отвязать, вы потеряете доступ. Сначала добавьте на сайте SIVA Telegram, email или Platonus.",
				"WhatsApp is currently the only way to sign in to this account: unlinking would lock you out. First add Telegram, email or Platonus on the SIVA site."))
		}
		privateConversations.forget(chatHash)
		forgetAttachment(chatHash)
		forgetQuiz(chatHash)
		if err := Unlink(ctx, uid); err != nil {
			log.Printf("wabot: unlink: %v", err)
			return nil
		}
		return text(tr(lang, "WhatsApp SIVA аккаунтынан ажыратылды. Қайта қосу: SIVA → Баптаулар → «WhatsApp қосу».",
			"WhatsApp отвязан от аккаунта SIVA. Снова подключить: SIVA → Настройки → «Подключить WhatsApp».",
			"WhatsApp is unlinked from your SIVA account. To link again: SIVA → Settings → «Connect WhatsApp»."))
	}
	if ok, _ := allow(ctx, "wa:pm:"+chatHash, 30, time.Minute); !ok {
		return nil // flood
	}
	sess, err := loadSession(ctx, s, in.Chat, uid)
	if err != nil {
		log.Printf("wabot: session: %v", err)
	}
	if sess != nil && sess.Flow == "cert" {
		var replies []Reply
		var next *Session
		if sess.Step == "pick" && contractQuestion(msg) {
			replies, next = startCertForQuestion(ctx, u, lang, msg)
		} else {
			replies, next = stepCert(ctx, u, lang, sess, msg, s.Hash("chat", in.Chat))
		}
		if err := saveSession(ctx, s, in.Chat, uid, next); err != nil {
			log.Printf("wabot: save session: %v", err)
		}
		return replies
	}
	if state, waiting := quizPending(chatHash); (IsYes(msg) || IsNo(msg)) && !(waiting && state.first) {
		return text(tr(lang, "Қазір растауды күтіп тұрған өтініш жоқ. Бұрын жіберілген өтініштің жауабын қараңыз. Басқа әрекет үшін «мәзір» деп жазыңыз.", "Сейчас нет заявления, ожидающего подтверждения. Посмотрите ответ на уже отправленное заявление. Для другого действия напишите «меню».", "No application is waiting for confirmation now. Check the reply to the previous application. For another action, send «menu»."))
	}
	if TechProbe(msg) {
		return text(techDeflect(lang))
	}
	if Injection(msg) {
		abuse("injection", chatHash, chatHash, msg)
		if ok, _ := allow(ctx, "wa:refuse:"+chatHash, 2, time.Hour); !ok {
			return nil
		}
		return text(refusal(lang))
	}
	if cmd, _ := ParseGroupCmd(msg); cmd != gtNone && !explicitVoice(msg) {
		// a group-timetable command typed in a 1:1 chat: explain where it works, do not refuse it as personal data
		return text(groupTTInPrivate(lang))
	}
	if AsksContact(msg) || OthersData(msg) {
		abuse("contact", chatHash, chatHash, msg)
		return text(contactRefusal(lang))
	}
	if Abusive(msg) || ForeignLinks(msg) {
		abuse("abuse-or-link", chatHash, chatHash, msg)
		if ok, _ := allow(ctx, "wa:refuse:"+chatHash, 3, time.Hour); !ok {
			return nil
		}
		return text(refusal(lang))
	}
	if !isLiteralVoice(msg) && IsAdminHelp(msg) {
		return text(adminMenu(lang, false))
	}
	if !isLiteralVoice(msg) && IsMenu(msg) {
		return text(menu(lang)) // the linked account's numbered menu
	}
	if !explicitVoice(msg) && IsHelp(msg) {
		return text(helpMenu(lang))
	}
	if replies, ok := examCalcReply(ctx, chatHash, msg, lang); ok {
		return replies
	}
	if replies, ok := quizReply(ctx, s, u, in, msg, lang); ok {
		return replies
	}
	if !isLiteralVoice(msg) && (isGradeQuestion(msg) || gradeFollowup(msg, sess)) {
		replies, next := gradeReply(ctx, u, lang, msg, sess)
		if err := saveSession(ctx, s, in.Chat, uid, next); err != nil {
			log.Printf("wabot: grade session: %v", err)
		}
		return replies
	}
	command := ParseCommand(msg)
	if isLiteralVoice(msg) {
		command = CmdNone
	}
	switch command {
	case CmdToday:
		return text(timetable(ctx, u, lang, 0))
	case CmdTomorrow:
		return text(timetable(ctx, u, lang, 1))
	case CmdCert:
		replies, next := startCertForQuestion(ctx, u, lang, msg)
		if err := saveSession(ctx, s, in.Chat, uid, next); err != nil {
			log.Printf("wabot: save session: %v", err)
		}
		return replies
	}
	if ok, _ := allow(ctx, "wa:sd:"+sndHash, s.SenderDaily, 24*time.Hour); !ok {
		return text(tr(lang, "Бүгінгі сұрақ лимиті бітті. Мәзір: *мәзір*", "Лимит вопросов на сегодня исчерпан. Меню: *меню*", "Today's question limit is used up. Menu: *menu*"))
	}
	return answerAI(ctx, s, lang, chat.WAPrivate, msg, sndHash, false)
}

// handlePublic: a private chat while FEATURE_WHATSAPP_PRIVATE is off: general and SIVA help only, like a group but
// without the name; nothing personal, no linking, no tools.
func handlePublic(ctx context.Context, s Settings, chatHash, sndHash, msg, lang string) []Reply {
	if GroupChatter(msg) {
		return nil
	}
	if ok, _ := allow(ctx, "wa:pm:"+chatHash, 20, time.Minute); !ok {
		return nil
	}
	if !explicitVoice(msg) {
		if ok, _ := allow(ctx, "wa:dup:"+s.HashHex("dup", chatHash+"\x00"+strings.ToLower(strings.Join(strings.Fields(msg), " "))), 1, 10*time.Minute); !ok {
			return nil
		}
	}
	if len([]rune(msg)) > 8000 {
		return text(tr(lang, fmt.Sprintf("Сұрақ тым ұзын: ең көбі %d таңба.", 8000), fmt.Sprintf("Слишком длинный вопрос: максимум %d символов.", 8000), fmt.Sprintf("The question is too long: at most %d characters.", 8000)))
	}
	if TechProbe(msg) {
		return text(techDeflect(lang))
	}
	if Injection(msg) {
		abuse("injection", chatHash, chatHash, msg)
		if ok, _ := allow(ctx, "wa:refuse:"+chatHash, 2, time.Hour); !ok {
			return nil
		}
		return text(refusal(lang))
	}
	if cmd, _ := ParseGroupCmd(msg); cmd != gtNone && !explicitVoice(msg) {
		return text(groupTTInPrivate(lang))
	}
	if AsksContact(msg) || OthersData(msg) {
		abuse("contact", chatHash, chatHash, msg)
		return text(contactRefusal(lang))
	}
	if Abusive(msg) || ForeignLinks(msg) {
		abuse("abuse-or-link", chatHash, chatHash, msg)
		return text(refusal(lang))
	}
	if !explicitVoice(msg) && IsAdminHelp(msg) {
		return text(adminMenu(lang, false))
	}
	if !explicitVoice(msg) && IsHelp(msg) {
		return text(helpMenu(lang))
	}
	// a greeting with no «Сива» needed in a 1:1 chat: a warm hello, not the «coming soon» line
	if !explicitVoice(msg) && IsMenu(msg) && ParseCommand(msg) == CmdNone && !GroupPersonal(msg) {
		return text(publicHello(lang))
	}
	if replies, ok := examCalcReply(ctx, chatHash, msg, lang); ok {
		return replies
	}
	if !isLiteralVoice(msg) && (GroupPersonal(msg) || ParseCommand(msg) != CmdNone || IsStop(msg)) {
		return text(soonText(lang))
	}
	if ok, _ := allow(ctx, "wa:sd:"+sndHash, s.SenderDaily, 24*time.Hour); !ok {
		return nil
	}
	mode := chat.WAPublic
	if privateOn() {
		mode = chat.WAUnlinked
	}
	return answerAI(ctx, s, lang, mode, msg, sndHash, false)
}

// groupTTInPrivate: the group-timetable command belongs in a group chat.
func groupTTInPrivate(lang string) string {
	return tr(lang, "Бұл команда топта жұмыс істейді: мені WhatsApp тобына қосып, топ әкімшісі сол топта «Сива, кестені жазып тұр 06-057-25-02» деп жазсын.",
		"Эта команда работает в группе: добавьте меня в группу WhatsApp, и админ группы напишет там «Сива, пиши расписание 06-057-25-02».",
		"This command works in a group: add me to a WhatsApp group and a group admin writes there «Siva, post timetable 06-057-25-02».")
}

// publicHello: a 1:1 greeting while the account features are off.
func publicHello(lang string) string {
	if SignupOn() {
		return tr(lang, "Сәлем! Мен SIVA көмекшісімін. Жалпы сұрақ қоя беріңіз. Өз кестеңіз, квизіңіз не справка үшін аккаунт керек: «тіркелу» деп жазсаңыз, осында ашамын.",
			"Привет! Я помощник SIVA. Задавайте общие вопросы. Для своего расписания, квизов или справки нужен аккаунт: напишите «регистрация», и я открою его прямо здесь.",
			"Hi! I'm the SIVA assistant. Ask me general questions. For your own timetable, quizzes or certificates you need an account: write «sign up» and I will open one right here.")
	}
	if privateOn() {
		return tr(lang, "Сәлем! Мен SIVA көмекшісімін. Жалпы сұрақ қоя беріңіз. Өз кестеңіз, бағаңыз не справка үшін сайттан WhatsApp-ты байланыстыру кодын алыңыз: "+config.SiteURL()+"/settings?s=notify#wa-settings",
			"Привет! Я помощник SIVA. Задавайте общие вопросы. Для своего расписания, оценок или справки получите код подключения WhatsApp на сайте: "+config.SiteURL()+"/settings?s=notify#wa-settings",
			"Hi! I'm the SIVA assistant. Ask me general questions. For your timetable, grades or certificates, get a WhatsApp linking code on the site: "+config.SiteURL()+"/settings?s=notify#wa-settings")
	}
	return tr(lang, "Сәлем! Мен SIVA көмекшісімін. Оқу, грант, стипендия, Platonus, SIVA-ны қалай қолдану туралы сұрай беріңіз. Жеке деректер (кесте, баға, справка) WhatsApp-та жақында; әзірге сайтта: "+config.SiteURL(),
		"Привет! Я помощник SIVA. Спрашивайте про учёбу, гранты, стипендии, Platonus, как пользоваться SIVA. Личные данные (расписание, оценки, справки) в WhatsApp скоро; пока на сайте: "+config.SiteURL(),
		"Hi! I'm the SIVA assistant. Ask about study, grants, scholarships, Platonus, or how to use SIVA. Personal data (timetable, grades, certificates) is coming to WhatsApp soon; for now on the site: "+config.SiteURL())
}

func soonText(lang string) string {
	site := config.SiteURL()
	return tr(lang, "Жеке деректер (кесте, баға, справка) WhatsApp-та жақында болады. Әзірге SIVA сайтында қараңыз: "+site+"\nЖалпы сұрақ қоя беріңіз: оқу, грант, SIVA-ны қалай қолдану.",
		"Личные данные (расписание, оценки, справки) в WhatsApp появятся скоро. Пока смотрите на сайте SIVA: "+site+"\nОбщие вопросы задавайте: учёба, гранты, как пользоваться SIVA.",
		"Personal things (timetable, grades, certificates) are coming to WhatsApp soon. Meanwhile use the SIVA site: "+site+"\nAsk me general questions: study, grants, how to use SIVA.")
}

func redeem(ctx context.Context, s Settings, chat, chatHash, code, lang string) []Reply {
	if ok, _ := allow(ctx, "wa:redeem:"+chatHash, 5, 10*time.Minute); !ok {
		abuse("redeem-flood", chatHash, chatHash, code)
		return text(tr(lang, "Тым көп әрекет. 10 минуттан кейін қайталаңыз.", "Слишком много попыток. Повторите через 10 минут.", "Too many attempts. Try again in 10 minutes."))
	}
	uid, err := Redeem(ctx, s, code, chat)
	switch {
	case errors.Is(err, errCodeInvalid):
		return text(tr(lang, "Код жарамсыз немесе мерзімі өткен. SIVA-да жаңа код алыңыз (10 минут жарамды).",
			"Код неверный или истёк. Получите новый код в SIVA (действует 10 минут).",
			"The code is wrong or expired. Get a new one in SIVA (valid for 10 minutes)."))
	case errors.Is(err, errChatTaken):
		return text(tr(lang, "Бұл WhatsApp басқа SIVA аккаунтына байланған. Алдымен сол аккаунттан ажыратыңыз (*тоқтат*).",
			"Этот WhatsApp уже привязан к другому аккаунту SIVA. Сначала отвяжите его (*стоп*).",
			"This WhatsApp is linked to another SIVA account. Unlink it there first (*stop*)."))
	case err != nil:
		log.Printf("wabot: redeem: %v", err)
		return text(tr(lang, "Қате шықты, кейінірек қайталаңыз.", "Ошибка, повторите позже.", "Something went wrong, try again later."))
	}
	if u, _, err := loadUser(ctx, uid); err == nil && u != nil && (u.Lang == "kk" || u.Lang == "ru" || u.Lang == "en") {
		lang = u.Lang
	}
	return text(tr(lang, "Дайын: WhatsApp SIVA аккаунтыңызға байланды.\n\n", "Готово: WhatsApp привязан к вашему аккаунту SIVA.\n\n", "Done: WhatsApp is linked to your SIVA account.\n\n") + menu(lang))
}

// helpMenu is the deterministic commands menu, reflecting only the features that are on.
func helpMenu(lang string) string {
	site := config.SiteURL()
	var b strings.Builder
	b.WriteString(tr(lang, "*SIVA бот — не істей аламын*", "*Бот SIVA — что я умею*", "*SIVA bot — what I can do*"))
	b.WriteString(tr(lang, "\n\n*Жалпы сұрақтар.* Оқу, грант, стипендия, Platonus, справка, кесте туралы «қалай?» сұрақтарына жауап беремін.\nМысал: «Сива, справка қалай аламын?»",
		"\n\n*Общие вопросы.* Отвечаю про учёбу, гранты, стипендии, Platonus, справки, расписание.\nПример: «Сива, как получить справку?»",
		"\n\n*General questions.* I answer about study, grants, scholarships, Platonus, certificates, the timetable.\nExample: «Siva, how do I get a certificate?»"))
	if voiceReady() {
		b.WriteString(tr(lang, "\n\n*Тек дауыспен:* «Сива, гс1 <сұрақ>» — түсіндіріп жауап беру; «Сива, гс2 <мәтін>» — мәтінді ғана дыбыстау. «Дауыспен жауап бер: …» де жұмыс істейді.",
			"\n\n*Только голосом:* «Сива, гс1 <вопрос>» — ответ с объяснением; «Сива, гс2 <текст>» — озвучить без объяснений. Можно также «ответь голосом: …».",
			"\n\n*Voice only:* «Siva, gs1 <question>» explains the answer; «Siva, gs2 <text>» reads the text without explaining. «Reply with voice: …» also works."))
	}
	if features.Enabled("whatsapp") {
		b.WriteString(tr(lang, "\n\n*Топта кесте* (топ әкімшісі):\n• «Сива, кестені жазып тұр <топ коды>» — күнделікті кесте\n• «Сива, кестені тоқтат», «Сива, кесте баптауы»\n• «Сива, еске сал қос» / «өшір»",
			"\n\n*Расписание в группе* (админ группы):\n• «Сива, пиши расписание <код группы>» — ежедневно\n• «Сива, останови расписание», «Сива, настройки расписания»\n• «Сива, напоминания вкл» / «выкл»",
			"\n\n*Group timetable* (group admin):\n• «Siva, post timetable <group code>» — daily\n• «Siva, stop timetable», «Siva, timetable settings»\n• «Siva, reminders on» / «off»"))
	}
	if privateOn() {
		b.WriteString("\n\n" + accountHelp(lang))
	} else {
		b.WriteString(tr(lang, "\n\n*Жеке деректер* (кесте, баға, справка) WhatsApp-та жақында. Әзірге сайтта: "+site,
			"\n\n*Личные данные* (расписание, оценки, справки) в WhatsApp скоро. Пока на сайте: "+site,
			"\n\n*Personal data* (timetable, grades, certificates) is coming to WhatsApp soon. For now on the site: "+site))
	}
	return clipRunes(b.String(), MaxReply)
}

// adminMenu is the group-admin command reference (no kill switch: WA_PAUSED and the admin API stay server-side).
func adminMenu(lang string, inGroup bool) string {
	var b strings.Builder
	b.WriteString(tr(lang, "*Әкімші командалары* (топта):", "*Команды админа* (в группе):", "*Admin commands* (in a group):"))
	if features.Enabled("whatsapp") {
		b.WriteString(tr(lang, "\n• «Сива, кестені жазып тұр <топ коды>» — топ кестесін қосу\n• «Сива, кестені тоқтат» — тоқтату\n• «Сива, кесте баптауы» — күйі\n• «Сива, еске сал қос» / «Сива, еске сал өшір» — сабақ алдында еске салу",
			"\n• «Сива, пиши расписание <код группы>» — включить расписание\n• «Сива, останови расписание» — выключить\n• «Сива, настройки расписания» — статус\n• «Сива, напоминания вкл» / «выкл» — напоминания перед парой",
			"\n• «Siva, post timetable <group code>» — enable\n• «Siva, stop timetable» — disable\n• «Siva, timetable settings» — status\n• «Siva, reminders on» / «off» — before-class reminders"))
	}
	if !inGroup {
		b.WriteString(tr(lang, "\n\nБұл командалар тек сіз әкімші болған топта жұмыс істейді.", "\n\nЭти команды работают только в группе, где вы админ.", "\n\nThese commands work only in a group where you are an admin."))
	}
	b.WriteString(tr(lang, "\n\nБотты толық тоқтату — SIVA әкімшісінен.", "\n\nПолная остановка бота — у администратора SIVA.", "\n\nStopping the bot entirely — from the SIVA administrator."))
	return clipRunes(b.String(), MaxReply)
}
