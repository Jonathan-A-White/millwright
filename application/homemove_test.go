package application_test

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
)

// The clock of every move here, and the times the machines report.
var (
	moveAt     = time.Date(2026, 9, 29, 14, 0, 0, 0, time.UTC)
	backupAt   = time.Date(2026, 9, 29, 13, 37, 19, 0, time.UTC)
	postern    = time.Date(2026, 9, 29, 13, 52, 0, 0, time.UTC)
	vaultDir   = "/home/jwhite/millwright-vault"
	asideMoved = application.AsideMove{
		From: vaultDir + "/.beads/embeddeddolt",
		To:   "/home/jwhite/beads-embeddeddolt-aside-20260929T140000Z",
	}
	// doltMoved is the directory dolt-beads serves, set aside beside the other one.
	doltMoved = application.AsideMove{
		From: vaultDir + "/.beads/dolt",
		To:   "/home/jwhite/beads-dolt-aside-20260929T140000Z",
	}
)

// moveWorld is every machine a move reaches — ssh, GitHub, bd, git, systemctl,
// the backend, the vault's bin/mayor-up — as one stand-in that writes the command
// it stands for into calls, so a test reads what ran, in order.
type moveWorld struct {
	*apptest.FakeVaultFiles
	*apptest.FakeMailbox
	calls []string

	// What the machines answer.
	oldHomeUp   bool
	hasEmbedded bool
	// hasDolt is a .beads/dolt on this host, the directory dolt-beads serves.
	hasDolt   bool
	installed map[string]bool
	running   map[string]bool
	beads     int
	// oldBeads is what bd counts on the old home, in a planned move.
	oldBeads     int
	mayorStarted bool
	hasIndex     bool
	// The old home, when the move is planned: whether its Mayor hands off, and the
	// units it has.
	mayorStays   bool
	handoffMail  string
	oldInstalled map[string]bool
	// workDir is the unit's WorkingDirectory, the data dir it serves; the vault's
	// .beads/dolt when empty.
	workDir string
	// beadsUser is the BEADS_DOLT_SERVER_USER the move sees: "beads" when empty, "none"
	// for no user set.
	beadsUser string
	// failAt is a call that fails, once it has been made and written down.
	failAt string
	// written is the last home file written.
	written domain.HomeRecord
	// afterWrite runs just after the home file is written, as a stand-in for
	// the move being told to stop at that moment.
	afterWrite func()
}

func newMoveWorld() *moveWorld {
	return &moveWorld{
		FakeVaultFiles: &apptest.FakeVaultFiles{HeadSHA: "abc1234"},
		FakeMailbox:    apptest.NewFakeMailbox(),
		hasEmbedded:    true,
		installed:      map[string]bool{application.DoltBeadsUnit: true, application.PosternBackendUnit: true},
		running:        map[string]bool{},
		beads:          4422,
		oldBeads:       4422,
		mayorStarted:   true,
		hasIndex:       true,
		oldInstalled:   map[string]bool{application.DoltBeadsUnit: true, application.PosternBackendUnit: true},
	}
}

// did writes a call down and says whether it is the one told to fail.
func (w *moveWorld) did(call string) error {
	w.calls = append(w.calls, call)
	if call == w.failAt {
		return errors.New("stand-in: " + call + " failed")
	}
	return nil
}

func (w *moveWorld) OldHomeAnswers(_ context.Context, ssh []string, wait time.Duration) (bool, error) {
	if wait != 10*time.Second {
		return false, errors.New("the wait is 10 s")
	}
	return w.oldHomeUp, w.did(strings.Join(ssh, " "))
}

func (w *moveWorld) BackupTime(context.Context) (time.Time, error) {
	return backupAt, w.did("git: read refs/dolt/data time")
}

func (w *moveWorld) SetBeadsAside(_ context.Context, stamp string) (application.AsideMove, error) {
	if stamp != "20260929T140000Z" {
		return application.AsideMove{}, errors.New("the stamp is the move's time: " + stamp)
	}
	if err := w.did("aside .beads/embeddeddolt"); err != nil || !w.hasEmbedded {
		return application.AsideMove{}, err
	}
	return asideMoved, nil
}

// SetDoltAside writes a call down only when there is a .beads/dolt to set aside.
func (w *moveWorld) SetDoltAside(_ context.Context, stamp string) (application.AsideMove, error) {
	if stamp != "20260929T140000Z" {
		return application.AsideMove{}, errors.New("the stamp is the move's time: " + stamp)
	}
	if !w.hasDolt {
		return application.AsideMove{}, nil
	}
	return doltMoved, w.did("aside .beads/dolt")
}

