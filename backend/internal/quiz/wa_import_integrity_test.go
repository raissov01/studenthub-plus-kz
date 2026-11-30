package quiz

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
)

func TestWAReadyKeyedNonChoiceAnswersAreNeverRegenerated(t *testing.T) {
	uid := newUser(t)
	newFakeAI(t, func(string) (int, string) { t.Error("ready keyed questions reached AI"); return 500, "" })
	for _, typ := range []string{TTrueFalse, TFill} {
		rows := [][]string{{"Question", "Type", "Option A", "Option B", "Correct"}}
		key := "true"
		if typ == TFill {
			key = "Paris"
		}
		for i := 1; i <= 3; i++ {
			rows = append(rows, []string{fmt.Sprintf("Original item %d?", i), typ, "", "", key})
		}
		data, err := writeXLSX(rows)
		if err != nil {
			t.Fatal(err)
		}
		for _, linked := range []bool{false, true} {
			var result WAResult
			req := WARequest{OwnerKey: strings.Repeat("k", 24), Data: data, FileName: typ + ".xlsx", Lang: "en"}
			if linked {
				result = WAQuiz(context.Background(), waUser(uid), req)
			} else {
				result = WAQuiz(context.Background(), nil, req)
			}
			if result.Error != "" || result.Count != 3 || result.NeedCount {
				t.Fatalf("ready %s linked=%t was discarded: %+v", typ, linked, result)
			}
			var qs []Question
			if linked {
				code := strings.Split(result.URL, "=")[1]
				readyDrafts.Lock()
				var preview readyResult
				_ = json.Unmarshal(readyDrafts.items[code].data, &preview)
				for _, item := range preview.Items {
					qs = append(qs, item.Question)
				}
				readyDrafts.Unlock()
			} else {
				value, ok := getGuest(strings.TrimPrefix(result.URL, "/quiz/guest/"))
				if !ok {
					t.Fatal("play missing")
				}
				qs = value.questions
			}
			if len(qs) != 3 || qs[0].Type != typ {
				t.Fatal("question type changed", qs)
			}
			if typ == TTrueFalse && (qs[0].CorrectBool == nil || !*qs[0].CorrectBool) {
				t.Fatal("boolean key lost")
			}
			if typ == TFill && (len(qs[0].Answers) != 1 || qs[0].Answers[0] != "Paris") {
				t.Fatal("fill key lost")
			}
		}
	}
	source := "1. Capital of France?\nAnswer: Paris\n2. SI unit of force?\nAnswer: newton"
	if res := WAQuiz(context.Background(), nil, WARequest{OwnerKey: strings.Repeat("f", 24), Source: source, Lang: "en"}); res.Error != "" || res.Count != 2 {
		t.Fatal("keyed text Q&A discarded", res)
	}
}

func TestWACacheDoesNotReuseAnEarlierFirstAnswerConfirmation(t *testing.T) {
	newUser(t)
	in := WARequest{OwnerKey: strings.Repeat("c", 24), Data: mustDocx(t, "???First?\n-One\n-Two\n???Second?\n-Left\n-Right"), FileName: "ready.docx", Lang: "en", FirstAnswerConfirmed: true}
	accepted := WAQuiz(context.Background(), nil, in)
	if accepted.Error != "" || accepted.URL == "" {
		t.Fatal("explicitly confirmed import failed", accepted)
	}
	in.FirstAnswerConfirmed = false
	unconfirmed := WAQuiz(context.Background(), nil, in)
	if !unconfirmed.ConfirmFirst || unconfirmed.URL != "" {
		t.Fatal("fresh upload reused previous permission", unconfirmed)
	}
}

