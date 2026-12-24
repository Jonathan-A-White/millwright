package peekremote

import (
	"encoding/json"
	"strconv"

	"github.com/Jonathan-A-White/millwright/application"
)

// ShadowArgv is the command that makes the shadow run of batch of rig on host over
// its ssh line. The batch's line goes with it, for the host's vault may not have it
// yet: a landing is minutes old when it is checked.
func (r Remote) ShadowArgv(host, rig string, batch application.BatchMetric) ([]string, error) {
	line, err := json.Marshal(batch)
	if err != nil {
		return nil, err
	}
	return r.argv(host, readsHandOn+"mw suite "+quote(rig)+" --shadow "+strconv.Itoa(batch.Batch)+" --shadow-line "+quote(string(line)))
}
