package hostload_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/infrastructure/hostload"
)

// aProcess puts a process into a fake /proc: its command line, and the children
// each of its threads started.
func aProcess(t *testing.T, proc, pid string, args []string, children map[string]string) {
	t.Helper()
	dir := filepath.Join(proc, pid)
	if err := os.MkdirAll(filepath.Join(dir, "task", pid), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cmdline"), []byte(strings.Join(args, "\x00")+"\x00"), 0o600); err != nil {
		t.Fatal(err)
	}
	for task, kids := range children {
		if err := os.MkdirAll(filepath.Join(dir, "task", task), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "task", task, "children"), []byte(kids), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// mw-gq6.1422: the reading counts the factory's own part workers running their
// part, so that a wait for a calm host can take their share off.
func TestProcCountsThePartWorkersRunningTheirPart(t *testing.T) {
	dir := t.TempDir()
	load := filepath.Join(dir, "loadavg")
	if err := os.WriteFile(load, []byte("26.00 22.00 20.00 9/2000 1234\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	proc := filepath.Join(dir, "proc")
	worker := []string{"/home/u/millwright/bin/mw", "check", "mw-a.1", "--part", "2", "--part-worker", "--no-slot"}
	// Two running their part's command, one of them from a thread other than its first.
	aProcess(t, proc, "100", worker, map[string]string{"100": "101 "})
	aProcess(t, proc, "110", worker, map[string]string{"110": "", "113": "112 "})
	// One that takes the merge slot, so is not a --no-slot worker.
	aProcess(t, proc, "200", []string{"/home/u/millwright/bin/mw", "check", "mw-b.1", "--part", "3", "--part-worker", "--wait", "1h0m0s"}, map[string]string{"200": "201 "})
	// One with no child yet: waiting for a test-runner slot, its part not started.
	aProcess(t, proc, "300", worker, map[string]string{"300": ""})
	// A search that names the flags is not a worker.
	aProcess(t, proc, "400", []string{"grep", "--part-worker", "--no-slot"}, map[string]string{"400": "401 "})
	// The call that started the workers is not one.
	aProcess(t, proc, "500", []string{"/home/u/millwright/bin/mw", "check", "mw-a.1", "--part", "2"}, map[string]string{"500": "501 "})
	if err := os.MkdirAll(filepath.Join(proc, "self"), 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := hostload.Proc{File: load, Cores: 20, ProcDir: proc}.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.PartWorkers != 2 {
		t.Errorf("expected the two part workers running their part counted, got %d", got.PartWorkers)
	}
	if got.Busy() || !got.OverCores() {
		t.Errorf("expected 26 of 20 with two part workers over its cores but not busy, got %+v", got)
	}
}

func TestProcCountsNoPartWorkerWhereThereIsNoProcToRead(t *testing.T) {
	load := filepath.Join(t.TempDir(), "loadavg")
	if err := os.WriteFile(load, []byte("26.00 22.00 20.00 9/2000 1234\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := hostload.Proc{File: load, Cores: 20, ProcDir: filepath.Join(t.TempDir(), "none")}.Load(context.Background())
	if err != nil || got.PartWorkers != 0 || !got.Busy() {
		t.Errorf("expected a reading with no part worker counted and the host busy, got %+v, %v", got, err)
	}
}

// mw-gq6.2019: a call of mw check finds the workers of its story's part by the
// host's processes, whatever the part's .run says: the workers of that story and
// part alone, with or without --no-slot, and not the call that started them.
func TestProcFindsTheWorkersOfOnePartOfAStory(t *testing.T) {
	proc := filepath.Join(t.TempDir(), "proc")
	mw := "/home/u/millwright/bin/mw"
	aProcess(t, proc, "300", []string{mw, "check", "mw-a.1", "--part", "5", "--part-worker", "--no-slot"}, nil)
	aProcess(t, proc, "120", []string{mw, "check", "mw-a.1", "--part", "5", "--part-worker", "--wait", "1h0m0s"}, nil)
	// Another part of the story, the same part of another story, the call itself.
	aProcess(t, proc, "130", []string{mw, "check", "mw-a.1", "--part", "4", "--part-worker", "--no-slot"}, nil)
	aProcess(t, proc, "140", []string{mw, "check", "mw-a.11", "--part", "5", "--part-worker", "--no-slot"}, nil)
	aProcess(t, proc, "150", []string{mw, "check", "mw-a.1", "--part", "5"}, nil)
	aProcess(t, proc, "160", []string{"grep", "mw-a.1", "--part", "5", "--part-worker"}, nil)
	if err := os.MkdirAll(filepath.Join(proc, "self"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := hostload.Proc{ProcDir: proc}.PartWorkersOf("mw-a.1", 5)
	if len(got) != 2 || got[0] != 120 || got[1] != 300 {
		t.Errorf("expected the two workers of part 5 of mw-a.1, lowest pid first, got %v", got)
	}
	if got := (hostload.Proc{ProcDir: proc}).PartWorkersOf("mw-a.1", 6); len(got) != 0 {
		t.Errorf("expected no worker of a part none runs, got %v", got)
	}
}

// mw-gq6.2023: a call finds the gate worker and the changed-specs worker of its
// story by the host's processes, as it finds a part's.
func TestProcFindsTheGateAndSpecsWorkersOfAStory(t *testing.T) {
	proc := filepath.Join(t.TempDir(), "proc")
	mw := "/home/u/millwright/bin/mw"
	aProcess(t, proc, "300", []string{mw, "check", "mw-a.1", "--gate-worker", "--wait", "40m0s", "--no-slot"}, nil)
	aProcess(t, proc, "120", []string{mw, "check", "mw-a.1", "--gate-worker", "--wait", "40m0s"}, nil)
	aProcess(t, proc, "150", []string{mw, "check", "mw-a.1", "--specs-worker", "--wait", "40m0s"}, nil)
	// Another story's, a part's, the call itself, a search that names the flag.
	aProcess(t, proc, "130", []string{mw, "check", "mw-a.11", "--gate-worker", "--wait", "40m0s"}, nil)
	aProcess(t, proc, "140", []string{mw, "check", "mw-a.1", "--part", "5", "--part-worker"}, nil)
	aProcess(t, proc, "160", []string{mw, "check", "mw-a.1"}, nil)
	aProcess(t, proc, "170", []string{"grep", "mw-a.1", "--gate-worker"}, nil)
	if err := os.MkdirAll(filepath.Join(proc, "self"), 0o755); err != nil {
		t.Fatal(err)
	}

	p := hostload.Proc{ProcDir: proc}
	if got := p.GateWorkersOf("mw-a.1"); len(got) != 2 || got[0] != 120 || got[1] != 300 {
		t.Errorf("expected the two gate workers of mw-a.1, lowest pid first, got %v", got)
	}
	if got := p.SpecsWorkersOf("mw-a.1"); len(got) != 1 || got[0] != 150 {
		t.Errorf("expected the one specs worker of mw-a.1, got %v", got)
	}
	if got := p.GateWorkersOf("mw-zz"); len(got) != 0 {
		t.Errorf("expected no gate worker of a story none runs, got %v", got)
	}
}
