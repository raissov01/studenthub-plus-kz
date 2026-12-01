package quiz

import (
	"context"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/llm"
	"os"
	"strings"
	"testing"
	"time"
)

// Billable, not in CI: SIVA_TEST_LIVE_LLM=1 with provider keys. Long realistic inputs through the real callers;
// the router's own log line (provider, model, latency, tokens, finish) is the evidence, RESULT lines the verdict.
func liveSource() string {
	para := "Клетка является основной структурной и функциональной единицей живых организмов. Мембрана регулирует транспорт веществ. Митохондрии синтезируют АТФ в процессе клеточного дыхания. Рибосомы осуществляют синтез белка на матрице иРНК. Ядро содержит ДНК и управляет делением клетки. Хлоропласты проводят фотосинтез: световая фаза идёт на мембранах тилакоидов, темновая в строме. Эндоплазматическая сеть участвует в синтезе липидов и белков. Аппарат Гольджи модифицирует и сортирует вещества. Лизосомы переваривают макромолекулы. Цитоскелет поддерживает форму клетки и обеспечивает движение органелл. "
	var sb strings.Builder
	for i := 1; sb.Len() < 14000; i++ {
		sb.WriteString(strings.Replace(para, "Клетка", "Клетка (раздел "+itoa(int64(i))+")", 1))
		if i%4 == 0 {
			sb.WriteString("\n\n")
		}
	}
	return sb.String()
}

func TestLiveLongInputs(t *testing.T) {
	if os.Getenv("SIVA_TEST_LIVE_LLM") != "1" {
		t.Skip("set SIVA_TEST_LIVE_LLM=1")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	src := liveSource()
	o := GenOptions{Count: 10, Difficulty: "medium", Types: []string{TMCQ, TMulti, TTrueFalse}, Lang: "ru"}

	t.Run("generate_10_from_14k_notes", func(t *testing.T) {
		start := time.Now()
		title, got, dropped, err := generateQuestions(ctx, src, o)
		t.Logf("RESULT generate: questions=%d dropped=%d title=%q err=%v latency=%dms", len(got), dropped, title, err, time.Since(start).Milliseconds())
		if err != nil || len(got) < 5 {
			t.Fatal("generation failed")
		}
		_ = got
	})
	t.Run("summary_2000", func(t *testing.T) {
		start := time.Now()
		content, err := complete(ctx, llm.RoleDefault, []chatMsg{{"system", summarySystemPrompt("ru")}, {"user", "<notes>\n" + src + "\n</notes>"}}, 2000, true)
		var pts int
		if err == nil {
			_, p, _, perr := parseAISummary(content, normQuote(src), "ru")
			pts, err = len(p), perr
		}
		t.Logf("RESULT summary: points=%d bytes=%d err=%v latency=%dms", pts, len(content), err, time.Since(start).Milliseconds())
		if err != nil || pts == 0 {
			t.Fatal("summary failed")
		}
	})
	t.Run("cards_10", func(t *testing.T) {
		start := time.Now()
		content, err := complete(ctx, llm.RoleDefault, []chatMsg{{"system", cardsSystemPrompt(o)}, {"user", "<notes>\n" + src + "\n</notes>"}}, min(200*o.Count+400, 8000), true)
		n := 0
		if err == nil {
			cs, _, perr := parseAICards(content, normQuote(src))
			n, err = len(cs), perr
		}
		t.Logf("RESULT cards: cards=%d err=%v latency=%dms", n, err, time.Since(start).Milliseconds())
		if err != nil || n == 0 {
			t.Fatal("cards failed")
		}
	})
	t.Run("explain_wrong_700", func(t *testing.T) {
		start := time.Now()
		a := wrongAnswer{Type: TMCQ, Prompt: "Где проходит световая фаза фотосинтеза?", Quote: "световая фаза идёт на мембранах тилакоидов",
			View: []byte(`{"options":["строма","мембраны тилакоидов","ядро","матрикс митохондрий"]}`), Key: []byte(`{"correctIndex":1}`)}
		content, err := complete(ctx, llm.RoleDefault, []chatMsg{{"system", explainSystemPrompt("ru", true)}, {"user", explainUserMsg(a)}}, 700, false)
		t.Logf("RESULT explain: chars=%d err=%v latency=%dms", len([]rune(content)), err, time.Since(start).Milliseconds())
		if err != nil || len(strings.TrimSpace(content)) < 40 {
			t.Fatal("explain failed")
		}
	})
	t.Run("wa_verify_10", func(t *testing.T) {
		_, mcq, _, gerr := generateQuestions(ctx, src, GenOptions{Count: 10, Difficulty: "medium", Types: []string{TMCQ}, Lang: "ru"})
		if gerr != nil || len(mcq) != 10 {
			t.Skipf("needs 10 MCQ: %d %v", len(mcq), gerr)
		}
		start := time.Now()
		v, err := verifyWAQuestions(ctx, src, GenOptions{Count: 10, Difficulty: "medium", Lang: "ru"}, mcq)
		t.Logf("RESULT wa_verify: verified=%d err=%v latency=%dms", len(v), err, time.Since(start).Milliseconds())
		if err != nil {
			t.Fatal(err)
		}
	})
	t.Run("photo", func(t *testing.T) {
		data, err := os.ReadFile(os.Getenv("LIVE_PHOTO"))
		if err != nil {
			t.Skip("LIVE_PHOTO not set")
		}
		start := time.Now()
		text, err := readPhoto(ctx, data, false)
		t.Logf("RESULT photo: chars=%d err=%v tooLong=%v latency=%dms", len([]rune(text)), err, err == ErrPhotoSourceTooLong, time.Since(start).Milliseconds())
		if err != nil {
			t.Fatal(err)
		}
	})
}
