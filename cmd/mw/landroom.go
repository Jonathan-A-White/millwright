package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/apartproc"
	"github.com/Jonathan-A-White/millwright/infrastructure/config"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostload"
	"github.com/Jonathan-A-White/millwright/infrastructure/peekremote"
)

// landRoomLoad reads this host's room for mw land --room; a test names its own.
var landRoomLoad application.HostLoad = hostload.Proc{}

// runLandRoom is mw land <rig> --room: it prints whether this host could land the
// rig's batch now, in the lines application.ParseBatchRoom reads, and lands
// nothing. It is what the home asks over ssh of each other host when it is busy
// and a batch is due (mw-gq6.1616).
func runLandRoom(ctx context.Context, rigName string, out io.Writer) error {
	rigs, err := config.Rigs()
	if err != nil {
		return err
	}
	_, has := rigs[rigName]
	// This mw is one that has mw timing: an older one prints no timing line.
	room := application.BatchRoom{HasRig: has, HasTiming: true}
	// The limits a dispatch here judges its own room by.
	limits, err := config.Room()
	if err != nil {
		return err
	}
	// A load that cannot be read leaves the cores at 0, which is no room.
	if reading, err := landRoomLoad.Load(ctx); err == nil {
		room.Load = reading
		room.DiskShort = reading.DiskShortWhy(roomLimits(limits))
		room.MemoryShort = reading.MemoryShortWhy(roomLimits(limits))
	}
	if holder := hostGateHolder(); holder != nil {
		room.GateHeldBy = holder()
	}
	if queue := hostGateQueue(); queue != nil {
		if waiting := queue(); len(waiting) > 0 {
			room.GateQueue, room.GateQueueFirst = len(waiting), waiting[0]
		}
	}
	_, err = fmt.Fprint(out, room.String())
	return err
}

// runLandHandOn is mw land <rig> --hand-on ask|drop: it writes or removes, on
// this host, the ask that the rig's landing here hand its batch on, and lands
// nothing. It is what the home runs over ssh for a landing it began here
// (mw-gq6.2149).
func runLandHandOn(ctx context.Context, rig, word string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("finding the home directory the landings' state is kept in: %w", err)
	}
	asks := apartproc.HandOns{Dir: landStateDir(home)}
	switch word {
	case handOnAsk:
		return asks.Ask(ctx, rig)
	case handOnDrop:
		return asks.Drop(ctx, rig)
	}
	return fmt.Errorf("land %s: --hand-on takes %s or %s, not %q", rig, handOnAsk, handOnDrop, word)
}

// The words of mw land <rig> --hand-on.
const (
	handOnAsk  = "ask"
	handOnDrop = "drop"
)

// landRoomLimit is how long the home waits on one host's answer to mw land --room
// or --hand-on.
const landRoomLimit = 30 * time.Second

// sshBatchHosts is application.BatchElsewhere over ssh: the hosts it asks are the
// ones the story reach names ([hands_hosts] and each cloud box the book holds at
// its WireGuard address), but this one; a batch is landed on one by running mw
// land there, apart from the follower in the state of the rig's landing here
// (apartproc.Landings.BeginOn).
type sshBatchHosts struct {
	host     string
	landings *apartproc.Landings
	// reach reads where each other host is reached from here; the real one is
	// storyReach, a test names its own.
	reach func(ctx context.Context) (reach, gaps map[string]string, err error)
}

var _ application.BatchElsewhere = sshBatchHosts{}

func newSSHBatchHosts(host string, landings *apartproc.Landings) sshBatchHosts {
	return sshBatchHosts{host: host, landings: landings, reach: func(ctx context.Context) (map[string]string, map[string]string, error) {
		return storyReachOf(ctx, pauseCloud(ctx, io.Discard), true)
	}}
}

// Rooms implements application.BatchElsewhere: every other host is asked at once,
// and one that cannot be asked is a room with its trouble.
func (h sshBatchHosts) Rooms(ctx context.Context, rig string) ([]application.BatchRoom, error) {
	reach, gaps, err := h.reach(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading where the other hosts are reached: %w", err)
	}
	remote := peekremote.Remote{Reach: reach, Gaps: gaps}
	var hosts []string
	for name := range reach {
		if name != h.host {
			hosts = append(hosts, name)
		}
	}
	sort.Strings(hosts)
	rooms := make([]application.BatchRoom, len(hosts))
	var wg sync.WaitGroup
	for i, name := range hosts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			asked, cancel := context.WithTimeout(ctx, landRoomLimit)
			defer cancel()
			room, err := remote.LandRoom(asked, name, rig)
			if err != nil {
				room = application.BatchRoom{Host: name, Trouble: err.Error()}
			}
			rooms[i] = room
		}()
	}
	wg.Wait()
	return rooms, nil
}

// Land implements application.BatchElsewhere: mw land <rig> on host, begun apart
// from the follower and waited for as a landing here is.
func (h sshBatchHosts) Land(ctx context.Context, host, rig string, scope application.LandScope) error {
	reach, gaps, err := h.reach(ctx)
	if err != nil {
		return application.LeftRunning(ctx, fmt.Errorf("reading where %s is reached: %w", host, err))
	}
	argv, err := peekremote.Remote{Reach: reach, Gaps: gaps}.LandArgv(host, rig, scope)
	if err != nil {
		return application.LeftRunning(ctx, err)
	}
	if err := h.landings.BeginOn(ctx, rig, host, argv); err != nil {
		return application.LeftRunning(ctx, fmt.Errorf("beginning mw land %s on %s: %w", rig, host, err))
	}
	return application.LeftRunning(ctx, h.landings.WaitOn(ctx, rig))
}

// AskHandOn implements application.BatchElsewhere.
func (h sshBatchHosts) AskHandOn(ctx context.Context, host, rig string) error {
	return h.handOn(ctx, host, rig, handOnAsk)
}

// DropHandOn implements application.BatchElsewhere.
func (h sshBatchHosts) DropHandOn(ctx context.Context, host, rig string) error {
	return h.handOn(ctx, host, rig, handOnDrop)
}

func (h sshBatchHosts) handOn(ctx context.Context, host, rig, word string) error {
	bounded, cancel := context.WithTimeout(ctx, landRoomLimit)
	defer cancel()
	reach, gaps, err := h.reach(bounded)
	if err != nil {
		return fmt.Errorf("reading where %s is reached: %w", host, err)
	}
	return peekremote.Remote{Reach: reach, Gaps: gaps}.LandHandOn(bounded, host, rig, word)
}
