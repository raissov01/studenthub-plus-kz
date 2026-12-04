package wabot

// The long-term memory (longmem.go, docs/WA_MEMORY.md) behind the agent's ContextProvider.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
	"github.com/raissov01/studenthub-plus-kz/backend/internal/safego"
)

const memoryBudget = DefaultMemoryBudget

var memCompactWG sync.WaitGroup // background compactions (tests wait for them)

// memorySummarizer folds old messages (the cheap summary model); tests replace it.
var memorySummarizer Summarizer = chat.SummarizeConversation

// memoryContext reads and writes the memory package, and keeps the legacy thread / group window working beside it.
//   - Context: BuildContext; the legacy history is the fallback while a chat has no stored memory yet.
//   - Remember: AppendTurn (only while WA_AGENT_V2 is on, so the old path writes nothing new) and, when the window is
//     nearly full, a background Compact with the cheap summary model: it never delays the answer.
//   - RememberFact: UpsertFact, private chat of a linked account only.
//   - IsForget: IsForgetRequest, the only forget rule.
//   - Forget: ForgetMe (ForgetChat for a guest) plus the legacy cache and thread history.
type memoryContext struct{ legacy legacyContext }

type memState struct {
	legacy  any
	compact bool
}

func memRef(r *ContextRequest) ChatRef {
	if r.Group {
		return GroupChat(r.Chat)
	}
	return PrivateChat(r.Chat)
}

func (p memoryContext) Context(ctx context.Context, s Settings, r *ContextRequest) AgentContext {
	base := p.legacy.Context(ctx, s, r)
	st := &memState{legacy: r.state}
	r.state = st
	pc, err := NewMemory(s).BuildContext(ctx, memRef(r), r.UserID, Budget{Total: memoryBudget})
	if err != nil {
		return base
	}
	out := AgentContext{Summary: pc.Summary, Recent: pc.Recent}
	for _, f := range pc.Facts {
		out.Facts = append(out.Facts, fmt.Sprintf("%s: %s", f.Key, f.Value))
	}
	if len(out.Recent) == 0 {
		out.Recent = base.Recent
	}
	st.compact = pc.Tokens*2 >= memoryBudget // half full: older rows may already be outside the window; Compact decides
	return out
}

func (p memoryContext) Remember(ctx context.Context, s Settings, r *ContextRequest, user, answer string) {
	st, _ := r.state.(*memState)
	if st != nil {
		r.state = st.legacy
	}
	p.legacy.Remember(ctx, s, r, user, answer)
	if st != nil {
		r.state = st
	}
	if !agentV2On() {
		return
	}
	userID := r.UserID
	if r.Group {
		userID = 0
	}
	m := NewMemory(s)
	stored, err := m.AppendTurn(ctx, memRef(r), userID, user, answer)
	if err != nil {
		log.Printf("wabot: memory append failed")
		return
	}
	if stored && st != nil && st.compact {
		if ok, _ := allow(ctx, "wa:memcompact:"+r.ChatHash, 1, 10*time.Minute); ok {
			memCompactWG.Add(1)
			safego.Go("wabot: memory compaction", func() {
				defer memCompactWG.Done()
				cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
				defer cancel()
				if _, err := m.Compact(cctx, memRef(r), memorySummarizer); err != nil && !errors.Is(err, ErrMemConflict) {
					log.Printf("wabot: memory compaction failed")
				}
			})
		}
	}
}

func (memoryContext) SupportsFacts() bool { return true }

func (memoryContext) RememberFact(ctx context.Context, s Settings, r *ContextRequest, key, value string) error {
	if r.Group || r.UserID <= 0 {
		return errNoFacts
	}
	if key == "" {
		key = "note"
	}
	return NewMemory(s).UpsertFact(ctx, r.UserID, key, value, FactFromUser)
}

func (memoryContext) IsForget(text string) bool { return IsForgetRequest(text) }

func (p memoryContext) Forget(ctx context.Context, s Settings, r *ContextRequest) error {
	m := NewMemory(s)
	var err error
	if r.UserID > 0 {
		err = m.ForgetMe(ctx, PrivateChat(r.Chat), r.UserID)
	} else {
		err = m.ForgetChat(ctx, PrivateChat(r.Chat))
	}
	if err != nil {
		return err
	}
	return p.legacy.Forget(ctx, s, r)
}