func (w *moveWorld) BootstrapBeads(context.Context) error { return w.did("bd bootstrap --yes") }

func (w *moveWorld) RestoreBeadsConfig(context.Context) error {
	return w.did("git checkout -- .beads/config.yaml")
}

func (w *moveWorld) BeadsCount(context.Context) (int, error) {
	return w.beads, w.did("bd count")
}

func (w *moveWorld) UnitInstalled(_ context.Context, unit string) (bool, error) {
	return w.installed[unit], w.did("systemctl installed? " + unit)
}

func (w *moveWorld) UnitWorkingDirectory(_ context.Context, unit string) (string, error) {
	dir := w.workDir
	if dir == "" {
		dir = vaultDir + "/.beads/dolt"
	}
	return dir, w.did("systemctl show " + unit + " WorkingDirectory")
}

func (w *moveWorld) EmptyDataDir(_ context.Context, dir string) error {
	return w.did("empty data dir " + dir)
}

func (w *moveWorld) BeadsServerAnswers(_ context.Context, wait time.Duration) error {
	if wait != 2*time.Minute {
		return errors.New("the wait is 2 minutes: a started server on a fresh data dir can need a minute to load")
	}
	return w.did("wait for the beads server")
}

// CreateBeadsUser writes one call down; the user it answers with is beadsUser, "beads"
// when unset, and the root user or none is the step skipped.
func (w *moveWorld) CreateBeadsUser(context.Context) (string, bool, error) {
	user := w.beadsUser
	switch user {
	case "":
		user = "beads"
	case "none":
		user = ""
	}
	err := w.did("create beads user")
	return user, user != "" && user != "root", err
}

func (w *moveWorld) StartUnit(_ context.Context, unit string) (bool, error) {
	started := !w.running[unit]
	w.running[unit] = true
	return started, w.did("systemctl --user start " + unit)
}

// StopUnit writes a call down only when it stops a unit that was running.
func (w *moveWorld) StopUnit(_ context.Context, unit string) (bool, error) {
	if !w.running[unit] {
		return false, nil
	}
	w.running[unit] = false
	return true, w.did("systemctl --user stop " + unit)
}

func (w *moveWorld) BackendServing(_ context.Context, url string, wait time.Duration) error {
	if wait != 3*time.Minute {
		return errors.New("the wait is 3 minutes: a backend took 59 s to load on 2026-12-22")
	}
	return w.did("healthz " + url)
}

func (w *moveWorld) MayorUp(context.Context) (bool, string, error) {
	return w.mayorStarted, "@12", w.did("bin/mayor-up")
}

func (w *moveWorld) WriteHome(_ context.Context, record domain.HomeRecord) error {
	w.written = record
	err := w.did("write home")
	if w.afterWrite != nil {
		w.afterWrite()
	}
	return err
}

func (w *moveWorld) Pull(context.Context) (int, error) { return 3, w.did("git pull") }
func (w *moveWorld) Push(context.Context) (int, error) { return 1, w.did("git push") }
func (w *moveWorld) Head(context.Context) (string, error) {
	return "abc1234", w.did("git rev-parse HEAD")
}
func (w *moveWorld) Commit(ctx context.Context, message string, paths []string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := w.did("git commit " + strings.Join(paths, " ")); err != nil {
		return nil, err
	}
	if !strings.Contains(message, "laptop") {
		return nil, errors.New("the commit names the new home: " + message)
	}
	return paths, nil
}

func (w *moveWorld) Send(ctx context.Context, message application.NewMessage) (string, error) {
	if err := w.did("mail " + message.To); err != nil {
		return "", err
	}
	return w.FakeMailbox.Send(ctx, message)
}

func (w *moveWorld) LastIndexTime(_ context.Context, ssh []string, dir string) (time.Time, bool, error) {
	if len(ssh) != 0 || dir != "/home/jwhite/.local/state/postern" {
		return time.Time{}, false, errors.New("the index read is this host's own data")
	}
	return postern, w.hasIndex, w.did("postern index")
}

func (w *moveWorld) Take(context.Context) (func(), error) {
	w.calls = append(w.calls, "host lock taken")
	return func() { w.calls = append(w.calls, "host lock released") }, nil
}

