package quiz

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/httpx"
)

const readyMaxBytes = 4 << 20
const readyMaxQuestions = 2000

type readyItem struct {
	Number   int      `json:"number"`
	Page     int      `json:"page,omitempty"`
	Question Question `json:"question"`
	Issues   []string `json:"issues"`
}
type readyResult struct {
	Kind  string      `json:"kind"`
	Pages int         `json:"pages,omitempty"`
	Items []readyItem `json:"items"`
}

var readyQuestion = regexp.MustCompile(`(?i)^\s*(?:(?:сұрақ|вопрос|question|№)\s*)?(\d{1,4})\s*[.)]\s+(.+)$`)
var readyNamedQuestion = regexp.MustCompile(`(?i)^(?:сұрақ|вопрос|question)\s*:\s*(.+)$`)
var readyOption = regexp.MustCompile(`(?i)^\s*\(?([A-HАБВГДЕЖЗС])\s*[.)]\s*(.+)$`)
var readyAnswer = regexp.MustCompile(`(?i)^(?:дұрыс\s+жауап|дұрыс\s+жауабы|жауабы|жауап|правильный\s+ответ|верный\s+ответ|ответ|correct\s+answers?|answers?)\s*[:—-]\s*(.+)$`)
var readyKeyHeading = regexp.MustCompile(`(?i)^(?:жауаптар(?:ы)?|дұрыс\s+жауаптар|ответы|ключ(?:и\s+ответов)?|answer\s+key|answers)\s*:?$`)
var readyKeyPair = regexp.MustCompile(`(?i)(\d{1,4})\s*[.):—-]\s*([A-HАБВГДЕЖЗ1-6](?:\s*[,/]\s*[A-HАБВГДЕЖЗ1-6])*)(?:\s|$|[,;])`)

type readyDraft struct {
	number, page    int
	tagged          bool
	prompt          string
	options, labels []string
	marked, bold    []int
	answer          string
	issues          []string
	promptMore      []string
	optionMore      map[int][]string
}

func readyAppendLines(head string, more []string) string {
	if head == "" {
		return strings.Join(more, " ")
	}
	return strings.Join(append([]string{head}, more...), " ")
}

func (d *readyDraft) continueLine(line sourceLine, text string) {
	d.noteWordObject(line)
	last := len(d.options) - 1
	if last < 0 {
		d.promptMore = append(d.promptMore, text)
		return
	}
	if d.optionMore == nil {
		d.optionMore = make(map[int][]string)
	}
	d.optionMore[last] = append(d.optionMore[last], text)
	// Options arrive in document order; repeated wrapped highlights can only
	// duplicate the final mark. Avoid rescanning earlier choices per line.
	if line.Marked && (len(d.marked) == 0 || d.marked[len(d.marked)-1] != last) {
		d.marked = append(d.marked, last)
	}
}

func readyAnswerIndexes(answer string, options, labels []string) []int {
	var out []int
	tokens := strings.FieldsFunc(strings.ToUpper(answer), func(r rune) bool { return r == ',' || r == ';' || r == '/' || unicode.IsSpace(r) })
	if len(tokens) == 0 {
		return nil
	}
	// A malformed file can have many options or answer tokens. Build first-index
	// lookups once rather than multiply option/label scans by token count.
	labelIndex := make(map[string]int, len(labels))
	for i, label := range labels {
		if _, ok := labelIndex[label]; !ok {
			labelIndex[label] = i
		}
	}
	optionIndex := make(map[string]int, len(options))
	for i, option := range options {
		key := normText(option)
		if _, ok := optionIndex[key]; !ok {
			optionIndex[key] = i
		}
	}
	find := func(token string) int {
		if i := letterIndex(token, nil); i >= 0 {
			return i
		}
		if i, ok := optionIndex[normText(token)]; ok {
			return i
		}
		return -1
	}
	seen := make(map[int]bool)
	for _, token := range tokens {
		token = strings.Trim(token, ".()")
		label := token
		if n, err := strconv.Atoi(token); err == nil && n >= 1 && n <= 8 {
			label = string(rune('A' + n - 1))
		}
		i, ok := labelIndex[label]
		if !ok {
			i = find(token)
		}
		if i < 0 || i >= len(options) {
			if whole := find(answer); whole >= 0 && whole < len(options) {
				return []int{whole}
			}
			return nil
		}
		if !seen[i] {
			out = append(out, i)
			seen[i] = true
		}
	}
	slices.Sort(out)
	return out
}

