package application

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// PourLeft is a pour that failed, with what the try left in the tracker: bd can
// time out after the beads are made (mw-gq6.1568). Its words are the failure's
// own.
type PourLeft struct {
	Err error
	// Beads are the root ids of the molecules the try made; none when it left
	// none, or when Unread says they could not be read.
	Beads  []string
	Unread error
}

func (e *PourLeft) Error() string { return e.Err.Error() }

// Unwrap is the pour's own failure.
func (e *PourLeft) Unwrap() error { return e.Err }

// PourTries and PourWait are how many times a pour is tried, and how long the
// pause between the tries is, when the database timed out or dropped the
// connection (mw-gq6.386): a Dolt server under load answers slowly, not never.
const (
	PourTries = 3
	PourWait  = 15 * time.Second
)

// transientPourFault says whether a pour failed because the database was slow or
// out of reach, which the next try may find otherwise, rather than for a reason
// that will be the same again. The Gateway's error holds the whole command line,
// so the story's title is taken out before the words of a fault are looked for
// (mw-gq6.2381).
func transientPourFault(err error, title string) bool {
	said := strings.ReplaceAll(err.Error(), title, "")
	for _, mark := range []string{"i/o timeout", "invalid connection", "Dolt server unreachable"} {
		if strings.Contains(said, mark) {
			return true
		}
	}
	// The Gateway has had its own short tries of a commit conflict by now; the
	// database is busy, which the next try here may find otherwise. The fault's
	// short name is read and not the whole error, which holds the story's title.
	fault, faulted := Faulted(err)
	return faulted && CommitConflict(fault.Why)
}

// pourWaitingForTheDatabase pours the formula, and pours it again after PourWait
// while what stops it is the database being slow or out of reach, up to PourTries
// tries. A refusal (PourRefused) and every other failure come back at once. When
// the last try fails too the error says the tries, this host's load and what the
// tries left behind (PourLeft); when a later try works after one that left beads,
// one comment on the story names them.
func (d Dispatch) pourWaitingForTheDatabase(ctx context.Context, formula, id, title string, bug bool) (Molecule, error) {
	var left leftBehind
	for try := 1; ; try++ {
		molecule, err := d.Tracker.PourFormula(ctx, formula, id, title, bug)
		if err == nil {
			d.tellLeftBehind(ctx, formula, id, left)
			return molecule, nil
		}
		left.add(err)
		if !transientPourFault(err, title) {
			if left.something() {
				err = fmt.Errorf("%w (%s)", err, left.said())
			}
			return molecule, err
		}
		if try >= PourTries {
			return molecule, fmt.Errorf("%w (%d tries, %s apart, all timed out or lost the connection; %s; %s)",
				err, try, PourWait, d.loadSaid(ctx), left.said())
		}
		d.print(fmt.Sprintf("  pour of %s failed (%v); trying again in %s\n", id, err, PourWait))
		wait := d.Wait
		if wait == nil {
			wait = waitFor
		}
		if werr := wait(ctx, PourWait); werr != nil {
			return molecule, fmt.Errorf("%w (and the wait to pour again was cut short: %v; %s)", err, werr, left.said())
		}
	}
}

// tellLeftBehind writes the one comment that names what the failed tries of a
// pour that then worked left behind, when they left something.
func (d Dispatch) tellLeftBehind(ctx context.Context, formula, id string, left leftBehind) {
	if !left.something() {
		return
	}
	said := fmt.Sprintf("mw dispatch on %s poured the formula %s after tries that failed: %s.", d.Host, formula, left.said())
	if err := d.Tracker.CommentOnStory(ctx, id, said); err != nil {
		d.print(fmt.Sprintf("  %s (and that could not be written on the story: %v)\n", said, err))
	}
}

// leftBehind is what the failed tries of one pour left in the tracker.
type leftBehind struct {
	beads  []string
	unread error
	told   bool // a failure said what it left
}

func (l *leftBehind) add(err error) {
	var left *PourLeft
	if !errors.As(err, &left) {
		return
	}
	l.told = true
	if left.Unread != nil {
		l.unread = left.Unread
	}
	for _, bead := range left.Beads {
		if !slices.Contains(l.beads, bead) {
			l.beads = append(l.beads, bead)
		}
	}
}

// something says whether there is a bead to name, or one that may be there.
func (l leftBehind) something() bool { return len(l.beads) > 0 || l.unread != nil }

func (l leftBehind) said() string {
	if !l.told {
		return "a try that timed out may have made beads before it failed, which are left behind and not recorded on the story"
	}
	var said []string
	if len(l.beads) > 0 {
		said = append(said, "left behind and not recorded on the story: "+strings.Join(l.beads, ", ")+" (each with its steps)")
	}
	if l.unread != nil {
		said = append(said, fmt.Sprintf("what a failed try left behind could not be read (%v)", l.unread))
	}
	if len(said) == 0 {
		return "the failed tries left no beads behind"
	}
	return strings.Join(said, "; ")
}

// loadSaid is this host's load as a comment says it, or that it is unknown.
func (d Dispatch) loadSaid(ctx context.Context) string {
	if d.Load != nil {
		if reading, err := d.Load.Load(ctx); err == nil && reading.Cores > 0 {
			return fmt.Sprintf("load %.1f on %d cores at %s", reading.Load, reading.Cores, d.Host)
		}
	}
	return "home load unknown"
}
