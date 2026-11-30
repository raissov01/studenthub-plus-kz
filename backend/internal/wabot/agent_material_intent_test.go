package wabot

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/db"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/quiz"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

const lectureEvidence = "При переходе из воздуха в стекло свет преломляется."
const materialLecture = "Қазақ ұлттық зерттеу университеті\n" + lectureEvidence + "\nСкорость света зависит от показателя преломления среды. Чем больше этот показатель, тем меньше скорость. Угол между лучом и нормалью к поверхности измеряют с помощью транспортира."

func TestAgentMaterialLectureClarifiesAndKeepsFileAcrossNaturalReplies(t *testing.T) {
	testdb.Need(t)
	s := agentEnv(t)
	ctx := context.Background()
	who := nextChat(false)
	doc := agentLectureDOCX(t)
	var requests []QuizRequest
	useMaterialQuizAdapter(t, func(r QuizRequest) {
		requests = append(requests, r)
		if !bytes.Equal(r.Data, doc) || r.Source != "" || r.ReadyOnly {
			t.Fatal("the original lecture is missing from the adapter request")
		}
	})
	PlanAgent = func(_ context.Context, in chat.WAAgentInput) (chat.WAAgentPlan, error) {
		if !in.HasFile || in.Source != "" {
			t.Fatal("lecture was not preserved as a file")
		}
		a := chat.WAAction{Kind: "quiz", Source: "previous", Lang: "kk"}
		lang := "ru"
		switch in.Text {
		case "осы материалдан квиз құрастыр":
			lang, a.Total = "kk", 10 // unsupported planner default must be discarded
		case "давай три вопроса, раздели их на части":
			if in.Waiting != "total" || in.Task.Source != "notes" || in.Task.Total != 0 {
				t.Fatal("lecture count clarification lost", in.Task, in.Waiting)
			}
			a.Total, a.Split = 3, true
		case "по одному вопросу в каждой части":
			if in.Waiting != "parts" || in.Task.Total != 3 {
				t.Fatal("partition follow-up lost the lecture's total", in.Task, in.Waiting)
			}
			a.PerPart = 1
		case "а теперь эти же вопросы на английском":
			if in.Task.PerPart != 1 || in.Task.Total != 3 {
				t.Fatal("translation follow-up lost the earlier partition", in.Task)
			}
		default:
			t.Fatalf("unexpected turn: %q", in.Text)
		}
		return chat.WAAgentPlan{Lang: lang, Actions: []chat.WAAction{a}}, nil
	}
	providerCalls := startQuizMaterialProvider(t)
	first := Handle(ctx, s, Incoming{ID: "lecture", Chat: who, Text: "осы материалдан квиз құрастыр", Document: &Document{FileName: "lecture.docx", Data: doc}})
	if len(first) != 1 || !strings.Contains(first[0].Text, "қанша сұрақ") || len(requests) != 1 || requests[0].Count != 0 || len(providerCalls()) != 0 {
		t.Fatalf("expected a single count clarification, replies=%+v requests=%d generations=%v", first, len(requests), providerCalls())
	}
	second := dialogMessage(t, s, who, "count", "давай три вопроса, раздели их на части")
	if !strings.Contains(second, "На сколько частей") || len(requests) != 1 {
		t.Fatalf("expected one partition clarification before generation: %q", second)
	}
	third := dialogMessage(t, s, who, "parts", "по одному вопросу в каждой части")
	fourth := dialogMessage(t, s, who, "translation", "а теперь эти же вопросы на английском")
	if len(requests) != 3 || strings.Count(third, "/quiz/guest/") != 3 || strings.Count(fourth, "/quiz/guest/") != 3 || !strings.Contains(third, "Вопросов: 3. Частей: 3.") {
		t.Fatalf("lecture or three parts lost: %q / %q, adapter calls %d", third, fourth, len(requests))
	}
	if !requests[1].Notes || requests[1].Count != 3 || requests[1].LanguageExplicit || !requests[2].Notes || requests[2].Count != 3 || !requests[2].LanguageExplicit || requests[2].Lang != "en" {
		t.Fatal("notes, count or explicit translation lost on adapter requests")
	}
	if got := providerCalls(); strings.Join(got, ",") != "Russian,English" {
		t.Fatalf("provider languages = %v, want Russian then English", got)
	}
}

