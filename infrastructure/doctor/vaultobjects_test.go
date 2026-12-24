package doctor_test

import (
	"context"
	"crypto/sha256"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/infrastructure/doctor"
	"github.com/Jonathan-A-White/millwright/infrastructure/gittest"
)

// These tests drive real git against throwaway clones, and leave a clone as a
// power cut left the Yoga's on 2026-12-24: the newest objects it had pulled
// empty files, HEAD's commit among them, and one pulled file 0 bytes.

// voVault is a vault clone that has just pulled a commit it did not make, with
// the bare origin it pulled from and a second clone the commit came from. The
// clone has no core.fsync of its own.
type voVault struct {
	clone, origin, other string
	// before and pulled are HEAD before the pull and after it.
	before, pulled string
}

// voHandoff is the file the pulled commit brings.
const voHandoff = "seats/mayor/handoff.md"

const voHandoffText = "handoff 1346\n"

func aPulledVault(t *testing.T) voVault {
	t.Helper()
	other, origin := aVaultDirtyVault(t)
	root := t.TempDir()
	v := voVault{origin: origin, other: other, clone: filepath.Join(root, "vault")}
	// --no-local: a local clone hardlinks the origin's objects, and emptying
	// one here would empty the origin's too.
	vdRun(t, root, "git", "clone", "-q", "--no-local", origin, v.clone)
	vdRun(t, v.clone, "git", "config", "user.name", "millwright test")
	vdRun(t, v.clone, "git", "config", "user.email", "test@millwright.invalid")
	v.before = voHead(t, v.clone)

	vdWrite(t, other, voHandoff, voHandoffText)
	vdWrite(t, other, "runs/mw-i80dx.3/result.json", `{"ok":false}`+"\n")
	vdRun(t, other, "git", "add", "-A")
	vdRun(t, other, "git", "commit", "-qm", "a handoff")
	vdRun(t, other, "git", "push", "-q", "origin", "main")
	vdRun(t, v.clone, "git", "pull", "-q")
	v.pulled = voHead(t, v.clone)
	return v
}

func voHead(t *testing.T, dir string) string {
	t.Helper()
	return strings.TrimSpace(vdRun(t, dir, "git", "rev-parse", "HEAD"))
}

// voEmpty leaves the loose object named an empty file and returns its path
// within the object store.
func voEmpty(t *testing.T, clone, id string) string {
	t.Helper()
	rel := filepath.Join(id[:2], id[2:])
	path := filepath.Join(clone, ".git", "objects", rel)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the object %s is not loose, so it cannot be emptied: %v", id, err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	return rel
}

// voPowerCut empties what the Yoga lost: HEAD's commit, the pulled file's
// object and the file itself. It returns the emptied objects' paths.
func voPowerCut(t *testing.T, v voVault) []string {
	t.Helper()
	blob := strings.TrimSpace(vdRun(t, v.clone, "git", "rev-parse", "HEAD:"+voHandoff))
	rels := []string{voEmpty(t, v.clone, v.pulled), voEmpty(t, v.clone, blob)}
	if err := os.Truncate(filepath.Join(v.clone, voHandoff), 0); err != nil {
		t.Fatal(err)
	}
	return rels
}

// voCannotStatus holds that git status fails in the clone as it failed on the
// Yoga.
func voCannotStatus(t *testing.T, clone string) {
	t.Helper()
	cmd := gittest.Command("git", "-C", clone, "status", "--porcelain")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "is empty") {
		t.Fatalf("expected git status to fail on an empty object, got %v: %s", err, out)
	}
}

// voAside is the one directory beside the clone the cure moved things to.
func voAside(t *testing.T, clone string) string {
	t.Helper()
	found, err := filepath.Glob(clone + ".empty-objects-*")
	if err != nil || len(found) != 1 {
		t.Fatalf("expected one aside directory beside %s, got %v (%v)", clone, found, err)
	}
	return found[0]
}

