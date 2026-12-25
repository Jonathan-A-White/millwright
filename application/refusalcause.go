package application

import (
	"context"
	"fmt"
)

// CauseProcess is the class of cause that is how the work was run, not what it
// held: a Builder that left its formula open, committed nothing, or ran out of
// turns.
const CauseProcess = "process"

// CauseTest is the class of a failure that passed again at the same commit: the
// test's, not the code's.
const CauseTest = "test"

// InferredCausePrefix begins the why of a cause the close-out named from the
// refusal's kind (mw-gq6.1785), so that a report can tell it from one a person
// diagnosed (mw cause).
const InferredCausePrefix = "inferred from the refusal kind: "

// RefusalCause says what the close-out does about the cause of a refusal of one
// kind: the class it names, and whether it infers it from the kind.
type RefusalCause struct {
	// Class is the class the kind is named, or "" for a kind named by its rerun
	// (ByRerun).
	Class string
	// Inferred is whether the close-out names the attempt Class from the kind
	// (inferRefusalCause). A kind with a Class and not Inferred names itself
	// by its own handler (the tooling stops, nameToolingCause).
	Inferred bool
	// ByRerun says the class is test when the tests, run again at the same
	// commit, passed, and code when they did not (RefusalClass).
	ByRerun bool
}

// refusalCauses is the one table of refusal kinds and what the close-out does
// about each one's cause (mw-gq6.1969): every kind has a class, so that no
// refusal line is written with its cause unset. A hand mw cause on the same
// attempt replaces the one named here, and a person's reading of a kind that
// does not tell what failed (a session that died) is still the better one. A new
// Reason constant is placed here; TestRefusalCauseInferredTableHoldsEveryKind
// fails until it is.
var refusalCauses = map[Reason]RefusalCause{
	// Process: how the work was run.
	ReasonOpenSteps:            {CauseProcess, true, false},
	ReasonEpicLanding:          {CauseProcess, true, false},
	ReasonNoCommits:            {CauseProcess, true, false},
	ReasonTurnCap:              {CauseProcess, true, false},
	ReasonNoClosingComment:     {CauseProcess, true, false},
	ReasonStubClosingComment:   {CauseProcess, true, false},
	ReasonUnmetCriterion:       {CauseProcess, true, false},
	ReasonAcceptanceChanged:    {CauseProcess, true, false},
	ReasonUnfinishedMark:       {CauseProcess, true, false},
	ReasonUncommittedWork:      {CauseProcess, true, false},
	ReasonSignedCommit:         {CauseProcess, true, false},
	ReasonTrackedBinary:        {CauseProcess, true, false},
	ReasonGristExampleUnproved: {CauseProcess, true, false},
	ReasonTesterCommitted:      {CauseProcess, true, false},
	ReasonNoFindings:           {CauseProcess, true, false},
	ReasonAttemptsExhausted:    {CauseProcess, true, false},
	ReasonAttemptMoved:         {CauseProcess, true, false},
	ReasonHeldOverClaim:        {CauseProcess, true, false},

	// Code or test, by the rerun of the tests at the same commit.
	ReasonTestsFail:       {"", true, true},
	ReasonMergedTestsFail: {"", true, true},

	// Code: what the branch held.
	ReasonMergeConflict: {OwnCause, true, false},
	ReasonLockfileSSH:   {OwnCause, true, false},
	ReasonTOCStale:      {OwnCause, true, false},

	// Named tooling by their own handlers (nameToolingCause), not inferred here.
	ReasonGateWait:       {CauseTooling, false, false},
	ReasonHarnessMissing: {CauseTooling, false, false},
	ReasonHarnessCrash:   {CauseTooling, false, false},
	ReasonWorkflowScope:  {CauseTooling, false, false},

	// Tooling: the host, the harness, the network or the tracker, not the story.
	ReasonNoResult:      {CauseTooling, true, false},
	ReasonSessionFailed: {CauseTooling, true, false},
	ReasonTestsNotRun:   {CauseTooling, true, false},
	ReasonNoTestsToRun:  {CauseTooling, true, false},
	ReasonGitFailed:     {CauseTooling, true, false},
	ReasonTrackerFailed: {CauseTooling, true, false},
	ReasonMergeSlot:     {CauseTooling, true, false},
	ReasonStepCloseLock: {CauseTooling, true, false},
	ReasonHostBusy:      {CauseTooling, true, false},
	ReasonGivesWay:      {CauseTooling, true, false},
	ReasonPushLost:      {CauseTooling, true, false},
	ReasonLandingFailed: {CauseTooling, true, false},
	ReasonMainRed:       {CauseTooling, true, false},
	ReasonHostGap:       {CauseTooling, true, false},
	ReasonDrained:       {CauseTooling, true, false},
	ReasonPourRefused:   {CauseTooling, true, false},
	ReasonUsageLimit:    {CauseTooling, true, false},
	ReasonRateLimit:     {CauseTooling, true, false},
	ReasonOverloaded:    {CauseTooling, true, false},
	ReasonServerError:   {CauseTooling, true, false},
	ReasonLoginExpired:  {CauseTooling, true, false},
	ReasonUnreachable:   {CauseTooling, true, false},
	ReasonAPIBlocked:    {CauseTooling, true, false},
}

