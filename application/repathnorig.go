package application

import (
	"context"
	"fmt"

	"github.com/Jonathan-A-White/millwright/domain"
)

// noRigGate is the name of the gate (DispatchGates) at which a host passes a
// ready story over because its rig is not under [rigs] in the host's config file.
const noRigGate = "rig-not-checked-out"

// hostsWithNoRig reads every host's passed note for the stories it passed at the
// rig-not-checked-out gate: host to the set of story ids (mw-gq6.1777).
func (d Dispatch) hostsWithNoRig(ctx context.Context, report *DispatchReport) map[string]map[string]bool {
	return d.hostsThatPassedAt(ctx, noRigGate, "which hosts lack a rig", report)
}

// noRigWhy is why a story pinned to host is moved to host=auto because the rig is
// not checked out there, or empty when it is not: host noted that it passed the
// story over at the rig-not-checked-out gate, and this host passes the gates the
// story would meet here (the rig being checked out here is one of them).
func (d Dispatch) noRigWhy(ctx context.Context, host string, detail StoryDetail, path domain.Path, none map[string]map[string]bool, noRoom string, network *NetworkReading, report *DispatchReport) string {
	if !none[host][detail.Story.ID] {
		return ""
	}
	if d.cannotTakeInstead(ctx, host, detail, path, noRoom, network, report) != "" {
		return ""
	}
	return fmt.Sprintf("the rig %s is not checked out on %s (not under [rigs] in its config file), while %s has it", path.Rig, host, d.Host)
}
