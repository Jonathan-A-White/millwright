package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"
)

// CloudMake is the make of one box the cloud check began (mw cloud make, the
// process CloudProvider.Begin starts, in a session and cgroup of its own). It
// runs the provider's Up, which takes minutes, with the deadline of the
// plan's up_minutes and none from any caller, and writes how it ended into the
// book and the cloud events. It, not the check, owns the box from the moment
// the check writes it into the book as being made.
//
// A box that does not come up is destroyed and tried once more; when that
// fails too, no box is made for CloudFailHold. A make that reaches its deadline
// is not that: it reads the instance back from the provider, and one Vultr
// still holds, restoring from a snapshot, is kept in the book as restoring,
// with no second box and no retry, for a check to adopt when it is up. The
// book is changed only under Lock, never while the provider works, so a check
// is never held up by a make.
type CloudMake struct {
	Provider CloudProvider
	Book     CloudBook
	Holds    CloudHolds
	Log      EventLog
	Notice   CloudNotice
	Host     string
	Plan     CloudPlan
	Now      func() time.Time
	Out      io.Writer
	// Lock takes the lock a cloud check holds while it runs, waiting for it,
	// and returns the release. Nil takes none.
	Lock func(ctx context.Context) (release func(), err error)
	// Home says whether this host is still home, asked each time the lock is
	// taken: a make runs for minutes, and the home may move meanwhile. Nil
	// takes the host for home.
	Home func(ctx context.Context) (bool, error)
}

// Run makes the box name, and returns once the book says how it ended.
func (m CloudMake) Run(ctx context.Context, name string) error {
	if m.Provider == nil || m.Book == nil {
		return fmt.Errorf("making a cloud box needs a provider and the book")
	}
	for try := 1; try <= 2; try++ {
		if !m.begin(ctx, name, try) {
			return nil
		}
		started := m.now()
		upErr := m.Provider.Up(ctx, name)
		if upErr == nil {
			upErr = m.enrolled(ctx, name)
		}
		done, err := m.settle(ctx, name, try, started, upErr)
		if done {
			return err
		}
	}
	return nil
}

// enrolled is nil when the box is a peer of the hub, and the make's failure
// when the provider says it is not (vultr-boost address): a box with no address
// cannot be asked for its worktrees or take a story, so it would stay up and
// billed and never dispatch. Any other trouble reading the address leaves the
// wrapper's word standing, as the instance list does.
func (m CloudMake) enrolled(ctx context.Context, name string) error {
	if _, err := m.Provider.Address(ctx, name); noHubAddress(err) {
		return fmt.Errorf("%s came up but was never enrolled as a hub peer: %w", name, err)
	}
	return nil
}

func (m CloudMake) now() time.Time {
	if m.Now == nil {
		//mw:realclock the default clock, when no Now is injected: the host's time
		return time.Now().UTC()
	}
	return m.Now().UTC()
}

// errCloudMakeNotHome is why a make wrote nothing: the home moved while it
// worked, and the book is now the new home's to write.
var errCloudMakeNotHome = errors.New("this host is no longer home")

// notHome says that the make of name stopped for the home having moved. The
// box, if the provider made one, stays for the new home's check to find.
func (m CloudMake) notHome(name string) {
	m.say("%s: %v, so the book is not written and the make of %s stops; a box the provider made is left for the home's own check to find", name, errCloudMakeNotHome, name)
}

// locked reads the book under the lock, lets change work on it and keeps what
// it did.
func (m CloudMake) locked(ctx context.Context, change func(p *cloudPass)) error {
	if m.Lock != nil {
		release, err := m.Lock(ctx)
		if err != nil {
			return fmt.Errorf("taking the cloud lock: %w", err)
		}
		defer release()
	}
	// The home is asked with the lock held, so a check that moves it cannot
	// do so between this and the write.
	if m.Home != nil {
		home, err := m.Home(ctx)
		if err != nil {
			return fmt.Errorf("telling whether this host is home: %w", err)
		}
		if !home {
			return errCloudMakeNotHome
		}
	}
	state, err := m.Book.Read(ctx)
	if err != nil {
		return fmt.Errorf("reading the cloud's book: %w", err)
	}
	p := &cloudPass{check: CloudCheck{Provider: m.Provider, Book: m.Book, Log: m.Log, Notice: m.Notice, Holds: m.Holds, Host: m.Host, Plan: m.Plan, Now: m.Now, Out: m.Out}, now: m.now(), state: state}
	p.roll()
	p.billed = p.askBilled(ctx)
	change(p)
	if p.dirty != "" {
		p.keep(ctx, p.dirty)
	}
	return p.err
}

