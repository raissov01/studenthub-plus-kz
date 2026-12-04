package wabot

// Emoji reactions (docs/WHATSAPP_BOT.md «Реакциялар»): the agent may put one emoji from a fixed list on the message it
// answers, when that is the natural human response (thanks, praise, good news, a joke). WA_REACTIONS turns the react tool
// on (off by default: the tool list does not change). The tool is offered only in turns the agent already handles —
// private chats and group messages that called the bot — never to a keyword-only match or a dry (shadow) run. A
// reaction-only turn is stored as a short note («[реакция: ❤️]»), never as text to send or replay.

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
)

// reactionsOn: WA_REACTIONS (default off).
func reactionsOn() bool { return config.Bool("WA_REACTIONS", false) }

// reactionEmojis is the allow-list; anything else is refused and never sent.
var reactionEmojis = []string{"👍", "❤️", "🙏", "😂", "🔥", "🎉", "👌", "😢"}

// reactPerHour caps the reactions in one chat per hour.
const reactPerHour = 6

// reactionNote is what the history keeps for a reaction-only turn.
func reactionNote(lang, emoji string) string {
	return tr(lang, "[реакция: "+emoji+"]", "[реакция: "+emoji+"]", "[reaction: "+emoji+"]")
}

// reBotNote: a line that only repeats a reaction or sticker note (the model copies it from the history); never sent.
var reBotNote = regexp.MustCompile(`(?i)^\[\s*(реакция|reaction|стикер|sticker)\s*:[^\]\n]{0,32}\]$`)

// stripBotNotes drops such note lines from the model's answer ("" = nothing else was written).
func stripBotNotes(text string) string {
	if !strings.Contains(text, "[") {
		return text
	}
	lines := strings.Split(text, "\n")
	kept := lines[:0]
	for _, l := range lines {
		if !reBotNote.MatchString(strings.TrimSpace(l)) {
			kept = append(kept, l)
		}
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

// normalizeReaction returns the allow-listed emoji ("" = refused). A heart without the variation selector is the heart.
func normalizeReaction(s string) string {
	s = strings.TrimSpace(s)
	if s == "❤" {
		s = "❤️"
	}
	if slices.Contains(reactionEmojis, s) {
		return s
	}
	return ""
}

// reactOffered: the flag is on, the turn is real and the bot was called (private chats always are).
func (e *v2Turn) reactOffered() bool {
	return reactionsOn() && !e.dry && (!e.group || e.called)
}

func (e *v2Turn) reactTool() (string, map[string]any) {
	next := "then answer in words if the message also needs words, or call no_reply if the reaction is the whole response"
	if !e.group {
		next = "then answer in words if the message also needs words, or reply with just no_reply if the reaction is the whole response"
	}
	desc := "Put ONE emoji reaction on the user's message when a reaction is the natural human response: thanks, praise, a greeting, good news, a joke; an apology or a complaint gets 🙏. Do NOT react to every ordinary question or request. At most one reaction per message. It does not answer by itself: " + next + "."
	return desc, map[string]any{"emoji": pEnum("The reaction.", reactionEmojis...)}
}

// runReact records the turn's reaction. It never ends the turn: the model answers or stays silent after it.
func (e *v2Turn) runReact(ctx context.Context, raw json.RawMessage) (chat.AgentToolResult, error) {
	var a struct {
		Emoji string `json:"emoji"`
	}
	emoji := ""
	if json.Unmarshal(raw, &a) == nil {
		emoji = normalizeReaction(a.Emoji)
	}
	if emoji == "" {
		return chat.AgentToolResult{Output: "not sent: the emoji must be one of " + strings.Join(reactionEmojis, " ")}, nil
	}
	e.kinds = append(e.kinds, "react")
	if e.dry || !e.reactOffered() {
		return chat.AgentToolResult{Output: "(dry-run) no reaction"}, nil
	}
	if e.reaction != "" {
		return chat.AgentToolResult{Output: "already reacted to this message; do not react again"}, nil
	}
	if ok, _ := allow(ctx, "wa:react:"+e.s.HashHex("chat", e.in.Chat), reactPerHour, time.Hour); !ok {
		return chat.AgentToolResult{Output: "not now: no reaction is sent. Answer in words only if the message needs words, otherwise stay silent."}, nil
	}
	e.reaction = emoji
	return chat.AgentToolResult{Output: "The reaction will be sent."}, nil
}

// withReaction puts the turn's reaction on the first reply (a reply on its own when there is none).
func withReaction(replies []Reply, emoji string) []Reply {
	if emoji == "" {
		return replies
	}
	if len(replies) == 0 {
		return []Reply{{Reaction: emoji}}
	}
	replies[0].Reaction = emoji
	return replies
}
