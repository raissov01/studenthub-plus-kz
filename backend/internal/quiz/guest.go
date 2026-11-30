package quiz

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/ratelimit"
)

// A guest quiz is available to holders of its private link for up to 24 hours.
// WhatsApp stores an encrypted copy for restarts. The chat HMAC scopes storage limits.
type guestQuiz struct {
	owner     string
	meta      Meta
	questions []Question
	views     map[int64]json.RawMessage
	created   time.Time
	bytes     int
}

var guestQuizzes = struct {
	sync.Mutex
	items map[string]guestQuiz
}{items: map[string]guestQuiz{}}

const guestTTL = 24 * time.Hour

var SaveGuestArtifact func(owner, code string, data []byte, expires time.Time) error
var LoadGuestArtifact func(string) ([]byte, error)

type storedGuestQuiz struct {
	Owner     string
	Meta      Meta
	Questions []Question
	Created   time.Time
}

func rememberGuest(owner, title, source string, questions []Question) (WAResult, error) {
	stored, size, err := prepareWAGuest(owner, title, source, questions)
	if err != nil {
		return WAResult{}, err
	}
	qs, now := stored.Questions, stored.Created
	views := make(map[int64]json.RawMessage, len(qs))
	for _, q := range qs {
		views[q.ID], _ = json.Marshal(viewOf(q))
	}
	token := randomCode(32, alnum)
	v := guestQuiz{owner: owner, meta: stored.Meta, questions: qs, views: views, created: now, bytes: size}
	if SaveGuestArtifact != nil {
		raw, _ := json.Marshal(stored)
		if err := SaveGuestArtifact(owner, token, raw, now.Add(guestTTL)); err != nil {
			return WAResult{}, err
		}
	}
	if !cacheGuest(token, v) {
		return WAResult{}, errType
	}
	return WAResult{URL: "/quiz/guest/" + token, Count: len(qs)}, nil
}

// Restore into the same bounded cache used at creation, avoiding full DB decrypts per answer.
func cacheGuest(code string, v guestQuiz) bool {
	owner, now := v.owner, time.Now()
	guestQuizzes.Lock()
	defer guestQuizzes.Unlock()
	for {
		own, total := 0, 0
		oldest := ""
		var at time.Time
		for k, x := range guestQuizzes.items {
			if now.Sub(x.created) >= guestTTL {
				delete(guestQuizzes.items, k)
				continue
			}
			total += x.bytes
			if x.owner == owner {
				own++
			}
		}
		if own < 2 && len(guestQuizzes.items) < 128 && total+v.bytes <= 64<<20 {
			break
		}
		for k, x := range guestQuizzes.items {
			if own >= 2 && x.owner != owner {
				continue
			}
			if oldest == "" || x.created.Before(at) {
				oldest = k
				at = x.created
			}
		}
		if oldest == "" {
			return false
		}
		delete(guestQuizzes.items, oldest)
	}
	guestQuizzes.items[code] = v
	return true
}
func getGuest(code string) (guestQuiz, bool) {
	guestQuizzes.Lock()
	v, ok := guestQuizzes.items[code]
	if ok && time.Since(v.created) >= guestTTL {
		delete(guestQuizzes.items, code)
		ok = false
	}
	guestQuizzes.Unlock()
	if !ok && len(code) == 32 && strings.IndexFunc(code, func(r rune) bool { return !strings.ContainsRune(alnum, r) }) < 0 && LoadGuestArtifact != nil {
		if raw, err := LoadGuestArtifact(code); err == nil {
			var saved storedGuestQuiz
			if json.Unmarshal(raw, &saved) == nil && time.Since(saved.Created) < guestTTL && len(saved.Questions) > 0 && len(saved.Questions) <= MaxQuestions {
				v = guestQuiz{owner: saved.Owner, meta: saved.Meta, questions: saved.Questions, created: saved.Created, bytes: len(raw), views: map[int64]json.RawMessage{}}
				for _, q := range v.questions {
					v.views[q.ID], _ = json.Marshal(viewOf(q))
				}
				ok = cacheGuest(code, v)
			}
		}
	}
	return v, ok
}
func guestPlay(w http.ResponseWriter, r *http.Request) {
	v, ok := getGuest(r.PathValue("code"))
	if !ok {
		notFound(w, r)
		return
	}
	qs := []PlayQuestion{}
	for i, q := range v.questions {
		var view PlayView
		_ = json.Unmarshal(v.views[q.ID], &view)
		qs = append(qs, PlayQuestion{ID: q.ID, Position: i + 1, Type: q.Type, Prompt: q.Prompt, TimeLimit: 30, PlayView: view})
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, map[string]any{"quiz": v.meta, "questions": qs, "expiresAt": v.created.Add(guestTTL)})
}
func guestFeedback(w http.ResponseWriter, r *http.Request) {
	v, ok := getGuest(r.PathValue("code"))
	if !ok {
		notFound(w, r)
		return
	}
	var in struct {
		QuestionID int64           `json:"questionId"`
		Answer     json.RawMessage `json:"answer"`
		Hint       bool            `json:"hint"`
	}
	if httpx.Decode(r, &in, 32<<10) != nil {
		bad(w, r)
		return
	}
	for _, q := range v.questions {
		if q.ID != in.QuestionID {
			continue
		}
		if in.Hint {
			httpx.JSON(w, 200, map[string]any{"eliminated": eliminatedChoices(q)})
			return
		}
		result, _ := gradeAll([]Question{q}, v.views, []AnswerIn{{QuestionID: q.ID, Answer: in.Answer}})
		httpx.JSON(w, 200, map[string]any{"answer": result.Answers[0]})
		return
	}
	notFound(w, r)
}
func guestSubmit(w http.ResponseWriter, r *http.Request) {
	v, ok := getGuest(r.PathValue("code"))
	if !ok {
		notFound(w, r)
		return
	}
	var in submitIn
	if httpx.Decode(r, &in, 512<<10) != nil || len(in.Answers) > MaxQuestions {
		bad(w, r)
		return
	}
	qs := v.questions
	if len(in.QuestionIDs) > 0 {
		byID := map[int64]Question{}
		for _, q := range qs {
			byID[q.ID] = q
		}
		qs = nil
		seen := map[int64]bool{}
		for _, id := range in.QuestionIDs {
			q, ok := byID[id]
			if !ok || seen[id] {
				bad(w, r)
				return
			}
			seen[id] = true
			qs = append(qs, q)
		}
	}
	result, _ := gradeAll(qs, v.views, in.Answers)
	result.QuizTitle = v.meta.Title
	result.Mode = "guest"
	result.CreatedAt = time.Now()
	httpx.JSON(w, 200, result)
}
func readyBytes(data []byte) (readyResult, error) {
	return readyBytesContext(context.Background(), data)
}