func TestWAOwnedNotesUseSourceLanguageUnlessExplicit(t *testing.T) {
	uid := newUser(t)
	source := "Свет распространяется в вакууме со скоростью 299792458 метров в секунду. Показатель преломления вещества показывает отношение скорости света в вакууме к скорости в среде. Геометрическая оптика описывает распространение света и образование изображений линзами и зеркалами."
	wantLang := "Russian"
	providerCalls := 0
	newFakeAI(t, func(body string) (int, string) {
		providerCalls++
		var req struct{ Messages []struct{ Content string } }
		_ = json.Unmarshal([]byte(body), &req)
		if len(req.Messages) != 2 || !strings.Contains(req.Messages[0].Content, "in "+wantLang) || !strings.Contains(req.Messages[0].Content, "ONLY facts stated in the notes") || !strings.Contains(req.Messages[1].Content, source) {
			t.Error("notes language or grounding changed")
		}
		return 200, `{"title":"Оптика","questions":[{"type":"mcq","prompt":"Какова скорость света в вакууме?","options":["299792458 м/с","300 м/с","1 м/с","0 м/с"],"correct_index":0,"explanation":"Указано в конспекте.","source_quote":"Свет распространяется в вакууме со скоростью 299792458 метров в секунду."}]}`
	})
	req := WARequest{OwnerKey: strings.Repeat("n", 24), Data: mustDocx(t, "Қазақ ұлттық зерттеу университеті\n"+source), FileName: "notes.docx", Notes: true, Count: 1, Lang: "kk"}
	first := WAQuiz(context.Background(), waUser(uid), req)
	if first.Error != "" || first.Count != 1 {
		t.Fatal("Russian notes failed", first)
	}
	wantLang = "Kazakh"
	req.LanguageExplicit = true
	if res := WAQuiz(context.Background(), waUser(uid), req); res.Error != "" || res.Count != 1 || res.URL == first.URL || providerCalls != 2 {
		t.Fatal("explicit translation failed", res)
	}
}

func TestWAReadableLectureAsksForTotalWithoutGenerating(t *testing.T) {
	uid := newUser(t)
	newFakeAI(t, func(string) (int, string) {
		t.Error("readable lecture reached generation before a count")
		return 500, ""
	})
	for _, file := range []struct {
		name string
		data []byte
	}{
		{"lecture.docx", mustDocx(t, lecture)},
		{"lecture.pdf", mustPDF(t, strings.Split(lecture, "\n"))},
	} {
		for _, u := range []*auth.User{nil, waUser(uid)} {
			request := WARequest{OwnerKey: strings.Repeat("l", 24), Data: file.data, FileName: file.name, Lang: "ru"}
			if got := WAQuiz(context.Background(), u, request); !got.NeedCount || !got.Notes || got.Source != "" || got.URL != "" || got.Error != "" || got.Count != 0 {
				t.Errorf("%s linked=%t did not ask for the count: %+v", file.name, u != nil, got)
			}
			request.Notes = true
			if got := WAQuiz(context.Background(), u, request); !got.NeedCount || !got.Notes || got.URL != "" || got.Error != "" {
				t.Errorf("%s linked=%t did not clarify explicitly requested notes: %+v", file.name, u != nil, got)
			}
			request.Notes, request.ReadyOnly, request.Count = false, true, 3
			if got := WAQuiz(context.Background(), u, request); got.NeedCount || got.Ready || got.URL != "" || !strings.Contains(got.Error, "Готовые вопросы не найдены") {
				t.Errorf("%s linked=%t generated from an explicit ready import: %+v", file.name, u != nil, got)
			}
		}
	}
}

func TestWAReadyOnlyUnkeyedPromptsStayOriginal(t *testing.T) {
	uid := newUser(t)
	newFakeAI(t, func(string) (int, string) { t.Error("unkeyed ready bank reached AI"); return 500, "" })
	req := WARequest{OwnerKey: strings.Repeat("j", 24), Data: mustDocx(t, "1. Original prompt one?\n2. Original prompt two?"), FileName: "ready.docx", ReadyOnly: true, Count: 1, Lang: "en"}
	result := WAQuiz(context.Background(), waUser(uid), req)
	if !result.Ready || result.Count != 2 || !strings.HasPrefix(result.URL, "/quiz/new?import=") {
		t.Fatalf("unkeyed prompts did not reach a full ready preview: %+v", result)
	}
	readyDrafts.Lock()
	saved := readyDrafts.items[strings.TrimPrefix(result.URL, "/quiz/new?import=")]
	readyDrafts.Unlock()
	var draft readyResult
	if err := json.Unmarshal(saved.data, &draft); err != nil || len(draft.Items) != 2 {
		t.Fatalf("bad ready preview: %v %+v", err, draft)
	}
	for i, prompt := range []string{"Original prompt one?", "Original prompt two?"} {
		item := draft.Items[i]
		if item.Question.Prompt != prompt || item.Question.CorrectIndex != nil || strings.Join(item.Question.Answers, "") != "" || strings.Join(item.Issues, "") != "missing_answer" {
			t.Errorf("prompt or unknown key changed: %+v", item)
		}
	}
	if result := WAQuiz(context.Background(), nil, req); result.URL != "" || result.ConfirmFirst || !strings.Contains(result.Error, "answer keys") {
		t.Errorf("guest import accepted a missing key: %+v", result)
	}
}

