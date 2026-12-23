package apartproc

import (
	"context"
	"fmt"

	"github.com/Jonathan-A-White/millwright/application"
)

// EpicLevels are the follower's levels of the epic branches (mw-svhwiaj.12), each
// `Program epic level <epic> --rig <rig>` in a process apart from the follower, its
// state in Dir/<rig>-<epic>. Its fields are those of Processes.
type EpicLevels Processes

// Run makes the level of epic's branch in rig, or finds the one begun earlier, and
// waits for it. A ctx that ends stops the wait and not the level.
func (l *EpicLevels) Run(ctx context.Context, rig, epic string) error {
	name, what := rig+"-"+epic, fmt.Sprintf("the level of epic/%s in %s", epic, rig)
	a := (*Processes)(l).apart()
	if err := a.begin(ctx, name, what, l.Program, "epic", "level", epic, "--rig", rig); err != nil {
		return application.LeftRunning(ctx, fmt.Errorf("beginning %s: %w", what, err))
	}
	return application.LeftRunning(ctx, a.wait(ctx, name, what, "did not bring it level"))
}
