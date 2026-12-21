package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
)

// mw-gq6.568: mw bd waits for its turn and for quiet before it runs bd.

func TestBdWaitFlagAndEnvironment(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		env     string
		want    time.Duration
		left    []string
		wantErr bool
	}{
		{args: []string{"list"}, left: []string{"list"}},
		{args: []string{"--mw-wait", "30s", "list", "-n", "5"}, want: 30 * time.Second, left: []string{"list", "-n", "5"}},
		{args: []string{"--mw-wait=5s", "list"}, want: 5 * time.Second, left: []string{"list"}},
		{args: []string{"--mw-wait=0", "list"}, want: -1, left: []string{"list"}},
		{args: []string{"list"}, env: "45s", want: 45 * time.Second, left: []string{"list"}},
		{args: []string{"--mw-wait=9s", "list"}, env: "45s", want: 9 * time.Second, left: []string{"list"}},
		// Only the first argument is mw bd's: later ones belong to bd.
		{args: []string{"list", "--mw-wait", "30s"}, left: []string{"list", "--mw-wait", "30s"}},
		{args: []string{"--mw-wait=soon", "list"}, wantErr: true},
		{args: []string{"--mw-wait"}, wantErr: true},
		{args: []string{"list"}, env: "-3s", wantErr: true},
	} {
		got, left, err := bdWaitFrom(tc.args, tc.env)
		if (err != nil) != tc.wantErr || (err == nil && (got != tc.want || strings.Join(left, " ") != strings.Join(tc.left, " "))) {
			t.Errorf("%v env %q: got %s %v err %v, want %s %v (error %v)", tc.args, tc.env, got, left, err, tc.want, tc.left, tc.wantErr)
		}
	}
}

// fakeBdScript writes a bd that notes when it starts and ends, prints its
// arguments and a variable of its environment, and leaves with the status
// MW_FAKE_EXIT names.
func fakeBdScript(t *testing.T, dir string) (script, log string) {
	t.Helper()
	log = filepath.Join(dir, "log")
	script = filepath.Join(dir, "realbd")
	body := "#!/bin/sh\n" +
		"echo \"start $1\" >> " + log + "\n" +
		"sleep 0.3\n" +
		"echo \"end $1\" >> " + log + "\n" +
		"echo \"args:$* seen:$MW_FAKE_SEEN\"\n" +
		"exit ${MW_FAKE_EXIT:-0}\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script, log
}

func bdWorld(t *testing.T) (log string, procs *apptest.FakeUserProcesses) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	script, log := fakeBdScript(t, t.TempDir())
	t.Setenv(bdRealEnv, script)
	procs = apptest.NewFakeUserProcesses()
	real := newBdQuiet
	newBdQuiet = func() application.UserProcesses { return procs }
	t.Cleanup(func() { newBdQuiet = real })
	return log, procs
}

func TestTwoMwBdCommandsAtOnceRunOneAfterTheOther(t *testing.T) {
	log, _ := bdWorld(t)
	var wg sync.WaitGroup
	for _, id := range []string{"a", "b", "c"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if out, err := runMw(t, "bd", id); err != nil {
				t.Errorf("mw bd %s: %v\n%s", id, err, out)
			}
		}()
	}
	wg.Wait()
	said, _ := os.ReadFile(log)
	entries := strings.Split(strings.TrimSpace(string(said)), "\n")
	if len(entries) != 6 {
		t.Fatalf("want three starts and three ends, got %q", said)
	}
	// Each start is followed at once by the end of the same bd.
	for i := 0; i < len(entries); i += 2 {
		id := strings.TrimPrefix(entries[i], "start ")
		if entries[i] != "start "+id || entries[i+1] != "end "+id {
			t.Fatalf("bd ran together: %q", said)
		}
	}
}

func TestMwBdRunsBdWithTheEnvironmentAndExitStatusOfTheCaller(t *testing.T) {
	bdWorld(t)
	t.Setenv("MW_FAKE_SEEN", "yes")
	t.Setenv("MW_FAKE_EXIT", "3")
	out, err := runMw(t, "bd", "show", "x-1")
	if !strings.Contains(out, "args:show x-1 seen:yes") {
		t.Errorf("bd did not see its arguments and environment: %q", out)
	}
	exit, ok := err.(*handedOffExit)
	if !ok || exit.code != 3 {
		t.Errorf("want bd's status 3 back, got %v", err)
	}
}

