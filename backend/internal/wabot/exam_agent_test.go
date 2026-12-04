package wabot

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/llm"
)

// liveMemory returns what was remembered, so a test can see the history the next turn gets.
type liveMemory struct {
	fakeMemory
	mu    sync.Mutex
	turns []chat.Msg
}

func (l *liveMemory) Context(_ context.Context, _ Settings, r *ContextRequest) AgentContext {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !r.Group && r.Thread != nil {
		return AgentContext{Recent: r.Thread.History}
	}
	return AgentContext{Recent: append([]chat.Msg(nil), l.turns...)}
}

func (l *liveMemory) Remember(_ context.Context, _ Settings, r *ContextRequest, user, answer string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.remember = append(l.remember, user+"|"+answer)
	if r.Group {
		l.turns = append(l.turns, chat.Msg{Role: "user", Content: user}, chat.Msg{Role: "assistant", Content: answer})
	}
}

func useLiveMemory(t *testing.T) *liveMemory {
	t.Helper()
	mem := &liveMemory{}
	old := agentContextProvider
	agentContextProvider = mem
	t.Cleanup(func() { agentContextProvider = old })
	return mem
}

// examAsk records the exam lookups (the inner answer call) and fails on anything else.
type examAsk struct {
	mu    sync.Mutex
	codes []string
}

func useExamAsk(t *testing.T) *examAsk {
	t.Helper()
	x := &examAsk{}
	old := Ask
	Ask = func(ctx context.Context, lang, mode, q string, _ chat.Tone, _ func(string) bool) (string, error) {
		x.mu.Lock()
		defer x.mu.Unlock()
		code := examGroupCode(q)
		if code == "" || !strings.Contains(q, "сессия") && !strings.Contains(q, "сессии") && !strings.Contains(q, "session") {
			t.Errorf("not an exam lookup: %q", q)
		}
		x.codes = append(x.codes, code)
		return "Сессия кестесі: " + code + " — ресми файлда емтихан күндері расталмады.", nil
	}
	t.Cleanup(func() { Ask = old })
	return x
}

func (x *examAsk) got() []string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return append([]string(nil), x.codes...)
}

func noGroupDay(t *testing.T) *int {
	t.Helper()
	calls := 0
	old := GroupDay
	GroupDay = func(context.Context, int64, time.Time) ([]Class, bool, error) {
		calls++
		return []Class{{Starts: "09:00", Ends: "09:50", Subject: "Физика"}}, false, nil
	}
	t.Cleanup(func() { GroupDay = old })
	return &calls
}

func toolOutput(req llm.Request) string {
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == "tool" {
			return req.Messages[i].Text
		}
	}
	return ""
}