func readyFinalize(d *readyDraft, key string) readyItem {
	// Join once: a PDF can wrap one prompt or option across thousands of
	// lines. Repeated concatenation makes an otherwise bounded file quadratic.
	if len(d.promptMore) > 0 {
		d.prompt = readyAppendLines(d.prompt, d.promptMore)
		d.promptMore = nil
	}
	for index, more := range d.optionMore {
		d.options[index] = readyAppendLines(d.options[index], more)
	}
	d.optionMore = nil
	q := Question{Type: TMCQ, Prompt: d.prompt, Options: d.options, SourcePage: d.page}
	issues := append([]string{}, d.issues...)
	if d.answer != "" && key != "" && normText(d.answer) != normText(key) {
		issues = append(issues, "conflicting_answers")
	}
	if d.answer != "" {
		key = d.answer
	}
	correct := append([]int{}, d.marked...)
	if len(d.options) == 0 {
		q.Type = TFill
		q.Options = nil
		q.Answers = []string{""}
		if key == "" {
			issues = append(issues, "missing_answer")
		}
	}
	slices.Sort(correct)
	correct = slices.Compact(correct)
	if key != "" {
		fromKey := readyAnswerIndexes(key, d.options, d.labels)
		if len(d.options) == 0 {
			q.Type = TFill
			q.Options = nil
			q.Answers = []string{key}
		}
		if len(fromKey) == 0 && len(d.options) > 0 {
			issues = append(issues, "missing_answer")
		}
		if len(correct) > 0 && len(fromKey) > 0 && !slices.Equal(correct, fromKey) {
			issues = append(issues, "conflicting_answers")
		}
		correct = fromKey
	} else if len(correct) == 0 && len(d.bold) == 1 && len(d.options) > 1 {
		correct = d.bold
	}
	if q.Type == TMCQ {
		if len(correct) > 1 {
			q.Type = TMulti
			q.CorrectIndexes = correct
		} else if len(correct) == 1 {
			i := correct[0]
			q.CorrectIndex = &i
		} else {
			issues = append(issues, "missing_answer")
		}
		if options, ok := cleanList(d.options, maxOption); !ok || len(options) < 2 || len(options) > 6 {
			issues = append(issues, "bad_options")
		} else if !distinctFold(options) && !slices.Contains(issues, "duplicate_option") {
			issues = append(issues, "duplicate_option")
		}
		if key == "" && len(correct) == len(d.options) && len(correct) > 1 {
			issues = append(issues, "conflicting_answers")
		}
	}
	if slices.Contains(issues, "conflicting_answers") {
		q.CorrectIndex = nil
		q.CorrectIndexes = nil
	}
	if !slices.Contains(issues, "missing_answer") && !slices.Contains(issues, "conflicting_answers") {
		if _, err := Normalize(q, 1); err != nil {
			if e, ok := err.(*ValidationError); ok {
				issues = append(issues, e.Code)
			} else {
				issues = append(issues, "invalid")
			}
		}
	} else if strings.TrimSpace(q.Prompt) == "" || len([]rune(q.Prompt)) > maxPrompt {
		issues = append(issues, "bad_prompt")
	}
	return readyItem{Number: d.number, Page: d.page, Question: q, Issues: slices.Compact(issues)}
}

