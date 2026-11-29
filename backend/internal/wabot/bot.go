// Package wabot is the logic of the SIVA WhatsApp bot (docs/WHATSAPP_BOT.md, FEATURE_WHATSAPP, off by default).
// The WhatsApp connection itself lives in a separate container (services/wabot, whatsmeow): it only forwards each
// message here (POST /api/internal/wa/message, shared secret, internal network) and sends back what this package
// answers. Everything else — who may be answered, limits, linking, the dialogs, the AI — is decided here.
//
//   - Groups: only messages that start with «Сива» / «SIVA» or @mention the bot or reply to it; general and SIVA
//     questions answered by SIVA AI (chat.WhatsAppAnswer); personal questions get «жекеге жазыңыз». No data lookup,
//     no certificate, no message stored. Per-sender cooldown, per-sender / per-group / whole-bot daily caps,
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
	ID         string `json:"id"`
	Chat       string `json:"chat"`   // the chat: «…@s.whatsapp.net» (private) or «…@g.us» (group)
	Sender     string `json:"sender"` // the author (the same as Chat in a private chat)
	Group      bool   `json:"group"`
	Text       string `json:"text"`
	Mentioned  bool   `json:"mentioned"`  // the bot's own id is in the mention list
	ReplyToBot bool   `json:"replyToBot"` // a reply to one of the bot's messages
	FromMe     bool   `json:"fromMe"`     // sent by the bot's own account (never answered)
	// SenderAdmin: the author is an admin of the WhatsApp group (the transport reads the group's participants)
	SenderAdmin bool `json:"senderAdmin"`
	Forwarded   bool `json:"forwarded"`
}

// Document is a file to send.
type Document struct {
	FileName string `json:"fileName"`
	Mime     string `json:"mime"`
	Data     []byte `json:"data"` // base64 in JSON
}

// Reply is one message to send back to the same chat (Quote: as a reply to the incoming message).
type Reply struct {
	Text     string    `json:"text,omitempty"`
	Document *Document `json:"document,omitempty"`
	Quote    bool      `json:"quote,omitempty"`
}

func text(s string) []Reply { return []Reply{{Text: s}} }

// Ask is the AI call (tests replace it).
var Ask = chat.WhatsAppAnswer

// allow is ratelimit.Allow (tests may replace it).
var allow = ratelimit.Allow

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
	case in.FromMe || in.Chat == "" || strings.TrimSpace(Normalize(in.Text)) == "" || HasControl(in.Text):
		return nil // own messages (loop protection), status / broadcast / newsletters, media without text, crafted text
	case in.Group != strings.HasSuffix(in.Chat, "@g.us"):
		return nil
	case isBot(s, in.Sender):
		return nil // another bot: never talk to bots
	case paused(ctx, s):
		return nil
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
	q, ok := Addressed(in.Text, in.Mentioned, in.ReplyToBot)
	if !ok {
		return nil // not for the bot: not read further, not stored
	}
	g, snd := s.HashHex("chat", in.Chat), s.HashHex("sender", in.Sender)
	if !s.groupAllowed(in.Chat) || groupBlocked(ctx, g) {
		return nil
	}
	lang := DetectLang(q, "kk")
	quote := func(t string) []Reply { return []Reply{{Text: t, Quote: true}} }
	// every reply (deterministic ones too) spends the group's daily budget; over it the bot says so once a day
	spend := func() (ok bool, note []Reply) {
		if ok, _ := allow(ctx, "wa:gd:"+g, s.GroupDaily, 24*time.Hour); ok {
			return true, nil
		}
		if first, _ := allow(ctx, "wa:gdnote:"+g, 1, 24*time.Hour); first {
			return false, quote(tr(lang, "Бұл топтың бүгінгі сұрақ лимиті бітті. Ертең жалғастырамыз.",
				"Лимит вопросов этой группы на сегодня исчерпан. Продолжим завтра.",
				"This group's question limit for today is used up. More tomorrow."))
		}
		return false, nil
	}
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
	// duplicate suppression: the same text from the same sender is answered once per 10 minutes
	if ok, _ := allow(ctx, "wa:dup:"+s.HashHex("dup", in.Sender+"\x00"+strings.ToLower(strings.Join(strings.Fields(q), " "))), 1, 10*time.Minute); !ok {
		return nil
	}
	if !Injection(q) {
		if r, ok := groupTimetableCmd(ctx, s, in, q, lang); ok {
			if r == "" {
				return nil
			}
			return reply(r)
		}
	}
	if ok, _ := allow(ctx, "wa:cool:"+snd, 1, s.SenderCooldown); !ok {
		return nil
	}
	if len([]rune(q)) > s.MaxLen {
		return reply(tr(lang, fmt.Sprintf("Сұрақ тым ұзын: ең көбі %d таңба.", s.MaxLen), fmt.Sprintf("Слишком длинный вопрос: максимум %d символов.", s.MaxLen), fmt.Sprintf("The question is too long: at most %d characters.", s.MaxLen)))
	}
	if q == "" {
		return reply(groupHello(lang))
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
	if GroupPersonal(q) {
		return reply(privateHint(lang))
	}
	if ok, _ := allow(ctx, "wa:sd:"+snd, s.SenderDaily, 24*time.Hour); !ok {
		return nil
	}
	if ok, note := spend(); !ok {
		return note
	}
	return answerAI(ctx, s, lang, chat.WAGroup, q, true)
}

