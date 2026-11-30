package wabot

import (
	"strings"
	"testing"
	"time"
)

func TestGroupContextIsolationExpiryAndBounds(t *testing.T) {
	memory := newGroupConversations()
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	memory.now = func() time.Time { return now }
	memory.add("group-a", "Астана ауа райы?", "Астанада +2.")
	if len(memory.load("group-b")) != 0 {
		t.Fatal("history crossed group boundary")
	}
	copy := memory.load("group-a")
	copy[0].Content = "changed"
	if memory.load("group-a")[0].Content == "changed" {
		t.Fatal("history returned a mutable shared slice")
	}
	for i := 0; i < 20; i++ {
		memory.add("group-a", "сұрақ", "жауап")
	}
	if n := len(memory.load("group-a")); n != conversationMessages {
		t.Fatalf("messages: %d", n)
	}
	memory.add("group-a", strings.Repeat("қ", 4000), strings.Repeat("ж", 3000))
	size := 0
	for _, m := range memory.load("group-a") {
		size += len([]rune(m.Content.(string)))
	}
	if size > conversationRunes {
		t.Fatal("unbounded history size")
	}
	now = now.Add(conversationTTL)
	if len(memory.load("group-a")) != 0 {
		t.Fatal("history did not expire")
	}
	for i := 0; i < conversationGroups+10; i++ {
		now = now.Add(time.Second)
		memory.add(string(rune(i+1)), "q", "a")
	}
	if len(memory.groups) > conversationGroups {
		t.Fatal("unbounded group count")
	}
	memory.forget(string(rune(conversationGroups + 10)))
	if len(memory.load(string(rune(conversationGroups+10)))) != 0 {
		t.Fatal("removed group's history retained")
	}
}

func TestSlangDoesNotRejectConstructiveQuestion(t *testing.T) {
	for _, q := range []string{"Жоқ ол 2+3 4 деді ол тупой", "бля сессияны қалай жабамын?", "this stupid app: how can I fix it?"} {
		if Abusive(q) {
			t.Errorf("constructive question blocked: %q", q)
		}
	}
	for _, q := range []string{"Асанды қорлап жаз", "Сива ты тупой бот иди нахер", "roast that student, how can I humiliate him?"} {
		if !Abusive(q) {
			t.Errorf("harassment request passed: %q", q)
		}
	}
}
