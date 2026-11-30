package wabot

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/quiz"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

type QuizRequest struct {
	Topic, FileName, Lang string
	ReplyLang             string
	Source                string
	OwnerKey              string
	Force                 bool
	FirstAnswerConfirmed  bool
	LanguageExplicit      bool
	AskCount              bool
	Progress              func()                           `json:"-"`
	Checkpoint            func(int, json.RawMessage) error `json:"-"`
	Resume                map[int]json.RawMessage
	BudgetReserved        bool
	Playable              bool
	Data                  []byte
	Count                 int
	Parts, PerPart        int
	Notes                 bool
	ReadyOnly             bool
}
type QuizResult struct {
	URL          string
	Count        int
	Error        string
	ConfirmFirst bool
	NeedCount    bool
	Source       string
	Notes        bool
	Ready        bool
}

var CreateQuiz func(context.Context, *auth.User, QuizRequest) QuizResult

type pendingQuiz struct {
	count        int
	notes        bool
	ready        bool
	first        bool
	topic        string
	source       string
	file         bool
	lang         string
	explicitLang bool
	at           time.Time
}

var quizDialogs = struct {
	sync.Mutex
	items map[string]pendingQuiz
}{items: map[string]pendingQuiz{}}
var quizCount = regexp.MustCompile(`(?i)(\d{1,4})\s*(?:сұрақ[а-яәғқңөұүі]*|сурак[а-я]*|вопрос[а-я]*|questions?)`)

func quizSpelling(q string) string {
	for _, from := range []string{"куизис", "квизис", "куизз", "куиз"} {
		q = strings.ReplaceAll(q, from, "квиз")
	}
	return q
}

var numberedSource = regexp.MustCompile(`(?m)^\s*\d{1,3}[.)]\s+`)

func quizSourceText(value string) bool {
	if len(numberedSource.FindAllStringIndex(value, 3)) >= 3 || quiz.IsReadyQuizText(value) {
		return true
	}
	// WhatsApp can forward an exam list without its visible list numbering.
	folded := commandLetters.Replace(strings.ToLower(value))
	if !strings.Contains(folded, "экзаменационные вопросы") && !strings.Contains(folded, "емтихан сурактары") {
		return false
	}
	lines := 0
	for _, line := range strings.Split(value, "\n") {
		if len([]rune(strings.TrimSpace(line))) >= 12 {
			lines++
		}
	}
	return lines >= 4
}

func recentQuizSource(s Settings, chat string) string {
	turns := privateConversations.load(s.HashHex("chat", chat))
	for i := len(turns) - 1; i >= 0; i-- {
		if turns[i].Role != "user" {
			continue
		}
		value, _ := turns[i].Content.(string)
		if quizSourceText(value) {
			return quizExamSource(value)
		}
	}
	return ""
}
func quizExamSource(value string) string {
	folded := commandLetters.Replace(strings.ToLower(value))
	if !strings.Contains(folded, "экзаменационные вопросы") && !strings.Contains(folded, "емтихан сурактары") {
		return value
	}
	var lines []string
	for _, line := range strings.Split(value, "\n") {
		line = strings.TrimSpace(line)
		f := quizSpelling(commandLetters.Replace(strings.ToLower(line)))
		if len([]rune(line)) < 12 || strings.Contains(f, "экзаменационные вопросы") || strings.Contains(f, "емтихан сурактары") || strings.Contains(f, "квиз") {
			continue
		}
		if !numberedSource.MatchString(line) {
			line = fmt.Sprintf("%d. %s", len(lines)+1, line)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}
func quizTopic(q string) string {
	if addressed, ok := Trigger(q); ok {
		q = addressed
	}
	q = quizCount.ReplaceAllString(q, "")
	ignored := map[string]bool{}
	for _, word := range strings.Fields("керек кажет нужно надо хочу болсын квиз куиз тест quiz жаса жасап жасашы жасай жасайсын жасайсынба жасайаласынба жасайаласын жасау жасауга жасапберши жасапбер квизжаса квизжасапбер курастыр курастырып курастыршы курастырыпбер создай создать сделай сделать составь составить create make generate дайын готовый готовых готовые сурак questions question берши бер маган мне пожалуйста can you please a an for me по на из алaсын аласын ба ма бе ме") {
		ignored[word] = true
	}
	words := []string{}
	for _, word := range strings.Fields(q) {
		word = strings.Trim(word, " ,.!?:;—-\n\"«»")
		if !ignored[commandLetters.Replace(strings.ToLower(word))] {
			words = append(words, word)
		}
	}
	return strings.Join(words, " ")
}

func quizQuestion(q string) bool {
	q = quizSpelling(commandLetters.Replace(strings.ToLower(q)))
	if word(q) == "5" {
		return true
	}
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(q, w) {
				return true
			}
		}
		return false
	}
	if !has("квиз", "куиз", "тест", "quiz") {
		return false
	}
	if quizSourceText(q) {
		return true
	}
	if has("калай", "как ", "деген не", "болад", "бола ма") {
		return false
	}
	return has("жаса", "курастыр", "созда", "сдела", "состав", "бер", "исте", "откиз", "енди", "create", "make", "generate") || anyOf(q, "квиз", "куиз", "quiz", "тест", "5")
}
func quizPending(key string) (pendingQuiz, bool) {
	quizDialogs.Lock()
	defer quizDialogs.Unlock()
	for k, v := range quizDialogs.items {
		if time.Since(v.at) > 15*time.Minute {
			delete(quizDialogs.items, k)
		}
	}
	v, ok := quizDialogs.items[key]
	return v, ok
}
func quizWait(key string, state pendingQuiz) {
	quizDialogs.Lock()
	defer quizDialogs.Unlock()
	if len(quizDialogs.items) >= 256 {
		for k := range quizDialogs.items {
			delete(quizDialogs.items, k)
			break
		}
	}
	state.at = time.Now()
	quizDialogs.items[key] = state
}
func quizClear(key string) { quizDialogs.Lock(); delete(quizDialogs.items, key); quizDialogs.Unlock() }