func parseReadyLines(lines []sourceLine) []readyItem {
	// Legacy exam exports use ??? for questions and -/+ for choices. Only + is an answer key.
	number, option := 0, 0
	legacy := false
	normalized := append([]sourceLine(nil), lines...)
	for i, line := range normalized {
		text := strings.TrimSpace(line.Text)
		if strings.HasPrefix(text, "???") {
			number++
			option = 0
			legacy = true
			normalized[i].Text = fmt.Sprintf("%d. %s", number, strings.TrimSpace(strings.TrimPrefix(text, "???")))
		} else if legacy && (strings.HasPrefix(text, "-") || strings.HasPrefix(text, "+")) && option < 8 {
			marked := strings.HasPrefix(text, "+")
			normalized[i].Text = fmt.Sprintf("%c) %s", 'A'+option, strings.TrimSpace(text[1:]))
			normalized[i].Marked = normalized[i].Marked || marked
			option++
		}
	}
	lines = normalized
	var drafts []*readyDraft
	var cur *readyDraft
	keys := map[int]string{}
	keySection := false
	for _, line := range lines {
		text := strings.TrimSpace(line.Text)
		if text == "" {
			continue
		}
		// Number question records in document order. The tag suffix does not specify a key.
		if tag := readyBankTag.FindStringIndex(text); tag != nil && tag[0] == 0 {
			value := strings.TrimSpace(text[tag[1]:])
			if !strings.EqualFold(text[:tag[1]], "<variant>") {
				if len(drafts) > readyMaxQuestions {
					break
				}
				cur = &readyDraft{number: len(drafts) + 1, page: line.Page, prompt: value, tagged: true}
				drafts = append(drafts, cur)
				keySection = false
			} else if cur != nil && cur.tagged {
				index := len(cur.options)
				cur.options = append(cur.options, value)
				cur.labels = append(cur.labels, string(rune('A'+index)))
				if line.Marked {
					cur.marked = append(cur.marked, index)
				}
			}
			if cur != nil {
				cur.noteWordObject(line)
			}
			continue
		}
		if readyKeyHeading.MatchString(text) {
			keySection = true
			continue
		}
		if keySection {
			for _, m := range readyKeyPair.FindAllStringSubmatch(text, -1) {
				n, _ := strconv.Atoi(m[1])
				if old := keys[n]; old != "" && old != m[2] {
					keys[n] = "?"
				} else {
					keys[n] = m[2]
				}
			}
			continue
		}
		if m := readyAnswer.FindStringSubmatch(text); m != nil && cur != nil {
			cur.noteWordObject(line)
			if cur.answer != "" && cur.answer != m[1] {
				cur.issues = append(cur.issues, "conflicting_answers")
			}
			cur.answer = m[1]
			continue
		}
		if cur != nil && cur.tagged {
			cur.continueLine(line, text)
			continue
		}
		cleaned, explicit := stripMarker(text)
		if m := readyOption.FindStringSubmatch(cleaned); m != nil && cur != nil {
			cur.noteWordObject(line)
			value, marker := stripMarker(m[2])
			label := strings.ToUpper(m[1])
			if slices.Contains(cur.labels, label) {
				cur.issues = append(cur.issues, "duplicate_option")
			}
			index := len(cur.options)
			cur.options = append(cur.options, value)
			cur.labels = append(cur.labels, label)
			if explicit || marker || line.Marked {
				cur.marked = append(cur.marked, index)
			}
			if line.Bold {
				cur.bold = append(cur.bold, index)
			}
			continue
		}
		number, prompt := 0, ""
		if m := readyQuestion.FindStringSubmatch(text); m != nil {
			number, _ = strconv.Atoi(m[1])
			prompt = m[2]
		} else if m := readyNamedQuestion.FindStringSubmatch(text); m != nil {
			number = len(drafts) + 1
			prompt = m[1]
		} else if strings.HasSuffix(text, "?") && (cur == nil || len(cur.options) > 0 || cur.answer != "") {
			number = len(drafts) + 1
			prompt = text
		}
		if prompt != "" {
			if len(drafts) > readyMaxQuestions {
				break
			}
			cur = &readyDraft{number: number, page: line.Page, prompt: prompt}
			cur.noteWordObject(line)
			drafts = append(drafts, cur)
			continue
		}
		if cur != nil {
			cur.continueLine(line, text)
		}
	}
	counts := map[int]int{}
	for _, d := range drafts {
		counts[d.number]++
	}
	out := make([]readyItem, 0, len(drafts))
	for _, d := range drafts {
		key := keys[d.number]
		if key != "" && counts[d.number] > 1 {
			d.issues = append(d.issues, "conflicting_answers")
			key = ""
		}
		out = append(out, readyFinalize(d, key))
	}
	return out
}

