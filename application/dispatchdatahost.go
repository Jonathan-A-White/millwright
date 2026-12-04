package application

import (
	"context"
	"fmt"
	"strings"
)

// DataHostGate is the name of the gate (DispatchGates) at which a host that holds
// none of a rig's data passes over a story whose files key names it.
const DataHostGate = "data-host"

// dataHostWhy says why a story is not started on this host because the host
// holds none of the rig's data, or "" when it is not held: the rig's file names
// data_hosts and data_files, this host is none of the hosts, and the story's
// files key covers one of the files (mw-gq6.1834). A rig whose file cannot be
// read holds nothing back, the way a rig that names no data does.
func (d Dispatch) dataHostWhy(ctx context.Context, rig, files string) string {
	if d.Rules == nil || files == "" {
		return ""
	}
	required, err := d.Rules.EpicRequirements(ctx, rig)
	if err != nil || !required.NeedsDataHost(d.Host, files) {
		return ""
	}
	return fmt.Sprintf("its files key names data of the rig %s that only some hosts hold, and %s is not one: it needs a data host: %s (data_hosts in the rig's file)",
		rig, d.Host, strings.Join(required.DataHosts, ", "))
}
