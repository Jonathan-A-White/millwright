package steps

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/hostlock"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"

	"github.com/cucumber/godog"
)

// epicLevelContext is what a scenario of features/epic_level.feature runs against: a
// rig with a real bare origin, a second clone (seed) for what the steps and main
// land meanwhile, the real git adapters, checks, slot and gate lock, and stand-ins for
// the tracker and the mailbox.
type epicLevelContext struct {
	root, rigName, rig, seed string
	branch                   string

	related, tests string // the rig's lines; related empty is a rig with none
	rules          *apptest.FakeEpicRules
	tracker        *apptest.FakeTracker
	mailbox        *apptest.FakeMailbox
	notHome, off   bool
	now            time.Time
	job            *application.EpicLevels
	branchBefore   string // the epic branch at the origin before the first level
	mainBefore     string
	out            bytes.Buffer
}

// InitializeEpicLevelScenario registers the steps of features/epic_level.feature.
func InitializeEpicLevelScenario(ctx *godog.ScenarioContext) {
	c := &epicLevelContext{}
	ctx.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
		if err != nil && c.out.Len() > 0 {
			err = fmt.Errorf("%w\nmw said:\n%s", err, c.out.String())
		}
		*c = epicLevelContext{}
		return ctx, err
	})

	ctx.Step(`^the rig "([^"]*)" has the epic branch "([^"]*)", for the open epic "([^"]*)", with a step that added "([^"]*)"$`, c.aRigWithAnEpicBranch)
	ctx.Step(`^main of the epic's rig has since added "([^"]*)"$`, func(file string) error { return c.land("main", map[string]string{file: file + "\n"}) })
	ctx.Step(`^the epic's rig has no related-tests line$`, func() error { c.related = ""; return nil })
	ctx.Step(`^the epic's rig merges "([^"]*)" by union$`, func(file string) error {
		c.rules.Require(c.rigName, domain.EpicRequirements{UnionMergeFiles: []string{file}})
		return nil
	})
	ctx.Step(`^the epic and main have each added their own line to "([^"]*)"$`, c.bothChanged)
	ctx.Step(`^the epic's related-tests line fails, saying "([^"]*)"$`, func(saying string) error {
		c.related += "; echo '" + saying + "'; exit 1"
		return nil
	})
	ctx.Step(`^the epic "([^"]*)" of the branch is closed$`, func(id string) error {
		c.tracker.DescribeEpic(id, "The history", application.StatusClosed, 2)
		return nil
	})
	ctx.Step(`^a step that adds "([^"]*)" lands on "([^"]*)" while the level's tests first run$`, c.aStepLandsMeanwhile)
	ctx.Step(`^the epic's rig is on a host that is not the home$`, func() error { c.notHome = true; return nil })
	ctx.Step(`^the config says epic_level is off$`, func() error { c.off = true; return nil })

	ctx.Step(`^the epic's landing story "([^"]*)" is (claimed|queued for its batch|waiting)$`, c.theLandingStory)
	ctx.Step(`^the level said it left the branch to "([^"]*)"$`, c.saidItWasLeftTo)

	ctx.Step(`^mw epic level is run for "([^"]*)"$`, func(epic string) error { return c.level(context.Background(), "", epic) })
	ctx.Step(`^the follower's epic-level job is asked at "([^"]*)"$`, c.theJobIsAsked)

	ctx.Step(`^"([^"]*)" at the origin of the epic's rig holds "([^"]*)" and "([^"]*)"$`, c.theBranchHolds)
	ctx.Step(`^"([^"]*)" at the origin of the epic's rig was not moved by the level$`, func(branch string) error { return c.notMoved(branch, c.branchBefore) })
	ctx.Step(`^main at the origin of the epic's rig was not moved by the level$`, func() error { return c.notMoved("main", c.mainBefore) })
	ctx.Step(`^the epic's related-tests line was run (\d+) times(?:, (?:last )?given: (.+))?$`, c.theLineWasRun)
	ctx.Step(`^the epic's rig ran its whole tests (\d+) times$`, func(times int) error { return logged(c.log("whole"), times, "") })
	ctx.Step(`^the level mailed the Mayor nothing$`, func() error { return c.mailed(0) })
	ctx.Step(`^the level mailed the Mayor once, naming "([^"]*)" and "([^"]*)"$`, func(a, b string) error { return c.mailed(1, a, b) })
	ctx.Step(`^the level left no worktree behind$`, c.noWorktreeLeft)
}

func (c *epicLevelContext) origin() string         { return filepath.Join(c.root, "origin.git") }
func (c *epicLevelContext) log(kind string) string { return filepath.Join(c.root, kind+".log") }
func (c *epicLevelContext) tip(ref string) (string, error) {
	return gitSay(c.origin(), "rev-parse", "refs/heads/"+ref)
}

