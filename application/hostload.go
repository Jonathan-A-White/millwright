package application

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// HostLoad is how busy this host is, read when a story is about to be taken
// (and by mw status, to say whether one would be). It is a port so that a
// dispatch can be tested at a load and a free memory a scenario names, without
// waiting for the machine to have them.
type HostLoad interface {
	Load(ctx context.Context) (LoadReading, error)
}

// LoadReading is the 1-minute load average of a host, the number of cores it has
// to spend it on and the memory it has left.
type LoadReading struct {
	Load  float64
	Cores int
	// MemAvailableMB is the memory the host could give a new process without
	// swapping (MemAvailable of /proc/meminfo), in megabytes, when MemKnown. A
	// reading that could not learn it leaves MemKnown false, and no floor
	// applies.
	MemAvailableMB int64
	MemKnown       bool
	// SwapInKBPerS and SwapOutKBPerS are the memory the host was swapping in and
	// out a second, vmstat's si and so, when SwapKnown. A reading that did not
	// sample it leaves SwapKnown false (mw-t0z3fu.2).
	SwapInKBPerS  float64
	SwapOutKBPerS float64
	SwapKnown     bool
	// DriveName and DriveFreeBytes are the Windows drive holding a WSL host's
	// vhdx and the space it has left, from the report the Windows task writes
	// into WSL, when DriveKnown. A host that is not WSL, or has no current
	// report, leaves DriveKnown false, and no floor applies (mw-gq6.1381),
	// unless the host is known to be WSL (WSL): then it has no room.
	DriveName      string
	DriveFreeBytes int64
	DriveKnown     bool
	// WSL is whether the host is known to be WSL (its kernel says so), so that
	// its vhdx lives on a Windows drive the host must see to keep from filling
	// it: a WSL host with no current drive report has no room (mw-gq6.1527).
	WSL bool
	// DriveShortMemory is what says Windows was short of memory at the last
	// windows-state beside a drive report that is not current, filled by whoever
	// reads the host and said with the blind drive's words (mw-gq6.2349). "" when
	// memory was enough or unknown, and no decision turns on it.
	DriveShortMemory string
	// RootFreeBytes is the free space of the host's own root filesystem, when
	// RootKnown. A reading that could not learn it leaves RootKnown false, and
	// no floor applies (mw-6ww.185.6).
	RootFreeBytes int64
	RootKnown     bool
	// PartWorkers is how many of the factory's own part workers were running
	// their part when the load was read: the processes mw check --part N starts
	// as mw check <story> --part N --part-worker --no-slot, outside the gate lock
	// and the merge slot by design (mw-gq6.1422).
	PartWorkers int
}

// Busy reports whether a wait for a calm host goes on waiting at this reading:
// the load less the share of the factory's own running part workers
// (PartWorkersShare) has reached the core count, or the load as read is far over
// it (FarOver, which counts the part workers). The part workers run outside the
// gate lock by design (PartNeedsSlot) and keep coming, so a wait that counted
// them ran to its bound every time on the Laptop (mw-gq6.1422).
func (r LoadReading) Busy() bool {
	return r.Cores > 0 && (r.Load-r.PartWorkersShare() >= float64(r.Cores) || r.FarOver())
}

// OverCores reports whether the load, as read, has reached the core count: every
// core has something waiting its turn. It is how busy a host was when a run
// failed on it, the part workers counted.
func (r LoadReading) OverCores() bool { return r.Cores > 0 && r.Load >= float64(r.Cores) }

// PartWorkerLoad is the load one running part worker keeps up. Measured on the
// Laptop (20 cores, builder_jobs 4, so VITEST_MAX_WORKERS 4) on 2026-11-17: over
// 1496 vitest shards run there as part workers, vitest's own phase times over the
// shard's wall time give a median of 3.98 workers busy (p25 3.88, p90 4.02).
const PartWorkerLoad = 4.0

// PartWorkersShare is the load taken off for the running part workers: their
// count times PartWorkerLoad, never more than the load itself.
func (r LoadReading) PartWorkersShare() float64 {
	if r.PartWorkers <= 0 {
		return 0
	}
	return min(float64(r.PartWorkers)*PartWorkerLoad, r.Load)
}

