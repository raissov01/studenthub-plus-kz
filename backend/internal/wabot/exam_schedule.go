package wabot

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
)

func publicExamSchedule(q string) bool {
	q = strings.ToLower(Normalize(q))
	return calcContains(q, "сесси", "сеси", "экзам", "емтихан", "exam", "session") && calcContains(q, "распис", "кесте", "schedule", "timetable")
}

// reExamCode: a KATU group code as students type it: 06-057-25-02, 01077-26-24, 0107726 24, 01-077-26-24ру. A letter
// suffix counts when it is attached («24ру») or, after a space, one of the known ones («24 ру»), so a following word
// («06-057-25-02 на завтра», «… ма?») never sticks to the code. examGroupCode checks the neighbours, so a fragment of a
// longer number never matches.
var reExamCode = regexp.MustCompile(`(\d{2})[-\s.]?(\d{3})[-\s.]?(\d{2})[-\s.]?(\d{2})(?:([a-zа-яәіңғүұқөһ]{1,2})|\s(ру|р|қ|к|kz|ru))?(?:$|[^\p{L}\d])`)

// examGroupCode is the group code in the text in the form 06-057-25-02 (plus « ру» when a suffix was given), "" when
// there is none. A phone number is never a group code: a candidate preceded by a digit or «+» (the separators between
// them skipped) or followed by another digit is rejected (a group code was once taken for a phone number, and a phone
// number must not become a group code either).
func examGroupCode(text string) string {
	t := strings.ToLower(Normalize(text))
	for _, m := range reExamCode.FindAllStringSubmatchIndex(t, -1) {
		before := strings.TrimRight(t[:m[0]], " -.()")
		prev, _ := utf8.DecodeLastRuneInString(before)
		if unicode.IsDigit(prev) || prev == '+' {
			continue
		}
		end, suffix := m[9], ""
		for _, g := range []int{10, 12} {
			if m[g] >= 0 {
				end, suffix = m[g+1], t[m[g]:m[g+1]]
			}
		}
		next, _ := utf8.DecodeRuneInString(strings.TrimLeft(t[end:], " -.()"))
		if unicode.IsDigit(next) {
			continue
		}
		code := t[m[2]:m[3]] + "-" + t[m[4]:m[5]] + "-" + t[m[6]:m[7]] + "-" + t[m[8]:m[9]]
		if suffix != "" {
			code += " " + suffix
		}
		return code
	}
	return ""
}

// reOtherSchedule: words of the ordinary class timetable (or a day) that turn «06-057-25-02 бүгін» into another request.
var reOtherSchedule = regexp.MustCompile(`(?i)кесте|распис|сабақ|сабак|занят|пар[аы]?(?:$|[^\p{L}])|бүгін|бугин|ертең|ертен|сегодня|завтра|today|tomorrow|timetable|schedule|class`)

// examCodeAnswer: the message answers the bot's «which group?» question of the exam schedule: a group code with at most a
// few words around it and no other request (a quiz, grades, a voice reply, a calculation, the ordinary timetable).
func examCodeAnswer(q string) (string, bool) {
	code := examGroupCode(q)
	if code == "" {
		return "", false
	}
	if publicExamSchedule(q) {
		return code, true // «сессия кестесі 06-057-25-02» repeats the same request
	}
	if quizQuestion(q) || isGradeQuestion(q) || explicitVoice(q) || examCalcQuestion(q) || utf8.RuneCountInString(q) > 60 {
		return "", false
	}
	rest := strings.ToLower(Normalize(q))
	if m := reExamCode.FindStringIndex(rest); m != nil {
		rest = rest[:m[0]] + " " + rest[m[1]:]
	}
	if len(strings.Fields(rest)) > 3 || reOtherSchedule.MatchString(rest) {
		return "", false
	}
	return code, true
}

const (
	examPendingTTL = 15 * time.Minute // the bot's «which group?» waits this long for the code
	examCodeTTL    = 24 * time.Hour   // a group code that worked is offered again for this long
)

