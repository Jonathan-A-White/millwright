package apptest

import (
	"context"
	"sync"

	"github.com/Jonathan-A-White/millwright/application"
)

// FakeVaultBlockedMarker is an in-memory application.VaultBlockedMarker: one
// mark, or none.
type FakeVaultBlockedMarker struct {
	mu   sync.Mutex
	mark application.VaultBlockedMark
	held bool

	// WriteErr, ReadErr and ClearErr, when set, are returned instead of doing
	// the work.
	WriteErr, ReadErr, ClearErr error
}

// FakeVaultBlockedMarker satisfies the port.
var _ application.VaultBlockedMarker = (*FakeVaultBlockedMarker)(nil)

// Write implements application.VaultBlockedMarker.
func (f *FakeVaultBlockedMarker) Write(_ context.Context, mark application.VaultBlockedMark) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.WriteErr != nil {
		return f.WriteErr
	}
	f.mark, f.held = mark, true
	return nil
}

// Read implements application.VaultBlockedMarker.
func (f *FakeVaultBlockedMarker) Read(context.Context) (application.VaultBlockedMark, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ReadErr != nil {
		return application.VaultBlockedMark{}, false, f.ReadErr
	}
	return f.mark, f.held, nil
}

// Clear implements application.VaultBlockedMarker.
func (f *FakeVaultBlockedMarker) Clear(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ClearErr != nil {
		return f.ClearErr
	}
	f.mark, f.held = application.VaultBlockedMark{}, false
	return nil
}

// Held is whether a mark is there, and what it says.
func (f *FakeVaultBlockedMarker) Held() (application.VaultBlockedMark, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mark, f.held
}
