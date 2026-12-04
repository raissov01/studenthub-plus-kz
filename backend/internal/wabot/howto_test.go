package wabot

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/llm"
)

// fakeMP4 is a tiny ftyp+moov/mvhd file of the given duration (timescale 1000).
func fakeMP4(seconds uint32) []byte {
	box := func(kind string, body []byte) []byte {
		b := make([]byte, 8, 8+len(body))
		binary.BigEndian.PutUint32(b, uint32(8+len(body)))
		copy(b[4:], kind)
		return append(b, body...)
	}
	mvhd := make([]byte, 100)                               // version 0: flags, ctime, mtime, timescale, duration, ...
	binary.BigEndian.PutUint32(mvhd[12:], 1000)             // timescale
	binary.BigEndian.PutUint32(mvhd[16:], seconds*1000+400) // duration
	return append(box("ftyp", []byte("isom\x00\x00\x02\x00isom")), box("moov", box("mvhd", mvhd))...)
}

// howtoEnv turns the feature on with the given topics present as files.
func howtoEnv(t *testing.T, topics ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, k := range topics {
		if err := os.WriteFile(filepath.Join(dir, k+".mp4"), fakeMP4(33), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("WA_HOWTO_VIDEOS", "true")
	t.Setenv("WA_HOWTO_DIR", dir)
	return dir
}

func TestHowtoToolOfferedOnlyWithFlagAndFiles(t *testing.T) {
	s := v2env(t, true)
	ask := func() []string {
		m := useModel(t, sayStep("Жауап."))
		Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, сәлем, қалайсың?"))
		return m.toolNames(0)
	}
	if contains(ask(), "howto_video") {
		t.Fatal("offered with the flag unset")
	}
	dir := howtoEnv(t, "add_to_group")
	t.Setenv("WA_HOWTO_VIDEOS", "false")
	if contains(ask(), "howto_video") {
		t.Fatal("offered with the flag off")
	}
	t.Setenv("WA_HOWTO_VIDEOS", "true")
	t.Setenv("WA_HOWTO_DIR", "")
	if contains(ask(), "howto_video") {
		t.Fatal("offered without a directory")
	}
	t.Setenv("WA_HOWTO_DIR", filepath.Join(dir, "missing"))
	if contains(ask(), "howto_video") {
		t.Fatal("offered without any file")
	}
	t.Setenv("WA_HOWTO_DIR", dir)
	if !contains(ask(), "howto_video") {
		t.Fatal("not offered with the flag and a file")
	}
	// only the topics whose file exists are in the enum
	if got := howtoTopicsAvailable(); len(got) != 1 || got[0] != "add_to_group" {
		t.Fatalf("available topics: %v", got)
	}
	// an oversized file is not offered
	big, _ := os.Create(filepath.Join(dir, "make_quiz.mp4"))
	_ = big.Truncate(howtoMaxBytes + 1)
	big.Close()
	if got := howtoTopicsAvailable(); len(got) != 1 {
		t.Fatalf("oversized file offered: %v", got)
	}
}

func TestHowtoGroupSendsVideoOnceAndRemembersNote(t *testing.T) {
	s := v2env(t, true)
	howtoEnv(t, "add_to_group", "exam_schedule", "class_timetable", "make_quiz")
	mem := &fakeMemory{}
	old := agentContextProvider
	agentContextProvider = mem
	t.Cleanup(func() { agentContextProvider = old })
	g := nextChat(true)
	useModel(t, callStep("howto_video", `{"topic":"add_to_group"}`), sayStep("ignored"))
	out := Handle(context.Background(), s, groupIn(g, nextChat(false), "Сива, сені топқа қалай қосады?"))
	if len(out) != 1 || out[0].Video == nil || out[0].Video.Key != "add_to_group" || out[0].Video.Mime != "video/mp4" || len(out[0].Video.Data) == 0 || out[0].Video.Seconds != 33 || !out[0].Quote {
		t.Fatalf("video reply: %+v", out)
	}
	// the caption goes with the video; Text is the plain answer an old transport (or a failed upload) delivers instead
	if v := out[0].Video; v.Caption != howtoCaption("add_to_group", "kk") || strings.Contains(v.Caption, "\n") || strings.Contains(v.Caption, "видео") {
		t.Fatalf("caption: %q", v.Caption)
	}
	if out[0].Text != howtoFallback("add_to_group", "kk") || !strings.Contains(out[0].Text, "Қатысушы қосу") {
		t.Fatalf("fallback: %q", out[0].Text)
	}
	if v := out[0].Video; v.Width != 1920 || v.Height != 1080 || v.Thumb != nil {
		t.Fatalf("size/thumb: %dx%d thumb=%d", v.Width, v.Height, len(v.Thumb))
	}
	if len(mem.remember) != 1 || !strings.HasSuffix(mem.remember[0], "|[видеонұсқаулық: топқа қосу]") {
		t.Fatalf("memory: %v", mem.remember)
	}
	// the same video in the same chat again: no second video, the model answers in text and points above
	m := useModel(t, callStep("howto_video", `{"topic":"add_to_group"}`), sayStep("Топ ақпаратында «Қатысушы қосу» арқылы Сиваны қосыңыз."))
	out = Handle(context.Background(), s, groupIn(g, nextChat(false), "Сива, топқа қосу жолын тағы айтшы?"))
	if len(out) != 1 || out[0].Video != nil || !strings.Contains(out[0].Text, "Қатысушы") {
		t.Fatalf("repeat: %+v", out)
	}
	if got := strings.ToLower(m.allText(1)); !strings.Contains(got, "sent recently") || !strings.Contains(got, "do not claim") {
		t.Fatal("the repeat result does not keep the model from claiming the video was seen")
	}
	// another topic in the same chat still goes
	useModel(t, callStep("howto_video", `{"topic":"make_quiz"}`))
	out = Handle(context.Background(), s, groupIn(g, nextChat(false), "Сива, сайтта квиз қалай жасайды?"))
	if len(out) != 1 || out[0].Video == nil || out[0].Video.Key != "make_quiz" {
		t.Fatalf("another topic: %+v", out)
	}
}

func TestHowtoPrivateRecordsNoteNotBytes(t *testing.T) {
	s := v2env(t, true)
	howtoEnv(t, "exam_schedule")
	useModel(t, callStep("howto_video", `{"topic":"exam_schedule"}`))
	who := nextChat(false)
	out := Handle(context.Background(), s, Incoming{ID: "howto-p1", Chat: who, Sender: who, Text: "как узнать расписание сессии?"})
	if len(out) != 1 || out[0].Video == nil || out[0].Video.Caption != howtoCaption("exam_schedule", "ru") || out[0].Text != howtoFallback("exam_schedule", "ru") {
		t.Fatalf("private video: %+v", out)
	}
	th, err := loadAgentThread(context.Background(), s, s.HashHex("chat", who))
	if err != nil {
		t.Fatalf("thread: %v", err)
	}
	raw, _ := json.Marshal(th)
	if strings.Contains(string(raw), "ftyp") || strings.Contains(string(raw), `"video"`) {
		t.Fatal("video bytes were stored in the thread")
	}
	if n := len(th.History); n < 2 || th.History[n-1].Content != "[видеоинструкция: расписание сессии]" {
		t.Fatalf("history: %+v", th.History)
	}
}

func TestHowtoMissingFileFallsBackToText(t *testing.T) {
	s := v2env(t, true)
	dir := howtoEnv(t, "class_timetable")
	// the file disappears between offering the tool and running it
	m := useModel(t, func(req llm.Request, tools []llm.Tool) (llm.Response, error) {
		_ = os.Remove(filepath.Join(dir, "class_timetable.mp4"))
		return callStep("howto_video", `{"topic":"class_timetable"}`)(req, tools)
	}, sayStep("Топта «Сива, кесте 06-057-25-02» деп жазыңыз."))
	out := Handle(context.Background(), s, groupIn(nextChat(true), nextChat(false), "Сива, топта сабақ кестесін қалай аламыз?"))
	if len(out) != 1 || out[0].Video != nil || !strings.Contains(out[0].Text, "кесте") {
		t.Fatalf("fallback: %+v", out)
	}
	if !strings.Contains(m.allText(1), "unavailable") {
		t.Fatal("the model was not told to answer in text")
	}
	// an unknown topic is never resolved to a path
	if v, err := loadHowto("../../etc/passwd", "kk"); v != nil || err == nil {
		t.Fatal("unknown topic resolved")
	}
}

func TestHowtoVideoJSONCompatibility(t *testing.T) {
	// new API -> old transport: an old Reply (no video field) still gets the plain text answer
	raw, _ := json.Marshal(Reply{Text: "fallback", Video: &Video{Key: "make_quiz", Caption: "c", Mime: "video/mp4", Data: []byte("x"), Seconds: 3}, Quote: true})
	var old struct {
		Text  string `json:"text"`
		Quote bool   `json:"quote"`
	}
	if err := json.Unmarshal(raw, &old); err != nil || old.Text != "fallback" || !old.Quote {
		t.Fatalf("old transport view: %s", raw)
	}
	// a text reply carries no video field at all
	raw, _ = json.Marshal(Reply{Text: "x"})
	if strings.Contains(string(raw), "video") {
		t.Fatalf("empty video serialized: %s", raw)
	}
}

func TestHowtoThumbnailIsOptionalAndBounded(t *testing.T) {
	dir := howtoEnv(t, "make_quiz")
	if err := os.WriteFile(filepath.Join(dir, "make_quiz.jpg"), []byte("\xff\xd8jpeg"), 0o644); err != nil {
		t.Fatal(err)
	}
	v, err := loadHowto("make_quiz", "kk")
	if err != nil || string(v.Thumb) != "\xff\xd8jpeg" {
		t.Fatalf("thumb: %v %q", err, v.Thumb)
	}
	if err := os.WriteFile(filepath.Join(dir, "make_quiz.jpg"), make([]byte, howtoThumbMax+1), 0o644); err != nil {
		t.Fatal(err)
	}
	if v, err = loadHowto("make_quiz", "kk"); err != nil || v.Thumb != nil {
		t.Fatal("oversized thumbnail sent or broke the video")
	}
}

func TestHowtoDryRunSendsNothingAndSetsNoMark(t *testing.T) {
	s := v2env(t, true)
	howtoEnv(t, "make_quiz")
	chatID := nextChat(true)
	e := &v2Turn{s: s, in: groupIn(chatID, nextChat(false), "x"), lang: "kk", group: true, dry: true, senderKey: "k"}
	res, err := e.runHowto(context.Background(), json.RawMessage(`{"topic":"make_quiz"}`))
	if err != nil || len(e.replies) != 0 || !res.Final {
		t.Fatalf("dry run: %+v %v", e.replies, err)
	}
	if !noticeOnce(context.Background(), howtoMark(s, chatID, "make_quiz"), howtoRepeat) {
		t.Fatal("the dry run set the 6-hour mark")
	}
}

func TestHowtoToolLimitAnswersInTextAndSetsNoMark(t *testing.T) {
	s := v2env(t, true)
	howtoEnv(t, "make_quiz")
	deny := memLimits(t)
	deny("wa:tool:")
	chatID := nextChat(true)
	e := &v2Turn{s: s, in: groupIn(chatID, nextChat(false), "x"), lang: "kk", group: true, senderKey: "k"}
	res, err := e.runHowto(context.Background(), json.RawMessage(`{"topic":"make_quiz"}`))
	if err != nil || len(e.replies) != 0 || res.Final || !strings.Contains(res.Output, "in text") {
		t.Fatalf("limited: %+v %+v", res, e.replies)
	}
	if !noticeOnce(context.Background(), howtoMark(s, chatID, "make_quiz"), howtoRepeat) {
		t.Fatal("the limited call set the 6-hour mark")
	}
}

func TestMP4SecondsMalformedAndLayouts(t *testing.T) {
	box := func(kind string, body []byte) []byte {
		b := make([]byte, 8, 8+len(body))
		binary.BigEndian.PutUint32(b, uint32(8+len(body)))
		copy(b[4:], kind)
		return append(b, body...)
	}
	v1 := make([]byte, 112)
	v1[0] = 1
	binary.BigEndian.PutUint32(v1[20:], 600)
	binary.BigEndian.PutUint64(v1[24:], 600*34)
	if got := mp4Seconds(box("moov", box("mvhd", v1))); got != 34 {
		t.Fatalf("version 1: %d", got)
	}
	// moov after a big mdat
	if got := mp4Seconds(append(box("mdat", make([]byte, 4096)), fakeMP4(31)[20:]...)); got != 31 {
		t.Fatalf("moov after mdat: %d", got)
	}
	for _, bad := range [][]byte{nil, {0, 0, 0, 1}, {0, 0, 0, 0, 'm', 'o', 'o', 'v'}, {0xff, 0xff, 0xff, 0xff, 'm', 'o', 'o', 'v'}, box("moov", box("mvhd", []byte{0, 0})), box("moov", box("mvhd", make([]byte, 20)))} {
		_ = mp4Seconds(bad) // must not panic
	}
}
