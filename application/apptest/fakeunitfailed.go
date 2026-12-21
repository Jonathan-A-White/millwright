package apptest

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

var (
	_ application.UnitSystem   = (*FakeUnitSystem)(nil)
	_ application.UnitFailures = (*FakeUnitFailures)(nil)
)

// FakeUnitSystem is an in-memory application.UnitSystem: which units a timer
// runs, what their journals end with, and when each last ran clean.
type FakeUnitSystem struct {
	mu       sync.Mutex
	timers   map[string]bool
	journals map[string]string
	clean    map[string][]time.Time

	// runs is the invocation id of each unit's latest run, texts what each
	// invocation printed, and unreadable the units whose failed run cannot be read.
	runs       map[string]string
	texts      map[string]string
	unreadable map[string]bool
}

// NewFakeUnitSystem is a system with no unit run by a timer.
func NewFakeUnitSystem() *FakeUnitSystem {
	return &FakeUnitSystem{timers: map[string]bool{}, journals: map[string]string{}, clean: map[string][]time.Time{},
		runs: map[string]string{}, texts: map[string]string{}, unreadable: map[string]bool{}}
}

// SetTimer says whether a timer runs the unit.
func (f *FakeUnitSystem) SetTimer(unit string, run bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.timers[unit] = run
}

// SetJournal sets what the unit's journal ends with.
func (f *FakeUnitSystem) SetJournal(unit, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.journals[unit] = text
}

// SetRun makes the unit's latest run the invocation id, which printed text: the
// journal's last lines become its last UnitFailedTailLines, as a real one's do.
func (f *FakeUnitSystem) SetRun(unit, id, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs[unit] = id
	f.texts[id] = text
	lines := strings.Split(text, "\n")
	if len(lines) > UnitFailedTailLines {
		lines = lines[len(lines)-UnitFailedTailLines:]
	}
	f.journals[unit] = strings.Join(lines, "\n")
}

// SetRunUnreadable makes the unit's failed run unreadable: FailedRun fails.
func (f *FakeUnitSystem) SetRunUnreadable(unit string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.unreadable[unit] = true
}

// UnitFailedTailLines is how many lines of a run the fake's journal tail holds.
const UnitFailedTailLines = 20

// RanClean notes that the unit had a run that ended clean at the given time.
func (f *FakeUnitSystem) RanClean(unit string, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clean[unit] = append(f.clean[unit], at)
}

// RunByTimer implements application.UnitSystem.
func (f *FakeUnitSystem) RunByTimer(_ context.Context, unit string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.timers[unit], nil
}

// JournalTail implements application.UnitSystem.
func (f *FakeUnitSystem) JournalTail(_ context.Context, unit string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.journals[unit], nil
}

// FailedRun implements application.UnitSystem: the unit's latest run, set with
// SetRun; a unit with none, or one made unreadable, is an error.
func (f *FakeUnitSystem) FailedRun(_ context.Context, unit string) (application.UnitRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.runs[unit]
	if f.unreadable[unit] || !ok {
		return application.UnitRun{}, fmt.Errorf("no invocation of %s can be read", unit)
	}
	return application.UnitRun{InvocationID: id, Journal: f.texts[id]}, nil
}

// RanCleanSince implements application.UnitSystem.
func (f *FakeUnitSystem) RanCleanSince(_ context.Context, unit string, since time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, at := range f.clean[unit] {
		if at.After(since) {
			return true, nil
		}
	}
	return false, nil
}

// FakeUnitFailures is an in-memory application.UnitFailures.
type FakeUnitFailures struct {
	mu       sync.Mutex
	failures map[string]application.UnitFailure
}

// NewFakeUnitFailures keeps no failure for any unit.
func NewFakeUnitFailures() *FakeUnitFailures {
	return &FakeUnitFailures{failures: map[string]application.UnitFailure{}}
}

// Load implements application.UnitFailures.
func (f *FakeUnitFailures) Load(_ context.Context, unit string) (application.UnitFailure, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	failure, ok := f.failures[unit]
	return failure, ok, nil
}

// Save implements application.UnitFailures.
func (f *FakeUnitFailures) Save(_ context.Context, unit string, failure application.UnitFailure) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures[unit] = failure
	return nil
}

// Clear implements application.UnitFailures.
func (f *FakeUnitFailures) Clear(_ context.Context, unit string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.failures, unit)
	return nil
}
