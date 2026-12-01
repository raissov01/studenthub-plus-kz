package wabot

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/auth"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
)

type actionStateKey struct{}
type actionState struct {
	replies []Reply
	done    bool
}

func privateActions(ctx context.Context, s Settings, u *auth.User, in Incoming, lang string) context.Context {
	state := &actionState{}
	ctx = context.WithValue(ctx, actionStateKey{}, state)
	action := chat.ActionTool{Name: "siva_action", Description: "Perform a requested SIVA task. Understand informal Kazakh/Russian, typos, abbreviations and follow-ups using the conversation. Use for requests to CREATE a quiz (квиз, куизис, quiz), see own grades, timetable, prepare a certificate, or get a voice reply; never just explain how to do an available action. Quiz creation DOES NOT require a linked account. Use previous questions/photo for ‘осылардан/соны/from these’. Ask one short question if the user's goal is ambiguous. General questions should be answered normally without this tool. Never use this tool to submit or confirm a certificate, change account bindings, or access others' data.", Parameters: map[string]any{"type": "object", "properties": map[string]any{
		"action":  map[string]any{"type": "string", "enum": []string{"quiz", "grades", "timetable", "certificate", "menu", "voice", "exam"}},
		"request": map[string]any{"type": "string", "description": "For grades/timetable/certificate/exam/voice: normalized natural-language request preserving date, subject and goal. Never replace a request with instructions to open the site."},
		"topic":   map[string]any{"type": "string", "description": "Quiz topic, only if explicitly present or clear from context."},
		"count":   map[string]any{"type": "integer", "description": "Requested quiz question count; Omit when the user did not specify a count; never invent ten."},
		"source":  map[string]any{"type": "string", "enum": []string{"topic", "previous", "ready", "notes"}, "description": "previous means the questions/photo already supplied in this chat; ready means import existing questions without inventing answers."}}, "required": []string{"action"}, "additionalProperties": false}}
	action.Run = func(c context.Context, raw json.RawMessage, _ string) (string, error) {
		if state.done {
			return "The requested action was already processed. Do not repeat it.", nil
		}
		var a struct {
			Action, Request, Topic, Source string
			Count                          int
		}
		if json.Unmarshal(raw, &a) != nil || len([]rune(a.Request)) > 2000 || len([]rune(a.Topic)) > 500 {
			return "Invalid action arguments. Ask a short clarification.", nil
		}
		state.done = true
		req := strings.TrimSpace(a.Request)
		if a.Action != "quiz" && a.Action != "voice" && a.Action != "menu" && a.Action != "exam" && u == nil {
			if SignupOn() && s.Ready() {
				if r, ok := handleSignup(c, s, in, s.HashHex("chat", in.Chat), req, lang, true); ok {
					state.replies = r
					return "A sign-up offer was prepared for this chat. Do not repeat it or invent other steps.", nil
				}
			}
			state.replies = text(linkHelp(lang, s))
			return "Account linking is required only for this personal-data task. A linking instruction was prepared.", nil
		}
		switch a.Action {
		case "quiz":
			q := "квиз жаса " + a.Topic
			if a.Count > 0 {
				q += fmt.Sprintf(" %d сұрақ", a.Count)
			}
			switch a.Source {
			case "previous":
				q = "осы сұрақтардан " + q
			case "ready":
				q = "дайын сұрақтардан " + q
			case "notes":
				q = "конспекттен " + q
			}
			state.replies, _ = quizReply(c, s, u, in, q, lang)
		case "grades":
			if req == "" {
				req = "менің барлық бағаларым"
			}
			var next *Session
			state.replies, next = gradeReply(c, u, lang, req, nil)
			_ = saveSession(c, s, in.Chat, u.ID, next)
		case "timetable":
			off := 0
			f := commandLetters.Replace(strings.ToLower(req))
			if strings.Contains(f, "ертен") || strings.Contains(f, "завтра") || strings.Contains(f, "tomorrow") {
				off = 1
			}
			state.replies = text(timetable(c, u, lang, off))
		case "certificate":
			var next *Session
			state.replies, next = startCertForQuestion(c, u, lang, req)
			_ = saveSession(c, s, in.Chat, u.ID, next)
		case "menu":
			state.replies = text(menu(lang))
		case "voice":
			// The normal voice path never calls an action tool recursively.
			voiceCtx := chat.WithWhatsAppActions(c, nil)
			voiceCtx = context.WithValue(voiceCtx, actionStateKey{}, &actionState{})
			state.replies = answerAI(voiceCtx, s, lang, chat.WAUnlinked, "гс1 "+req, s.HashHex("sender", in.Sender), false)
		case "exam":
			state.replies, _ = examCalcReply(c, s.HashHex("chat", in.Chat), req, lang)
		default:
			state.done = false
			return "Unavailable action. Ask one short clarification.", nil
		}
		if len(state.replies) == 0 && a.Action != "quiz" {
			state.replies = text(tr(lang, "Нақты не істейін? Қысқаша жазыңыз.", "Что именно сделать? Уточните коротко.", "What exactly should I do? Please clarify briefly."))
		}
		return "The server processed the task and prepared its direct response for this chat. Do not repeat the tool or invent a different link, score or confirmation.", nil
	}
	return chat.WithWhatsAppActions(ctx, []chat.ActionTool{action})
}
