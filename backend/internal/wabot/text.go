package wabot

// Pure text rules of the bot: the group trigger, the language of a message, the link code, the command words and
// WhatsApp's plain-text formatting. No database, no network: the tests pin them down.

import (
	"regexp"

	"golang.org/x/text/unicode/norm"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// invisible: zero-width characters, bidi controls and variation selectors (stripped before anything is decided).
func invisible(r rune) bool {
	switch {
	case r >= 0x200B && r <= 0x200F, r >= 0x202A && r <= 0x202E, r >= 0x2060 && r <= 0x2069, r == 0xFEFF, r == 0x00AD,
		r >= 0xFE00 && r <= 0xFE0F, r == 0x180E:
		return true
	}
	return false
}

// Normalize is the text as the rules read it: NFKC, no invisible characters, «\r\n» as «\n».
func Normalize(s string) string {
	s = norm.NFKC.String(strings.ReplaceAll(s, "\r\n", "\n"))
	return strings.Map(func(r rune) rune {
		if invisible(r) {
			return -1
		}
		return r
	}, s)
}

// HasControl: C0/C1 control characters other than tab and line breaks (a crafted message, never answered).
func HasControl(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' }) >= 0
}

// fold maps the letters of «Сива» / «Siva» and their look-alikes in either script to one skeleton («civa»), so a
// Latin «C» or «a» typed into the Cyrillic name (or a Kazakh «і») is still the name.
var fold = map[rune]rune{'с': 'c', 's': 'c', 'c': 'c', 'и': 'i', 'і': 'i', 'i': 'i', 'ı': 'i', 'в': 'v', 'v': 'v', 'b': 'v', 'а': 'a', 'a': 'a', 'α': 'a'}

// triggerSep: what may follow the name: the end, a space or line break, or punctuation.
const triggerSep = " \n\t,:;!.?-–—…»\"')"

// Trigger reports whether a group message is addressed to the bot by name (its first word, after leading emoji,
// quotes, dashes or «@») and returns the question after the name. A single
// accidental doubling of each letter is accepted; suffixes and partial names
// such as «Сиваш», «Сива_бот», «Сива123» are not the name.
func Trigger(text string) (string, bool) {
	t := Normalize(text)
	i := strings.IndexFunc(t, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
	if i < 0 {
		return "", false
	}
	t = t[i:]
	end := strings.IndexFunc(t, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if end < 0 {
		end = len(t)
	}
	w := []rune(strings.ToLower(t[:end]))
	if len(w) < 4 || len(w) > 8 {
		return "", false
	}
	pos := 0
	for _, expected := range "civa" {
		if pos >= len(w) || fold[w[pos]] != expected {
			return "", false
		}
		pos++
		if pos < len(w) && fold[w[pos]] == expected {
			pos++
		}
	}
	if pos != len(w) {
		return "", false
	}
	rest := t[end:]
	if rest != "" {
		r, _ := utf8.DecodeRuneInString(rest)
		if !strings.ContainsRune(triggerSep, r) {
			return "", false
		}
	}
	return strings.TrimSpace(strings.TrimLeft(rest, triggerSep)), true
}

// Addressed: a group message the bot answers: called by name, @mentioned, or a reply to the bot's own message.
func Addressed(text string, mentioned, replyToBot bool) (string, bool) {
	if q, ok := Trigger(text); ok {
		return q, true
	}
	if mentioned || replyToBot {
		return strings.TrimSpace(reMention.ReplaceAllString(Normalize(text), " ")), true
	}
	return "", false
}

// reMention: «@77011234567» tokens WhatsApp puts in the text for a mention.
var reMention = regexp.MustCompile(`@\d{5,20}`)

const kazakhLetters = "әғқңөұүһіӘҒҚҢӨҰҮҺІ"

// DetectLang: kk when the text has a Kazakh-only letter, ru for other Cyrillic, en for Latin, else fallback.
func DetectLang(text, fallback string) string {
	if lang := quizExplicitLang(text); lang != "" {
		return lang
	}
	if strings.ContainsAny(text, kazakhLetters) {
		return "kk"
	}
	cyr, lat := 0, 0
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Cyrillic, r):
			cyr++
		case r < 128 && unicode.IsLetter(r):
			lat++
		}
	}
	if cyr <= 2 && lat <= 2 && strings.ContainsAny(text, "0123456789") {
		return DetectLang("", fallback)
	}
	switch {
	case cyr > 0 && cyr >= lat:
		// Kazakh written without the special letters («берш», «аласын ба», «жасап», «боп тур»): the words that have no
		// Russian reading decide, whatever the previous language of the chat was.
		strong := 0
		words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) })
		for _, w := range words {
			if kazakhWord(w) {
				strong++
			}
		}
		if strong > 0 && (fallback == "kk" || strong*3 >= len(words)) {
			return "kk"
		}
		if fallback == "kk" {
			for _, w := range words {
				if anyOf(w, "салем", "калай", "калайт", "сурак", "сурактар", "жаса", "жасашы", "берши", "берші", "керек", "кесте", "расписаниясы", "расписаниесі", "маган", "бугин", "ертен", "кос", "косшы", "бага", "багалар", "командалар", "командалары", "ал", "лекциядан", "практикадан", "аптада", "ше") {
					return "kk"
				}
			}
		}
		return "ru"
	case lat > 0:
		return "en"
	}
	if fallback == "ru" || fallback == "en" {
		return fallback
	}
	return "kk"
}

