package application

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// A batch takes steps after it has closed its stories: the Tester, the
// after-landing command, the backend stage, the live check and the grist smoke.
// It keeps which of them are done with the records of the mails it owes, so that
// a late finish (closeoutrecord.go) knows what a dead mw land left: it files the
// Tester and begins the smoke, and names, without running them, the steps that
// deploy or read the deploy (mw-gq6.2190).

// batchAfter is what a batch's record keeps of the steps after the close. A
// record without one is a single close-out's, which has taken its steps before
// its record, or one an earlier mw wrote, whose steps are not known.
type batchAfter struct {
	// Done names the rows of the landed tail taken, of those keptSteps lists.
	Done []string `json:"done,omitempty"`
	// Number is the batch's, Newest the newest story it had merged, and Commit
	// the commit the target branch held when the story landed.
	Number int    `json:"number"`
	Newest string `json:"newest"`
	Commit string `json:"commit"`
	// Apps are the apps whose grist the story changed, to be smoked.
	Apps []string `json:"apps,omitempty"`
}

func (a *batchAfter) done(step string) bool { return slices.Contains(a.Done, step) }

// take puts step on Done, once.
func (a *batchAfter) take(step string) {
	if !a.done(step) {
		a.Done = append(a.Done, step)
	}
}

// keptSteps are the steps after the close a batch's records say are done.
var keptSteps = []string{stepSpringTester, stepAfterLanding, stepStageBackend, stepCheckLive, stepGristSmoke, stepPacedLists}

// batchAfterOf is what the record of s starts with: no step done.
func (t *tail) batchAfterOf(s *tailStory) *batchAfter {
	report := t.batch.report
	return &batchAfter{
		Number: report.Number, Newest: report.Merged[len(report.Merged)-1].ID,
		Commit: s.atTarget, Apps: s.c.smokeApps,
	}
}

// keepStepDone writes on the batch's records that step has been taken: on the
// record of s for a step taken for each story, on all of them for a step taken
// once. It is kept on the story first (tailStory.after), so that a step whose
// record cannot be read or written now is on the next write of it that goes
// through (mw-gq6.2359).
func (t *tail) keepStepDone(step tailStep, s *tailStory) {
	if !slices.Contains(keptSteps, step.name) {
		return
	}
	keeper := t.keeper()
	if keeper.CloseOuts == nil || keeper.Mailbox == nil {
		return
	}
	stories := t.batch.stories
	if step.scope == perStory && s != nil {
		stories = []*tailStory{s}
	}
	for _, story := range stories {
		if story != nil && story.after != nil {
			story.after.take(step.name)
		}
	}
	owed, err := keeper.CloseOuts.Owed(t.ctx)
	if err != nil {
		t.batch.nr.Notes = append(t.batch.nr.Notes, fmt.Sprintf("that %s did %q could not be kept: %v", t.batch.report.Label(), step.name, err))
		return
	}
	for _, story := range stories {
		if story == nil || story.after == nil {
			continue
		}
		var record owedMail
		if json.Unmarshal([]byte(owed[story.c.id]), &record) != nil || record.After == nil {
			continue
		}
		for _, done := range story.after.Done {
			if record.After.done(done) {
				continue
			}
			record.After.take(done)
			// What the step left for the mail, should a late one be sent.
			switch done {
			case stepSpringTester:
				record.Report.TesterFiled = story.testerFiled
			case stepAfterLanding:
				carryAfterLanding(&record.Report, t.once)
			}
			record.Report.stepFailed(story.failed[done]...)
		}
		// A record whose mail has gone owes no note to one.
		if !record.Sent {
			record.Report.Notes = append(record.Report.Notes, story.unkept...)
		}
		if keeper.keepOwed(t.ctx, story.c.id, record, t.batch.nr) == nil {
			story.unkept = nil
		}
	}
}

