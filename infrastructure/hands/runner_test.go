package hands_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/hands"
	"github.com/Jonathan-A-White/millwright/internal/hangguard"
)

// standIn writes an executable shell script and returns its path.
func standIn(t *testing.T, name, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-ins are shell scripts")
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func userJob(run string) application.HandsJob {
	return application.HandsJob{Request: domain.HandsRequest{Bead: "mw-1", ID: "s", Host: "desktop", As: "user", Run: run}}
}

// A user step here is sh -c: its output and errors together, and its exit
// status.
func TestRunnerRunsAUserStepHere(t *testing.T) {
	runner := hands.NewRunner("/usr/local/sbin/mw-hands-root")

	outcome, err := runner.Run(context.Background(), userJob("echo out; echo err >&2; exit 4"))
	if err != nil {
		t.Fatalf("running: %v", err)
	}
	if outcome.Exit != 4 || !strings.Contains(outcome.Output, "out") || !strings.Contains(outcome.Output, "err") {
		t.Fatalf("expected exit 4 with both streams, got %+v", outcome)
	}
}

// A step past its limit is stopped, everything it started with it.
func TestRunnerStopsAStepAtItsLimit(t *testing.T) {
	runner := hands.NewRunner("/usr/local/sbin/mw-hands-root")

	// The sleep outlasts the hang guard: a run that waited for it is ended by the
	// guard, not by its limit.
	//
	// The output must hold "begun", and a loaded host can take longer than a
	// short limit to start the step and print (mw-gq6.922). The step leaves a
	// mark once it has printed: until a run leaves it, run again with a longer
	// limit, and judge the last run whole (mw-gq6.2337). The mark, not the
	// output, decides: a run that lost its output is not run again.
	type ran struct {
		outcome application.HandsOutcome
		err     error
	}
	var got ran
	for _, limit := range []time.Duration{2 * time.Second, 30 * time.Second} {
		runner.UserLimit = limit
		printed := filepath.Join(t.TempDir(), "printed")
		got = hangguard.Call(t, "the step", func() ran {
			outcome, err := runner.Run(context.Background(), userJob("echo begun; : >"+printed+"; sleep 600"))
			return ran{outcome, err}
		})
		if _, err := os.Stat(printed); err == nil {
			break
		}
	}
	outcome, err := got.outcome, got.err
	if err != nil {
		t.Fatalf("running: %v", err)
	}
	if outcome.Exit != 124 || !strings.Contains(outcome.Output, "begun") || !strings.Contains(outcome.Output, "gave up on step s after "+runner.UserLimit.String()) {
		t.Fatalf("expected the step stopped, exit 124, got %+v", outcome)
	}
}

// A user step stopped at its limit says what to do next: a step that waits
// at a screen must detach what it opens (mw-gq6.809).
func TestRunnerTellsAUserStepAtItsLimitToDetachWhatItOpens(t *testing.T) {
	runner := hands.NewRunner("/usr/local/sbin/mw-hands-root")
	runner.UserLimit = 300 * time.Millisecond

	outcome, err := runner.Run(context.Background(), userJob("sleep 30"))
	if err != nil {
		t.Fatalf("running: %v", err)
	}
	if outcome.Exit != 124 {
		t.Fatalf("expected exit 124, got %+v", outcome)
	}
	for _, want := range []string{"gave up on step s after 300ms", "must detach what it opens (nohup"} {
		if !strings.Contains(outcome.Output, want) {
			t.Fatalf("expected %q in the output, got %q", want, outcome.Output)
		}
	}
}

// A root step here goes to mw-hands-root through sudo -n, the whole request
// on its standard input, for the helper to check again.
func TestRunnerHandsARootStepToTheHelperThroughSudo(t *testing.T) {
	dir := t.TempDir()
	sudo := standIn(t, "sudo", `echo "$*" > `+dir+`/args
cat > `+dir+`/stdin
echo "root ran"
exit 5
`)
	runner := hands.NewRunner("/usr/local/sbin/mw-hands-root")
	runner.Sudo = sudo
	req := domain.HandsRequest{Bead: "mw-1", ID: "linger", Host: "desktop", As: "root", Run: "loginctl enable-linger jwhite",
		SHA256: "ab", ApprovedAt: 1790000000, Sig: "3044"}

	outcome, err := runner.Run(context.Background(), application.HandsJob{Request: req})
	if err != nil {
		t.Fatalf("running: %v", err)
	}
	if outcome.Exit != 5 || strings.TrimSpace(outcome.Output) != "root ran" {
		t.Fatalf("expected the helper's own status and output, got %+v", outcome)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	if strings.TrimSpace(string(args)) != "-n /usr/local/sbin/mw-hands-root" {
		t.Fatalf("expected sudo -n <helper> and nothing else, got %q", args)
	}
	var sent domain.HandsRequest
	stdin, _ := os.ReadFile(filepath.Join(dir, "stdin"))
	if err := json.Unmarshal(stdin, &sent); err != nil || sent != req {
		t.Fatalf("expected the request on the helper's standard input, got %s: %v", stdin, err)
	}
}

// A step for another host goes over its ssh prefix, the commands quoted so
// the far shell runs exactly the approved text; a root step's request rides
// ssh's standard input to the far side's sudo -n helper.
func TestRunnerReachesAnotherHostOverItsSSHPrefix(t *testing.T) {
	dir := t.TempDir()
	// The stand-in for ssh does what ssh does with its last argument: hand it
	// to a shell on the far side, which here is this one.
	ssh := standIn(t, "ssh", `for last in "$@"; do :; done
printf '%s\n' "$@" > `+dir+`/args
exec sh -c "$last"
`)
	runner := hands.NewRunner("/usr/local/sbin/mw-hands-root")
	run := `printf '%s|%s\n' "it's" "$((1+1)) \"quoted\""; echo 'single'`

	here, err := runner.Run(context.Background(), userJob(run))
	if err != nil {
		t.Fatal(err)
	}
	job := userJob(run)
	job.Request.Host = "laptop"
	job.Remote = []string{ssh, "laptop"}
	there, err := runner.Run(context.Background(), job)
	if err != nil {
		t.Fatalf("running over ssh: %v", err)
	}
	if there.Output != here.Output || there.Exit != 0 {
		t.Fatalf("expected the far side to run exactly the text run here\nhere:  %q\nthere: %q", here.Output, there.Output)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	if !strings.HasPrefix(string(args), "laptop\nsh -c '") {
		t.Fatalf("expected ssh laptop 'sh -c <quoted>', got %q", args)
	}

	root := application.HandsJob{
		Request: domain.HandsRequest{Bead: "mw-1", ID: "r", Host: "laptop", As: "root", Run: "true"},
		Remote: []string{standIn(t, "ssh-root", `for last in "$@"; do :; done
printf '%s' "$last" > `+dir+`/remote
cat > `+dir+`/rootstdin
`), "root@laptop"},
	}
	if _, err := runner.Run(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	remote, _ := os.ReadFile(filepath.Join(dir, "remote"))
	if string(remote) != "sudo -n '/usr/local/sbin/mw-hands-root'" {
		t.Fatalf("expected the far side's sudo -n helper, got %q", remote)
	}
	if stdin, _ := os.ReadFile(filepath.Join(dir, "rootstdin")); !strings.Contains(string(stdin), `"as":"root"`) {
		t.Fatalf("expected the request on ssh's standard input, got %q", stdin)
	}
}

func TestVerifierIsTheOneCheckMwHandsRootMakes(t *testing.T) {
	const (
		sha = "2d74974c1cc77dd9faa271dc7c6b18dd690aa369c2cba8c5067b3c56bf42fe14"
		key = "03f01d6b9018ab421dd410404cb869072065522bf85734008f105cf385a023a80f"
		sig = "3044022044fb7a49fdaeda2ff47ed5d2d70d9371399740dd4dca94c8bcd2efe3ca2a8d4602200d029784332f7d32334d7bf3c8cdcabda8ed381fcbf0799826ec460262c06bb3"
	)
	if err := (hands.Verifier{}).VerifyApproval(key, sha, 1790000000, sig); err != nil {
		t.Fatalf("expected postern's vector to verify, got %v", err)
	}
	if err := (hands.Verifier{}).VerifyApproval(key, sha, 1790000001, sig); err == nil {
		t.Fatal("expected another time refused")
	}
}

// A user step over a prefix that logs in as root would be a root step no
// mw-hands-root ever checked: the runner refuses it before running anything.
func TestRunnerRefusesAUserStepOverARootLogin(t *testing.T) {
	for _, prefix := range [][]string{
		{"ssh", "root@allmymind.org"},
		{"ssh", "-l", "root", "allmymind.org"},
		{"ssh", "-lroot", "allmymind.org"},
	} {
		job := userJob("id -u")
		job.Request.Host = "vps"
		job.Remote = prefix
		_, err := hands.NewRunner("/usr/local/sbin/mw-hands-root").Run(context.Background(), job)
		if err == nil || !strings.Contains(err.Error(), "non-root login") {
			t.Fatalf("%v: expected a user step over a root login to be refused, got %v", prefix, err)
		}
	}
}

// A user step finds mw where every host installs it, ~/.local/bin, though
// the PATH mw was started with (postern-backend.service's, a systemd user
// service's) lacks it: his cloud-table step ended exit 127 on `mw cloud
// check` (mw-gq6.458).
func TestRunnerFindsMwInTheUsersLocalBinForAUserStep(t *testing.T) {
	home := t.TempDir()
	mw := filepath.Join(home, ".local", "bin", "mw")
	if err := os.MkdirAll(filepath.Dir(mw), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mw, []byte("#!/bin/sh\necho mw ran\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")

	outcome, err := hands.NewRunner("/usr/local/sbin/mw-hands-root").Run(context.Background(), userJob("command -v mw && mw"))
	if err != nil {
		t.Fatalf("running: %v", err)
	}
	if outcome.Exit != 0 || !strings.Contains(outcome.Output, mw+"\nmw ran") {
		t.Fatalf("expected the step to find %s and run it, got %+v", mw, outcome)
	}
}

// The PATH a user step gets is the one documented on the runner and in mw
// hands add's help: ~/.local/bin, ~/go/bin and /usr/local/go/bin ahead of the
// PATH mw has, here and over ssh alike.
func TestAUserStepGetsTheDocumentedPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	want := home + "/.local/bin:" + home + "/go/bin:/usr/local/go/bin:/usr/bin:/bin\n"
	if got := strings.ReplaceAll(hands.UserStepPath, "~", home) + ":/usr/bin:/bin\n"; got != want {
		t.Fatalf("expected the documented PATH %q, got %q", want, got)
	}

	runner := hands.NewRunner("/usr/local/sbin/mw-hands-root")
	here, err := runner.Run(context.Background(), userJob(`echo "$PATH"`))
	if err != nil {
		t.Fatal(err)
	}
	if here.Output != want {
		t.Fatalf("expected a user step here to get PATH %q, got %q", want, here.Output)
	}

	job := userJob(`echo "$PATH"`)
	job.Request.Host = "laptop"
	job.Remote = []string{standIn(t, "ssh", `for last in "$@"; do :; done
exec sh -c "$last"
`), "laptop"}
	there, err := runner.Run(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	if there.Output != want {
		t.Fatalf("expected a user step over ssh to get PATH %q, got %q", want, there.Output)
	}
}

// Finds looks where a user step would: mw in ~/.local/bin only is found, a
// program nowhere is not.
func TestRunnerFindsWhatAUserStepWouldFind(t *testing.T) {
	home := t.TempDir()
	mw := filepath.Join(home, ".local", "bin", "mw")
	if err := os.MkdirAll(filepath.Dir(mw), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mw, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin")
	runner := hands.NewRunner("/usr/local/sbin/mw-hands-root")
	if !runner.Finds("mw") {
		t.Fatal("expected mw found in ~/.local/bin")
	}
	if runner.Finds("no-such-program-mw-gq6-458") {
		t.Fatal("expected a program nowhere not found")
	}
}
