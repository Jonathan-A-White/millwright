package apptest

import (
	"context"
	"fmt"
	"sync"

	"github.com/Jonathan-A-White/millwright/application"
)

// FakeBoxRunner is an in-memory application.BoxRunner: a test says what a box
// prints and the status it exits with, and reads back what was run where.
type FakeBoxRunner struct {
	mu     sync.Mutex
	Output string
	Status int
	Err    error
	calls  []BoxRunCall
}

// BoxRunCall is one command run on a box.
type BoxRunCall struct {
	Box  string
	Argv []string
}

var _ application.BoxRunner = (*FakeBoxRunner)(nil)

// Calls is every command run, oldest first.
func (f *FakeBoxRunner) Calls() []BoxRunCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]BoxRunCall(nil), f.calls...)
}

// RunOn implements application.BoxRunner.
func (f *FakeBoxRunner) RunOn(_ context.Context, box string, argv []string) (string, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, BoxRunCall{Box: box, Argv: append([]string(nil), argv...)})
	if f.Err != nil {
		return "", 0, fmt.Errorf("%w", f.Err)
	}
	return f.Output, f.Status, nil
}