// RefusalCauses is a copy of refusalCauses, for a test that walks the kinds.
func RefusalCauses() map[Reason]RefusalCause {
	copied := make(map[Reason]RefusalCause, len(refusalCauses))
	for reason, cause := range refusalCauses {
		copied[reason] = cause
	}
	return copied
}

// RefusalClass is the class a refusal of this kind is named, and "" for a kind
// the table does not place. A kind named by its rerun is test when the tests,
// run again at the same commit, passed (rerunPassed), and code when they did not.
func RefusalClass(reason Reason, rerunPassed bool) string {
	kind := refusalCauses[reason]
	if kind.ByRerun {
		if rerunPassed {
			return CauseTest
		}
		return OwnCause
	}
	return kind.Class
}

// refusalClass is RefusalClass for this close-out's last gate.
func (c *closeOut) refusalClass(reason Reason) string {
	return RefusalClass(reason, c.gate.reran && c.gate.rerunPassed)
}

// inferRefusalCause names the story's cause after the kind of its refusal
// (mw cause), when the table says the close-out infers it (refusalCauses) and
// nothing has named the attempt yet, and returns the sentence that says so, or
// "". The stop that follows stands either way; a write that fails is said in the
// sentence.
func (n Next) inferRefusalCause(ctx context.Context, c *closeOut, report *NextReport, reason Reason) string {
	if !refusalCauses[reason].Inferred || c.detail.AttemptCauses[c.attempt()] != "" {
		return ""
	}
	class := c.refusalClass(reason)
	if err := n.nameCauseFromKind(ctx, c, report, reason, class); err != nil {
		return fmt.Sprintf("The cause of attempt %d could not be named %s from the refusal kind (mw cause): %v.", c.attempt(), class, err)
	}
	// A harness stop is not counted (mw dispatch takes it off the count,
	// mw-gq6.2160), and no hand is asked to name it again (mw-gq6.2173).
	rest := ", and the attempt still counts toward its story's attempts: a hand mw cause replaces it"
	if isHarnessStop(reason) {
		rest = ""
	}
	return fmt.Sprintf("The cause of attempt %d is named %s from the refusal kind (%s)%s.", c.attempt(), class, reason, rest)
}

// RefusalCauseFields is what the close-out writes on a story whose attempt-th
// session was refused for reason and named class: the cause and its words, which
// the next attempt clears (attemptFields), and the class beside the attempt's
// number in RefusalCausesField, which it does not (mw-gq6.2059).
func RefusalCauseFields(detail StoryDetail, attempt int, reason Reason, class string) map[string]string {
	named := map[int]string{}
	for was, kept := range detail.RefusalCauses {
		named[was] = kept
	}
	named[attempt] = class
	return map[string]string{
		CauseField:         class,
		CauseWhyField:      InferredCausePrefix + string(reason),
		RefusalCausesField: attemptCausesText(named),
	}
}

// ReportRefusalClass is the class the report counts a refusal of kind reason
// under when its story was not given one by hand: the one the close-out recorded
// in RefusalCausesField, newest attempt first, for a kind that is named by its
// rerun or that the table does not place; otherwise the class the table gives
// the kind (RefusalClass, as inferred). It is "" for a kind with no class and no
// record. A story whose own cause (CauseField) names a class is counted under it
// by the report before this is asked.
func ReportRefusalClass(detail StoryDetail, reason string) string {
	kind := refusalCauses[Reason(reason)]
	if kind.ByRerun || kind.Class == "" {
		latest := 0
		for attempt, class := range detail.RefusalCauses {
			if _, ok := validCauseClass(class); ok && attempt > latest {
				latest = attempt
			}
		}
		if latest > 0 {
			return detail.RefusalCauses[latest]
		}
	}
	return RefusalClass(Reason(reason), false)
}

// nameCauseFromKind writes class as the story's cause, with the words that say
// the close-out named it from the kind.
func (n Next) nameCauseFromKind(ctx context.Context, c *closeOut, report *NextReport, reason Reason, class string) error {
	// Not AttemptCausesField: an attempt named process there is not counted
	// toward max_attempts (OwnAttempts), and a story that keeps leaving its
	// steps open or running out of turns must still use its attempts up. A
	// hand mw cause names the attempt, and then it is not the story's own.
	fields := RefusalCauseFields(c.detail, c.attempt(), reason, class)
	if err := writeRetrying(ctx, n, report, "the cause of "+c.id, func() error { return n.Tracker.SetStoryMetadata(ctx, c.id, fields) }); err != nil {
		return err
	}
	return nil
}

// joinSaid is two sentences for the said text of a stop, either of them empty.
func joinSaid(said, more string) string {
	if said == "" || more == "" {
		return said + more
	}
	return said + "\n\n" + more
}