// begin has the book hold name as being made before the provider is asked for
// it, the first try by the check and the second here, and reports whether to
// go on: a box the month cannot pay for, or one the book has lost, is not.
func (m CloudMake) begin(ctx context.Context, name string, try int) (goOn bool) {
	err := m.locked(ctx, func(p *cloudPass) {
		for _, box := range p.state.Boxes {
			if box.Name == name {
				goOn = true
				return
			}
		}
		if try == 1 {
			// The check's own entry is gone (given up as stale): the box is
			// not this make's to bring up.
			return
		}
		// A retry never starts while Vultr still holds a box of the name, nor
		// when Vultr cannot be asked whether it does.
		inst, found, err := p.held(ctx, name)
		switch {
		case err != nil:
			p.move(ctx, fmt.Sprintf("failed %s: no second try, for Vultr's instances could not be listed to see that none is left: %v", name, oneLine(err.Error())))
			p.dirty = "failed " + name
			return
		case found:
			p.move(ctx, fmt.Sprintf("failed %s: no second try while Vultr still holds instance %s of that name (%s)", name, inst.ID, inst.Status))
			p.dirty = "failed " + name
			return
		}
		if p.spent()+m.Plan.HourlyUSD*float64(len(p.state.Boxes)+2) > m.Plan.MonthlyCapUSD {
			p.capReached(ctx, "no box is made")
			return
		}
		p.state.Boxes = append(p.state.Boxes, CloudBox{Name: name, Up: p.now, Making: true})
		p.dirty = "making " + name
		goOn = true
	})
	if errors.Is(err, errCloudMakeNotHome) {
		m.notHome(name)
		return false
	}
	if err != nil {
		m.say("%v", err)
		return false
	}
	return goOn
}

