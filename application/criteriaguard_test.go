package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// mw-gq6.2151: the guard of the session's end reads the rule the close-out reads
// for a gate left to the close-out, so it does not send the Builder back for it.

// guarded runs the guard at the end of the session of a story whose formula is
// finished, with records in its run.
func (s aGateStory) guarded(t *testing.T, records map[string]string) (blocked bool, said string) {
	t.Helper()
	files := newFakeVault()
	for name, text := range records {
		files.written["mw-gq6.9/"+name] = text
	}
	var out strings.Builder
	blocked, err := application.OpenStepsGuard{
		Tracker: s.tracker, Notes: s.tracker, Records: files, Out: &out,
		Comments: s.tracker, Landing: s.lands, Criteria: true,
		Rigs: map[string]string{"millwright": "/rigs/millwright"},
	}.Run(context.Background(), "mw-gq6.9", strings.NewReader(guardStdin("sess-1", false)))
	mustDo(t, err)
	return blocked, out.String()
}

func TestTheGuardLetsASessionEndOnAGateLeftToTheCloseOut(t *testing.T) {
	s := aStoryWithEveryStepClosed(t, theRefusedSentence, true)

	if blocked, said := s.guarded(t, aLeftGate()); blocked {
		t.Errorf("expected the session let end, got blocked:\n%s", said)
	}
}

func TestTheGuardStillSendsBackWhatTheCloseOutRefuses(t *testing.T) {
	t.Run("no record", func(t *testing.T) {
		s := aStoryWithEveryStepClosed(t, theRefusedSentence, true)
		if blocked, _ := s.guarded(t, nil); !blocked {
			t.Error("expected the session held back with no record of a gate left")
		}
	})
	for name, line := range theStillRefused {
		t.Run(name, func(t *testing.T) {
			s := aStoryWithEveryStepClosed(t, line, true)
			if blocked, _ := s.guarded(t, aLeftGate()); !blocked {
				t.Errorf("expected the session held back for %q", line)
			}
		})
	}
}
