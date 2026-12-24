package application

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Jonathan-A-White/millwright/domain/events"
)

// GristLevelBranch is the branch of an app's rig the home's checkout follows:
// the one the mill reads its grinds from (GrindBranch in infrastructure/rig).
const GristLevelBranch = "main"

// GristLevelJobName is the follower job's name in the log.
const GristLevelJobName = "grist-level"

// GristLevel keeps the home's checkout of each app's rig level with the rig's
// main (mw-gq6.346). The mill reads an app's grinds from that checkout, and a
// story landed from another host fast-forwards only that host's checkout of
// the rig: the app went live with a new field while the mill went on grinding
// with the old grinds/, and the grist smoke of the landing ran only on the host
// that landed it.
//
// A run levels the apps side by side, one level per checkout, so that a slow
// app's smoke does not hold back the levelling of the apps after it (mw-gq6.816).
// A run fetches each app's rig, fast-forwards its checkout onto origin's main
// the way a landing does (Advance: only a clean checkout on the branch that is
// behind, never merged, reset or forced) and, when it moved, makes the grist
// smoke of what the commits it brought changed, as a landing on the home does;
// before the smoke it runs the rig's [after_landing] line, when the host names
// one, as a landing on the home does (After, mw-gq6.1843).
// A checkout it had to leave alone is said as a line of mw status (GristSmokeBook
// Behind) and in one mail to the Mayor, once for as long as the reason stands.
// A rig that is not named in the host's [grist-apps], and the factory's own
// rig, which SelfUpdate keeps level, are not touched.
type GristLevel struct {
	// Apps is where each app's rig is checked out on this host ([grist-apps])
	// and Rigs where each rig is ([rigs]): an app belongs to the rig it is
	// checked out in, or the rig of its own name, as in GristSmokeAfter.
	Apps map[string]string
	Rigs map[string]string

	Checkout FactoryCheckout

	// Smoke says which apps the commits a checkout moved over changed the grist
	// of, and smokes them. A zero Smoke makes none.
	Smoke GristSmokeAfter

	// Book keeps the reason a checkout was left behind, for mw status.
	Book GristSmokeBook

	// After is the rig's own [after_landing] line, run on the home once the
	// checkout has moved onto commits that landed from another host (mw-gq6.1843).
	// A zero After runs none.
	After AfterLandingRun

	// Mailbox is where the Mayor is told of a checkout left behind. Nil sends none.
	Mailbox Mailbox

	// Home says whether this host is the home; only the home runs the mill, and
	// so only the home keeps a checkout level for it. Nil says it is.
	Home func(ctx context.Context) (bool, error)

	Host string
	Out  io.Writer
}

// GristLevelJob is the follower's job: sprung by a bead that landed, from any
// host, with the heartbeat as fallback for a landing the follower was not
// running to see.
func GristLevelJob(heartbeat time.Duration, run func(context.Context) error) SpringJob {
	return SpringJob{
		Name:   GristLevelJobName,
		Every:  heartbeat,
		Reason: HeartbeatReason,
		// The grist smoke of a pass waits for the mill's answer inside the
		// follower, so the pass is a model run: marked while it waits, and a
		// landing's restart of the follower waits for it (mw-gq6.1387).
		RunsAgent: true,
		Run:       run,
		Wants: func(e events.Event) (string, bool) {
			if e.Kind == events.KindBeadChanged && e.To == events.BeadLanded && e.From != e.To && !strings.Contains(e.Bead, "-mol-") {
				return "bead " + e.Bead + " landed", true
			}
			return "", false
		},
	}
}

