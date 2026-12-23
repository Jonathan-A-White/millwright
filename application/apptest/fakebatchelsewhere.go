package apptest

import (
	"context"
	"strings"
	"sync"

	"github.com/Jonathan-A-White/millwright/application"
)

// FakeBatchElsewhere is an application.BatchElsewhere with a host book a test
// writes: the rooms the other hosts say they have, and the landings begun on
// them, in order, as "host rig", then --one, --only and --without as the scope names them.
type FakeBatchElsewhere struct {
	mu sync.Mutex
	// Hosts are the rooms every other host says, whatever the rig; Err is why the
	// book cannot be read.
	Hosts []application.BatchRoom
	Err   error
	// LandErr is what a landing on a host ends with.
	LandErr error
	// OnLand, when set, runs for each landing begun on a host, before it ends: a
	// test makes it do what mw land would, which is to land the stories.
	OnLand func(host, rig string, scope application.LandScope)
	// Run, when set, is how a landing on a host goes and how it ends, in place of
	// LandErr. It is called with no lock held, so it may wait while the follower
	// asks for the rooms again.
	Run func(ctx context.Context, host, rig string, scope application.LandScope) error
	// RoomsAt, when set, is the rooms said at the call'th ask (1 the first), in
	// place of Hosts.
	RoomsAt func(call int) []application.BatchRoom
	// AskErr is why the ask to hand on cannot reach a host.
	AskErr map[string]error

	asked   []string
	landed  []string
	handOns []string
	handOn  map[string]bool
	changed chan struct{}
}

var _ application.BatchElsewhere = (*FakeBatchElsewhere)(nil)

// Rooms implements application.BatchElsewhere.
func (f *FakeBatchElsewhere) Rooms(_ context.Context, rig string) ([]application.BatchRoom, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, rig)
	f.change()
	if f.Err != nil {
		return nil, f.Err
	}
	if f.RoomsAt != nil {
		return f.RoomsAt(len(f.asked)), nil
	}
	return append([]application.BatchRoom(nil), f.Hosts...), nil
}

// Land implements application.BatchElsewhere.
func (f *FakeBatchElsewhere) Land(ctx context.Context, host, rig string, scope application.LandScope) error {
	f.mu.Lock()
	line := host + " " + rig
	if scope.One {
		line += " --one"
	}
	if len(scope.Only) > 0 {
		line += " --only " + strings.Join(scope.Only, ",")
	}
	if len(scope.Without) > 0 {
		line += " --without " + strings.Join(scope.Without, ",")
	}
	f.landed = append(f.landed, line)
	if f.OnLand != nil {
		f.OnLand(host, rig, scope)
	}
	run, err := f.Run, f.LandErr
	f.mu.Unlock()
	if run != nil {
		return run(ctx, host, rig, scope)
	}
	return err
}

// AskHandOn asks the landing of rig on host to hand its batch on.
func (f *FakeBatchElsewhere) AskHandOn(_ context.Context, host, rig string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.AskErr[host]; err != nil {
		return err
	}
	f.handOns = append(f.handOns, host+" "+rig)
	if f.handOn == nil {
		f.handOn = map[string]bool{}
	}
	f.handOn[host+" "+rig] = true
	f.change()
	return nil
}

// DropHandOn removes the ask left on host for rig's landing.
func (f *FakeBatchElsewhere) DropHandOn(_ context.Context, host, rig string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.handOn, host+" "+rig)
	return nil
}

// HandOnAsked says an ask for rig's landing is there on host, as mw land reads it.
func (f *FakeBatchElsewhere) HandOnAsked(host, rig string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.handOn[host+" "+rig]
}

// HandOnAsks is the asks made of landings on other hosts, as "host rig", in order.
func (f *FakeBatchElsewhere) HandOnAsks() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.handOns...)
}

// Asked is the rigs the host book was asked about, in order.
func (f *FakeBatchElsewhere) Asked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.asked...)
}

// Landed is the landings begun on another host, as "host rig".
func (f *FakeBatchElsewhere) Landed() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.landed...)
}

// Changed is closed at the next ask for the rooms or ask to hand on: a landing
// on a host waits on it, not on the clock.
func (f *FakeBatchElsewhere) Changed() <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.changed == nil {
		f.changed = make(chan struct{})
	}
	return f.changed
}

// change closes what Changed gave out; f.mu is held.
func (f *FakeBatchElsewhere) change() {
	if f.changed != nil {
		close(f.changed)
		f.changed = nil
	}
}
