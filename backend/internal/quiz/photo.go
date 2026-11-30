package quiz

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
)

func isQuizPhoto(data []byte) bool {
	kind := sniffImage(data)
	return kind == "jpeg" || kind == "png" || kind == "webp"
}
func photoQuestions(ctx context.Context, data []byte) (string, error) {
	jpg, _, _, err := processImage(ctx, data, readyMaxBytes, notesImageSide, 600<<10)
	if err != nil {
		return "", err
	}
	system := transcribePrompt + " Preserve question numbering and answer choices. If a correct option is explicitly checked, circled or highlighted green, append ‘ ✅’ to that option. Do not determine correct answers yourself. Never invent text or answers."
	content := []map[string]any{{"type": "text", "text": "Transcribe the visible questions and answer markings."}, {"type": "image_url", "image_url": map[string]string{"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpg), "detail": "high"}}}
	text, err := complete(ctx, visionModel(), []chatMsg{{"system", system}, {"user", content}}, 4000, false)
	if err != nil {
		return "", err
	}
	if runes(text) < 20 || strings.Contains(text, "[?]") {
		return "", fmt.Errorf("photo unclear")
	}
	return clip(text, 8000), nil
}

func readySourceText(s string) []sourceLine {
	var lines []sourceLine
	for _, line := range strings.Split(s, "\n") {
		lines = append(lines, sourceLine{Text: line})
	}
	return lines
}
