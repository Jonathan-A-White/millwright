package rig

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// SilenceCeiling is the longest a rig's command line run as its tests may write
// nothing before its process group is ended (mw-gq6.2329): a test runner, linter
// or build that hangs would otherwise hold the host's gate lock for ever. It is
// silence, not total time, so a long suite that goes on printing is never cut,
// and what the host gave way is no part of it (WithGaveWay).
//
// The run logs keep no time per line, so they bound a passing silence only by
// how long things took. go test prints nothing of a package until it ends, and
// millwright's infrastructure/beads passed in 1056s (17m36s) in a gate log of
// mw-gq6.1302; the longest passing part of Postern's gate took 1077s. Lampas
// parts have passed after 3243s, printing as they go, with the longest silence
// inside one not known. 30 minutes is past the two figures and past the 20
// minutes millwright's Makefile gives a go test package, so go's own report of
// a hung package is printed before this ends it.
const SilenceCeiling = 30 * time.Minute

// ownTime is how much of the time since from was a command's own: less what its
// host gave way since, for the give-way stopped the command and it could neither
// run nor write (mw-gq6.2338). Nil spans, and a record that cannot be read, count
// all of it.
func ownTime(ctx context.Context, spans application.GiveWaySpans, from time.Time) time.Duration {
	since := time.Since(from)
	if spans == nil || since <= 0 {
		return since
	}
	return since - min(spans.GaveWayBetween(ctx, from, from.Add(since)), since)
}

// lookAfter is how long until a bound of limit, spent of it, is looked at again:
// what is left, and never less than a hundredth of the limit, so a host that
// still gives way, where no more is spent, is not asked over and over.
func lookAfter(limit, spent time.Duration) time.Duration {
	return max(limit-spent, limit/100)
}

// silenceWatch is the writer a command's output is copied to as it comes
// (application.WithRunProgress): it ends the command once ceiling has gone by
// with nothing written, and passes what is written on to next.
type silenceWatch struct {
	ceiling time.Duration
	// parent is the context the command would run under without the watch: one
	// that is already done ended the command, and the silence did not.
	parent context.Context
	end    context.CancelFunc
	next   io.Writer
	// gaveWay is the host's give-way record, nil for none.
	gaveWay application.GiveWaySpans

	mu      sync.Mutex
	last    time.Time
	timer   *time.Timer
	stopped bool
	// silent is how long the command had written nothing when it was ended, not
	// counting what its host gave way, zero while it has not been.
	silent time.Duration
}

func (s *silenceWatch) Write(p []byte) (int, error) {
	s.mu.Lock()
	s.last = time.Now()
	s.mu.Unlock()
	if s.next != nil {
		_, _ = s.next.Write(p)
	}
	return len(p), nil
}

// look ends the command if it has been silent for the ceiling, and else looks
// again when it could next have been.
func (s *silenceWatch) look() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || s.parent.Err() != nil {
		return
	}
	// The record is read only once the clock says the ceiling has passed.
	idle := time.Since(s.last)
	if idle >= s.ceiling {
		idle = ownTime(s.parent, s.gaveWay, s.last)
	}
	if idle < s.ceiling {
		s.timer.Reset(lookAfter(s.ceiling, idle))
		return
	}
	s.silent = idle
	s.end()
}

// endedWhenSilent runs run, which runs the command line, under a context that is
// cancelled once nothing has been written for ceiling. silenced says the silence
// is what ended it, and the output then ends with a line that says so. What the
// host gave way, as gaveWay says it (nil for none), is no part of the silence.
func endedWhenSilent(ctx context.Context, ceiling time.Duration, gaveWay application.GiveWaySpans, command string, run func(context.Context) (string, error)) (output string, silenced bool, err error) {
	limited, cancel := context.WithCancel(ctx)
	defer cancel()
	watch := &silenceWatch{ceiling: ceiling, gaveWay: gaveWay, parent: ctx, end: cancel, next: application.RunProgressOf(ctx), last: time.Now()}
	watch.mu.Lock()
	watch.timer = time.AfterFunc(ceiling, watch.look)
	watch.mu.Unlock()

	output, err = run(application.WithRunProgress(limited, watch))

	watch.mu.Lock()
	watch.stopped = true
	watch.timer.Stop()
	silent := watch.silent
	watch.mu.Unlock()
	// A command that ended well before it could be told to stop has passed.
	if silent == 0 || err == nil {
		return output, false, err
	}

	at := strings.Join(strings.Fields(application.RecentLines(output, 3)), " ")
	if at == "" {
		at = "nothing printed"
	}
	line := fmt.Sprintf("mw: `%s` had written nothing for %s, past the ceiling of %s, so its process group was ended (the last it printed: %s)\n",
		command, silent.Round(time.Second), ceiling, at)
	if output != "" && !strings.HasSuffix(output, "\n") {
		output += "\n"
	}
	if watch.next != nil {
		_, _ = io.WriteString(watch.next, line)
	}
	_, _ = io.WriteString(os.Stderr, line)
	return output + line, true, err
}

// runGuarded is runInstalling for a command line a rig's tests are run by, which
// is also ended when it has written nothing for the ceiling (endedWhenSilent).
func (c *Checks) runGuarded(ctx context.Context, command, dir string, env []string) (output string, silenced bool, err error) {
	return endedWhenSilent(ctx, c.silenceCeiling, c.gaveWay, command, func(ctx context.Context) (string, error) {
		return runInstalling(ctx, c.installBound, c.gaveWay, c.shell, command, dir, c.nice, env)
	})
}
