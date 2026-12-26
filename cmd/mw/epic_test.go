package main

import (
	"testing"

	"github.com/spf13/cobra"
)

// mw-gq6.2274: the level of an epic branch runs its failing tests alone by the
// rig's named-tests line, after the wait for a host the [dispatch] table says has
// room. With neither given, a red run is never looked at again.
func TestAnEpicLevelIsGivenWhatRunsItsFailingTestsAlone(t *testing.T) {
	mwConfig(t, "vault = \"/vault\"\nhost = \"yoga\"\n\n[dispatch]\nroom_load_per_core = 0.6\n")
	level, err := hostEpicLevel(&cobra.Command{})
	if err != nil {
		t.Fatal(err)
	}
	if level.Next.NamedChecks == nil || level.Next.Room.LoadPerCore != 0.6 {
		t.Errorf("NamedChecks = %v, Room = %+v", level.Next.NamedChecks, level.Next.Room)
	}
}
