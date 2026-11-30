package quiz

import (
	"bytes"
	"fmt"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func readyText(s string) []sourceLine {
	var lines []sourceLine
	for _, line := range strings.Split(s, "\n") {
		lines = append(lines, sourceLine{Text: line})
	}
	return lines
}
func TestReadyQuestionsKeepTextAndNeverGuessKeys(t *testing.T) {
	items := parseReadyLines(readyText("1. Сұрақтың түпнұсқасы?\nA) Бірінші\nB) Екінші\nЖауап: B\n2. Тағы бір сұрақ\nA) Жауап 1\nB) Жауап 2"))
	if len(items) != 2 || items[0].Question.Prompt != "Сұрақтың түпнұсқасы?" || !reflect.DeepEqual(items[0].Question.Options, []string{"Бірінші", "Екінші"}) || *items[0].Question.CorrectIndex != 1 || len(items[0].Issues) != 0 {
		t.Fatalf("text changed: %+v", items)
	}
	if items[1].Question.CorrectIndex != nil || !slices.Contains(items[1].Issues, "missing_answer") {
		t.Fatal("missing key was guessed", items[1])
	}
	multi := parseReadyLines(readyText("1. Екеуін таңдаңыз\nA) * Бір\nB) Екі\nC) * Үш"))
	if len(multi) != 1 || multi[0].Question.Type != TMulti || !reflect.DeepEqual(multi[0].Question.CorrectIndexes, []int{0, 2}) {
		t.Fatal("multiple correct markers lost", multi)
	}
	conflict := parseReadyLines(readyText("1. Қайсысы?\nA) * Бір\nB) Екі\nЖауап: B"))[0]
	if conflict.Question.CorrectIndex != nil || !slices.Contains(conflict.Issues, "conflicting_answers") {
		t.Fatal("conflicting key was trusted", conflict)
	}
	keys := parseReadyLines(readyText("1. One?\nA) Left\nB) Right\n2. Two?\nA) Up\nB) Down\nAnswer key\n1-B; 2-A"))
	if *keys[0].Question.CorrectIndex != 1 || *keys[1].Question.CorrectIndex != 0 {
		t.Fatal("answer key section", keys)
	}
}

func TestReadyMultipleAnswerKeys(t *testing.T) {
	items := parseReadyLines(readyText("1. First?\nA) One\nB) Two\nC) Three\n2. Second?\nA) Left\nB) Right\nAnswer key\n1-A,C; 2-B"))
	if len(items) != 2 || !reflect.DeepEqual(items[0].Question.CorrectIndexes, []int{0, 2}) || items[1].Question.CorrectIndex == nil || *items[1].Question.CorrectIndex != 1 {
		t.Fatal(items)
	}
}

func TestReadyDOCXHighlightAndAutomaticNumbering(t *testing.T) {
	doc := `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`
	para := func(level int, value, props string) string {
		return fmt.Sprintf(`<w:p><w:pPr><w:numPr><w:ilvl w:val="%d"/><w:numId w:val="1"/></w:numPr></w:pPr><w:r><w:rPr>%s</w:rPr><w:t>%s</w:t></w:r></w:p>`, level, props, value)
	}
	doc += para(0, "Original question?", "") + para(1, "Wrong", "") + para(1, "Correct", `<w:highlight w:val="green"/>`) + para(0, "Second question?", "") + para(1, "First", `<w:b/>`) + para(1, "Second", "") + `</w:body></w:document>`
	data := zipOf(t, map[string]string{"word/document.xml": doc, "word/numbering.xml": `<w:numbering xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:abstractNum w:abstractNumId="0"><w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="decimal"/></w:lvl><w:lvl w:ilvl="1"><w:start w:val="1"/><w:numFmt w:val="lowerLetter"/></w:lvl></w:abstractNum><w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num></w:numbering>`})
	lines, err := readyDOCX(data)
	if err != nil {
		t.Fatal(err)
	}
	items := parseReadyLines(lines)
	if len(items) != 2 || items[0].Number != 1 || items[1].Number != 2 || *items[0].Question.CorrectIndex != 1 || *items[1].Question.CorrectIndex != 0 || items[0].Question.Prompt != "Original question?" {
		t.Fatalf("numbering/highlight: %+v lines=%+v", items, lines)
	}
}

func TestReadyPDFColoredAnswer(t *testing.T) {
	// A real PDF content stream: green shading behind B, black text. No answer-key text.
	stream := "0 1 0 rg 38 772 130 12 re f 0 0 0 rg BT /F1 10 Tf 40 800 Td 12 TL (1. Original question?) Tj T* (A\\) First answer) Tj T* (B\\) Second answer) Tj ET"
	objects := []string{"<</Type/Catalog/Pages 2 0 R>>", "<</Type/Pages/Kids[4 0 R]/Count 1>>", "<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>", "<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]/Resources<</Font<</F1 3 0 R>>>>/Contents 5 0 R>>", fmt.Sprintf("<</Length %d>>\nstream\n%s\nendstream", len(stream), stream)}
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := []int{}
	for i, o := range objects {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 6\n0000000000 65535 f \n")
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<</Size 6/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", xref)
	lines, _, err := readyPDF(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	items := parseReadyLines(lines)
	if len(items) != 1 || items[0].Question.CorrectIndex == nil || *items[0].Question.CorrectIndex != 1 || len(items[0].Issues) > 0 {
		t.Fatalf("colored answer lost: %+v, lines=%+v", items, lines)
	}
}

func TestReadyNeedsConsentBeforeReadingFile(t *testing.T) {
	w := httptest.NewRecorder()
	importReady(w, httptest.NewRequest("POST", "/api/quiz/import/ready", strings.NewReader("unread")), &auth.User{})
	if w.Code != 403 || errCode(w) != "consent_required" {
		t.Fatal(w.Code, w.Body)
	}
}

func TestReadyPDFAndXLSXPreserveQuestions(t *testing.T) {
	lines, pages, err := readyPDF(mustPDF(t, []string{"1. Original question?", "A) First answer", "B) Second answer", "Answer: B"}))
	if err != nil || pages != 1 {
		t.Fatal(pages, err)
	}
	items := parseReadyLines(lines)
	if len(items) != 1 || items[0].Page != 1 || *items[0].Question.CorrectIndex != 1 || len(items[0].Issues) != 0 {
		t.Fatal(items)
	}
	xlsx, err := writeXLSX(templateRows)
	if err != nil {
		t.Fatal(err)
	}
	items, err = readyXLSX(xlsx)
	if err != nil || len(items) != 5 || items[1].Question.Type != TMulti || len(items[1].Question.CorrectIndexes) != 2 || len(items[3].Question.Answers) != 3 || items[0].Question.TimeLimit != 20 {
		t.Fatalf("Excel: %+v %v", items, err)
	}
	// Sparse columns retain the correct original label and do not default to A.
	xlsx, _ = writeXLSX([][]string{{"Question", "Option A", "Option B", "Option C", "Correct"}, {"Sparse?", "One", "", "Three", "C"}, {"Unknown?", "One", "Two", "", ""}})
	items, err = readyXLSX(xlsx)
	if err != nil || len(items) != 2 || *items[0].Question.CorrectIndex != 1 || items[1].Question.CorrectIndex != nil {
		t.Fatal("sparse/unknown", items, err)
	}
}

func TestReadyPreviewAuthConsentAndSave(t *testing.T) {
	uid := newUser(t)
	file := mustDocx(t, "1. Original question?\nA) First\nB) Second\nAnswer: B")
	parts := []part{{"file", "test.docx", file}}
	if w := doMultipart(t, "/api/quiz/import/ready", 0, parts); w.Code != 401 {
		t.Fatal("anonymous", w.Code, w.Body)
	}
	before := count(t, "select count(*) from quizzes where user_id=$1", uid)
	w := doMultipart(t, "/api/quiz/import/ready", uid, parts)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	result := decode[readyResult](t, w)
	if count(t, "select count(*) from quizzes where user_id=$1", uid) != before {
		t.Fatal("preview saved a quiz")
	}
	w = do(t, "POST", "/api/quiz/quizzes?source=document", uid, map[string]any{"title": "Document", "questions": []Question{result.Items[0].Question}})
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"source":"document"`) {
		t.Fatal("document save", w.Code, w.Body)
	}
	// Hostile files are rejected by the same route without raw parser errors.
	for name, data := range hostilePDFs(t) {
		w := doMultipart(t, "/api/quiz/import/ready", uid, []part{{"file", name + ".pdf", data}})
		if w.Code < 400 || strings.Contains(w.Body.String(), "panic") {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	for _, c := range []struct {
		data []byte
		code int
		kind string
	}{{[]byte("old Word document"), 422, "ready_type"}, {make([]byte, readyMaxBytes+1), 413, "ready_too_large"}, {mustPDF(t, []string{}), 422, "ready_scanned"}} {
		w := doMultipart(t, "/api/quiz/import/ready", uid, []part{{"file", "file.pdf", c.data}})
		if w.Code != c.code || errCode(w) != c.kind {
			t.Fatalf("bad input: %d %s", w.Code, w.Body)
		}
	}
}

func TestReadyLargeQuestionBankAndLimit(t *testing.T) {
	uid := newUser(t)
	var text strings.Builder
	for i := 1; i <= 475; i++ {
		fmt.Fprintf(&text, "%d. Original question %d?\nA) First\nB) Second\nAnswer: B\n", i, i)
	}
	w := doMultipart(t, "/api/quiz/import/ready", uid, []part{{"file", "bank.docx", mustDocx(t, text.String())}})
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	r := decode[readyResult](t, w)
	qs := make([]Question, len(r.Items))
	for i, item := range r.Items {
		qs[i] = item.Question
	}
	if len(qs) != 475 {
		t.Fatal("question bank truncated", len(qs))
	}
	w = do(t, "POST", "/api/quiz/quizzes?source=document", uid, map[string]any{"title": "475 questions", "questions": qs})
	if w.Code != 201 {
		t.Fatal("large quiz save", w.Code, w.Body)
	}
	for len(qs) <= MaxQuestions {
		qs = append(qs, qs[0])
	}
	if w = do(t, "POST", "/api/quiz/quizzes", uid, map[string]any{"title": "Too many", "questions": qs}); w.Code != 400 || errCode(w) != "too_many" {
		t.Fatal("question limit", w.Code, w.Body)
	}
}

func TestLegacyQuestionMarkersPreserveChoicesWithoutGuessingFirstAnswer(t *testing.T) {
	items := parseReadyLines(readyText("???Original question?\n-First\n-Second\n-Third\n???Another?\n+Explicit correct\n-Wrong"))
	if len(items) != 2 || len(items[0].Question.Options) != 3 || items[0].Question.CorrectIndex != nil || *items[1].Question.CorrectIndex != 0 {
		t.Fatal("legacy parser guessed an answer", items)
	}
}
