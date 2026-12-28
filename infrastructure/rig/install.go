package rig

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

// InstallBound is the most one run of an `npm ci` or `npm install` may take
// before its process group is ended and it is run once more (mw-gq6.2322). The
// slowest install in the factory's run logs was printed by npm as 3m (924
// packages with a git dependency to prepare, Postern's, on a loaded host; npm
// rounds to the minute, so up to 3m30s), and most take under a minute: this is
// near three times the slowest. Past it, the npm is hung, as the one of the
// desktop on 2026-12-27 was for 19 minutes, and not slow.
const InstallBound = 10 * time.Minute

// installStepFD is the descriptor a command line says the start and the end of
// its install steps on (installShim).
const installStepFD = 9

// installShim is put before a command line that names npm: it has the line's own
// shell say on installStepFD when an `npm ci` or `npm install` of it begins and
// ends, so that the step alone is timed however the line is written (after a cd,
// with an assignment before it, `|| exit 1` after it). It is one line, so that
// the shell's line numbers are the rig's own. No command it runs is given the
// descriptor.
const installShim = `npm() { case "${1-}" in ci|install) echo "start $*" >&9; command npm "$@" 9>&-; set -- "$?"; echo end >&9; return "$1";; *) command npm "$@" 9>&-;; esac; }; `

// overBound runs one try of an install step, or of a line holding some: what it
// printed, how it ended, and the step that was ended for being over its bound,
// empty when none was.
type overBound func(context.Context) (output string, hung string, err error)

// boundedInstalls runs try, and once more when a step of it was ended at bound;
// a step over the bound a second time is an application.InstallHungError. Each
// time a step is ended a line says so, in the output and on say.
func boundedInstalls(ctx context.Context, bound time.Duration, say io.Writer, try overBound) (string, error) {
	var kept strings.Builder
	over := map[string]bool{}
	for {
		output, hung, err := try(ctx)
		kept.WriteString(output)
		if hung == "" {
			return kept.String(), err
		}
		at := strings.Join(strings.Fields(application.RecentLines(output, 3)), " ")
		next := "running it once more"
		if over[hung] {
			next = "it was run once more already, so it is given up"
		}
		if at == "" {
			at = "nothing printed"
		}
		line := fmt.Sprintf("mw: `%s` was still running at %s, having run for %s, so its process group was ended (it was at: %s); %s\n",
			hung, time.Now().UTC().Format("15:04:05Z"), bound, at, next)
		if kept.Len() > 0 && !strings.HasSuffix(kept.String(), "\n") {
			kept.WriteString("\n")
		}
		kept.WriteString(line)
		if progress := application.RunProgressOf(ctx); progress != nil {
			_, _ = io.WriteString(progress, line)
		}
		_, _ = io.WriteString(say, line)
		if over[hung] {
			return kept.String(), &application.InstallHungError{Step: hung, Bound: bound, At: at}
		}
		over[hung] = true
	}
}

// runInstalling is runLine for a command line whose `npm ci` and `npm install`
// steps are each given at most bound: one over it has the line's process group
// ended, and the line is run once more, so that the step is. What the host gave
// way, as gaveWay says it (nil for none), is no part of a step's time.
func runInstalling(ctx context.Context, bound time.Duration, gaveWay application.GiveWaySpans, shell, command, dir string, nice int, env []string) (string, error) {
	if !strings.Contains(command, "npm") {
		return runLine(ctx, shell, command, dir, nice, env)
	}
	return boundedInstalls(ctx, bound, os.Stderr, func(ctx context.Context) (string, string, error) {
		return runWatched(ctx, bound, gaveWay, shell, command, dir, nice, env)
	})
}

// runWatched is one run of command by runLine, ended when an install step of it
// has run for bound.
func runWatched(ctx context.Context, bound time.Duration, gaveWay application.GiveWaySpans, shell, command, dir string, nice int, env []string) (output, hung string, err error) {
	read, write, err := os.Pipe()
	if err != nil {
		return "", "", err
	}
	defer read.Close()
	limited, cancel := context.WithCancel(ctx)
	defer cancel()

	var mu sync.Mutex
	var expired string
	heard := make(chan struct{})
	go func() {
		defer close(heard)
		// step counts what has been heard, so that a look at a step that has
		// ended ends nothing. It and timer are under mu.
		var step int
		var timer *time.Timer
		stop := func() {
			mu.Lock()
			defer mu.Unlock()
			step++
			if timer != nil {
				timer.Stop()
			}
		}
		defer stop()
		watch := func(args string) {
			mu.Lock()
			defer mu.Unlock()
			this, began := step, time.Now()
			var look func()
			look = func() {
				mu.Lock()
				defer mu.Unlock()
				if step != this {
					return
				}
				if ran := ownTime(ctx, gaveWay, began); ran < bound {
					timer = time.AfterFunc(lookAfter(bound, ran), look)
					return
				}
				expired = "npm " + args
				cancel()
			}
			timer = time.AfterFunc(bound, look)
		}
		said := bufio.NewScanner(read)
		for said.Scan() {
			stop()
			if args, ok := strings.CutPrefix(said.Text(), "start "); ok {
				watch(args)
			}
		}
	}()

	// Descriptor 3 is the first of the extra files, so those before the one the
	// steps are said on are left closed.
	files := make([]*os.File, installStepFD-2)
	files[installStepFD-3] = write
	output, err = runLine(limited, shell, installShim+command, dir, nice, env, files...)
	write.Close()
	// What left the line's group and kept the descriptor is not waited for.
	select {
	case <-heard:
	case <-time.After(killGrace):
		read.Close()
		<-heard
	}

	mu.Lock()
	defer mu.Unlock()
	if err != nil && ctx.Err() == nil {
		return output, expired, err
	}
	return output, "", err
}