func importReady(w http.ResponseWriter, r *http.Request, u *auth.User) {
	if !needConsent(w, r, u) {
		return
	}
	data, err := readOne(w, r, "file", readyMaxBytes)
	if err != nil {
		if err == errTooLarge {
			readyFail(w, r, "too_large", http.StatusRequestEntityTooLarge)
		} else {
			readyFail(w, r, "invalid", http.StatusBadRequest)
		}
		return
	}
	result, err := readyBytesContext(r.Context(), data)
	if err != nil {
		readyFail(w, r, readyErrorCode(err), http.StatusUnprocessableEntity)
		return
	}
	if len(result.Items) > readyMaxQuestions {
		readyFail(w, r, "questions", http.StatusUnprocessableEntity)
		return
	}
	if len(result.Items) == 0 {
		readyFail(w, r, "empty", http.StatusUnprocessableEntity)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

func readyBytesContext(ctx context.Context, data []byte) (readyResult, error) {
	result := readyResult{Items: []readyItem{}}
	var err error
	switch {
	case bytes.HasPrefix(data, []byte("%PDF-")):
		result.Kind = "pdf"
		var lines []sourceLine
		lines, result.Pages, err = readyPDFContext(ctx, data)
		if err == nil {
			result.Items = parseReadyLines(lines)
		}
	case isZip(data):
		o, e := openOOXML(data)
		if e != nil {
			err = e
			break
		}
		if o.has("word/document.xml") {
			result.Kind = "docx"
			var lines []sourceLine
			lines, err = readyDOCX(data)
			if err == nil {
				result.Items = parseReadyLines(lines)
			}
		} else if o.has("xl/workbook.xml") {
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

func readyErrorCode(err error) string {
	switch err {
	case errType:
		return "type"
	case errScanned:
		return "scanned"
	case errTooManyPages:
		return "pages"
	default:
		return "invalid"
	}
}
func readyFail(w http.ResponseWriter, r *http.Request, code string, status int) {
	kk, ru := "Файлды оқу мүмкін болмады. Басқа файлды жүктеңіз.", "Не удалось прочитать файл. Загрузите другой файл."
	switch code {
	case "type":
		kk = "Word (.docx), PDF немесе Excel (.xlsx) файлын таңдаңыз."
		ru = "Выберите Word (.docx), PDF или Excel (.xlsx)."
	case "too_large":
		kk = "Файл 4 МБ-тан аспасын."
		ru = "Размер файла — до 4 МБ."
	case "pages":
		kk = "PDF 100 беттен аспасын. Файлды бөліп жүктеңіз."
		ru = "В PDF не больше 100 страниц. Разделите файл."
	case "scanned":
		kk = "Бұл PDF-те оқылатын мәтін жоқ. Мәтіні таңдалатын PDF немесе Word файлын жүктеңіз."
		ru = "В PDF нет читаемого текста. Загрузите PDF с текстовым слоем или Word."
	case "questions":
		kk = "Файлда 2000-нан көп сұрақ бар. Файлды бөліп жүктеңіз."
		ru = "В файле больше 2000 вопросов. Разделите файл."
	case "empty":
		kk = "Дайын сұрақтар табылмады. Сұрақтар нөмірленіп, жауап нұсқалары A), B) түрінде берілсін."
		ru = "Готовые вопросы не найдены. Пронумеруйте вопросы и обозначьте варианты A), B)."
	}
	httpx.Error(w, r, status, "ready_"+code, httpx.Msg{KK: kk, RU: ru})
}

func readyXLSX(data []byte) ([]readyItem, error) {
	rows, err := readSheet(data)
	if err != nil {
		return nil, err
	}
	c, start := detectColumns(rows)
	var out []readyItem
	for i := start; i < len(rows) && len(out) <= readyMaxQuestions; i++ {
		row := rows[i]
		d := &readyDraft{number: i + 1, prompt: cell(row, c.question), answer: cell(row, c.correct)}
		for j, col := range c.options {
			value, marked := stripMarker(cell(row, col))
			if value != "" {
				index := len(d.options)
				d.options = append(d.options, value)
				d.labels = append(d.labels, string(rune('A'+j)))
				if marked {
					d.marked = append(d.marked, index)
				}
			}
		}
		if d.prompt == "" && len(d.options) == 0 && d.answer == "" {
			continue
		}
		item := readyFinalize(d, "")
		typ := normType(cell(row, c.typ))
		if typ == TTrueFalse {
			item.Question = Question{Type: typ, Prompt: d.prompt, CorrectBool: parseBool(d.answer)}
			item.Issues = nil
			if item.Question.CorrectBool == nil {
				item.Issues = []string{"missing_answer"}
			}
		} else if typ == TFill {
			item.Question = Question{Type: typ, Prompt: d.prompt, Answers: strings.FieldsFunc(d.answer, func(r rune) bool { return r == '|' || r == ';' })}
			item.Issues = nil
			if len(item.Question.Answers) == 0 {
				item.Question.Answers = []string{""}
				item.Issues = []string{"missing_answer"}
			}
		} else if typ != "" && typ != TMCQ && typ != TMulti {
			qs, warns := importRows([][]string{rows[max(0, start-1)], row})
			if len(qs) == 1 && len(warns) == 0 {
				item.Question = qs[0]
				item.Issues = nil
			} else {
				item.Issues = append(item.Issues, "bad_type")
			}
		}
		if typ == TMulti && item.Question.Type == TMCQ && item.Question.CorrectIndex != nil {
			item.Question.Type = TMulti
			item.Question.CorrectIndexes = []int{*item.Question.CorrectIndex}
			item.Question.CorrectIndex = nil
		}
		if seconds, err := strconv.Atoi(cell(row, c.time)); err == nil {
			item.Question.TimeLimit = seconds
		}
		item.Question.Explanation = cell(row, c.explanation)
		out = append(out, item)
	}
	return out, nil
}