func (c *epicLevelContext) aRigWithAnEpicBranch(name, branch, epic, file string) error {
	root, err := scenarioTempDir("", "mw-epic-level-")
	if err != nil {
		return err
	}
	c.root, c.rigName, c.branch = root, name, branch
	c.rig, c.seed = filepath.Join(root, name), filepath.Join(root, "seed")
	c.related = fmt.Sprintf("set -- {files}; printf 'run %%s\\n' \"$*\" >> %s", c.log("related"))
	c.tests = fmt.Sprintf("echo run >> %s", c.log("whole"))
	c.rules, c.tracker, c.mailbox = apptest.NewFakeEpicRules(), apptest.NewFakeTracker(), apptest.NewFakeMailbox()
	c.tracker.AddEpic(epic, domain.Path{})
	c.tracker.DescribeEpic(epic, "The history", "open", 2)
	c.now = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	for _, args := range [][]string{{"init", "-q", "--bare", "-b", "main", c.origin()}, {"clone", "-q", c.origin(), c.seed}} {
		if err := gitRun(root, "git", args...); err != nil {
			return err
		}
	}
	if err := gitIdentify(c.seed); err != nil {
		return err
	}
	if err := gitRun(c.seed, "git", "checkout", "-q", "-B", "main"); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(c.seed, "README.md"), []byte("a rig\n"), 0o644); err != nil {
		return err
	}
	if err := commitIn(c.seed, "The rig begins"); err != nil {
		return err
	}
	if err := gitRun(c.seed, "git", "push", "-q", "origin", "main", "main:refs/heads/"+branch); err != nil {
		return err
	}
	if err := gitRun(root, "git", "clone", "-q", c.origin(), c.rig); err != nil {
		return err
	}
	if err := gitIdentify(c.rig); err != nil {
		return err
	}
	return c.land(branch, map[string]string{file: file + "\n"})
}

// land puts a commit with files on branch at the origin, from the other clone.
func (c *epicLevelContext) land(branch string, files map[string]string) error {
	if err := gitRun(c.seed, "git", "fetch", "-q", "origin"); err != nil {
		return err
	}
	if err := gitRun(c.seed, "git", "checkout", "-q", "-B", branch, "origin/"+branch); err != nil {
		return err
	}
	for file, text := range files {
		if err := os.WriteFile(filepath.Join(c.seed, file), []byte(text), 0o644); err != nil {
			return err
		}
	}
	if err := commitIn(c.seed, "Lands on "+branch); err != nil {
		return err
	}
	return gitRun(c.seed, "git", "push", "-q", "origin", branch)
}

func (c *epicLevelContext) bothChanged(file string) error {
	if err := c.land(c.branch, map[string]string{file: "the epic's line\n"}); err != nil {
		return err
	}
	return c.land("main", map[string]string{file: "main's line\n"})
}

// theLandingStory files the epic's last story, the one that puts its branch on
// main, in the state given.
func (c *epicLevelContext) theLandingStory(id, state string) error {
	epic := strings.TrimPrefix(c.branch, domain.EpicBranchPrefix)
	c.tracker.AddStory(epic, domain.Story{ID: id, Title: "The history lands", Overrides: domain.Path{Rig: c.rigName, Branch: "main"}})
	ctx := context.Background()
	if err := c.tracker.AddLabel(ctx, id, domain.EpicLandingLabel); err != nil {
		return err
	}
	if state == "waiting" {
		return nil
	}
	if err := c.tracker.ClaimStory(ctx, id); err != nil {
		return err
	}
	if state == "claimed" {
		return nil
	}
	return c.tracker.SetStoryState(ctx, id, application.RunState, application.RunQueued, "its close-out passed")
}

func (c *epicLevelContext) saidItWasLeftTo(id string) error {
	for _, line := range strings.Split(c.out.String(), "\n") {
		if strings.HasPrefix(line, "level   ") && strings.Contains(line, "left alone") && strings.Contains(line, id) {
			return nil
		}
	}
	return fmt.Errorf("expected the level to say in one line it left the branch alone for %s", id)
}

// aStepLandsMeanwhile makes the rig's line land the step the first time it runs, as a
// story of the epic closed out beside the level does.
func (c *epicLevelContext) aStepLandsMeanwhile(file, branch string) error {
	done := filepath.Join(c.root, "step-landed")
	step := fmt.Sprintf("cd %s && git fetch -q origin && git checkout -q -B %s origin/%s && echo step > %s && git add -A && git commit -qm step && git push -q origin %s",
		c.seed, branch, branch, file, branch)
	c.related += fmt.Sprintf("; test -e %s || { touch %s; (%s); }", done, done, step)
	return nil
}

func (c *epicLevelContext) before() (err error) {
	if c.branchBefore != "" {
		return nil
	}
	if c.branchBefore, err = c.tip(c.branch); err != nil {
		return err
	}
	c.mainBefore, err = c.tip("main")
	return err
}

