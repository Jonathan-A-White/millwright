package doctor_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/doctor"
)

// These tests drive real git against throwaway clones standing in for a host's
// rig checkouts, which had no core.fsync (mw-gq6.2196).

// roRigs is rig checkouts cloned from one origin, each holding a commit it has
// not pushed, as a Builder leaves one.
func roRigs(t *testing.T, names ...string) map[string]string {
	t.Helper()
	_, origin := aVaultDirtyVault(t)
	root := t.TempDir()
	rigs := map[string]string{}
	for _, name := range names {
		dir := filepath.Join(root, name)
		vdRun(t, root, "git", "clone", "-q", "--no-local", origin, dir)
		vdRun(t, dir, "git", "config", "user.name", "millwright test")
		vdRun(t, dir, "git", "config", "user.email", "test@millwright.invalid")
		vdWrite(t, dir, name+".txt", "unpushed "+name+"\n")
		vdRun(t, dir, "git", "add", "-A")
		vdRun(t, dir, "git", "commit", "-qm", "unpushed work")
		rigs[name] = dir
	}
	return rigs
}

// roFsync is the clone's own core.fsync, "" when it has none.
func roFsync(t *testing.T, dir string) string {
	t.Helper()
	config, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(config), "fsync") {
		return ""
	}
	return strings.TrimSpace(vdRun(t, dir, "git", "config", "--local", "--get", "core.fsync"))
}

func roProbe(t *testing.T, check *doctor.RigObjects, want application.Verdict, says ...string) string {
	t.Helper()
	verdict, reason := check.Probe(context.Background())
	if verdict != want {
		t.Fatalf("expected %s, got %s: %s", want, verdict, reason)
	}
	for _, s := range says {
		if !strings.Contains(reason, s) {
			t.Errorf("the reason does not say %q: %s", s, reason)
		}
	}
	return reason
}

func TestRigObjectsSetsCoreFsyncOnlyWhereACheckoutHasNone(t *testing.T) {
	rigs := roRigs(t, "lampas", "postern")
	vdRun(t, rigs["postern"], "git", "config", "core.fsync", "all")
	check := doctor.NewRigObjects(rigs, nil)

	reason := roProbe(t, check, application.DoctorFaulty, "core.fsync", "lampas", rigs["lampas"])
	if strings.Contains(reason, "postern") {
		t.Errorf("the reason names a checkout that has a value of its own: %s", reason)
	}
	if roFsync(t, rigs["lampas"]) != "" {
		t.Fatal("the probe changed the checkout")
	}
	if err := check.Cure(context.Background()); err != nil {
		t.Fatalf("Cure: %v", err)
	}
	if got := roFsync(t, rigs["lampas"]); got != "committed" {
		t.Errorf("expected core.fsync = committed, got %q", got)
	}
	if got := roFsync(t, rigs["postern"]); got != "all" {
		t.Errorf("expected the host's own value to be left, got %q", got)
	}
	if way := check.WayBack(); !strings.Contains(way, "git -C "+rigs["lampas"]+" config --unset core.fsync") || strings.Contains(way, rigs["postern"]) {
		t.Errorf("the way back is not that of what was changed: %s", way)
	}
	roProbe(t, doctor.NewRigObjects(rigs, nil), application.DoctorOK)
}

func TestRigObjectsCoversTheWorktreesOfACuredCheckout(t *testing.T) {
	rigs := roRigs(t, "millwright")
	worktree := filepath.Join(t.TempDir(), "mw-gq6.1")
	vdRun(t, rigs["millwright"], "git", "worktree", "add", "-q", "-b", "mw/mw-gq6.1", worktree)

	if err := doctor.NewRigObjects(rigs, nil).Cure(context.Background()); err != nil {
		t.Fatalf("Cure: %v", err)
	}
	if got := strings.TrimSpace(vdRun(t, worktree, "git", "config", "--get", "core.fsync")); got != "committed" {
		t.Errorf("expected the worktree to read committed, got %q", got)
	}
}