func TestExamGroupCodeSpellingsAndPhoneNumbers(t *testing.T) {
	for in, want := range map[string]string{
		"06-057-25-02":    "06-057-25-02",
		"01077-26-24":     "01-077-26-24",
		"0107726 24":      "01-077-26-24",
		"01-077-26-24ру":  "01-077-26-24 ру",
		"01-077-26-24 ру": "01-077-26-24 ру",
		"тобым 06-057-25-02, сессия қашан?": "06-057-25-02",
		"сессия 06.057.25.02":               "06-057-25-02",
	} {
		if got := examGroupCode(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	for _, phone := range []string{"+7 701 234 56 78", "87012345678", "8 (701) 234-56-78", "+77012345678", "8-701-234-56-78", "7012345678", "мой номер 87012345678"} {
		if got := examGroupCode(phone); got != "" {
			t.Errorf("a phone number became a group code: %q -> %q", phone, got)
		}
		if !AsksContact(phone) {
			t.Errorf("the contact guard lost a phone number: %q", phone)
		}
	}
	// and the other direction: a group code is still not a phone number for the user-text guard
	if AsksContact("06-057-25-02 тобының сессия кестесі") || AsksContact("кесте 01-077-26-24") {
		t.Fatal("a group code was taken for a phone number")
	}
	for _, q := range []string{"06-057-25-02", "06-057-25-02 тобы", "мына 01077-26-24", "сессия кестесі 06-057-25-02"} {
		if _, ok := examCodeAnswer(q); !ok {
			t.Errorf("%q must continue the exam request", q)
		}
	}
	for _, q := range []string{"06-057-25-02 бүгінгі кесте", "06-057-25-02 расписание на завтра", "06-057-25-02 бойынша 10 сұрақтық квиз жаса", "сәлем", "87012345678"} {
		if _, ok := examCodeAnswer(q); ok {
			t.Errorf("%q is another request, not the group code answer", q)
		}
	}
}

// The model-written request is not run through the user-text guards: «КазАТУ», «Сейфуллиннің» and odd code spellings
// once made the tool return nothing.
func TestV2ExamToolIgnoresUserGuardsOnTheModelRequest(t *testing.T) {
	cases := []struct{ request, code, want string }{
		{"расписание КазАТУ сессия 06-057-25-02", "", "06-057-25-02"},
		{"Сейфуллиннің сессия кестесі", "01077-26-24", "01-077-26-24"},
		{"сессия кестесі", "0107726 24", "01-077-26-24"},
		{"сессия кестесі 01-077-26-24ру", "", "01-077-26-24 ру"},
	}
	for _, c := range cases {
		s := v2env(t, true)
		noCooldown(t)
		useLiveMemory(t)
		ask := useExamAsk(t)
		useModel(t, callStep("exam_schedule", `{"request":"`+c.request+`","code":"`+c.code+`"}`))
		// in a group the code must be in the user's current message (a code only the model knows is not used)
		out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, "+c.want+" сессия кестесі қандай?"))
		if got := ask.got(); len(got) != 1 || got[0] != c.want || len(out) != 1 || !strings.Contains(out[0].Text, c.want) {
			t.Fatalf("%+v: lookups %v replies %+v", c, got, out)
		}
	}
	// without a code the question is asked (never an empty result)
	s := v2env(t, true)
	noCooldown(t)
	useLiveMemory(t)
	useExamAsk(t)
	useModel(t, callStep("exam_schedule", `{"request":"расписание КазАТУ сессия"}`))
	out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, сессия кестесі"))
	if len(out) != 1 || !strings.Contains(out[0].Text, "Қай топтың") {
		t.Fatalf("replies %+v", out)
	}
}

// A, B, G in a group: the «which group?» turn is remembered, the bare code continues the exam lookup in code (not
// group_schedule, not the model), and re-sending a request that only got a question is not swallowed.
func TestV2GroupExamCodeFollowUp(t *testing.T) {
	s := v2env(t, true)
	noCooldown(t)
	mem := useLiveMemory(t)
	ask := useExamAsk(t)
	days := noGroupDay(t)
	g, who := nextChat(true), nextChat(false)
	m := useModel(t, callStep("exam_schedule", `{"request":"сессия кестесі"}`))
	out := Handle(context.Background(), s, groupIn(g, who, "Сива, сессия кестесі керек"))
	if len(out) != 1 || !strings.Contains(out[0].Text, "Қай топтың") {
		t.Fatalf("replies %+v", out)
	}
	if len(mem.remember) != 1 || !strings.Contains(mem.remember[0], "Қай топтың") {
		t.Fatalf("the tool turn was not remembered: %v", mem.remember)
	}
	// G: the same request again is processed, not «I just answered that»
	out = Handle(context.Background(), s, groupIn(g, who, "Сива, сессия кестесі керек"))
	if m.calls() != 2 || len(out) != 1 || out[0].Text == msgDuplicate("kk") {
		t.Fatalf("a re-sent request after a clarifying question was swallowed: %+v calls=%d", out, m.calls())
	}
	if hist := m.allText(1); !strings.Contains(hist, "assistant: Қай топтың") {
		t.Fatalf("the next turn's history lacks the bot's question:\n%s", hist)
	}
	// B: the bare code continues the exam request
	out = Handle(context.Background(), s, groupIn(g, who, "Сива, 06-057-25-02"))
	if m.calls() != 2 || *days != 0 || len(out) != 1 || !out[0].Quote || !strings.Contains(out[0].Text, "Сессия кестесі: 06-057-25-02") {
		t.Fatalf("bare code: replies %+v model calls %d group days %d", out, m.calls(), *days)
	}
	if got := ask.got(); len(got) != 1 || got[0] != "06-057-25-02" {
		t.Fatalf("exam lookups %v", got)
	}
	if last := mem.remember[len(mem.remember)-1]; !strings.HasPrefix(last, "06-057-25-02|Сессия кестесі") {
		t.Fatalf("the continuation was not remembered: %q", last)
	}
	// the marker is used up: the same code again goes to the model as today
	m2 := useModel(t, sayStep("Бұл топ коды. Не керек: сабақ кестесі ме, сессия ма?"))
	out = Handle(context.Background(), s, groupIn(g, who, "Сива, 06-057-25-02 ?"))
	if m2.calls() != 1 || len(out) != 1 {
		t.Fatalf("a used marker continued again: %+v calls=%d", out, m2.calls())
	}
	// C: in a group a code somebody gave earlier is never reused: the model is not told about it
	if strings.Contains(m2.allText(0), "06-057-25-02 (exam_schedule uses it") {
		t.Fatalf("a remembered code was offered to the model in a group:\n%s", m2.allText(0))
	}
}

// In a mixed group a code given earlier is not reused: neither the server's memory, nor a code the model takes from the
// history (in code or in request). Only the current message's code or the group's bound timetable code answer directly.
func TestV2GroupExamNeverReusesAnEarlierCode(t *testing.T) {
	s := v2env(t, true)
	noCooldown(t)
	useLiveMemory(t)
	ask := useExamAsk(t)
	g, who, other := nextChat(true), nextChat(false), nextChat(false)
	asked := func(out []Reply) bool { return len(out) == 1 && strings.Contains(out[0].Text, "Қай топтың") }
	// ask → question; code → schedule
	useModel(t, callStep("exam_schedule", `{"request":"сессия кестесі"}`))
	if out := Handle(context.Background(), s, groupIn(g, who, "Сива, сессия кестесі")); !asked(out) {
		t.Fatalf("first ask: %+v", out)
	}
	out := Handle(context.Background(), s, groupIn(g, who, "Сива, 06-057-25-02"))
	if len(out) != 1 || !strings.Contains(out[0].Text, "Сессия кестесі: 06-057-25-02") {
		t.Fatalf("code answer: %+v", out)
	}
	// again without a code: the question again, whatever the model passes from the history
	for i, step := range []string{
		`{"request":"сессия кестесі"}`,
		`{"request":"сессия кестесі","code":"06-057-25-02"}`,
		`{"request":"06-057-25-02 тобының сессия кестесі"}`,
	} {
		m := useModel(t, callStep("exam_schedule", step))
		out = Handle(context.Background(), s, groupIn(g, who, "Сива, сессия кестесі"+strings.Repeat("!", i)))
		if !asked(out) || len(ask.got()) != 1 {
			t.Fatalf("%s: an earlier code was reused: %+v lookups %v", step, out, ask.got())
		}
		if strings.Contains(m.allText(0), "Known group code") {
			t.Fatalf("a remembered code was offered to the model:\n%s", m.allText(0))
		}
	}
	// the pending marker of the last question still makes the bare code answer directly
	out = Handle(context.Background(), s, groupIn(g, who, "Сива, 01-077-26-24"))
	if len(out) != 1 || !strings.Contains(out[0].Text, "Сессия кестесі: 01-077-26-24") {
		t.Fatalf("bare code after the question: %+v", out)
	}
	// an explicit code in the current message answers directly (also when the model passes it)
	useModel(t, callStep("exam_schedule", `{"request":"сессия кестесі","code":"06-057-25-02"}`))
	out = Handle(context.Background(), s, groupIn(g, who, "Сива, 06-057-25-02 сессия кестесі"))
	if len(out) != 1 || !strings.Contains(out[0].Text, "Сессия кестесі: 06-057-25-02") {
		t.Fatalf("explicit code: %+v", out)
	}
	// a code in the replied-to message counts as part of the current message
	useModel(t, callStep("exam_schedule", `{"request":"сессия кестесі","code":"01-077-26-24"}`))
	in := groupIn(g, who, "Сива, осының сессия кестесі")
	in.QuotedText = "біздің топ 01-077-26-24"
	out = Handle(context.Background(), s, in)
	if len(out) != 1 || !strings.Contains(out[0].Text, "Сессия кестесі: 01-077-26-24") {
		t.Fatalf("quoted code: %+v", out)
	}
	// another sender is unaffected: asked, not given anybody's code
	useModel(t, callStep("exam_schedule", `{"request":"сессия кестесі","code":"06-057-25-02"}`))
	n := len(ask.got())
	if out = Handle(context.Background(), s, groupIn(g, other, "Сива, сессия кестесі")); !asked(out) || len(ask.got()) != n {
		t.Fatalf("another sender: %+v lookups %v", out, ask.got())
	}
}

func TestV2GroupBareCodeWithoutPendingExamGoesToTheModel(t *testing.T) {
	s := v2env(t, true)
	noCooldown(t)
	useLiveMemory(t)
	ask := useExamAsk(t)
	m := useModel(t, sayStep("Сабақ кестесі ме, әлде сессия ма?"))
	out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, 06-057-25-02"))
	if m.calls() != 1 || len(out) != 1 || len(ask.got()) != 0 {
		t.Fatalf("replies %+v calls=%d lookups %v", out, m.calls(), ask.got())
	}
	// another sender's pending question does not belong to this sender
	g, a, b := nextChat(true), nextChat(false), nextChat(false)
	useModel(t, callStep("exam_schedule", `{"request":"сессия"}`))
	Handle(context.Background(), s, groupIn(g, a, "Сива, сессия кестесі"))
	m3 := useModel(t, sayStep("Қай кесте керек?"))
	Handle(context.Background(), s, groupIn(g, b, "Сива, 06-057-25-02"))
	if m3.calls() != 1 || len(ask.got()) != 0 {
		t.Fatalf("another sender's code continued the request: calls=%d lookups %v", m3.calls(), ask.got())
	}
}

func TestV2PrivateExamCodeFollowUp(t *testing.T) {
	s := v2env(t, true)
	useLiveMemory(t)
	ask := useExamAsk(t)
	days := noGroupDay(t)
	who := nextChat(false)
	m := useModel(t, callStep("exam_schedule", `{"request":"сессия кестесі"}`))
	out := Handle(context.Background(), s, Incoming{ID: "ex-1", Chat: who, Text: "сессия кестесі керек"})
	if len(out) != 1 || !strings.Contains(out[0].Text, "Қай топтың") {
		t.Fatalf("replies %+v", out)
	}
	th, err := loadAgentThread(context.Background(), s, s.HashHex("chat", who))
	if err != nil || !th.Exam.pending(time.Now()) {
		t.Fatalf("no pending marker in the thread: %+v %v", th.Exam, err)
	}
	out = Handle(context.Background(), s, Incoming{ID: "ex-2", Chat: who, Text: "06-057-25-02"})
	if m.calls() != 1 || *days != 0 || len(out) != 1 || !strings.Contains(out[0].Text, "Сессия кестесі: 06-057-25-02") {
		t.Fatalf("bare code: replies %+v model calls %d group days %d", out, m.calls(), *days)
	}
	th, _ = loadAgentThread(context.Background(), s, s.HashHex("chat", who))
	if th.Exam.pending(time.Now()) || th.Exam.known(time.Now()) != "06-057-25-02" {
		t.Fatalf("thread exam state after the answer: %+v", th.Exam)
	}
	// C: a later exam request without a code uses the known one
	m2 := useModel(t, callStep("exam_schedule", `{"request":"емтихан кестесі"}`))
	out = Handle(context.Background(), s, Incoming{ID: "ex-3", Chat: who, Text: "емтихан кестесін қайта жібер"})
	if len(out) != 1 || strings.Contains(out[0].Text, "Қай топтың") || len(ask.got()) != 2 {
		t.Fatalf("known code not used: %+v lookups %v", out, ask.got())
	}
	if !strings.Contains(m2.allText(0), "Known group code in this chat: 06-057-25-02") {
		t.Fatal("known code state line missing")
	}
}

func TestV2PrivateMovingOnClearsThePendingExamQuestion(t *testing.T) {
	s := v2env(t, true)
	useLiveMemory(t)
	ask := useExamAsk(t)
	who := nextChat(false)
	useModel(t, callStep("exam_schedule", `{"request":"сессия кестесі"}`))
	Handle(context.Background(), s, Incoming{ID: "mv-1", Chat: who, Text: "сессия кестесі"})
	m := useModel(t, sayStep("Жақсы!"))
	Handle(context.Background(), s, Incoming{ID: "mv-2", Chat: who, Text: "жарайды, кейін"})
	if !strings.Contains(m.allText(0), "You asked for the group code for the exam schedule") {
		t.Fatalf("the model was not told about the pending question:\n%s", m.allText(0))
	}
	m2 := useModel(t, sayStep("Қай кесте керек?"))
	Handle(context.Background(), s, Incoming{ID: "mv-3", Chat: who, Text: "06-057-25-02"})
	if m2.calls() != 1 || len(ask.got()) != 0 {
		t.Fatalf("a stale marker continued: calls=%d lookups %v", m2.calls(), ask.got())
	}
}

// C: the group's daily timetable code is a known code.
func TestV2GroupTimetableCodeIsTheKnownExamCode(t *testing.T) {
	s := v2env(t, true)
	noCooldown(t)
	useLiveMemory(t)
	gid := ttFixture(t)
	ask := useExamAsk(t)
	g, who := nextChat(true), nextChat(false)
	hash := s.HashHex("chat", g)
	enc, _ := s.Seal(0, NormalizeChat(g))
	if err := gtExec(context.Background(), `insert into wa_group_timetable (group_hash, chat_enc, tt_group_id, code, status, lang, enabled_by, last_version) values ($1,$2,$3,'06-057-25-02','active','kk',$4,0)`, hash, enc, gid, s.HashHex("sender", who)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gtExec(context.Background(), `delete from wa_group_timetable where group_hash = $1`, hash) })
	_ = db.QueryRow
	m := useModel(t, callStep("exam_schedule", `{"request":"сессия кестесі"}`))
	out := Handle(context.Background(), s, groupIn(g, who, "Сива, сессия кестесі қашан шығады?"))
	if len(out) != 1 || strings.Contains(out[0].Text, "Қай топтың") || len(ask.got()) != 1 || ask.got()[0] != "06-057-25-02" {
		t.Fatalf("replies %+v lookups %v", out, ask.got())
	}
	if !strings.Contains(m.allText(0), "06-057-25-02") {
		t.Fatalf("the bound code was not told to the model:\n%s", m.allText(0))
	}
	// the bound code stays the default; a code the model takes from the history does not replace it
	useModel(t, callStep("exam_schedule", `{"request":"сессия кестесі","code":"01-077-26-24"}`))
	out = Handle(context.Background(), s, groupIn(g, nextChat(false), "Сива, сессия кестесі"))
	if got := ask.got(); len(out) != 1 || len(got) != 2 || got[1] != "06-057-25-02" {
		t.Fatalf("bound code default: %+v lookups %v", out, got)
	}
}

// E/F: the «which group?» rate limit is reported to the model, not an empty result.
func TestV2ExamQuestionRateLimitIsExplained(t *testing.T) {
	s := v2env(t, true)
	noCooldown(t)
	useLiveMemory(t)
	useExamAsk(t)
	old := allow
	allow = func(ctx context.Context, key string, limit int, w time.Duration) (bool, time.Duration) {
		if strings.HasPrefix(key, "wa:examhelp:") {
			return false, 0
		}
		return old(ctx, key, limit, w)
	}
	t.Cleanup(func() { allow = old })
	var seen string
	m := useModel(t, callStep("exam_schedule", `{"request":"сессия"}`), func(req llm.Request, _ []llm.Tool) (llm.Response, error) {
		seen = toolOutput(req)
		return llm.Response{Text: "Топ кодын толық жазыңыз, мысалы 06-057-25-02.", FinishReason: "stop"}, nil
	})
	out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, сессия кестесі"))
	if m.calls() != 2 || !strings.Contains(seen, "limit 10 per hour") || strings.Contains(seen, "ask the user one short clarifying question") || len(out) != 1 {
		t.Fatalf("tool output %q, replies %+v", seen, out)
	}
}

func TestExamToolDescriptionsSteerTheCode(t *testing.T) {
	s := v2env(t, true)
	e := &v2Turn{s: s, lang: "kk", group: true, dry: true, thread: &agentThread{}}
	var exam, group string
	for _, tl := range e.toolSet(context.Background()) {
		switch tl.Tool.Name {
		case "exam_schedule":
			exam = tl.Tool.Description
			if _, ok := tl.Tool.Parameters["properties"].(map[string]any)["code"]; !ok {
				t.Fatal("exam_schedule has no code argument")
			}
		case "group_schedule":
			group = tl.Tool.Description
		}
	}
	if strings.Contains(exam, "earlier in the conversation") || !strings.Contains(exam, "current message") || !strings.Contains(group, "Never for the session or exams") {
		t.Fatalf("group descriptions:\n%s\n%s", exam, group)
	}
	e.group = false
	for _, tl := range e.toolSet(context.Background()) {
		if tl.Tool.Name == "exam_schedule" && !strings.Contains(tl.Tool.Description, "earlier in the conversation") {
			t.Fatalf("private description: %s", tl.Tool.Description)
		}
	}
}
