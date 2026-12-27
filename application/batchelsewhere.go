package application

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// BatchRoom is what another host says when asked whether it could land a rig's
// batch now (mw land <rig> --room, over ssh): it has the rig checked out, its
// gate lock is free, its load is under its cores (mw-gq6.1616), and neither a
// disk guard of its own (mw-gq6.2299) nor its memory floor (mw-gq6.2302) refuses
// a new Builder.
type BatchRoom struct {
	Host string
	// HasRig says the rig is checked out there.
	HasRig bool
	// HasTiming says the host's mw has mw timing, which a timing run is handed on
	// to it with (mw-gq6.1621). An mw from before it prints no such line.
	HasTiming bool
	// GateHeldBy is whose gate holds the host's gate lock, empty when it is free.
	GateHeldBy string
	// GateQueue is how many gates wait for the host's gate lock, GateQueueFirst
	// whose is the oldest: a batch handed to a host with a queue waits behind it as
	// at the busy home (mw-gq6.1918). An mw from before prints no queue line.
	GateQueue      int
	GateQueueFirst string
	Load           LoadReading
	// DiskShort is why the host's own disk guard would refuse a new Builder
	// (LoadReading.DiskShortWhy), empty when it would not. That guard refuses a
	// landing's lone runs and its fixer too, so such a host takes no batch
	// (mw-gq6.2299). An mw from before prints no disk line.
	DiskShort string
	// MemoryShort is why the host's memory floor would refuse a new Builder
	// (LoadReading.MemoryShortWhy), empty when it would not. It refuses the fixer
	// too, so such a host takes no batch (mw-gq6.2302). An mw from before prints
	// no memory line.
	MemoryShort string
	// Trouble is why the host could not be asked, when it could not: such a host
	// has no room, whatever else the room says.
	Trouble string
}

// Free says the host can land the batch: asked, the rig checked out, the gate
// lock free and no gate queued for it, the load, with the part workers' share
// left in it as the host reads it, under the cores, and neither disk nor memory
// short. A host whose load was not read has no room.
func (r BatchRoom) Free() bool {
	return r.DiskShort == "" && r.MemoryShort == "" && r.Trouble == "" && r.HasRig && r.GateHeldBy == "" && r.GateQueue == 0 && r.Load.Cores > 0 && r.Load.Load < float64(r.Load.Cores)
}

// sayShort tells passedOver of each host of rooms that would have room but for
// its memory (mw-gq6.2302) or its disk (mw-gq6.2299), once with all that is
// short, as notDrained does of a drained box.
func sayShort(rooms []BatchRoom, passedOver func(host, why string)) {
	for _, r := range rooms {
		var why []string
		for _, short := range []string{r.MemoryShort, r.DiskShort} {
			if short != "" {
				why = append(why, short)
			}
		}
		if r.MemoryShort, r.DiskShort = "", ""; len(why) > 0 && r.Free() {
			passedOver(r.Host, strings.Join(why, "; "))
		}
	}
}

// diskShortAmong says whether rooms has host saying a disk of its own is short.
func diskShortAmong(rooms []BatchRoom, host string) bool {
	return slices.ContainsFunc(rooms, func(r BatchRoom) bool { return r.Host == host && r.DiskShort != "" })
}

// share is the load per core, which picks the freest of the hosts with room.
func (r BatchRoom) share() float64 {
	if r.Load.Cores <= 0 {
		return 0
	}
	return r.Load.Load / float64(r.Load.Cores)
}

// The lines a host's room is told in: what mw land --room prints, and
// ParseBatchRoom reads.
const (
	batchRoomRig  = "rig: "
	batchRoomGate = "gate: "
	batchRoomLoad = "load: "
	// batchRoomTiming is the line an mw that has mw timing prints; an older mw
	// prints none (mw-gq6.1621).
	batchRoomTiming = "timing: "
	// batchRoomQueue is "queue: <n> <whose gate waits first>", printed only when a
	// gate is queued for the lock (mw-gq6.1918).
	batchRoomQueue = "queue: "
	// batchRoomDisk is "disk: <why>", printed only when a disk's guard would
	// refuse a new Builder (mw-gq6.2299).
	batchRoomDisk = "disk: "
	// batchRoomMemory is "memory: <why>", printed only when the memory floor
	// would refuse a new Builder (mw-gq6.2302).
	batchRoomMemory = "memory: "

	batchRoomGateFree = "free"
	batchRoomHeldBy   = "held by "
)

