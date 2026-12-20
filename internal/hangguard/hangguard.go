// Package hangguard is the one bound of a test's wait for what it is waiting on
// (mw-gq6.2073). A test that waits for a channel, a lock or a call to end waits
// so that a deadlock ends the test with a message, not to measure how fast the
// host is: a bound of 2 s to 20 s failed a sound landing whenever the host was
// loaded and the work merely slow (mw-gq6.2064's own branch, 2026-12-20). The
// bound is a hang guard: a minute or more, met only by a wait that never ends.
//
// A short window in which nothing must happen, and a test whose subject is the
// time itself, do not use it: they say so on their line ('// a real-time wait:
// <reason>').
package hangguard

import (
	"context"
	"time"
)

// Bound is how long a test waits for what it waits on before it calls the wait
// a hang. It is far over what a loaded host takes, and under go test's own
// timeout of 10 minutes, so a deadlock still ends in a message of the test's.
const Bound = 2 * time.Minute

// After is a channel that fires once Bound has passed: the hang guard of a
// select that has its own message for it.
func After() <-chan time.Time {
	return time.After(Bound)
}

// Context is parent with Bound as its deadline: for a call a test makes that
// must come back, and takes its context.
func Context(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, Bound)
}

// T is what Wait and Within need of a test: *testing.T and *testing.B have it.
type T interface {
	Helper()
	Fatalf(format string, args ...any)
}

// Wait returns what comes on ch, and fails the test, naming what it waited for,
// if nothing has come by Bound.
func Wait[V any](t T, what string, ch <-chan V) V {
	t.Helper()
	return Within(t, Bound, what, ch)
}

// Within is Wait with a bound of the caller's: the test of Wait itself makes it
// short, and no other test should.
func Within[V any](t T, bound time.Duration, what string, ch <-chan V) V {
	t.Helper()
	timer := time.NewTimer(bound)
	defer timer.Stop()
	select {
	case got := <-ch:
		return got
	case <-timer.C:
		t.Fatalf("%s did not happen in %s: the test is waiting for it still, and gives up as a hang", what, bound)
		var none V
		return none
	}
}

// Call runs call and returns what it returns, and fails the test, naming what
// the call is, if it has not returned by Bound. It is for a call that must not
// wait for what it is made to wait on: the test makes that wait endless, so a
// call that does wait ends in this message and not in a measure of how long a
// host took (mw-gq6.2079). The call is left running when it is given up on.
func Call[V any](t T, what string, call func() V) V {
	t.Helper()
	return callWithin(t, Bound, what, call)
}

// callWithin is Call with a bound of the caller's: the test of Call itself makes
// it short, and no other test should.
func callWithin[V any](t T, bound time.Duration, what string, call func() V) V {
	t.Helper()
	done := make(chan V, 1)
	go func() { done <- call() }()
	return Within(t, bound, what, done)
}
