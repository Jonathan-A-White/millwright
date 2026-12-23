package config

import (
	"fmt"
	"strconv"
	"strings"
)

// DefaultBatchFixerRoomWaitMinutes is how long a batch landing waits for room
// for its fixer when the [dispatch] table says nothing (mw-gq6.2136).
const DefaultBatchFixerRoomWaitMinutes = 20

// fixerRoomWaitIn reads batch_fixer_room_wait_minutes of the [dispatch] table: a
// whole number of minutes, 0 being one look and no wait.
func fixerRoomWaitIn(table map[string]string, path string) (int, error) {
	said := strings.TrimSpace(table["batch_fixer_room_wait_minutes"])
	if said == "" {
		return DefaultBatchFixerRoomWaitMinutes, nil
	}
	n, err := strconv.Atoi(said)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("the [%s] table of %s says batch_fixer_room_wait_minutes = %q: it must be a whole number of minutes, 0 (no wait) or more", DispatchTable, path, said)
	}
	return n, nil
}