func TestAgentMaterialExplicitCountAndReadyIntent(t *testing.T) {
	testdb.Need(t)
	s := agentEnv(t)
	providerCalls := startQuizMaterialProvider(t)
	ctx := context.Background()
	doc := agentLectureDOCX(t)
	useMaterialQuizAdapter(t, func(QuizRequest) {})
	PlanAgent = func(_ context.Context, in chat.WAAgentInput) (chat.WAAgentPlan, error) {
		source := "previous"
		if strings.HasPrefix(in.Text, "по конспекту") {
			source = "notes"
		}
		a := chat.WAAction{Kind: "quiz", Source: source, Total: 3, Lang: "kk"}
		if strings.Contains(in.Text, "в 3 частях") {
			a.Parts, a.Split = 3, true
		}
		return chat.WAAgentPlan{Lang: "ru", Actions: []chat.WAAction{a}}, nil
	}
	for i, caption := range []string{"из файла сделай 3 вопроса", "по конспекту сделай 3 вопроса", "импортируй 3 готовых вопроса из файла", "импортируй 3 готовых вопроса из файла в 3 частях"} {
		data := doc
		if i == 3 {
			data = agentReadyDocx(t)
		}
		replies := Handle(ctx, s, Incoming{ID: fmt.Sprint(i), Chat: nextChat(false), Text: caption, Document: &Document{FileName: "material.docx", Data: data}})
		out := joined(replies)
		switch i {
		case 0, 1:
			if !strings.Contains(out, "/quiz/guest/") || !strings.Contains(out, "Количество вопросов: 3") {
				t.Fatalf("known count was not acted on for %q: %q", caption, out)
			}
		case 2:
			if len(replies) != 1 || !strings.Contains(out, "Готовые вопросы не найдены") || strings.Contains(out, "/quiz/") {
				t.Fatalf("explicit ready import treated a lecture as a question bank: %q", out)
			}
		case 3:
			if strings.Count(out, "/quiz/guest/") != 3 || !strings.Contains(out, "Вопросов: 7. Частей: 3.") {
				t.Fatalf("ready import did not deliver every original question in three parts: %q", out)
			}
		}
	}
	if got := providerCalls(); strings.Join(got, ",") != "Russian,Russian" {
		t.Fatalf("unexpected provider use: %v", got)
	}
}

func TestAgentMaterialLargeLectureUsesDurableJob(t *testing.T) {
	testdb.Need(t)
	s := agentEnv(t)
	t.Setenv("FEATURE_QUIZ", "true")
	t.Setenv("OPENAI_API_KEY", "")
	ctx := context.Background()
	who := nextChat(false)
	doc := agentLectureDOCX(t)
	useMaterialQuizAdapter(t, func(QuizRequest) { t.Fatal("large lecture entered synchronous generation") })
	PlanAgent = func(context.Context, chat.WAAgentInput) (chat.WAAgentPlan, error) {
		return chat.WAAgentPlan{Lang: "ru", Actions: []chat.WAAction{{Kind: "quiz", Source: "previous", Total: 48, PerPart: 12, Split: true, Lang: "ru"}}}, nil
	}
	out := joined(Handle(ctx, s, Incoming{ID: "large-lecture", Chat: who, Text: "из файла сделай 48 вопросов по 12 в части", Document: &Document{FileName: "lecture.docx", Data: doc}}))
	thread := dialogThread(t, s, who)
	if thread.JobID == "" || thread.Task.Total != 48 || thread.Task.Source != "notes" || !strings.Contains(out, "48") {
		t.Fatalf("large lecture did not queue: %q %+v", out, thread.Task)
	}
	var idem, enc string
	if err := db.QueryRow(ctx, `select idem,request_enc from wa_agent_jobs where id=$1`, thread.JobID).Scan(&idem, &enc); err != nil {
		t.Fatal(err)
	}
	job, err := openAgentData[agentQuizJob](s, "request/"+idem, s.HashHex("chat", who), enc)
	if err != nil || !bytes.Equal(job.Request.Data, doc) || !job.Request.Notes || job.Request.ReadyOnly || job.Request.Count != 48 || job.Action.Parts != 4 {
		t.Fatalf("job lost lecture bytes or generation settings: err=%v notes=%t count=%d parts=%d", err, job.Request.Notes, job.Request.Count, job.Action.Parts)
	}
}

