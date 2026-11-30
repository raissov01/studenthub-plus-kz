package quiz

import "strings"

// IsReadyQuizText reports whether pasted text contains a parsed question with
// answer structure. An unkeyed list of prompts still needs a generation count.
func IsReadyQuizText(source string) bool {
	if !strings.Contains(source, "\n") {
		return false
	}
	for _, item := range parseReadyLines(readySourceText(source)) {
		if readyQuestionHasAnswerStructure(item.Question) {
			return true
		}
	}
	return false
}
