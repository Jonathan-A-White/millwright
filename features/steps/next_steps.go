package steps

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Jonathan-A-White/millwright/application"
	"github.com/Jonathan-A-White/millwright/application/apptest"
	"github.com/Jonathan-A-White/millwright/domain"
	"github.com/Jonathan-A-White/millwright/infrastructure/claude"
	"github.com/Jonathan-A-White/millwright/infrastructure/rig"
	"github.com/Jonathan-A-White/millwright/infrastructure/vault"

	"github.com/cucumber/godog"
)

// nextContext holds everything one close-out scenario runs against: a real rig
// with a real bare origin and a real second clone standing in for the other
// host, a real vault directory with a real ledger in it, and in-memory stand-ins
// for the two things that would reach outside the temp directory — the beads
// database and the terminal a session runs in. The merging, the pushing, the
// worktrees and the ledger are all real; nothing here touches the factory's own
// vault, rigs, beads database, terminal or remote.
type nextContext struct {
	// rescopedBy is the why of mw next --rescoped-by-mayor, empty without the
	// flag (features/acceptance_changed.feature).
	rescopedBy string
	// metBy and metByGiven are the run of mw next --met-by-mayor and whether the
	// flag was given at all, which a blank value still is (mw-gq6.1378).
	metBy      string
	metByGiven bool
	root       string // holds the origin, both clones and the vault
	vault      string
	rig        string
	// rigName is what the rig is called, as the scenario named it; empty is
	// "millwright" (rigKey).
	rigName string
	seed    string // the other host's clone
	moves   int    // how many times the other host has moved the target on

	tracker *apptest.FakeTracker
	runner  *apptest.FakeRunner
	files   *apptest.FakeVaultFiles
	mailbox *apptest.FakeMailbox
	beating *apptest.FakeHeartbeats // the heartbeat processes alive, for features/next_running.feature
	stamps  *apptest.FakeStampQueue
	// slot, when set, is the merge slot in place of the real one
	// (features/next_slot_cap.feature).
	slot application.MergeSlot
	// otherLand is what went wrong with the other mw land a scenario ran ahead
	// of its own while it waited for the slot (mw-gq6.514), nil when it landed.
	otherLand error
	// smokeWatch, when set, is the grist smoke a batch landing makes in place of
	// the real one, looking at the world as it runs (mw-gq6.626).
	smokeWatch *smokeWatch
	// apartSmokes, when set, is where mw land hands the smoke of a batch to be
	// made in a process of its own (mw-apvyg8j).
	apartSmokes *apartSmokes
	// smokeUnhosted, when set, is a landing that changes the rig's grist on a
	// host that names no [grist-apps]; home is the vault's home file it reads.
	smokeUnhosted bool
	home          homeFile
	// gristKey, when set, is whether this host holds the grist test key, as
	// Next.HasGristTestKey asks (mw-1knt69p); nil is a host that is not asked.
	gristKey *bool
	// leftovers is the user's process table, for features/tester.feature's sweep
	// of what a Tester's session left running (mw-gq6.409).
	leftovers *apptest.FakeUserProcesses

	// realVault says the vault is a real git clone (mw-gq6.87's own scenarios),
	// so that mw next commits to it for real and a scenario can read git's own
	// status back, rather than the in-memory files fake every other scenario
	// commits through.
	realVault bool
	// fromMain says the scenario's config file turned next.retry_from_branch
	// off (mw-1ljpo9.7): every attempt then starts from the target.
	fromMain bool
	// dispatchReport is what the last standalone dispatch (mw-gq6.87's own
	// scenarios, re-dispatching a story before it is closed out) reported.
	dispatchReport application.DispatchReport
	dispatchErr    error
	// duringCloseOut, when set, runs once the close-out has marked its story in
	// the tracker (mw-gq6.1498): a dispatch tick meanwhile.
	duringCloseOut func()
	// afterStoryRead, when set, runs once the close-out has read the story and
	// begun on its run state (mw-gq6.1656): another dispatch's claim meanwhile.
	afterStoryRead func()

	gitProgram   string // a wrapper that logs what git was asked to do
	gitLog       string
	checkCommand string // what this scenario's "rig tests" are
	checkLog     string
	checkLoad    *apptest.FakeHostLoad            // the host's load as mw check reads it; nil reads none
	nextLoad     application.HostLoad             // the host's load as mw next reads it for a session's room; nil reads none
	sessionModes application.TranscriptModes      // the permission mode the session ran in, as its transcript shows; nil shows none
	specCommands map[string]string                // the [changed_specs] table this scenario's host has
	timingTests  map[string][]string              // the rigs' timing_tests globs, by rig
	related      map[string]string                // the [related_tests] table this scenario's host has
	mainRedBug   string                           // the open bug that names main's failing test, when a scenario filed one
	named        map[string]string                // the [named_tests] table this scenario's host has
	elsewhere    *apptest.FakeNamedElsewhere      // the other hosts' runs of the named tests (mw-gq6.1395)
	gateParts    []application.GatePart           // the parts this scenario's host names the rig's gate as
	dataScope    map[string]application.DataScope // the [data_parts.<rig>] key this scenario's host has (mw-gq6.1589)
	builderGate  map[string]bool                  // the [builder_gate] table this scenario's host has (mw-svhwiaj.3)
	checkWhole   bool                             // the check being run is given --whole
	partToCheck  int                              // the --part of the check being run, 0 for none
	callEnv      string                           // BASH_MAX_TIMEOUT_MS in the environment of the check being run
	slotWait     time.Duration                    // how long a check waits for the merge slot, 0 for the default
	partRunsFor  time.Duration                    // how long the part outlasts on the call's injected clock
	background   *backgroundChecks                // the checks a scenario started with --background
	racer        string                           // the other host, landing work mid-push
	refusal      []string                         // what the origin's hook says when it refuses a push

	lastEpic     string
	joinFoldsOff bool   // [findings] join_folds = false (mw-gq6.2060)
	openedFold   string // the fold a step named last
	ledgerBefore []string
	afterFirst   []string // the ledger as the first close-out of a scenario left it
	originBefore string
	rigBefore    string         // the rig checkout's HEAD before mw closed out, in the rig checkout scenarios
	signed       string         // the short hash of the commit a scenario signed
	commentsWere map[string]int // how many comments a story held before the close-out ran

	slowTmux *slowTmux     // the scripted tmux of features/next_lease.feature's slow-answer scenario
	lease    *landingLease // the lease watch of features/next_lease.feature, when a scenario asks for one
	cross    *crossFixture // the merge slot across hosts of features/next_cross_slot.feature, when a scenario has one
	batch    batchFixture  // what mw land did, in features/batch_land.feature

	otherGate      application.Holding // the gate lock another close-out holds, in features/next_gate_lock.feature
	otherGateStory string
	moveAt         int // the gate-lock ask that finds the target moved (features/next_gate_lock.feature)
	takes          int // how often the gate lock was asked for

	afterCommands map[string]string // the [after_landing] table this scenario's rig host has
	afterLimit    time.Duration     // how long an after-landing command may run; zero is the adapter's own
	afterRetry    time.Duration     // how long a failed-on-the-network after-landing command waits to be run again; zero is the use case's own

	live            *liveSiteFixture    // the rig's public site, when a scenario has one
	liveBound       time.Duration       // how long the live check may take; zero is the use case's own
	deployedComment string              // the DEPLOYED-CHECKED comment a step found last
	deployHolding   application.Holding // the after-landing lock another deploy holds, in the lock scenario
	deployRanBeside atomic.Bool         // whether the command had started when that deploy let go
	deployReleased  chan struct{}
	units           *apptest.FakeUnitRestarter // the user manager this host has, when a scenario names the follower

	tester *testerFixture // the [tester] trial and what a Tester scenario filed, when it has one

	backend   *backendFixture // the [backend] table this scenario's host has, when it has one
	worktrees *rig.Worktrees  // the git adapter mw next is given, so that the backend is built through it

	report  application.NextReport
	checked application.CheckReport // what mw check reported, in the check scenarios
	err     error
	printed bytes.Buffer // the report as the person running mw reads it
	stderr  bytes.Buffer // what mw said on stderr

	outputBroken bool // the close-out's output has lost its reader (mw-gq6.1580)

	touchedBefore *touched // what a check scenario found before it ran mw check
	touchedFor    string

	holdingMu    sync.Mutex
	otherHolding application.Holding // the merge slot another close-out holds, in the check scenarios
	checkWaited  time.Duration       // how long mw check took, in the merge slot scenarios
}

// What a scenario's fixtures hold.
const (
	nextCharter = "# Builder — charter\n\nYou work one story, and you never push, merge or close it yourself.\n"
	nextLedger  = "# Builder — ledger\n\nAppend-only. One line per story.\n\n" +
		"| date | story | outcome | model/effort | fuel | notes |\n|---|---|---|---|---|---|\n"
	nextEarlier   = "| 2026-09-17 | An earlier story (mw-old.1) | landed on main | opus/high | 1,000 tokens | by hand |"
	nextOtherFile = "other.md"
	nextHost      = "vps"
	nextSeat      = "builder"
)