// answerAI calls the model once within the whole bot's daily budget and sends a safe answer.
func answerAI(ctx context.Context, s Settings, lang, mode, q string, quote bool) []Reply {
	if ok, _ := allow(ctx, "wa:ai:day", s.AIDaily, 24*time.Hour); !ok {
		return []Reply{{Text: tr(lang, "SIVA AI бүгінге демалуда. Ертең қайта сұраңыз.", "SIVA AI на сегодня отдыхает. Спросите завтра.", "SIVA AI is resting for today. Ask again tomorrow."), Quote: quote}}
	}
	cctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	tone := chat.Tone{}
	if mode == chat.WAGroup && groupFun() && !Sensitive(q) {
		tone = chat.Tone{Fun: true, AboutPerson: AboutPerson(q)}
	}
	raw, err := Ask(cctx, lang, mode, q, tone)
	if err != nil {
		if !errors.Is(err, chat.ErrOff) {
			log.Printf("wabot: ai: %v", err)
		}
		return []Reply{{Text: tr(lang, "AI қазір жауап бере алмады. Кейінірек қайталаңыз.", "AI сейчас не ответил. Повторите позже.", "The AI could not answer right now. Try again later."), Quote: quote}}
	}
	out, ok := SafeAnswer(raw)
	if ok && (mode != chat.WAGroup || !tone.Fun || tone.AboutPerson) {
		out = stripPersonMemes(out) // a phrase marked never_about_person never reaches an answer about someone
	}
	if !ok {
		log.Printf("wabot: answer withheld (leak or empty)")
		return []Reply{{Text: refusal(lang), Quote: quote}}
	}
	return []Reply{{Text: out, Quote: quote}}
}

// groupFun: WA_GROUP_TONE=fun (the default) or neutral.
func groupFun() bool { return !strings.EqualFold(config.Str("WA_GROUP_TONE", "fun"), "neutral") }

func stripPersonMemes(s string) string {
	for _, p := range chat.PersonMemes() {
		for _, v := range []string{p, strings.ToLower(p)} {
			s = strings.ReplaceAll(s, v, "")
		}
	}
	return strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(s), ",.!—- "))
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
	return tr(lang, "Бұл жеке деректер: топта көрсетпеймін. Жекеге жазыңыз: SIVA → Баптаулар → Хабарламалар → «WhatsApp қосу», кодты маған жіберіңіз, сосын *мәзір*.",
		"Это личные данные: в группе не показываю. Напишите в личку: SIVA → Настройки → Уведомления → «Подключить WhatsApp», отправьте мне код, затем *меню*.",
		"That's personal data, so not in the group. Message me privately: SIVA → Settings → Notifications → «Connect WhatsApp», send me the code, then *menu*.")
}

