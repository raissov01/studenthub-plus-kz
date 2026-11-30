package quiz

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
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
	req := WARequest{OwnerKey: strings.Repeat("n", 24), Data: mustDocx(t, source), FileName: "notes.docx", Notes: true, Count: 1, Lang: "kk"}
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
