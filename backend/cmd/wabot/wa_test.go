package main

import (
	"context"
	"testing"
	"time"
)

func TestThrottleBoundsMap(t *testing.T) {
	w := &WA{last: map[string]time.Time{"old": time.Now().Add(-2 * time.Minute)}}
	if err := w.throttle(context.Background(), "new"); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.last["old"]; ok || len(w.last) != 1 {
		t.Fatalf("%v", w.last)
	}
}
