package wabot

import (
	"sync"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
)

// Only addressed, successfully answered group exchanges live here. No passive group messages, database writes,
// member identities or cross-group sharing. Entries expire after 30 minutes; six exchanges and 6,000 runes max.
var groupConversations = newGroupConversations()
var privateConversations = func() *conversationMemory { m := newGroupConversations(); m.limit = 12000; return m }()

type privateMemoryKey struct{}

type groupConversation struct {
	turns   []chat.Msg
	updated time.Time
}
type conversationMemory struct {
	mu     sync.Mutex
	groups map[string]groupConversation
	now    func() time.Time
	limit  int
}

func newGroupConversations() *conversationMemory {
	return &conversationMemory{groups: map[string]groupConversation{}, now: time.Now}
}

const conversationTTL = 30 * time.Minute
const conversationGroups = 256
const conversationMessages = 12
const conversationRunes = 6000

func (m *conversationMemory) load(key string) []chat.Msg {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.groups[key]
	if !ok {
		return nil
	}
	if m.now().Sub(v.updated) >= conversationTTL {
		delete(m.groups, key)
		return nil
	}
	return append([]chat.Msg(nil), v.turns...)
}
func (m *conversationMemory) add(key, question, answer string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	for k, v := range m.groups {
		if now.Sub(v.updated) >= conversationTTL {
			delete(m.groups, k)
		}
	}
	if _, ok := m.groups[key]; !ok && len(m.groups) >= conversationGroups {
		var oldest string
		var at time.Time
		for k, v := range m.groups {
			if oldest == "" || v.updated.Before(at) {
				oldest, at = k, v.updated
			}
		}
		delete(m.groups, oldest)
	}
	v := m.groups[key]
	v.turns = append(v.turns, chat.Msg{Role: "user", Content: question}, chat.Msg{Role: "assistant", Content: answer})
	size := 0
	for _, turn := range v.turns {
		size += len([]rune(turn.Content.(string)))
	}
	limit := m.limit
	if limit == 0 {
		limit = conversationRunes
	}
	for len(v.turns) > 0 && (len(v.turns) > conversationMessages || size > limit) {
		size -= len([]rune(v.turns[0].Content.(string))) + len([]rune(v.turns[1].Content.(string)))
		v.turns = v.turns[2:]
	}
	v.updated = now
	m.groups[key] = v
}
func (m *conversationMemory) forget(key string) { m.mu.Lock(); delete(m.groups, key); m.mu.Unlock() }
