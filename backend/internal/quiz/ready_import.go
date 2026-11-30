package quiz

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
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
	prompt          string
	options, labels []string
	marked, bold    []int
	answer          string
	issues          []string
}

func readyJoin(a, b string) string {
	if a == "" {
		return b
	}
	return a + " " + b
}
func readyAnswerIndexes(answer string, options, labels []string) []int {
	var out []int
	tokens := strings.FieldsFunc(strings.ToUpper(answer), func(r rune) bool { return r == ',' || r == ';' || r == '/' || unicode.IsSpace(r) })
	if len(tokens) == 0 {
		return nil
	}
	for _, token := range tokens {
		token = strings.Trim(token, ".()")
		label := token
		if n, err := strconv.Atoi(token); err == nil && n >= 1 && n <= 8 {
			label = string(rune('A' + n - 1))
		}
		i := slices.Index(labels, label)
		if i < 0 {
			i = letterIndex(token, options)
		}
		if i < 0 || i >= len(options) {
			if whole := letterIndex(answer, options); whole >= 0 && whole < len(options) {
				return []int{whole}
			}
			return nil
		}
		if !slices.Contains(out, i) {
			out = append(out, i)
		}
	}
	slices.Sort(out)
	return out
}
func readyFinalize(d *readyDraft, key string) readyItem {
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
		if len(d.options) < 2 || len(d.options) > 6 {
			issues = append(issues, "bad_options")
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
			if cur.answer != "" && cur.answer != m[1] {
				cur.issues = append(cur.issues, "conflicting_answers")
			}
			cur.answer = m[1]
			continue
		}
		cleaned, explicit := stripMarker(text)
		if m := readyOption.FindStringSubmatch(cleaned); m != nil && cur != nil {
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
		} else if strings.HasSuffix(text, "?") && (cur == nil || len(cur.options) > 0) {
			number = len(drafts) + 1
			prompt = text
		}
		if prompt != "" {
			if len(drafts) > readyMaxQuestions {
				break
			}
			cur = &readyDraft{number: number, page: line.Page, prompt: prompt}
			drafts = append(drafts, cur)
			continue
		}
		if cur != nil {
			if len(cur.options) > 0 {
				last := len(cur.options) - 1
				cur.options[last] = readyJoin(cur.options[last], text)
				if line.Marked && !slices.Contains(cur.marked, last) {
					cur.marked = append(cur.marked, last)
				}
			} else {
				cur.prompt = readyJoin(cur.prompt, text)
			}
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

// DOCX runs retain highlighting/shading and bold emphasis; raw question text never goes through generation.
func readyDOCX(data []byte) ([]sourceLine, error) {
	o, err := openOOXML(data)
	if err != nil {
		return nil, err
	}
	doc, err := o.read("word/document.xml")
	if err != nil {
		return nil, err
	}
	lists := readyWordLists(o)
	counters := map[string]map[int]int{}
	listID := ""
	listLevel := 0
	charCount := 0
	d := xml.NewDecoder(bytes.NewReader(doc))
	var lines []sourceLine
	var paragraph, run strings.Builder
	inP, inRun, inText := false, false, false
	highlight, bold, pHighlight := false, false, false
	markedChars, boldChars, totalChars := 0, 0, 0
	flushRun := func() {
		s := run.String()
		paragraph.WriteString(s)
		n := len([]rune(strings.TrimSpace(s)))
		totalChars += n
		if highlight {
			markedChars += n
		}
		if bold {
			boldChars += n
		}
		run.Reset()
		highlight = false
		bold = false
	}
	flushP := func() {
		text := strings.TrimSpace(paragraph.String())
		if definition, ok := lists[listID][listLevel]; ok && text != "" {
			if counters[listID] == nil {
				counters[listID] = map[int]int{}
			}
			n := counters[listID][listLevel]
			if n == 0 {
				n = max(1, definition.start)
			}
			counters[listID][listLevel] = n + 1
			for level := range counters[listID] {
				if level > listLevel {
					delete(counters[listID], level)
				}
			}
			switch definition.format {
			case "decimal":
				if listLevel > 0 && n <= 8 {
					text = string(rune('A'+n-1)) + ") " + text
				} else {
					text = strconv.Itoa(n) + ". " + text
				}
			case "upperLetter", "lowerLetter":
				if n <= 8 {
					text = string(rune('A'+n-1)) + ") " + text
				}
			}
		}
		charCount += len([]rune(text))

		if text != "" {
			lines = append(lines, sourceLine{Text: text, Marked: pHighlight || (totalChars > 0 && markedChars*2 >= totalChars), Bold: totalChars > 0 && boldChars*10 >= totalChars*9})
		}
		paragraph.Reset()
		markedChars = 0
		boldChars = 0
		totalChars = 0
		pHighlight = false
		listID = ""
		listLevel = 0
	}
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errZip
		}
		switch t := token.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				if inP {
					flushP()
				}
				inP = true
			case "numId":
				listID = readyXMLAttr(t.Attr, "val")
			case "ilvl":
				listLevel, _ = strconv.Atoi(readyXMLAttr(t.Attr, "val"))
			case "r":
				if inRun {
					flushRun()
				}
				inRun = true
			case "t":
				inText = true
			case "tab":
				if inRun {
					run.WriteByte(' ')
				}
			case "br", "cr":
				if inRun {
					run.WriteByte(' ')
				}
			case "b":
				if inRun {
					bold = true
					for _, a := range t.Attr {
						if a.Name.Local == "val" && (a.Value == "0" || a.Value == "false") {
							bold = false
						}
					}
				}
			case "highlight":
				for _, a := range t.Attr {
					if a.Name.Local == "val" && a.Value != "none" && a.Value != "white" && a.Value != "black" {
						highlight = true
					}
				}
			case "shd":
				for _, a := range t.Attr {
					if a.Name.Local == "fill" && len(a.Value) == 6 {
						rgb := [3]float64{}
						valid := true
						for i := 0; i < 3; i++ {
							v, e := strconv.ParseUint(a.Value[i*2:i*2+2], 16, 8)
							if e != nil {
								valid = false
							}
							rgb[i] = float64(v) / 255
						}
						if valid && readyColored(rgb) {
							if inRun {
								highlight = true
							} else {
								pHighlight = true
							}
						}
					}
				}
			}
		case xml.CharData:
			if inText && inRun {
				run.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "r":
				flushRun()
				inRun = false
			case "p":
				if inRun {
					flushRun()
					inRun = false
				}
				flushP()
				inP = false
			}
		}
		if len(lines) > 60000 || charCount > 1500000 {
			return nil, errTooLarge
		}
	}
	return lines, nil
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
	result := readyResult{Items: []readyItem{}}
	switch {
	case bytes.HasPrefix(data, []byte("%PDF-")):
		result.Kind = "pdf"
		var lines []sourceLine
		lines, result.Pages, err = readyPDF(data)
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
	if err != nil {
		code := "invalid"
		if err == errType {
			code = "type"
		}
		if err == errScanned {
			code = "scanned"
		}
		if err == errTooManyPages {
			code = "pages"
		}
		readyFail(w, r, code, http.StatusUnprocessableEntity)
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
