package wabot

import (
	"context"
	"strings"
	"testing"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/testdb"
)

func TestNaturalCorrectionWithdrawsOnlyPartition(t *testing.T) {
	for _, tc := range []struct {
		name, request, change string
		parts                 int
	}{
		{"awaiting_number_of_parts", "Сделай по этим темам 24 вопроса, разбей на части", "не дели, одним квизом пж", 0},
		{"known_four_parts", "Сделай по этим темам 24 вопроса в 4 частях", "бөлмей, бір квиз пж", 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testdb.Need(t)
			s := agentEnv(t)
			who := nextChat(false)
			requests := dialogQuiz(t)
			PlanAgent = func(_ context.Context, in chat.WAAgentInput) (chat.WAAgentPlan, error) {
				switch in.Text {
				case Normalize(dialogSource):
					return chat.WAAgentPlan{Lang: "ru", Reply: "Темы получил."}, nil
				case tc.request:
					return chat.WAAgentPlan{Lang: "ru", Actions: []chat.WAAction{{Kind: "quiz", Source: "previous", Total: 24, Parts: tc.parts, Split: true, Lang: "ru"}}}, nil
				case tc.change:
					if in.Task.Total != 24 || !in.Task.Split || in.Source != dialogSource {
						t.Fatalf("wrong context before revision: %+v", in.Task)
					}
					return chat.WAAgentPlan{Lang: "ru", Actions: []chat.WAAction{{Kind: "quiz", Source: "previous", Total: 24, Split: false, Lang: "ru"}}}, nil
				default:
					t.Fatalf("unexpected input %q", in.Text)
					return chat.WAAgentPlan{}, nil
				}
			}
			dialogMessage(t, s, who, "topics", dialogSource)
			dialogMessage(t, s, who, "request", tc.request)
			before := len(*requests)
			out := dialogMessage(t, s, who, "revision", tc.change)
			state := dialogThread(t, s, who)
			if len(*requests) != before+1 || state.Task.Split || state.Task.Parts > 1 || state.Task.PerPart > 0 || state.Task.Total != 24 || state.Source != dialogSource || strings.Count(out, "https://") != 1 || strings.Contains(out, "?from=") {
				t.Fatalf("requested one 24-question quiz from the original notes; created %d quizzes, emitted %d links, waiting=%q retained split=%t parts=%d perPart=%d total=%d", len(*requests)-before, strings.Count(out, "https://"), state.Waiting, state.Task.Split, state.Task.Parts, state.Task.PerPart, state.Task.Total)
			}
		})
	}
}

func TestNaturalCorrectionHalfKnownEvenCount(t *testing.T) {
	testdb.Need(t)
	s := agentEnv(t)
	who := nextChat(false)
	requests := dialogQuiz(t)
	const first = "Сделай 24 вопроса по оптике"
	const correction = "многовато, давай вдвое меньше"
	PlanAgent = func(_ context.Context, in chat.WAAgentInput) (chat.WAAgentPlan, error) {
		n := 24
		switch in.Text {
		case first:
		case correction:
			if in.Task.Total != 24 || in.Task.Topic != "Оптика" {
				t.Fatalf("initial count/topic not retained: %+v", in.Task)
			}
			n = 12
		default:
			t.Fatalf("unexpected turn %q", in.Text)
		}
		return chat.WAAgentPlan{Lang: "ru", Actions: []chat.WAAction{{Kind: "quiz", Source: "topic", Topic: "Оптика", Total: n, Lang: "ru"}}}, nil
	}
	dialogMessage(t, s, who, "first", first)
	dialogMessage(t, s, who, "half", correction)
	state := dialogThread(t, s, who)
	if len(*requests) != 2 || (*requests)[1].Count != 12 || state.Task.Total != 12 || state.Waiting != "" {
		t.Fatalf("24 halved should generate 12: generations=%d final total=%d waiting=%q", len(*requests), state.Task.Total, state.Waiting)
	}
}

