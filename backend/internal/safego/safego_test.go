package safego

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"
	"time"
)

func TestGoRecoversAndLogs(t *testing.T) {
	logged := make(chan string, 1)
	log.SetOutput(writerFunc(func(p []byte) (int, error) {
		select {
		case logged <- string(p):
		default:
		}
		return len(p), nil
	}))
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	Go("test job", func() {
		var m map[string]int
		m["x"] = 1 // nil map write: a runtime panic
	})
	select {
	case s := <-logged:
		// the process is still here; the panic was logged with its name and stack
		if !strings.Contains(s, "safego: test job: panic: assignment to entry in nil map") || !strings.Contains(s, "goroutine") {
			t.Fatalf("log: %q", s)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("panic not logged")
	}
}

func TestDoAndRecover(t *testing.T) {
	log.SetOutput(&bytes.Buffer{})
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	if Do("ok", func() {}) {
		t.Fatal("no panic reported as one")
	}
	if !Do("tick", func() { panic("boom") }) {
		t.Fatal("panic not reported")
	}
	failed := false
	func() {
		defer Recover("waited", func() { failed = true })
		panic(42)
	}()
	if !failed {
		t.Fatal("then not called")
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }
