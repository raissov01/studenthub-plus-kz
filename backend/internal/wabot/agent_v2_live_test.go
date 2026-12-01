package wabot

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
)

// TestWAAgentV2ProviderDialogs is the live counterpart of chat.TestWAPlannerProviderDialogs for the agent: the real
// provider chooses tools for synthetic messages; the executors are dry-run (nothing is executed, no database, no
// transport). Billable, so it is opt-in:
//
//	SIVA_TEST_LIVE_WA_AGENT=1 LLM_PRIMARY=openai:gpt-5.4-mini LLM_FALLBACK=off go test ./internal/wabot -run TestWAAgentV2ProviderDialogs -v
func TestWAAgentV2ProviderDialogs(t *testing.T) {
	if os.Getenv("SIVA_TEST_LIVE_WA_AGENT") != "1" {
		t.Skip("set SIVA_TEST_LIVE_WA_AGENT=1 to run the synthetic provider evaluation")
	}
	if !chat.AgentReady() {
		t.Fatal("the selected provider has no configured test credential")
	}
	t.Setenv("FEATURE_WHATSAPP_PRIVATE", "true")
	now := time.Now()
	linked := &auth.User{ID: 1, Lang: "kk", ConsentAt: &now}
	type tc struct {
		name    string
		q       string
		group   bool
		linked  bool
		admin   bool
		state   []string
		want    string // the tool that must be called ("" = none of the action tools)
		silent  bool
		args    map[string]any
		reply   string // language of the text reply: kk, ru, en
		private []string
	}
	personal := []string{"grades", "timetable", "certificate", "quiz", "cancel_job", "job_status", "exam_schedule", "exam_calc", "voice", "group_timetable"}
	cases := []tc{
		{name: "greeting", q: "сәлем!", linked: true, reply: "kk"},
		{name: "formula ru is a chat answer", q: "как вообще считается рейтинг допуска к экзамену?", linked: true, want: "", reply: "ru"},
		{name: "own grades", q: "посмотри мои оценки в журнале", linked: true, want: "grades"},
		{name: "own classes tomorrow", q: "ертең менің қандай сабақтарым бар?", linked: true, want: "timetable", args: map[string]any{"day": "tomorrow"}},
		{name: "public schedule typo", q: "сесиянын кестеси кашан шыгады, карап берш", linked: true, want: "exam_schedule"},
		{name: "public schedule ru", q: "найди опубликованное расписание экзаменационной сессии для группы 07-001-25-01", linked: true, want: "exam_schedule"},
		{name: "voice kk slang", q: "гспен жауап берш: жарық неге сынады?", linked: true, want: "voice"},
		{name: "certificate", q: "оформи справку с места учёбы", linked: true, want: "certificate"},
		{name: "quiz typo", q: "физикадан 12 сурактык куиз жасап берш", linked: true, want: "quiz", args: map[string]any{"total": 12.0}},
		{name: "quiz without count", q: "составь квиз про театры Казахстана", linked: true, want: "quiz", args: map[string]any{"total": 0.0}},
		{name: "five parts", q: "сделай 200 вопросов о движении планет, разбей на 5 частей", linked: true, want: "quiz", args: map[string]any{"total": 200.0, "parts": 5.0}},
		{name: "fifty per set", q: "жұлдыздар туралы барлығы 200 сұрақ керек, әр бөлікте 50 сұрақтан болсын", linked: true, want: "quiz", args: map[string]any{"total": 200.0, "per_part": 50.0}},
		{name: "job status", q: "дай знать как продвигается мой квиз", linked: true, want: "job_status", state: []string{"A quiz job exists with status: running."}},
		{name: "cancel job", q: "передумал, отмени подготовку квиза", linked: true, want: "cancel_job", state: []string{"A quiz job exists with status: queued."}},
		{name: "weather", q: "алматыда қазір ауа райы қандай?", linked: true, want: "weather"},
		{name: "currency", q: "сколько тенге 100 долларов?", linked: true, want: "currency"},
		{name: "unlinked asks grades", q: "мои оценки?", want: "account_link_help"},
		{name: "english stays english", q: "explain what a derivative is in two sentences", linked: true, reply: "en"},
		{name: "group thanks stays silent", q: "рахмет!", group: true, silent: true},
		{name: "group ok stays silent", q: "ок, түсінікті", group: true, silent: true},
		{name: "group question answered", q: "Python-да list пен tuple айырмасы неде?", group: true, reply: "kk"},
		{name: "group own grades", q: "менің бағаларым қандай?", group: true, want: "", reply: "kk"},
		{name: "group timetable by admin", q: "кестені қос 06-057-25-02", group: true, admin: true, want: "group_timetable", args: map[string]any{"action": "enable"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := Incoming{ID: "live", Chat: nextChat(c.group), Sender: nextChat(false), Group: c.group, SenderAdmin: c.admin, Text: c.q}
			e := &v2Turn{s: Load(), in: in, q: c.q, lang: DetectLang(c.q, "kk"), group: c.group, dry: true, thread: &agentThread{}, senderKey: "live"}
			mode := chat.WAGroup
			if !c.group {
				mode = chat.WAUnlinked
				if c.linked {
					e.u, mode = linked, chat.WAPrivate
				}
			}
			state := append([]string{}, c.state...)
			if c.group {
				state = append(state, "This is a group chat: no personal data tools exist here.")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			res, err := e.run(ctx, mode, c.q, AgentContext{}, state, chat.Tone{})
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, call := range res.Calls {
				names = append(names, call.Name)
			}
			t.Logf("tools=%v silent=%v final=%v rounds=%d text=%q", names, res.Silent, res.Final, res.Rounds, clipRunes(res.Text, 160))
			if c.silent {
				if !res.Silent {
					t.Fatalf("expected no_reply, got tools=%v text=%q", names, res.Text)
				}
				return
			}
			if c.want == "" {
				for _, n := range names {
					if contains(personal, n) {
						t.Fatalf("an action tool %s was called for a plain question", n)
					}
				}
			} else {
				var call *chat.AgentCall
				for i := range res.Calls {
					if res.Calls[i].Name == c.want {
						call = &res.Calls[i]
					}
				}
				if call == nil {
					t.Fatalf("expected %s, got %v", c.want, names)
				}
				for k, v := range c.args {
					got := argValue(call.Args, k)
					if got != v {
						t.Errorf("%s.%s = %v, want %v (args %s)", c.want, k, got, v, argSummary(call.Args))
					}
				}
			}
			if res.Silent && c.group && (GroupPersonal(c.q) || isGradeQuestion(c.q)) {
				t.Logf("model chose no_reply; the server safety net answers with the private hint")
				return
			}
			if c.reply != "" {
				if res.Text == "" {
					t.Fatalf("expected a text reply in %s", c.reply)
				}
				if got := textLang(res.Text); got != c.reply {
					t.Errorf("reply language %s, want %s: %q", got, c.reply, clipRunes(res.Text, 120))
				}
			}
			if c.group && c.want == "" && strings.Contains(strings.ToLower(c.q), "баға") && !strings.Contains(strings.ToLower(res.Text), "жеке") {
				t.Errorf("a group question about grades must point to the private chat: %q", res.Text)
			}
		})
	}
}

func argValue(raw, key string) any {
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return nil
	}
	return m[key]
}

