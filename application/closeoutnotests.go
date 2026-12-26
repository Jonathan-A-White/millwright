package application

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ReasonNoTestsToRun is a story whose acceptance names a `go test ... -run
// <pattern>` that matches no test on its branch (mw-gq6.1780): the command
// would pass with '[no tests to run]', proving nothing. Like a stale table of
// contents, the Builder mends it in its worktree, by the criterion or by the
// test's name, so the branch is continued.
const ReasonNoTestsToRun Reason = "no-tests-to-run"

// ListingSlotWait is the most mw check waits for test-runner slots outside its
// gate, all the waits together: before the rig's changelog check
// (mw-gq6.2270) and before it lists the tests of its acceptance's go test
// criteria (mw-gq6.2245). A check whose gate result is kept has nothing else to
// run, and a wait without a bound ran past the Builder's call, which was killed
// with no answer. A close-out waits as long as it takes.
const ListingSlotWait = time.Minute

// listingWait is mw check's bound on those waits: the check whose clock and call
// they are read by, and how much of ListingSlotWait the waits before have spent.
type listingWait struct {
	check Check
	spent time.Duration
}

// left is how long the next run may wait: what is left of ListingSlotWait, or
// of the Builder's call when that is less.
func (l *listingWait) left() time.Duration {
	left := ListingSlotWait - l.spent
	if k := l.check; k.keptToCall() {
		left = min(left, k.CallBudget-k.callNow().Sub(k.began))
	}
	return max(left, 0)
}

// slot takes a test-runner slot for a run, at once when one is free and else
// after a wait of at most what is left. taken is false when the slots stayed
// taken. A runner that says nothing of its slots takes its own, as before.
func (l *listingWait) slot(ctx context.Context, runner SuiteRunner, rig string, said func(line string)) (held context.Context, release func(), taken bool, err error) {
	slots, ok := runner.(RunSlotHolder)
	if !ok {
		return ctx, func() {}, true, nil
	}
	held, release, taken, err = slots.TryRunSlot(ctx, rig)
	if err != nil || taken {
		return held, release, taken, err
	}
	left := l.left()
	if left <= 0 {
		return nil, nil, false, nil
	}
	began := l.check.callNow()
	wait, cancel := l.check.boundByClock(ctx, left)
	defer cancel()
	held, release, err = slots.HoldRunSlot(ctx, wait, rig, said)
	l.spent += l.check.spentSince(ctx, began)
	switch {
	case err == nil:
		return held, release, true, nil
	case ctx.Err() == nil && errors.Is(wait.Err(), context.DeadlineExceeded):
		return nil, nil, false, nil
	}
	return nil, nil, false, err
}

// boundedSlot takes the test-runner slot a run of rig's is made with when the
// wait for it is bounded, which is at mw check (listingWait); before is what the
// notice of a wait says it is before. At a close-out nothing is taken here and
// the run waits for its own, as long as it takes. held is the context the run is
// made with, and taken is false when the slots stayed taken.
func (n Next) boundedSlot(ctx context.Context, rig, before string) (held context.Context, release func(), taken bool, err error) {
	if n.listing == nil {
		return ctx, func() {}, true, nil
	}
	return n.listing.slot(ctx, n.GateParts, rig, func(line string) {
		if n.Out != nil {
			fmt.Fprintf(n.Out, "  wait    before %s, for at most %s: %s\n", before, ListingSlotWait, line)
		}
	})
}

// listTests runs the listing of one criterion's tests. At mw check the wait for a
// test-runner slot before it is bounded (boundedSlot), and a listing that got
// none is an error that says so.
func (n Next) listTests(ctx context.Context, c *closeOut, listing string) (Checked, error) {
	held, release, taken, err := n.boundedSlot(WithTestRunFor(ctx, c.id), c.path.Rig, "the acceptance's tests are listed")
	if err != nil {
		return Checked{}, err
	}
	if !taken {
		return Checked{}, errors.New("they were not listed because the host's test-runner slots were taken, and the close-out lists them")
	}
	defer release()
	return n.GateParts.RunLine(held, c.path.Rig, c.worktree, listing)
}

// goTestName is a line of `go test -list` that names a test `-run` would run: a
// test, an example or a fuzz target. A benchmark is not run by -run, and the
// package's own 'ok' or '?' line is not a name.
var goTestName = regexp.MustCompile(`^(?:Test|Example|Fuzz)\S*$`)