// InitializeNextScenario registers the steps of features/next.feature.
func InitializeNextScenario(ctx *godog.ScenarioContext) {
	c := &nextContext{}

	ctx.Before(func(ctx context.Context, sc *godog.Scenario) (context.Context, error) {
		*c = nextContext{
			tracker: apptest.NewFakeTracker(),
			runner:  apptest.NewFakeRunner(),
			files:   &apptest.FakeVaultFiles{},
			mailbox: apptest.NewFakeMailbox(),
			beating: apptest.NewFakeHeartbeats(),
			stamps:  apptest.NewFakeStampQueue(),

			leftovers: apptest.NewFakeUserProcesses(),
		}
		return ctx, nil
	})
	ctx.After(func(ctx context.Context, sc *godog.Scenario, err error) (context.Context, error) {
		c.stopTheLiveSite()
		c.releaseTheOtherCloseOut()
		c.stopTheOtherLander()
		if c.root != "" {
			_ = os.RemoveAll(c.root)
		}
		return ctx, nil
	})

	ctx.Given(`^a factory whose vault holds a builder charter and a ledger$`, c.aFactoryVault)
	ctx.Given(`^a rig "([^"]*)" checked out from a bare origin of its own$`, c.aRigFromABareOrigin)
	ctx.Given(`^the builder seat keeps a facts folder for the rig "([^"]*)"$`, c.theSeatKeepsAFactsFolder)
	ctx.Given(`^a plan "([^"]*)" whose stories are worked on "([^"]*)" and target "([^"]*)"$`, c.aPlanWorkedHere)
	ctx.Given(`^the story "([^"]*)" has been worked in its own worktree$`, c.theStoryHasBeenWorked)
	ctx.Given(`^the story "([^"]*)" has been worked in its own worktree, committing nothing$`, c.theStoryCommittedNothing)
	ctx.Given(`^the session of "([^"]*)" reported this result:$`, c.theSessionReportedThis)
	ctx.Given(`^the session of "([^"]*)" reported a plain success$`, c.theSessionSucceeded)
	ctx.Given(`^the session of "([^"]*)" left no result at all$`, c.theSessionLeftNothing)
	ctx.Given(`^the session of "([^"]*)" left an empty result$`, c.theSessionLeftAnEmptyResult)
	ctx.Given(`^the pane of "([^"]*)" last printed "([^"]*)"$`, c.thePaneLastPrinted)
	ctx.Given(`^the run of "([^"]*)" left its boot file beside the result$`, c.theRunLeftItsBootFile)
	ctx.Given(`^the rig's tests fail, saying "([^"]*)"$`, c.theRigsTestsFail)
	ctx.Given(`^the rig's tests fail with a vitest run whose last lines are a DOM dump$`, c.theRigsTestsFailWithADOMDump)
	ctx.Then(`^that mail names the failing tests before the last lines of the tests$`, c.thatMailNamesTheFailingTestsFirst)
	ctx.Then(`^the run of "([^"]*)" keeps the whole output of the tests in gate.log$`, c.theRunKeepsTheGateLog)
	ctx.Given(`^the rig's tests pass$`, c.theRigsTestsPass)
	ctx.Given(`^the host has (\d+) MB of memory free$`, c.theHostHasFreeMemory)
	ctx.Given(`^the rig's tests cannot be run, saying "([^"]*)"$`, c.theRigsTestsCannotBeRun)
	ctx.Given(`^the story "([^"]*)" is planned and ready to be worked here$`, c.aStoryReadyHere)
	ctx.Given(`^the ledger already holds a line from an earlier story$`, c.theLedgerAlreadyHoldsALine)
	ctx.Given(`^a formula was poured for "([^"]*)" and one of its steps is still open$`, c.aFormulaWithAnOpenStep)
	ctx.Given(`^a formula was poured for "([^"]*)" and only the closing-comment step is still open$`, c.aFormulaWithOnlyTheClosingStepOpen)
	ctx.Given(`^a formula was poured for "([^"]*)" and its session closed (\d+) of its 3 steps$`, func(id string, closed int) error {
		_, err := pourFormula(c.tracker, id, closed)
		return err
	})
	ctx.Then(`^nothing of the formula poured for "([^"]*)" is left open, its root and (\d+) steps? closed saying "([^"]*)"$`,
		func(id string, steps int, text string) error { return formulaClosedSaying(c.tracker, id, steps, text) })
	ctx.Given(`^a formula was poured for "([^"]*)" and every step, the closing-comment step too, is closed$`, c.aFormulaWithEveryStepClosed)
	ctx.Given(`^the comment "([^"]*)" was written on "([^"]*)" after its newest commit$`, c.aCommentWasWrittenAfterTheNewestCommit)
	ctx.Given(`^a closing comment with "([^"]*)" and "([^"]*)" was written on "([^"]*)" (after|before) its newest commit$`, c.aClosingCommentWasWritten)
	ctx.Given(`^the story "([^"]*)" is claimed here with no session behind it$`, c.aStoryClaimedWithNoSession)
	ctx.Given(`^the story "([^"]*)" is claimed here, its landing was refused and its session has ended$`, c.aStoryWhoseLandingWasRefused)
	ctx.Given(`^the session of "([^"]*)" left these uncommitted in its worktree:$`, c.theSessionLeftUncommittedWork)
	ctx.Given(`^a commit on the branch of "([^"]*)" carries "([^"]*)"$`, c.aCommitCarrying)
	ctx.Given(`^a commit on the branch of "([^"]*)" adds an executable "([^"]*)" at the repo root$`, c.aCommitAddingAnExecutable)
	ctx.Given(`^a commit on the branch of "([^"]*)" adds the file "([^"]*)" of (\d+) MB$`, c.aCommitAddingABigFile)
	ctx.Given(`^the other host landed its own work on "([^"]*)" while "([^"]*)" was worked$`, c.theOtherHostLandedFirst)
	ctx.Given(`^the other host lands its own work the moment mw first tries to push$`, c.theOtherHostRacesThePush)
	ctx.Given(`^the origin refuses every push, saying:$`, c.theOriginRefusesEveryPush)
	ctx.Given(`^the origin fails the first push with a transient fault at the remote, then accepts it, saying:$`, c.theOriginFaultsOnceThenAccepts)
	ctx.Given(`^the origin fails every push with a transient fault at the remote, saying:$`, c.theOriginFaultsOnEveryPush)
	ctx.Given(`^the tracker refuses to close "([^"]*)", saying: (.+)$`, c.theTrackerRefusesToClose)
	ctx.Given(`^the tracker will take a close of "([^"]*)" again$`, c.theTrackerTakesACloseAgain)
	ctx.Given(`^the tracker cannot record the run state, saying: (.+)$`, c.theTrackerCannotRecordTheRunState)
	ctx.Given(`^the tracker can record the run state again$`, c.theTrackerCanRecordTheRunStateAgain)
	ctx.Given(`^the vault holds work of its own that nobody committed, to "([^"]*)"$`, c.theVaultHoldsOtherWork)
	ctx.Given(`^the vault refuses a commit, saying: (.+)$`, c.theVaultRefusesACommit)
	ctx.Given(`^the vault takes a commit again$`, c.theVaultTakesACommitAgain)
	ctx.Given(`^the terminal still holds the exited session of "([^"]*)"$`, c.theTerminalHoldsAnExitedSession)

	registerNextMailSteps(ctx, c)
	registerNextRigSteps(ctx, c)
	registerNextAfterLandingSteps(ctx, c)
	registerNextDeployedCheckedSteps(ctx, c)
	registerNextBackendSteps(ctx, c)
	registerNextUnfinishedSteps(ctx, c)
	registerNextRebaseSteps(ctx, c)
	registerNextUnionSteps(ctx, c)
	registerNextMergeFixSteps(ctx, c)
	registerNextSpecsSteps(ctx, c)
	registerRelatedTestsSteps(ctx, c)
	registerBuilderGateSteps(ctx, c)
	registerNextReattemptSteps(ctx, c)
	registerNextClosingOutSteps(ctx, c)
	registerRetryFromBranchSteps(ctx, c)
	registerNextGristExampleSteps(ctx, c)
	registerNextGiveBackSteps(ctx, c)
	registerNextStampSteps(ctx, c)
	registerOpenStepsGuardSteps(ctx, c)
	registerNextVersionSteps(ctx, c)
	registerNextChangelogSteps(ctx, c)
	registerNextCommonErrorsSteps(ctx, c)
	registerAcNotMetSteps(ctx, c)
	registerFoundNotFixedSteps(ctx, c)
	registerFoundFoldSteps(ctx, c)
	registerAcceptanceChangedSteps(ctx, c)
	registerTesterSteps(ctx, c)
	registerNextCrossSlotSteps(ctx, c)
	registerNextGateSteps(ctx, c)
	registerNextMovingTargetSteps(ctx, c)
	registerNextBatchSteps(ctx, c)
	registerEpicBranchSteps(ctx, c)
	registerEpicReachedSteps(ctx, c)
	registerEpicLandingSteps(ctx, c)
	registerNextSlotCapSteps(ctx, c)
	registerBatchLandSteps(ctx, c)
	registerBatchLandTagSteps(ctx, c)
	registerVaultLeftoversSteps(ctx, c)
	registerHarnessOverloadSteps(ctx, c)

	ctx.When(`^mw closes out "([^"]*)"$`, c.mwClosesOut)
	ctx.When(`^mw closes out "([^"]*)" a second time$`, c.mwClosesOut)
	ctx.When(`^mw closes out "([^"]*)" a third time$`, c.mwClosesOut)
	ctx.When(`^mw closes out "([^"]*)" a fourth time$`, c.mwClosesOut)

	ctx.Then(`^the work of "([^"]*)" is on "([^"]*)" at the rig's origin$`, c.theWorkIsOnTheOrigin)
	ctx.Then(`^the other host's work is still on "([^"]*)" at the rig's origin$`, c.theOtherHostsWorkIsStillThere)
	ctx.Then(`^nothing was landed on "([^"]*)"$`, c.nothingWasLandedOn)
	ctx.Then(`^it landed as a fast-forward$`, c.itLandedAsAFastForward)
	ctx.Then(`^it landed as a merge commit$`, c.itLandedAsAMergeCommit)
	ctx.Then(`^mw pushed twice and forced nothing$`, c.mwPushedTwiceAndForcedNothing)
	ctx.Then(`^the rig's tests were run (\d+) times$`, c.theRigsTestsWereRun)
	ctx.Then(`^the story "([^"]*)" is closed$`, c.theStoryIsClosed)
	ctx.Then(`^the story "([^"]*)" is not closed$`, c.theStoryIsNotClosed)
	ctx.Then(`^the story "([^"]*)" is open, unclaimed and carries no run state label$`, c.theStoryIsOpenUnclaimedAndCarriesNoRunState)
	ctx.Then(`^the story "([^"]*)" is held, not open$`, c.theStoryIsHeldNotOpen)
	ctx.Then(`^the demo "([^"]*)" waits for the Governor, though it landed$`, c.theDemoWaitsForTheGovernor)
	ctx.Then(`^the session of "([^"]*)" is closed$`, c.theSessionIsClosed)
	ctx.Then(`^the story "([^"]*)" is held blocked$`, c.theStoryIsHeldBlocked)
	ctx.Then(`^the story "([^"]*)" carries a comment quoting: (.+)$`, c.theStoryCarriesACommentQuoting)
	ctx.Then(`^the story "([^"]*)" carries no comment quoting: (.+)$`, c.theStoryCarriesNoCommentQuoting)
	ctx.Then(`^the comment on "([^"]*)" and the report name that commit$`, c.theCommentAndReportNameTheCommit)
	ctx.Then(`^the comment on "([^"]*)" and the report say uncommitted work was left, listing:$`, c.theCommentAndReportSayUncommittedWorkWasLeft)
	ctx.Then(`^the last ledger line holds:$`, c.theLastLedgerLineHolds)
	ctx.Then(`^the report says it stopped for "([^"]*)"$`, c.theReportSaysItStoppedFor)
	ctx.Then(`^the last ledger line names "([^"]*)"$`, c.theLastLedgerLineNames)
	ctx.Then(`^the ledger still holds every line it held before$`, c.theLedgerStillHoldsEveryLine)
	ctx.Then(`^nothing is left of the worktree of "([^"]*)"$`, c.nothingIsLeftOfTheWorktree)
	ctx.Then(`^the worktree of "([^"]*)" is still there$`, c.theWorktreeIsStillThere)
	ctx.Then(`^a fresh session is running for "([^"]*)"$`, c.aFreshSessionIsRunningFor)
	c.registerBrokenOutputSteps(ctx)
	ctx.Then(`^no fresh session was started$`, c.noFreshSessionWasStarted)
	ctx.Then(`^the story "([^"]*)" is recorded as stopped$`, c.theStoryIsRecordedAsStopped)
	ctx.Then(`^the story "([^"]*)" is still recorded as blocked$`, c.theStoryIsStillRecordedAsBlocked)
	ctx.Then(`^the story "([^"]*)" is not recorded as blocked$`, c.theStoryIsNotRecordedAsBlocked)
	ctx.Then(`^the story "([^"]*)" holds no comment it did not hold before$`, c.theStoryHoldsNoNewComment)
	ctx.Then(`^the merge slot of the rig is free again$`, c.theMergeSlotIsFree)
	ctx.Then(`^the terminal holds no session of "([^"]*)"$`, c.theTerminalHoldsNoSession)
	ctx.Then(`^the session of "([^"]*)" is still on the terminal, exited$`, c.theSessionIsStillThereExited)
	ctx.Then(`^the close-out says the story is landed but still open$`, c.landedButStillOpen)
	ctx.Given(`^the story "([^"]*)" is made to wait on "([^"]*)"$`, c.theStoryWaitsOn)
	ctx.Then(`^the close-out names "([^"]*)" as what "([^"]*)" waits on, and says to remove that wait$`, c.theCloseOutNamesTheWait)
	ctx.Then(`^the ledger holds exactly one line for "([^"]*)"$`, c.theLedgerHoldsOneLineFor)
	ctx.Then(`^the ledger holds no "([^"]*)" line for "([^"]*)"$`, c.theLedgerHoldsNoSuchLineFor)
	ctx.Then(`^the close-out says the story was landed by an earlier run$`, c.theCloseOutSaysLandedEarlier)
	ctx.Then(`^the ledger holds (\d+) lines for "([^"]*)"$`, c.theLedgerHoldsLinesFor)
	ctx.Then(`^the first ledger line for "([^"]*)" holds:$`, c.theFirstLedgerLineForHolds)
	ctx.Then(`^the last ledger line holds no token figure$`, c.theLastLedgerLineHoldsNoTokenFigure)
	ctx.Then(`^the ledger still holds, unchanged, what the first close-out left in it$`, c.theLedgerIsUnchangedSinceTheFirstCloseOut)
	ctx.Then(`^mw status counts today's fuel as (.+)$`, c.mwStatusCountsTodaysFuelAs)
	ctx.Then(`^git was asked to merge once and to push once$`, c.mergedOncePushedOnce)
	ctx.Then(`^mw committed to the vault exactly:$`, c.mwCommittedToTheVaultExactly)
	ctx.Then(`^that vault commit names "([^"]*)" and signs nothing$`, c.theVaultCommitNames)
	ctx.Then(`^the hosts were brought level$`, c.theHostsWereBroughtLevel)
	ctx.Then(`^the close-out says the hosts could not be brought level, naming "([^"]*)"$`, c.theHostsCouldNotBeBroughtLevel)
	ctx.Then(`^the close-out notes that the vault could not be committed$`, c.theVaultCommitFailureIsNoted)
	ctx.Then(`^the vault commit does not hold "([^"]*)"$`, c.theVaultCommitDoesNotHold)
	ctx.Then(`^the report says the run record of "([^"]*)" was missing$`, c.theRunRecordWasMissing)
	ctx.Then(`^that ledger line holds only the first line of what the origin said$`, c.theLedgerLineHoldsOnlyTheFirstRefusalLine)
	ctx.Then(`^the run of "([^"]*)" holds a landing error with every line the origin said$`, c.theRunHoldsTheWholeLandingError)
	ctx.Then(`^the run of "([^"]*)" holds no landing error$`, c.theRunHoldsNoLandingError)
	ctx.Then(`^the landing error of "([^"]*)" says it was tried (\d+) times$`, c.theLandingErrorSaysHowManyTriesWereMade)
	ctx.Then(`^the comment on "([^"]*)" quotes every line the origin said$`, c.theCommentQuotesTheWholeRefusal)

	registerCheckSteps(ctx, c)
	registerNextLeaseSteps(ctx, c)
	registerNextFilesSteps(ctx, c)
	registerNextRunningSteps(ctx, c)
}