// loadSaid is the load of a reading as a wait's line says it: 'load 26.0 of 20
// cores', and, when part workers were running, how much of it was theirs and
// taken off, so that a gate that starts on a busy host is read from one line.
func (r LoadReading) loadSaid() string {
	said := fmt.Sprintf("load %.1f of %d cores", r.Load, r.Cores)
	if r.PartWorkers <= 0 {
		return said
	}
	workers := fmt.Sprintf("%d running part workers'", r.PartWorkers)
	if r.PartWorkers == 1 {
		workers = "1 running part worker's"
	}
	return fmt.Sprintf("%s, %.1f of it its %s (%.1f each) and taken off, so %.1f",
		said, r.PartWorkersShare(), workers, PartWorkerLoad, r.Load-r.PartWorkersShare())
}

// notWaitedOut is the line a wait for a calm host says when the host is over its
// cores only by its part workers' share, and so is not waited on before what.
func (r LoadReading) notWaitedOut(host, what string) string {
	return fmt.Sprintf("%s is at %s: under its cores, so there is no wait for it to calm before %s", host, r.loadSaid(), what)
}

// overOnlyByPartWorkers says the host is over its cores as read, but not once
// the part workers' share is taken off.
func (r LoadReading) overOnlyByPartWorkers() bool { return r.OverCores() && !r.Busy() }

// GateFarOver is how many times the core count a load must reach to be far over
// it (mw-gq6.903). It is where the desktop's 11 gates run twice (2026-10-16 to
// 11-03) told the host's failures from the story's: the 3 whose first failure
// was read at twice the cores or more (32.3, 40.0 and 49.1 of 16) all passed on
// the run made once the host calmed, and the 8 read under twice (16.6 to 30.0 of
// 16) all failed again, each a second whole gate for nothing. A gate starts with
// the host below its cores (55 of 55 on the desktop in the 7 days to 11-03), so
// the load a failure is read at is the load the run rose to.
const GateFarOver = 2.0

// FarOver reports whether the load has reached GateFarOver times the core count:
// a gate run here fails for the host, and one is not started or run again here.
func (r LoadReading) FarOver() bool { return r.Cores > 0 && r.Load >= GateFarOver*float64(r.Cores) }

// The room a host must have to take on another story (mw-t0z3fu.1): its
// 1-minute load under DefaultRoomLoadPerCore of a core each, and at least
// DefaultRoomMinFreeMB of memory available. Both are the config file's
// [dispatch] room_load_per_core and room_min_free_mb to change.
const (
	DefaultRoomLoadPerCore       = 1.0
	DefaultRoomMinFreeMB   int64 = 2048
	// DefaultRoomMinDriveFreeGB is the free space a WSL host's Windows drive must
	// have to take a story: the desktop's D: went read-only twice at under 1 GB
	// (mw-gq6.1381). It is 15, because a Builder's worktree and node_modules may
	// take several GB (mw-gq6.1428, provisional). The config file's [dispatch]
	// min_drive_free_gb changes it, and 0 turns the guard off.
	DefaultRoomMinDriveFreeGB int64 = 15
	// DefaultRoomMinRootFreeGB is the free space the host's own root filesystem
	// must have to take a story, on every host: once a WSL disk is shrunk to fit
	// its drive, and always on a cloud box, the root is the real limit
	// (mw-6ww.185.6). The config file's [dispatch] min_root_free_gb changes it, and
	// 0 turns the guard off.
	DefaultRoomMinRootFreeGB int64 = 15
)

