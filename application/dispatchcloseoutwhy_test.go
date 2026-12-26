package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.2249: dispatch says why the story was handed back when it runs its close-out again.
func TestCloseOutAgainSaysWhyTheStoryWasHandedBack(t *testing.T) {
	for name, tt := range map[string]struct {
		reason application.Reason
		want   string
		never  string
	}{
		"a busy host":          {application.ReasonHostBusy, "its last close-out handed it back (host-busy). ", "merge slot"},
		"the merge slot":       {application.ReasonMergeSlot, "its last close-out handed it back at the merge slot's overall most. ", ""},
		"no hand-back to read": {"", "its last close-out handed it back. ", "merge slot"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			dispatch, tracker, _, _, _ := aFactory(t)
			id := "mw-gq6.1"
			tracker.AddStory("mw-gq6", domain.Story{ID: id, Title: "A story"})
			if err := tracker.ClaimAs(id, "fake", time.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			if err := tracker.SetStoryState(ctx, id, application.RunState, application.RunCloseOutAgain, "handed back"); err != nil {
				t.Fatal(err)
			}
			if tt.reason != "" {
				if err := tracker.CommentOnStory(ctx, id, application.HandedBackLeadForTest("vps", id, tt.reason)+" why"); err != nil {
					t.Fatal(err)
				}
			}
			dispatch.Boot.After = []string{"mw next"}
			dispatch.Load = &apptest.FakeHostLoad{Reading: aDriveWith(20 * gb)}

			report, err := dispatch.Run(ctx)
			if err != nil {
				t.Fatalf("dispatching: %v", err)
			}
			comments := tracker.Comments(id)
			if len(report.CloseOutsAgain) != 1 || len(comments) == 0 {
				t.Fatalf("expected the close-out run again and commented on, got %+v and %q", report.CloseOutsAgain, comments)
			}
			said := comments[len(comments)-1]
			if !strings.Contains(said, tt.want) || (tt.never != "" && strings.Contains(said, tt.never)) {
				t.Errorf("expected the comment to say %q and not %q, got %q", tt.want, tt.never, said)
			}
		})
	}
}