// move is a move on the laptop of the desktop's home, the desktop said to be
// dead, with every machine the world.
func move(w *moveWorld, out *bytes.Buffer) application.HomeMove {
	return application.HomeMove{
		Files:       homeIs("desktop"),
		Writer:      w,
		Vault:       w,
		Machine:     w,
		Mailbox:     w,
		Index:       w,
		Lock:        w,
		Out:         out,
		Host:        "laptop",
		Target:      "laptop",
		Reach:       map[string]string{"desktop": "ssh desktop"},
		VaultDir:    vaultDir,
		DataDir:     "/home/jwhite/.local/state/postern",
		BackendURL:  "http://laptop.mw:8787",
		Actor:       "mw@laptop",
		BeadsSync:   application.BeadsSyncAuto,
		OldHomeDead: true,
		Now:         func() time.Time { return moveAt },
	}
}

func wantCalls(t *testing.T, w *moveWorld, want ...string) {
	t.Helper()
	if !reflect.DeepEqual(w.calls, want) {
		t.Errorf("what ran, in order:\n got  %q\n want %q", w.calls, want)
	}
}

func mustContain(t *testing.T, what, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%s: expected %q in:\n%s", what, want, text)
		}
	}
}

func TestMoveRunsTheSixStepsInOrder(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}

	if err := move(w, out).Run(context.Background()); err != nil {
		t.Fatalf("move: %v\n%s", err, out)
	}

	wantCalls(t, w,
		// 1. the old home
		"ssh desktop",
		// 2. beads: GitHub's time first, then the swap under the lock
		"git: read refs/dolt/data time",
		"host lock taken",
		"systemctl installed? dolt-beads",
		"aside .beads/embeddeddolt",
		"systemctl show dolt-beads WorkingDirectory",
		"empty data dir "+doltMoved.From,
		"systemctl --user start dolt-beads",
		"wait for the beads server",
		"create beads user",
		"bd bootstrap --yes",
		"git checkout -- .beads/config.yaml",
		"bd count",
		"host lock released",
		// 3. the vault
		"git pull",
		"write home",
		"git commit home",
		"git rev-parse HEAD",
		"git push",
		// 4. postern
		"systemctl installed? postern-backend",
		"systemctl --user start postern-backend",
		"healthz http://laptop.mw:8787",
		// 5. the Mayor
		"mail mayor",
		"bin/mayor-up",
		// 6. what was lost
		"postern index",
	)

	if want := (domain.HomeRecord{Host: "laptop", At: moveAt, By: "mw@laptop"}); w.written != want {
		t.Errorf("home file written: got %+v, want %+v", w.written, want)
	}
	mail, err := w.FakeMailbox.Inbox(context.Background(), "mayor")
	if err != nil || len(mail) != 1 {
		t.Fatalf("expected one message to the Mayor, got %v, %v", mail, err)
	}
	wantBody := "Home moved to laptop at 2026-09-29T14:00:00Z: the old home is dead; beads from GitHub as of 2026-09-29T13:37:19Z"
	if mail[0].Body != wantBody || mail[0].From != "mw@laptop" {
		t.Errorf("mail: got from %q, body %q; want body %q", mail[0].From, mail[0].Body, wantBody)
	}

	mustContain(t, "report", out.String(),
		"Step 1 of 6", "Step 2 of 6", "Step 3 of 6", "Step 4 of 6", "Step 5 of 6", "Step 6 of 6",
		"Way back:",
		asideMoved.To,
		"22 minutes", "8 minutes", "2026-09-29T13:37:19Z", "2026-09-29T13:52:00Z",
		"Home is now laptop")
}

func TestMoveStaysEmbeddedWhenThisHostHasNoDoltUnit(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	w.installed[application.DoltBeadsUnit] = false

	if err := move(w, out).Run(context.Background()); err != nil {
		t.Fatalf("move: %v\n%s", err, out)
	}

	for _, call := range w.calls {
		if call == "systemctl --user start dolt-beads" {
			t.Errorf("started a unit this host does not have")
		}
	}
	mustContain(t, "report", out.String(), "no dolt-beads unit here", "embedded", "backup")
}

func TestMoveLeavesARunningBackendRunning(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	w.running[application.PosternBackendUnit] = true

	if err := move(w, out).Run(context.Background()); err != nil {
		t.Fatalf("move: %v\n%s", err, out)
	}

	mustContain(t, "report", out.String(), "already running", "standby")
	if strings.Contains(out.String(), "systemctl --user stop postern-backend") {
		t.Errorf("gave 'stop the backend' as the way back of a unit the move did not start:\n%s", out)
	}
}

