package application

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// DeployClaimKey is the key a rig's deploy claim is kept under in the shared
// tracker's key-value store, and DeployedAtKey the one that says the commit the
// rig was last put live at by any host.
func DeployClaimKey(rig string) string { return "deploy-claim." + rig }
func DeployedAtKey(rig string) string  { return "deployed-at." + rig }

// DeployClaimTTL is how long a deploy claim's lease lasts unless its holder renews
// it, which it does every third of that while it deploys: a host that died holding
// the claim keeps the rig's deploy for this long and no longer.
const DeployClaimTTL = 5 * time.Minute

// DeployClaimCap is how long a run that waits for the claim (a landing's deploy,
// `mw after-landing`) waits for another host's deploy before it goes ahead without
// the claim, and says so.
const DeployClaimCap = 30 * time.Minute

// DeployClaim is a rig's deploy across hosts (mw-gq6.2015): a lease, kept on the
// beads server every host shares, that the one run of the rig's [after_landing]
// line, on whichever host it runs, holds while it runs. The rig's after-landing
// slot keeps the runs of one host apart; this keeps the hosts apart, because two
// hosts that put one rig live at once run `rsync --delete` into the same target
// and one of them fails on files the other is renaming.
//
// It is taken as BatchClaim is, by writing it, waiting Settle and reading it back.
// Beside it the store keeps the commit the rig was last put live at (Record,
// Deployed), so that a host whose checkout comes level with a commit another host
// has already deployed does not run the line again.
//
// A claim that cannot be read or written is skipped, and said so: the run goes
// ahead as it did before there was one. The zero DeployClaim, or one with no
// Notes, takes nothing, records nothing and says nothing.
type DeployClaim struct {
	Notes SlotNotes
	// Host is this host, written in the lease and the record.
	Host string
	// TTL, Settle, Poll and Cap are DeployClaimTTL, CrossSlotSettle, CrossSlotPoll
	// and DeployClaimCap when zero.
	TTL    time.Duration
	Settle time.Duration
	Poll   time.Duration
	Cap    time.Duration
	// Now and Wait are the clock: the real one unless a test moves time.
	Now  func() time.Time
	Wait func(ctx context.Context, d time.Duration) error
}

func (c DeployClaim) slot() CrossSlot {
	return CrossSlot{Notes: c.Notes, Host: c.Host, TTL: orDefault(c.TTL, DeployClaimTTL), Settle: c.Settle, Poll: c.Poll, Now: c.Now, Wait: c.Wait}
}

// On says whether the claim takes anything: it has a store to keep it in.
func (c DeployClaim) On() bool { return c.Notes != nil }

// Take tries once for rig's deploy claim, for holder, as BatchClaim.Take does.
func (c DeployClaim) Take(ctx context.Context, rig, holder string) BatchClaimTaken {
	if c.Notes == nil || strings.TrimSpace(rig) == "" {
		return BatchClaimTaken{}
	}
	s := c.slot()
	key := DeployClaimKey(rig)
	skipped := func(err error) BatchClaimTaken {
		return BatchClaimTaken{Said: []string{fmt.Sprintf("the deploy claim of %s was skipped, so this run went ahead without it: the beads server could not be reached: %v", rig, err)}}
	}
	note, err := s.Notes.Note(ctx, key)
	if err != nil {
		return skipped(err)
	}
	now := s.now()
	var said []string
	if strings.TrimSpace(note) != "" {
		held, ok := ReadCrossSlotLease(note)
		switch {
		case !ok:
			said = []string{fmt.Sprintf("took over the deploy claim of %s, whose note could not be read as a lease: %q", rig, clippedTo(note, 120))}
		case now.Before(held.Expires):
			return BatchClaimTaken{Held: true, By: held}
		default:
			said = []string{fmt.Sprintf("took back the deploy claim of %s from %s: its lease was taken %s ago and ran out %s ago, so its host is gone",
				rig, held.Holder, SlotAge(now.Sub(held.Taken)), SlotAge(now.Sub(held.Expires)))}
		}
	}
	mine := CrossSlotLease{Holder: holder, Host: s.Host, Token: newSlotToken(), Taken: now, Expires: now.Add(s.ttl())}
	if err := s.Notes.SetNote(ctx, key, mine.Note()); err != nil {
		return skipped(err)
	}
	if err := s.wait(ctx, s.settle()); err != nil {
		return BatchClaimTaken{Said: append(said, fmt.Sprintf("the deploy claim of %s was not taken: %v; the lease written for it runs out by itself at %s", rig, err, mine.Expires.UTC().Format(time.RFC3339)))}
	}
	back, err := s.Notes.Note(ctx, key)
	if err != nil {
		return skipped(err)
	}
	if read, ok := ReadCrossSlotLease(back); !ok || read.Token != mine.Token {
		return BatchClaimTaken{Held: true, By: read}
	}
	holding := s.hold(ctx, key, rig, mine)
	holding.name = "the deploy claim"
	return BatchClaimTaken{Holding: holding, Said: said}
}