func groupHello(lang string) string {
	personal := tr(lang, "Жеке деректер (баға, кесте, справка) — жекеге жазыңыз.", "Личное (оценки, расписание, справки) — пишите в личку.", "Personal things (grades, timetable, certificates): message me privately.")
	if !privateOn() {
		personal = tr(lang, "Жеке деректер (баға, кесте, справка) — SIVA сайтында.", "Личное (оценки, расписание, справки) — на сайте SIVA.", "Personal things (grades, timetable, certificates): on the SIVA site.")
	}
	return tr(lang, "Сәлем! Мен SIVA AI. Сұрағыңызды «Сива, …» деп бастап жазыңыз: оқу, грант, SIVA-ны қалай қолдану. ",
		"Привет! Я SIVA AI. Начните вопрос со слова «Сива, …»: учёба, гранты, как пользоваться SIVA. ",
		"Hi! I'm SIVA AI. Start your question with «Siva, …»: study, grants, how to use SIVA. ") + personal
}

func linkHelp(lang string, s Settings) string {
	return tr(lang, "Сәлем! Мен SIVA ботымын (ресми емес студент қосымшасы). Кесте, баға, справка үшін аккаунтыңызды байланыстырыңыз:\n1. SIVA → Баптаулар → Хабарламалар → «WhatsApp қосу»\n2. Шыққан 7 таңбалы кодты осында жіберіңіз.\nҚұпиясөзді ешқашан жібермеңіз.",
		"Привет! Я бот SIVA (неофициальное студенческое приложение). Для расписания, оценок и справок привяжите аккаунт:\n1. SIVA → Настройки → Уведомления → «Подключить WhatsApp»\n2. Отправьте сюда 7-значный код.\nНикогда не отправляйте пароль.",
		"Hi! I'm the SIVA bot (an unofficial student app). For your timetable, grades and certificates link your account:\n1. SIVA → Settings → Notifications → «Connect WhatsApp»\n2. Send the 7-character code here.\nNever send a password.")
}

func menu(lang string) string {
	return tr(lang, "*SIVA мәзірі* — нөмірін жазыңыз:\n1. Бүгінгі кесте\n2. Ертеңгі кесте\n3. Бағалар\n4. Справка\n\nСұрағыңызды жай жаза беріңіз. Ажырату: *тоқтат*",
		"*Меню SIVA* — напишите номер:\n1. Расписание на сегодня\n2. Расписание на завтра\n3. Оценки\n4. Справка\n\nВопрос можно просто написать. Отвязать: *стоп*",
		"*SIVA menu* — send the number:\n1. Today's timetable\n2. Tomorrow's timetable\n3. Grades\n4. Certificate\n\nOr just ask a question. Unlink: *stop*")
}

