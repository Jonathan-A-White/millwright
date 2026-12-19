package application

import "context"

// DoctorEarlyProbe is an optional addition to a DoctorCheck whose probe mostly
// waits or walks (a sample of the clock over 90 s, a walk of /tmp for 40 s). Run
// begins its probe at the start, beside the checks before it in the table, and
// reads its answer when the table reaches it, so the lines are printed in the
// table's order and one slow check no longer spends the run's budget before the
// checks after it (mw-gq6.2054). The probe is held to the same limit as any
// other (CheckBudget, or the DoctorLongProbe's, and what is left of RunBudget),
// from the run's start. It is not made again after a timeout, as a later check
// that waits for its turn cannot be: a second go would cost the others what the
// first did not.
type DoctorEarlyProbe interface {
	// NotBesideCureOf names the checks whose cure changes what this probe reads:
	// such a cure waits until the probe has answered or been cut. A probe that
	// reads nothing a cure changes names none. The cures of the checks of the
	// table run one at a time in the table's order, so no cure runs beside
	// another, and only this one is left to say.
	NotBesideCureOf() []string
}

// earlyProbe is one probe begun at the start of the run.
type earlyProbe struct {
	// exclude is the checks whose cure may not run while it is under way.
	exclude []string
	// done is closed when the probe has answered or been cut.
	done chan struct{}

	verdict Verdict
	reason  string
	late    bool
}

// beginEarly starts the probe of every check of checks that asks to begin with
// the run. A probe that has ended its goroutine has written its answer before it
// closes done, so reading it after done is closed is race free.
func (d Doctor) beginEarly(ctx context.Context, checks DoctorChecks) map[string]*earlyProbe {
	var early map[string]*earlyProbe
	for _, check := range checks {
		asks, ok := check.(DoctorEarlyProbe)
		if !ok {
			continue
		}
		if early == nil {
			early = map[string]*earlyProbe{}
		}
		p := &earlyProbe{exclude: asks.NotBesideCureOf(), done: make(chan struct{})}
		early[check.Name()] = p
		go func() {
			defer close(p.done)
			p.verdict, p.reason, p.late = d.probe(ctx, check)
		}()
	}
	return early
}

// firstProbe is the answer of check's probe: the one begun at the start of the
// run when check asked for that, or the probe made now. early is whether it was
// begun early.
func (d Doctor) firstProbe(ctx context.Context, check DoctorCheck) (verdict Verdict, reason string, late, early bool) {
	if p := d.early[check.Name()]; p != nil {
		<-p.done
		return p.verdict, p.reason, p.late, true
	}
	verdict, reason, late = d.probe(ctx, check)
	return verdict, reason, late, false
}

// beforeCure waits until every early probe that names check as one whose cure
// changes what it reads has answered. A probe ends by its own limit, so the wait
// does.
func (d Doctor) beforeCure(check string) {
	for _, p := range d.early {
		for _, name := range p.exclude {
			if name == check {
				<-p.done
				break
			}
		}
	}
}