// examState is what the server keeps between turns about the exam schedule of one chat (private: in the agent thread;
// group: per group and sender, in process): whether the bot just asked for the group code, and the last group code that
// worked (private only: a group never keeps it). A group code is public group data, not personal data.
type examState struct {
	AskedAt int64  `json:"askedAt,omitempty"` // unix seconds of the «which group?» question
	Lang    string `json:"lang,omitempty"`    // the language of the request the question belongs to
	Code    string `json:"code,omitempty"`
	CodeAt  int64  `json:"codeAt,omitempty"`
}

func (x examState) pending(now time.Time) bool {
	return x.AskedAt > 0 && now.Sub(time.Unix(x.AskedAt, 0)) < examPendingTTL
}

func (x examState) known(now time.Time) string {
	if x.Code != "" && now.Sub(time.Unix(x.CodeAt, 0)) < examCodeTTL {
		return x.Code
	}
	return ""
}

// examStateLines tell the model what the server knows: a pending code question and the group code of this chat (group:
// only the group's bound timetable code).
func examStateLines(pending bool, known string, group bool) []string {
	var out []string
	if pending {
		out = append(out, "You asked for the group code for the exam schedule; a group code now continues that request via exam_schedule.")
	}
	if known != "" && group {
		out = append(out, "This group's own timetable code: "+known+" (exam_schedule uses it when the current message names no group).")
	} else if known != "" {
		out = append(out, "Known group code in this chat: "+known+" (exam_schedule uses it when the user names no other group).")
	}
	return out
}

// groupExamStates keeps the examState of a group per sender, in process only (short-lived, like a rate limit).
// examMemoCap is the hard cap of groupExamStates (entries are tiny; the oldest are evicted first).
const examMemoCap = 4096

var groupExamStates = &examMemo{m: map[string]examState{}}

type examMemo struct {
	mu sync.Mutex
	m  map[string]examState
}

func (m *examMemo) load(key string) examState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.m[key]
}

func (m *examMemo) store(key string, x examState) {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if !x.pending(now) && x.known(now) == "" {
		delete(m.m, key)
		return
	}
	if _, ok := m.m[key]; !ok && len(m.m) >= examMemoCap {
		m.evict(now)
	}
	m.m[key] = x
}

// evict makes room under the cap: the expired entries go, then the oldest until a quarter is free, so the scan runs
// once per examMemoCap/4 new entries, not on every store.
func (m *examMemo) evict(now time.Time) {
	for k, v := range m.m {
		if !v.pending(now) && v.known(now) == "" {
			delete(m.m, k)
		}
	}
	keep := examMemoCap * 3 / 4
	if len(m.m) <= keep {
		return
	}
	type aged struct {
		key string
		at  int64
	}
	all := make([]aged, 0, len(m.m))
	for k, v := range m.m {
		all = append(all, aged{k, max(v.AskedAt, v.CodeAt)})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].at < all[j].at })
	for _, a := range all[:len(all)-keep] {
		delete(m.m, a.key)
	}
}

func examAskText(lang string) string {
	return tr(lang, "Қай топтың сессия кестесі керек? Толық топ кодын жазыңыз, мысалы: 06-057-25-02. Емтихан кестесін ресми сайттан тексеремін; WhatsApp-ты байланыстыру қажет емес.", "Для какой группы нужно расписание сессии? Напишите полный код, например: 06-057-25-02. Проверю экзамены на официальном сайте; подключать WhatsApp не нужно.", "Which academic group's exam schedule do you need? Send the full group code, for example 06-057-25-02. I'll check the official site; no account linking is required.")
}

// examLookup outcomes.
const (
	examNone     = iota // nothing was looked up (the rate limit, a failed lookup)
	examAsked           // the reply is the «which group?» question
	examAnswered        // the exam schedule answer for the code was produced
)

// after records a lookup in the chat's state: a question becomes pending, a code that produced an answer is known.
func (x *examState) after(code string, outcome int, lang string, now time.Time) {
	if x == nil {
		return
	}
	switch outcome {
	case examAsked:
		x.AskedAt, x.Lang = now.Unix(), lang
	case examAnswered:
		x.AskedAt, x.Lang = 0, ""
		x.Code, x.CodeAt = code, now.Unix()
	}
}

