package wabot

import (
	"strings"
	"unicode"
)

// Language evidence of single words, shared by DetectLang and messageLanguage. A Cyrillic message is Russian only on
// Russian evidence without Kazakh evidence: Kazakh is very often typed without the letters ә ғ қ ң ө ұ ү і һ, and the
// loanwords both languages use (сессия, экзамен, группа, расписание, курс, код, ок) are evidence for neither.

// kazakhMarkers are Kazakh words without the special letters (no Russian reading) that settle a mixed-script message.
var kazakhMarkers = map[string]bool{"пен": true, "бен": true, "неде": true, "айырмасы": true, "деген": true, "емес": true, "үшін": true,
	"туралы": true, "қалай": true, "калай": true, "қандай": true, "кандай": true, "түсіндір": true,
	// question particles and chat words typed without the special letters
	"ба": true, "бе": true, "па": true, "пе": true, "ма": true, "ме": true, "берш": true, "бершы": true, "жаса": true, "аласн": true,
	"аласың": true, "анау": true, "әлгі": true, "ше": true, "ғой": true, "кайда": true, "бугин": true, "ертен": true,
	// frequent student words
	"кашан": true, "качан": true, "бизге": true, "сизге": true, "бизде": true, "сизде": true, "бизди": true, "мага": true,
	"мени": true, "сени": true, "меним": true, "сенин": true, "еди": true, "екен": true, "ертенги": true, "бугинги": true,
	"кешеги": true, "сурак": true, "сурактар": true, "бага": true, "багалар": true, "командалар": true, "командалары": true,
	"ал": true, "лекциядан": true, "практикадан": true, "аптада": true, "апта": true, "уакыт": true, "уакыты": true,
	"кайсы": true, "кай": true, "жаздым": true, "тили": true, "тилинде": true, "казакша": true, "орысша": true}

// russianMarkers are Russian words with no Kazakh reading: the only evidence that makes a Cyrillic message without
// Kazakh letters Russian.
var russianMarkers = map[string]bool{"что": true, "как": true, "это": true, "мне": true, "мой": true, "моя": true, "мои": true, "для": true, "или": true,
	"когда": true, "где": true, "какой": true, "какая": true, "какие": true, "можно": true, "нужно": true, "надо": true, "пожалуйста": true, "привет": true,
	"спасибо": true, "есть": true, "будет": true, "был": true, "была": true, "если": true, "чтобы": true, "потому": true, "почему": true, "сколько": true,
	"такое": true, "объясни": true, "расскажи": true, "покажи": true, "скажи": true, "помоги": true, "сделай": true, "напиши": true, "дай": true,
	"оценки": true, "завтра": true, "сегодня": true, "вчера": true, "меня": true, "тебя": true, "тебе": true, "они": true, "его": true,
	"её": true, "ещё": true, "уже": true, "очень": true, "тоже": true, "только": true, "короче": true, "ничего": true, "всё": true, "все": true, "этот": true,
	"эта": true, "эти": true, "свои": true, "свой": true, "могу": true, "можешь": true, "хочу": true, "хочешь": true, "ты": true, "вы": true, "мы": true,
	// more function words and requests
	"на": true, "в": true, "по": true, "про": true, "из": true, "без": true, "кто": true, "чем": true, "чего": true, "зачем": true,
	"сейчас": true, "тут": true, "здесь": true, "нет": true, "хорошо": true, "ладно": true, "понял": true, "поняла": true,
	"здравствуйте": true, "добрый": true, "какое": true, "какую": true, "каким": true, "который": true, "которая": true,
	"нужен": true, "нужна": true, "нужны": true, "будут": true, "пиши": true, "скинь": true, "скиньте": true, "кинь": true,
	"отправь": true, "отправьте": true, "пришли": true, "пришлите": true, "покажите": true, "скажите": true, "подскажите": true,
	"и": true, "тогда": true, "потом": true, "квиза": true, "вопросов": true, "вопросы": true,
	// Russian case forms of the shared loanwords (Kazakh adds its own endings instead)
	"экзамены": true, "экзаменов": true, "экзамена": true, "экзамену": true, "экзаменом": true, "экзаменам": true,
	"расписания": true, "расписанию": true, "расписании": true, "сессии": true, "сессию": true, "сессией": true,
	"группы": true, "группе": true, "группу": true, "группой": true}

// russianEndings: word endings Kazakh does not have.
var russianEndings = []string{"ться", "тся", "ешь", "ишь", "ого", "его", "ый", "ые", "ую", "щие", "щий", "щая", "щее", "ции"}

// kazakhPrefixes: stems that start only Kazakh words (жибер* = «send», кесте* = «timetable», керек = «need»).
var kazakhPrefixes = []string{"жибер", "жібер", "кесте", "кашан", "качан", "керек", "тусиндир", "тусинбе", "сабак", "емтихан",
	"тапсыр", "дайында", "кешир", "рахмет", "салем", "калай"}