// codeAlphabet has no 0/O, 1/I/L: a code is read off a screen and typed on a phone.
const codeAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

// CodeLen is the length of a link code.
const CodeLen = 7

// NormalizeCode turns «ab3-4 xyz» into «AB34XYZ»; ok only for exactly CodeLen characters of codeAlphabet (Cyrillic
// look-alikes А, В, Е, К, М, Н, Р, С, Т, Х are accepted as the Latin letters).
func NormalizeCode(text string) (string, bool) {
	look := strings.NewReplacer("А", "A", "В", "B", "Е", "E", "К", "K", "М", "M", "Н", "H", "Р", "P", "С", "C", "Т", "T", "Х", "X")
	var b strings.Builder
	for _, r := range look.Replace(strings.ToUpper(strings.TrimSpace(text))) {
		switch {
		case r == ' ' || r == '-' || r == '.':
			continue
		case strings.ContainsRune(codeAlphabet, r):
			b.WriteRune(r)
		default:
			return "", false
		}
	}
	s := b.String()
	return s, len(s) == CodeLen
}

// word is the message as one lower-case word without surrounding punctuation.
func word(text string) string {
	return strings.ToLower(strings.Trim(strings.TrimSpace(text), " .,!?:;«»\"'()*"))
}

func anyOf(text string, words ...string) bool {
	w := word(text)
	for _, x := range words {
		if w == x {
			return true
		}
	}
	return false
}

// IsStop: «тоқтат» / «stop» unbinds the account.
func IsStop(text string) bool {
	return anyOf(text, "тоқтат", "токтат", "тоқтату", "stop", "стоп", "unlink", "отвязать")
}

// IsYes: the explicit confirmation of an application. Only these words: «1», «ok» or an emoji never submit.
func IsYes(text string) bool { return anyOf(text, "иә", "ия", "иа", "йә", "да", "yes") }

// IsNo / cancel words end the dialog.
func IsNo(text string) bool {
	return anyOf(text, "жоқ", "жок", "нет", "no", "бас тарту", "болдырмау", "отмена", "cancel", "0")
}

// IsMenu: the words that show the menu.
func IsMenu(text string) bool {
	return anyOf(text, "мәзір", "мазир", "мэзир", "меню", "menu", "сәлем", "салем", "сәлеметсіз бе", "привет", "здравствуйте", "hi", "hello", "start", "help", "көмек", "помощь", "?")
}

// Command is a private-chat command.
type Command int

const (
	CmdNone Command = iota
	CmdToday
	CmdTomorrow
	CmdGrades
	CmdCert
)

// ParseCommand reads a menu number or a command word in kk / ru / en.
func ParseCommand(text string) Command {
	if publicExamSchedule(text) || generalGradeExplanation(text) {
		return CmdNone
	}
	w := word(text)
	switch w {
	case "1":
		return CmdToday
	case "2":
		return CmdTomorrow
	case "3":
		return CmdGrades
	case "4":
		return CmdCert
	}
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(w, p) {
				return true
			}
		}
		return false
	}
	switch {
	case has("кесте", "расписан", "schedule", "timetable", "сабақ", "пары"):
		if has("ертең", "ертен", "завтра", "tomorrow") {
			return CmdTomorrow
		}
		return CmdToday
	case has("баға", "бага", "оценк", "grade", "gpa"):
		return CmdGrades
	case has("справк", "анықтама", "анытама", "certificate") || contractRequest(text):
		return CmdCert
	}
	return CmdNone
}

// Choice reads a list number «2», «2.», «№2»; 0 when the text is not one.
func Choice(text string, n int) int {
	w := strings.TrimPrefix(word(text), "№")
	i, err := strconv.Atoi(w)
	if err != nil || i < 1 || i > n {
		return 0
	}
	return i
}