func readyBytesContext(ctx context.Context, data []byte) (readyResult, error) {
	result := readyResult{Items: []readyItem{}}
	var err error
	switch {
	case bytes.HasPrefix(data, []byte("%PDF-")):
		var lines []sourceLine
		result.Kind = "pdf"
		lines, result.Pages, err = readyPDFContext(ctx, data)
		if err == nil {
			result.Items = parseReadyLines(lines)
		}
	case isZip(data):
		zip, e := openOOXML(data)
		if e != nil {
			return result, e
		}
		if zip.has("word/document.xml") {
			var lines []sourceLine
			result.Kind = "docx"
			lines, err = readyDOCX(data)
			if err == nil {
				result.Items = parseReadyLines(lines)
			}
		} else if zip.has("xl/workbook.xml") {
			result.Kind = "xlsx"
			result.Items, err = readyXLSX(data)
		} else {
			err = errType
		}
	default:
		err = errType
	}
	return result, err
}
func guestWAQuiz(ctx context.Context, in WARequest) WAResult {
	errorResult := func(kk, ru, en string) WAResult { return WAResult{Error: waQuizMessage(in.Lang, kk, ru, en)} }
	if len(in.OwnerKey) != 24 {
		return errorResult("Квиз жасалмады.", "Не удалось создать квиз.", "Unable to create the quiz.")
	}
	if !in.BudgetReserved {
		if ok, _ := ratelimit.Allow(ctx, "quiz:guest:"+in.OwnerKey, 30, 24*time.Hour); !ok {
			return errorResult("Бүгінгі квиз лимиті бітті. Ертең қайта көріңіз.", "Лимит квизов на сегодня исчерпан. Попробуйте завтра.", "Today's quiz limit is used up. Try tomorrow.")
		}
		if ok, _ := ratelimit.Allow(ctx, "quiz:guest:global", 200, 24*time.Hour); !ok {
			return errorResult("Квиздер уақытша қолжетімсіз.", "Квизы временно недоступны.", "Quizzes are temporarily unavailable.")
		}

	}
	if len(in.Data) > readyMaxBytes {
		return errorResult("Файл 4 МБ-тан аспасын.", "Файл — до 4 МБ.", "Files must be up to 4 MB.")
	}
	photo := isQuizPhoto(in.Data)
	if photo {
		text, err := photoQuestions(ctx, in.Data)
		if err != nil {
			return errorResult("Фотодағы мәтін анық оқылмады. Анығырақ фото жіберіңіз.", "Текст на фото не удалось прочитать. Пришлите более чёткое фото.", "Unable to read the photo clearly. Send a clearer image.")
		}
		in.Source = text
		in.Data = nil
	}
	var ready readyResult
	if len(in.Data) > 0 && !in.Notes {
		var err error
		ready, err = readyBytesContext(ctx, in.Data)
		if err != nil {
			return errorResult("Файл оқылмады. Word/PDF/Excel жіберіңіз.", "Не удалось прочитать файл. Пришлите Word/PDF/Excel.", "Unable to read the file. Send Word/PDF/Excel.")
		}
	} else if in.Source != "" {
		items := parseReadyLines(readySourceText(in.Source))
		for _, it := range items {
			if readyQuestionHasAnswerStructure(it.Question) {
				ready = readyResult{Kind: "text", Items: items}
				break
			}
		}
	}
	if legacyNeedsConfirmation(in.Data, ready.Items) {
		if !in.FirstAnswerConfirmed {
			return WAResult{Count: len(ready.Items), ConfirmFirst: true}
		}
		firstAnswerKeys(ready.Items)
	}
	if len(ready.Items) > 0 {
		hasOptions := ready.Kind == "xlsx"
		for _, item := range ready.Items {
			if readyQuestionHasAnswerStructure(item.Question) {
				hasOptions = true
			}
		}
		if !hasOptions {
			var text strings.Builder
			for i, item := range ready.Items {
				fmt.Fprintf(&text, "%d. %s\n", i+1, item.Question.Prompt)
			}
			in.Source = text.String()
			in.Data = nil
			ready.Items = nil
		}
	}
	if len(ready.Items) > 0 {
		qs := []Question{}
		for _, item := range ready.Items {
			if len(item.Issues) > 0 {
				return WAResult{Error: waReadyIssuesMessage(in.Lang, ready.Items)}
			}
			qs = append(qs, item.Question)
		}
		result, err := rememberWAGuest(ctx, in.OwnerKey, "WhatsApp test", "document", qs, 0, 0)
		if err == nil {
			return result
		}
		return errorResult("Сұрақтарды тексеріп, қайта жіберіңіз.", "Проверьте вопросы и отправьте снова.", "Review the questions and send them again.")
	}
	if len(in.Data) > 0 {
		notes := &notes{images: map[int][]byte{}}
		if notes.add(ctx, in.FileName, in.Data) != nil {
			return errorResult("Конспект оқылмады.", "Не удалось прочитать конспект.", "Unable to read the notes.")
		}
		in.Source = notes.joined()
	}
	topic := in.Topic
	if in.Source != "" {
		topic = in.Source
	}
	if runes(topic) < 3 || runes(topic) > 8000 {
		return errorResult("Қай тақырыптан квиз керек?", "На какую тему сделать квиз?", "What topic should the quiz cover?")
	}
	if !in.LanguageExplicit && in.Source != "" {
		in.Lang = sourceLanguage(in.Source, in.Lang)
	}
	if in.Count == 0 && (photo || in.AskCount || in.Notes) {
		return WAResult{NeedCount: true, Source: in.Source, Count: len(parseReadyLines(readySourceText(in.Source)))}
	}
	count := in.Count
	if count == 0 {
		count = len(parseReadyLines(readySourceText(in.Source)))
	}
	if count == 0 {
		return WAResult{NeedCount: true, Source: in.Source}
	}
	if count < 1 || count > 300 {
		return errorResult("1–300 сұрақ таңдаңыз.", "Выберите 1–300 вопросов.", "Choose 1–300 questions.")
	}
	opts := GenOptions{Count: count, Lang: outputLang(in.Lang), Difficulty: "medium", Types: []string{TMCQ}}
	title, qs, err := generateWABatches(ctx, topic, opts, in.Source != "" && !in.Notes, in.Notes, in.Resume, in.Checkpoint)
	if err != nil {
		return errorResult("Квиз жасалмады. Қайта көріңіз.", "Не удалось создать квиз. Попробуйте снова.", "Unable to create the quiz. Try again.")
	}
	result, err := rememberWAGuest(ctx, in.OwnerKey, title, "ai_topic", qs, 0, 0)
	if err != nil {
		return WAResult{Error: fmt.Sprint("Квиз сақталмады. / Unable to prepare quiz.")}
	}
	return result
}

