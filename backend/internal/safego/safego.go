// Package safego runs background work that cannot take the whole API down: a panic in a goroutine that nobody
// recovers kills the process (site, bots, cron), so every fire-and-forget goroutine of the server starts through Go,
// and every tick of a long-running loop runs through Do (audit 2026-12-04 M18). The panic is logged with its stack.
package safego

import (
	"log"
	"runtime/debug"
)

// Go runs fn in a new goroutine; a panic in it is recovered and logged under name.
func Go(name string, fn func()) {
	go func() {
		defer Recover(name, nil)
		fn()
	}()
}

// Do runs fn in the calling goroutine and recovers a panic in it (logged under name): one bad tick of a poller does
// not stop the loop. It reports whether fn panicked.
func Do(name string, fn func()) (panicked bool) {
	defer Recover(name, func() { panicked = true })
	fn()
	return false
}

// Recover must be deferred directly (defer safego.Recover(name, then)): it recovers a panic of the calling goroutine,
// logs it with the stack and then runs then (when not nil), e.g. to record a failure the caller waits for.
func Recover(name string, then func()) {
	if v := recover(); v != nil {
		log.Printf("safego: %s: panic: %v\n%s", name, v, debug.Stack())
		if then != nil {
			then()
		}
	}
}
