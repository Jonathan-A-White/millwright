package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
)

// mw-gq6.1996: the bug filed for a host gap is pinned to the gap's host, because
// the fix is a tool on that host; a pin with no host_why is one dispatch moves to
// auto once the host is full, so the pin carries its why, or the bug is host=auto.
func TestAHostGapBugPinNeedsItsWhy(t *testing.T) {
	a := newALevelledBatch(t, "cloud2")
	a.level.Output = "rsync error: unexplained error (code 255) at io.c(228)\n"
	a.level.Err = errors.New("exit status 255")
	a.runUnder(levelRules)
	stories, err := a.tracker.StoriesSince(context.Background(), time.Time{})
	if err != nil {
		t.Fatalf("reading the stories: %v", err)
	}
	checked := 0
	for _, d := range stories {
		if !strings.HasPrefix(d.Story.Title, application.HostGapCarrierPrefix) {
			continue
		}
		checked++
		o := d.Story.Overrides
		pinned := o.Host != "" && o.Host != domain.HostAuto
		if pinned && strings.TrimSpace(o.HostWhy) == "" {
			t.Errorf("expected %s pinned to host=%s with a host_why, or host=auto; got host_why empty", d.Story.ID, o.Host)
		}
		if pinned && o.Host != "cloud2" {
			t.Errorf("expected the bug pinned to the gap's host cloud2, got %q", o.Host)
		}
	}
	if checked == 0 {
		t.Fatalf("expected a host gap bug among the stories, got none")
	}
}