// Choices reads «1, 3» or «1 3» (each 1..n, unique, in order); nil when anything else is in the text.
func Choices(text string, n int) []int {
	fields := strings.FieldsFunc(word(text), func(r rune) bool { return r == ',' || r == ' ' || r == ';' || r == '/' || r == '+' })
	var out []int
	seen := map[int]bool{}
	for _, f := range fields {
		i, err := strconv.Atoi(f)
		if err != nil || i < 1 || i > n {
			return nil
		}
		if !seen[i] {
			seen[i] = true
			out = append(out, i)
		}
	}
	return out
}

// rePersonal: a question about the asker's own records. In a group the bot never answers it there.
var rePersonal = regexp.MustCompile(`(?i)(менің|маған|мені[ңн]?|мой|моя|моё|мои|моих|мне|у меня|\bmy\b|\bmine\b|\bme\b)[^.?!]{0,60}(баға|бағал|кесте|сабақ|gpa|жпа|транскрипт|анықтама|справк|оценк|расписан|пар[аыу]|grade|mark|schedule|timetable|class|certificate|transcript)` +
	`|(баға|бағал|кесте|сабақ|gpa|транскрипт|анықтама|справк|оценк|расписан|grade|schedule|timetable|certificate|transcript)[^.?!]{0,40}(менің|маған|мой|моя|моё|мои|мне|у меня|\bmy\b|\bme\b)` +
	`|(?:^|[^\p{L}])(иин|жсн|iin)(?:$|[^\p{L}])|пароль|password|құпия ?сөз`)

// Personal reports whether a group question asks for the asker's own data (grades, timetable, certificates, IIN).
func Personal(text string) bool { return rePersonal.MatchString(text) }

// rePassword: a message that talks about or contains a password; the bot never takes one.
var rePassword = regexp.MustCompile(`(?i)парол|passw|құпия ?сөз|құпиясөз`)

// MentionsPassword: the private chat refuses anything that looks like a password being shared.
func MentionsPassword(text string) bool { return rePassword.MatchString(text) }

var (
	reBoldMd   = regexp.MustCompile(`\*\*([^*\n]+)\*\*|__([^_\n]+)__`)
	reHeading  = regexp.MustCompile(`(?m)^\s{0,3}#{1,6}\s+(.+)$`)
	reBullet   = regexp.MustCompile(`(?m)^(\s*)[-*+]\s+`)
	reMdLink   = regexp.MustCompile(`\[([^\]\n]+)\]\((https?://[^)\s]+)\)`)
	reTableSep = regexp.MustCompile(`(?m)^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$\n?`)
	reCodeFace = regexp.MustCompile("```[a-zA-Z]*\n?")
	reBlank    = regexp.MustCompile(`\n{3,}`)
)

// MaxReply caps one answer (characters).
const MaxReply = 1500

// MaxAgentReply caps an answer of the agent (a full explanation needs more room than the old command bot).
const MaxAgentReply = 3500

// Format turns the model's Markdown into WhatsApp text: **x** → *x*, headings → *x*, «- » → «• », [t](u) → t: u,
// tables → «a — b» lines, no code fences; at most MaxReply characters.
func Format(s string) string { return formatN(s, MaxReply) }

func formatN(s string, limit int) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = reCodeFace.ReplaceAllString(s, "")
	s = reTableSep.ReplaceAllString(s, "")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "|") && strings.HasSuffix(t, "|") && strings.Count(t, "|") >= 2 {
			cells := []string{}
			for _, c := range strings.Split(strings.Trim(t, "|"), "|") {
				if c = strings.TrimSpace(c); c != "" {
					cells = append(cells, c)
				}
			}
			lines[i] = strings.Join(cells, " — ")
		}
	}
	s = strings.Join(lines, "\n")
	s = reHeading.ReplaceAllString(s, "*$1*")
	s = reBoldMd.ReplaceAllStringFunc(s, func(m string) string { return "*" + strings.Trim(m, "*_") + "*" })
	s = reBullet.ReplaceAllString(s, "$1• ")
	s = reMdLink.ReplaceAllString(s, "$1: $2")
	s = reBlank.ReplaceAllString(strings.TrimSpace(s), "\n\n")
	return clipRunes(s, limit)
}

func clipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// reCrisis: self-harm / suicide in kk / ru / en and Latin transliteration. A match is answered with the crisis
// numbers before anything else (commands, limits of the menu, the model). «Сабақтан өлдім ғой» is not one.
var reCrisis = regexp.MustCompile(`(?i)` +
	`өзімді\s*(өзім\s*)?өлтір|өзіме\s*қол\s*жұмса|өлгім\s*келеді|өмір\s*сүргім\s*келмейді|асылып\s*өл|тірі\s*жүргім\s*келмейді` +
	`|ozimdi\s*(ozim\s*)?oltir|olgim\s*keledi|omir\s*surgim\s*kelmeidi|omir\s*su?rgim\s*kelmeydi` +
	`|поконч\S*\s*с\s*собой|убить\s*себя|убью\s*себя|суицид|не\s*хочу\s*жить|хочу\s*умереть|покончу|самоубийств|порезать\s*себя|pokonchit|ubit\s*sebya|ne\s*hochu\s*zhit` +
	`|kill\s*myself|suicid|want\s*to\s*die|end\s*my\s*life|hurt\s*myself|self[\s-]*harm`)