// RoomLimits is how much room a host must have before it starts a story. The
// cap on sessions is still the ceiling: room can only hold a story back that the
// cap would have let through. Zero values read the defaults above.
type RoomLimits struct {
	// LoadPerCore times the core count is the load at which the host has no room.
	LoadPerCore float64
	// MinFreeMB is the memory available below which the host has no room.
	MinFreeMB int64
	// MinDriveFreeGB is the free space, in gigabytes, a WSL host's Windows drive
	// must have; zero reads DefaultRoomMinDriveFreeGB, and NoDriveGuard turns the
	// guard off.
	MinDriveFreeGB int64
	NoDriveGuard   bool
	// MinRootFreeGB is the free space, in gigabytes, the host's root filesystem
	// must have; zero reads DefaultRoomMinRootFreeGB, and NoRootGuard turns the
	// guard off.
	MinRootFreeGB int64
	NoRootGuard   bool
	// FixerRoomWait is how long a batch waits for room for its fixer
	// (batch_fixer_room_wait_minutes); zero looks once (mw-gq6.2136).
	FixerRoomWait time.Duration
}

func (l RoomLimits) minRootFreeGB() int64 {
	if l.MinRootFreeGB <= 0 {
		return DefaultRoomMinRootFreeGB
	}
	return l.MinRootFreeGB
}

func (l RoomLimits) minDriveFreeGB() int64 {
	if l.MinDriveFreeGB <= 0 {
		return DefaultRoomMinDriveFreeGB
	}
	return l.MinDriveFreeGB
}

func (l RoomLimits) loadPerCore() float64 {
	if l.LoadPerCore <= 0 {
		return DefaultRoomLoadPerCore
	}
	return l.LoadPerCore
}

func (l RoomLimits) minFreeMB() int64 {
	if l.MinFreeMB <= 0 {
		return DefaultRoomMinFreeMB
	}
	return l.MinFreeMB
}

// NoRoom says why a host with this reading is to start no story, or "" when it
// has room. What the reading does not know — a load with no core count, a memory
// that was not read — is not held against the host: the cap still applies.
func (r LoadReading) NoRoom(limits RoomLimits) string {
	var why []string
	if perCore := limits.loadPerCore(); r.Cores > 0 && r.Load >= float64(r.Cores)*perCore {
		if perCore == 1 {
			why = append(why, fmt.Sprintf("load %.1f of %d cores", r.Load, r.Cores))
		} else {
			why = append(why, fmt.Sprintf("load %.1f of %d cores at %.2g a core", r.Load, r.Cores, perCore))
		}
	}
	if memory := r.MemoryShortWhy(limits); memory != "" {
		why = append(why, memory)
	}
	why = append(why, r.disksShort(limits)...)
	return strings.Join(why, "; ")
}

// MemoryShortWhy is the reason NoRoom gives for the memory floor, in its words,
// or "" when the host is not under it or its memory was not read. A host under it
// takes no batch from another host (mw-gq6.2302).
func (r LoadReading) MemoryShortWhy(limits RoomLimits) string {
	if floor := limits.minFreeMB(); r.MemKnown && r.MemAvailableMB < floor {
		return fmt.Sprintf("%d MB free, under %d MB", r.MemAvailableMB, floor)
	}
	return ""
}

// DiskShortWhy is the reasons NoRoom gives that are a disk's guard, in its words,
// or "" when no disk is short. Unlike a load, such a reason lasts hours or days,
// so a host with one takes no batch from another host (mw-gq6.2299).
func (r LoadReading) DiskShortWhy(limits RoomLimits) string {
	return strings.Join(r.disksShort(limits), "; ")
}

// disksShort is what NoRoom says of each disk's guard that refuses.
func (r LoadReading) disksShort(limits RoomLimits) []string {
	var why []string
	if floor := limits.minDriveFreeGB(); r.driveUnderFloor(limits) {
		why = append(why, fmt.Sprintf("%s has %.1f GB free, under %d GB: the WSL disk cannot grow", r.DriveName, float64(r.DriveFreeBytes)/(1<<30), floor))
	}
	if r.blindToItsDrive(limits) {
		why = append(why, r.blindDriveSaid())
	}
	if r.rootUnderFloor(limits) {
		why = append(why, r.rootSaid(limits))
	}
	return why
}

// driveUnderFloor is whether the Windows drive of a WSL host has less free than
// its floor, with the guard on.
func (r LoadReading) driveUnderFloor(limits RoomLimits) bool {
	return !limits.NoDriveGuard && r.DriveKnown && r.DriveFreeBytes < limits.minDriveFreeGB()<<30
}