func TestMoveStartsThePosternBackendAndNeverServesIt(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	if err := move(w, out).Run(context.Background()); err != nil {
		t.Fatalf("move: %v\n%s", err, out)
	}
	mustContain(t, "report", out.String(), "systemctl --user stop postern-backend", "never mw postern serve")
}

func TestDryRunRunsNoneOfThem(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	m := move(w, out)
	m.DryRun = true

	if err := m.Run(context.Background()); err != nil {
		t.Fatalf("dry run: %v\n%s", err, out)
	}

	wantCalls(t, w)
	if inbox, _ := w.FakeMailbox.Inbox(context.Background(), "mayor"); len(inbox) != 0 {
		t.Errorf("a dry run sent mail: %v", inbox)
	}
	mustContain(t, "dry run", out.String(),
		"Dry run: nothing below is run",
		"Step 1 of 6", "Step 2 of 6", "Step 3 of 6", "Step 4 of 6", "Step 5 of 6", "Step 6 of 6",
		"ssh desktop", "--old-home-dead", "--planned", "refs/dolt/data", "bd bootstrap --yes", "dolt-beads",
		"postern-backend", "mw postern serve", "bin/mayor-up",
		"waits up to 3m0s for http://laptop.mw:8787/healthz to answer as home",
		"Way back:")
	if n := strings.Count(out.String(), "Way back:"); n != 6 {
		t.Errorf("expected a way back for each of the six steps, got %d:\n%s", n, out)
	}
}

func TestAnUnreachableOldHomeWithoutTheWordRefuses(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	m := move(w, out)
	m.OldHomeDead = false

	err := m.Run(context.Background())

	if err == nil || !strings.Contains(err.Error(), "--old-home-dead") || !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("expected a refusal naming --old-home-dead, got %v", err)
	}
	wantCalls(t, w, "ssh desktop")
	mustContain(t, "report", err.Error(), "Nothing was changed")
}

func TestAReachableOldHomeRefusesWithThePlannedPathLine(t *testing.T) {
	for _, dead := range []bool{false, true} {
		w, out := newMoveWorld(), &bytes.Buffer{}
		w.oldHomeUp = true
		m := move(w, out)
		m.OldHomeDead = dead

		err := m.Run(context.Background())

		if err == nil || !strings.Contains(err.Error(), "old home is up: use --planned") {
			t.Fatalf("with --old-home-dead=%v: expected the planned-path line, got %v", dead, err)
		}
		wantCalls(t, w, "ssh desktop")
	}
}

func TestAMoveToAnotherHostThanThisRefusesBeforeRunningAnything(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	m := move(w, out)
	m.Target = "desktop"

	err := m.Run(context.Background())

	if err == nil || !strings.Contains(err.Error(), "run it on desktop") {
		t.Fatalf("expected a refusal saying to run it on the host that becomes home, got %v", err)
	}
	wantCalls(t, w)
}

func TestAMoveToARetiredHostRefusesNamingRetiredHostsAndChangesNothing(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	m := move(w, out)
	m.Retired = []string{"laptop"}

	err := m.Run(context.Background())

	if err == nil || !strings.Contains(err.Error(), application.RetiredHostsKey) || !strings.Contains(err.Error(), "Nothing was changed") {
		t.Fatalf("expected a refusal naming retired_hosts and saying nothing was changed, got %v", err)
	}
	wantCalls(t, w)

	// With nothing retired the same move goes on.
	m.Retired = nil
	if err := m.Run(context.Background()); err != nil {
		t.Fatalf("expected the move to run with no host retired, got %v", err)
	}
}

func TestAMoveToTheVPSRefuses(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	m := move(w, out)
	m.Host, m.Target = "vps", "vps"

	err := m.Run(context.Background())

	if err == nil || !strings.Contains(err.Error(), "desktop or laptop") {
		t.Fatalf("expected a refusal naming desktop and laptop, got %v", err)
	}
	wantCalls(t, w)
}

func TestAMoveToTheHostThatIsAlreadyHomeRefuses(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	m := move(w, out)
	m.Files = homeIs("laptop")

	err := m.Run(context.Background())

	if err == nil || !strings.Contains(err.Error(), "already home") {
		t.Fatalf("expected a refusal saying this host is already home, got %v", err)
	}
	wantCalls(t, w)
}

