package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/apartproc"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostload"
	"github.com/Jonathan-A-White/millwright/infrastructure/peekremote"
)

// nightlyStateDir is where the follower keeps the state of the nightly runs it
// begins apart from itself, under the state dir of the mw of this user:
// ~/.local/state/mw/<kind>.
func nightlyStateDir(home, kind string) string {
	return filepath.Join(home, ".local", "state", "mw", kind)
}

// nightlyApart is the processes the nightly kind of run is begun and waited for
// through, here and on another host: the suite's, in the state dir of the suite, and
// the timing run's, in a dir of its own (mw-gq6.1617).
func nightlyApart(self, home, kind string) *apartproc.Processes {
	p := &apartproc.Processes{Dir: nightlyStateDir(home, kind), Program: self, ReadsHandOn: true}
	if kind == application.NightlyTimingKind {
		p.Label = "the timing run of "
	}
	return p
}

// sshNightlyHosts is application.NightlyElsewhere over ssh: it asks each other
// host what room it has as a batch landing does (mw land <rig> --room), and runs mw
// suite <rig> --file or mw timing <rig> on the one with room, apart from the
// follower in the state of the run here (apartproc.Processes.BeginOn).
type sshNightlyHosts struct {
	hosts sshBatchHosts
	runs  map[string]*apartproc.Processes // kind -> the processes of that kind
}

var _ application.NightlyElsewhere = sshNightlyHosts{}

func newSSHNightlyHosts(host string, suites, timings *apartproc.Processes) sshNightlyHosts {
	return sshNightlyHosts{
		hosts: newSSHBatchHosts(host, nil),
		runs:  map[string]*apartproc.Processes{application.NightlySuiteKind: suites, application.NightlyTimingKind: timings},
	}
}

// Rooms implements application.NightlyElsewhere.
func (h sshNightlyHosts) Rooms(ctx context.Context, rig string) ([]application.BatchRoom, error) {
	return h.hosts.Rooms(ctx, rig)
}

// Run implements application.NightlyElsewhere.
func (h sshNightlyHosts) Run(ctx context.Context, host, kind, rig string) error {
	processes := h.runs[kind]
	if processes == nil {
		return fmt.Errorf("no nightly run of the kind %q to run on %s", kind, host)
	}
	reach, gaps, err := h.hosts.reach(ctx)
	if err != nil {
		return application.LeftRunning(ctx, fmt.Errorf("reading where %s is reached: %w", host, err))
	}
	argv, err := peekremote.Remote{Reach: reach, Gaps: gaps}.NightlyArgv(host, kind, rig)
	if err != nil {
		return application.LeftRunning(ctx, err)
	}
	if err := processes.BeginOn(ctx, rig, host, argv); err != nil {
		return application.LeftRunning(ctx, fmt.Errorf("beginning the nightly %s of %s on %s: %w", kind, rig, host, err))
	}
	return application.LeftRunning(ctx, processes.WaitOn(ctx, rig))
}

// AskHandOn implements application.NightlyElsewhere.
func (h sshNightlyHosts) AskHandOn(ctx context.Context, host, kind, rig string) error {
	return h.handOn(ctx, host, kind, rig, handOnAsk)
}

// DropHandOn implements application.NightlyElsewhere.
func (h sshNightlyHosts) DropHandOn(ctx context.Context, host, kind, rig string) error {
	return h.handOn(ctx, host, kind, rig, handOnDrop)
}

func (h sshNightlyHosts) handOn(ctx context.Context, host, kind, rig, word string) error {
	bounded, cancel := context.WithTimeout(ctx, landRoomLimit)
	defer cancel()
	reach, gaps, err := h.hosts.reach(bounded)
	if err != nil {
		return fmt.Errorf("reading where %s is reached: %w", host, err)
	}
	return peekremote.Remote{Reach: reach, Gaps: gaps}.NightlyHandOn(bounded, host, kind, rig, word)
}

// The kinds of run an ask to hand on is kept for, each the name of its state
// directory (nightlyStateDir): a shadow run's asks are apart from a suite's.
const shadowStateKind = "shadow"

// runHandOns is where the asks to hand on a run of kind are kept on this host.
func runHandOns(home, kind string) apartproc.HandOns {
	return apartproc.HandOns{Dir: nightlyStateDir(home, kind)}
}

// runHandOnAsk is mw suite <rig> --hand-on ask|drop (--shadow-hand-on for a shadow
// run) and mw timing <rig> --hand-on: it writes or removes, on this host, the ask
// that the run of kind of rig here hand itself on, and runs nothing.
func runHandOnAsk(ctx context.Context, command, kind, rig, word string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("finding the home directory the runs' state is kept in: %w", err)
	}
	switch word {
	case handOnAsk:
		return runHandOns(home, kind).Ask(ctx, rig)
	case handOnDrop:
		return runHandOns(home, kind).Drop(ctx, rig)
	}
	return fmt.Errorf("%s %s: --hand-on takes %s or %s, not %q", command, rig, handOnAsk, handOnDrop, word)
}

// askedHandOn is what a run of kind reads an ask to hand on from: nil unless the
// follower that began it on this host said it should (application.HandOnEnv). The
// variable is taken out of the environment, so that no test the run starts has it.
func askedHandOn(kind string) application.BatchHandOn {
	said := os.Getenv(application.HandOnEnv)
	os.Unsetenv(application.HandOnEnv)
	home, err := os.UserHomeDir()
	if said != application.HandOnRead || err != nil {
		return nil
	}
	return runHandOns(home, kind)
}

// nightlyPlace is where the home's nightly kind of run is made: on the home, or,
// while the home is busy (its load at its cores, its gate lock held, or gates queued for it)
// and another host has room, on that host (mw-gq6.1617).
func nightlyPlace(host, dir string, out io.Writer) (application.NightlyPlace, error) {
	self, err := os.Executable()
	if err != nil {
		return application.NightlyPlace{}, fmt.Errorf("finding the mw binary to run the nightly runs with: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return application.NightlyPlace{}, fmt.Errorf("finding the home directory to keep the nightly runs' state in: %w", err)
	}
	return application.NightlyPlace{
		Elsewhere: newSSHNightlyHosts(host,
			nightlyApart(self, home, application.NightlySuiteKind), nightlyApart(self, home, application.NightlyTimingKind)),
		Load:       hostload.Proc{}, // the load alone: no swap is sampled for a look at the home
		GateHolder: hostGateHolder(),
		GateQueue:  hostGateQueue(), // gates queued for the lock make the home busy too (mw-gq6.1921)
		Host:       host,
		// The runs the home makes itself read the follower's ask to hand on, in the
		// state dir they are begun in (mw-gq6.2170).
		HomeHandOns: map[string]application.BatchHandOn{
			application.NightlySuiteKind:  runHandOns(home, application.NightlySuiteKind),
			application.NightlyTimingKind: runHandOns(home, application.NightlyTimingKind),
			application.NightlyShadowKind: runHandOns(home, shadowStateKind),
		},
		Notes: mwGateway(dir, host),
		Out:   out,
	}, nil
}