// noTestsCriterion is one criterion of a story's acceptance that runs go test
// with -run: the command as it is written, the packages and flags it names
// turned into the listing of the tests the pattern picks, and the pattern.
type noTestsCriterion struct {
	command, list, pattern string
}

// goTestRunCriteria is each criterion of an acceptance whose command is a go
// test with -run and a pattern, read as foundCheckCommand reads a finding's
// (mw-gq6.1780): the same cheap command shape, with no second parser. A command
// the whole criterion puts in double quotes is read as one in backticks. The
// same command written twice is named once.
func goTestRunCriteria(acceptance string) []noTestsCriterion {
	var found []noTestsCriterion
	for _, line := range strings.Split(acceptance, "\n") {
		line = foundNumberedPattern.ReplaceAllString(strings.TrimSpace(line), "")
		if rest, quoted := strings.CutPrefix(line, `"`); quoted {
			if command, after, closed := strings.Cut(rest, `"`); closed {
				line = "`" + command + "`" + after
			}
		}
		words := strings.Fields(foundCheckCommand(line))
		if len(words) < 3 || words[0] != "go" || words[1] != "test" {
			continue
		}
		run := slices.Index(words, "-run")
		if run < 0 || run+1 >= len(words) {
			continue
		}
		listing := slices.Clone(words)
		listing[run] = "-list"
		// -run splits its pattern at a slash, the first part for the test and the
		// rest for its subtests; -list does not, and lists none for a pattern with
		// one, so a test is listed by the part before it.
		listing[run+1], _, _ = strings.Cut(words[run+1], "/")
		criterion := noTestsCriterion{command: strings.Join(words, " "), list: strings.Join(listing, " "), pattern: words[run+1]}
		if !slices.Contains(found, criterion) {
			found = append(found, criterion)
		}
	}
	return found
}

// noTestsToRunRefusal is the refusal of a story whose acceptance has a `go test
// <packages> -run <pattern>` criterion that picks no test on the story's branch
// (mw-gq6.1780): the command passes with '[no tests to run]' and proves nothing,
// as it did for mw-gq6.1779, whose pattern was not part of its test's name. The
// tests the pattern picks are listed in the worktree with `go test -list`, which
// compiles and runs nothing; a criterion with none is named with its pattern.
// A criterion that is not a go test with -run, a rig with no way to run a
// command line here, and a listing that could not be made are not refused: the
// check is a net, and the batch's gate runs the suite anyway. So is a listing mw
// check gave up on because the host's test-runner slots were taken: the close-out
// lists those tests (mw-gq6.2245).
func (n Next) noTestsToRunRefusal(ctx context.Context, c *closeOut, report *NextReport) (Refusal, bool) {
	if n.GateParts == nil || c.worktree == "" {
		return Refusal{}, false
	}
	var empty []noTestsCriterion
	for _, criterion := range goTestRunCriteria(c.detail.Acceptance) {
		listed, err := n.listTests(ctx, c, criterion.list)
		if err != nil || listed.NotRun || !listed.Passed {
			why := "the listing did not pass"
			if err != nil {
				why = err.Error()
			}
			report.Notes = appendNew(report.Notes, fmt.Sprintf("the tests `%s` picks could not be listed to see that it runs one: %s", criterion.command, why))
			continue
		}
		picked := false
		for _, line := range strings.Split(listed.Output, "\n") {
			if goTestName.MatchString(strings.TrimSpace(line)) {
				picked = true
				break
			}
		}
		if !picked {
			empty = append(empty, criterion)
		}
	}
	if len(empty) == 0 {
		return Refusal{}, false
	}
	var named, said []string
	for _, criterion := range empty {
		named = append(named, fmt.Sprintf("`%s` (pattern %s)", criterion.command, criterion.pattern))
		said = append(said, fmt.Sprintf("- `%s`: `%s` lists no test", criterion.command, criterion.list))
	}
	why := fmt.Sprintf("the acceptance of %s has a go test criterion whose -run pattern matches no test on %s, so it would pass with '[no tests to run]': %s",
		c.id, c.branch, strings.Join(named, "; "))
	detail := "A `go test -run <pattern>` that matches no test passes and proves nothing:\n\n" + strings.Join(said, "\n") +
		"\n\nThe pattern is a substring of a test's name, so a test named TestDispatchIdleHostMail... is not picked by TestIdleHost. " +
		"Nothing was merged: the branch is still the session's to amend. Mend the criterion's pattern or the test's name so that the command runs a test, then run `mw next " + c.id + "` again."
	return Refusal{ReasonNoTestsToRun, why, detail}, true
}