// keepStoryNotes keeps on s the notes its step added to the batch's, since nr and
// report were counted, for its Landed mail, which holds them as mw next's own
// does (mw-gq6.2314). Those made once the record of the mail is kept are written
// on it too, should a late one be sent. A step taken once has no story's notes,
// those of keptSteps keep their failures alone (keepFailed), and what the mailing
// notes comes after the mail.
func (t *tail) keepStoryNotes(step tailStep, s *tailStory, nr, report int) {
	if step.scope != perStory || s == nil || step.name == stepLandedMail || slices.Contains(keptSteps, step.name) {
		return
	}
	added := slices.Concat(t.batch.nr.Notes[nr:], t.batch.report.Notes[report:])
	if len(added) == 0 {
		return
	}
	s.notes = append(s.notes, added...)
	if !s.owed {
		return
	}
	s.unkept = append(s.unkept, added...)
	keeper := t.keeper()
	owed, err := keeper.CloseOuts.Owed(t.ctx)
	if err != nil {
		t.batch.nr.Notes = append(t.batch.nr.Notes, fmt.Sprintf("what %s noted of %s could not be kept for its mail: %v", t.batch.report.Label(), s.c.id, err))
		return
	}
	var record owedMail
	if json.Unmarshal([]byte(owed[s.c.id]), &record) != nil || record.After == nil {
		return
	}
	record.Report.Notes = append(record.Report.Notes, s.unkept...)
	if keeper.keepOwed(t.ctx, s.c.id, record, t.batch.nr) == nil {
		s.unkept = nil
	}
}

// unrunSteps are the steps after the close a late finish does not run.
var unrunSteps = []struct{ row, name string }{
	{stepAfterLanding, "the after-landing command"},
	{stepStageBackend, "the backend stage"},
	{stepCheckLive, "the live check"},
}

// batchEnded opens the line naming the steps a dead batch did not take.
const batchEnded = "its batch ended before these were done, so they may not have run, and mw dispatch does not run them: "

// stepsNotRunSaid is the line for what a late finish does not run and the batch
// may not have: empty for a single close-out's record, and for a batch that took
// all of unrunSteps.
func stepsNotRunSaid(owed owedMail) string {
	if owed.Batch == "" {
		return ""
	}
	if owed.After == nil {
		return "which of its batch's steps after the close ran is not known: the after-landing command, the backend stage, " +
			"the live check, the Tester story and the grist smoke may not have run, and none of them is run, filed or made late"
	}
	return batchEndedBefore(owed.After, unrunSteps)
}

// stepsAfterTheMailNotRunSaid is stepsNotRunSaid of the steps a batch takes
// after its Landed mails (batchOrder), which no mail of the batch's own could
// say: empty when which steps ran is not known.
func stepsAfterTheMailNotRunSaid(owed owedMail) string {
	if owed.Batch == "" || owed.After == nil {
		return ""
	}
	order := slices.Concat(batchOrder...)
	after := order[slices.Index(order, stepLandedMail)+1:]
	var steps []struct{ row, name string }
	for _, step := range unrunSteps {
		if slices.Contains(after, step.row) {
			steps = append(steps, step)
		}
	}
	return batchEndedBefore(owed.After, steps)
}

// batchEndedBefore is the line naming those of steps that after does not hold as
// done, empty when it holds them all.
func batchEndedBefore(after *batchAfter, steps []struct{ row, name string }) string {
	var left []string
	for _, step := range steps {
		if !after.done(step.row) {
			left = append(left, step.name)
		}
	}
	if len(left) == 0 {
		return ""
	}
	return batchEnded + strings.Join(left, ", ")
}

