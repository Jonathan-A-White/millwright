package hostlock_test

import (
	"testing"
	"time"
)

// hangGuard is the real-time bound of a wait for a call that must come back: met
// only by a call that never returns, and not by a loaded host being slow. A test
// that means "this call does not wait" makes what it would wait on endless and
// bounds the call by this, in place of bounding how long it took (mw-gq6.2063).
const hangGuard = 2 * time.Minute

// endsBeforeTheHangGuard runs call and returns what it returned, failing the
// test if it has not come back by hangGuard.
func endsBeforeTheHangGuard[T any](t *testing.T, what string, call func() T) T {
	t.Helper()
	done := make(chan T, 1)
	go func() { done <- call() }()
	select {
	case got := <-done:
		return got
	case <-time.After(hangGuard):
		t.Fatalf("%s did not come back in %s", what, hangGuard)
		panic("unreachable")
	}
}