// Run does one pass over every app's rig. A rig whose checkout could not be
// read or moved, or whose smoke could not be made, is an error after the others
// have been looked at; a checkout left alone is not an error, it is said.
func (g GristLevel) Run(ctx context.Context) error {
	if g.Home != nil {
		if at, err := g.Home(ctx); err != nil || !at {
			return err
		}
	}
	if g.Checkout == nil {
		return fmt.Errorf("keeping the apps' checkouts level needs the host's checkouts")
	}
	// A slow app's smoke (lampas's runs most of an hour) must not hold the
	// levelling of the apps after it by name, so each distinct checkout is
	// levelled on its own, as BatchLandings.run lands its rigs (mw-gq6.754). A
	// checkout is levelled once in a pass, so one app's level never overlaps
	// another's on the same directory; the host's gate lock is not in this path
	// and stays one for every job that takes it.
	g.Out = &lockedWriter{to: g.Out}
	var (
		wg   sync.WaitGroup
		done = map[string]bool{}
		errs = map[string]error{}
		mu   sync.Mutex
		ran  []string
	)
	for _, app := range g.appNames() {
		dir, rigName := g.Apps[app], g.rigOf(app)
		if dir == "" || rigName == FactoryRig || done[dir] {
			continue
		}
		done[dir] = true
		ran = append(ran, app)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := g.level(ctx, app, rigName, dir); err != nil {
				g.say("grist level: %s: %s", app, firstLine(err.Error()))
				mu.Lock()
				errs[app] = err
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	var failed []string
	for _, app := range ran {
		if err := errs[app]; err != nil {
			failed = append(failed, app+": "+firstLine(err.Error()))
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("the checkout of %s could not be brought level", strings.Join(failed, "; "))
	}
	return nil
}

// level brings one rig's checkout level and smokes what that changed.
func (g GristLevel) level(ctx context.Context, app, rigName, dir string) error {
	if err := g.Checkout.Fetch(ctx, dir); err != nil {
		return fmt.Errorf("fetching: %w", err)
	}
	tip, err := g.Checkout.Tip(ctx, dir, DefaultRemote, GristLevelBranch)
	if err != nil || tip == "" {
		if err == nil {
			err = fmt.Errorf("origin has no %s", GristLevelBranch)
		}
		return fmt.Errorf("reading origin's %s: %w", GristLevelBranch, err)
	}
	before, err := g.Checkout.Head(ctx, dir)
	if err != nil {
		return fmt.Errorf("reading the checkout's commit: %w", err)
	}
	// A checkout its after-landing run holds is not moved; the next pass looks
	// again (mw-gq6.2168).
	advanced, err := advanceIdleCheckout(ctx, g.After.Slot, g.Checkout, dir, GristLevelBranch, tip,
		fmt.Sprintf("%s keeping the checkout of %s level", SeatIdentity(MwSeat, g.Host), rigName))
	if err != nil {
		return fmt.Errorf("fast-forwarding: %w", err)
	}
	if advanced.Busy != "" {
		g.say("grist level: %s checkout %s %s; the next pass looks again", app, dir, advanced.Busy)
		return nil
	}
	if advanced.Left != "" {
		g.leftBehind(ctx, app, dir, advanced.Left)
		return nil
	}
	if _, err := g.Book.Behind(ctx, app, ""); err != nil {
		g.say("grist level: the refusal for %s could not be forgotten: %s", app, firstLine(err.Error()))
	}
	if !advanced.Moved {
		return nil
	}
	head, err := g.Checkout.Head(ctx, dir)
	if err != nil {
		return fmt.Errorf("reading the checkout's commit: %w", err)
	}
	g.say("grist level: %s checkout %s moved %s → %s", app, dir, updatedRevision(before), updatedRevision(head))
	g.runAfterLanding(ctx, app, rigName, dir)
	wanted, notes := g.Smoke.Wants(ctx, rigName, dir, before, head)
	for _, note := range notes {
		g.say("%s", note)
	}
	lines, _ := g.Smoke.Run(ctx, rigName, wanted)
	for _, line := range lines {
		g.say("%s", line)
	}
	return nil
}

// runAfterLanding runs the rig's [after_landing] line on the home once its
// checkout has moved onto commits that landed from another host, as a landing
// on the home runs it (mw-gq6.1843): a rig whose line builds something the
// landing changed (lampas's Morpheus cache for a new mapping) had it built on
// no host when the story landed elsewhere. It is AfterLandingRun, under the
// rig's after-landing lock and limit, and it sets the rig's deployed mark on a
// pass, so the home's self-update finds the checkout deployed and does not run
// the line again. A rig the host names no line for runs none. A failure is said
// in the log and mailed to the Mayor, and is no failure of the level: the
// checkout is level, and the home's self-update tries the line once more on its
// next tick, as it does for a deploy of its own.
func (g GristLevel) runAfterLanding(ctx context.Context, app, rigName, dir string) {
	run := g.After
	if run.AfterLanding == nil || run.AfterLanding.Command(rigName) == "" {
		return
	}
	run.Rigs, run.Host, run.Out = map[string]string{rigName: dir}, g.Host, g.Out
	err := run.Run(ctx, rigName)
	if err == nil {
		return
	}
	said := firstLine(err.Error())
	g.say("grist level: %s: the after-landing line failed: %s", app, said)
	if g.Mailbox == nil {
		return
	}
	_, mailErr := g.Mailbox.Send(ctx, NewMessage{
		From:    SeatIdentity(MwSeat, g.Host),
		To:      MayorMailbox,
		Subject: fmt.Sprintf("the after-landing line of %s failed on %s after its checkout was brought level", rigName, g.Host),
		Body: fmt.Sprintf("A story landed on %s from some host, and mw on %s fast-forwarded the checkout in %s and ran the rig's [after_landing] line there, as a landing on the home would. "+
			"It did not go well: %s\n\nThe checkout is level and nothing was undone. The home's self-update tries the line once more on its next tick; "+
			"`mw after-landing %s` runs it now.", app, g.Host, dir, said, rigName),
	})
	if mailErr != nil {
		g.say("grist level: the Mayor could not be told of %s's after-landing failure: %s", app, firstLine(mailErr.Error()))
	}
}

// leftBehind says a checkout was left alone: in mw status, always, and to the
// Mayor when the reason is new.
func (g GristLevel) leftBehind(ctx context.Context, app, dir, why string) {
	why = fmt.Sprintf("%s: %s", dir, why)
	g.say("grist level: %s checkout left alone: %s", app, why)
	news, err := g.Book.Behind(ctx, app, why)
	if err != nil {
		g.say("grist level: the refusal for %s could not be kept: %s", app, firstLine(err.Error()))
	}
	if !news || g.Mailbox == nil {
		return
	}
	_, err = g.Mailbox.Send(ctx, NewMessage{
		From:    SeatIdentity(MwSeat, g.Host),
		To:      MayorMailbox,
		Subject: fmt.Sprintf("the mill's checkout of %s could not be brought level with main", app),
		Body: fmt.Sprintf("A story landed on %s from some host, and mw on %s would have fast-forwarded the checkout the mill reads %s's grinds from, "+
			"and made the grist smoke of what changed. It left the checkout alone, and did neither: %s\n\n"+
			"The mill grinds with the old grinds/ until the checkout is level. Nothing was reset or forced. "+
			"Mend the checkout by hand (commit or stash what is in it); the next landing brings it level and smokes it, "+
			"or `git -C %s merge --ff-only origin/%s` and `mw grist smoke %s` do it now. "+
			"This is said once for as long as the reason stands; mw status shows it.",
			app, g.Host, app, why, dir, GristLevelBranch, app),
	})
	if err != nil {
		g.say("grist level: the Mayor could not be told of %s: %s", app, firstLine(err.Error()))
	}
}

// rigOf is the rig an app is checked out in: the [rigs] entry at its directory,
// or the rig of the app's own name.
func (g GristLevel) rigOf(app string) string {
	for name, dir := range g.Rigs {
		if dir != "" && filepath.Clean(dir) == filepath.Clean(g.Apps[app]) {
			return name
		}
	}
	return app
}

func (g GristLevel) appNames() []string {
	names := make([]string, 0, len(g.Apps))
	for name := range g.Apps {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// lockedWriter lets the levels that run side by side write one line at a time
// to a writer that is not safe for several writers. A nil writer writes nowhere.
type lockedWriter struct {
	mu sync.Mutex
	to io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.to == nil {
		return len(p), nil
	}
	return l.to.Write(p)
}

func (g GristLevel) say(format string, args ...any) {
	if g.Out != nil {
		fmt.Fprintf(g.Out, format+"\n", args...)
	}
}
