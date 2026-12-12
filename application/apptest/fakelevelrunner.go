package apptest

import (
	"context"
	"sync"
)

// FakeLevelRunner is an in-memory application.LevelRunner: it notes each argv it
// is given and answers with what a test set, or waits for the context when Block
// is set, as a rsync that never ends does.
type FakeLevelRunner struct {
	mu     sync.Mutex
	runs   [][]string
	Output string
	Err    error
	Block  bool
}

// Run implements application.LevelRunner.
func (f *FakeLevelRunner) Run(ctx context.Context, argv []string) (string, error) {
	f.mu.Lock()
	f.runs = append(f.runs, append([]string(nil), argv...))
	f.mu.Unlock()
	if f.Block {
		<-ctx.Done()
		return f.Output, ctx.Err()
	}
	return f.Output, f.Err
}

// Runs are the argv's run so far, in order.
func (f *FakeLevelRunner) Runs() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]string(nil), f.runs...)
}