// diskShort is whether a disk's guard is among the reasons NoRoom gives.
func (r LoadReading) diskShort(limits RoomLimits) bool {
	return r.driveUnderFloor(limits) || r.blindToItsDrive(limits) || r.rootUnderFloor(limits)
}

// DriveFloorAlarm is the DAMPERS line for a host whose dispatch starts no new
// Builder because the Windows drive's free space is under the floor: the host,
// the drive, what it has free and the floor (mw-gq6.1428). It is the same test
// NoRoom makes, so the line is there exactly while dispatch is refusing for it,
// a WSL host that cannot see its drive too (mw-gq6.1527); false for a host not
// known to be WSL with no current report, or the guard off.
func (r LoadReading) DriveFloorAlarm(host string, limits RoomLimits) (DamperAlarm, bool) {
	if r.blindToItsDrive(limits) {
		return DamperAlarm{
			Principle: DamperDriveFloor,
			Text:      fmt.Sprintf("%s: %s: dispatch starts no new Builder on %s until the report is written (`mw doctor wsl-drive-free`)", host, r.blindDriveSaid(), host),
			Identity:  "drive-floor:" + host,
		}, true
	}
	floor := limits.minDriveFreeGB()
	if limits.NoDriveGuard || !r.DriveKnown || r.DriveFreeBytes >= floor<<30 {
		return DamperAlarm{}, false
	}
	return DamperAlarm{
		Principle: DamperDriveFloor,
		Text: fmt.Sprintf("%s: %s has %.1f GB free, under the %d GB floor: dispatch starts no new Builder on %s until space is freed (`mw doctor wsl-drive-free`)",
			host, r.DriveName, float64(r.DriveFreeBytes)/(1<<30), floor, host),
		Identity: "drive-floor:" + host,
	}, true
}

// blindDriveSaid is why a WSL host that cannot see its Windows drive has no
// room. Windows short of memory is said before the install line: no paste mends
// a task that only waits for memory (mw-gq6.2349).
func (r LoadReading) blindDriveSaid() string {
	const blind = "this WSL host cannot see its Windows drive (no current windows-drive-free report), so nothing would stop its vhdx filling it; "
	const line = "`mw host wsl-flag --install-line` prints the line that installs the Windows task that writes it"
	if r.DriveShortMemory == "" {
		return blind + line
	}
	return blind + r.DriveShortMemory + ", so look at Windows' memory first; if there is still no current report after that, " + line
}

// blindToItsDrive is whether the host is known to be WSL and no current report
// shows its Windows drive, with the guard on. The desktop's WSL is sealed from
// Windows and the task that reports its D: was never installed there, so its
// reading had no drive and dispatch went on starting Builders until D: had 3 MB
// free and WSL would not start (mw-gq6.1527). A host not known to be WSL with no
// report is held to nothing, as mw-gq6.1381 had it.
func (r LoadReading) blindToItsDrive(limits RoomLimits) bool {
	return r.WSL && !r.DriveKnown && !limits.NoDriveGuard
}

// NoRoomBesidesPartWorkers is NoRoom with the load less the share of the
// factory's own running part workers (PartWorkersShare), as Busy reads it: the
// part workers run outside the gate lock by design and a wait for room that
// counted them found none on a host they alone held over its cores (mw-gq6.1438).
// A story's start counts them and uses NoRoom.
func (r LoadReading) NoRoomBesidesPartWorkers(limits RoomLimits) string {
	r.Load -= r.PartWorkersShare()
	r.PartWorkers = 0
	return r.NoRoom(limits)
}

// ReadRoom reads the host once and says why it has no room, or "" when it has
// room. read is false when the host could not be asked at all — there is no
// load to ask, or it failed — and then it is not held back: the cap still
// applies.
func ReadRoom(ctx context.Context, load HostLoad, limits RoomLimits) (why string, read bool) {
	if load == nil {
		return "", false
	}
	reading, err := load.Load(ctx)
	if err != nil {
		return "", false
	}
	return reading.NoRoom(limits), true
}

// JobRoom is the actor of the job events that say a host has lost its room to
// start a story, or has it back: dispatch-room@host in the log.
const JobRoom = "dispatch-room"
