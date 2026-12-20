package blockedmark

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
)

func TestNothingWrittenReadsAsNoMark(t *testing.T) {
	marker := New(filepath.Join(t.TempDir(), "state"), "m")
	if _, held, err := marker.Read(context.Background()); err != nil || held {
		t.Fatalf("expected no mark, got held=%v err=%v", held, err)
	}
}

func TestAMarkIsReadBackAndClearedAndAClearOfNoneIsNoError(t *testing.T) {
	marker := New(filepath.Join(t.TempDir(), "state"), "m")
	at := time.Date(2026, 12, 20, 14, 52, 40, 0, time.UTC)
	for _, want := range []application.VaultBlockedMark{{Since: at}, {Since: at, Checked: true}} {
		if err := marker.Write(context.Background(), want); err != nil {
			t.Fatalf("writing: %v", err)
		}
		got, held, err := marker.Read(context.Background())
		if err != nil || !held || !got.Since.Equal(want.Since) || got.Checked != want.Checked {
			t.Fatalf("expected %+v, got %+v held=%v err=%v", want, got, held, err)
		}
	}
	if err := marker.Clear(context.Background()); err != nil {
		t.Fatalf("clearing: %v", err)
	}
	if _, held, _ := marker.Read(context.Background()); held {
		t.Fatal("expected the mark to be gone")
	}
	if err := marker.Clear(context.Background()); err != nil {
		t.Fatalf("expected clearing no mark to be no error, got %v", err)
	}
}

func TestAMarkThatCannotBeParsedReadsAsNone(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "m"), []byte("since yesterday\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, held, err := New(dir, "m").Read(context.Background()); err != nil || held {
		t.Fatalf("expected no mark, got held=%v err=%v", held, err)
	}
}
