package eventlog

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestGristWatchCursorKeepsItsPlaceBesideTheLog(t *testing.T) {
	dir := t.TempDir()
	cursor := NewGristWatchCursor(filepath.Join(dir, "events.jsonl"))
	if _, kept, err := cursor.Load(context.Background()); err != nil || kept {
		t.Fatalf("no file gave kept=%v err=%v, want neither", kept, err)
	}
	if err := cursor.Save(context.Background(), 760000); err != nil {
		t.Fatal(err)
	}
	seq, kept, err := NewGristWatchCursor(filepath.Join(dir, "events.jsonl")).Load(context.Background())
	if err != nil || !kept || seq != 760000 {
		t.Fatalf("loaded %d, %v, %v; want 760000, true, nil", seq, kept, err)
	}
	if err := os.WriteFile(filepath.Join(dir, GristWatchFile), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, kept, err := cursor.Load(context.Background()); err == nil || kept {
		t.Fatalf("a garbled file gave kept=%v err=%v, want an error", kept, err)
	}
}
