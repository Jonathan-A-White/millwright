package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
)

// AfterLandingRun is `mw after-landing <rig>`: the rig's after-landing command,
// run now, by hand, as a landing runs it. It is for a landing whose deploy did
// not happen — the network was down for a minute, or the host was busy — so that
// a person does not have to copy the command line out of config.toml and run it
// by hand without any of the care a landing takes.
//
// It runs in the rig's checkout, as it is, and does not move it: nothing is
// fetched or merged. It takes the rig's after-landing lock first, the one a
// landing's own deploy holds, so it waits for a deploy that is running and never
// runs beside one. The command has the limit the host names for the rig, and is
// run once more after a pause when it fails on a passing network fault, as a
// landing's is.
type AfterLandingRun struct {
	AfterLanding AfterLanding

	// Slot is the rig's after-landing lock. A nil Slot takes none.
	Slot MergeSlot

	// Units restarts this host's long-running mw units on the new build when the
	// command succeeded for the factory rig, as a landing does. Nil restarts none.
	Units UnitRestarter

	// Rigs is where each rig is checked out on this host, and Host which host it is.
	Rigs map[string]string
	Host string

	// RetryWait is how long the command is left before it is run again after a
	// passing network fault; zero is AfterLandingRetryWait. Wait is how it waits,
	// the real clock unless a test replaces it.
	RetryWait time.Duration
	Wait      func(ctx context.Context, d time.Duration) error

	// Built and Checkout are where a passing run is remembered: the commit the
	// rig's checkout is at becomes its deployed mark (mw-gq6.564). Either nil
	// remembers nothing.
	Built    BuiltMarks
	Checkout FactoryCheckout

	// Landed and Live write DEPLOYED-CHECKED, by DeployCheck.Write, on each story
	// the checkout took in since the rig's deployed mark, once a whole pass has set
	// the new one (mw-t5shinh.35), as the home's tick does for a deploy of its own.
	// Either nil, or a rig with no deployed mark yet, writes nothing.
	Landed LandedLog
	Live   DeployCheck

	// Claim is the rig's deploy across hosts (mw-gq6.2015), taken, waiting for
	// another host's deploy, inside the rig's after-landing lock and held while the
	// command runs; a passing run records its commit in it. A zero Claim takes none.
	Claim DeployClaim

	// Force runs the command although the rig's deployed mark already holds the
	// checkout's commit: a person asking for it by hand wants the line run, as
	// the self-update's note tells them. Without it a run that finds the mark at
	// the checkout's commit once it has the lock says so and runs nothing, for the
	// commit is already deployed (mw-gq6.2118).
	Force bool

	// Out is where the lines are printed. A nil Out prints nothing.
	Out io.Writer
}

// Run runs the rig's after-landing command and prints what became of it. A
// command that did not succeed is an error carrying the one line the landing
// would have said, so that the command's exit status says so too.
func (a AfterLandingRun) Run(ctx context.Context, rigName string) error {
	_, err := a.run(ctx, rigName)
	return err
}

