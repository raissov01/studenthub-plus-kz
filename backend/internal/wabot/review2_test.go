package wabot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
)

// MUST 1: the marker is silence only after a clear acknowledgement; any other message gets the error text.
func TestV2PrivateMarkerIsSilentOnlyForAnAcknowledgement(t *testing.T) {
	s := v2env(t, true)
	useRecentMemory(t)
	for _, q := range []string{"реферат жазып бер", "сделай презентацию", "квиз керек", "06-057-25-02 тобы", "сессия қашан басталады?"} {
		useModel(t, sayStep("no_reply"))
		out := Handle(context.Background(), s, Incoming{ID: "ack-" + q, Chat: nextChat(false), Text: q})
		if len(out) != 1 || out[0].Text != agentUnavailable(DetectLang(q, "kk")) {
			t.Errorf("%q met by the marker must get the error text: %+v", q, out)
		}
	}
	for _, q := range []string{"рахмет", "спасибо!", "ок", "👍", "жарайды"} {
		useModel(t, sayStep("no_reply"))
		if out := Handle(context.Background(), s, Incoming{ID: "ack-" + q, Chat: nextChat(false), Text: q}); len(out) != 0 {
			t.Errorf("%q is an acknowledgement, the marker means silence: %+v", q, out)
		}
	}
}

// MUST 2: a bare «Сива» during an open dialog shows no numbered menu, so the next number belongs to the dialog.
func TestV2BareTriggerDuringACertificatePickShowsNoMenu(t *testing.T) {
	s := v2env(t, true)
	tl := useTools(t)
	useModel(t, sayStep("must not be asked"))
	uid := newUser(t, "kk")
	who := nextChat(false)
	linkChat(t, s, uid, who)
	if err := saveSession(context.Background(), s, who, uid, &Session{Flow: "cert", Step: "pick", Options: []int{0, 1}}); err != nil {
		t.Fatal(err)
	}
	out := Handle(context.Background(), s, Incoming{ID: "cp-1", Chat: who, Text: "Сива"})
	if len(out) != 1 || out[0].Text == menu("kk") || strings.Contains(out[0].Text, "1. Бүгінгі кесте") || !strings.Contains(out[0].Text, "жоқ") {
		t.Fatalf("«Сива» during the pick step: %+v", out)
	}
	if sess, _ := loadSession(context.Background(), s, who, uid); sess == nil || sess.Step != "pick" {
		t.Fatalf("the dialog was closed: %+v", sess)
	}
	Handle(context.Background(), s, Incoming{ID: "cp-2", Chat: who, Text: "1"})
	if tl.timetable != 0 {
		t.Fatal("«1» was taken as the menu's timetable")
	}
}

func TestV2BareTriggerDuringGradeChoicesRepeatsThem(t *testing.T) {
	s := v2env(t, true)
	tl := useTools(t)
	useModel(t, sayStep("must not be asked"))
	uid := newUser(t, "kk")
	who := nextChat(false)
	linkChat(t, s, uid, who)
	if err := saveSession(context.Background(), s, who, uid, &Session{Flow: "grades", GradeChoices: []string{"Математика", "Физика"}}); err != nil {
		t.Fatal(err)
	}
	out := Handle(context.Background(), s, Incoming{ID: "gc-1", Chat: who, Text: "Сива"})
	if len(out) != 1 || out[0].Text == menu("kk") || !strings.Contains(out[0].Text, "1. Математика") || !strings.Contains(out[0].Text, "2. Физика") {
		t.Fatalf("«Сива» during grade choices: %+v", out)
	}
	Handle(context.Background(), s, Incoming{ID: "gc-2", Chat: who, Text: "1"})
	if tl.timetable != 0 || tl.grades != 1 {
		t.Fatalf("«1» after «Сива»: timetable %d grades %d", tl.timetable, tl.grades)
	}
}

// failingExamAsk fails the first n exam lookups, then answers.
func failingExamAsk(t *testing.T, n int) *int {
	t.Helper()
	calls := 0
	old := Ask
	Ask = func(ctx context.Context, lang, mode, q string, _ chat.Tone, _ func(string) bool) (string, error) {
		calls++
		if calls <= n {
			return "", errors.New("timeout")
		}
		return "Сессия кестесі: " + examGroupCode(q), nil
	}
	t.Cleanup(func() { Ask = old })
	return &calls
}