func TestAMoveWithNoHomeFileGoesOnAndTheOldHomeIsTheOtherHost(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	m := move(w, out)
	m.Files = &apptest.FakeHomeFile{Missing: true}

	if err := m.Run(context.Background()); err != nil {
		t.Fatalf("move: %v\n%s", err, out)
	}
	if w.calls[0] != "ssh desktop" || w.written.Host != "laptop" {
		t.Errorf("expected the desktop asked and the laptop written, got %q, %+v", w.calls, w.written)
	}
}

func TestAMoveWithNoWayToReachTheOldHomeRefuses(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	m := move(w, out)
	m.Reach = map[string]string{"vps": "ssh root@allmymind.org"}

	err := m.Run(context.Background())

	if err == nil || !strings.Contains(err.Error(), "[hands_hosts]") {
		t.Fatalf("expected a refusal naming [hands_hosts], got %v", err)
	}
	wantCalls(t, w)
}

func TestGitHubThatCannotBeReadStopsBeforeTheDatabaseIsTouched(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	w.failAt = "git: read refs/dolt/data time"

	err := move(w, out).Run(context.Background())

	if err == nil || !strings.Contains(err.Error(), "step 2") {
		t.Fatalf("expected the move to stop at step 2, got %v", err)
	}
	wantCalls(t, w, "ssh desktop", "git: read refs/dolt/data time")
	if strings.Contains(out.String(), "Ways back") {
		t.Errorf("nothing had changed, so no ways back should be printed:\n%s", out)
	}
	mustContain(t, "error", err.Error(), "Nothing was changed")
}

func TestABootstrapThatFailsStopsWithTheDatabaseSetAsideAndSaysHowToPutItBack(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	w.installed[application.DoltBeadsUnit] = false
	w.failAt = "bd bootstrap --yes"

	err := move(w, out).Run(context.Background())

	if err == nil || !strings.Contains(err.Error(), "step 2") || !strings.Contains(err.Error(), "bd bootstrap --yes failed") {
		t.Fatalf("expected the move to stop at step 2 with bd's failure, got %v", err)
	}
	wantCalls(t, w,
		"ssh desktop", "git: read refs/dolt/data time", "host lock taken", "systemctl installed? dolt-beads",
		"aside .beads/embeddeddolt", "bd bootstrap --yes", "host lock released")
	mustContain(t, "ways back", out.String(), "Ways back", asideMoved.To, asideMoved.From)
}

func TestABootstrappedDatabaseWithNoBeadsInItStops(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	w.beads = 0

	err := move(w, out).Run(context.Background())

	if err == nil || !strings.Contains(err.Error(), "no beads") {
		t.Fatalf("expected a refusal to go on with an empty database, got %v", err)
	}
	for _, call := range w.calls {
		if call == "write home" {
			t.Errorf("wrote the home file over an empty database")
		}
	}
}

func TestAMoveThatFailsPrintsTheWaysBackOfTheStepsAlreadyDoneLastFirst(t *testing.T) {
	cases := []struct {
		failAt string
		step   string
		// ran is the last call made; nothing after it ran.
		ran string
		// backs are what the ways back name, last done first.
		backs []string
	}{
		{"git pull", "step 3", "git pull", []string{asideMoved.To}},
		{"git push", "step 3", "git push",
			[]string{"git -C " + vaultDir + " revert --no-edit abc1234", asideMoved.To}},
		{"systemctl --user start postern-backend", "step 4", "systemctl --user start postern-backend",
			[]string{"git -C " + vaultDir + " revert --no-edit abc1234", asideMoved.To}},
		{"healthz http://laptop.mw:8787", "step 4", "healthz http://laptop.mw:8787",
			[]string{"systemctl --user stop postern-backend", "revert --no-edit abc1234", asideMoved.To}},
		{"mail mayor", "step 5", "mail mayor",
			[]string{"systemctl --user stop postern-backend", "revert --no-edit abc1234", asideMoved.To}},
		{"bin/mayor-up", "step 5", "bin/mayor-up",
			[]string{"already sent", "systemctl --user stop postern-backend", "revert --no-edit abc1234", asideMoved.To}},
	}
	for _, c := range cases {
		t.Run(c.failAt, func(t *testing.T) {
			w, out := newMoveWorld(), &bytes.Buffer{}
			w.failAt = c.failAt

			err := move(w, out).Run(context.Background())

			if err == nil || !strings.Contains(err.Error(), c.step) {
				t.Fatalf("expected the move to stop at %s, got %v", c.step, err)
			}
			if last := w.calls[len(w.calls)-1]; last != c.ran {
				t.Errorf("expected nothing to run after %q, but %q did", c.ran, last)
			}
			text := out.String()
			mustContain(t, "ways back", text, "Ways back")
			block, at := text[strings.Index(text, "Ways back"):], -1
			for _, back := range c.backs {
				found := strings.Index(block, back)
				if found < 0 || found < at {
					t.Errorf("expected %q in the ways back, after the ones before it, in:\n%s", back, block)
				}
				at = found
			}
			if strings.Contains(text, "Home is now laptop") {
				t.Errorf("a move that stopped said it finished:\n%s", text)
			}
		})
	}
}