// settle writes how one try ended, and reports whether the make is over.
func (m CloudMake) settle(ctx context.Context, name string, try int, started time.Time, upErr error) (done bool, err error) {
	err = m.locked(ctx, func(p *cloudPass) {
		note := ""
		switch {
		case upErr == nil:
			// The wrapper's exit says the box is up; Vultr is asked.
			inst, found, readErr := p.held(ctx, name)
			switch {
			case readErr != nil:
				note = " (Vultr's instances could not be listed, so the wrapper's word stands)"
			case !found:
				upErr = fmt.Errorf("the wrapper said it was done, but Vultr holds no instance named %s", name)
			case !inst.Up():
				note = fmt.Sprintf(" (Vultr says status %s, server %s)", inst.Status, inst.Server)
			}
		case errors.Is(upErr, ErrCloudUpDeadline):
			if m.restoring(ctx, p, name) {
				done = true
				return
			}
		}
		if upErr == nil {
			found := false
			for i := range p.state.Boxes {
				if p.state.Boxes[i].Name == name {
					p.state.Boxes[i].Making, p.state.Boxes[i].Made, found = false, p.now, true
					p.state.Boxes[i].FromSnapshot = p.state.Boxes[i].FromSnapshot || m.Plan.Snapshot
				}
			}
			if !found {
				p.state.Boxes = append(p.state.Boxes, CloudBox{Name: name, Up: started, IdleSince: p.now, Made: p.now, FromSnapshot: m.Plan.Snapshot})
			}
			p.state.FeeLimitAt = time.Time{}
			// Vultr's word is that the box runs, not that it works: a check says
			// it up once its first dispatch reaches the beads server.
			p.move(ctx, fmt.Sprintf("made %s in %s%s; %s", name, Clock(p.now.Sub(started)), note, cloudUpWhen))
			p.standingHolds(ctx, name)
			p.dirty = "made " + name
			done = true
			return
		}
		failed := fmt.Sprintf("failed %s: %v", name, oneLine(upErr.Error()))
		for i := range p.state.Boxes {
			if p.state.Boxes[i].Name == name {
				p.state.Boxes[i].Making = false
			}
		}
		// Some refusals no retry mends, and the fee limit is no fault of the
		// make: neither is tried twice, nor a fee limit held an hour.
		fee := errors.Is(upErr, ErrCloudFeeLimit)
		refused := fee || errors.Is(upErr, ErrCloudQuota) || errors.Is(upErr, ErrCloudSoldOut) || errors.Is(upErr, ErrCloudBadToken)
		downed := p.down(ctx, name, "it did not come up")
		if fee {
			p.feeLimit(ctx)
		}
		if !downed {
			if !fee {
				p.move(ctx, failed+"; it could not be destroyed either, so no box is made until it is")
			} else {
				p.move(ctx, name+" could not be destroyed either, so no box is made until it is")
			}
			p.dirty = failed
			done = true
			return
		}
		if fee {
			p.dirty = failed
			done = true
			return
		}
		if refused {
			p.state.HeldUntil = p.now.Add(CloudFailHold)
			p.move(ctx, failed+fmt.Sprintf("; destroyed, and no box is made before %s", p.state.HeldUntil.Format("15:04Z")))
			p.dirty = failed
			done = true
			return
		}
		if try == 1 {
			p.move(ctx, failed+"; destroyed, and tried once more")
		} else {
			p.state.HeldUntil = p.now.Add(CloudFailHold)
			p.move(ctx, failed+fmt.Sprintf(" again; destroyed, and no box is made before %s", p.state.HeldUntil.Format("15:04Z")))
			done = true
		}
		p.dirty = failed
	})
	if errors.Is(err, errCloudMakeNotHome) {
		m.notHome(name)
		return true, nil
	}
	if err != nil {
		m.say("%v", err)
		return true, err
	}
	return done, nil
}

// restoring settles a make that ran past its deadline by what Vultr says of
// the box, and reports whether it did: the instance is read back, and one that
// Vultr holds is kept in the book as restoring, with its id and since when,
// for a check to adopt when it is up or destroy after the deadline again. When
// Vultr cannot be asked the box is left as being made, which a check gives up
// for lost in its time. A box Vultr holds none of is no restore: false, and the
// make goes on as one that failed.
func (m CloudMake) restoring(ctx context.Context, p *cloudPass, name string) bool {
	inst, found, err := p.held(ctx, name)
	switch {
	case err != nil:
		p.move(ctx, fmt.Sprintf("%s ran past its deadline, and Vultr could not be asked what became of it (%v): it stays in the book as being made, and no second box is made", name, oneLine(err.Error())))
		p.dirty = "deadline " + name
		return true
	case !found:
		return false
	}
	p.setBox(name, func(b *CloudBox) {
		b.Making, b.Restoring, b.InstanceID, b.RestoringSince, b.IdleSince = false, true, inst.ID, p.now, time.Time{}
		// A restore is a snapshot's.
		b.FromSnapshot = true
	})
	if !slices.ContainsFunc(p.state.Boxes, func(b CloudBox) bool { return b.Name == name }) {
		p.state.Boxes = append(p.state.Boxes, CloudBox{Name: name, Up: p.now, Restoring: true, InstanceID: inst.ID, RestoringSince: p.now, FromSnapshot: true})
	}
	p.move(ctx, fmt.Sprintf("restoring %s: Vultr still holds instance %s (%s, server %s) after %s, so the box is kept and no second is made; the next check adopts it when it is up, or destroys it after %s more", name, inst.ID, inst.Status, inst.Server, Clock(m.Plan.UpLimit()), Clock(m.Plan.UpLimit())))
	p.dirty = "restoring " + name
	return true
}

func (m CloudMake) say(format string, args ...any) {
	if m.Out != nil {
		fmt.Fprintf(m.Out, "mw cloud: "+format+"\n", args...)
	}
}
