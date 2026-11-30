package application

import (
	"context"
	"fmt"
)

// CauseProcess is the class of cause that is how the work was run, not what it
// held: a Builder that left its formula open, committed nothing, or ran out of
// turns.
const CauseProcess = "process"

// InferredCausePrefix begins the why of a cause the close-out named from the
// refusal's kind (mw-gq6.1785), so that a report can tell it from one a person
// diagnosed (mw cause).
const InferredCausePrefix = "inferred from the refusal kind: "

// RefusalCause says what the close-out does about the cause of a refusal of one
// kind: the class it names, and whether it infers it from the kind.
type RefusalCause struct {
	// Class is the class the kind is named, or "" when it is left for a hand
	// mw cause.
	Class string
	// Inferred is whether the close-out names the attempt Class from the kind
	// (inferRefusalCause). A kind with a Class and not Inferred names itself
	// by its own handler (the tooling stops, nameToolingCause).
	Inferred bool
}

// refusalCauses is the one table of refusal kinds and what the close-out does
// about each one's cause. A kind that is its own cause (open steps, no commits,
// a turn cap) is named from the kind, and a hand mw cause on the same attempt
// replaces it. A kind left for a hand cause is one where the kind does not tell
// what failed: a test that fails may be the story's code, the test or the
// tooling. A new Reason constant is placed here;
// TestRefusalCauseInferred fails until it is.
var refusalCauses = map[Reason]RefusalCause{
	ReasonOpenSteps: {CauseProcess, true},
	ReasonNoCommits: {CauseProcess, true},
	ReasonTurnCap:   {CauseProcess, true},

	// Named tooling by their own handlers (nameToolingCause), not inferred here.
	ReasonGateWait:       {CauseTooling, false},
	ReasonHarnessMissing: {CauseTooling, false},
	ReasonHarnessCrash:   {CauseTooling, false},
	ReasonWorkflowScope:  {CauseTooling, false},

	// Left for a hand mw cause: the kind does not tell what failed.
	ReasonNoResult:             {},
	ReasonSessionFailed:        {},
	ReasonTestsFail:            {},
	ReasonMergedTestsFail:      {},
	ReasonMergeConflict:        {},
	ReasonUnmetCriterion:       {},
	ReasonTrackedBinary:        {},
	ReasonSignedCommit:         {},
	ReasonUncommittedWork:      {},
	ReasonLockfileSSH:          {},
	ReasonTOCStale:             {},
	ReasonGristExampleUnproved: {},
	ReasonNoClosingComment:     {},
	ReasonStubClosingComment:   {},
	ReasonAcceptanceChanged:    {},
	ReasonTesterCommitted:      {},
	ReasonNoFindings:           {},
	ReasonTestsNotRun:          {},
	ReasonNoTestsToRun:         {},
	ReasonUnfinishedMark:       {},
	ReasonGitFailed:            {},
	ReasonTrackerFailed:        {},
	ReasonMergeSlot:            {},
	ReasonStepCloseLock:        {},
	ReasonHostBusy:             {},
	ReasonGivesWay:             {},
	ReasonPushLost:             {},
	ReasonLandingFailed:        {},
	ReasonMainRed:              {},
	ReasonHostGap:              {},
	ReasonAttemptMoved:         {},
	ReasonAttemptsExhausted:    {},
	ReasonDrained:              {},
	ReasonPourRefused:          {},
	ReasonUsageLimit:           {},
	ReasonRateLimit:            {},
	ReasonOverloaded:           {},
	ReasonServerError:          {},
	ReasonLoginExpired:         {},
	ReasonUnreachable:          {},
	ReasonAPIBlocked:           {},
}

// RefusalCauses is a copy of refusalCauses, for a test that walks the kinds.
func RefusalCauses() map[Reason]RefusalCause {
	copied := make(map[Reason]RefusalCause, len(refusalCauses))
	for reason, cause := range refusalCauses {
		copied[reason] = cause
	}
	return copied
}

// inferRefusalCause names the story's cause after the kind of its refusal
// (mw cause), when the kind is its own cause (refusalCauses) and nothing has
// named the attempt yet, and returns the sentence that says so, or "". The stop
// that follows stands either way; a write that fails is said in the sentence.
func (n Next) inferRefusalCause(ctx context.Context, c *closeOut, report *NextReport, reason Reason) string {
	kind := refusalCauses[reason]
	class := kind.Class
	if !kind.Inferred || c.detail.AttemptCauses[c.attempt()] != "" {
		return ""
	}
	// Not AttemptCausesField: an attempt named process there is not counted
	// toward max_attempts (OwnAttempts), and a story that keeps leaving its
	// steps open or running out of turns must still use its attempts up. A
	// hand mw cause names the attempt, and then it is not the story's own.
	fields := map[string]string{
		CauseField:    class,
		CauseWhyField: InferredCausePrefix + string(reason),
	}
	if err := writeRetrying(ctx, n, report, "the cause of "+c.id, func() error { return n.Tracker.SetStoryMetadata(ctx, c.id, fields) }); err != nil {
		return fmt.Sprintf("The cause of attempt %d could not be named %s from the refusal kind (mw cause): %v.", c.attempt(), class, err)
	}
	return fmt.Sprintf("The cause of attempt %d is named %s from the refusal kind (%s), and the attempt still counts toward its story's attempts: a hand mw cause replaces it.", c.attempt(), class, reason)
}

// joinSaid is two sentences for the said text of a stop, either of them empty.
func joinSaid(said, more string) string {
	if said == "" || more == "" {
		return said + more
	}
	return said + "\n\n" + more
}
