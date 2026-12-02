package application_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// mw-gq6.1817: a picture post on the general thread that Apply saved and noted
// has no bead comment and no mail to the Mayor, so the unread count keeps it, as
// mw talk wait does (mw-gq6.1815); a picture on a bead's thread is a comment the
// Mayor is mailed, so it is left out like any applied comment.
func TestUnreadCountKeepsAnAppliedPicturePostWithNoBead(t *testing.T) {
	f := newAttachmentFixture(t)
	hash := f.blob(t)
	f.addMessage(t, "direct:pic-general", "the ping", "", hash, int64(len(f.image)))
	ctx := context.Background()

	if _, err := f.inbox(&bytes.Buffer{}).Apply(ctx); err != nil {
		t.Fatalf("applying: %v", err)
	}
	note, _ := f.tracker.Note(ctx, application.PosternAppliedKey("direct:pic-general"))
	if !strings.HasPrefix(note, "applied ") {
		t.Fatalf("expected Apply to mark the picture post applied, got %q", note)
	}

	count, err := f.inbox(&bytes.Buffer{}).UnreadCount(ctx)
	if err != nil || count != 1 {
		t.Fatalf("expected the applied picture post on the general thread counted unread, got %d, %v", count, err)
	}
}

// The read agrees with the count: it does not say nothing is new beside an
// applied picture post on the general thread.
func TestInboxDoesNotSayNothingIsNewBesideAnAppliedPicturePost(t *testing.T) {
	f := newAttachmentFixture(t)
	hash := f.blob(t)
	f.addMessage(t, "direct:pic-general", "the ping", "", hash, int64(len(f.image)))
	ctx := context.Background()
	if _, err := f.inbox(&bytes.Buffer{}).Apply(ctx); err != nil {
		t.Fatalf("applying: %v", err)
	}

	out := &bytes.Buffer{}
	if _, err := f.inbox(out).Run(ctx); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "nothing new") {
		t.Errorf("expected no 'nothing new' beside an unread picture post, got:\n%s", out.String())
	}
}