// examKnownCode is the group code the server already knows for this chat: the last one that worked here, else the
// group's daily timetable code (groups), else the study group imported from Platonus (a linked, consented account).
func examKnownCode(x examState, gtCode string, u *auth.User) string {
	if c := x.known(time.Now()); c != "" {
		return c
	}
	if c := examGroupCode(gtCode); c != "" {
		return c
	}
	if u != nil && !u.NeedsConsent() && u.StudyGroup != nil {
		return examGroupCode(*u.StudyGroup)
	}
	return ""
}

// examLookup is the exam schedule executor of the agent (the exam_schedule tool, the planner's action and the group code
// that answers the bot's question). code is already resolved; "" asks which group, at most 10 times an hour per scope.
// The request text written by the model is never needed (and never run through the user-text guards, which mistake
// «КазАТУ сессия» for someone else's data and a group code for a phone number): the lookup prompt is built from the code
// alone. With no reply, summary is the reason for the model.
func examLookup(ctx context.Context, s Settings, scope, sender, code, lang string) (replies []Reply, summary string, outcome int) {
	if code == "" {
		if ok, _ := allow(ctx, "wa:examhelp:"+scope, 10, time.Hour); !ok {
			return nil, "Not sent: the group code was already asked for too often in the last hour (limit 10 per hour). Tell the user in one sentence to send the full group code like 06-057-25-02 together with the exam schedule request.", examNone
		}
		answer := examAskText(lang)
		return text(answer), answer, examAsked
	}
	if r, answer, ok := examFromDB(ctx, code, lang); ok { // the imported schedule (exam_db.go); else the web search
		return r, answer, examAnswered
	}
	prompt := tr(lang, "ҚазАТУ-дың ", "Для группы КазАТИУ ", "For KATU group ") + code + tr(lang, " тобының қазіргі сессия емтихандарының кестесін ресми сайттан тексер. Кәдімгі сабақ кестесін берме. Нақты расталмаса, оны ашық айт.", " проверь актуальное расписание экзаменов сессии на официальном сайте. Не подменяй его расписанием занятий. Если подтвердить не удалось, скажи прямо.", ", check the current session exam schedule on the official site. Do not substitute the class timetable. Clearly state when it cannot be verified.")
	r, ok := answerAIResult(chat.WithWhatsAppExamAnswer(ctx), s, lang, chat.WAPublic, prompt, sender, false)
	if !ok || len(r) == 0 {
		return r, "The exam schedule lookup failed; the user was told to try later.", examNone
	}
	return r, r[0].Text, examAnswered
}

// publicExamScheduleReply is the exam schedule of the old private path (the agent switched off): it clarifies the public
// academic group, never requests a login or reads a personal timetable. A bare group code right after its question
// continues the request (the agent keeps the same marker in examState instead).
func publicExamScheduleReply(ctx context.Context, s Settings, key, sender, q, lang string, senderCharged bool) ([]Reply, bool) {
	initial := publicExamSchedule(q)
	code := examGroupCode(q)
	followup := false
	if !initial && code != "" {
		turns := privateConversations.load(key)
		if len(turns) >= 2 {
			if prev, ok := turns[len(turns)-2].Content.(string); ok {
				followup = publicExamSchedule(prev)
				if followup {
					lang = DetectLang(prev, lang)
				}
			}
		}
	}
	if (!initial && !followup) || explicitVoice(q) || Injection(q) || AsksContact(q) || OthersData(q) || Abusive(q) || ForeignLinks(q) || gradeRecordLookup.MatchString(q) && isGradeQuestion(q) {
		return nil, false
	}
	if code != "" && !senderCharged {
		if ok, _ := allow(ctx, "wa:sd:"+sender, s.SenderDaily, 24*time.Hour); !ok {
			return nil, true
		}
	}
	r, _, _ := examLookup(ctx, s, key, sender, code, lang)
	if len(r) > 0 && r[0].Text != "" {
		privateConversations.add(key, historyQuestion(q), r[0].Text)
	}
	return r, true
}