func TestWAReadyActualCountKeepsPrivateAndPlayableCachesSeparate(t *testing.T) {
	uid := newUser(t)
	newFakeAI(t, func(string) (int, string) { t.Error("ready import reached generation"); return 500, "" })
	data := mustDocx(t, "???Original one?\n-First\n+Second\n???Original two?\n-Left\n+Right\n???Original three?\n-Away\n+Here")
	req := WARequest{OwnerKey: strings.Repeat("a", 24), Data: data, Lang: "en", ReadyOnly: true, Count: 200, PerPart: 3, Playable: true}
	preview := WAQuiz(context.Background(), waUser(uid), req)
	if !preview.Ready || preview.Count != 3 || !strings.HasPrefix(preview.URL, "/quiz/new?import=") {
		t.Fatalf("one actual part did not produce a private preview: %+v", preview)
	}
	req.PerPart = 2
	play := WAQuiz(context.Background(), waUser(uid), req)
	if !play.Ready || play.Count != 3 || !strings.HasPrefix(play.URL, "/quiz/guest/") {
		t.Fatalf("two actual parts did not produce a distinct playable quiz: %+v", play)
	}
	req.PerPart = 3
	if got := WAQuiz(context.Background(), waUser(uid), req); got.URL != preview.URL {
		t.Fatalf("single-part request reused a bearer link: %+v", got)
	}
}

func TestWANotesQueuePreflightEnforcesExistingPDFPageLimit(t *testing.T) {
	ctx := context.Background()
	pages := make([][]string, maxPages+1)
	for i := range pages {
		pages[i] = []string{"Plants use the light captured by chlorophyll to produce carbohydrates from carbon dioxide and water."}
	}
	data := mustPDF(t, pages...)
	if !WAFileIsNotes(ctx, data) {
		t.Fatal("fixture was not classified as a readable lecture")
	}
	if got := CheckWANotesFile(ctx, "lecture.pdf", data, "ru"); !strings.Contains(got, "до 30 страниц") {
		t.Fatalf("expected the live notes page limit before queue admission, got %q", got)
	}
	if got := CheckWANotesFile(ctx, "lecture.pdf", mustPDF(t, pages[:maxPages]...), "ru"); got != "" {
		t.Fatalf("a lecture at the page limit was rejected: %q", got)
	}
}

func TestWANotesQueuePreflightLeavesPhotoToTranscription(t *testing.T) {
	if got := CheckWANotesFile(context.Background(), "lecture.jpg", testJPEG(t, 300, 200, ""), "ru"); got != "" {
		t.Fatalf("photo was rejected before transcription: %q", got)
	}
}

func TestWAFirstAnswerConfirmationCannotEraseWordObjectWarnings(t *testing.T) {
	items := []readyItem{{Question: Question{Type: TMCQ, Prompt: "Original formula?", Options: []string{"First", "Second"}}, Issues: []string{"missing_answer", unsupportedWordObject}}}
	firstAnswerKeys(items)
	if items[0].Question.CorrectIndex == nil || *items[0].Question.CorrectIndex != 0 || len(items[0].Issues) != 1 || items[0].Issues[0] != unsupportedWordObject {
		t.Fatal("owner key confirmation hid source damage", items)
	}
	data := mustDocx(t, "&lt;question1&gt;Original?\n&lt;variant&gt;First\n&lt;variant&gt;Second")
	if legacyNeedsConfirmation(data, items) {
		t.Fatal("existing key unexpectedly needs confirmation")
	}
	items[0].Question.CorrectIndex = nil
	items[0].Issues = append(items[0].Issues, "missing_answer")
	if !legacyNeedsConfirmation(data, items) {
		t.Fatal("tagged bank did not ask for owner confirmation")
	}
}
