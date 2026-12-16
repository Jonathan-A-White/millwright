package hostload

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The flags of the command line cmd/mw's partProcess gives a part worker that
// takes no merge slot: mw check <story> --part N --part-worker --no-slot
// (mw-gq6.1422).
const (
	partWorkerFlag = "--part-worker"
	noSlotFlag     = "--no-slot"
)

// partWorkers is how many of the factory's own part workers that take no merge
// slot are running their part: the mw processes whose command line is mw check
// ... --part-worker --no-slot and that have a child, the part's command. A worker
// with no child is still waiting for a test-runner slot, or done with its command,
// and keeps no load up. What cannot be read counts as no worker.
func (p Proc) partWorkers() int {
	dir := p.ProcDir
	if dir == "" {
		dir = "/proc"
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	count := 0
	for _, entry := range entries {
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name(), "cmdline"))
		if err != nil || !isNoSlotPartWorker(strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")) {
			continue
		}
		if hasAChild(filepath.Join(dir, entry.Name(), "task")) {
			count++
		}
	}
	return count
}

// isNoSlotPartWorker says whether args are the command line of a part worker
// that takes no merge slot.
func isNoSlotPartWorker(args []string) bool {
	if len(args) < 2 || filepath.Base(args[0]) != "mw" || args[1] != "check" {
		return false
	}
	return slices.Contains(args, partWorkerFlag) && slices.Contains(args, noSlotFlag)
}

// hasAChild says whether any thread under a process's task directory started a
// child that is still running (task/<tid>/children): Go starts a command from
// whichever thread it runs on.
func hasAChild(tasks string) bool {
	entries, err := os.ReadDir(tasks)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		kids, err := os.ReadFile(filepath.Join(tasks, entry.Name(), "children"))
		if err == nil && strings.TrimSpace(string(kids)) != "" {
			return true
		}
	}
	return false
}

// PartWorkersOf is the pids of the part workers of part n of a story the host
// runs, by their command lines (mw check <story> --part N --part-worker, with or
// without --no-slot), lowest first: what a call of mw check asks before it starts
// a worker of the part or tells its run as ended, whatever the part's .run says
// (mw-gq6.2019). A process that ended as it was read, or one that cannot be read,
// is not one.
func (p Proc) PartWorkersOf(storyID string, part int) []int {
	dir := p.ProcDir
	if dir == "" {
		dir = "/proc"
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var pids []int
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name(), "cmdline"))
		if err != nil || !isPartWorkerOf(strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00"), storyID, part) {
			continue
		}
		pids = append(pids, pid)
	}
	slices.Sort(pids)
	return pids
}

// The flags of the command lines cmd/mw's gateProcess and specsProcess run: mw check
// <story> --gate-worker ... and mw check <story> --specs-worker ... (mw-gq6.2023).
const (
	gateWorkerFlag  = "--gate-worker"
	specsWorkerFlag = "--specs-worker"
)

// GateWorkersOf is the pids of the processes the host runs as the gate worker of a
// story's whole check (mw check <story> --gate-worker, with or without --no-slot),
// lowest first: what a call asks before it starts one or tells the gate's .run as
// ended, whatever the .run says, as PartWorkersOf does for a part.
func (p Proc) GateWorkersOf(storyID string) []int { return p.workersOf(storyID, gateWorkerFlag) }

// SpecsWorkersOf is the pids of the processes the host runs as the changed-specs
// worker of a story's whole check (mw check <story> --specs-worker), lowest first.
func (p Proc) SpecsWorkersOf(storyID string) []int { return p.workersOf(storyID, specsWorkerFlag) }

// workersOf is the pids of the mw check <story> processes carrying flag, lowest
// first. A process that ended as it was read, or one that cannot be read, is not one.
func (p Proc) workersOf(storyID, flag string) []int {
	dir := p.ProcDir
	if dir == "" {
		dir = "/proc"
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var pids []int
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name(), "cmdline"))
		if err != nil || !isWorkerOf(strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00"), storyID, flag) {
			continue
		}
		pids = append(pids, pid)
	}
	slices.Sort(pids)
	return pids
}

// isWorkerOf says whether args are the command line of mw check <story> ... flag.
func isWorkerOf(args []string, storyID, flag string) bool {
	if len(args) < 3 || filepath.Base(args[0]) != "mw" || args[1] != "check" || args[2] != storyID {
		return false
	}
	return slices.Contains(args, flag)
}

// isPartWorkerOf says whether args are the command line of a worker of part n of
// the story: mw check <story> ... --part N ... --part-worker.
func isPartWorkerOf(args []string, storyID string, part int) bool {
	if len(args) < 3 || filepath.Base(args[0]) != "mw" || args[1] != "check" || args[2] != storyID {
		return false
	}
	if !slices.Contains(args, partWorkerFlag) {
		return false
	}
	at := slices.Index(args, "--part")
	return at > 0 && at+1 < len(args) && args[at+1] == strconv.Itoa(part)
}