// SHOULD 3: a failed lookup leaves the request retryable: the duplicate key is cleared and the pending marker restored.
func TestV2GroupFailedExamLookupCanBeRetried(t *testing.T) {
	s := v2env(t, true)
	noCooldown(t)
	useLiveMemory(t)
	calls := failingExamAsk(t, 1)
	g, who := nextChat(true), nextChat(false)
	m := useModel(t, callStep("exam_schedule", `{"request":"сессия"}`))
	Handle(context.Background(), s, groupIn(g, who, "Сива, сессия кестесі"))
	out := Handle(context.Background(), s, groupIn(g, who, "Сива, 06-057-25-02"))
	if *calls != 1 || len(out) != 1 || strings.Contains(out[0].Text, "Сессия кестесі:") {
		t.Fatalf("the first lookup must fail: %+v calls=%d", out, *calls)
	}
	out = Handle(context.Background(), s, groupIn(g, who, "Сива, 06-057-25-02"))
	if *calls != 2 || m.calls() != 1 || len(out) != 1 || !strings.Contains(out[0].Text, "Сессия кестесі: 06-057-25-02") {
		t.Fatalf("the retry was not processed as the exam continuation: %+v lookups=%d model=%d", out, *calls, m.calls())
	}
	// the same through the model's tool call
	g2, who2 := nextChat(true), nextChat(false)
	calls2 := failingExamAsk(t, 1)
	m2 := useModel(t, callStep("exam_schedule", `{"request":"сессия","code":"06-057-25-02"}`))
	Handle(context.Background(), s, groupIn(g2, who2, "Сива, 06-057-25-02 сессия кестесі"))
	out = Handle(context.Background(), s, groupIn(g2, who2, "Сива, 06-057-25-02 сессия кестесі"))
	if *calls2 != 2 || m2.calls() != 2 || len(out) != 1 || out[0].Text == msgDuplicate("kk") {
		t.Fatalf("a retry after a failed tool lookup: %+v lookups=%d model=%d", out, *calls2, m2.calls())
	}
}

// SHOULD 4: a short word after a space is not a suffix of the code.
func TestExamGroupCodeSuffixNeedsNoSpaceOrAKnownSuffix(t *testing.T) {
	for in, want := range map[string]string{
		"сессия 06-057-25-02 на завтра": "06-057-25-02",
		"06-057-25-02 ма?":              "06-057-25-02",
		"06-057-25-02 и 01-077-26-24":   "06-057-25-02",
		"01-077-26-24 ру":               "01-077-26-24 ру",
		"01-077-26-24 kz":               "01-077-26-24 kz",
		"01-077-26-24ру":                "01-077-26-24 ру",
		"01-077-26-24 Р тобы":           "01-077-26-24 р",
	} {
		if got := examGroupCode(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

// SHOULD 5: the in-process group exam state has a hard cap.
func TestExamMemoHasAHardCap(t *testing.T) {
	m := &examMemo{m: map[string]examState{}}
	now := time.Now().Unix()
	for i := 0; i < examMemoCap+500; i++ {
		m.store(fmt.Sprintf("k%d", i), examState{Code: "06-057-25-02", CodeAt: now - int64(examMemoCap+500-i)})
	}
	if n := len(m.m); n > examMemoCap {
		t.Fatalf("%d entries, cap %d", n, examMemoCap)
	}
	if m.load(fmt.Sprintf("k%d", examMemoCap+499)).Code == "" {
		t.Fatal("the newest entry was evicted")
	}
	if m.load("k0").Code != "" {
		t.Fatal("the oldest entry survived over the cap")
	}
}

// the duplicate filter is per chat and per answered message: the same question in another group is answered, the same
// words as a reply to another message of the bot are answered; a plain repeat in the same chat still gets the notice
func TestV2GroupDuplicateIsPerChatAndPerQuotedMessage(t *testing.T) {
	s := v2env(t, true)
	noCooldown(t)
	useLiveMemory(t)
	g1, g2, who := nextChat(true), nextChat(true), nextChat(false)
	useModel(t, sayStep("бірінші"), sayStep("екінші"), sayStep("үшінші"))
	q := "Сива, фотосинтез деген не"
	if out := Handle(context.Background(), s, groupIn(g1, who, q)); len(out) != 1 || out[0].Text != "бірінші" {
		t.Fatalf("first: %+v", out)
	}
	if out := Handle(context.Background(), s, groupIn(g2, who, q)); len(out) != 1 || out[0].Text != "екінші" {
		t.Fatalf("the same question in another group: %+v", out)
	}
	if out := Handle(context.Background(), s, groupIn(g1, who, q)); len(out) != 1 || out[0].Text != msgDuplicate("kk") {
		t.Fatalf("a plain repeat in the same chat: %+v", out)
	}
	in := groupIn(g1, who, q)
	in.QuotedText = "боттың басқа сұрағы"
	if out := Handle(context.Background(), s, in); len(out) != 1 || out[0].Text != "үшінші" {
		t.Fatalf("the same words as a reply to another message: %+v", out)
	}
}
