package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/apartproc"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostload"
)

// batchLandSpringJob is the job that runs `mw land <rig>` on each of this
// host's rigs whose queue is due, on the home only (plans/0117, Land Rush 4):
// a rig that lands in batches when it has batch_min queued and the oldest has
// waited batch_every, or batch_max queued; a rig flipped back to landing =
// each with stories still queued, one story at a time (`mw land <rig> --one`)
// until none remains. Each is a process of this binary of its own, apart from
// the follower (in a systemd scope where there is one): a follower restarted
// after a landing of the factory rig leaves a landing running, and the one that
// comes back waits for it and tells its real outcome (mw-gq6.470). Its output
// goes to a log beside its state, under ~/.local/state/mw/land.
func batchLandSpringJob(host string, out io.Writer) (application.SpringJob, error) {
	dir, err := config.Vault()
	if err != nil {
		return application.SpringJob{}, err
	}
	rigs, err := config.Rigs()
	if err != nil {
		return application.SpringJob{}, err
	}
	self, err := os.Executable()
	if err != nil {
		return application.SpringJob{}, fmt.Errorf("finding the mw binary to land with: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return application.SpringJob{}, fmt.Errorf("finding the home directory to keep the landings' state in: %w", err)
	}
	landed := landStateDir(home)
	detached := batchLandApart(self, landed, "")
	landings := &application.BatchLandings{
		Rigs:     rigs,
		ReadRigs: config.Rigs, // each pass: a rig added while the follower runs is landed (mw-gq6.748)
		Rules:    mwVault(dir, host),
		Tracker:  mwGateway(dir, host),
		Home: func(ctx context.Context) (bool, error) {
			return application.IsHome(ctx, mwVault(dir, host), host)
		},
		Land:       detached.Land,
		LandScoped: detached.LandScoped, // a held batch's stories land again in parts (mw-6ww.119.11.1.2)
		Pending:    detached.Pending,
		Notes:      mwGateway(dir, host),
		Host:       host,
		// The batch lines: a batch held red together lands in parts next
		// (mw-gq6.1246, mw-6ww.119.11.1.2).
		History: mwVault(dir, host),
		// A rig whose last batch was held on main's own red is not landed again
		// until main's head on the origin moves (mw-gq6.1704).
		MainHead: rigMainHead,
		// A due batch the home would wait for (its load at its cores, or its gate
		// lock held by another rig's gate) is landed on another host with room, over
		// ssh (mw-gq6.1616).
		Elsewhere:  newSSHBatchHosts(host, &apartproc.Landings{Dir: landed, Program: self}),
		Load:       hostload.Proc{}, // the load alone: no swap is sampled for a look at the home
		GateHolder: hostGateHolder(),
		GateQueue:  hostGateQueue(), // gates queued for the lock make the home busy too (mw-gq6.1915)
		// A landing here still waiting for the gate lock is handed on when a host
		// frees while it waits (mw-gq6.1917): mw land reads the ask in landed.
		HandOn: apartproc.HandOns{Dir: landed},
		Out:    out, // where an ask to hand on that could not be made is said (mw-gq6.2149)
	}
	return landings.Job(), nil
}

// batchLandApart is how the job runs `mw land <rig>` with the binary self:
// apart from the follower, its state in stateDir, in a scope of scope's making
// (empty: systemd-run, where there is a user manager).
func batchLandApart(self, stateDir, scope string) application.DetachedLand {
	return application.DetachedLand{Processes: &apartproc.Landings{Dir: stateDir, Program: self, Scope: scope}}
}

// rigMainHead is main's head on the origin of a rig of this host: what the
// follower waits on for a rig held on main's red, and what mw status says it
// waits for (mw-gq6.1704, mw-gq6.1959).
func rigMainHead(ctx context.Context, rig, branch string) (string, error) {
	current, err := config.Rigs()
	if err != nil {
		return "", err
	}
	rigDir, ok := current[rig]
	if !ok {
		return "", fmt.Errorf("%s is not a rig of this host", rig)
	}
	return originHead(ctx, rigDir, branch)
}
