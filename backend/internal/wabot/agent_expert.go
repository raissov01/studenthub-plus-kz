package wabot

// The expert hand-over of the WhatsApp agent (docs/WA_AGENT_V2.md): the cheap chat model can hand a whole turn to a
// stronger, ~20x dearer model. The cost is capped here: a global and a per-chat count of granted hand-overs per Almaty
// day, in memory (a restart resets them, which only ever allows a little more spend on a day with a deploy).

import (
	"sync"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/config"
)

const (
	expertMaxTokens   = 4000
	// The WhatsApp transport waits 150 s for the whole turn (cmd/wabot/api.go), cheap calls and tools included, so the
	// expert's share stays well below it: a 4000-token answer takes about half a minute.
	expertCallTimeout = 60 * time.Second
	expertTotalBudget = 90 * time.Second
)

const expertToolName = "think_harder"

// The description never names a vendor or a model: the agent's prompt keeps the stack secret.
const expertToolDesc = "Hand this whole turn to a stronger, slower model. Call it ONLY when a good answer needs real reasoning: solving a maths, physics, chemistry or programming problem step by step; a proof or derivation; checking the student's own solution; explaining a hard concept in depth; comparing or analysing something in detail; writing or reviewing a long structured text. Do NOT call it for greetings, small talk, thanks, simple facts or definitions you can state in a few sentences, timetable / grades / quiz / certificate / order requests (use their own tools), or anything you can answer well yourself. Call it alone: no other tool in the same step and no text. The stronger model sees the whole conversation and answers the user itself."

// expertDailyCaps: LLM_EXPERT_DAILY (all chats) and LLM_EXPERT_DAILY_CHAT (one chat). 0 switches the feature off.
func expertDailyCaps() (global, perChat int) {
	return config.Int("LLM_EXPERT_DAILY", 15), config.Int("LLM_EXPERT_DAILY_CHAT", 5)
}

// expertGuard counts the granted hand-overs of the current Almaty day.
type expertGuard struct {
	mu     sync.Mutex
	now    func() time.Time
	day    string
	global int
	chats  map[string]int
}

func newExpertGuard(now func() time.Time) *expertGuard {
	return &expertGuard{now: now, chats: map[string]int{}}
}

// roll starts a new day when the date changed, dropping every older entry. The caller holds the lock.
func (g *expertGuard) roll() {
	if d := g.now().In(almaty).Format("2006-01-02"); d != g.day {
		g.day, g.global, g.chats = d, 0, map[string]int{}
	}
}

func (g *expertGuard) room(chatKey string, global, perChat int) bool {
	return global > 0 && perChat > 0 && g.global < global && g.chats[chatKey] < perChat
}

// Room reports whether a hand-over would be granted to this chat now (nothing is counted).
func (g *expertGuard) Room(chatKey string) bool {
	global, perChat := expertDailyCaps()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.roll()
	return g.room(chatKey, global, perChat)
}

// Take grants a hand-over and counts it, or refuses.
func (g *expertGuard) Take(chatKey string) bool {
	global, perChat := expertDailyCaps()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.roll()
	if !g.room(chatKey, global, perChat) {
		return false
	}
	g.global++
	g.chats[chatKey]++
	return true
}

var expertBudget = newExpertGuard(time.Now)

// expertOffer is the hand-over of this turn, nil when the model must not be offered it: no expert configured, a
// dry/shadow turn (nothing may cost money there), or no budget left for this chat today.
func (e *v2Turn) expertOffer() *chat.AgentExpert {
	if e.dry || !chat.ExpertReady() {
		return nil
	}
	key := e.s.HashHex("chat", e.in.Chat)
	if !expertBudget.Room(key) {
		return nil
	}
	return &chat.AgentExpert{
		Tool:   tool(expertToolName, expertToolDesc, map[string]any{"reason": pStr("A few words, for the server log only.")}),
		Allow:  func() bool { return expertBudget.Take(key) },
		Effort: chat.ExpertEffort(),
		// a typical hand-over costs a few cents, the worst case about ten times that; the reply is clipped to
		// MaxAgentReply runes anyway, so a bigger token bound only buys wasted spend
		MaxTokens:    expertMaxTokens,
		ModelTimeout: expertCallTimeout,
		ModelBudget:  expertTotalBudget,
	}
}