// run is Run that also says, as afterFailure, where the command failed when it
// passed the step the host names as the deploy and failed a later one and the
// deployed mark was set for it (Ran.FailedAfterDeploy): the home's tick writes
// DEPLOYED-CHECKED for the stories it carried from it (mw-t5shinh.45).
func (a AfterLandingRun) run(ctx context.Context, rigName string) (afterFailure string, err error) {
	rigName = strings.TrimSpace(rigName)
	if rigName == "" {
		return "", errors.New("running the after-landing command: which rig?")
	}
	if a.AfterLanding == nil {
		return "", errors.New("running the after-landing command: it needs the host's after-landing commands")
	}
	dir, ok := a.Rigs[rigName]
	if !ok || dir == "" {
		return "", fmt.Errorf("the rig %s is not one this host has checked out (it has: %s)", rigName, strings.Join(a.rigNames(), ", "))
	}
	command := a.AfterLanding.Command(rigName)
	if command == "" {
		return "", fmt.Errorf("this host names no after-landing command for %s", rigName)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", fmt.Errorf("the checkout of %s, %s, is not there", rigName, dir)
	}

	release, err := takeAfterLandingSlot(ctx, a.Slot, dir, afterLandingHolder(a.Host, rigName))
	if err != nil {
		return "", err
	}
	// The deployed mark is read now that the lock is held: a landing's own run, or
	// the level tick's, may have deployed this very commit while this one waited
	// for the lock (mw-gq6.2118).
	if !a.Force {
		if commit := a.alreadyDeployed(ctx, rigName, dir); commit != "" {
			if relErr := release(ctx); relErr != nil {
				a.say("the after-landing lock of %s could not be given back: %v", rigName, relErr)
			}
			a.say("%s", afterLandingLine(command, AlreadyDeployedWords(rigName, commit)))
			return "", nil
		}
	}
	// Another host's deploy of the rig is waited for, as a run of this host's is by
	// the lock above; the claim is held until the run has said what became of it
	// (mw-gq6.2015).
	claim := a.Claim.WaitFor(ctx, rigName, afterLandingHolder(a.Host, rigName))
	for _, said := range claim.Said {
		a.say("%s", said)
	}
	defer func() {
		for _, trouble := range claim.release(ctx) {
			a.say("%s", trouble)
		}
	}()
	wait := a.Wait
	if wait == nil {
		wait = waitFor
	}
	var previous string
	if a.Built != nil {
		previous, _ = a.Built.Built(ctx, deployedMark(rigName))
	}
	ran, retried, runErr := runAfterLanding(ctx, a.AfterLanding, rigName, dir, a.RetryWait, wait)
	if relErr := release(ctx); relErr != nil {
		a.say("the after-landing lock of %s could not be given back: %v", rigName, relErr)
	}
	if retried != "" {
		a.say("%s", retried)
	}
	if runErr != nil {
		return "", errors.New(afterLandingLine(command, "could not be run: "+firstLine(runErr.Error())))
	}
	if !ran.Succeeded() {
		// The step the host names as the deploy passed and a later one failed: the
		// rig is deployed, whatever the later step says (mw-gq6.866).
		if step := deployStepOf(a.AfterLanding, rigName); ran.PassedStep(step) && a.Built != nil && a.Checkout != nil {
			head, err := a.Checkout.Head(ctx, dir)
			switch {
			case err != nil || head == "":
				a.say("the deployed mark of %s could not be set: the checkout's commit could not be read", rigName)
			default:
				if note := markDeployedAt(ctx, a.Built, rigName, head); note != "" {
					a.say("%s", note)
				} else {
					ran.DeployStep, ran.DeployedAt = step, head
					afterFailure = ran.FailedAfterDeploy(step)
					a.deployedChecked(ctx, rigName, dir, previous, afterFailure)
				}
			}
		}
		return afterFailure, errors.New(ran.Line())
	}
	a.say("%s", ran.Line())
	if note := markDeployed(ctx, a.Built, a.Checkout, rigName, dir); note != "" {
		a.say("%s", note)
	} else {
		if a.Checkout != nil {
			head, _ := a.Checkout.Head(ctx, dir)
			a.recordDeployed(ctx, rigName, head)
		}
		a.deployedChecked(ctx, rigName, dir, previous, "")
	}
	notes, failed := RestartFactoryUnits(ctx, a.Units, rigName)
	for _, note := range notes {
		a.say("%s", note)
	}
	if len(failed) > 0 {
		return "", errors.New(UnitRestartFailedLine)
	}
	return "", nil
}

// alreadyDeployed is the checkout's commit when the rig's deployed mark on this
// host holds it, empty when it does not or either could not be read.
func (a AfterLandingRun) alreadyDeployed(ctx context.Context, rigName, dir string) string {
	if a.Built == nil || a.Checkout == nil {
		return ""
	}
	head, err := a.Checkout.Head(ctx, dir)
	if err != nil || head == "" {
		return ""
	}
	if mark, _ := a.Built.Built(ctx, deployedMark(rigName)); mark == head {
		return head
	}
	return ""
}

// AlreadyDeployedWords is the one line a run says in place of the command when the
// rig's deployed mark already holds the commit it would deploy.
func AlreadyDeployedWords(rig, commit string) string {
	return fmt.Sprintf("not run, %s is already deployed at %s", rig, updatedRevision(commit))
}

// recordDeployed tells the other hosts, through the rig's deploy claim, that this
// host put the rig live at commit, so that none of them runs the line for it again.
func (a AfterLandingRun) recordDeployed(ctx context.Context, rigName, commit string) {
	if note := a.Claim.Record(ctx, rigName, commit); note != "" {
		a.say("%s", note)
	}
}

// deployedChecked writes DEPLOYED-CHECKED on the stories this run deployed: those
// landed after the deployed mark the rig had before it, up to the checkout's
// commit now. A rig that had no mark has no such range, and is said so.
// afterFailure is where the command failed after its deploy step, empty for a
// whole pass.
func (a AfterLandingRun) deployedChecked(ctx context.Context, rigName, dir, previous, afterFailure string) {
	if a.Landed == nil || a.Live.Web == nil || a.Checkout == nil {
		return
	}
	head, err := a.Checkout.Head(ctx, dir)
	if err != nil || head == "" {
		return
	}
	if previous == "" {
		a.say("%s had no deployed mark, so the stories this run deployed are not known and no DEPLOYED-CHECKED was written", rigName)
		return
	}
	for _, note := range deployedCheckedSince(ctx, a.Live, a.Landed, rigName, dir, previous, head, afterFailure) {
		a.say("%s", note)
	}
}

func (a AfterLandingRun) rigNames() []string {
	names := make([]string, 0, len(a.Rigs))
	for name := range a.Rigs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (a AfterLandingRun) say(format string, args ...any) {
	if a.Out != nil {
		fmt.Fprintf(a.Out, format+"\n", args...)
	}
}