func (c *epicLevelContext) rigs() map[string]string { return map[string]string{c.rigName: c.rig} }

// level is mw epic level as cmd/mw builds it.
func (c *epicLevelContext) level(ctx context.Context, only, epic string) error {
	if err := c.before(); err != nil {
		return err
	}
	worktrees := rig.New(rig.WithNpm("true"))
	lines := map[string]string{}
	if c.related != "" {
		lines[c.rigName] = c.related
	}
	checks := rig.NewChecks(rig.WithCommand(c.tests), rig.WithRelatedCommands(lines))
	reports, err := application.EpicLevel{
		Next: application.Next{
			Tracker: c.tracker, Worktrees: worktrees, Landing: worktrees, Checks: checks, RelatedChecks: checks,
			Slot:     rig.NewSlots(rig.WithSlotWait(slotPatience), rig.WithSlotPoll(20*time.Millisecond)),
			GateLock: hostlock.NewGate(filepath.Join(c.root, "state")),
			Rules:    c.rules, Mailbox: c.mailbox, Seat: application.MwSeat, Host: "yoga", Rigs: c.rigs(),
			Now: func() time.Time { return c.now }, Out: &c.out, Err: &c.out,
		},
		Branches: worktrees, Notes: c.tracker,
	}.Run(ctx, epic, only)
	if err != nil {
		return err
	}
	if len(reports) != 1 {
		return fmt.Errorf("expected the report of one branch, got %+v", reports)
	}
	c.out.WriteString(reports[0].String())
	return nil
}

func (c *epicLevelContext) theJobIsAsked(at string) error {
	if err := c.before(); err != nil {
		return err
	}
	now, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return err
	}
	c.now = now
	if c.job == nil {
		c.job = &application.EpicLevels{
			On:       func() (bool, error) { return !c.off, nil },
			Rigs:     func() (map[string]string, error) { return c.rigs(), nil },
			Branches: rig.New(), Tracker: c.tracker, Notes: c.tracker,
			Home:  func(context.Context) (bool, error) { return !c.notHome, nil },
			Level: c.level,
			Now:   func() time.Time { return c.now },
		}
	}
	job := c.job.Job()
	if _, due := job.Probe(context.Background()); !due {
		return nil
	}
	var skipped *application.SkippedPassError
	if err := job.Run(context.Background()); err != nil && !errors.As(err, &skipped) {
		return err
	}
	return nil
}

func (c *epicLevelContext) theBranchHolds(branch, a, b string) error {
	for _, file := range []string{a, b} {
		if _, err := gitSay(c.origin(), "show", branch+":"+file); err != nil {
			return fmt.Errorf("expected %s on %s at the origin: %w", file, branch, err)
		}
	}
	return nil
}

func (c *epicLevelContext) notMoved(branch, before string) error {
	now, err := c.tip(branch)
	if err != nil {
		return err
	}
	if now != before {
		return fmt.Errorf("expected %s at the origin still at %s, got %s", branch, before, now)
	}
	return nil
}

func (c *epicLevelContext) theLineWasRun(times int, given string) error {
	return logged(c.log("related"), times, given)
}

// logged says a rig's line was run times times, the last on the files given.
func logged(log string, times int, given string) error {
	held, err := os.ReadFile(log)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	runs := strings.Split(strings.TrimSpace(string(held)), "\n")
	if runs[0] == "" {
		runs = nil
	}
	if len(runs) != times || given != "" && runs[times-1] != "run "+given {
		return fmt.Errorf("expected %d runs, the last given %q, got %q", times, given, runs)
	}
	return nil
}

func (c *epicLevelContext) mailed(times int, names ...string) error {
	inbox, err := c.mailbox.Inbox(context.Background(), application.MayorMailbox)
	if err != nil {
		return err
	}
	if len(inbox) != times {
		return fmt.Errorf("expected the Mayor mailed %d times, got %+v", times, inbox)
	}
	for _, name := range names {
		if !strings.Contains(inbox[0].Body, name) {
			return fmt.Errorf("expected the mail to name %q, got:\n%s\n\n%s", name, inbox[0].Subject, inbox[0].Body)
		}
	}
	return nil
}

func (c *epicLevelContext) noWorktreeLeft() error {
	said, err := gitSay(c.rig, "worktree", "list", "--porcelain")
	if err != nil {
		return err
	}
	if strings.Count(said, "worktree ") != 1 {
		return fmt.Errorf("expected only the rig's own checkout, got:\n%s", said)
	}
	left, err := filepath.Glob(filepath.Join(filepath.Dir(c.rig), "*", application.LandingPrefix+"*"))
	if err != nil || len(left) > 0 {
		return fmt.Errorf("expected no landing left, got %v (%v)", left, err)
	}
	return nil
}