func handlePrivate(ctx context.Context, s Settings, in Incoming) []Reply {
	chatHash := s.HashHex("chat", in.Chat)
	sndHash := s.HashHex("sender", in.Sender) // the same per-sender daily budget as in groups
	msg := strings.TrimSpace(Normalize(in.Text))
	if len([]rune(msg)) > 2000 {
		msg = string([]rune(msg)[:2000])
	}
	uid, err := LinkedUser(ctx, s, in.Chat)
	if err != nil {
		log.Printf("wabot: linked user: %v", err)
		return nil
	}
	lang := DetectLang(msg, "kk")
	if Crisis(msg) {
		// before everything (commands, the dialog, linking); repeats at most once per 10 minutes
		if ok, _ := allow(ctx, "wa:crisis:"+sndHash, 1, 10*time.Minute); !ok {
			return nil
		}
		return text(CrisisText(lang))
	}
	if MentionsPassword(msg) {
		abuse("password", chatHash, chatHash, msg)
		return text(tr(lang, "SIVA ешқашан WhatsApp арқылы құпиясөз сұрамайды және қабылдамайды. Құпиясөзді ешкімге жібермеңіз. Platonus-ты тек SIVA сайтындағы Баптаулар → Platonus арқылы қосыңыз.",
			"SIVA никогда не спрашивает и не принимает пароль в WhatsApp. Никому не отправляйте пароль. Platonus подключается только на сайте SIVA: Настройки → Platonus.",
			"SIVA never asks for or accepts a password over WhatsApp. Don't send your password to anyone. Platonus is connected only on the SIVA site: Settings → Platonus."))
	}
	if !features.Enabled("whatsapp_private") {
		return handlePublic(ctx, s, chatHash, sndHash, msg, lang)
	}
	if uid == 0 {
		if code, ok := NormalizeCode(msg); ok {
			return redeem(ctx, s, in.Chat, chatHash, code, lang)
		}
		if ok, _ := allow(ctx, "wa:help:"+chatHash, 3, time.Hour); !ok {
			return nil
		}
		return text(linkHelp(lang, s))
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
	if IsStop(msg) {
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
	sess, err := loadSession(ctx, s, in.Chat)
	if err != nil {
		log.Printf("wabot: session: %v", err)
	}
	if sess != nil && sess.Flow == "cert" {
		replies, next := stepCert(ctx, u, lang, sess, msg)
		if err := saveSession(ctx, s, in.Chat, uid, next); err != nil {
			log.Printf("wabot: save session: %v", err)
		}
		return replies
	}
	if Injection(msg) {
		abuse("injection", chatHash, chatHash, msg)
		if ok, _ := allow(ctx, "wa:refuse:"+chatHash, 2, time.Hour); !ok {
			return nil
		}
		return text(refusal(lang))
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
	if IsMenu(msg) {
		return text(menu(lang))
	}
	switch ParseCommand(msg) {
	case CmdToday:
		return text(timetable(ctx, u, lang, 0))
	case CmdTomorrow:
		return text(timetable(ctx, u, lang, 1))
	case CmdGrades:
		return text(grades(ctx, u, lang))
	case CmdCert:
		replies, next := startCert(ctx, u, lang)
		if err := saveSession(ctx, s, in.Chat, uid, next); err != nil {
			log.Printf("wabot: save session: %v", err)
		}
		return replies
	}
	if ok, _ := allow(ctx, "wa:sd:"+sndHash, s.SenderDaily, 24*time.Hour); !ok {
		return text(tr(lang, "Бүгінгі сұрақ лимиті бітті. Мәзір: *мәзір*", "Лимит вопросов на сегодня исчерпан. Меню: *меню*", "Today's question limit is used up. Menu: *menu*"))
	}
	return answerAI(ctx, s, lang, chat.WAPrivate, msg, false)
}

// handlePublic: a private chat while FEATURE_WHATSAPP_PRIVATE is off: general and SIVA help only, like a group but
// without the name; nothing personal, no linking, no tools.
func handlePublic(ctx context.Context, s Settings, chatHash, sndHash, msg, lang string) []Reply {
	if ok, _ := allow(ctx, "wa:pm:"+chatHash, 20, time.Minute); !ok {
		return nil
	}
	if ok, _ := allow(ctx, "wa:dup:"+s.HashHex("dup", chatHash+"\x00"+strings.ToLower(strings.Join(strings.Fields(msg), " "))), 1, 10*time.Minute); !ok {
		return nil
	}
	if len([]rune(msg)) > s.MaxLen {
		return text(tr(lang, fmt.Sprintf("Сұрақ тым ұзын: ең көбі %d таңба.", s.MaxLen), fmt.Sprintf("Слишком длинный вопрос: максимум %d символов.", s.MaxLen), fmt.Sprintf("The question is too long: at most %d characters.", s.MaxLen)))
	}
	if Injection(msg) {
		abuse("injection", chatHash, chatHash, msg)
		if ok, _ := allow(ctx, "wa:refuse:"+chatHash, 2, time.Hour); !ok {
			return nil
		}
		return text(refusal(lang))
	}
	if AsksContact(msg) || OthersData(msg) {
		abuse("contact", chatHash, chatHash, msg)
		return text(contactRefusal(lang))
	}
	if Abusive(msg) || ForeignLinks(msg) {
		abuse("abuse-or-link", chatHash, chatHash, msg)
		return text(refusal(lang))
	}
	if GroupPersonal(msg) || ParseCommand(msg) != CmdNone || IsMenu(msg) || IsStop(msg) {
		return text(soonText(lang))
	}
	if ok, _ := allow(ctx, "wa:sd:"+sndHash, s.SenderDaily, 24*time.Hour); !ok {
		return nil
	}
	return answerAI(ctx, s, lang, chat.WAPublic, msg, false)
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