func TestMwBdThatCannotGetQuietExitsNonZeroNamingTheBlocker(t *testing.T) {
	log, procs := bdWorld(t)
	procs.Start(application.Process{Pid: 4242, Argv: []string{"/usr/bin/mw", "sync"}})
	out, err := runMw(t, "bd", "--mw-wait", "1s", "list")
	if err == nil {
		t.Fatalf("mw bd ran beside a sync and left with 0:\n%s", out)
	}
	if !strings.Contains(out, "4242") || !strings.Contains(out, "mw sync") {
		t.Errorf("the failure should name the blocker, it said %q", out)
	}
	if _, statErr := os.Stat(log); statErr == nil {
		t.Errorf("bd was run beside the sync")
	}
	// mw-gq6.1021: it says which command to run again, and leaves with 1.
	if !strings.Contains(out, "run again: mw bd list") {
		t.Errorf("the failure should say which command to run again, it said %q", out)
	}
	if exit, ok := err.(*handedOffExit); !ok || exit.code != 1 {
		t.Errorf("want exit status 1, got %v", err)
	}
}

// mw-gq6.1129: a hold of a story a Builder has claimed is refused without
// --over-claim, with a fake bd behind mw bd.
func TestMwBdRefusesAHoldOfAClaimedStoryUnlessOverClaimWithAFakeBd(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	script := filepath.Join(dir, "realbd")
	body := "#!/bin/sh\n" +
		"echo \"$*\" >> " + log + "\n" +
		"case \"$*\" in *\" show \"*)\n" +
		"  echo '[{\"id\":\"x-1\",\"status\":\"in_progress\",\"assignee\":\"mw@cloud2\"}]'\n" +
		"esac\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(bdRealEnv, script)
	procs := apptest.NewFakeUserProcesses()
	real := newBdQuiet
	newBdQuiet = func() application.UserProcesses { return procs }
	t.Cleanup(func() { newBdQuiet = real })

	out, err := runMw(t, "bd", "--actor", "root", "update", "x-1", "--status", "deferred")
	if exit, ok := err.(*handedOffExit); !ok || exit.code != 1 {
		t.Fatalf("want exit 1, got %v\n%s", err, out)
	}
	for _, said := range []string{"x-1", "mw@cloud2", "--over-claim"} {
		if !strings.Contains(out, said) {
			t.Errorf("the refusal should say %q, it said %q", said, out)
		}
	}
	if ran, _ := os.ReadFile(log); strings.Contains(string(ran), "update") {
		t.Errorf("bd update was run: %q", ran)
	}

	if out, err := runMw(t, "bd", "--actor", "root", "update", "x-1", "--status", "deferred", "--over-claim", "amending"); err != nil {
		t.Fatalf("with --over-claim: %v\n%s", err, out)
	}
	ran, _ := os.ReadFile(log)
	if !strings.Contains(string(ran), "update x-1 --status deferred\n") || strings.Contains(string(ran), "update x-1 --status deferred --over") {
		t.Errorf("bd should be given the update without the flag, ran %q", ran)
	}
	if !strings.Contains(string(ran), "comments add x-1 OVER-CLAIM:") || !strings.Contains(string(ran), "amending") {
		t.Errorf("the why should be written on the bead, ran %q", ran)
	}
}

// mw-gq6.1504: an unbounded bd list of a big parent stalled bd for every seat on
// the host, so mw bd refuses it and names the bounded form.

// bdListWorld puts a fake bd behind mw bd that logs its arguments and, for a
// list with --json, prints as many beads as the parent has children (up to the
// limit it is given): "big" has 700, any other parent 3.
func bdListWorld(t *testing.T) (log string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	log = filepath.Join(dir, "log")
	script := filepath.Join(dir, "realbd")
	body := "#!/bin/sh\n" +
		"echo \"$*\" >> " + log + "\n" +
		"case \"$*\" in *\" --json\"*)\n" +
		"  n=3; case \"$*\" in *\"--parent big\"*) n=700;; esac\n" +
		"  lim=0; prev=\"\"; for a in \"$@\"; do if [ \"$prev\" = \"--limit\" ]; then lim=$a; fi; prev=$a; done\n" +
		"  if [ \"$lim\" -gt 0 ] && [ \"$lim\" -lt \"$n\" ]; then n=$lim; fi\n" +
		"  printf '['; i=0; while [ $i -lt $n ]; do [ $i -gt 0 ] && printf ','; printf '{\"id\":\"b-%s\"}' $i; i=$((i+1)); done; printf ']\\n';;\n" +
		"*) echo listed;;\n" +
		"esac\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(bdRealEnv, script)
	procs := apptest.NewFakeUserProcesses()
	real := newBdQuiet
	newBdQuiet = func() application.UserProcesses { return procs }
	t.Cleanup(func() { newBdQuiet = real })
	return log
}