// roSnapshot is every file of the checkout but .git/config, by its content.
func roSnapshot(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	files := map[string][32]byte{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path == filepath.Join(dir, ".git", "config") {
			return err
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[path] = sha256.Sum256(content)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestRigObjectsNamesACheckoutWithEmptyObjectFilesAndMendsNothing(t *testing.T) {
	rigs := roRigs(t, "spell-forge")
	dir := rigs["spell-forge"]
	// What a power cut leaves: the unpushed commit and its file's blob empty.
	blob := strings.TrimSpace(vdRun(t, dir, "git", "rev-parse", "HEAD:spell-forge.txt"))
	voEmpty(t, dir, voHead(t, dir))
	voEmpty(t, dir, blob)
	held := roSnapshot(t, dir)
	check := doctor.NewRigObjects(rigs, nil)

	roProbe(t, check, application.DoctorFaulty, "spell-forge", dir, "2 empty git object file(s)",
		"docs/boost-bootstrap.md", "A rig checkout with empty git objects")
	err := check.Cure(context.Background())
	if err == nil || !strings.Contains(err.Error(), dir) || !strings.Contains(err.Error(), "A rig checkout with empty git objects") {
		t.Errorf("expected the cure to say it mended nothing and how to, got %v", err)
	}
	if now := roSnapshot(t, dir); !reflect.DeepEqual(held, now) {
		t.Errorf("the cure changed something besides .git/config: %d files before, %d after", len(held), len(now))
	}
	if got := roFsync(t, dir); got != "committed" {
		t.Errorf("expected core.fsync = committed all the same, got %q", got)
	}
	// The setting done, the empty files are still named.
	roProbe(t, doctor.NewRigObjects(rigs, nil), application.DoctorFaulty, "2 empty git object file(s)")
}

func TestRigObjectsNamesACheckoutItCannotReadAndStillCuresTheOthers(t *testing.T) {
	rigs := roRigs(t, "broken", "lampas")
	vdWrite(t, rigs["broken"], ".git/config", "[core\n")
	plain := t.TempDir()
	rigs["plain"] = plain
	rigs["absent"] = filepath.Join(plain, "nothing", "here")
	check := doctor.NewRigObjects(rigs, nil)

	reason := roProbe(t, check, application.DoctorFaulty, "lampas", "broken", rigs["broken"])
	if strings.Contains(reason, "plain") || strings.Contains(reason, "absent") {
		t.Errorf("a rig that is no clone here is named: %s", reason)
	}
	if err := check.Cure(context.Background()); err != nil {
		t.Fatalf("Cure: %v", err)
	}
	if got := roFsync(t, rigs["lampas"]); got != "committed" {
		t.Errorf("expected the readable checkout cured, got %q", got)
	}
	if entries, err := os.ReadDir(plain); err != nil || len(entries) != 0 {
		t.Errorf("the directory that is no clone was written to: %v %v", entries, err)
	}
	roProbe(t, doctor.NewRigObjects(rigs, nil), application.DoctorCannotTell, "broken", rigs["broken"])
}

func TestRigObjectsNamesADirectoryItMayNotOpen(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root opens every directory")
	}
	rigs := roRigs(t, "lampas", "shut")
	if err := os.Chmod(rigs["shut"], 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(rigs["shut"], 0o755) })
	check := doctor.NewRigObjects(rigs, nil)

	roProbe(t, check, application.DoctorFaulty, "lampas", "shut")
	if err := check.Cure(context.Background()); err != nil {
		t.Fatalf("Cure: %v", err)
	}
	if got := roFsync(t, rigs["lampas"]); got != "committed" {
		t.Errorf("expected the readable checkout cured, got %q", got)
	}
}

func TestRigObjectsCannotTellWhereTheRigsCannotBeRead(t *testing.T) {
	check := doctor.NewRigObjects(nil, errors.New("config.toml: bad [rigs]"))
	roProbe(t, check, application.DoctorCannotTell, "bad [rigs]")
	if err := check.Cure(context.Background()); err == nil {
		t.Error("expected the cure to fail")
	}
}
