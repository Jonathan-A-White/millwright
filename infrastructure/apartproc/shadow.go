package apartproc

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/Jonathan-A-White/millwright/application"
)

// Shadows are the shadow runs of landed batches (mw-svhwiaj.5), each `Program
// suite <rig> --shadow <batch>` in a process apart from the follower, its state in
// Dir/<rig>-<batch>: a run found still going, or ended with no follower told, is
// that batch's and no other's. Its fields are those of Processes.
type Shadows Processes

func (s *Shadows) names(rig string, batch int) (name, what string) {
	return rig + "-" + strconv.Itoa(batch), fmt.Sprintf("the shadow run of batch %d of %s", batch, rig)
}

// Run makes the run of batch on this host, or finds the one begun earlier, and
// waits for it. A ctx that ends stops the wait and not the run.
func (s *Shadows) Run(ctx context.Context, rig string, batch int) error {
	return s.run(ctx, rig, batch, "", (*Processes)(s).command(s.Program, "suite", rig, "--shadow", strconv.Itoa(batch))...)
}

// RunOn is Run on another host, by remote, the ssh command that makes it there.
func (s *Shadows) RunOn(ctx context.Context, rig string, batch int, host string, remote []string) error {
	return s.run(ctx, rig, batch, " on "+host, remote...)
}

// Running says which batch of rig has a run still going here, begun by this
// follower or an earlier one: the lowest of them, if there are more than one. A
// run whose process is gone does not count (mw-svhwiaj.36).
func (s *Shadows) Running(_ context.Context, rig string) (batch int, running bool, err error) {
	a := (*Processes)(s).apart()
	entries, err := os.ReadDir(a.Dir)
	if os.IsNotExist(err) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	for _, e := range entries {
		number, mine := strings.CutPrefix(e.Name(), rig+"-")
		n, err := strconv.Atoi(number)
		if !mine || err != nil || running && n >= batch {
			continue
		}
		if going, _ := a.running(a.dir(e.Name())); going {
			batch, running = n, true
		}
	}
	return batch, running, nil
}

// Await waits for the run of batch begun earlier, on this host or another, and
// begins none. A ctx that ends stops the wait and not the run.
func (s *Shadows) Await(ctx context.Context, rig string, batch int) error {
	name, what := s.names(rig, batch)
	return s.told(ctx, name, what)
}

func (s *Shadows) told(ctx context.Context, name, what string) error {
	a := (*Processes)(s).apart()
	err := a.wait(ctx, name, what, "kept no comparison")
	return application.LeftRunning(ctx, a.handedOn(ctx, name, err))
}

func (s *Shadows) run(ctx context.Context, rig string, batch int, where string, args ...string) error {
	name, what := s.names(rig, batch)
	a := (*Processes)(s).apart()
	if err := a.begin(ctx, name, what+where, args...); err != nil {
		return application.LeftRunning(ctx, fmt.Errorf("beginning %s: %w", what+where, err))
	}
	return s.told(ctx, name, what+where)
}
