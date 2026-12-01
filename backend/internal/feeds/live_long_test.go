package feeds

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Billable, not in CI: SIVA_TEST_LIVE_LLM=1 with provider keys. A long post through the strict-schema classifier.
func TestLiveLongClassify(t *testing.T) {
	if os.Getenv("SIVA_TEST_LIVE_LLM") != "1" {
		t.Skip("set SIVA_TEST_LIVE_LLM=1")
	}
	ai := NewAI(os.Getenv)
	if !ai.On() {
		t.Fatal("no key")
	}
	text := "Открыт приём заявок на программу академической мобильности Erasmus+ в Университет Вроцлава (Польша), весенний семестр 2027. Финансирование: стипендия 700 евро в месяц плюс проезд. Могут подать студенты бакалавриата 2-3 курсов из Казахстана, GPA от 3.0, английский B2. Дедлайн подачи заявок: 15 января 2027. Подать заявку: https://example.org/apply. " +
		strings.Repeat("Дополнительные условия участия описаны в положении о конкурсе; документы принимаются в электронном виде, отбор проводится в два этапа: рассмотрение портфолио и собеседование. ", 20)
	start := time.Now()
	r, u, err := ai.Classify(context.Background(), Post{URL: "https://t.me/x/1", Text: text}, Source{Name: "Test", Kind: "tg_public", Scope: "kz", Category: "other"}, time.Now())
	t.Logf("RESULT feeds_classify: relevant=%v category=%s deadline=%s tokens=%d/%d err=%v latency=%dms", r.IsRelevant, r.Category, r.Deadline, u.Prompt, u.Completion, err, time.Since(start).Milliseconds())
	if err != nil || !r.IsRelevant || r.Category == "" {
		t.Fatal("classify failed")
	}
}