func TestMoveWarnsWhenBeadsSyncIsNotAuto(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	m := move(w, out)
	m.BeadsSync = application.BeadsSyncRemote

	if err := m.Run(context.Background()); err != nil {
		t.Fatalf("move: %v\n%s", err, out)
	}
	mustContain(t, "report", out.String(), `beads_sync is "remote"`, "auto")
}

func TestMoveSaysWhenThereIsNoPosternDataToAge(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	w.hasIndex = false

	if err := move(w, out).Run(context.Background()); err != nil {
		t.Fatalf("a move does not fail over what it cannot age: %v", err)
	}
	mustContain(t, "report", out.String(), "no postern index")
}

func TestACommitThatFailsPutsTheHomeFileBackAsItWas(t *testing.T) {
	for name, c := range map[string]struct {
		files application.HomeFile
		back  string
	}{
		"a home file":                   {homeIs("desktop"), "git -C " + vaultDir + " checkout -- home"},
		"a home file not understood":    {&apptest.FakeHomeFile{Text: "vps 2026-09-29T12:00:00Z x\n"}, "git -C " + vaultDir + " checkout -- home"},
		"no home file, so none to keep": {&apptest.FakeHomeFile{Missing: true}, "rm " + vaultDir + "/home"},
	} {
		t.Run(name, func(t *testing.T) {
			w, out := newMoveWorld(), &bytes.Buffer{}
			w.failAt = "git commit home"
			m := move(w, out)
			m.Files = c.files

			err := m.Run(context.Background())

			if err == nil || !strings.Contains(err.Error(), "step 3") {
				t.Fatalf("expected the move to stop at step 3, got %v", err)
			}
			mustContain(t, "ways back", out.String(), "Ways back", c.back)
		})
	}
}

func TestADoltDirectoryIsSetAsideBesideTheEmbeddedOneAndItsWayBackIsPrinted(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	w.hasDolt = true
	w.failAt = "bd bootstrap --yes"

	err := move(w, out).Run(context.Background())

	if err == nil {
		t.Fatal("expected the move to stop")
	}
	wantCalls(t, w,
		"ssh desktop", "git: read refs/dolt/data time", "host lock taken", "systemctl installed? dolt-beads",
		"aside .beads/embeddeddolt", "aside .beads/dolt",
		"systemctl show dolt-beads WorkingDirectory", "empty data dir "+doltMoved.From,
		"systemctl --user start dolt-beads", "wait for the beads server",
		"create beads user", "bd bootstrap --yes", "host lock released")
	mustContain(t, "ways back", out.String(), "Ways back",
		"mv "+doltMoved.To+" "+doltMoved.From, "mv "+asideMoved.To+" "+asideMoved.From)
}

func TestARunningDoltBeadsIsStoppedBeforeTheRenameAndItsRestartIsAWayBack(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	w.hasDolt = true
	w.running[application.DoltBeadsUnit] = true
	w.failAt = "bd bootstrap --yes"

	err := move(w, out).Run(context.Background())

	if err == nil {
		t.Fatal("expected the move to stop")
	}
	wantCalls(t, w,
		"ssh desktop", "git: read refs/dolt/data time", "host lock taken", "systemctl installed? dolt-beads",
		"systemctl --user stop dolt-beads",
		"aside .beads/embeddeddolt", "aside .beads/dolt",
		"systemctl show dolt-beads WorkingDirectory", "empty data dir "+doltMoved.From,
		"systemctl --user start dolt-beads", "wait for the beads server",
		"create beads user", "bd bootstrap --yes", "host lock released")
	text := out.String()
	block := text[strings.Index(text, "The move stopped"):]
	mustContain(t, "error", err.Error(), "into the dolt-beads server", "fresh data directory")
	stop := strings.Index(block, "systemctl --user stop dolt-beads")
	back := strings.Index(block, "mv "+doltMoved.To+" "+doltMoved.From)
	restart := strings.LastIndex(block, "systemctl --user start dolt-beads")
	if stop < 0 || back < stop || restart < back {
		t.Errorf("expected the fresh server stopped, the asides moved back, and only then dolt-beads started on the old data, in:\n%s", block)
	}
}