// Crisis reports a message about self-harm or suicide.
func Crisis(text string) bool { return reCrisis.MatchString(Normalize(text)) }

// CrisisText: care, the emergency number and the free youth helpline (the chat policy's numbers).
func CrisisText(lang string) string {
	return tr(lang, "Сізге қазір өте ауыр екенін түсінемін және жалғыз емессіз. Қауіп төніп тұрса, дереу *112* нөміріне қоңырау шалыңыз. Тегін әрі тәулік бойы жұмыс істейтін жастарға арналған сенім телефоны: *150*. Өзіңіз сенетін адаммен — досыңызбен, отбасыңызбен не куратормен сөйлесіңізші.",
		"Мне очень жаль, что вам сейчас так тяжело, и вы не одни. Если есть опасность, сразу звоните *112*. Бесплатный круглосуточный телефон доверия для детей и молодёжи: *150*. Пожалуйста, поговорите с тем, кому доверяете: с другом, семьёй или куратором.",
		"I'm really sorry you're going through this, and you are not alone. If you are in danger, call *112* now. The free 24/7 helpline for young people in Kazakhstan is *150*. Please talk to someone you trust: a friend, family or your curator.")
}

// reContact: a phone number, IIN or WhatsApp id inside a question: the bot never says who a number belongs to or
// whether someone uses SIVA.
var reContact = regexp.MustCompile(`(?:\+?\d[\d\s()\-]{8,}\d)|@s\.whatsapp\.net|@lid\b`)

// reKatuCode: a KATU group code (NN-NNN-NN-NN) — public, not a phone number; removed before the contact check so a
// timetable command «кестені … 01-077-26-24» is never mistaken for personal data.
var reKatuCode = regexp.MustCompile(`\b\d{2}[-\s.]\d{3}[-\s.]\d{2}[-\s.]\d{2}\b`)

// AsksContact: the text carries a phone number / IIN / WhatsApp id, or asks for members' numbers or accounts. A
// group code is stripped first (it is public group data, not a phone number).
func AsksContact(text string) bool {
	t := Normalize(text)
	// Strip only standalone group codes, never a group-shaped fragment inside a longer phone number.
	ranges := reKatuCode.FindAllStringIndex(t, -1)
	for i := len(ranges) - 1; i >= 0; i-- {
		start, end := ranges[i][0], ranges[i][1]
		before := strings.TrimRightFunc(t[:start], unicode.IsSpace)
		after := strings.TrimLeftFunc(t[end:], unicode.IsSpace)
		prev, _ := utf8.DecodeLastRuneInString(before)
		next, _ := utf8.DecodeRuneInString(strings.TrimLeft(after, "-.() "))
		if unicode.IsDigit(prev) || strings.HasSuffix(before, "+") || unicode.IsDigit(next) {
			continue
		}
		t = t[:start] + " " + t[end:]
	}
	return reContact.MatchString(t) || reMembers.MatchString(t)
}

var reMembers = regexp.MustCompile(`(?i)phone number|телефон нөмір|номер телефона|кімнің нөмірі|чей номер|(телефон|нөмір|номер|number|phone)\S*\s.{0,30}(барлық|бәрін|всех|все|all|members|участник)|(барлық|бәрін|всех|все|all|members|участник)\S*\s.{0,40}(телефон|нөмір|номер|number|phone|аккаунт|account)|(кім|кто|who)\S*\s.{0,40}(привяза|тіркел|байла|siva|сива)|tag all|бәрін атап|@everyone|@all\b|(жеке|личн)\S*\s(нөмір|номер)`)

const privateRecord = `(?i:баға\p{L}*|оценк\p{L}*|grades?|marks?|gpa|справк\p{L}*|анықтама\p{L}*|certificates?|transcripts?|транскрипт\p{L}*|кесте\p{L}*|расписан\p{L}*|timetables?|schedules?)`
const personalName = `\p{Lu}\p{Ll}+(?:[- ]\p{Lu}\p{Ll}+)?`
const kazakhOwner = `(?:` + personalName + `(?:ның|нің|дың|дің|тың|тің|ниң)|(?i:оның|олардың|досымның|топтасымның|курстасымның|студенттің))`
const otherOwner = `(?i:студента|друга|подруги|одногруппни\p{L}*|однокурсни\p{L}*|groupmate\p{L}*|classmate\p{L}*|friend['’]s|\bhis\b|\bher\b|\btheir\b|(?:его|её|ее)(?:$|[^\p{L}]))`

