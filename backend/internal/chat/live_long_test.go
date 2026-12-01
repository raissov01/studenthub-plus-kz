package chat

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// Billable, not in CI: SIVA_TEST_LIVE_LLM=1 with provider keys. The web chat with a long history and the WhatsApp
// answer path (tools offered) through the real model layer.
func TestLiveLongChat(t *testing.T) {
	if os.Getenv("SIVA_TEST_LIVE_LLM") != "1" {
		t.Skip("set SIVA_TEST_LIVE_LLM=1")
	}
	t.Setenv("DATABASE_URL", "")
	t.Setenv("ALLOWED_HOSTS", "")
	long := strings.Repeat("Объясни подробно, как работает цикл Кальвина и чем он отличается от световой фазы. ", 18)
	body := `{"lang":"ru","messages":[{"role":"user","content":"` + long[:1500] + `"},{"role":"assistant","content":"Цикл Кальвина фиксирует CO2 в строме хлоропласта."},{"role":"user","content":"А теперь составь план подготовки к экзамену по биологии на неделю, с распределением по дням и кратким описанием каждого дня."}],"profile":{"spec":"agro","course":"2"}}`
	r := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(body))
	r.Header.Set("Origin", "http://localhost")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	start := time.Now()
	Handle(w, r)
	t.Logf("RESULT web_chat: status=%d bytes=%d latency=%dms body_head=%.80q", w.Code, w.Body.Len(), time.Since(start).Milliseconds(), w.Body.String())
	if w.Code != 200 || w.Body.Len() < 200 || strings.Contains(w.Body.String(), `"text":""`) {
		t.Fatal("web chat failed")
	}
	start = time.Now()
	out, err := WhatsAppAnswer(context.Background(), "ru", WAPublic, "Какая погода в Астане и сколько будет 100 долларов в тенге? Ответь коротко.", Tone{}, nil)
	t.Logf("RESULT wa_answer_tools: chars=%d err=%v latency=%dms", len([]rune(out)), err, time.Since(start).Milliseconds())
	if err != nil || strings.TrimSpace(out) == "" {
		t.Fatal("whatsapp answer failed")
	}
}
