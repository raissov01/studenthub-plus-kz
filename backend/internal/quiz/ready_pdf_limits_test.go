package quiz

import (
	"fmt"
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