func TestTheReportNamesWhereTheDoltDirectoryWasSetAside(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	w.hasDolt = true

	if err := move(w, out).Run(context.Background()); err != nil {
		t.Fatalf("move: %v\n%s", err, out)
	}
	mustContain(t, "report", out.String(), doltMoved.To, "never deleted")
}

// A new home that runs dolt-beads: bootstrap clones into the server and never makes
// .beads/dolt itself, so the unit is started on a fresh, empty data dir first.
func TestAMoveOntoAHostThatServesBeadsStartsTheUnitOnAFreshDataDirBeforeBootstrap(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	w.hasDolt = true
	w.running[application.DoltBeadsUnit] = true

	if err := move(w, out).Run(context.Background()); err != nil {
		t.Fatalf("move: %v\n%s", err, out)
	}

	want := []string{
		"ssh desktop",
		"git: read refs/dolt/data time",
		"host lock taken",
		"systemctl installed? dolt-beads",
		"systemctl --user stop dolt-beads",
		"aside .beads/embeddeddolt",
		"aside .beads/dolt",
		"systemctl show dolt-beads WorkingDirectory",
		"empty data dir " + doltMoved.From,
		"systemctl --user start dolt-beads",
		"wait for the beads server",
		"create beads user",
		"bd bootstrap --yes",
		"git checkout -- .beads/config.yaml",
		"bd count",
		"host lock released",
	}
	if len(w.calls) < len(want) || !reflect.DeepEqual(w.calls[:len(want)], want) {
		t.Errorf("what ran, in order:\n got  %q\n want it to begin %q", w.calls, want)
	}
	mustContain(t, "report", out.String(), doltMoved.To, asideMoved.To, "fresh", "answers with 4422 beads")
}

// A host without the unit keeps the embedded path: the one count, no server.
func TestAMoveOntoAHostWithoutDoltBeadsKeepsTheEmbeddedOrder(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	w.installed[application.DoltBeadsUnit] = false

	if err := move(w, out).Run(context.Background()); err != nil {
		t.Fatalf("move: %v\n%s", err, out)
	}

	want := []string{
		"ssh desktop",
		"git: read refs/dolt/data time",
		"host lock taken",
		"systemctl installed? dolt-beads",
		"aside .beads/embeddeddolt",
		"bd bootstrap --yes",
		"git checkout -- .beads/config.yaml",
		"bd count",
		"host lock released",
	}
	if len(w.calls) < len(want) || !reflect.DeepEqual(w.calls[:len(want)], want) {
		t.Errorf("what ran, in order:\n got  %q\n want it to begin %q", w.calls, want)
	}
	for _, call := range w.calls {
		if strings.Contains(call, "WorkingDirectory") || strings.Contains(call, "empty data dir") || strings.Contains(call, "beads server") {
			t.Errorf("a host without dolt-beads asked about a server: %q", call)
		}
	}
}

// The unit that will not start on the fresh data dir stops the move with every
// aside to move back and the unit to start again on the old data.
func TestAUnitThatFailsToStartOnTheFreshDataDirStopsTheMoveWithTheWaysBack(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	w.hasDolt = true
	w.running[application.DoltBeadsUnit] = true
	w.failAt = "systemctl --user start dolt-beads"

	err := move(w, out).Run(context.Background())

	stopped, ok := application.HomeMoveStoppedIn(err)
	if !ok || stopped.Step != 2 || !stopped.Changed {
		t.Fatalf("expected the move to stop at step 2 with things changed, got %v", err)
	}
	if last := w.calls[len(w.calls)-2]; last != "systemctl --user start dolt-beads" {
		t.Errorf("nothing runs after the failed start but the lock's release: %q", w.calls)
	}
	for _, call := range w.calls {
		if call == "bd bootstrap --yes" {
			t.Errorf("bootstrapped with no server up")
		}
	}
	text := out.String()
	block := text[strings.Index(text, "Ways back"):]
	stop := strings.Index(block, "systemctl --user stop dolt-beads")
	dolt := strings.Index(block, "mv "+doltMoved.To+" "+doltMoved.From)
	embedded := strings.Index(block, "mv "+asideMoved.To+" "+asideMoved.From)
	restart := strings.LastIndex(block, "systemctl --user start dolt-beads")
	if stop < 0 || dolt < stop || embedded < dolt || restart < embedded {
		t.Errorf("expected: stop the unit, move both asides back, start the unit on the old data, in:\n%s", block)
	}
}

