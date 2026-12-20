package hangguard

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
)

// aRecordedTest stands for the *testing.T of a test that fails: Fatalf records
// the message and ends the goroutine it was called in, as the real one does.
type aRecordedTest struct{ said chan string }

func (aRecordedTest) Helper() {}

func (r aRecordedTest) Fatalf(format string, args ...any) {
	r.said <- fmt.Sprintf(format, args...)
	runtime.Goexit()
}

func TestAWaitThatNeverEndsFailsNamingWhatWasWaitedFor(t *testing.T) {
	recorded := aRecordedTest{said: make(chan string, 1)}
	never := make(chan struct{})
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		Within(recorded, 20*time.Millisecond, "the second grind to start", never)
	}()
	<-ended
	select {
	case said := <-recorded.said:
		for _, want := range []string{"the second grind to start", "20ms"} {
			if !strings.Contains(said, want) {
				t.Errorf("expected the failure to say %q, got %q", want, said)
			}
		}
	default:
		t.Fatal("expected a wait that never ends to fail the test, it did not")
	}
}

func TestAWaitThatEndsReturnsWhatCameAndFailsNothing(t *testing.T) {
	recorded := aRecordedTest{said: make(chan string, 1)}
	came := make(chan int, 1)
	came <- 7
	if got := Within(recorded, time.Minute, "a number", came); got != 7 {
		t.Errorf("expected 7, got %d", got)
	}
	if got := Wait(t, "a number", func() chan int { c := make(chan int, 1); c <- 8; return c }()); got != 8 {
		t.Errorf("expected 8, got %d", got)
	}
	if len(recorded.said) != 0 {
		t.Errorf("expected no failure, got %q", <-recorded.said)
	}
}

// The bound is one a loaded host does not overrun: a minute at least, and under
// the 10 minutes go test gives a package, so a deadlock still ends in a message.
func TestTheBoundIsAMinuteOrMoreAndUnderGoTestsOwnTimeout(t *testing.T) {
	if Bound < time.Minute || Bound >= 10*time.Minute {
		t.Errorf("expected a bound of a minute or more and under 10 minutes, got %s", Bound)
	}
}

func TestTheContextAndTheChannelEndAtTheBound(t *testing.T) {
	ctx, cancel := Context(context.Background())
	defer cancel()
	deadline, ok := ctx.Deadline()
	if !ok {
		t.Fatal("expected a deadline")
	}
	if left := time.Until(deadline); left > Bound || left < Bound-time.Minute {
		t.Errorf("expected the deadline to be the bound off, got %s", left)
	}
	if After() == nil {
		t.Error("expected a channel")
	}
}

func TestACallThatNeverReturnsFailsNamingIt(t *testing.T) {
	recorded := aRecordedTest{said: make(chan string, 1)}
	stop := make(chan struct{})
	defer close(stop)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		callWithin(recorded, 20*time.Millisecond, "the refresh", func() int { <-stop; return 1 })
	}()
	<-ended
	select {
	case said := <-recorded.said:
		if !strings.Contains(said, "the refresh") || !strings.Contains(said, "20ms") {
			t.Errorf("expected the failure to name the call and the bound, got %q", said)
		}
	default:
		t.Fatal("expected a call that never returns to fail the test, it did not")
	}
}

func TestACallThatReturnsGivesWhatItReturned(t *testing.T) {
	if got := Call(t, "a sum", func() int { return 2 + 3 }); got != 5 {
		t.Errorf("expected 5, got %d", got)
	}
}