// String is the room as the far end prints it and ParseBatchRoom reads it.
func (r BatchRoom) String() string {
	var b strings.Builder
	rig := "no"
	if r.HasRig {
		rig = "yes"
	}
	fmt.Fprintf(&b, "%s%s\n", batchRoomRig, rig)
	gate := batchRoomGateFree
	if r.GateHeldBy != "" {
		gate = batchRoomHeldBy + r.GateHeldBy
	}
	fmt.Fprintf(&b, "%s%s\n", batchRoomGate, gate)
	if r.GateQueue > 0 {
		fmt.Fprintf(&b, "%s%d %s\n", batchRoomQueue, r.GateQueue, r.GateQueueFirst)
	}
	fmt.Fprintf(&b, "%s%g %d %d\n", batchRoomLoad, r.Load.Load, r.Load.Cores, r.Load.PartWorkers)
	timing := "no"
	if r.HasTiming {
		timing = "yes"
	}
	fmt.Fprintf(&b, "%s%s\n", batchRoomTiming, timing)
	if r.DiskShort != "" {
		fmt.Fprintf(&b, "%s%s\n", batchRoomDisk, r.DiskShort)
	}
	if r.MemoryShort != "" {
		fmt.Fprintf(&b, "%s%s\n", batchRoomMemory, r.MemoryShort)
	}
	return b.String()
}

// ParseBatchRoom reads what a far end printed. Text with no rig, gate and load
// line is an error, not a free host: a host that printed something else (a login
// banner, an error) has not said it has room.
func ParseBatchRoom(host, text string) (BatchRoom, error) {
	room := BatchRoom{Host: host}
	var rig, gate, load bool
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, batchRoomRig):
			room.HasRig, rig = strings.TrimPrefix(line, batchRoomRig) == "yes", true
		case strings.HasPrefix(line, batchRoomGate):
			said := strings.TrimPrefix(line, batchRoomGate)
			if by, held := strings.CutPrefix(said, batchRoomHeldBy); held {
				room.GateHeldBy = by
			}
			gate = true
		case strings.HasPrefix(line, batchRoomTiming):
			room.HasTiming = strings.TrimPrefix(line, batchRoomTiming) == "yes"
		case strings.HasPrefix(line, batchRoomDisk):
			room.DiskShort = strings.TrimPrefix(line, batchRoomDisk)
		case strings.HasPrefix(line, batchRoomMemory):
			room.MemoryShort = strings.TrimPrefix(line, batchRoomMemory)
		case strings.HasPrefix(line, batchRoomQueue):
			n, first, _ := strings.Cut(strings.TrimPrefix(line, batchRoomQueue), " ")
			if count, err := strconv.Atoi(n); err == nil && count > 0 {
				room.GateQueue, room.GateQueueFirst = count, strings.TrimSpace(first)
			}
		case strings.HasPrefix(line, batchRoomLoad):
			fields := strings.Fields(strings.TrimPrefix(line, batchRoomLoad))
			if len(fields) != 3 {
				continue
			}
			l, err1 := strconv.ParseFloat(fields[0], 64)
			cores, err2 := strconv.Atoi(fields[1])
			workers, err3 := strconv.Atoi(fields[2])
			if err1 != nil || err2 != nil || err3 != nil {
				continue
			}
			room.Load = LoadReading{Load: l, Cores: cores, PartWorkers: workers}
			load = true
		}
	}
	if !rig || !gate || !load {
		return BatchRoom{}, fmt.Errorf("%s did not say whether it has room to land a batch (its answer: %q)", host, clippedTo(strings.TrimSpace(text), 120))
	}
	return room, nil
}

// BatchElsewhere is the host book of the follower's batch-land job and how it
// lands on another host: the far end of an ssh, which asks the host what room it
// has and runs mw land <rig> there. The adapter is cmd/mw's sshBatchHosts, over
// peekremote and apartproc; the fake is apptest.FakeBatchElsewhere.
type BatchElsewhere interface {
	// Rooms is what each host but this one that can be reached says of its room to
	// land rig's batch. A host that could not be asked is a room with its Trouble.
	Rooms(ctx context.Context, rig string) ([]BatchRoom, error)
	// Land runs mw land <rig> on host over ssh, with --one, --only and --without
	// as the scope names them (the zero scope is the whole queue), apart from the
	// follower as a landing here is (DetachedLand), and waits for it.
	Land(ctx context.Context, host, rig string, scope LandScope) error
	// AskHandOn asks the landing of rig on host to hand its batch on, as
	// BatchHandOn.Ask does the home's, and DropHandOn removes the ask there
	// (mw-gq6.2149).
	AskHandOn(ctx context.Context, host, rig string) error
	DropHandOn(ctx context.Context, host, rig string) error
}

// homeBusy says why the home's own landing would wait (homeBusyWithQueue).
func (b *BatchLandings) homeBusy(ctx context.Context) string {
	return homeBusyWithQueue(ctx, b.Load, b.GateHolder, b.GateQueue)
}

