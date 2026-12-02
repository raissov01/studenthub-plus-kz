package wabot

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
)

// The last safety layer before text becomes audio: a cheap model reads it and says whether it is profane. The word lists
// and the moderation API miss slang, transliteration and misspellings in Kazakh; a model does not. It sees only text that
// is about to be spoken, never ordinary replies. Failure is a refusal (fail-closed): audio cannot be taken back.
const speechClassifierPrompt = "Does this text contain profanity, obscenity, sexual insult or an insult aimed at a person, in Kazakh, Russian or English (including slang, transliteration, misspelling)? Answer only YES or NO."

var errSpeechClassifier = errors.New("speech classifier: unusable answer")

// speechLLMClassify asks the model (tests replace it); true means profane.
var speechLLMClassify = func(ctx context.Context, text string) (bool, error) {
	out, _, err := chat.Complete(ctx, chat.Completion{
		Messages:  []chat.Msg{{Role: "system", Content: speechClassifierPrompt}, {Role: "user", Content: "Text:\n\"\"\"\n" + text + "\n\"\"\""}},
		MaxTokens: 200,
	})
	if err != nil {
		return false, err
	}
	switch answer := strings.ToUpper(strings.TrimSpace(out)); {
	case strings.HasPrefix(answer, "YES"):
		return true, nil
	case strings.HasPrefix(answer, "NO"):
		return false, nil
	}
	return false, errSpeechClassifier
}

func speechLLMProfane(ctx context.Context, text string) (bool, error) {
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return speechLLMClassify(cctx, text)
}