// voSnapshot is every file under the clone's parent directory, by its content.
func voSnapshot(t *testing.T, clone string) map[string][32]byte {
	t.Helper()
	files := map[string][32]byte{}
	err := filepath.WalkDir(filepath.Dir(clone), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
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

// voRefused runs the cure on a vault it must leave alone, and holds that it
// changed nothing and said why and the step.
func voRefused(t *testing.T, clone string, why ...string) {
	t.Helper()
	check := doctor.NewVaultObjects(clone)
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorFaulty {
		t.Fatalf("expected faulty, got %s: %s", verdict, reason)
	}
	held := voSnapshot(t, clone)
	err := check.Cure(context.Background())
	if err == nil {
		t.Fatalf("expected the cure to refuse")
	}
	for _, want := range append(why, "nothing was changed", "step: ") {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not say %q: %v", want, err)
		}
	}
	if now := voSnapshot(t, clone); !reflect.DeepEqual(held, now) {
		for path, sum := range now {
			if held[path] != sum {
				t.Errorf("the refused cure made or changed %s", path)
			}
		}
		for path := range held {
			if _, ok := now[path]; !ok {
				t.Errorf("the refused cure removed %s", path)
			}
		}
	}
}

func voMended(t *testing.T, v voVault) string {
	t.Helper()
	check := doctor.NewVaultObjects(v.clone)
	verdict, reason := check.Probe(context.Background())
	if err := check.Cure(context.Background()); err != nil {
		t.Fatalf("Cure: %v", err)
	}
	if status := vdRun(t, v.clone, "git", "status", "--porcelain"); status != "" {
		t.Fatalf("expected a clean vault, git status says: %s", status)
	}
	if verdict != application.DoctorFaulty || !strings.Contains(reason, "empty git object") {
		t.Fatalf("expected faulty naming the empty objects, got %s: %s", verdict, reason)
	}
	originTip := strings.TrimSpace(vdRun(t, v.origin, "git", "rev-parse", "main"))
	if head := voHead(t, v.clone); head != originTip {
		t.Fatalf("expected HEAD at origin's %s, got %s", originTip, head)
	}
	vdRun(t, v.clone, "git", "fsck", "--connectivity-only", "--no-progress")
	if verdict, reason := doctor.NewVaultObjects(v.clone).Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected a second run to find nothing to do, got %s: %s", verdict, reason)
	}
	return check.WayBack()
}

func TestVaultObjectsMendsAHeadCommitObjectLeftEmpty(t *testing.T) {
	v := aPulledVault(t)
	rel := voEmpty(t, v.clone, v.pulled)
	voCannotStatus(t, v.clone)

	wayBack := voMended(t, v)

	aside := voAside(t, v.clone)
	info, err := os.Stat(filepath.Join(aside, "objects", rel))
	if err != nil || info.Size() != 0 {
		t.Fatalf("expected the empty object kept in %s, got %v (%v)", aside, info, err)
	}
	if !strings.Contains(wayBack, aside) {
		t.Errorf("the way back does not name %s: %s", aside, wayBack)
	}
}

func TestVaultObjectsRestoresAPulledFileLeftEmptyAndKeepsTheEmptyOneAside(t *testing.T) {
	v := aPulledVault(t)
	rels := voPowerCut(t, v)
	// Origin has moved on since the pull the power cut followed.
	vdWrite(t, v.other, "seats/mayor/later.md", "later\n")
	vdRun(t, v.other, "git", "add", "-A")
	vdRun(t, v.other, "git", "commit", "-qm", "later")
	vdRun(t, v.other, "git", "push", "-q", "origin", "main")
	voCannotStatus(t, v.clone)

	voMended(t, v)

	got, err := os.ReadFile(filepath.Join(v.clone, voHandoff))
	if err != nil || string(got) != voHandoffText {
		t.Fatalf("expected the handoff restored, got %q (%v)", got, err)
	}
	aside := voAside(t, v.clone)
	for _, kept := range []string{
		filepath.Join(aside, "objects", rels[0]),
		filepath.Join(aside, "objects", rels[1]),
		filepath.Join(aside, "files", voHandoff),
	} {
		if info, err := os.Stat(kept); err != nil || info.Size() != 0 {
			t.Errorf("expected the empty %s kept aside, got %v (%v)", kept, info, err)
		}
	}
}

func TestVaultObjectsMendsWhenEveryNewObjectIsEmpty(t *testing.T) {
	v := aPulledVault(t)
	listed := vdRun(t, v.clone, "git", "rev-list", "--objects", v.before+".."+v.pulled)
	for _, line := range strings.Split(strings.TrimSpace(listed), "\n") {
		id, _, _ := strings.Cut(line, " ")
		voEmpty(t, v.clone, id)
	}
	voCannotStatus(t, v.clone)

	voMended(t, v)
}