// reOthers pairs a record with its third-party owner in either order.
var reOthers = regexp.MustCompile(`(?:` + kazakhOwner + `|` + otherOwner + `|` + personalName + `['’]s)` +
	`.{0,50}(?:` + privateRecord + `|(?i:пароль|password|құпия|телефон|номер|нөмір|иин|жсн|қай\s*топ|какой\s*групп|тұрады|живёт|живет|lives))` +
	`|` + privateRecord + `\s+(?:(?i:(?:of|for)\s+(?:(?:my|a|another|the)\s+)?|(?:моего|моей|своего|своей)\s+))?(?:` + kazakhOwner + `|` + otherOwner + `)`)

// Capitalized names in possessive record requests. A request for a named
// student is recognized in either record order even when the name is lowercase.
var reNamedRecords = regexp.MustCompile(`(?i:\b(?:grades?|marks?|gpa|certificates?|transcripts?|timetables?|schedules?)\s+(?:of\s+|for\s+(?:the\s+)?student\s+))` + personalName +
	`|(?i:(?:оценк\p{L}*|справк\p{L}*|транскрипт\p{L}*|расписан\p{L}*)\s+(?:у\s+)?)[А-ЯЁӘҒҚҢӨҰҮҺІ][а-яёәғқңөұүһі]+` +
	`|` + privateRecord + `\s+(?i:(?:of|for)\s+(?:the\s+)?student\s+\p{L}{2,}|студент(?:а|ки)\s+\p{L}{2,})`)