// kazakhNounEndings are Kazakh case and possessive endings typed without the special letters; on a shared loanword
// («расписаниеси», «кодын», «сессияга») they make the word Kazakh. None of them gives a Russian case form of these stems.
var kazakhNounEndings = []string{"си", "сы", "сі", "ни", "ны", "ні", "син", "сын", "сін", "ын", "ин", "ім", "ым", "им", "ге", "ке",
	"га", "ка", "де", "да", "те", "та", "ден", "дан", "тен", "тан", "нен", "нан", "мен", "бен", "ды", "ди", "ты", "ти",
	"лар", "лер", "дар", "дер", "тар", "тер", "ымыз", "имиз", "мыз", "миз", "ныз", "низ"}

var kazakhLoanStems = []string{"расписание", "сессия", "экзамен", "группа", "код", "курс", "семестр", "лекция", "практика",
	"предмет", "кабинет", "аудитория", "зачет", "зачёт", "сива"}

// kazakhVerbEndings: imperative and polite forms; only on Kazakh verb stems, so «пиши», «скажи» stay Russian.
var kazakhVerbEndings = []string{"ш", "ши", "шы", "шиш", "шыш", "иниз", "ыныз", "ингиз", "ыңыз", "ип", "ып", "ипши", "ыпшы",
	"индерши", "ындаршы", "ам", "ем", "ейин", "айын", "ды", "ди", "ты", "ти", "дым", "дим", "тым", "тим", "са", "се", "сын", "син"}

// «сал» is left out: «салам» is a greeting Russian speakers use too.
var kazakhVerbStems = []string{"корсет", "айт", "жаз", "жаса", "кара", "тап", "тексер", "аудар", "скин"}

// latinKazakhWords / latinKazakhPrefixes: Kazakh typed in Latin letters.
var latinKazakhWords = map[string]bool{"salem": true, "rakhmet": true, "rahmet": true, "rakmet": true, "kerek": true,
	"bershi": true, "bersh": true, "joq": true, "jok": true, "zhok": true, "zhoq": true, "kandai": true, "qandai": true, "kansha": true,
	"qansha": true, "kaida": true, "qaida": true, "kayda": true, "qayda": true, "bugin": true, "erten": true, "jaksy": true,
	"jaqsy": true, "zhaksy": true, "zhaqsy": true, "magan": true, "bizge": true, "sizge": true, "jasap": true, "zhasap": true}

var latinKazakhPrefixes = []string{"keste", "jiber", "zhiber", "kalai", "qalai", "kalay", "qalay", "sabak", "sabaq", "emtihan",
	"emtikhan", "kashan", "qashan", "tusindir", "salemetsiz"}

func hasPrefixAny(w string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(w, p) {
			return true
		}
	}
	return false
}

// stemPlus: w is one of stems followed by one of endings (or bare when bare is set).
func stemPlus(w string, stems, endings []string, bare bool) bool {
	for _, s := range stems {
		if !strings.HasPrefix(w, s) {
			continue
		}
		rest := w[len(s):]
		if rest == "" {
			if bare {
				return true
			}
			continue
		}
		for _, e := range endings {
			if rest == e {
				return true
			}
		}
	}
	return false
}

// kazakhEvidence: a lower-case word that only Kazakh has. words is the message's word count (the short «иа», «ие» count
// only in a short message).
func kazakhEvidence(w string, words int) bool {
	if strings.ContainsAny(w, kazakhLetters) || kazakhMarkers[w] || kazakhWord(w) || latinKazakhWords[w] {
		return true
	}
	if hasPrefixAny(w, kazakhPrefixes) || hasPrefixAny(w, latinKazakhPrefixes) {
		return true
	}
	if stemPlus(w, kazakhLoanStems, kazakhNounEndings, false) || stemPlus(w, kazakhVerbStems, kazakhVerbEndings, false) {
		return true
	}
	n := len([]rune(w))
	for _, suffix := range []string{"ыныз", "иниз", "индерши", "ындаршы", "нын", "дын", "тын"} {
		if n > len([]rune(suffix))+2 && strings.HasSuffix(w, suffix) {
			return true
		}
	}
	return words <= 3 && (w == "ia" || w == "ie" || w == "иа")
}

// russianEvidence: a lower-case word that only Russian has. words is the message's word count: «да» is Russian «yes»
// alone, but also the Kazakh particle «да/де» inside a sentence.
func russianEvidence(w string, words int) bool {
	if russianMarkers[w] || w == "да" && words <= 2 {
		return true
	}
	n := len([]rune(w))
	for _, e := range russianEndings {
		if n > len([]rune(e))+2 && strings.HasSuffix(w, e) {
			return true
		}
	}
	return false
}

// langWords splits a message into lower-case words.
func langWords(q string) []string {
	return strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return !unicode.IsLetter(r) })
}