// rigKey is the name of the scenario's rig: the one it was checked out as,
// "millwright" when none was.
func (c *nextContext) rigKey() string {
	if c.rigName == "" {
		return "millwright"
	}
	return c.rigName
}

// workspace makes the temp directory a scenario keeps everything in, once.
func (c *nextContext) workspace() (string, error) {
	if c.root != "" {
		return c.root, nil
	}
	root, err := scenarioTempDir("", "mw-next-")
	if err != nil {
		return "", fmt.Errorf("making a workspace: %w", err)
	}
	c.root = root
	return root, nil
}

func (c *nextContext) aFactoryVault() error {
	root, err := c.workspace()
	if err != nil {
		return err
	}
	c.vault = filepath.Join(root, "vault")
	seat := filepath.Join(c.vault, vault.SeatsDir, nextSeat)
	if err := os.MkdirAll(seat, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(seat, vault.CharterFile), []byte(nextCharter), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(seat, application.LedgerFileName), []byte(nextLedger), 0o644)
}

// theSeatKeepsAFactsFolder makes seats/builder/rigs/<rig>/, which is what makes
// a rig a facts rig to mw memory; a rig without it is a flat-file rig.
func (c *nextContext) theSeatKeepsAFactsFolder(rigName string) error {
	return os.MkdirAll(filepath.Join(c.vault, vault.SeatsDir, nextSeat, vault.RigsDir, rigName), 0o755)
}

// aRigFromABareOrigin makes the bare repository standing in for the rig's
// origin, the clone standing in for the other host, and this host's checkout —
// and the two scripts a scenario needs: a git that logs what it was asked to do,
// and the rig's "tests", which are trivial and count their own runs.
func (c *nextContext) aRigFromABareOrigin(name string) error {
	if !rig.Available() {
		return fmt.Errorf("%s is not on PATH", rig.Program)
	}
	root, err := c.workspace()
	if err != nil {
		return err
	}

	origin := filepath.Join(root, "origin.git")
	if err := gitRun(root, "git", "init", "--bare", "-q", "-b", "main", origin); err != nil {
		return err
	}

	c.seed = filepath.Join(root, "other-host")
	if err := gitRun(root, "git", "clone", "-q", origin, c.seed); err != nil {
		return err
	}
	if err := gitIdentify(c.seed); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(c.seed, "README.md"), []byte("# "+name+"\n"), 0o644); err != nil {
		return err
	}
	for _, args := range [][]string{
		{"add", "-A"}, {"commit", "-qm", "The rig opens"}, {"push", "-q", "-u", "origin", "main"},
	} {
		if err := gitRun(c.seed, "git", args...); err != nil {
			return err
		}
	}

	c.rigName = name
	c.rig = filepath.Join(root, "rigs", name)
	if err := gitRun(root, "git", "clone", "-q", origin, c.rig); err != nil {
		return err
	}
	if err := gitIdentify(c.rig); err != nil {
		return err
	}

	c.checkLog = filepath.Join(root, "checks.log")
	c.checkCommand = fmt.Sprintf("printf 'run\\n' >> %s", c.checkLog)
	c.racer = filepath.Join(root, "racer.sh")
	return c.writeGitWrapper()
}

// writeGitWrapper puts a git in front of git: it writes down every command mw
// asks for, and — when a scenario has left a racer script beside it — lets the
// other host land its work in the instant before mw's first push.
func (c *nextContext) writeGitWrapper() error {
	c.gitLog = filepath.Join(c.root, "git.log")
	c.gitProgram = filepath.Join(c.root, "git-wrapper.sh")
	script := fmt.Sprintf(`#!/bin/sh
printf '%%s\n' "$*" >> %s
if [ "$1" = push ] && [ -x %s ] && [ ! -f %s.done ]; then
  : > %s.done
  %s
fi
exec git "$@"
`, c.gitLog, c.racer, c.racer, c.racer, c.racer)
	return os.WriteFile(c.gitProgram, []byte(script), 0o755)
}

func (c *nextContext) aPlanWorkedHere(epic, host, branch string) error {
	c.tracker.AddEpic(epic, domain.Path{
		Rig: c.rigKey(), Branch: branch, Harness: domain.HarnessClaude,
		Model: domain.ModelOpus, Effort: domain.EffortHigh, Host: host,
	})
	c.lastEpic = epic
	return nil
}

// theStoryWaitsOn is a dependency on another story, which beads then refuses
// to close the waiting story over.
func (c *nextContext) theStoryWaitsOn(id, blocker string) error {
	return c.tracker.AddBlocker(context.Background(), id, blocker)
}

// theCloseOutNamesTheWait is the report naming the story the close waits on and
// the command that ends the wait, rather than only the tracker's refusal.
func (c *nextContext) theCloseOutNamesTheWait(blocker, id string) error {
	said := c.printed.String()
	for _, want := range []string{id + " cannot close: it waits on " + blocker, "bd dep remove " + id + " " + blocker} {
		if !strings.Contains(said, want) {
			return fmt.Errorf("expected the report to say %q, got:\n%s", want, said)
		}
	}
	return nil
}

func (c *nextContext) aStoryReadyHere(id string) error {
	c.tracker.AddStory(c.lastEpic, domain.Story{ID: id, Title: "The story " + id})
	return nil
}

// theStoryHasBeenWorked leaves the world as a finished session leaves it: the
// story claimed and running, its worktree cut from the target branch, and a
// commit on its branch that nothing else has.
func (c *nextContext) theStoryHasBeenWorked(id string) error {
	if err := c.worked(id); err != nil {
		return err
	}
	dir := application.WorktreeDir(c.rig, id)
	if err := os.WriteFile(filepath.Join(dir, id+".md"), []byte("the work of "+id+"\n"), 0o644); err != nil {
		return err
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-qm", "The work of " + id}} {
		if err := gitRun(dir, "git", args...); err != nil {
			return err
		}
	}
	return nil
}

func (c *nextContext) theStoryCommittedNothing(id string) error {
	return c.worked(id)
}