func TestBdListOfABigParentWithNoLimitIsRefusedNamingTheBoundedForm(t *testing.T) {
	for _, args := range [][]string{
		{"bd", "list", "--parent", "big", "--all", "--limit", "0"},
		{"bd", "list", "--parent=big", "--all", "-n", "0"},
		{"bd", "-C", "/x", "list", "--all", "--parent", "big", "--limit=0"},
	} {
		log := bdListWorld(t)
		out, err := runMw(t, args...)
		if exit, ok := err.(*handedOffExit); !ok || exit.code != 1 {
			t.Fatalf("%v: want exit 1, got %v\n%s", args, err, out)
		}
		for _, said := range []string{"big", "--limit", "mw brief"} {
			if !strings.Contains(out, said) {
				t.Errorf("%v: the refusal should say %q, it said %q", args, said, out)
			}
		}
		ran, _ := os.ReadFile(log)
		for _, line := range strings.Split(strings.TrimSpace(string(ran)), "\n") {
			if strings.Contains(line, "list") && !strings.Contains(line, "--json") {
				t.Errorf("%v: the unbounded list was run: %q", args, line)
			}
		}
	}
}

func TestBdListWithASmallLimitOrOnASmallParentRunsAsBefore(t *testing.T) {
	for _, args := range [][]string{
		{"bd", "list", "--parent", "big", "--all", "--limit", "20"},
		{"bd", "list", "--parent", "big", "--all"},
		{"bd", "list", "--parent", "small", "--all", "--limit", "0"},
		{"bd", "list", "--all", "--limit", "0"},
	} {
		log := bdListWorld(t)
		out, err := runMw(t, args...)
		if err != nil || !strings.Contains(out, "listed") {
			t.Errorf("%v: want it run, got %v %q", args, err, out)
		}
		ran, _ := os.ReadFile(log)
		if !strings.Contains(string(ran), strings.Join(args[1:], " ")+"\n") {
			t.Errorf("%v: bd should have been given the list unchanged, ran %q", args, ran)
		}
	}
}

// A plain bd list --parent <epic>, a bd ready --parent <epic> and a list with a
// limit above 500 of an epic of over 500 children are refused at once naming mw
// brief, and nothing but the count is run (mw-gq6.1916, mw-gq6.994).
func TestBdListOrReadyOfAnEpicOfOver500ChildrenIsRefusedNamingMwBrief(t *testing.T) {
	for _, args := range [][]string{
		{"bd", "list", "--parent", "big"},
		{"bd", "list", "--parent=big"},
		{"bd", "list", "--parent", "big", "--json"},
		{"bd", "list", "--parent", "big", "--limit", "501"},
		{"bd", "ready", "--parent", "big"},
		{"bd", "ready", "--parent=big", "--unassigned"},
	} {
		log := bdListWorld(t)
		out, err := runMw(t, args...)
		if exit, ok := err.(*handedOffExit); !ok || exit.code != 1 {
			t.Fatalf("%v: want exit 1, got %v\n%s", args, err, out)
		}
		if !strings.Contains(out, "mw brief big") {
			t.Errorf("%v: the refusal should name mw brief big, it said %q", args, out)
		}
		ran, _ := os.ReadFile(log)
		for _, line := range strings.Split(strings.TrimSpace(string(ran)), "\n") {
			if !strings.Contains(line, "--limit 501 --json") {
				t.Errorf("%v: something but the count was run: %q", args, line)
			}
		}
	}
}

// An epic of 500 children or fewer, a bounded list and every other command run
// as before.
func TestBdListOrReadyOfAnEpicOf500ChildrenOrFewerRunsAsBefore(t *testing.T) {
	for _, args := range [][]string{
		{"bd", "list", "--parent", "small"},
		{"bd", "ready", "--parent", "small"},
		{"bd", "list", "--parent", "big", "--limit", "500"},
		{"bd", "list", "--parent", "big", "--all"},
		{"bd", "ready"},
		{"bd", "show", "big"},
	} {
		log := bdListWorld(t)
		out, err := runMw(t, args...)
		if err != nil {
			t.Errorf("%v: want it run, got %v %q", args, err, out)
		}
		ran, _ := os.ReadFile(log)
		if !strings.Contains(string(ran), strings.Join(args[1:], " ")+"\n") {
			t.Errorf("%v: bd should have been given the call unchanged, ran %q", args, ran)
		}
	}
}

