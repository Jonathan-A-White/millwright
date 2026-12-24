package apartproc

import (
	"context"
	"fmt"
	"strconv"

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
	return s.run(ctx, rig, batch, "", s.Program, "suite", rig, "--shadow", strconv.Itoa(batch))
}

// RunOn is Run on another host, by remote, the ssh command that makes it there.
func (s *Shadows) RunOn(ctx context.Context, rig string, batch int, host string, remote []string) error {
	return s.run(ctx, rig, batch, " on "+host, remote...)
}

func (s *Shadows) run(ctx context.Context, rig string, batch int, where string, args ...string) error {
	name, what := s.names(rig, batch)
	a := (*Processes)(s).apart()
	if err := a.begin(ctx, name, what+where, args...); err != nil {
		return application.LeftRunning(ctx, fmt.Errorf("beginning %s: %w", what+where, err))
	}
	err := a.wait(ctx, name, what+where, "kept no comparison")
	return application.LeftRunning(ctx, a.handedOn(ctx, name, err))
}
