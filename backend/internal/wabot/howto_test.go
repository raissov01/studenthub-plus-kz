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
	if !strings.Contains(out[0].Text, "тобына") || out[0].Text != howtoCaption("add_to_group", "kk") || strings.Contains(out[0].Text, "\n") {
		t.Fatalf("caption: %q", out[0].Text)
	}
	if len(mem.remember) != 1 || !strings.HasSuffix(mem.remember[0], "|[видеонұсқаулық: топқа қосу]") {
		t.Fatalf("memory: %v", mem.remember)
	}
	// the same video in the same chat again: no second video, the model answers in text and points above
	m := useModel(t, callStep("howto_video", `{"topic":"add_to_group"}`), sayStep("Видео жоғарыда, қарап шығыңыз."))
	out = Handle(context.Background(), s, groupIn(g, nextChat(false), "Сива, топқа қосу жолын тағы айтшы?"))
	if len(out) != 1 || out[0].Video != nil || !strings.Contains(out[0].Text, "жоғарыда") {
		t.Fatalf("repeat: %+v", out)
	}
	if !strings.Contains(m.allText(1), "already sent") {
		t.Fatal("the model was not told the video is above")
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
	if len(out) != 1 || out[0].Video == nil || out[0].Text != howtoCaption("exam_schedule", "ru") {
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
	if n := len(th.History); n < 2 || th.History[n-1].Content != "[видеонұсқаулық: сессия кестесі]" {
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
	if v, err := loadHowto("../../etc/passwd"); v != nil || err == nil {
		t.Fatal("unknown topic resolved")
	}
}

func TestHowtoVideoJSONCompatibility(t *testing.T) {
	// new API -> old transport: an old Reply (no video field) still gets the caption as text
	raw, _ := json.Marshal(Reply{Text: "caption", Video: &Video{Key: "make_quiz", Mime: "video/mp4", Data: []byte("x"), Seconds: 3}, Quote: true})
	var old struct {
		Text  string `json:"text"`
		Quote bool   `json:"quote"`
	}
	if err := json.Unmarshal(raw, &old); err != nil || old.Text != "caption" || !old.Quote {
		t.Fatalf("old transport view: %s", raw)
	}
	// a text reply carries no video field at all
	raw, _ = json.Marshal(Reply{Text: "x"})
	if strings.Contains(string(raw), "video") {
		t.Fatalf("empty video serialized: %s", raw)
	}
}