// mw-gq6.2091: bd hands a parent's labels down to a child made with --parent, so
// mw bd adds --no-inherit-labels unless the caller says --inherit-labels.
func TestMwBdCreateUnderAParentSaysNoInheritLabelsUnlessAskedToInherit(t *testing.T) {
	bdWorld(t)
	for _, tc := range []struct {
		args       []string
		want, deny string
	}{
		{args: []string{"create", "a slice", "--parent", "mw-x.1", "-p", "3"}, want: "args:create a slice --parent mw-x.1 -p 3 --no-inherit-labels "},
		{args: []string{"create", "a slice", "--parent", "mw-x.1", "--inherit-labels"}, want: "args:create a slice --parent mw-x.1 ", deny: "inherit-labels"},
		{args: []string{"create", "a top bead"}, want: "args:create a top bead ", deny: "inherit-labels"},
	} {
		out, err := runMw(t, append([]string{"bd"}, tc.args...)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", tc.args, err, out)
		}
		if !strings.Contains(out, tc.want) {
			t.Errorf("%v: bd was run as %q, want it to say %q", tc.args, out, tc.want)
		}
		if tc.deny != "" && strings.Contains(out, tc.deny) {
			t.Errorf("%v: bd was run as %q, want no %q", tc.args, out, tc.deny)
		}
	}
}

// mw-gq6.2097: a comment written through mw bd that opens VERIFIED on a bead
// with a HOW TO CHECK IT and no VERIFIED records it as verified by his use, as a
// mw note did (mw-gq6.2094), so mw bd refuses it too.

// bdCommentsWorld puts a fake bd behind mw bd that logs its arguments and lists
// the comments of "waits" (a HOW TO CHECK IT, no VERIFIED) and "checked" (a HOW
// TO CHECK IT and a VERIFIED); any other bead has none.
func bdCommentsWorld(t *testing.T) (log string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	log = filepath.Join(dir, "log")
	script := filepath.Join(dir, "realbd")
	body := "#!/bin/sh\n" +
		"echo \"$*\" >> " + log + "\n" +
		"case \"$*\" in\n" +
		"*\"comments waits --json\"*) printf '%s\\n' '[{\"author\":\"b\",\"text\":\"Done.\\n\\nHOW TO CHECK IT, for the Governor:\\n1. Open it.\",\"created_at\":\"2026-12-21T05:00:00Z\"}]';;\n" +
		"*\"comments checked --json\"*) printf '%s\\n' '[{\"text\":\"HOW TO CHECK IT, for the Governor:\\n1. Open it.\",\"created_at\":\"2026-12-21T05:00:00Z\"},{\"text\":\"VERIFIED by his use\",\"created_at\":\"2026-12-21T06:00:00Z\"}]';;\n" +
		"*\"comments \"*\" --json\"*) echo '[]';;\n" +
		"esac\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(bdRealEnv, script)
	procs := apptest.NewFakeUserProcesses()
	real := newBdQuiet
	newBdQuiet = func() application.UserProcesses { return procs }
	t.Cleanup(func() { newBdQuiet = real })
	return log
}

func TestMwBdCommentsAddRefusesVerifiedOnABeadWaitingForHisUse(t *testing.T) {
	file := filepath.Join(t.TempDir(), "text")
	if err := os.WriteFile(file, []byte("VERIFIED by full run, all green"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		args    []string
		refused bool
	}{
		{"comments add", []string{"comments", "add", "waits", "VERIFIED by full run"}, true},
		{"comment", []string{"comment", "waits", "VERIFIED by full run"}, true},
		{"with a global flag", []string{"-C", "/vault", "comments", "add", "waits", "VERIFIED by full run"}, true},
		{"a text file", []string{"comments", "add", "waits", "-f", file}, true},
		{"a message flag", []string{"comments", "add", "waits", "-m", "VERIFIED: full run"}, true},
		{"his use said", []string{"comments", "add", "waits", "VERIFIED by his use"}, false},
		{"another first word", []string{"comments", "add", "waits", "CHECKED by full run"}, false},
		{"already verified", []string{"comments", "add", "checked", "VERIFIED by full run"}, false},
		{"no HOW TO CHECK IT", []string{"comments", "add", "plain", "VERIFIED by full run"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := bdCommentsWorld(t)
			out, err := runMw(t, append([]string{"bd"}, tc.args...)...)
			ran, _ := os.ReadFile(log)
			wrote := strings.Contains(string(ran), "add") || strings.HasPrefix(string(ran), "comment ") || strings.Contains(string(ran), "\ncomment ")
			if tc.refused {
				if exit, ok := err.(*handedOffExit); !ok || exit.code != 1 {
					t.Fatalf("want exit 1, got %v\n%s", err, out)
				}
				for _, said := range []string{"waits", application.VerifiedNoteSuggestion} {
					if !strings.Contains(out, said) {
						t.Errorf("the refusal should say %q, it said %q", said, out)
					}
				}
				if wrote {
					t.Errorf("bd wrote the comment: %q", ran)
				}
				return
			}
			if err != nil {
				t.Fatalf("want the comment written, got %v\n%s", err, out)
			}
			if !wrote {
				t.Errorf("bd was not asked to write the comment: %q", ran)
			}
		})
	}
}
