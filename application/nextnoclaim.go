package application

import (
	"context"
	"time"
)

// releaseUnlessUnclaimed is the write that gives a story's claim back: guarded
// on its holder and claim time as ReleaseClaimHeldBy is, but for a story in
// progress with an empty assignee, which has no claim to guard, it is
// ReleaseStory, which opens it as mw retry's give-back does. A guarded write
// reads that empty holder as the Actor and is refused (mw-gq6.1944, mw-gq6.1951).
func releaseUnlessUnclaimed(tracker WorkTracker, id, holder string, claimedAt time.Time) func(context.Context) error {
	if holder == "" {
		return func(ctx context.Context) error { return tracker.ReleaseStory(ctx, id) }
	}
	return func(ctx context.Context) error { return tracker.ReleaseClaimHeldBy(ctx, id, holder, claimedAt) }
}