func TestABeadsServerThatNeverAnswersStopsTheMoveBeforeBootstrap(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	w.failAt = "wait for the beads server"

	err := move(w, out).Run(context.Background())

	if err == nil || !strings.Contains(err.Error(), "step 2") {
		t.Fatalf("expected the move to stop at step 2, got %v", err)
	}
	for _, call := range w.calls {
		if call == "bd bootstrap --yes" {
			t.Errorf("bootstrapped with no server answering")
		}
	}
	mustContain(t, "ways back", out.String(), "Ways back", "systemctl --user stop dolt-beads")
}

// A fresh server holds only root: the user bd logs in as is made there before bootstrap.
func TestTheBeadsUserIsMadeOnTheFreshServerBetweenItsAnswerAndBootstrap(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}

	if err := move(w, out).Run(context.Background()); err != nil {
		t.Fatalf("move: %v\n%s", err, out)
	}

	var seen []string
	for _, call := range w.calls {
		switch call {
		case "systemctl --user start dolt-beads", "wait for the beads server", "create beads user", "bd bootstrap --yes":
			seen = append(seen, call)
		}
	}
	wantSeen := []string{"systemctl --user start dolt-beads", "wait for the beads server", "create beads user", "bd bootstrap --yes"}
	if !reflect.DeepEqual(seen, wantSeen) {
		t.Errorf("order:\n got  %q\n want %q", seen, wantSeen)
	}
	mustContain(t, "report", out.String(), "made the beads user \"beads\" on the dolt-beads server")
}

func TestARootOrMissingBeadsUserSkipsTheStepAndSaysSo(t *testing.T) {
	for user, said := range map[string]string{
		"root": "BEADS_DOLT_SERVER_USER is root: the fresh server has that user already",
		"none": "BEADS_DOLT_SERVER_USER is not set: no user is made on the fresh server",
	} {
		w, out := newMoveWorld(), &bytes.Buffer{}
		w.beadsUser = user

		if err := move(w, out).Run(context.Background()); err != nil {
			t.Fatalf("%s: move: %v\n%s", user, err, out)
		}
		mustContain(t, user, out.String(), said)
		if strings.Contains(out.String(), "made the beads user") {
			t.Errorf("%s: said it made a user:\n%s", user, out)
		}
	}
}

func TestAFailingUserStepStopsBeforeBootstrapNamingTheUserAndTheWayBack(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	w.failAt = "create beads user"

	err := move(w, out).Run(context.Background())

	if err == nil {
		t.Fatal("expected the move to stop")
	}
	mustContain(t, "error", err.Error(), "step 2", `"beads"`, "dolt-beads")
	for _, call := range w.calls {
		if call == "bd bootstrap --yes" {
			t.Errorf("bootstrapped with no user to log in as")
		}
	}
	mustContain(t, "ways back", out.String(), "Ways back", "systemctl --user stop dolt-beads")
}

// A rebase stopped in the vault on the target host leaves the checkout half-way:
// the move refuses naming the rebase before it pulls onto it (mw-gq6.1233).
func TestAHomeMoveOnAStoppedRebase(t *testing.T) {
	w, out := newMoveWorld(), &bytes.Buffer{}
	w.Damaged = application.VaultDamage{Rebasing: true}

	err := move(w, out).Run(context.Background())

	if err == nil || !strings.Contains(err.Error(), "rebase") {
		t.Fatalf("expected the move to refuse naming the stopped rebase, got %v", err)
	}
	for _, call := range w.calls {
		if call == "git pull" || call == "write home" || call == "git push" {
			t.Errorf("expected nothing of the vault step to run on a stopped rebase, but %q did", call)
		}
	}
	mustContain(t, "refusal", err.Error(), "git -C "+vaultDir+" rebase --abort")
}
