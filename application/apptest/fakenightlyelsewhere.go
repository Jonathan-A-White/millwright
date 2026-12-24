package apptest

import (
	"context"
	"sync"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// FakeNightlyElsewhere is an application.NightlyElsewhere with a host book a test
// writes: the rooms the other hosts say they have, and the nightly runs begun on
// them, in order, as "host kind rig".
type FakeNightlyElsewhere struct {
	mu sync.Mutex
	// Hosts are the rooms every other host says, whatever the rig; Err is why the
	// book cannot be read.
	Hosts []application.BatchRoom
	Err   error
	// RunErr is what a run on a host ends with.
	RunErr error
	// OnRun, when set, runs for each run begun on a host, before it ends.
	OnRun func(host, kind, rig string)
	// Goes, when set, is how a run on a host goes and how it ends, in place of
	// RunErr. It is called with no lock held, so it may wait while the follower
	// asks for the rooms again.
	Goes func(ctx context.Context, host, kind, rig string) error
	// RoomsAt, when set, is the rooms said at the call'th ask (1 the first), in
	// place of Hosts.
	RoomsAt func(call int) []application.BatchRoom
	// AskErr is why the ask to hand on cannot reach a host.
	AskErr map[string]error

	ran     []string
	since   []time.Time
	looks   int
	handOns []string
	asked   map[string]chan struct{} // "host kind rig" -> closed while asked
}

var _ application.NightlyElsewhere = (*FakeNightlyElsewhere)(nil)

// Rooms implements application.NightlyElsewhere.
func (f *FakeNightlyElsewhere) Rooms(context.Context, string) ([]application.BatchRoom, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, f.Err
	}
	f.looks++
	if f.RoomsAt != nil {
		return f.RoomsAt(f.looks), nil
	}
	return append([]application.BatchRoom(nil), f.Hosts...), nil
}

// Run implements application.NightlyElsewhere.
func (f *FakeNightlyElsewhere) Run(ctx context.Context, host, kind, rig string) error {
	f.mu.Lock()
	f.ran = append(f.ran, host+" "+kind+" "+rig)
	at, _ := application.RunNotBefore(ctx)
	f.since = append(f.since, at)
	on, goes, err := f.OnRun, f.Goes, f.RunErr
	f.mu.Unlock()
	if on != nil {
		on(host, kind, rig)
	}
	if goes != nil {
		return goes(ctx, host, kind, rig)
	}
	return err
}

// AskHandOn asks the run of kind of rig on host to hand itself on.
func (f *FakeNightlyElsewhere) AskHandOn(_ context.Context, host, kind, rig string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.AskErr[host]; err != nil {
		return err
	}
	line := host + " " + kind + " " + rig
	f.handOns = append(f.handOns, line)
	ch := f.ask(line)
	select {
	case <-ch:
	default:
		close(ch)
	}
	return nil
}

// DropHandOn removes the ask left on host for the run of kind of rig.
func (f *FakeNightlyElsewhere) DropHandOn(_ context.Context, host, kind, rig string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.asked, host+" "+kind+" "+rig)
	return nil
}

// ask is the channel of the ask named by line, made when there is none.
func (f *FakeNightlyElsewhere) ask(line string) chan struct{} {
	if f.asked == nil {
		f.asked = map[string]chan struct{}{}
	}
	if f.asked[line] == nil {
		f.asked[line] = make(chan struct{})
	}
	return f.asked[line]
}

// HandOnAsk is closed once the run of kind of rig on host has been asked to hand
// itself on, as the run there reads it.
func (f *FakeNightlyElsewhere) HandOnAsk(host, kind, rig string) <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ask(host + " " + kind + " " + rig)
}

// HandOnAsked says an ask is there on host, not yet removed.
func (f *FakeNightlyElsewhere) HandOnAsked(host, kind, rig string) bool {
	select {
	case <-f.HandOnAsk(host, kind, rig):
		return true
	default:
		return false
	}
}

// HandOnAsks is the asks made of runs on other hosts, as "host kind rig", in order.
func (f *FakeNightlyElsewhere) HandOnAsks() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.handOns...)
}

// Ran is the runs begun on other hosts, as "host kind rig".
func (f *FakeNightlyElsewhere) Ran() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.ran...)
}

// NotBefore is, for each run begun on another host (in the order of Ran), the
// earliest begin the run was told to take a leftover result for its own
// (application.RunNotBefore); the zero time when it was told none.
func (f *FakeNightlyElsewhere) NotBefore() []time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]time.Time(nil), f.since...)
}
