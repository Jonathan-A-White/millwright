package apartproc

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/Jonathan-A-White/millwright/application"
)

// HandOnFile is the file in a rig's landing state (Dir/<rig>) whose being there
// is the follower's ask that the landing hand its batch on (mw-gq6.1917).
const HandOnFile = "hand-on"

// HandOns is application.BatchHandOn over the landings' state directory: the
// follower writes Dir/<rig>/hand-on, and mw land on the same host reads it.
type HandOns struct {
	Dir string
}

var _ application.BatchHandOn = HandOns{}

func (h HandOns) path(rig string) string { return filepath.Join(h.Dir, rig, HandOnFile) }

// Ask implements application.BatchHandOn.
func (h HandOns) Ask(_ context.Context, rig string) error {
	if err := os.MkdirAll(filepath.Join(h.Dir, rig), 0o755); err != nil {
		return err
	}
	return os.WriteFile(h.path(rig), []byte("hand the batch on to a host with room\n"), 0o644)
}

// Asked implements application.BatchHandOn.
func (h HandOns) Asked(_ context.Context, rig string) bool {
	_, err := os.Stat(h.path(rig))
	return err == nil
}

// Drop implements application.BatchHandOn.
func (h HandOns) Drop(_ context.Context, rig string) error {
	if err := os.Remove(h.path(rig)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
