package apptest

import (
	"context"
	"sync"

	"github.com/Jonathan-A-White/millwright/application"
)

// FakeBatchHandOn is an application.BatchHandOn kept in memory: the rigs whose
// home landing has been asked to hand its batch on, and every ask and drop, in
// order, for a test to read.
type FakeBatchHandOn struct {
	mu     sync.Mutex
	asked  map[string]bool
	asks   []string
	drops  []string
	AskErr error
}

var _ application.BatchHandOn = (*FakeBatchHandOn)(nil)

// Ask implements application.BatchHandOn.
func (f *FakeBatchHandOn) Ask(_ context.Context, rig string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.AskErr != nil {
		return f.AskErr
	}
	if f.asked == nil {
		f.asked = map[string]bool{}
	}
	f.asked[rig] = true
	f.asks = append(f.asks, rig)
	return nil
}

// Asked implements application.BatchHandOn.
func (f *FakeBatchHandOn) Asked(_ context.Context, rig string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asked[rig]
}

// Drop implements application.BatchHandOn.
func (f *FakeBatchHandOn) Drop(_ context.Context, rig string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.asked, rig)
	f.drops = append(f.drops, rig)
	return nil
}

// Asks is the rigs asked to hand on, in order.
func (f *FakeBatchHandOn) Asks() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.asks...)
}
