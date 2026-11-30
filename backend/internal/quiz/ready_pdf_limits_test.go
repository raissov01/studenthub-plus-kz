package quiz

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadyPDFLargeAcademicQuestionBank(t *testing.T) {
	const pageCount, questionCount = 53, 475
	pages := make([][]string, pageCount)
	for i := 0; i < questionCount; i++ {
		page := i * len(pages) / questionCount
		pages[page] = append(pages[page], fmt.Sprintf("%d. Which statement is most consistent with the framework described in this passage?", i+1))
		for choice := 'A'; choice <= 'E'; choice++ {
			pages[page] = append(pages[page], fmt.Sprintf("%c) Choice %c considers the evidence and explains the relationship between the two examples.", choice, choice))
		}
		pages[page] = append(pages[page], "Answer: C")
	}
	lines, gotPages, err := readyPDF(mustPDF(t, pages...))
	if err != nil || gotPages != pageCount {
		t.Fatalf("ready PDF: got %d pages and %v, want %d pages", gotPages, err, pageCount)
	}
	items := parseReadyLines(lines)
	if len(items) != questionCount {
		t.Fatalf("got %d questions, want %d", len(items), questionCount)
	}
	for i, item := range items {
		q := item.Question
		if len(q.Options) != 5 || q.CorrectIndex == nil || *q.CorrectIndex != 2 || !strings.Contains(q.Prompt, "framework described") {
			t.Fatalf("question %d lost text, choices or its answer: %+v", i+1, item)
		}
	}
}

func TestReadyPDFClassifiesBoldOncePerFont(t *testing.T) {
	text := strings.Repeat("Course notes mention history. ", 20)
	data := mustPDF(t, []string{text})
	run := func(font string) float64 {
		fixture := bytes.Replace(data, []byte("Helvetica"), []byte(font), 1)
		return testing.AllocsPerRun(3, func() {
			lines, _, err := readyPDF(fixture)
			if err != nil || len(lines) != 1 || !lines[0].Bold {
				t.Fatalf("font %q: lines=%+v err=%v", font, lines, err)
			}
		})
	}
	lower := run("helvboldx")
	mixed := run("HeLvBoLdX")
	if mixed > lower+32 {
		t.Fatalf("mixed-case font allocated per glyph: %g allocations vs %g", mixed, lower)
	}
}

func TestReadyPDFRequestCancellation(t *testing.T) {
	data := mustPDF(t, []string{"1. Original question?", "A) First answer", "B) Second answer", "Answer: B"})
	if result, err := readyBytes(data); err != nil || len(result.Items) != 1 {
		t.Fatalf("ordinary guest import: got %d items and %v", len(result.Items), err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/quiz/import/ready", bytes.NewReader(data))
	w := httptest.NewRecorder()
	importReady(w, r, waUser(1))
	if w.Code != http.StatusUnprocessableEntity || errCode(w) != "ready_invalid" {
		t.Fatalf("canceled web import: got %d %s", w.Code, w.Body)
	}

	result, err := readyBytesContext(ctx, data)
	if err != errZip || len(result.Items) != 0 {
		t.Fatalf("canceled guest import: got %d items and %v", len(result.Items), err)
	}
}