func legacyNeedsConfirmation(data []byte, items []readyItem) bool {
	if len(items) == 0 || !isZip(data) {
		return false
	}
	text, err := docxText(data)
	if err != nil || (!strings.Contains(text, "???") && !readyBankTag.MatchString(text)) {
		return false
	}
	missing := false
	for _, item := range items {
		if len(item.Question.Options) < 2 {
			return false
		}
		hasMissing := false
		for _, issue := range item.Issues {
			switch issue {
			case "missing_answer":
				hasMissing = true
			case unsupportedWordObject, "duplicate_option":
				// Owner confirmation cannot repair a lost image or equation.
			default:
				return false
			}
		}
		if item.Question.CorrectIndex == nil && len(item.Question.CorrectIndexes) == 0 {
			if !hasMissing {
				return false
			}
			missing = true
		}
	}
	return missing
}
func firstAnswerKeys(items []readyItem) {
	for i := range items {
		if items[i].Question.CorrectIndex != nil || len(items[i].Question.CorrectIndexes) > 0 {
			continue
		}
		missing := false
		for _, issue := range items[i].Issues {
			if issue == "missing_answer" {
				missing = true
			}
		}
		if !missing {
			continue
		}
		zero := 0
		items[i].Question.CorrectIndex = &zero
		remaining := []string{}
		for _, issue := range items[i].Issues {
			if issue != "missing_answer" {
				remaining = append(remaining, issue)
			}
		}
		items[i].Issues = remaining
	}
}
