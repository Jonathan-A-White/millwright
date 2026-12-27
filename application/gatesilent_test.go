package application_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// mw-gq6.2329: a rig's command line that wrote nothing for its ceiling is ended
// by the adapter, which says a run that was made and did not pass, never an
// error: an endless loop in the story's own code looks the same.

// theSilenceLine is how the adapter ends the output of such a run.
const theSilenceLine = "mw: `make test` had written nothing for 30m0s, past the ceiling of 30m0s, so its process group was ended (the last it printed: === RUN TestX)\n"

// aChecksWhoseGateGoesSilent is a rig whose tests are ended for their silence.
type aChecksWhoseGateGoesSilent struct{ runs int }

func (a *aChecksWhoseGateGoesSilent) Run(context.Context, string, string) (application.Checked, error) {
	a.runs++
	return application.Checked{Command: "make test", Output: "=== RUN TestX\n" + theSilenceLine}, nil
}

func TestAGateEndedForSilenceIsARedGateAndGivesTheGateLockBack(t *testing.T) {
	lock := &aGateLock{}
	checks := &aChecksWhoseGateGoesSilent{}
	run, _ := aCloseOutUnderGateLock(t, lock, checks)

	if run.report.Landed || !run.report.Refused || run.report.HandedBack || run.report.Reason != application.ReasonTestsFail {
		t.Fatalf("expected a tests-fail refusal and no hand-back, got err %v and %+v", run.err, run.report)
	}
	// The run's output, with the line that says why it was ended, is what the
	// close-out keeps of the gate.
	var kept bool
	for _, text := range run.vault.written {
		kept = kept || strings.Contains(text, theSilenceLine)
	}
	if !kept {
		t.Errorf("expected the gate's log to keep the silence line, got %v", run.vault.written)
	}
	if checks.runs != 1 {
		t.Errorf("expected the one run of the gate, got %d", checks.runs)
	}
	if lock.taken != 1 || lock.freed != 1 {
		t.Errorf("expected the gate lock taken and given back, got %+v", lock)
	}
}