// theSessionLeftUncommittedWork is a session that ended its turn with work in
// its worktree and never committed it: the first path is a file the rig already
// tracks, changed in place, and the rest are new files, so that both kinds of
// dirty are in the worktree — a subdirectory among them, which git would
// otherwise fold into one line.
func (c *nextContext) theSessionLeftUncommittedWork(id string, table *godog.Table) error {
	dir := application.WorktreeDir(c.rig, id)
	for _, row := range table.Rows {
		file := row.Cells[0].Value
		full := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte("left undone by the session of "+id+"\n"), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// worked claims a story and cuts it the worktree a dispatch would have.
func (c *nextContext) worked(id string) error {
	if err := c.aStoryReadyHere(id); err != nil {
		return err
	}
	return c.claimAndCut(id)
}

// claimAndCut claims a story the tracker holds and cuts it the worktree a
// dispatch would have.
func (c *nextContext) claimAndCut(id string) error {
	ctx := context.Background()
	if err := c.tracker.ClaimStory(ctx, id); err != nil {
		return err
	}
	if err := c.tracker.SetStoryState(ctx, id, application.RunState, application.RunRunning, "dispatched"); err != nil {
		return err
	}

	// "true" stands in for npm: a fixture rig has a package-lock.json, and npm ci must not run for real (mw-gq6.1126).
	worktrees := rig.New(rig.WithNpm("true"))
	if err := worktrees.Fetch(ctx, c.rig); err != nil {
		return err
	}
	dir := application.WorktreeDir(c.rig, id)
	if err := worktrees.Add(ctx, c.rig, dir, application.StoryBranch(id), application.StartPoint("origin", "main")); err != nil {
		return err
	}
	return gitIdentify(dir)
}

// aStoryClaimedWithNoSession is a session that went away without closing its
// story out: the claim is there, the runner has nothing.
func (c *nextContext) aStoryClaimedWithNoSession(id string) error {
	if err := c.aStoryReadyHere(id); err != nil {
		return err
	}
	return c.tracker.ClaimStory(context.Background(), id)
}

// aStoryWhoseLandingWasRefused is a story an earlier close-out stopped on: the
// claim is here, the session is gone, and stop() left run=blocked and its
// reason as a comment. The comments held now are counted, so that a later step
// can tell a new one from that one.
func (c *nextContext) aStoryWhoseLandingWasRefused(id string) error {
	if err := c.aStoryClaimedWithNoSession(id); err != nil {
		return err
	}
	ctx := context.Background()
	if err := c.tracker.CommentOnStory(ctx, id, "mw next did not close this story out: the push was refused"); err != nil {
		return err
	}
	if err := c.tracker.SetStoryState(ctx, id, application.RunState, application.RunBlocked, "the push was refused"); err != nil {
		return err
	}
	if c.commentsWere == nil {
		c.commentsWere = map[string]int{}
	}
	c.commentsWere[id] = len(c.tracker.Comments(id))
	return nil
}

func (c *nextContext) theStoryIsStillRecordedAsBlocked(id string) error {
	if got := c.tracker.State(id, application.RunState); got != application.RunBlocked {
		return fmt.Errorf("expected %s to still be recorded %s=%s, got %q", id, application.RunState, application.RunBlocked, got)
	}
	return nil
}

func (c *nextContext) theStoryIsNotRecordedAsBlocked(id string) error {
	if got := c.tracker.State(id, application.RunState); got == application.RunBlocked {
		return fmt.Errorf("expected %s not to be recorded %s=%s, but it is", id, application.RunState, got)
	}
	return nil
}

func (c *nextContext) theStoryHoldsNoNewComment(id string) error {
	was, ok := c.commentsWere[id]
	if !ok {
		return fmt.Errorf("no comments were counted on %s before the close-out", id)
	}
	if comments := c.tracker.Comments(id); len(comments) != was {
		return fmt.Errorf("expected %s to hold the %d comment(s) it held before, got %d: %q", id, was, len(comments), comments)
	}
	return nil
}

// aCommitCarrying puts one more commit on a story's branch whose message
// carries the line given — an AI signing the work, which is the one thing this
// factory's commits never do. The short hash is kept, because what a close-out
// that refuses to land it must say is which commit.
func (c *nextContext) aCommitCarrying(id, line string) error {
	dir := application.WorktreeDir(c.rig, id)
	if err := os.WriteFile(filepath.Join(dir, "signed.md"), []byte("more of the work of "+id+"\n"), 0o644); err != nil {
		return err
	}
	if err := gitRun(dir, "git", "add", "-A"); err != nil {
		return err
	}
	if err := gitRun(dir, "git", "commit", "-qm", "More of the work of "+id+"\n\n"+line); err != nil {
		return err
	}
	hash, err := gitSay(dir, "rev-parse", "--short", "HEAD")
	if err != nil {
		return err
	}
	c.signed = hash
	return nil
}

// aCommitAddingAnExecutable puts one more commit on a story's branch that adds
// name, at the repo root, starting as a built Linux executable does.
func (c *nextContext) aCommitAddingAnExecutable(id, name string) error {
	return c.aCommitAdding(id, name, append([]byte("\x7fELF"), make([]byte, 128)...), 0o755)
}

// aCommitAddingABigFile puts one more commit on a story's branch that adds name,
// megabytes of zeros long.
func (c *nextContext) aCommitAddingABigFile(id, name string, megabytes int) error {
	return c.aCommitAdding(id, name, make([]byte, megabytes<<20), 0o644)
}

func (c *nextContext) aCommitAdding(id, name string, content []byte, mode os.FileMode) error {
	dir := application.WorktreeDir(c.rig, id)
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, content, mode); err != nil {
		return err
	}
	if err := gitRun(dir, "git", "add", "-A"); err != nil {
		return err
	}
	return gitRun(dir, "git", "commit", "-qm", "Adds "+name+" for "+id)
}

// theCommentAndReportNameTheCommit is the whole point of refusing: a person
// told only that "a commit is signed" has to go looking, so the story's comment
// and the report both name the commit by its short hash.
func (c *nextContext) theCommentAndReportNameTheCommit(id string) error {
	if c.signed == "" {
		return fmt.Errorf("no commit was signed in this scenario")
	}
	named := false
	for _, comment := range c.tracker.Comments(id) {
		if strings.Contains(comment, c.signed) {
			named = true
		}
	}
	if !named {
		return fmt.Errorf("expected a comment on %s naming the commit %s, got %q", id, c.signed, c.tracker.Comments(id))
	}
	if said := c.printed.String(); !strings.Contains(said, c.signed) {
		return fmt.Errorf("expected the report to name the commit %s, got:\n%s", c.signed, said)
	}
	return nil
}

// theCommentAndReportSayUncommittedWorkWasLeft is the whole point of telling
// "committed nothing" from "committed nothing, and left the work lying there":
// the comment on the story and the report both say so, and both name every path.
func (c *nextContext) theCommentAndReportSayUncommittedWorkWasLeft(id string, table *godog.Table) error {
	comments := strings.Join(c.tracker.Comments(id), "\n")
	said := c.printed.String()
	for where, text := range map[string]string{"the comment on " + id: comments, "the report": said} {
		if !strings.Contains(text, "uncommitted work") {
			return fmt.Errorf("expected %s to say uncommitted work was left, got:\n%s", where, text)
		}
		for _, row := range table.Rows {
			if file := row.Cells[0].Value; !strings.Contains(text, file) {
				return fmt.Errorf("expected %s to list %s, got:\n%s", where, file, text)
			}
		}
	}
	return nil
}

func (c *nextContext) theStoryIsRecordedAsStopped(id string) error {
	if got := c.tracker.State(id, application.RunState); got != application.RunStopped {
		return fmt.Errorf("expected %s to be recorded %s=%s, got %q", id, application.RunState, application.RunStopped, got)
	}
	for _, said := range c.report.Abandoned {
		if said == id {
			return nil
		}
	}
	return fmt.Errorf("expected the report to name %s as claimed with no session behind it, got %q", id, c.report.Abandoned)
}

func (c *nextContext) theSessionReportedThis(id string, result *godog.DocString) error {
	return c.putResult(id, result.Content)
}

// plainSuccess is the result of a session that finished: 55,100 tokens, $1.50.
const plainSuccess = `{"type":"result","subtype":"success","is_error":false,"num_turns":9,` +
	`"duration_ms":600000,"session_id":"s-plain","total_cost_usd":1.5,` +
	`"usage":{"input_tokens":100,"output_tokens":2000,"cache_read_input_tokens":50000,"cache_creation_input_tokens":3000}}`

func (c *nextContext) theSessionSucceeded(id string) error {
	return c.putResult(id, plainSuccess)
}

func (c *nextContext) theSessionLeftNothing(id string) error {
	return os.RemoveAll(filepath.Join(c.vault, vault.RunsDir, id))
}

// theSessionLeftAnEmptyResult is a result file that is there, and empty — the
// shape a completed session's own real result took on mw-tgdm.5 (mw-gq6.89),
// as opposed to theSessionLeftNothing, where the file was never written at all.
func (c *nextContext) theSessionLeftAnEmptyResult(id string) error {
	return c.putResult(id, "")
}

// thePaneLastPrinted is the tail of a session's pane, read back when its
// result comes back empty (mw-gq6.89). It starts the session in the fake
// runner if nothing has yet, so a scenario need not set one up separately.
func (c *nextContext) thePaneLastPrinted(id, text string) error {
	name := application.SessionName(id)
	if _, ok := c.runner.Spec(name); !ok {
		if err := c.runner.Start(context.Background(), application.SessionSpec{Name: name, Command: []string{"claude"}}); err != nil {
			return err
		}
	}
	c.runner.Write(name, text+"\n")
	return nil
}

// theRunLeftItsBootFile is the file mw wrote to prime the session, sitting in
// the run's directory beside the result. It is untracked in the vault and stays
// that way: a close-out commits the result and never it.
func (c *nextContext) theRunLeftItsBootFile(id string) error {
	dir := filepath.Join(c.vault, vault.RunsDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, application.BootFileName), []byte("the boot prompt"), 0o644)
}

// putResult writes what the session reported where the harness would have
// redirected it.
func (c *nextContext) putResult(id, contents string) error {
	return c.putResultNamed(id, application.ResultFileName, contents)
}

func (c *nextContext) putResultNamed(id, name, contents string) error {
	dir := filepath.Join(c.vault, vault.RunsDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o644)
}

func (c *nextContext) theRigsTestsPass() error {
	c.checkCommand = fmt.Sprintf("printf 'run\\n' >> %s", c.checkLog)
	return nil
}

func (c *nextContext) theRigsTestsFail(saying string) error {
	c.checkCommand = fmt.Sprintf("printf 'run\\n' >> %s; echo '%s'; exit 1", c.checkLog, saying)
	return nil
}

// vitestDOMDump is a vitest failure as a person sees it: the tests that failed
// are named near the top, and the last lines are a testing-library DOM dump
// that names nothing.
func vitestDOMDump() string {
	var out strings.Builder
	out.WriteString(" FAIL  src/review.test.tsx > Review > shows the due count\n")
	out.WriteString("TestingLibraryElementError: Unable to find an element with the text: Due 9\n\n")
	out.WriteString(" × Review > shows the due count 31ms\n")
	out.WriteString(" ✓ Review > shows the title 4ms\n")
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&out, "    <div class=\"row-%d\">New words: 3</div>\n", i)
	}
	return out.String()
}

// theRigsTestsFailWithADOMDump has the rig's tests print vitestDOMDump and fail.
func (c *nextContext) theRigsTestsFailWithADOMDump() error {
	dump := filepath.Join(filepath.Dir(c.checkLog), "vitest.out")
	if err := os.WriteFile(dump, []byte(vitestDOMDump()), 0o644); err != nil {
		return err
	}
	c.checkCommand = fmt.Sprintf("printf 'run\\n' >> %s; cat %s; exit 1", c.checkLog, dump)
	return nil
}

// thatMailNamesTheFailingTestsFirst reads the one mail's body for the list of
// failing tests ahead of the tail of the output.
func (c *nextContext) thatMailNamesTheFailingTestsFirst() error {
	mail, err := c.theOneMail()
	if err != nil {
		return err
	}
	named := strings.Index(mail.Body, "Failing tests (")
	tail := strings.Index(mail.Body, "The last lines of")
	if named < 0 || tail < 0 || named > tail {
		return fmt.Errorf("expected the failing tests before the last lines (at %d and %d), got:\n%s", named, tail, mail.Body)
	}
	return nil
}

