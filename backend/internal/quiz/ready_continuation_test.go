package quiz

import (
	"strings"
	"testing"
)

func TestReadyWrappedBankPreservesFullLinesKeysAndIssues(t *testing.T) {
	lines := []sourceLine{{Text: "<question1>Original heading"}}
	for i := 0; i < 1200; i++ {
		lines = append(lines, sourceLine{Text: "wrapped prompt", UnsupportedWordObject: i == 600})
	}
	lines = append(lines, sourceLine{Text: "<variant>Original choice"})
	for i := 0; i < 1200; i++ {
		lines = append(lines, sourceLine{Text: "wrapped choice"})
	}
	lines = append(lines, sourceLine{Text: "<variant>Other choice"}, sourceLine{Text: "Answer: B"}, sourceLine{Text: "<question2>"}, sourceLine{Text: "Question supplied on next line"}, sourceLine{Text: "<variant>"}, sourceLine{Text: "m/n"}, sourceLine{Text: "<variant>n/m"}, sourceLine{Text: "Answer: A"})
	items := parseReadyLines(lines)
	if len(items) != 2 {
		t.Fatalf("wrapped bank became%d questions", len(items))
	}
	first := items[0]
	if first.Question.Prompt != "Original heading"+strings.Repeat(" wrapped prompt", 1200) || first.Question.Options[0] != "Original choice"+strings.Repeat(" wrapped choice", 1200) {
		t.Fatal("continuation text changed")
	}
	if first.Question.CorrectIndex == nil || *first.Question.CorrectIndex != 1 {
		t.Fatal("explicit key was lost")
	}
	found := false
	for _, issue := range first.Issues {
		found = found || issue == unsupportedWordObject
	}
	if !found {
		t.Fatal("source warning was lost")
	}
	second := items[1].Question
	if second.Prompt != "Question supplied on next line" || second.Options[0] != "m/n" || second.Options[1] != "n/m" || second.CorrectIndex == nil || *second.CorrectIndex != 0 {
		t.Fatal("empty tag line introduced whitespace or changed the key", second)
	}
}
