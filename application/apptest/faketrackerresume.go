package apptest

import "context"

// ResumeClaim implements application.WorkTracker: in progress under the fake's
// own name, with no lease until a heartbeat, as bd leaves it.
func (f *FakeTracker) ResumeClaim(_ context.Context, id string) error {
	f.note("ResumeClaim")
	f.mu.Lock()
	failing := f.failing["ResumeClaim"]
	f.mu.Unlock()
	if failing != nil {
		return failing
	}
	return f.write(id, func(s *fakeStory) error {
		s.detail.Assignee = f.me()
		s.detail.Status = StatusInProgress
		return nil
	})
}