// theRunKeepsTheGateLog finds the whole of what the tests printed beside the
// result, including the lines the mail does not carry.
func (c *nextContext) theRunKeepsTheGateLog(id string) error {
	kept, err := os.ReadFile(filepath.Join(c.vault, vault.RunsDir, id, "gate.log"))
	if err != nil {
		return fmt.Errorf("expected the run of %s to keep the output of the tests: %w", id, err)
	}
	if want := vitestDOMDump(); string(kept) != want {
		return fmt.Errorf("expected gate.log to hold the whole output, got:\n%s", kept)
	}
	return nil
}

// theRigsTestsCannotBeRun is the toolchain missing: the shell finds no program
// to run, and says so with exit status 127.
func (c *nextContext) theRigsTestsCannotBeRun(saying string) error {
	c.checkCommand = fmt.Sprintf("printf 'run\\n' >> %s; echo '%s'; exit 127", c.checkLog, saying)
	return nil
}

func (c *nextContext) theLedgerAlreadyHoldsALine() error {
	path := filepath.Join(c.vault, vault.SeatsDir, nextSeat, application.LedgerFileName)
	held, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, append(held, []byte(nextEarlier+"\n")...), 0o644); err != nil {
		return err
	}
	return c.rememberTheLedger()
}

// rememberTheLedger writes down every line the ledger holds now, so that a
// scenario can say afterwards that none of them went anywhere.
func (c *nextContext) rememberTheLedger() error {
	lines, err := c.ledgerLines()
	if err != nil {
		return err
	}
	c.ledgerBefore = lines
	return nil
}

