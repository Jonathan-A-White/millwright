package eventlog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Jonathan-A-White/millwright/application"
)

// GristWatchFile is where the follower keeps how far its grist watch has read
// the postern index, by its name in the log's directory.
const GristWatchFile = "grist-watch.json"

// GristWatchCursor keeps the grist watch's place in GristWatchFile beside the
// log.
type GristWatchCursor struct {
	Path string
}

var _ application.GristWatchCursor = (*GristWatchCursor)(nil)

// NewGristWatchCursor is the place kept beside the log in the file logPath.
func NewGristWatchCursor(logPath string) *GristWatchCursor {
	return &GristWatchCursor{Path: filepath.Join(filepath.Dir(logPath), GristWatchFile)}
}

type gristWatchPlace struct {
	Seq int64 `json:"seq"`
}

// Load implements application.GristWatchCursor; no file is no place.
func (c *GristWatchCursor) Load(context.Context) (int64, bool, error) {
	data, err := os.ReadFile(c.Path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	var place gristWatchPlace
	if err := json.Unmarshal(data, &place); err != nil {
		return 0, false, fmt.Errorf("reading the grist watch's place %s: %w", c.Path, err)
	}
	return place.Seq, true, nil
}

// Save implements application.GristWatchCursor, replacing the file whole.
func (c *GristWatchCursor) Save(_ context.Context, seq int64) error {
	data, err := json.Marshal(gristWatchPlace{Seq: seq})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.Path), 0o700); err != nil {
		return err
	}
	return writeSynced(c.Path, data)
}