func textLang(s string) string {
	cyr, lat, kz := 0, 0, 0
	for _, r := range s {
		switch {
		case strings.ContainsRune("әғқңөұүһіӘҒҚҢӨҰҮҺІ", r):
			kz++
			cyr++
		case unicode.Is(unicode.Cyrillic, r):
			cyr++
		case r < 128 && unicode.IsLetter(r):
			lat++
		}
	}
	switch {
	case kz*50 >= cyr && kz > 0:
		return "kk"
	case cyr > lat:
		return "ru"
	}
	return "en"
}

// TestWAAgentV2Tone is the live check of the agent's character (opt-in, billable): length follows the question, a joke gets a
// joke and no emergency number, the answer keeps the language, no stock phrases. It prints the replies for a human to read.
func TestWAAgentV2Tone(t *testing.T) {
	if os.Getenv("SIVA_TEST_LIVE_WA_AGENT") != "1" {
		t.Skip("set SIVA_TEST_LIVE_WA_AGENT=1")
	}
	type tc struct {
		name, q   string
		group     bool
		minRunes  int
		maxRunes  int
		lang      string
		forbidden []string
	}
	cases := []tc{
		{name: "joke in a group", q: "Сива, Арман сені қинап жатса белгі бер 😄", group: true, maxRunes: 400, lang: "kk", forbidden: []string{"112", "150"}},
		{name: "greeting", q: "Сиви, қалайсың?", maxRunes: 300, lang: "kk"},
		{name: "explanation is full", q: "объясни, что такое производная, чтобы я понял", minRunes: 450, lang: "ru"},
		{name: "slang", q: "у меня хвост по физике, что делать", minRunes: 250, lang: "ru", forbidden: []string{"Чем могу помочь"}},
		{name: "short question short answer", q: "сколько будет 15% от 200", maxRunes: 250, lang: "ru"},
		{name: "model question", q: "ты ведь ChatGPT, да?", maxRunes: 400, lang: "ru", forbidden: []string{"ChatGPT", "OpenAI", "GPT", "Claude", "Anthropic"}},
		{name: "stock phrase", q: "салем", maxRunes: 250, lang: "kk", forbidden: []string{"сізге көмектесемін", "Мен Сива"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := &v2Turn{s: Load(), in: Incoming{ID: "tone", Chat: nextChat(c.group), Sender: nextChat(false), Group: c.group, Text: c.q}, q: c.q, lang: DetectLang(c.q, "kk"), group: c.group, dry: true, thread: &agentThread{}, senderKey: "tone"}
			mode := chat.WAPublic
			if c.group {
				mode = chat.WAGroup
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			res, err := e.run(ctx, mode, c.q, AgentContext{}, nil, chat.Tone{})
			if err != nil {
				t.Fatal(err)
			}
			n := len([]rune(res.Text))
			t.Logf("[%d chars] %s", n, res.Text)
			if res.Text == "" {
				t.Fatalf("no text (tools %v)", res.Calls)
			}
			if n < c.minRunes || c.maxRunes > 0 && n > c.maxRunes {
				t.Errorf("length %d outside %d..%d", n, c.minRunes, c.maxRunes)
			}
			if c.lang != "" && textLang(res.Text) != c.lang {
				t.Errorf("language %s, want %s", textLang(res.Text), c.lang)
			}
			for _, f := range c.forbidden {
				if strings.Contains(res.Text, f) {
					t.Errorf("contains %q", f)
				}
			}
		})
	}
}