func (c *nextContext) ledgerLines() ([]string, error) {
	held, err := os.ReadFile(filepath.Join(c.vault, vault.SeatsDir, nextSeat, application.LedgerFileName))
	if err != nil {
		return nil, fmt.Errorf("reading the ledger: %w", err)
	}
	var lines []string
	for _, line := range strings.Split(string(held), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines, nil
}

// aFormulaWithAnOpenStep pours a formula for a story the way a dispatch does,
// and closes every step but the last: a session that stopped halfway.
func (c *nextContext) aFormulaWithAnOpenStep(id string) error {
	ctx := context.Background()
	c.tracker.AddFormula("tdd-feature",
		application.FormulaStep{Title: "Understand the story"},
		application.FormulaStep{Title: "Write the failing feature"},
		application.FormulaStep{Title: "Implement until green"},
	)
	molecule, err := c.tracker.PourFormula(ctx, "tdd-feature", id, "The story "+id, false)
	if err != nil {
		return err
	}
	if err := c.tracker.SetStoryMetadata(ctx, id, map[string]string{application.MoleculeField: molecule.RootID}); err != nil {
		return err
	}
	for _, step := range molecule.Steps[:len(molecule.Steps)-1] {
		c.tracker.CloseStep(step.ID)
	}
	return nil
}

// aFormulaWithOnlyTheClosingStepOpen pours a formula for a story and closes
// every step but the one that asks for the closing comment: a session that did
// the work, wrote the comment, and never closed that last step (mw-gq6.398).
func (c *nextContext) aFormulaWithOnlyTheClosingStepOpen(id string) error {
	ctx := context.Background()
	c.tracker.AddFormula("tdd-feature",
		application.FormulaStep{Title: "Understand the story"},
		application.FormulaStep{Title: "Implement until green"},
		application.FormulaStep{Title: "Write the closing comment and propose rig memory notes"},
	)
	molecule, err := c.tracker.PourFormula(ctx, "tdd-feature", id, "The story "+id, false)
	if err != nil {
		return err
	}
	if err := c.tracker.SetStoryMetadata(ctx, id, map[string]string{application.MoleculeField: molecule.RootID}); err != nil {
		return err
	}
	for _, step := range molecule.Steps[:len(molecule.Steps)-1] {
		c.tracker.CloseStep(step.ID)
	}
	return nil
}

// aFormulaWithEveryStepClosed pours the formula of aFormulaWithOnlyTheClosingStepOpen
// and closes the closing-comment step as well: a Builder that closed the step
// whatever it left on the story (mw-gq6.630).
func (c *nextContext) aFormulaWithEveryStepClosed(id string) error {
	if err := c.aFormulaWithOnlyTheClosingStepOpen(id); err != nil {
		return err
	}
	molecule, _ := c.tracker.Poured(id)
	c.tracker.CloseStep(molecule.Steps[len(molecule.Steps)-1].ID)
	return nil
}

// aCommentWasWrittenAfterTheNewestCommit comments on a story with text, stamped
// an hour after now, which is after the commits the scenario makes.
func (c *nextContext) aCommentWasWrittenAfterTheNewestCommit(text, id string) error {
	return c.tracker.CommentOnStoryAt(id, unescape(text), time.Now().Add(time.Hour))
}

// aClosingCommentWasWritten comments on a story with the two markers of a
// closing comment, stamped an hour after or a day before now: the story's
// commits are real git commits made as the scenario runs, so "now" is theirs.
func (c *nextContext) aClosingCommentWasWritten(howTo, memory, id, when string) error {
	at := time.Now().Add(time.Hour)
	if when == "before" {
		at = time.Now().Add(-24 * time.Hour)
	}
	return c.tracker.CommentOnStoryAt(id, "Built it.\n\n"+howTo+", for the Governor:\n1. Look.\n\n"+memory+"\nnothing", at)
}

// theOtherHostLandedFirst puts the other host's own story on the target branch
// at the origin, so that this story cannot land as a fast-forward.
func (c *nextContext) theOtherHostLandedFirst(branch, _ string) error {
	return c.otherHostLands(branch)
}

func (c *nextContext) otherHostLands(branch string) error {
	if err := os.WriteFile(filepath.Join(c.seed, nextOtherFile), []byte("the other host was here\n"), 0o644); err != nil {
		return err
	}
	for _, args := range [][]string{
		{"add", "-A"}, {"commit", "-qm", "The other host lands its own work"}, {"push", "-q", "origin", branch},
	} {
		if err := gitRun(c.seed, "git", args...); err != nil {
			return err
		}
	}
	return nil
}

// theOtherHostRacesThePush leaves a script beside the git wrapper that lands the
// other host's work in the instant before mw's first push — so that the push mw
// makes is refused by a remote that really has moved.
func (c *nextContext) theOtherHostRacesThePush() error {
	script := fmt.Sprintf(`#!/bin/sh
cd %s || exit 1
printf 'the other host was here\n' > %s
git add -A
git commit -qm "The other host lands its own work"
git push -q origin main
`, c.seed, nextOtherFile)
	return os.WriteFile(c.racer, []byte(script), 0o755)
}

// theOriginRefusesEveryPush is a hook on the bare origin that says what it is
// given, line by line, and declines: the push GitHub refused with a server
// error of several lines, which is not a lost race and so is never retried.
func (c *nextContext) theOriginRefusesEveryPush(said *godog.DocString) error {
	for _, line := range strings.Split(said.Content, "\n") {
		if strings.TrimSpace(line) != "" {
			c.refusal = append(c.refusal, strings.TrimSpace(line))
		}
	}
	said1 := filepath.Join(c.root, "refusal.txt")
	if err := os.WriteFile(said1, []byte(strings.Join(c.refusal, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	hook := fmt.Sprintf("#!/bin/sh\ncat %s >&2\nexit 1\n", said1)
	return os.WriteFile(filepath.Join(c.origin(), "hooks", "pre-receive"), []byte(hook), 0o755)
}

// writeTransientFaultHook leaves an `update` hook on the bare origin that
// prints said and declines — an `update` hook rather than a `pre-receive`
// hook, because git labels a pre-receive decline "(pre-receive hook
// declined)" whatever it is told, which this factory reads as a stated
// refusal, never a fault worth trying again; an `update` hook's decline
// carries no such wording, so what mw next sees is said itself, the same
// words GitHub's own commit_refs fault carries. once, given a marker path,
// declines only the first time it runs and accepts every push after; given
// none, it declines every time.
func (c *nextContext) writeTransientFaultHook(said *godog.DocString, once bool) error {
	c.refusal = nil
	for _, line := range strings.Split(said.Content, "\n") {
		if strings.TrimSpace(line) != "" {
			c.refusal = append(c.refusal, strings.TrimSpace(line))
		}
	}
	saidFile := filepath.Join(c.root, "transient.txt")
	if err := os.WriteFile(saidFile, []byte(strings.Join(c.refusal, "\n")+"\n"), 0o644); err != nil {
		return err
	}

	var hook string
	if once {
		marker := filepath.Join(c.root, "transient.done")
		hook = fmt.Sprintf("#!/bin/sh\nif [ -f %s ]; then exit 0; fi\n: > %s\ncat %s >&2\nexit 1\n", marker, marker, saidFile)
	} else {
		hook = fmt.Sprintf("#!/bin/sh\ncat %s >&2\nexit 1\n", saidFile)
	}
	return os.WriteFile(filepath.Join(c.origin(), "hooks", "update"), []byte(hook), 0o755)
}

func (c *nextContext) theOriginFaultsOnceThenAccepts(said *godog.DocString) error {
	return c.writeTransientFaultHook(said, true)
}

func (c *nextContext) theOriginFaultsOnEveryPush(said *godog.DocString) error {
	return c.writeTransientFaultHook(said, false)
}

// mwClosesOut runs the use case the way mw does: the real worktrees, the real
// landing, the real merge slot, the real vault and the real ledger, with
// stand-ins only for the beads database and the terminal.
func (c *nextContext) mwClosesOut(id string) error {
	if c.ledgerBefore == nil {
		if err := c.rememberTheLedger(); err != nil {
			return err
		}
	}
	before, err := gitSay(filepath.Join(c.root, "origin.git"), "rev-parse", "main")
	if err != nil {
		return err
	}
	c.originBefore = before

	c.report, c.err = c.nextUseCase().Run(context.Background(), id)

	if c.afterFirst == nil {
		lines, err := c.ledgerLines()
		if err != nil {
			return err
		}
		c.afterFirst = lines
	}
	return nil
}

// nextUseCase is the close-out the way mw builds it: the real worktrees, the
// real landing, the real merge slot, the real vault and the real ledger, with
// stand-ins only for the beads database and the terminal. mw land is built on
// the same (features/batch_land.feature).
func (c *nextContext) nextUseCase() application.Next {
	worktrees := rig.New(rig.WithProgram(c.gitProgram), rig.WithNpm("true"))
	c.worktrees = worktrees
	rigs := map[string]string{c.rigKey(): c.rig}
	files := vault.New(c.vault)
	boot := application.SeatBoot{
		Vault: files, Harness: claude.New(), Seat: nextSeat, Host: nextHost,
		After: []string{"mw", "next"},
	}

	// Every scenario but mw-gq6.87's own commits through the in-memory files
	// fake; those commit to the real clone, so that they can read git's own
	// status back and prove nothing tracked was left dirty.
	var filesPort application.VaultFiles = c.files
	if c.realVault {
		filesPort = files
	}

	var tracker application.WorkTracker = c.tracker
	var heartbeatWait func(context.Context, time.Duration) error
	if c.lease != nil {
		tracker, heartbeatWait = c.lease.watch(c.tracker), c.lease.wait
	}
	if c.duringCloseOut != nil || c.afterStoryRead != nil {
		tracker = &markedThenTick{WorkTracker: tracker, hook: c.duringCloseOut, afterRead: c.afterStoryRead}
	}

	// Only mw next and mw land are given the related-tests line: mw check is
	// built without it (features/steps/check_steps.go), as mw suite is.
	var related application.RelatedChecks
	if len(c.related) > 0 {
		related = rig.NewChecks(rig.WithRelatedCommands(c.related))
	}

	// mw next and mw check are given the named-tests line, with which the tests
	// a merged result fails are run on the target branch alone (mw-gq6.645).
	var named application.NamedChecks
	if len(c.named) > 0 {
		named = rig.NewChecks(rig.WithNamedCommands(c.named))
	}

	var smoke application.GristSmokeAfter
	if c.smokeWatch != nil {
		smoke = c.smokeAfter()
	}
	if c.smokeUnhosted {
		smoke = application.GristSmokeAfter{Touches: allTouched{}}
	}

	return application.Next{
		Tracker:       tracker,
		Load:          c.nextLoad,
		HeartbeatWait: heartbeatWait,
		Smoke:         smoke,
		Home:          c.homeReader(),
		Worktrees:     worktrees,
		Landing:       worktrees,
		Changes:       worktrees,
		AddedLines:    worktrees,
		Errors:        files,
		RigFacts:      files,
		Checks:        rig.NewChecks(rig.WithCommand(c.checkCommand), rig.WithSpecCommands(c.specCommands), rig.WithTimingTests(c.timingTests)),
		SpecChecks:    rig.NewChecks(rig.WithCommand(c.checkCommand), rig.WithSpecCommands(c.specCommands), rig.WithTimingTests(c.timingTests)),
		GateParts:     rig.NewChecks(rig.WithCommand(c.checkCommand), rig.WithParts(map[string][]application.GatePart{c.rigKey(): c.gateParts}), rig.WithDataScope(c.dataScope), rig.WithReachedLines(c.related, c.builderGate)),
		GateRecords:   files,
		Slot:          c.mergeSlot(),
		CrossSlot:     c.crossSlot(),
		GateLock:      c.gateLock(),
		Vault:         files,
		Rules:         files,
		Files:         filesPort,
		Mailbox:       c.mailbox,
		Runner:        c.runner,
		Heartbeats:    c.beating,
		Leftovers:     c.leftovers,
		Memory:        c.tracker,
		Sync:          application.Sync{Vault: c.files, Tracker: c.tracker, Host: nextHost},
		Dispatch: application.Dispatch{
			Tracker:   c.tracker,
			Worktrees: worktrees,
			Runner:    c.runner,
			Boot:      boot,
			Host:      nextHost,
			Cap:       1,
			Rigs:      rigs,
			Out:       c.dispatchOut(),
		},
		Boot: boot,
		Seat: nextSeat,
		Host: nextHost,
		Rigs: rigs,

		JoinFolds:       !c.joinFoldsOff,
		RetryFromBranch: !c.fromMain,
		HasGristTestKey: c.hostGristKey(),
		RescopedByMayor: c.rescopedBy,
		MetByMayor:      c.metBy,
		MetByMayorGiven: c.metByGiven,
		Now:             func() time.Time { return time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC) },
		Out:             &c.printed,
		Err:             &c.stderr,

		AfterLanding:   rig.NewAfterLanding(rig.WithAfterCommands(c.afterCommands), rig.WithAfterLimit(c.afterLimit)),
		DeploySlot:     rig.NewSlots(rig.WithSlotSuffix(rig.AfterLandingSlotSuffix), rig.WithSlotWait(slotPatience), rig.WithSlotPoll(20*time.Millisecond)),
		AfterRetryWait: c.afterRetry,
		LiveSite:       c.liveWeb(),
		LiveCheckBound: c.liveBound,
		Backend:        c.backendStage(),
		Units:          c.unitRestarter(),
		Stamps:         c.stamps,
		Tester:         c.testerTrial(),

		RelatedChecks:  related,
		NamedChecks:    named,
		NamedElsewhere: c.namedElsewhere(),
	}
}

// theHostHasFreeMemory says what mw next reads of the host before it starts a
// session: a calm load and this much memory, so that only the memory floor can
// say it has no room.
func (c *nextContext) theHostHasFreeMemory(mb int) error {
	c.nextLoad = &apptest.FakeHostLoad{Reading: application.LoadReading{Cores: 16, MemAvailableMB: int64(mb), MemKnown: true}}
	return nil
}

// mergeSlot is the real merge slot, or the stand-in a scenario set.
func (c *nextContext) mergeSlot() application.MergeSlot {
	if c.slot != nil {
		return c.slot
	}
	return rig.NewSlots(rig.WithSlotWait(slotPatience), rig.WithSlotPoll(20*time.Millisecond))
}

func (c *nextContext) origin() string { return filepath.Join(c.root, "origin.git") }

func (c *nextContext) theWorkIsOnTheOrigin(id, branch string) error {
	if _, err := gitSay(c.origin(), "show", branch+":"+id+".md"); err != nil {
		return fmt.Errorf("expected the work of %s on %s at the origin (the close-out said: %v): %w", id, branch, c.err, err)
	}
	if !c.report.Landed {
		return fmt.Errorf("expected the report to say it landed, got %+v (err %v)", c.report, c.err)
	}
	return nil
}

func (c *nextContext) theOtherHostsWorkIsStillThere(branch string) error {
	if _, err := gitSay(c.origin(), "show", branch+":"+nextOtherFile); err != nil {
		return fmt.Errorf("expected the other host's work to still be on %s: %w", branch, err)
	}
	return nil
}

func (c *nextContext) nothingWasLandedOn(branch string) error {
	now, err := gitSay(c.origin(), "rev-parse", branch)
	if err != nil {
		return err
	}
	if now != c.originBefore {
		return fmt.Errorf("expected %s at the origin to be untouched at %s, got %s", branch, c.originBefore, now)
	}
	if c.report.Landed {
		return fmt.Errorf("expected the report to say nothing landed, got %+v", c.report)
	}
	return nil
}

func (c *nextContext) itLandedAsAFastForward() error {
	if !c.report.How.FastForward {
		return fmt.Errorf("expected a fast-forward, got %+v", c.report.How)
	}
	return nil
}

func (c *nextContext) itLandedAsAMergeCommit() error {
	if c.report.How.FastForward {
		return fmt.Errorf("expected a merge commit, got a fast-forward: %+v", c.report.How)
	}
	return nil
}

func (c *nextContext) mwPushedTwiceAndForcedNothing() error {
	asked, err := os.ReadFile(c.gitLog)
	if err != nil {
		return fmt.Errorf("reading what mw asked git for: %w", err)
	}
	pushes := 0
	for _, line := range strings.Split(string(asked), "\n") {
		if !strings.HasPrefix(line, "push ") {
			continue
		}
		pushes++
		for _, forced := range []string{"--force", " -f ", "+refs/", "--mirror"} {
			if strings.Contains(line+" ", forced) {
				return fmt.Errorf("mw forced a push: %q", line)
			}
		}
	}
	if pushes != 2 {
		return fmt.Errorf("expected two pushes — one refused, one accepted — got %d in:\n%s", pushes, asked)
	}
	if c.report.Pushes != 2 {
		return fmt.Errorf("expected the report to say two pushes, got %d", c.report.Pushes)
	}
	return nil
}

func (c *nextContext) theRigsTestsWereRun(times int) error {
	ran := 0
	if held, err := os.ReadFile(c.checkLog); err == nil {
		ran = strings.Count(string(held), "run\n")
	}
	if ran != times {
		return fmt.Errorf("expected the rig's tests to have been run %d times, got %d", times, ran)
	}
	return nil
}

func (c *nextContext) theStoryIsClosed(id string) error {
	detail, err := c.tracker.ShowStory(context.Background(), id)
	if err != nil {
		return err
	}
	if detail.Status != apptest.StatusClosed {
		return fmt.Errorf("expected %s to be closed, got %q (the close-out said: %v)", id, detail.Status, c.err)
	}
	if !c.report.Closed {
		return fmt.Errorf("expected the report to say %s was closed, got %+v", id, c.report)
	}
	return nil
}

// theStoryIsHeldNotOpen is a story the tracker has deferred and nobody holds:
// no dispatch tick takes it until the Mayor lets it through.
func (c *nextContext) theStoryIsHeldNotOpen(id string) error {
	detail, err := c.tracker.ShowStory(context.Background(), id)
	if err != nil {
		return err
	}
	if detail.Status != apptest.StatusDeferred || detail.Assignee != "" {
		return fmt.Errorf("expected %s to be held (%s) with no claim, got status %q, assignee %q", id, apptest.StatusDeferred, detail.Status, detail.Assignee)
	}
	return nil
}

func (c *nextContext) theStoryIsNotClosed(id string) error {
	detail, err := c.tracker.ShowStory(context.Background(), id)
	if err != nil {
		return err
	}
	if detail.Status == apptest.StatusClosed {
		return fmt.Errorf("expected %s not to be closed, but it is", id)
	}
	return nil
}

// theDemoWaitsForTheGovernor is a landed demo: not closed, open and labelled
// hitl so no dispatcher takes it and the Governor's review queue lists it,
// unclaimed so his "Looks good" can close it, and recorded landed.
func (c *nextContext) theDemoWaitsForTheGovernor(id string) error {
	detail, err := c.tracker.ShowStory(context.Background(), id)
	if err != nil {
		return err
	}
	if detail.Status != apptest.StatusOpen {
		return fmt.Errorf("expected %s to be left open (%s), got %q (the close-out said: %v)", id, apptest.StatusOpen, detail.Status, c.err)
	}
	if !detail.Hitl() || !slices.Contains(detail.Labels, application.LabelHitl) {
		return fmt.Errorf("expected %s to be labelled %s, got %v", id, application.LabelHitl, detail.Labels)
	}
	if detail.Assignee != "" {
		return fmt.Errorf("expected the claim on %s to be given back, got %q", id, detail.Assignee)
	}
	if got := c.tracker.State(id, application.RunState); got != application.RunLanded {
		return fmt.Errorf("expected %s to be recorded %s=%s, got %q", id, application.RunState, application.RunLanded, got)
	}
	return nil
}

func (c *nextContext) theSessionIsClosed(id string) error {
	status, err := c.runner.Status(context.Background(), application.SessionName(id))
	if err != nil {
		return err
	}
	if status.State != application.StateGone {
		return fmt.Errorf("expected the session of %s to be closed, got %+v", id, status)
	}
	return nil
}

func (c *nextContext) theStoryIsHeldBlocked(id string) error {
	if got := c.tracker.State(id, application.RunState); got != application.RunBlocked {
		return fmt.Errorf("expected %s to be recorded %s=%s, got %q", id, application.RunState, application.RunBlocked, got)
	}
	if c.err == nil {
		return fmt.Errorf("expected the close-out to say it stopped, but it reported no failure")
	}
	return nil
}

func (c *nextContext) theStoryCarriesACommentQuoting(id, words string) error {
	want := strings.TrimSpace(words)
	comments := c.tracker.Comments(id)
	for _, comment := range comments {
		if strings.Contains(comment, want) {
			return nil
		}
	}
	return fmt.Errorf("expected a comment on %s quoting %q, got %q", id, want, comments)
}

func (c *nextContext) theStoryCarriesNoCommentQuoting(id, words string) error {
	want := strings.TrimSpace(words)
	for _, comment := range c.tracker.Comments(id) {
		if strings.Contains(comment, want) {
			return fmt.Errorf("expected no comment on %s quoting %q, got %q", id, want, comment)
		}
	}
	return nil
}

func (c *nextContext) theLastLedgerLineHolds(table *godog.Table) error {
	lines, err := c.ledgerLines()
	if err != nil {
		return err
	}
	if len(lines) == 0 {
		return fmt.Errorf("the ledger is empty")
	}
	last := lines[len(lines)-1]
	for _, row := range table.Rows {
		want := strings.TrimSpace(row.Cells[0].Value)
		if !strings.Contains(last, want) {
			return fmt.Errorf("expected the last ledger line to hold %q, got:\n%s", want, last)
		}
	}
	return nil
}

func (c *nextContext) theLastLedgerLineNames(id string) error {
	lines, err := c.ledgerLines()
	if err != nil {
		return err
	}
	if len(lines) == 0 || !strings.Contains(lines[len(lines)-1], id) {
		return fmt.Errorf("expected the last ledger line to name %s, got %q", id, lines)
	}
	return nil
}

func (c *nextContext) theLedgerStillHoldsEveryLine() error {
	lines, err := c.ledgerLines()
	if err != nil {
		return err
	}
	held := strings.Join(lines, "\n")
	for _, before := range c.ledgerBefore {
		if !strings.Contains(held, before) {
			return fmt.Errorf("the ledger no longer holds the line %q", before)
		}
	}
	if len(lines) != len(c.ledgerBefore)+1 {
		return fmt.Errorf("expected exactly one line to have been added to the %d there were, got %d",
			len(c.ledgerBefore), len(lines))
	}
	return nil
}

func (c *nextContext) nothingIsLeftOfTheWorktree(id string) error {
	dir := application.WorktreeDir(c.rig, id)
	if _, err := os.Stat(dir); err == nil {
		return fmt.Errorf("expected the worktree %s to have been taken away, but it is still there", dir)
	}
	if _, err := gitSay(c.rig, "rev-parse", "--verify", "--quiet", "refs/heads/"+application.StoryBranch(id)); err == nil {
		return fmt.Errorf("expected the branch %s to have been taken away too", application.StoryBranch(id))
	}
	return nil
}

func (c *nextContext) theWorktreeIsStillThere(id string) error {
	dir := application.WorktreeDir(c.rig, id)
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("expected the worktree %s to be left where it was: %w", dir, err)
	}
	return nil
}

func (c *nextContext) aFreshSessionIsRunningFor(id string) error {
	for _, name := range c.runner.Names() {
		if name == application.SessionName(id) {
			return nil
		}
	}
	return fmt.Errorf("expected a session for %s, got %q (the close-out said: %v)", id, c.runner.Names(), c.err)
}

// theTerminalHoldsAnExitedSession is the session a story was worked in, as it is
// when mw next runs: its command has ended, and remain-on-exit keeps it on screen.
func (c *nextContext) theTerminalHoldsAnExitedSession(id string) error {
	name := application.SessionName(id)
	err := c.runner.Start(context.Background(), application.SessionSpec{Name: name, Command: []string{"claude"}})
	if err != nil {
		return err
	}
	c.runner.Exit(name, 0)
	return nil
}

func (c *nextContext) theTerminalHoldsNoSession(id string) error {
	status, err := c.runner.Status(context.Background(), application.SessionName(id))
	if err != nil {
		return err
	}
	if status.State != application.StateGone {
		return fmt.Errorf("expected the session of %s to have been closed, got %+v (the close-out said: %v)", id, status, c.err)
	}
	return nil
}

func (c *nextContext) theSessionIsStillThereExited(id string) error {
	status, err := c.runner.Status(context.Background(), application.SessionName(id))
	if err != nil {
		return err
	}
	if !status.Finished() {
		return fmt.Errorf("expected the session of %s to be left exited on the terminal, got %+v", id, status)
	}
	return nil
}

func (c *nextContext) noFreshSessionWasStarted() error {
	if names := c.runner.Names(); len(names) != 0 {
		return fmt.Errorf("expected nothing new to have been started, got %q", names)
	}
	if c.report.Dispatched {
		return fmt.Errorf("expected no dispatch at all, but one was run: %+v", c.report.Dispatch)
	}
	return nil
}

// theTrackerRefusesToClose makes the tracker turn a close down the way beads
// turns down a close by an actor that is not the story's assignee — which is
// how a close-out comes to land a story it cannot close.
func (c *nextContext) theTrackerRefusesToClose(id, why string) error {
	c.tracker.RefuseToClose(id, strings.TrimSpace(why))
	return nil
}

func (c *nextContext) theTrackerTakesACloseAgain(id string) error {
	c.tracker.RefuseToClose(id, "")
	return nil
}

// theTrackerCannotRecordTheRunState makes the write of run=landed — the one
// that comes right after the push — fail.
func (c *nextContext) theTrackerCannotRecordTheRunState(why string) error {
	c.tracker.FailOn("SetStoryState", errors.New(strings.TrimSpace(why)))
	return nil
}

func (c *nextContext) theTrackerCanRecordTheRunStateAgain() error {
	c.tracker.FailOn("SetStoryState", nil)
	return nil
}

// theCloseOutSaysLandedEarlier is what a close-out that only closed a landing
// says: landed, by an earlier run, and nothing merged, tested or pushed again.
func (c *nextContext) theCloseOutSaysLandedEarlier() error {
	if !c.report.Landed || !c.report.LandedEarlier {
		return fmt.Errorf("expected a report saying the story was landed by an earlier run, got %+v", c.report)
	}
	if want := "by an earlier run of mw next"; !strings.Contains(c.printed.String(), want) {
		return fmt.Errorf("expected the report to say %q, got:\n%s", want, c.printed.String())
	}
	return nil
}

// theLedgerHoldsNoSuchLineFor reads the ledger for a line of this story whose
// outcome says what: "not landed" is the line a close-out writes when it lands
// nothing.
func (c *nextContext) theLedgerHoldsNoSuchLineFor(what, id string) error {
	lines, err := c.ledgerLines()
	if err != nil {
		return err
	}
	for _, line := range lines {
		if application.LedgerNamesStory(line, id) && strings.Contains(line, what) {
			return fmt.Errorf("expected no %q line for %s in the ledger, got %q", what, id, line)
		}
	}
	return nil
}

// landedButStillOpen is the state a person has to be told about plainly: the
// work is on the target branch and nothing will undo it, but the story is still
// open, and running mw next again is what closes it.
func (c *nextContext) landedButStillOpen() error {
	if !c.report.Landed || c.report.Closed {
		return fmt.Errorf("expected a report saying landed and not closed, got %+v", c.report)
	}
	if c.err == nil {
		return fmt.Errorf("expected the close-out to report a failure, it reported none")
	}
	said := c.printed.String()
	for _, want := range []string{"landed but still open", "mw next " + c.report.StoryID} {
		if !strings.Contains(said, want) {
			return fmt.Errorf("expected the report to say %q, got:\n%s", want, said)
		}
	}
	return nil
}

func (c *nextContext) theLedgerHoldsOneLineFor(id string) error {
	lines, err := c.ledgerLines()
	if err != nil {
		return err
	}
	held := 0
	for _, line := range lines {
		if strings.Contains(line, id) {
			held++
		}
	}
	if held != 1 {
		return fmt.Errorf("expected exactly one ledger line for %s, got %d in:\n%s", id, held, strings.Join(lines, "\n"))
	}
	return nil
}

// mergedOncePushedOnce reads what git was really asked to do, across every run
// of the close-out in this scenario: a story landed once is merged once and
// pushed once, however many times mw next is run afterwards. The landing's own
// merge is the one counted (`merge --no-edit`, made in the landing worktree,
// after the -c that defines mw's merge driver): the `merge --ff-only` that
// brings the rig checkout level is not a landing.
func (c *nextContext) mergedOncePushedOnce() error {
	asked, err := os.ReadFile(c.gitLog)
	if err != nil {
		return fmt.Errorf("reading what mw asked git for: %w", err)
	}
	merges, pushes := 0, 0
	for _, line := range strings.Split(string(asked), "\n") {
		switch {
		case strings.Contains(" "+line, " merge --no-edit "):
			merges++
		case strings.HasPrefix(line, "push "):
			pushes++
		}
	}
	if merges != 1 || pushes != 1 {
		return fmt.Errorf("expected one merge and one push, got %d and %d in:\n%s", merges, pushes, asked)
	}
	return nil
}

// theVaultHoldsOtherWork is a vault file nobody committed that is none of mw's
// business: not the seat's ledger and not the rig memory, so a close-out leaves
// it exactly where it is and the sync that follows refuses because of it.
func (c *nextContext) theVaultHoldsOtherWork(path string) error {
	c.files.Dirty = append(c.files.Dirty, path)
	return nil
}

func (c *nextContext) theVaultRefusesACommit(why string) error {
	c.files.CommitErr = fmt.Errorf("%s", strings.TrimSpace(why))
	return nil
}

func (c *nextContext) theVaultTakesACommitAgain() error {
	c.files.CommitErr = nil
	return nil
}

// mwCommittedToTheVaultExactly is the whole of the rule: a close-out commits
// the seat's ledger and that seat's memory of the story's rig, by path, and
// nothing else — never everything the vault happens to hold.
func (c *nextContext) mwCommittedToTheVaultExactly(table *godog.Table) error {
	commit, err := c.lastVaultCommit()
	if err != nil {
		return err
	}
	var want []string
	for _, row := range table.Rows {
		want = append(want, strings.TrimSpace(row.Cells[0].Value))
	}
	if strings.Join(commit.Paths, "\n") != strings.Join(want, "\n") {
		return fmt.Errorf("expected mw to commit exactly %q, got %q", want, commit.Paths)
	}
	if said := c.printed.String(); !strings.Contains(said, want[0]) {
		return fmt.Errorf("expected the report to say what was committed, got:\n%s", said)
	}
	return nil
}

// theVaultCommitNames is the message: it says which story the work belongs to,
// and it is signed by nobody — least of all by a machine.
func (c *nextContext) theVaultCommitNames(id string) error {
	commit, err := c.lastVaultCommit()
	if err != nil {
		return err
	}
	for _, want := range []string{id, "The story " + id} {
		if !strings.Contains(commit.Message, want) {
			return fmt.Errorf("expected the commit message to hold %q, got %q", want, commit.Message)
		}
	}
	if signature := application.AIAttribution(commit.Message); signature != "" {
		return fmt.Errorf("the commit message is signed by a machine: %q", signature)
	}
	return nil
}

// lastVaultCommit is the commit mw made in the vault most recently, which is
// the one the scenario running now is asking about.
func (c *nextContext) lastVaultCommit() (apptest.VaultCommit, error) {
	made := c.files.Commits()
	if len(made) == 0 {
		return apptest.VaultCommit{}, fmt.Errorf("mw committed nothing to the vault (the close-out said: %v)", c.err)
	}
	return made[len(made)-1], nil
}

func (c *nextContext) theHostsWereBroughtLevel() error {
	if !c.report.Synced {
		return fmt.Errorf("expected the hosts to have been brought level, got %+v (the close-out said: %v)", c.report, c.err)
	}
	return nil
}

// theHostsCouldNotBeBroughtLevel is the refusal that stands: a vault file mw
// may not commit is still a sync that stops, naming the file — and the story is
// landed and closed regardless, because none of that is undone.
func (c *nextContext) theHostsCouldNotBeBroughtLevel(path string) error {
	if c.err == nil {
		return fmt.Errorf("expected the close-out to say the hosts could not be brought level, it reported no failure")
	}
	for _, want := range []string{"could not be brought level", path} {
		if !strings.Contains(c.err.Error(), want) {
			return fmt.Errorf("expected the failure to hold %q, got %v", want, c.err)
		}
	}
	return nil
}

func (c *nextContext) theVaultCommitFailureIsNoted() error {
	said := c.printed.String()
	if !strings.Contains(said, "NOT committed: ") {
		return fmt.Errorf("expected the report to note that the vault could not be committed, got:\n%s", said)
	}
	return nil
}

func (c *nextContext) theVaultCommitDoesNotHold(path string) error {
	commit, err := c.lastVaultCommit()
	if err != nil {
		return err
	}
	for _, committed := range commit.Paths {
		if committed == path {
			return fmt.Errorf("expected mw not to commit %s, but it committed %q", path, commit.Paths)
		}
	}
	return nil
}

// theRunRecordWasMissing is the close-out saying, in its report, that the one
// file the story's fuel is evidenced by was not there to commit.
func (c *nextContext) theRunRecordWasMissing(id string) error {
	record := path.Join(vault.RunsDir, id, application.ResultFileName)
	said := c.printed.String()
	for _, want := range []string{record, "missing"} {
		if !strings.Contains(said, want) {
			return fmt.Errorf("expected the report to say the run record %s was missing, got:\n%s", record, said)
		}
	}
	return nil
}

// theLedgerLineHoldsOnlyTheFirstRefusalLine is the ledger's rule: a row is one
// line, so the rest of what git said is nowhere in it.
func (c *nextContext) theLedgerLineHoldsOnlyTheFirstRefusalLine() error {
	lines, err := c.ledgerLines()
	if err != nil {
		return err
	}
	if len(lines) != len(c.ledgerBefore)+1 {
		return fmt.Errorf("expected the close-out to add one ledger line, got %d before and %d after", len(c.ledgerBefore), len(lines))
	}
	last := lines[len(lines)-1]
	if !strings.Contains(last, "not landed") || !strings.Contains(last, c.refusal[0]) {
		return fmt.Errorf("expected the ledger line to say not landed and hold %q, got:\n%s", c.refusal[0], last)
	}
	for _, later := range c.refusal[1:] {
		if strings.Contains(last, later) {
			return fmt.Errorf("expected the ledger line to hold only the first line of the refusal, but it holds %q:\n%s", later, last)
		}
	}
	return nil
}

// theRunHoldsTheWholeLandingError reads the file beside the result, which is
// the one place the whole of git's stderr is kept.
func (c *nextContext) theRunHoldsTheWholeLandingError(id string) error {
	kept, err := os.ReadFile(filepath.Join(c.vault, vault.RunsDir, id, "landing-error.txt"))
	if err != nil {
		return fmt.Errorf("expected the run of %s to hold the landing error: %w", id, err)
	}
	for _, line := range c.refusal {
		if !strings.Contains(string(kept), line) {
			return fmt.Errorf("expected the landing error to hold %q, got:\n%s", line, kept)
		}
	}
	return nil
}

// theRunHoldsNoLandingError is what a landing that recovers on its own leaves
// behind: the whole-error file this factory keeps only for a failed landing is
// never written for one that eventually succeeded.
func (c *nextContext) theRunHoldsNoLandingError(id string) error {
	path := filepath.Join(c.vault, vault.RunsDir, id, "landing-error.txt")
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("expected no landing error to be kept for %s, but %s exists", id, path)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("checking for a landing error of %s: %w", id, err)
	}
	return nil
}

// theLandingErrorSaysHowManyTriesWereMade checks the whole-error file names
// the number of times the push was tried before mw next gave up on it.
func (c *nextContext) theLandingErrorSaysHowManyTriesWereMade(id string, tries int) error {
	kept, err := os.ReadFile(filepath.Join(c.vault, vault.RunsDir, id, "landing-error.txt"))
	if err != nil {
		return fmt.Errorf("expected the run of %s to hold the landing error: %w", id, err)
	}
	want := fmt.Sprintf("%d time(s) running", tries)
	if !strings.Contains(string(kept), want) {
		return fmt.Errorf("expected the landing error of %s to say %q, got:\n%s", id, want, kept)
	}
	return nil
}

func (c *nextContext) theCommentQuotesTheWholeRefusal(id string) error {
	comments := strings.Join(c.tracker.Comments(id), "\n")
	for _, line := range c.refusal {
		if !strings.Contains(comments, line) {
			return fmt.Errorf("expected a comment on %s quoting %q, got:\n%s", id, line, comments)
		}
	}
	return nil
}

// theMergeSlotIsFree says the slot can be taken, which is the only honest way
// to ask: an advisory lock is held by the kernel, not by what the file says.
func (c *nextContext) theMergeSlotIsFree() error {
	held, err := rig.NewSlots(rig.WithSlotWait(time.Second), rig.WithSlotCap(time.Second), rig.WithSlotPoll(20*time.Millisecond)).
		Take(context.Background(), c.rig, "the scenario")
	if err != nil {
		return fmt.Errorf("expected the merge slot of the rig to be free: %w", err)
	}
	return held.Release(context.Background())
}

// linesFor are the ledger lines that name the story, in the order they were written.
func (c *nextContext) linesFor(id string) ([]string, error) {
	lines, err := c.ledgerLines()
	if err != nil {
		return nil, err
	}
	var named []string
	for _, line := range lines {
		if application.LedgerNamesStory(line, id) {
			named = append(named, line)
		}
	}
	return named, nil
}

func (c *nextContext) theLedgerHoldsLinesFor(count int, id string) error {
	named, err := c.linesFor(id)
	if err != nil {
		return err
	}
	if len(named) != count {
		return fmt.Errorf("expected %d ledger lines for %s, got %d in:\n%s", count, id, len(named), strings.Join(named, "\n"))
	}
	return nil
}

func (c *nextContext) theFirstLedgerLineForHolds(id string, table *godog.Table) error {
	named, err := c.linesFor(id)
	if err != nil {
		return err
	}
	if len(named) == 0 {
		return fmt.Errorf("the ledger holds no line for %s", id)
	}
	for _, row := range table.Rows {
		want := strings.TrimSpace(row.Cells[0].Value)
		if !strings.Contains(named[0], want) {
			return fmt.Errorf("expected the first ledger line for %s to hold %q, got:\n%s", id, want, named[0])
		}
	}
	return nil
}

// theReportSaysItStoppedFor is the reason code, the one fact of a refusal a
// person or the Mayor can tell it apart by: on the report the close-out returns,
// in the report a person reads, and — through the ledger steps — in the ledger.
func (c *nextContext) theReportSaysItStoppedFor(code string) error {
	if c.report.Reason != application.Reason(code) {
		return fmt.Errorf("expected the report to carry the reason code %q, got %q (%q)", code, c.report.Reason, c.report.Why)
	}
	if want := "STOPPED (" + code + ") "; !strings.Contains(c.printed.String(), want) {
		return fmt.Errorf("expected the printed report to say %q, got:\n%s", want, c.printed.String())
	}
	return nil
}

// theLastLedgerLineHoldsNoTokenFigure is what keeps a report that sums the
// ledger from adding a session's fuel a second time: nothing in the line reads
// back as tokens.
func (c *nextContext) theLastLedgerLineHoldsNoTokenFigure() error {
	lines, err := c.ledgerLines()
	if err != nil {
		return err
	}
	if len(lines) == 0 {
		return fmt.Errorf("the ledger is empty")
	}
	last := lines[len(lines)-1]
	if row, ok := application.ParseLedgerRow(last); ok {
		return fmt.Errorf("expected no token figure on the last ledger line, but it reads back as %d tokens:\n%s", row.Tokens, last)
	}
	if strings.Contains(last, "tokens") {
		return fmt.Errorf("expected no token figure on the last ledger line, got:\n%s", last)
	}
	return nil
}

func (c *nextContext) theLedgerIsUnchangedSinceTheFirstCloseOut() error {
	lines, err := c.ledgerLines()
	if err != nil {
		return err
	}
	if len(lines) < len(c.afterFirst) {
		return fmt.Errorf("the ledger lost lines: it held %d after the first close-out and holds %d now", len(c.afterFirst), len(lines))
	}
	for i, was := range c.afterFirst {
		if lines[i] != was {
			return fmt.Errorf("line %d of the ledger was rewritten:\nwas: %s\nnow: %s", i+1, was, lines[i])
		}
	}
	return nil
}

// mwStatusCountsTodaysFuelAs runs mw status against the vault the scenario has
// been closing stories out in, on the day the close-outs were dated.
func (c *nextContext) mwStatusCountsTodaysFuelAs(want string) error {
	report, err := application.Status{
		Tracker: c.tracker,
		Vault:   vault.New(c.vault),
		Host:    nextHost,
		Seat:    nextSeat,
		Now:     func() time.Time { return time.Date(2026, 9, 18, 18, 0, 0, 0, time.UTC) },
	}.Run(context.Background())
	if err != nil {
		return fmt.Errorf("reading status: %w", err)
	}
	if got := fmt.Sprintf("%s tokens", application.Thousands(report.FuelToday)); got != want {
		return fmt.Errorf("expected mw status to count today's fuel as %q, got %q", want, got)
	}
	return nil
}

// theStoryIsOpenUnclaimedAndCarriesNoRunState is a story a close-out gave back
// whole: open, no claim on it, and no run:* label for the refused-open alarm to
// name it by (mw-gq6.1409).
func (c *nextContext) theStoryIsOpenUnclaimedAndCarriesNoRunState(id string) error {
	detail, err := c.tracker.ShowStory(context.Background(), id)
	if err != nil {
		return err
	}
	if detail.Status != apptest.StatusOpen {
		return fmt.Errorf("expected %s to be open (%s), got %q (the close-out said: %v)", id, apptest.StatusOpen, detail.Status, c.err)
	}
	if detail.Assignee != "" {
		return fmt.Errorf("expected the claim on %s to be given back, got %q", id, detail.Assignee)
	}
	for _, label := range detail.Labels {
		if strings.HasPrefix(label, application.RunState+":") {
			return fmt.Errorf("expected %s to carry no %s: label, got %v", id, application.RunState, detail.Labels)
		}
	}
	if got := c.tracker.State(id, application.RunState); got != "" {
		return fmt.Errorf("expected %s to have no run state, got %q", id, got)
	}
	return nil
}