// WaitFor takes rig's deploy claim, waiting while another host holds it, up to
// Cap: past that it goes ahead without the claim and says so. The Held result is
// never returned.
func (c DeployClaim) WaitFor(ctx context.Context, rig, holder string) BatchClaimTaken {
	s := c.slot()
	began := s.now()
	var waitedOn []string
	for {
		got := c.Take(ctx, rig, holder)
		if !got.Held {
			if len(waitedOn) > 0 {
				got.Said = append([]string{fmt.Sprintf("waited %s for %s deploy of %s", SlotAge(s.now().Sub(began)), possessive(waitedOn), rig)}, got.Said...)
			}
			return got
		}
		waitedOn = addOnce(waitedOn, got.By.Host)
		if long := s.now().Sub(began); long >= orDefault(c.Cap, DeployClaimCap) {
			return BatchClaimTaken{Said: []string{fmt.Sprintf("waited %s for %s deploy of %s and went ahead without the deploy claim: %s still held it, past the %s a run waits for it",
				SlotAge(long), possessive(waitedOn), rig, got.By.Holder, SlotAge(orDefault(c.Cap, DeployClaimCap)))}}
		}
		if err := s.wait(ctx, s.poll()); err != nil {
			return BatchClaimTaken{Said: []string{fmt.Sprintf("the deploy claim of %s was not taken: waiting for %s: %v", rig, got.By.Holder, err)}}
		}
	}
}

// HeldDeployMessage is what a run that finds the claim held, and does not wait, says:
// whose deploy it is, and since when.
func (t BatchClaimTaken) HeldDeployMessage(rig string) string {
	by := t.By.Host
	if by == "" {
		by = "another host"
	}
	since := ""
	if !t.By.Taken.IsZero() {
		since = ", since " + t.By.Taken.UTC().Format("15:04:05Z")
	}
	return fmt.Sprintf("%s is deploying %s (%s%s)", by, rig, t.By.Holder, since)
}

// Deployed is the commit rig was last put live at by any host, and which host,
// empty when the store says none or cannot be read.
func (c DeployClaim) Deployed(ctx context.Context, rig string) (commit, host string) {
	if c.Notes == nil {
		return "", ""
	}
	note, err := c.Notes.Note(ctx, DeployedAtKey(rig))
	if err != nil {
		return "", ""
	}
	commit, host, _ = strings.Cut(strings.TrimSpace(note), " ")
	return commit, host
}

// Record says that this host put rig live at commit. It returns a note when the
// record could not be kept, empty otherwise.
func (c DeployClaim) Record(ctx context.Context, rig, commit string) string {
	if c.Notes == nil || commit == "" {
		return ""
	}
	if err := c.Notes.SetNote(ctx, DeployedAtKey(rig), commit+" "+c.Host); err != nil {
		return fmt.Sprintf("the commit %s of %s could not be recorded as deployed for the other hosts: %s", updatedRevision(commit), rig, firstLine(err.Error()))
	}
	return ""
}

// release gives a taken claim back, returning what went wrong, for the report.
func (t BatchClaimTaken) release(ctx context.Context) []string {
	return t.Holding.Release(context.WithoutCancel(ctx))
}