// mailWhatTheMailCouldNotSay sends, for a story whose Landed mail has gone, the
// one short mail of the steps not run, and of those that failed, that it did not
// say, and keeps that it has. A mail another host sent knew of none of this
// host's batch, so each of its stories has one naming every step left
// (mw-gq6.2262) and every failure: failed is what the record holds of them, and
// lateFailed what failed in this late finish, which noted says (mw-gq6.2277). This host's
// own mail said those before it, so one mail speaks for the whole batch of the
// steps after it (mw-gq6.2264).
func (d Dispatch) mailWhatTheMailCouldNotSay(ctx context.Context, c *closeOut, owed *owedMail, sentElsewhere bool, said *NextReport, failed, lateFailed, noted []string) error {
	n := d.owedCloser()
	notRun, why := stepsAfterTheMailNotRunSaid(*owed), "a batch's Landed mails go before these are due, so none could say this: this one speaks for the whole batch"
	if sentElsewhere {
		notRun, why = stepsNotRunSaid(*owed), "its Landed mail was sent by another host, which did not know this"
	} else if owed.NotRunSaid {
		return nil
	} else {
		// This host's own mail said what had failed before it went.
		failed, lateFailed = nil, nil
	}
	if notRun == "" && len(failed)+len(lateFailed) == 0 {
		return nil
	}
	var says []string
	if notRun != "" {
		says = append(says, notRun)
	}
	if err := n.mailStepsNotRun(ctx, c, said, append(says, failed...), why, noted); err != nil {
		return err
	}
	owed.NotRunSaid = true
	n.keepOwed(ctx, c.id, *owed, said)
	if sentElsewhere {
		return nil
	}
	records, err := n.CloseOuts.Owed(ctx)
	if err != nil {
		said.Notes = append(said.Notes, fmt.Sprintf("that the steps not run of %s were mailed could not be kept for its whole batch: %v", c.id, err))
		return nil
	}
	for _, id := range slices.Sorted(maps.Keys(records)) {
		var record owedMail
		if id == c.id || json.Unmarshal([]byte(records[id]), &record) != nil || record.Batch != owed.Batch {
			continue
		}
		record.NotRunSaid = true
		n.keepOwed(ctx, id, record, said)
	}
	return nil
}

// failuresSaid is the lines saying which of the steps a report's landing took
// did not go well.
func failuresSaid(report NextReport) []string {
	var said []string
	if report.AfterLandingStopped > 0 {
		said = append(said, AfterLandingStoppedLine)
	}
	for _, line := range []string{report.AfterLandingSkipped, report.AfterLandingFailed} {
		if line != "" {
			said = append(said, line)
		}
	}
	return slices.Concat(said, report.UnitRestartFailed, report.StepFailures)
}

// springLateTester files the Tester story of a landed story whose batch ended
// before it did, at the commit the batch landed, and keeps that it has at once,
// so that a tick whose mail cannot go files no second. It returns what of the
// filing did not go well, which is among said's notes.
func (d Dispatch) springLateTester(ctx context.Context, c *closeOut, owed *owedMail, said *NextReport) (failed []string) {
	if owed.After == nil || owed.After.done(stepSpringTester) {
		return nil
	}
	n := d.owedCloser()
	var sprung NextReport
	n.springTester(ctx, c, &sprung, Landed{Commit: owed.After.Commit})
	said.Notes = append(said.Notes, sprung.Notes...)
	said.StepFailures = append(slices.Clip(said.StepFailures), sprung.StepFailures...)
	if sprung.TesterFiled == "" {
		return sprung.StepFailures
	}
	said.TesterFiled = sprung.TesterFiled
	owed.After.Done = append(owed.After.Done, stepSpringTester)
	owed.Report.TesterFiled = sprung.TesterFiled
	// Kept, should this tick's mail not go. Clipped: said shares the slices.
	owed.Report.Notes = slices.Clip(owed.Report.Notes)
	owed.Report.StepFailures = slices.Clip(owed.Report.StepFailures)
	owed.Report.stepFailed(sprung.StepFailures...)
	n.keepOwed(ctx, c.id, *owed, said)
	return sprung.StepFailures
}