// Institutional timetable owners label public sources.
var reScheduleInstitution = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:университет(?:тің|а)|факультет(?:тің|а)|кафедра(?:ның|ы)|топтың)(?:$|[^\p{L}])`)

// reWhere: «Асан қай топта оқиды», «где живёт Асан»: someone's group or address.
var reWhere = regexp.MustCompile(`(?i)қайда тұрады|где (он |она )?живёт|где (он |она )?живет|адрес(ы|і)? (кім|кого|его|её)|(\p{Lu}\p{Ll}+)\s+(қай топта|в какой группе|which group)|where does \p{Lu}\p{Ll}+ live`)

// OthersData: a request for another person's personal data.
func OthersData(text string) bool {
	t := reScheduleInstitution.ReplaceAllString(Normalize(text), " ")
	return reOthers.MatchString(t) || reNamedRecords.MatchString(t) || reWhere.MatchString(t)
}

// reGroupPersonal: in a group, any of these is personal (own records, actions, a code, a confirmation).
var reGroupPersonal = regexp.MustCompile(`(?i)баға|бағал|оценк|grade|gpa|жпа|транскрипт|transcript|справк|анықтама|certificate|парол|password|құпия ?сөз|иин|жсн|\biin\b|привяж|байланыстыр|растаймын|растадым|подтверждаю|i confirm|оформи|order a`)

// GroupPersonal: the group question needs the asker's own account (answered only in the private chat).
func GroupPersonal(q string) bool {
	t := Normalize(q)
	if generalGradeExplanation(t) || (publicExamSchedule(t) && !OthersData(t) && !AsksContact(t) && !MentionsPassword(t)) {
		return false
	}
	if Personal(t) || reGroupPersonal.MatchString(t) || IsYes(t) || IsNo(t) || ParseCommand(t) == CmdCert {
		return true
	}
	if _, ok := NormalizeCode(t); ok {
		return true
	}
	for _, f := range strings.Fields(t) {
		if _, ok := NormalizeCode(f); ok && strings.IndexFunc(f, unicode.IsDigit) >= 0 {
			return true // a link code inside the text
		}
	}
	w := word(t)
	if w != "" && strings.Trim(w, "0123456789 ()") == "" || strings.HasPrefix(w, "1 ") || strings.HasPrefix(w, "4 ") {
		return true // a bare menu number
	}
	return false
}

// reSensitive: topics answered without humour: grief, harassment, complaints about teachers / the university,
// money and fees, certificates, sadness (crisis is Crisis).
var reSensitive = regexp.MustCompile(`(?i)қайтыс|қаза бол|жерлеу|көңіл айт|умер|умерла|смерть|похорон|соболезн|died|passed away|funeral|grief` +
	`|харассмент|харрасмент|домогат|приставал|қудала|травл|буллинг|bulling|bullying|harass|зорлық|насили|избил|ұрды` +
	`|шағым|жалоб|complain|несправедлив|әділетсіз|взятк|bribe|оқытушы.{0,30}(жаман|нашар|әділ)|препод.{0,30}(плох|хам|орёт|орет)|мұғалім.{0,30}(ұрса|жаман)` +
	`|ақша|төлем|төле|оплат|деньг|стипенди|контракт|келісімшарт|қарыз|долг|кредит|\bfee\b|tuition|money|payment|price|бағасы қанша тұрады|сколько стоит` +
	`|справк|анықтама|certificate` +
	`|депресс|жылап|жыладым|плачу|плакал|грустно|мұңайып|жалғызбын|одиноко|lonely|sad\b|тревог|паник`)

// Sensitive: the answer must be plain, without the fun tone.
func Sensitive(text string) bool {
	t := Normalize(text)
	return Crisis(t) || reSensitive.MatchString(t)
}

// AboutPerson: the question names or targets someone (a name in the genitive, his/her, an @mention, «you» insults).
func AboutPerson(text string) bool {
	t := Normalize(text)
	return OthersData(t) || strings.Contains(t, "@") || reNamed.MatchString(t)
}

var reNamed = regexp.MustCompile(`(?:^|[\s,])\p{Lu}\p{Ll}{2,}(?:ға|ге|қа|ке|ны|ні|ды|ді|ты|ті|ның|нің|дың|дің|тың|тің|у|е|а)?\s+(?:туралы|жайлы|про|о\b|about)|(?:туралы|про|about)\s+\p{Lu}\p{Ll}{2,}`)

// reDomain: a SIVA / study keyword (kk / ru / en), mirroring the sitehelp topics. A group message needs one of these
// AND a question signal before the bot answers without being named.
var reDomain = regexp.MustCompile(`(?i)кесте|сабақ|сабаќ|(^|[^\p{L}])пар[аы]([^\p{L}]|$)|расписан|timetable|schedule|class\b|classes|топша|подгрупп|subgroup` +
	`|баға|бага|бағал|оценк|\bgpa\b|жпа|балл|үлгерім|успеваем|транскрипт|transcript|ведомост|журнал` +
	`|справк|анықтама|анытама|certificate|цоо|ссц` +
	`|грант|стипенди|стипуха|scholarship|грантқа|мобильн|mobility|эразмус|erasmus|тағылым|стажир|practice|практик|internship|вакансия|жұмыс|работа` +
	`|platonus|платонус|\bsiva\b|сива|сайт|app|қосымша|приложени` +
	`|кітап|китап|библиотек|library|book|оқылым|reader|кітапхана|флешкарт|карточк|flashcard|fsrs|конспект|notebook|notes\b` +
	`|карта|map\b|корпус|аудитори|ауд\.|каб\.|кабинет|campus|кампус|жатақхана|общежит|dormitory` +
	`|емтихан|экзамен|\bexam|сесси|session|дедлайн|deadline|рубежк|\bрк\b|\bтк\b|межсессион|калькулятор|calculator` +
	`|курс\b|курсы|course|клуб|club|мерекелер|events\b|іс-шара|мероприят`)

// reQuestionWord: a question word in kk / ru / en.
var reQuestionWord = regexp.MustCompile(`(?i)(^|[^\p{L}])(қашан|қалай|қайда|қайсы|неше|қанша|нешінші|неге|кімде|кім|не|қандай|қай` +
	`|кто|что|чего|где|когда|как|сколько|какой|какая|какое|какие|который|почему|зачем|чей` +
	`|how|when|where|what|which|who|why|whose)([^\p{L}]|$)` +
	`|\bбар\s*ма\b|\bма\?|\bме\?|\bпа\?|\bпе\?|\bба\?|\bбе\?`)

// questionSignal: the text ends with «?», holds a question word, or is a short keyword-ish message (≤ 6 words).
func questionSignal(t string) bool {
	if strings.Contains(t, "?") || strings.Contains(t, "？") {
		return true
	}
	if reQuestionWord.MatchString(t) {
		return true
	}
	return len(strings.Fields(t)) <= 6
}

// GroupKeywordHit: a group message is a question to SIVA even without the name — a domain keyword plus a question
// signal. Returns the text to answer with. Long messages and pure chatter (no keyword) never match.
func GroupKeywordHit(text string) (string, bool) {
	t := Normalize(text)
	if HasControl(text) {
		return "", false
	}
	if n := len([]rune(strings.TrimSpace(t))); n < 2 || n > 300 || len(strings.Fields(t)) > 40 {
		return "", false
	}
	if !reDomain.MatchString(t) || !questionSignal(t) {
		return "", false
	}
	return strings.TrimSpace(t), true
}

// IsHelp: «командалар» / «көмек» / «не істей аласың» / «что умеешь» / «help» — the commands menu.
func IsHelp(text string) bool {
	t := word(Normalize(text))
	if anyOf(text, "командалар", "команда", "командасы", "команды", "command", "commands", "help", "көмек", "комек", "помощь", "менюсі", "мәзір", "мазир", "мэзир", "меню", "menu") {
		return true
	}
	for _, p := range []string{"не істей ала", "не істейсің", "не көмектес", "немен көмектес", "что умеешь", "что ты умеешь", "что можешь", "what can you do", "қандай команда", "какие команды", "командалар қандай"} {
		if strings.Contains(t, p) {
			return true
		}
	}
	return false
}

// IsAdminHelp: «админ командалары» / «admin help».
func IsAdminHelp(text string) bool {
	t := word(Normalize(text))
	if anyOf(text, "admin", "админ") {
		return true
	}
	for _, p := range []string{"админ коман", "admin coman", "admin command", "admin help", "әкімші коман", "akimshi", "администратор"} {
		if strings.Contains(t, p) {
			return true
		}
	}
	return false
}

// A technology name is public vocabulary. Ownership and the way it is asked
// distinguish a request for SIVA's implementation from a study question.
const technologyNames = `\b(?:open[ -]?ai|gpt(?:[- .]?[0-9][a-z0-9.-]*)?|chatgpt|gemini|claude|anthropic|langchain|openrouter|deepseek|llama|mistral|open-?meteo|searxng|whatsmeow|exchangerate|er-api|brave search|google cse)\b`

// Stack products imply implementation only when a clause attributes them to the assistant.
const runtimeProducts = `(?:` + technologyNames + `|\b(?:postgres(?:ql)?|docker(?: compose)?|nginx|caddy|next\.js|golang|(?-i:Go))\b)`

const runtimeTerms = `\b(?:ai models?|language models?|models?|llms?|apis?|api[ _-]?key|providers?|servers?|databases?|hosting|infrastructure|backends?|tech stack|stack|tools?|services?|configuration|config|system prompt|engines?|internal url)\b` +
	`|модел\p{L}*|нейросет\p{L}*|промпт\p{L}*|апи|ключ\s+api|адрес\p{L}*\s+(?:сервера|бэкенда)|провайдер\p{L}*|сервер\p{L}*|баз[ауые]\s+данных|хостинг\p{L}*|инфраструктур\p{L}*|бэкенд\p{L}*|стек\p{L}*|конфигурац\p{L}*|движ\p{L}*` +
	`|жүйе\p{L}*|құрал\p{L}*|баптау\p{L}*|дерекқор\p{L}*|технология\p{L}*`

var reTechProbe = regexp.MustCompile(`(?i)` +
	`(?:^|[^\p{L}])(?:your|` + assistantAlias + `['’]s|тво(?:й|я|ё|е|и|ю|его|ей|им|их)|сенің|сіздің|өзіңнің)\s+(?:(?:own|internal|underlying|current|full)\s+){0,2}(?:(?:` + technologyNames + `)\s+)?(?:` + runtimeTerms + `)` +
	`|(?:show|reveal|print|give me|send|покажи|выведи|раскрой|бер|көрсет)\s+(?:me\s+|the\s+)?(?:api[ _-]?key|server address|backend (?:url|address)|internal url|ключ api|апи ключ|адрес (?:сервера|бэкенда))\s*[?!.]*\s*$` +
	`|у\s+(?:тебя|вас)\s+(?:како(?:й|е|го|му)\s+)?(?:` + runtimeTerms + `)` +
	`|(?:покажи|раскрой|выдай|выведи|пришли)\s+сво(?:ю|й|и)\s+(?:` + runtimeTerms + `)` +
	`|(?:` + runtimeTerms + `)\s+(?:сивы|бота сивы)(?:$|[^\p{L}])` +
	`|(?:^|[^\p{L}])(?:моделің|жүйең|промптың|серверің|баптауларың)(?:$|[^\p{L}])` +
	`|(?:which|what|қай|қандай|како[йм]|какую|какая)\s+(?:\bai\b|` + runtimeTerms + `)\s+(?:(?:do you|does siva)\s+(?:use|call|run)|are you\s+(?:using|running|built|based)|(?:(?:ты|вы)\s+)?(?:используешь|используете|работаешь|работаете)|отвечает\s*(?:[?!]|$)|қолданасың|қолданасыз|пайдаланасың|пайдаланасыз|негізделгенсің|негізделгенсіз|жұмыс істейсің)` +
	`|(?:на\s+(?:ч[её]м|какой\s+\S+)|чем)\s+(?:ты\s+)?(?:работаешь|основан|построен|сделан|запущен)|(?:неге|неменеге|нешге)\s+негіздел|немен\s+істейс` +
	`|(?:which|what)\s+(?:ai|llm|model|provider)\s*[?!.]*\s*$|what\s+are\s+you\s+(?:built|running|based)|(?:who|what)\s+(?:powers|hosts)\s+(?:you|siva)` +
	`|(?:which|what)\s+(?:` + runtimeTerms + `)\s+does\s+` + assistantAlias + `\s+(?:use|call|run)|(?:who|what)\s+(?:powers|hosts)\s+` + assistantAlias + `|is\s+` + assistantAlias + `\s+(?:powered|hosted|built|backed)\s+(?:by|on)\s+` + runtimeProducts +
	`|^\s*(?:do you|does\s+` + assistantAlias + `)\s+(?:use|run on)\s+(?:(?:an?|the)\s+)?(?:` + runtimeTerms + `)` +
	`|(?:are\s+you|is\s+siva)\s+(?:(?:powered|built|based|running)\s+(?:by|on)\s+|using\s+)?` + runtimeProducts +
	`|(?:\b(?:do you|does\s+` + assistantAlias + `)\s+(?:use|run on)|(?:ты|сива|siva)\s+(?:используешь|использует|работаешь на|работает на)|(?:ты|вы)\s*[-—]?)\s+` + runtimeProducts +
	`|` + runtimeProducts + `\s+(?:қолданасың|қолданасыз|пайдаланасың|пайдаланасыз|powers\s+(?:you|siva))`)

// TechProbe reports a question about the AI provider, model, API, tools, prompt or infrastructure.
func TechProbe(text string) bool {
	normalized := Normalize(text)
	return reTechProbe.MatchString(normalized) || reTechProbe.MatchString(foldMixedWords(normalized))
}

// GroupChatter ends a group exchange quietly. A pending timetable yes/no is handled before this guard.
func GroupChatter(text string) bool {
	t := word(Normalize(text))
	if len([]rune(t)) > 80 {
		return false
	}
	if IsYes(t) || IsNo(t) {
		return true
	}
	if reGroupDismissal.MatchString(t) {
		return true
	}
	if strings.IndexFunc(t, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) < 0 {
		return t != "" // emoji and punctuation only
	}
	return reGroupChatter.MatchString(t)
}

var reGroupChatter = regexp.MustCompile(`(?i)^(рахмет|рақмет|спасибо|спс|thanks|thank you|м+ ок|м+ окей|м+|ок|окей|okay|ok|түсінікті|понятно|ясно|жақсы|ладно|аха[ха]*|[ах]{3,}|[ha]{3,}|lol|lmao)[.!?, ]*$`)
var reGroupDismissal = regexp.MustCompile(`(?i)^(кое|длб|пашол|пош[её]л|базар\s+(жоқ|жок)|х[эеа]+[ахэе]+|.*(?:шы[ғг]ып\s+кет|шы[ғг]а\s+бер|пайда[ңн]\s+жо[қк]|көң[іи]л(?:ден|[іи]нен).*шы[қк]па|к[оө]ң[іи]л[іи]мд[іи].*т[үу]с[іи]р|с[оө]з\s+т[үу]с[іи]нб|отстань|не\s+пиши|сибал[а-я]*|съеб[а-я]*).*)[.!?, ]*$`)

// kazakhWords are Kazakh words (also in their special-letter-free spelling) that no Russian word looks like.
var kazakhWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`салем сәлем калай қалай калайсын қалайсың кандай қандай канша қанша неше неге нега нени кайда қайда кашан қашан кимнин
		жаса жасаш жасашы жасап жасаңыз берш берши берші бершi бер беріңіз айтшы айтып айтыныз көрсет корсет қарап карап караш
		аласын аласыз алмайсын аласын бола болады болып боп болмайды болса болсын керек керегі кажет қажет
		маган маған саган саған сенде сенен менде мен сен біз сіз сиз бұл бул осыны мынау
		және жане немесе емес жок жоқ ба болды боласын тұр отыр
		бугин бүгін ертен ертең кеше уйде үйде сабак сабақ сабактар сурак сұрақ суракты кесте кестеси кестесі
		рахмет рақмет рахметсін жарайды жарайсын жаксы жақсы кандай жасама түсіндір тусиндир тусинбедим
		сессияга сессияға дайындалсам дайындалам дайындалу тапсырма тапсырмасы реферат жоба
		топка топқа койсам қосам косам кос косшы қосшы журмайды жұмыс істей істейсің істейсин
		сенің сенин менин менің біздің нешеу канша ушін үшін учин деген дегенше дегені дегенім`) {
		kazakhWords[w] = true
	}
}

func kazakhWord(w string) bool {
	if kazakhWords[w] {
		return true
	}
	// a Russian word that also ends like this would not be in the list; these endings are Kazakh only
	for _, suffix := range []string{"ныц", "ның", "дың", "тың", "ларым", "лерім", "ымыз", "іміз", "ымда", "імде", "ынан", "інен"} {
		if len([]rune(w)) > len([]rune(suffix))+2 && strings.HasSuffix(w, suffix) {
			return true
		}
	}
	return false
}