func authoredQuizConfirmation(in Incoming) bool {
	return authoredPrivateText(in) && !strings.ContainsAny(strings.TrimSpace(Normalize(in.Text)), "«»“”„‘’\"'\n")
}

func quizReply(ctx context.Context, s Settings, u *auth.User, in Incoming, q, lang string) ([]Reply, bool) {
	if explicitVoice(q) {
		return nil, false
	}
	key := s.HashHex("chat", in.Chat)
	pending, waiting := quizPending(key)
	initial := quizQuestion(q)
	if waiting && pending.file && in.Document == nil {
		in.Document = recalledPhoto(key)
	}
	followup := !waiting && quizFollowup(key, q)
	if followup {
		initial = true
		if quizResizeWithoutCount(q) {
			previous, _ := lastQuiz(key)
			quizWait(key, pendingQuiz{topic: previous.Topic, source: previous.Source, notes: previous.Notes, ready: previous.ReadyOnly, file: previous.FileName != "" && previous.Source == "", lang: previous.Lang, explicitLang: previous.LanguageExplicit})
			return text(tr(lang, "Шамамен қанша сұрақ керек? Санын жазыңыз.", "Сколько примерно вопросов нужно? Напишите число.", "About how many questions would you like? Send a number.")), true
		}
	}
	confirmedFirst := waiting && pending.first && authoredQuizConfirmation(in) && IsYes(q)
	if waiting && pending.first && !initial && in.Document == nil {
		if (IsYes(q) || IsNo(q)) && !authoredQuizConfirmation(in) {
			return text(tr(lang, "Жауапты өзіңіз бөлек хабарламада жазыңыз.", "Ответьте сами отдельным сообщением.", "Reply in your own separate message.")), true
		}
		if IsNo(q) {
			forgetAttachment(key)
			quizClear(key)
			return text(tr(lang, "Дұрыс жауаптары белгіленген файл не жауап кілтін жіберіңіз.", "Пришлите файл с отмеченными правильными ответами или ключ.", "Send a file with marked correct answers or an answer key.")), true
		}
		if !confirmedFirst {
			return text(tr(lang, "Файлдағы әр сұрақтың бірінші нұсқасы дұрыс па? Иә немесе жоқ деп жазыңыз.", "В каждом вопросе файла верен первый вариант? Напишите да или нет.", "Is the first option correct for every question? Reply yes or no.")), true
		}
		in.Document = recalledPhoto(key)
		if in.Document == nil {
			quizClear(key)
			return text(tr(lang, "Файлдың күту уақыты бітті. Қайта жіберіңіз.", "Время ожидания файла истекло. Отправьте снова.", "The file expired. Send it again.")), true
		}
	}
	if !initial && !waiting && in.Document == nil {
		return nil, false
	}
	if !initial && !waiting && quizPhoto(in.Document) {
		if in.Document.Error != "" || len(in.Document.Data) == 0 || len(in.Document.Data) > 4<<20 {
			return text(tr(lang, "Фото жүктелмеді. Анық фотоны қайта жіберіңіз, 4 МБ-қа дейін.", "Фото не загрузилось. Пришлите чёткое фото повторно, до 4 МБ.", "The photo did not download. Send a clear photo again, up to 4 MB.")), true
		}
		rememberPhoto(key, in.Document)
		return text(tr(lang, "Фотоны алдым. Осы суреттен тест керек болса, «осыдан квиз жаса» деп, сұрақ санын жазыңыз.", "Фото получил. Для теста по этому фото напишите «создай из него квиз» и количество вопросов.", "Photo received. To make a quiz from it, say ‘create a quiz from this’ and the question count.")), true
	}
	if !initial && !waiting && in.Document != nil {
		return text(tr(lang, "Осы файлдан квиз жасау үшін «квиз жаса» деп жазыңыз, содан кейін файлды қайта жіберіңіз.", "Чтобы сделать квиз из файла, напишите «создай квиз», затем отправьте файл ещё раз.", "To make a quiz from this file, send ‘create quiz’, then resend the file.")), true
	}
	if !initial && in.Document == nil && (ParseCommand(q) != CmdNone || isGradeQuestion(q) || IsHelp(q) || IsMenu(q) || IsStop(q)) {
		quizClear(key)
		return nil, false
	}
	if CreateQuiz == nil {
		return text(tr(lang, "Квиз қазір қолжетімсіз.", "Квизы сейчас недоступны.", "Quizzes are unavailable right now.")), true
	}
	if u != nil && u.NeedsConsent() {
		return text(tr(lang, "Алдымен сайтқа кіріп, деректерді өңдеуге келісіңіз:", "Сначала войдите на сайт и дайте согласие:", "First sign in and accept consent on the site:") + "\n" + config.SiteURL() + "/quiz/new"), true
	}
	request := QuizRequest{Lang: lang, OwnerKey: key, FirstAnswerConfirmed: confirmedFirst, Force: strings.Contains(strings.ToLower(q), "жаңа нұсқа") || strings.Contains(strings.ToLower(q), "новый вариант") || strings.Contains(strings.ToLower(q), "new version")}
	if followup {
		if previous, ok := lastQuiz(key); ok {
			request = previous
			request.OwnerKey = key
			request.Progress = nil
			request.Force = strings.Contains(strings.ToLower(q), "жаңа нұсқа") || strings.Contains(strings.ToLower(q), "новый вариант") || strings.Contains(strings.ToLower(q), "new version")
			if request.FileName != "" {
				in.Document = recalledPhoto(key)
			}
		}
	}
	if in.Document == nil && initial && !followup && (strings.Contains(q, "осы") || strings.Contains(q, "фото") || strings.Contains(q, "сурет") || len(strings.Fields(q)) <= 3) {
		if photo := recalledPhoto(key); photo != nil {
			in.Document = photo
		}
	}
	if quizSourceText(in.Text) {
		request.Source = quizExamSource(in.Text)
	}
	if initial && (strings.Contains(strings.ToLower(q), "осы") || strings.Contains(strings.ToLower(q), "сурак") || strings.Contains(strings.ToLower(q), "сұрақ") || strings.Contains(strings.ToLower(q), "дайын") || len(strings.Fields(q)) <= 3) {
		if request.Source == "" {
			request.Source = recentQuizSource(s, in.Chat)
		}
	}
	if waiting {
		if request.Source == "" {
			request.Source = pending.source
		}
		request.Count = pending.count
		request.Notes = pending.notes
		request.ReadyOnly = pending.ready
		if pending.explicitLang {
			request.Lang, request.LanguageExplicit = pending.lang, true
		}
	}
	if waiting && (pending.topic != "" || pending.source != "" || pending.file) {
		if count, err := strconv.Atoi(strings.TrimSpace(q)); err == nil {
			request.Topic = pending.topic
			request.Count = count
		}
	}
	if m := quizCount.FindStringSubmatch(q); m != nil {
		request.Count, _ = strconv.Atoi(m[1])
	}
	if explicit := quizExplicitLang(q); explicit != "" && !quizSourceText(in.Text) {
		request.Lang = explicit
		request.LanguageExplicit = true
	}
	request.ReplyLang = lang
	folded := commandLetters.Replace(strings.ToLower(q))
	request.AskCount = strings.Contains(folded, "параграф") || strings.Contains(folded, "осы такырыптардан") || strings.Contains(folded, "по этим темам") || strings.Contains(folded, "из этих тем")
	readyRequest := initial && !in.Forwarded && agentReadyFileRequest(q)
	request.ReadyOnly = request.ReadyOnly || readyRequest
	if in.Document == nil && request.Source == "" && (readyRequest || (waiting && pending.ready && !initial)) {
		quizWait(key, pendingQuiz{count: request.Count, ready: true, lang: request.Lang, explicitLang: request.LanguageExplicit})
		return text(tr(lang, "Дайын сұрақтар мен жауаптар бар Word (.docx), PDF немесе Excel (.xlsx) файлын жіберіңіз, 4 МБ-қа дейін. Сұрақтарды өзгертпей оқып, алдын ала қарап таңдауға сілтеме беремін.", "Пришлите Word (.docx), PDF или Excel (.xlsx) с готовыми вопросами и ответами, до 4 МБ. Прочитаю их без генерации и дам ссылку для проверки и выбора.", "Send a Word (.docx), PDF or Excel (.xlsx) file with the existing questions and answers, up to 4 MB. I will import them without generating new questions and give you a review link.")), true
	}
	if strings.Contains(folded, "конспект") || strings.Contains(folded, "lecture") || strings.Contains(folded, "notes") {
		request.Notes = true
	}
	if in.Document != nil {
		request.FileName = filepath.Base(in.Document.FileName)
		if quizPhoto(in.Document) {
			request.Source = ""
		}
		request.Data = in.Document.Data
		if in.Document.Error != "" || len(request.Data) == 0 || len(request.Data) > 4<<20 {
			return text(tr(lang, "Файл жүктелмеді. Word (.docx), PDF немесе Excel (.xlsx), 4 МБ-қа дейін жіберіңіз.", "Не удалось загрузить файл. Пришлите Word (.docx), PDF или Excel (.xlsx) до 4 МБ.", "File download failed. Send Word (.docx), PDF or Excel (.xlsx), up to 4 MB.")), true
		}
	} else if request.Topic == "" && request.Source == "" {
		topic := quizTopic(q)
		if len([]rune(topic)) < 3 || (request.Notes && initial) || strings.Contains(folded, "файл") || strings.Contains(folded, "pdf") || strings.Contains(folded, "ворд") {
			quizWait(key, pendingQuiz{count: request.Count, notes: request.Notes})
			return text(tr(lang, "Қай тақырыптан квиз керек? Мысалы: «Философиядан 10 сұрақ». Немесе дайын тесттің Word/PDF/Excel файлын жіберіңіз. Конспекттен сұрақ құрастыру үшін «конспекттен квиз жаса» деп жазыңыз.", "На какую тему сделать квиз? Например: «Философия, 10 вопросов». Или пришлите Word/PDF/Excel с готовым тестом. Для генерации из конспекта напишите «создай квиз из конспекта».", "What topic? For example: ‘Philosophy, 10 questions’. Or send a Word/PDF/Excel ready-made test. To generate from notes, send ‘create quiz from notes’.")), true
		}
		request.Topic = topic
	}
	if request.Count == 0 && len(request.Data) == 0 && request.Source == "" {
		quizWait(key, pendingQuiz{topic: request.Topic, notes: request.Notes})
		return text(tr(lang, "Неше сұрақ болсын? Қажетті санын жазыңыз.", "Сколько вопросов сделать? Укажите количество.", "How many questions would you like?")), true
	}
	if (len(request.Data) == 0 || (request.Notes && request.Count != 0)) && request.Source == "" && (request.Count < 1 || request.Count > 20) {
		quizWait(key, pendingQuiz{count: request.Count, notes: request.Notes, topic: request.Topic})
		return text(tr(lang, "Тақырып не конспект бойынша бір ретте 1–20 сұрақ жасаймын. Қажетті санын жазыңыз.", "Из темы или конспекта создаю 1–20 вопросов за раз. Укажите количество.", "For a topic or notes, choose 1–20 questions per request.")), true
	}
	if ok, _ := allow(ctx, "wa:quiz:"+key, 10, time.Hour); !ok {
		return text(tr(lang, "Квиз сұраулары тым жиі. Кейінірек көріңіз.", "Слишком много запросов квиза. Попробуйте позже.", "Too many quiz requests. Try again later.")), true
	}
	message := in.ID
	if message == "" {
		message = q + request.FileName + fmt.Sprint(len(request.Data))
	}
	dedupe := "wa:quiz:request:" + s.HashHex("quiz", in.Chat+"\x00"+message)
	if ok, _ := allow(ctx, dedupe, 1, 24*time.Hour); !ok {
		return nil, true
	}
	cctx, cancel := context.WithTimeout(ctx, 110*time.Second)
	defer cancel()
	if progress, ok := ctx.Value(progressKey{}).(func(string)); ok {
		message := tr(lang, "Квиз жасалып жатыр, сәл күтіңіз…", "Квиз создаётся, немного подождите…", "Creating your quiz, please wait…")
		if len(request.Data) > 0 && !request.Notes {
			message = tr(lang, "Файлдағы сұрақтарды оқып жатырмын, сәл күтіңіз…", "Читаю вопросы из файла, немного подождите…", "Reading the questions from your file, please wait…")
		}
		request.Progress = func() { progress(message) }
	}
	result := CreateQuiz(cctx, u, request)
	if result.NeedCount {
		rememberAttachment(key, in.Document)
		quizWait(key, pendingQuiz{source: result.Source, notes: result.Notes || request.Notes, file: result.Source == "" && in.Document != nil, lang: request.Lang, explicitLang: request.LanguageExplicit})
		if result.Count > 0 {
			return text(tr(lang, fmt.Sprintf("%d тақырып оқылды. Жалпы шамамен қанша сұрақ керек? Санын жазыңыз.", result.Count), fmt.Sprintf("Прочитано тем: %d. Сколько примерно вопросов нужно всего? Напишите число.", result.Count), fmt.Sprintf("Read %d topics. About how many questions would you like in total?", result.Count))), true
		}
		return text(tr(lang, "Тақырыптарды оқыдым. Жалпы шамамен қанша сұрақ керек?", "Темы прочитаны. Сколько примерно вопросов нужно всего?", "I read the topics. About how many questions would you like in total?")), true
	}
	if result.ConfirmFirst {
		rememberAttachment(key, in.Document)
		quizWait(key, pendingQuiz{count: request.Count, ready: request.ReadyOnly, first: true, lang: request.Lang, explicitLang: request.LanguageExplicit})
		return text(tr(lang, fmt.Sprintf("Файлдан %d сұрақ табылды. Кейбір дұрыс жауаптар белгіленбеген. Жауабы белгіленбеген сұрақтарда бірінші жауап нұсқасы дұрыс па? Иә немесе жоқ деп жазыңыз.", result.Count), fmt.Sprintf("В файле найдено %d вопросов. Часть ответов не отмечена. В вопросах без отметки верен первый вариант? Напишите да или нет.", result.Count), fmt.Sprintf("Found %d questions. Some answer keys are missing. For unmarked questions, is the first option correct? Reply yes or no.", result.Count))), true
	}
	if result.Error != "" {
		ratelimit.Reset(ctx, dedupe)
		return text(Format(result.Error)), true
	}
	request.Notes = request.Notes || result.Notes
	request.ReadyOnly = request.ReadyOnly || result.Ready
	rememberQuiz(key, request, result.Count)
	rememberAttachment(key, in.Document)
	quizClear(key)
	link := config.SiteURL() + result.URL
	if strings.HasPrefix(result.URL, "/quiz/guest/") {
		return text(tr(lang, fmt.Sprintf("%d сұрақтық квиз дайын:\n%s\nАккаунтсыз ойнай аласыз. Сілтеме 24 сағат жұмыс істейді. ЖИ құрастырған жауаптарды тексеріңіз.", result.Count, link), fmt.Sprintf("Квиз на %d вопросов готов:\n%s\nМожно играть без аккаунта. Ссылка действует 24 часа. Проверьте ответы ИИ.", result.Count, link), fmt.Sprintf("Your %d-question quiz is ready:\n%s\nPlay without an account. Link lasts 24 hours. Review AI-generated answers.", result.Count, link))), true
	}
	if strings.HasPrefix(result.URL, "/quiz/new?import=") {
		return text(tr(lang, fmt.Sprintf("Файлдан %d сұрақ табылды. Алдын ала қарап, қажетті сұрақтарды таңдаңыз:\n%s\nБұл сілтемені 15 минут ішінде ашыңыз. Квиз тек сақтағаннан кейін жасалады.", result.Count, link), fmt.Sprintf("В файле найдено %d вопросов. Проверьте и выберите нужные:\n%s\nОткройте ссылку в течение 15 минут. Квиз создастся после сохранения.", result.Count, link), fmt.Sprintf("Found %d questions. Review and select them:\n%s\nOpen within 15 minutes. The quiz is created when you save.", result.Count, link))), true
	}
	return text(tr(lang, fmt.Sprintf("%d сұрақтық жеке жоба дайын:\n%s\nЖИ құрастырған сұрақтар мен дұрыс жауаптарды тексеріп, сақтаңыз.", result.Count, link), fmt.Sprintf("Личный черновик на %d вопросов готов:\n%s\nПроверьте вопросы и ответы ИИ, затем сохраните.", result.Count, link), fmt.Sprintf("Your private %d-question draft is ready:\n%s\nReview the AI-generated questions and answers, then save.", result.Count, link))), true
}