func TestVaultObjectsMendsAnEmptyPack(t *testing.T) {
	v := aPulledVault(t)
	packs, err := filepath.Glob(filepath.Join(v.clone, ".git", "objects", "pack", "*.pack"))
	if err != nil || len(packs) == 0 {
		t.Fatalf("expected the clone to hold a pack, got %v (%v)", packs, err)
	}
	for _, pack := range packs {
		if err := os.Chmod(pack, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(pack, 0); err != nil {
			t.Fatal(err)
		}
	}

	voMended(t, v)

	aside := voAside(t, v.clone)
	for _, pack := range packs {
		for _, name := range []string{filepath.Base(pack), strings.TrimSuffix(filepath.Base(pack), ".pack") + ".idx"} {
			if _, err := os.Stat(filepath.Join(aside, "objects", "pack", name)); err != nil {
				t.Errorf("expected %s kept aside: %v", name, err)
			}
		}
	}
}

func TestVaultObjectsChangesNothingWhenTheVaultHoldsACommitOriginDoesNot(t *testing.T) {
	v := aPulledVault(t)
	vdWrite(t, v.clone, "seats/mayor/local.md", "not pushed\n")
	vdRun(t, v.clone, "git", "add", "-A")
	vdRun(t, v.clone, "git", "commit", "-qm", "local work")
	local := voHead(t, v.clone)
	voEmpty(t, v.clone, v.pulled)

	voRefused(t, v.clone, local[:7], "origin does not have")
}

func TestVaultObjectsChangesNothingWhenTheEmptyCommitIsOneOriginDoesNotHave(t *testing.T) {
	v := aPulledVault(t)
	vdWrite(t, v.clone, "seats/mayor/local.md", "not pushed\n")
	vdRun(t, v.clone, "git", "add", "-A")
	vdRun(t, v.clone, "git", "commit", "-qm", "local work")
	local := voHead(t, v.clone)
	voEmpty(t, v.clone, local)

	voRefused(t, v.clone, local[:7], "origin does not have")
}

func TestVaultObjectsChangesNothingWhenOriginCannotBeAsked(t *testing.T) {
	v := aPulledVault(t)
	voEmpty(t, v.clone, v.pulled)
	vdRun(t, v.clone, "git", "config", "remote.origin.url", filepath.Join(t.TempDir(), "gone.git"))

	voRefused(t, v.clone, "cannot be told")
}

func TestVaultObjectsChangesNothingWhenAFileDiffersFromItsStagedCopyAndOrigins(t *testing.T) {
	v := aPulledVault(t)
	voEmpty(t, v.clone, v.pulled)
	vdWrite(t, v.clone, "seats/builder/rigs/millwright.md", "edited here\n")

	voRefused(t, v.clone, "seats/builder/rigs/millwright.md")
}

func TestVaultObjectsChangesNothingWhenAChangeIsStagedAndNotCommitted(t *testing.T) {
	v := aPulledVault(t)
	vdWrite(t, v.clone, "seats/builder/rigs/millwright.md", "staged here\n")
	vdRun(t, v.clone, "git", "add", "-A")
	voEmpty(t, v.clone, v.pulled)

	voRefused(t, v.clone, "seats/builder/rigs/millwright.md", "staged")
}

func TestVaultObjectsSetsCoreFsyncWhereItIsMissing(t *testing.T) {
	v := aPulledVault(t)
	check := doctor.NewVaultObjects(v.clone)
	verdict, reason := check.Probe(context.Background())
	if verdict != application.DoctorFaulty || !strings.Contains(reason, "core.fsync") {
		t.Fatalf("expected faulty naming core.fsync, got %s: %s", verdict, reason)
	}
	if err := check.Cure(context.Background()); err != nil {
		t.Fatalf("Cure: %v", err)
	}
	if got := strings.TrimSpace(vdRun(t, v.clone, "git", "config", "--local", "--get", "core.fsync")); got != "committed" {
		t.Fatalf("expected core.fsync committed, got %q", got)
	}
	if !strings.Contains(check.WayBack(), "config --unset core.fsync") {
		t.Errorf("the way back does not unset core.fsync: %s", check.WayBack())
	}
	if verdict, reason := doctor.NewVaultObjects(v.clone).Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected a second run to find nothing to do, got %s: %s", verdict, reason)
	}
}

func TestVaultObjectsLeavesACoreFsyncTheHostChose(t *testing.T) {
	v := aPulledVault(t)
	vdRun(t, v.clone, "git", "config", "core.fsync", "all")
	if verdict, reason := doctor.NewVaultObjects(v.clone).Probe(context.Background()); verdict != application.DoctorOK {
		t.Fatalf("expected ok, got %s: %s", verdict, reason)
	}
}

func TestVaultObjectsIsOKWhereTheVaultIsNoClone(t *testing.T) {
	verdict, reason := doctor.NewVaultObjects(t.TempDir()).Probe(context.Background())
	if verdict != application.DoctorOK || !strings.HasPrefix(reason, "n/a") {
		t.Fatalf("expected ok, n/a, got %s: %s", verdict, reason)
	}
}
