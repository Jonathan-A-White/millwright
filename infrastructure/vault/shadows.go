package vault

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/Jonathan-A-White/millwright/application"
)

var _ application.ShadowRecords = (*Vault)(nil)

// AppendShadow implements application.ShadowRecords: one line on the end of the
// metrics file, as a batch's is.
func (v *Vault) AppendShadow(_ context.Context, record application.ShadowRecord) error {
	return v.appendMetricLine(record)
}

// Shadows implements application.ShadowRecords: the lines of the shadow runs as
// the file holds them; none and no error when it is not there. Any other line is
// skipped.
func (v *Vault) Shadows(context.Context) ([]application.ShadowRecord, error) {
	file, err := os.Open(v.SnapshotsPath())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading the shadow runs' lines: %w", err)
	}
	defer file.Close()
	var kept []application.ShadowRecord
	lines := bufio.NewScanner(file)
	lines.Buffer(make([]byte, 0, 64*1024), snapshotsLines)
	for lines.Scan() {
		var one application.ShadowRecord
		if json.Unmarshal(lines.Bytes(), &one) != nil || one.Rig == "" {
			continue
		}
		switch one.Kind {
		case application.ShadowKind, application.ShadowToldKind, application.ShadowClearKind:
			kept = append(kept, one)
		}
	}
	if err := lines.Err(); err != nil {
		return nil, fmt.Errorf("reading the shadow runs' lines: %w", err)
	}
	return kept, nil
}
