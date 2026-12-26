package main

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
)

// mw-gq6.2264: mw land and mw next set a nil concrete pointer on a stamp queue
// that could not be placed, so Next.Stamps was not nil and the landing would
// call into it. Both take their Stamps from landingStamps.
func TestAStampQueueThatCannotBePlacedQueuesNothing(t *testing.T) {
	for command, what := range map[string]string{"mw land": "batch", "mw next": "landing"} {
		t.Run(command, func(t *testing.T) {
			writeTesterConfig(t, "")
			t.Setenv(config.StampsDirEnv, "not/a/full/path")
			var stderr bytes.Buffer

			next := application.Next{Stamps: landingStamps(&stderr, what)}

			// The landing queues a stamp only where Stamps is not nil.
			if next.Stamps != nil {
				t.Errorf("expected no stamp queue at all, got %#v", next.Stamps)
			}
			want := "chain stamp: not queued for this " + what
			if !strings.Contains(stderr.String(), want) || !strings.Contains(stderr.String(), "not/a/full/path") {
				t.Errorf("expected it said as %q, got %q", want, stderr.String())
			}
			if command == "mw land" {
				batch := batchLandFor(next, mwVault(t.TempDir(), "laptop"), false, application.LandScope{}, io.Discard)
				if batch.Next.Stamps != nil {
					t.Errorf("expected the batch lander to have no stamp queue, got %#v", batch.Next.Stamps)
				}
			}
		})
	}
}

// A stamp queue that can be placed is the one a landing queues into.
func TestAStampQueueThatCanBePlacedIsTheLandingsOwn(t *testing.T) {
	writeTesterConfig(t, "")
	t.Setenv(config.StampsDirEnv, t.TempDir())
	var stderr bytes.Buffer

	if got := landingStamps(&stderr, "landing"); got == nil {
		t.Error("expected a stamp queue")
	}
	if stderr.Len() != 0 {
		t.Errorf("expected nothing said, got %q", stderr.String())
	}
}