func useMaterialQuizAdapter(t *testing.T, inspect func(QuizRequest)) {
	t.Helper()
	old := CreateQuiz
	t.Cleanup(func() { CreateQuiz = old })
	CreateQuiz = func(ctx context.Context, u *auth.User, r QuizRequest) QuizResult {
		inspect(r)
		res := quiz.WAQuiz(ctx, u, quiz.WARequest{OwnerKey: r.OwnerKey, Topic: r.Topic, FileName: r.FileName, Lang: r.Lang, ReplyLang: r.ReplyLang, Count: r.Count, Source: r.Source, Data: r.Data, AskCount: r.AskCount, Notes: r.Notes, ReadyOnly: r.ReadyOnly, LanguageExplicit: r.LanguageExplicit, FirstAnswerConfirmed: r.FirstAnswerConfirmed, Playable: r.Playable})
		return QuizResult{URL: res.URL, Count: res.Count, Source: res.Source, Error: res.Error, ConfirmFirst: res.ConfirmFirst, NeedCount: res.NeedCount, Notes: res.Notes, Ready: res.Ready}
	}
}

func startQuizMaterialProvider(t *testing.T) func() []string {
	t.Helper()
	var mu sync.Mutex
	var languages []string
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Messages []struct{ Content string } }
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) != 2 {
			t.Error("invalid quiz generation request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		system, source := req.Messages[0].Content, req.Messages[1].Content
		if !strings.Contains(system, "ONLY facts stated in the notes") || !strings.Contains(source, materialLecture) {
			t.Error("generation was not grounded in the full lecture")
		}
		lang := "unknown"
		for _, candidate := range []string{"Russian", "English", "Kazakh"} {
			if strings.Contains(system, "in "+candidate) {
				lang = candidate
			}
		}
		mu.Lock()
		languages = append(languages, lang)
		mu.Unlock()
		var items []map[string]any
		for i := 1; i <= 3; i++ {
			items = append(items, map[string]any{"type": "mcq", "prompt": fmt.Sprintf("Оптика %d?", i), "options": []string{"Преломление", "Дифракция", "Отражение", "Поляризация"}, "correct_index": 0, "explanation": "Это указано в тексте.", "source_quote": lectureEvidence})
		}
		answer, _ := json.Marshal(map[string]any{"title": "Оптика", "questions": items})
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]any{"content": string(answer)}}}})
	}))
	t.Cleanup(provider.Close)
	t.Setenv("FEATURE_QUIZ", "true")
	t.Setenv("WA_QUIZ_VERIFY_KEYS", "false")
	t.Setenv("OPENAI_API_KEY", "test-key")
	t.Setenv("OPENAI_BASE_URL", provider.URL)
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), languages...)
	}
}

func agentLectureDOCX(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, err := z.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(w, `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	for _, line := range strings.Split(materialLecture, "\n") {
		_, _ = io.WriteString(w, "<w:p><w:r><w:t>")
		_ = xml.EscapeText(w, []byte(line))
		_, _ = io.WriteString(w, "</w:t></w:r></w:p>")
	}
	_, _ = io.WriteString(w, "</w:body></w:document>")
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