// deadBatchRecords are the owed records whose batch's mw land has ended, of
// those that say which steps were done.
func (d Dispatch) deadBatchRecords(ctx context.Context, report *DispatchReport) map[string]owedMail {
	owed, err := d.CloseOuts.Owed(ctx)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the grist smokes batches still owe could not be read: %v", err))
		return nil
	}
	dead := map[string]owedMail{}
	for id, text := range owed {
		var record owedMail
		if json.Unmarshal([]byte(text), &record) != nil || record.After == nil {
			continue
		}
		if _, running := d.batchOwing(ctx, text); !running {
			dead[id] = record
		}
	}
	if len(dead) == 0 {
		return nil
	}
	// Read again: a batch that ended as its mark was read has settled them.
	still, err := d.CloseOuts.Owed(ctx)
	if err != nil {
		report.Notes = append(report.Notes, fmt.Sprintf("the grist smokes batches still owe could not be read: %v", err))
		return nil
	}
	maps.DeleteFunc(dead, func(id string, _ owedMail) bool { _, kept := still[id]; return !kept })
	return dead
}

// beginOwedSmokes begins, apart and once for each batch, the grist smoke of
// every batch whose mw land ended before it made it, and writes on that batch's
// records that it is begun. A smoke that cannot be begun is tried again on the
// next tick. A tick never makes a smoke itself: it would wait for minutes.
func (d Dispatch) beginOwedSmokes(ctx context.Context, report *DispatchReport) {
	dead := d.deadBatchRecords(ctx, report)
	batches := map[string][]string{}
	for _, id := range slices.Sorted(maps.Keys(dead)) {
		if !dead[id].After.done(stepGristSmoke) {
			batches[dead[id].Batch] = append(batches[dead[id].Batch], id)
		}
	}
	for _, batch := range slices.Sorted(maps.Keys(batches)) {
		ids := batches[batch]
		var apps []string
		for _, id := range ids {
			apps = appendNew(apps, dead[id].After.Apps...)
		}
		if len(apps) == 0 {
			continue
		}
		slices.Sort(apps)
		last := dead[ids[len(ids)-1]]
		rig, err := d.rigOfStory(ctx, ids[0])
		if err == nil && d.Apart == nil {
			err = fmt.Errorf("this dispatch begins none apart")
		}
		if err == nil {
			err = d.Apart.Begin(ctx, LandedSmoke{
				Rig: rig, Number: last.After.Number, Target: last.Report.Target, Commit: last.After.Commit,
				Story: last.After.Newest, Apps: apps,
			})
		}
		if err != nil {
			report.Notes = append(report.Notes, fmt.Sprintf("%s: the grist smoke its mw land ended before could not be begun, tried again next tick: %v", batch, err))
			continue
		}
		report.Notes = append(report.Notes, fmt.Sprintf("%s: its mw land ended before its grist smoke, begun apart now for %s", batch, strings.Join(apps, ", ")))
		n := d.owedCloser()
		var said NextReport
		for _, id := range ids {
			record := dead[id]
			record.After.Done = append(record.After.Done, stepGristSmoke)
			n.keepOwed(ctx, id, record, &said)
		}
		report.Notes = append(report.Notes, said.Notes...)
	}
}

// rigOfStory is the rig of the story's path.
func (d Dispatch) rigOfStory(ctx context.Context, id string) (string, error) {
	detail, err := d.Tracker.ShowStory(ctx, id)
	if err != nil {
		return "", err
	}
	path, err := detail.Path()
	if err != nil {
		return "", err
	}
	return path.Rig, nil
}

// smokeStillOwed says the record waits for a grist smoke not yet begun.
func (o owedMail) smokeStillOwed() bool {
	return o.After != nil && len(o.After.Apps) > 0 && !o.After.done(stepGristSmoke)
}

// pacedListsRun says the batch, or an earlier tick, ran the lists naming it.
func (o owedMail) pacedListsRun() bool { return o.After != nil && o.After.done(stepPacedLists) }
