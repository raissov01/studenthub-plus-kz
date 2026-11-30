package wabot

import (
	"sync"
	"time"

	"github.com/raissov01/studenthub-plus-kz/backend/internal/chat"
)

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
	limit := m.limit
	if limit == 0 {
		limit = conversationRunes
	}
	now := m.now()
	previous := m.groups[key]
	if now.Sub(previous.updated) >= conversationTTL {
		previous.turns = nil
	}
	turns := appendConversation(previous.turns, question, answer, limit)
	m.store(key, turns, now)
}

func (m *conversationMemory) replace(key string, turns []chat.Msg, updated time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.store(key, turns, updated)
}

func (m *conversationMemory) store(key string, turns []chat.Msg, updated time.Time) {
	now := m.now()
	m.prune(now)
	if len(turns) == 0 || now.Sub(updated) >= conversationTTL {
		delete(m.groups, key)
		return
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
	m.groups[key] = groupConversation{turns: turns, updated: updated}
}

func (m *conversationMemory) expire() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prune(m.now())
}

func (m *conversationMemory) prune(now time.Time) {
	for key, v := range m.groups {
		if now.Sub(v.updated) >= conversationTTL {
			delete(m.groups, key)
		}
	}
}

func appendConversation(history []chat.Msg, question, answer string, limit int) []chat.Msg {
	turns := append(history, chat.Msg{Role: "user", Content: question}, chat.Msg{Role: "assistant", Content: answer})
	size := 0
	for _, turn := range turns {
		size += len([]rune(turn.Content.(string)))
	}
	for len(turns) > 0 && (len(turns) > conversationMessages || size > limit) {
		size -= len([]rune(turns[0].Content.(string))) + len([]rune(turns[1].Content.(string)))
		turns = turns[2:]
	}
	return turns
}
func (m *conversationMemory) forget(key string) { m.mu.Lock(); delete(m.groups, key); m.mu.Unlock() }