// homeBusyWhy says why a run on the home would wait: its load has reached its
// cores (LoadReading.Busy), or its one gate lock is held by another's gate. Empty
// when neither, and when neither can be read: a home that cannot say it is
// busy runs as it did.
func homeBusyWhy(ctx context.Context, load HostLoad, gateHolder func() string) string {
	if load != nil {
		if reading, err := load.Load(ctx); err == nil && reading.Busy() {
			return "its " + reading.loadSaid()
		}
	}
	if gateHolder != nil {
		if holder := gateHolder(); holder != "" {
			return "its gate lock is held by " + holder
		}
	}
	return ""
}

// homeBusyWithQueue is homeBusyWhy that also counts a queue for the gate lock: a
// lock free at the look, or a load under the cores once the part workers' share is
// out, says nothing of the gates already waiting for it, and a batch that joins
// that queue waits behind them for as long as they run (batch 943 waited 2h40m,
// mw-gq6.1915). A queue that cannot be read is no queue.
func homeBusyWithQueue(ctx context.Context, load HostLoad, gateHolder func() string, gateQueue func() []string) string {
	if why := homeBusyWhy(ctx, load, gateHolder); why != "" {
		return why
	}
	if gateQueue != nil {
		if waiting := gateQueue(); len(waiting) > 0 {
			return fmt.Sprintf("%d gate(s) wait for its gate lock, the first for %s", len(waiting), waiting[0])
		}
	}
	return ""
}

// freeHost is the host a due batch of rig is landed on instead of the home's wait
// (mw-gq6.1616): when the home is busy (its load at its cores, its gate lock held,
// or gates queued for it: mw-gq6.1915), the host of the book with room that has
// the lowest load for its cores, among the rig's batch_hosts, or its data_hosts
// when it names none, when it names any.
// None, and so the home's own landing as before, when the home is not busy, the
// book is not there or cannot be read, or no host has room.
func (b *BatchLandings) freeHost(ctx context.Context, d batchDue) (string, bool) {
	return b.freeHostBut(ctx, d, nil)
}

// freeHostBut is freeHost with the hosts in from left out: those that have handed
// this batch on.
func (b *BatchLandings) freeHostBut(ctx context.Context, d batchDue, from map[string]bool) (string, bool) {
	if b.Elsewhere == nil || d.adopted || b.homeBusy(ctx) == "" {
		return "", false
	}
	rooms, err := b.Elsewhere.Rooms(ctx, d.rig)
	if err != nil {
		return "", false
	}
	return b.freestBut(ctx, d, rooms, from, theHome)
}

// freestBut is the freest host of rooms with room that the rig's batch may be
// landed on, but the home, but (when it names one), those in from, a drained
// box and a host short of disk or memory, the last two of which are said
// (notDrained, sayShort). A rig whose file cannot be read has none.
func (b *BatchLandings) freestBut(ctx context.Context, d batchDue, rooms []BatchRoom, from map[string]bool, but string) (string, bool) {
	rooms, err := b.onDataHosts(ctx, d.rig, rooms)
	if err != nil {
		return "", false
	}
	var left []BatchRoom
	for _, r := range rooms {
		if r.Host != but && !from[r.Host] {
			left = append(left, r)
		}
	}
	passedOver := func(host, why string) {
		b.say("%s: %s takes no batch: %s", d.rig, host, why)
	}
	left = notDrained(ctx, b.Notes, left, passedOver)
	sayShort(left, passedOver)
	return freestHost(left, b.Host)
}

// onDataHosts is the rooms of the hosts the rig's batch may be landed on: when
// the rig's file names batch_hosts, only those (mw-gq6.2009); else when it names
// data_hosts, only those, since the other hosts hold none of its data and its
// tests fail there (mw-gq6.1909); every room when it names neither.
// A rig whose file cannot be read is an error, so that the batch is not handed to
// a host on a guess: the home lands it itself.
func (b *BatchLandings) onDataHosts(ctx context.Context, rig string, rooms []BatchRoom) ([]BatchRoom, error) {
	if b.Rules == nil {
		return rooms, nil
	}
	required, err := b.requirements(ctx, rig)
	if err != nil {
		return nil, err
	}
	hosts := required.BatchLandHosts()
	if len(hosts) == 0 {
		return rooms, nil
	}
	var kept []BatchRoom
	for _, r := range rooms {
		if slices.Contains(hosts, r.Host) {
			kept = append(kept, r)
		}
	}
	return kept, nil
}

// freestHost is the host of rooms, but self, that has room and the lowest load
// for its cores.
func freestHost(rooms []BatchRoom, self string) (string, bool) {
	var room []BatchRoom
	for _, r := range rooms {
		if r.Host != "" && r.Host != self && r.Free() {
			room = append(room, r)
		}
	}
	if len(room) == 0 {
		return "", false
	}
	sort.SliceStable(room, func(i, j int) bool {
		if room[i].share() != room[j].share() {
			return room[i].share() < room[j].share()
		}
		return room[i].Host < room[j].Host
	})
	return room[0].Host, true
}
