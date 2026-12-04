package wabot

// Emoji reactions (docs/WHATSAPP_BOT.md «Реакциялар»): the agent may put one emoji from a fixed list on the message it
// answers, when that is the natural human response (thanks, praise, good news, a joke). WA_REACTIONS turns the react tool
// on (off by default: the tool list does not change). The tool is offered only in turns the agent already handles —
// private chats and group messages that called the bot — never to a keyword-only match or a dry (shadow) run. A
// reaction-only turn is stored as a short note («[реакция: ❤️]»), never as text to send or replay.

import (
	"context"
	"encoding/json"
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

// botNotes are the exact notes the history keeps (a reaction from the allow-list or a sticker label, in kk/ru/en).
var botNotes = func() []string {
	var out []string
	for _, lang := range []string{"kk", "ru", "en"} {
		for _, e := range append(append([]string{}, reactionEmojis...), "❤") {
			out = append(out, reactionNote(lang, e))
		}
		for _, s := range stickerSet {
			out = append(out, stickerNote(s.key, lang))
		}
	}
	return out
}()

// leadingBotNote is the length of the exact note a line starts with (case-insensitive), 0 = none.
func leadingBotNote(l string) int {
	for _, n := range botNotes {
		if len(l) >= len(n) && strings.EqualFold(l[:len(n)], n) {
			return len(n)
		}
	}
	return 0
}

// stripBotNotes drops the notes the model copied from the history: a line that is a note, or a note at the start of a
// line before the real text. Any other bracketed text («[Реакция: 2H₂ + O₂ → 2H₂O]») stays. "" = nothing else was written.
func stripBotNotes(text string) string {
	if !strings.Contains(text, "[") {
		return text
	}
	lines := strings.Split(text, "\n")
	kept := lines[:0]
	changed := false
	for _, l := range lines {
		t := strings.TrimSpace(l)
		for n := leadingBotNote(t); n > 0; n = leadingBotNote(t) {
			t, changed = strings.TrimSpace(t[n:]), true
		}
		if t == "" && strings.TrimSpace(l) != "" {
			continue
		}
		if t != strings.TrimSpace(l) {
			l = t
		}
		kept = append(kept, l)
	}
	if !changed {
		return text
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

// softGuarded: the turn runs under the soft guard (an insult, a prompt probe): no reaction or sticker then.
func softGuarded(ctx context.Context) bool {
	on, _ := ctx.Value(softGuardKey{}).(bool)
	return on
}

// reactOffered: the flag is on, the turn is real, not under the soft guard, and the bot was called (private chats
// always are).
func (e *v2Turn) reactOffered(ctx context.Context) bool {
	return reactionsOn() && !e.dry && !softGuarded(ctx) && (!e.group || e.called)
}

func (e *v2Turn) reactKey() string { return "wa:react:" + e.s.HashHex("chat", e.in.Chat) }

func (e *v2Turn) reactTool() (string, map[string]any) {
	next := "then answer in words if the message also needs words, or call no_reply if the reaction is the whole response"
	if !e.group {
		next = "a question or a request ALWAYS gets a text answer after it; only thanks, ok, a greeting, praise or an emoji may get the reaction alone (then reply with just no_reply)"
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
	if e.dry || !e.reactOffered(ctx) {
		return chat.AgentToolResult{Output: "(dry-run) no reaction"}, nil
	}
	if e.reaction != "" {
		return chat.AgentToolResult{Output: "already reacted to this message; do not react again"}, nil
	}
	// only looked at here: the count is taken when the reaction really goes out (finishReplies)
	if used(ctx, e.reactKey(), time.Hour) >= reactPerHour {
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