func TestNaturalCorrectionChangingOnlyLanguageKeepsPartition(t *testing.T) {
	testdb.Need(t)
	s := agentEnv(t)
	who := nextChat(false)
	requests := dialogQuiz(t)
	PlanAgent = func(_ context.Context, in chat.WAAgentInput) (chat.WAAgentPlan, error) {
		switch in.Text {
		case Normalize(dialogSource):
			return chat.WAAgentPlan{Lang: "ru", Reply: "Темы получил."}, nil
		case "Сделай 24 вопроса по этим темам в 4 частях":
			return chat.WAAgentPlan{Lang: "ru", Actions: []chat.WAAction{{Kind: "quiz", Source: "previous", Total: 24, Parts: 4, Split: true, Lang: "ru"}}}, nil
		case "не на рус, казакша жасаш":
			return chat.WAAgentPlan{Lang: "kk", Actions: []chat.WAAction{{Kind: "quiz", Source: "previous", Total: 24, Lang: "kk"}}}, nil
		case "казакша емес, на русском пж":
			return chat.WAAgentPlan{Lang: "ru", Actions: []chat.WAAction{{Kind: "quiz", Source: "previous", Total: 24, Lang: "ru"}}}, nil
		default:
			t.Fatalf("unexpected turn %q", in.Text)
			return chat.WAAgentPlan{}, nil
		}
	}
	dialogMessage(t, s, who, "source", dialogSource)
	dialogMessage(t, s, who, "split", "Сделай 24 вопроса по этим темам в 4 частях")
	for _, turn := range []struct{ q, lang string }{{"не на рус, казакша жасаш", "kk"}, {"казакша емес, на русском пж", "ru"}} {
		before := len(*requests)
		out := dialogMessage(t, s, who, turn.lang, turn.q)
		if len(*requests) != before+1 {
			t.Fatalf("missing generation for %q", turn.q)
		}
		req := (*requests)[before]
		if req.Lang != turn.lang || !req.LanguageExplicit || req.Source != dialogSource || req.Count != 24 || req.Parts != 4 || strings.Count(out, "https://") != 4 {
			t.Fatalf("expected %s, four parts, all 24 questions from original notes; got language=%q total=%d parts=%d", turn.lang, req.Lang, req.Count, req.Parts)
		}
	}
}

func TestRelativeQuizTotalChecksReferenceAndBounds(t *testing.T) {
	for _, tc := range []struct {
		q          string
		previous   chat.WAAction
		want       int
		recognized bool
	}{
		{"екі есе көп болсын", chat.WAAction{Total: 12}, 24, true},
		{"half as many please", chat.WAAction{Total: 24}, 12, true},
		{"в 2 раза меньше", chat.WAAction{Total: 24}, 12, true},
		{"вдвое меньше", chat.WAAction{Total: 25}, 0, true},
		{"вдвое меньше", chat.WAAction{Total: 24, Parts: 4, Split: true}, 0, false},
		{"вдвое больше", chat.WAAction{Total: 200}, 0, true},
		{"вдвое меньше вариантов", chat.WAAction{Total: 24}, 0, false},
		{"пока не решил", chat.WAAction{Total: 24}, 0, false},
	} {
		if n, ok := relativeQuizTotal(tc.q, tc.previous); n != tc.want || ok != tc.recognized {
			t.Errorf("%q from %+v: got (%d,%t), want (%d,%t)", tc.q, tc.previous, n, ok, tc.want, tc.recognized)
		}
	}
}

// The planner reports an explicit single part as Parts:1. A later count change
// must keep it one quiz instead of inheriting the old per-part size.
func TestSingleQuizSurvivesLaterCountChanges(t *testing.T) {
	testdb.Need(t)
	s := agentEnv(t)
	who := nextChat(false)
	requests := dialogQuiz(t)
	const request, single, double, exact = "Сделай по этим темам 12 вопросов по 4", "не дели, одним квизом", "вдвое больше", "давай 30"
	PlanAgent = func(_ context.Context, in chat.WAAgentInput) (chat.WAAgentPlan, error) {
		action := chat.WAAction{Kind: "quiz", Source: "previous", Lang: "ru"}
		switch in.Text {
		case Normalize(dialogSource):
			return chat.WAAgentPlan{Lang: "ru", Reply: "Темы получил."}, nil
		case request:
			action.Total, action.Parts, action.PerPart, action.Split = 12, 3, 4, true
		case single:
			action.Total, action.Parts, action.Split = 12, 1, true
		case double:
			action.Total = 24
		case exact:
			action.Total = 30
		default:
			t.Fatalf("unexpected input %q", in.Text)
		}
		return chat.WAAgentPlan{Lang: "ru", Actions: []chat.WAAction{action}}, nil
	}
	dialogMessage(t, s, who, "topics", dialogSource)
	dialogMessage(t, s, who, "request", request)
	for i, tc := range []struct {
		id, text string
		total    int
	}{{"single", single, 12}, {"double", double, 24}, {"exact", exact, 30}} {
		before := len(*requests)
		out := dialogMessage(t, s, who, tc.id, tc.text)
		state := dialogThread(t, s, who)
		if len(*requests) != before+1 {
			t.Fatalf("step %d: expected one new quiz, got %d", i, len(*requests)-before)
		}
		req := (*requests)[before]
		if req.Count != tc.total || req.Parts > 1 || req.PerPart != 0 || req.Playable || state.Task.PerPart != 0 || state.Task.Parts > 1 || strings.Count(out, "https://") != 1 {
			t.Fatalf("step %d: want one %d-question quiz, got request %+v, task parts=%d perPart=%d, links=%d", i, tc.total, req, state.Task.Parts, state.Task.PerPart, strings.Count(out, "https://"))
		}
	}
}
