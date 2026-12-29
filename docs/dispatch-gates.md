# Dispatch gates

Every reason `mw dispatch` leaves a ready story unclaimed, in the order a story
meets them. A story passed over stays open and unclaimed (`mw dispatch --dry-run`
prints the reason beside it); none of these spends one of its attempts. The list
is `application.DispatchGates`; each gate is marked `// gate: <name>` in
`Dispatch.run`, and a test holds the three together. A new gate is added to all
three.

| Gate | Holds the story when |
|-|-|
| `paused` | the host is paused by a pause-host event: nothing at all is done |
| `hitl` | the story is labelled hitl, or demo with no files key (his own demo): the Governor must be present, the Mayor works it |
| `parent` | the bead has child beads that are not closed: a parent is never a session's to take, its children are the work (mw-gq6.1086) |
| `held-for` | the story carries a `held-for-<event>` label (say `held-for-jonah`): it is parked behind an event and is not claimed, however open or ready its status, until the label is removed (mw-gq6.753) |
| `no-path` | the story's path cannot be read |
| `no-host` | the path names no host |
| `other-host` | the path names another host |
| `harness-hold` | the harness stopped a session here (usage limit, rate limit, overloaded or failing API) and the time it named has not come, or the cloud is drained and this box held (below) |
| `no-room` | the host has no room: load, memory, a disk under its floor, or a grist tutor in use |
| `calm-wait` | a close-out on this host of P1 or higher (`application.CalmWaitHoldsAt`) is waiting for the host to calm (its close-out mark says so, as `mw status`'s "waiting for calm") and the story is of lower priority: it is passed over with "a P1 close-out waits for calm: <id>", so new sessions do not keep the host loaded while the close-out waits; a story of the close-out's own priority or higher is started as before (mw-gq6.1939) |
| `closing-out` | a close-out (`mw next`, run by hand with `--no-dispatch` or by `contrib/mw-closeout`) is running on it, on any host: its `closing_out` mark in the tracker (host, since, until; renewed every 2 minutes, lapsing in 5) has not lapsed, so no attempt is spent while it waits for the gate lock (mw-gq6.1498) |
| `queued` | its work is done and it is labelled `run:queued` for its rig's batch, yet it is open (a hold and un-hold, or an open-steps give-back, left it so): `mw land` takes it, a new attempt would redo done work (mw-bo813m2) |
| `landed` | its last run landed it and only the close was lost |
| `blocked` | it waits on a story that is not closed |
| `rig-not-checked-out` | the rig is not under `[rigs]` in the config file |
| `skip-rigs` | the host declines the rig (`skip_rigs` in the config file's `[dispatch]` table) and the story is pathed `auto`: it is left to the other hosts, so this host's gate and merge slot stay free for another rig's, until this host has passed it for the way-out wait (`skip_rigs_wait_min`, default 20 minutes) with no other host taking it; a story pathed to this host by name is taken at once (below) |
| `smoke-hold` | the rig's last grist smoke failed and the story does not name a failing example in its smoke_examples, title or description |
| `metered-network` | the rig installs dependencies and the network is metered |
| `no-grist-key` | the story's acceptance or description runs `mw grist eval` or `mw grist smoke`, or its acceptance asks for grist evals in other words (`eval` or `evals` within a sentence of `grist` or `grind`, either way round, as "the grist evals pass live"), or its acceptance, not its description, names a path under `grinds/` (as `grinds/examples/word-list`), or its path carries `smoke_examples`, or its files key names a path or glob under `grinds/`, and the host has no readable grist test key (`grist_test_key_file`); it waits for a host that has one (mw-gq6.741, mw-gq6.779, mw-gq6.1658, mw-gq6.1913) |
| `data-host` | the rig's file names `data_hosts` and `data_files` (globs, as `["docs/lxx-report.md", "docs/lxx-align/**"]`) and the story's files key covers one of the files while this host is not in `data_hosts`: it waits, open and unclaimed, for a host that is, and `mw status` and `mw stuck --dampers` say "needs a data host: laptop, desktop" (mw-gq6.1834) |
| `formula-not-installed` | the path's formula is not installed in the vault |
| `no-sweep` | a bug filed after the sweep rule has no line beginning `Sweep:` in its acceptance (below) |
| `tester-no-landed-story` | a Tester story's description has no `Landed story: <id>` line: its session could not file a finding (mw-gq6.594) |
| `attempts-exhausted` | it was started `max_attempts` times already |
| `handed-back` | its Builder handed it back (a comment opening `HANDED BACK`) and no later comment opening `RE-PATHED:` says what changed (below) |
| `needs-files-key` | it names no files key and its rig's file says `files_expected = true`: `mw path set <id> files=<csv>` ends it, and it holds no other story back (mw-gq6.599); the first pass to meet it comments on the story and mails the Mayor that command, once, and `mw status` DAMPERS names it from the moment it is open (mw-gq6.795, application/pathnotice.go) |
| `shared-files` | it names a file a running story of the rig names or has changed; since when is kept in the note `host.<host>.files_held`. A files key naming a directory or a glob over more than 20 files is refused by `mw path set` and `mw file` (globs are counted too, mw-gq6.633), so none is held behind a crowd |
| `testers-per-rig` | it is a Tester story and its rig runs `testers_per_rig` (the `[dampers]` key, default 1) Tester stories already, on any host |
| `drained` | the host's cap is 0, a host drained for a restart: the pass still syncs and closes out, logs `ok: capped at 0`, and starts nothing; every ready story it would take is passed over under this gate, not `cap` (mw-gq6.1044) |
| `cap` | the host runs as many sessions as it may |

A refused story's kept claim (`run=blocked`) holds its files at `shared-files` until a retry or a hold, so a ready story that names one waits for as long as the refusal does, and a refused story whose `cause_fix` is that story waits on it in a cycle. `mw status` says so (READY, OTHER HOSTS, and a DAMPERS line for a cycle or a wait over an hour, mw-gq6.941); the cure is `mw retry <id> --hold`, run on the host that holds the claim.

<!-- toc -->

- [The sweep gate](#the-sweep-gate)
- [The bug recheck](#the-bug-recheck)
- [The handed-back gate](#the-handed-back-gate)
- [The held-for gate](#the-held-for-gate)
- [The skip-rigs gate](#the-skip-rigs-gate)
- [The harness-hold gate](#the-harness-hold-gate)
- [The smoke-hold gate, and the gates that cannot hold their own fix](#the-smoke-hold-gate-and-the-gates-that-cannot-hold-their-own-fix)
- [The starved-rig alarm](#the-starved-rig-alarm)
- [Who runs the rig's tests, and under which lock](#who-runs-the-rigs-tests-and-under-which-lock)
- [A close-out tries the merge before the gate](#a-close-out-tries-the-merge-before-the-gate)
- [The stop floor, before any gate](#the-stop-floor-before-any-gate)

<!-- /toc -->

## The sweep gate

When a bug is seen, the story looks for the whole class, not only the case seen.
A story of type bug, titled `[bug]` or labelled `bug`, filed on or after
2026-10-15 (`domain.SweepRuleFrom`) on any rig is not dispatched unless a line of
its acceptance criteria begins `Sweep:` (any case, after an optional number or
bullet) and says what is checked over the whole class. The escape for a true
one-off is `Sweep: none, because <reason>`; `Sweep: none` with no reason does not
pass. Older bugs are not asked.

The first time a dispatch passes a bug over for it, it comments on the bead and
mails the Mayor, once per bead. `mw status` lists such bugs under
BUGS WITHOUT A SWEEP, and nothing when there are none. `mw file` refuses a plan
with such a bug in it, and `mw tester file` such a bug finding, with the same
words, before anything is filed (mw-gq6.447).

## The bug recheck

Before a bug is claimed, a dispatch with a free slot re-runs the check the bug
names (a suite spec, a `Check:` line, a `mw grist eval ... --example` line, a spec
in the title) on its rig's main, and closes the bug with no session when it
passes. It does not recheck a bug about a flake: one whose title or description
says flake, flakes, flaked, flaking or flaky, whose title or description or
acceptance asks `N of M` or `in a row`, or a flaky file's bug (` is flaky on
main`). One pass proves nothing about those, and a session takes them instead
(mw-gq6.784).

## The handed-back gate

A story the Builder handed back (its newest hand-back comment opens
`HANDED BACK`) is not dispatched, and `mw retry` refuses it, until a comment
opening `RE-PATHED:` follows: the same Builder given the same story hands it back
the same way. `mw retry <id> --repathed "<what changed>"` writes that comment and
retries. `mw status` lists such stories under HANDED BACK with the date of the
hand-back. When the story's acceptance no longer reads as its claim recorded it,
the change is the word the gate waits for (a Builder edits no acceptance): the
dispatch tick writes the `RE-PATHED:` comment itself, quoting the lines added or
changed, and takes the story in the same tick (mw-gq6.1166). A dry run says it
would.

When a batch lands and sets a story aside for a conflict, `mw land` tries that story's branch on the main the batch landed, and a story that conflicts with it too is handed back to a Builder in that landing, not queued for a second set-aside that is sure to come (mw-gq6.1833).

## The held-for gate

A story labelled `held-for-<event>` (`held-for-jonah`, or the id of the epic or demo
whose close ends the event) is parked: it is not dispatched however its status reads.
The label is the hold, not the status, because a turn-cap hand-back reopens a story
at once and the next tick, a dozen seconds later, would take it again before the
Mayor had parked it (mw-gq6.753). Whoever ends the event removes the label. The gate
stops a new claim only: a session already running when the label is put on runs on.
The starved-rig alarm does not count these stories.

## The skip-rigs gate

`[dispatch] skip_rigs = ["millwright"]` in the config file makes a host decline
those rigs: a ready story of one, pathed `auto`, is passed over there under
`skip-rigs` (`mw dispatch --dry-run` prints the name beside it), so the host's
gate lock and merge slot stay free for a rig only it can work. A story pathed to
the host by name (`host=laptop`) is still taken. The way out keeps a story from
starving when no other host is up: the first tick that meets the story notes the
time in the host's own note (`host.<host>.passed`, as the other host's own
reasons are), and once the host has passed it for `skip_rigs_wait_min` minutes
(default 20) the gate lets it through; it keeps that time while the story stays
ready and unstarted, so a later pass over it by no room or the cap does not make
it wait again. A host with no way to note the time declines nothing. The rig
must still be under `[rigs]`: declining is a choice about auto stories, not a
checkout (`rig-not-checked-out`).

## The harness-hold gate

A session the harness stopped for something that is not the work's is held by
its close-out under its own reason (`usage-limit`, `rate-limit`, `overloaded`,
`server-error`, `api-unreachable`, `api-blocked`, `login-expired`), the claim kept. Until the time the stop names (the reset a usage
limit names, or a quarter hour after the session ended for the rest) the host
claims nothing new; once it has come, a dispatch gives the stopped story back
itself, its stopped attempt not counted, and it is started again. `mw retry` of
such a story does not count the attempt either, and keeps the hold. The hold is
kept in the host's note `host.<host>.harness_hold`.

A cloud box a drain holds (`mw cloud drain`, mw-gq6.1296) is passed over under the same gate, from
its own note `host.<box>.drained`, with its own reason word `drained`: it says `<box> claims
nothing new: the cloud is drained by the Governor`, lasts until `mw cloud undrain`, and is a wait,
not a harness stop.

An expired Claude login (`Failed to authenticate: OAuth session expired and could
not be refreshed`) holds the host for `LoginExpiredWait` (12 hours): the close-out
writes the hold note itself and mails the Mayor once per host while that note
stands, not per story, and `mw status` names the host as held for the login with
the one command that clears it (`bd kv set host.<host>.harness_hold ""`) once the
Governor has logged in again. A dispatch that finds the note cleared gives the
stopped story back at once, its attempt not counted (mw-gq6.781).

A usage limit can stop the harness before it writes its JSON: the close-out
then reads the limit from what the harness printed in its place, or from the
session's pane, and keeps the stop it read in the run (`harness-stop.txt`,
numbered by attempt as the result is) for dispatch, `mw retry` and `mw status`.
All of them read the limit's notice with the one reader, `HarnessStopOf` and
`HarnessStopOfWords` (mw-gq6.471).

## The smoke-hold gate, and the gates that cannot hold their own fix

A failed grist smoke holds the open stories of its rig, except the fix: a story
whose `smoke_examples` metadata, title or description names a failing example (as
`<app>/<kind>/<example>`, `<kind>/<example>` or the bare example name standing on its own;
`application.NamesSmokeExample`, the same reading the smoke's "already named" match uses,
mw-gq6.773) runs over the hold, and `mw dispatch` says so (`runs over
the grist smoke hold of <rig>: ...`). `mw grist smoke <app> --filed <bead>` with
no example names the examples the last smoke failed on, and `mw status` names the
beads that run over a hold (mw-gq6.579). Closing the bead ends it.

The other gates cannot hold a fix behind the very failure it is to mend, each
for its own reason: `shared-files` and `testers-per-rig` wait only for stories
already running, which are past every gate and end on their own; `harness-hold`,
`no-room` and `paused` wait for the host, not for a story; `no-sweep`,
`tester-no-landed-story`, `handed-back` and `attempts-exhausted` read the story's own bead; `blocked` waits
on a dependency a person filed. The false-hold guard is `mw release`'s, not
dispatch's, and no smoke touches it.

## The starved-rig alarm

When a pass leaves a rig with ready stories passed over (the Governor's own and
the `held-for` stories excepted) and none running or started, the host's dispatch notes it in
`host.<host>.starved`: the rig, when it was first so held, the hold and why. A
rig held that way for over an hour (`application.StarvedAfter`) with a story
ready and none running is an alarm: `mw doctor` (check `starved-rig`) mails the
Mayor once per episode, and `mw status` prints the same line first under DAMPERS.
A rig that only waits for a host's room (no room, a close-out waiting for calm,
or a full cap) is no fault and is mailed only once it has been held that way for
6 hours (`application.StarvedWaitMailAfter`, mw-gq6.2298); `mw status` shows it
from the first hour all the same.
It clears when a story of the rig starts. The hold is named from the gate that
passed most of the rig's stories over, by `application.StarvedHolds`; a new gate
is mapped there too, and a test says so.

The same check also mails the Mayor, in the same mail (subject `Starved:`), of
each story a run state keeps from dispatch for over 30 minutes
(`application.OpenRefusedAge`): an open story with `run:blocked`, `run:stopped`,
`run:stuck` or `run:landed`, or a claim a refused close-out kept (in progress,
`run:blocked`). Each story is named once, with its age and the one command that
moves it on (`mw retry <id>`, or `mw next <id>` for a landed one); a story that
moves on and is refused again is named again. `mw status` prints the same lines
under DAMPERS. These never make the check faulty (mw-gq6.1166).

| Gate | Hold name |
|-|-|
| `hitl` | Governor's own story |
| `parent` | parent with open children (not counted in the alarm, as `hitl` and `held-for` are not) |
| `held-for` | held for an event |
| `no-path` | unreadable path |
| `no-host` | no host |
| `other-host` | another host (asleep?) |
| `harness-hold` | harness stop |
| `no-room` | no room |
| `calm-wait` | a close-out waits for calm |
| `closing-out` | being landed by the Mayor |
| `queued` | waits for its batch |
| `landed` | lost close |
| `blocked` | blocked |
| `rig-not-checked-out` | rig not checked out |
| `skip-rigs` | host declines the rig |
| `smoke-hold` | smoke hold |
| `metered-network` | metered network |
| `no-grist-key` | no grist key |
| `data-host` | needs a data host |
| `formula-not-installed` | formula not installed |
| `no-sweep` | no sweep |
| `tester-no-landed-story` | tester names no landed story |
| `attempts-exhausted` | attempts exhausted |
| `handed-back` | handed back |
| `needs-files-key` | needs files key |
| `shared-files` | files overlap |
| `testers-per-rig` | damper |
| `drained` | the host's cap is 0, a host drained for a restart: the pass still syncs and closes out, logs `ok: capped at 0`, and starts nothing; every ready story it would take is passed over under this gate, not `cap` (mw-gq6.1044) |
| `cap` | cap |
| `pour-refused` | pour refused |
| `claim-lost` | claim lost |

## Who runs the rig's tests, and under which lock

One gate-weight run goes at a time on a host, whoever asked for it: the host's gate
lock (`application.GateLock`, `hostlock.Gate`, mw-gq6.388). A Builder's whole
`mw check` takes it too (`Check.GateLock`, mw-gq6.906).

The numbers that decided it, from the vault's bench lines (`runs/*/result.json`,
`gate_seconds`, `running_count`) and the Builders' check logs (`runs/*/check-N.log`)
of the 7 days to 2026-11-03, desktop, 43 gates: the 38 gates no Builder's check
finished inside took 419 s on average (median 223 s); the 5 gates a Builder's check
finished inside took 1,472 s (median 1,140 s). A check that finished inside a gate
is a floor of the checks that overlapped one, since a check's log is written when it
ends. By stories running when the gate began, the 3 and 4 running gates average
744 s and 750 s against 203 s for 1 running (mw-gq6.903); the two with a check
inside average 1,746 to 1,890 s. The sample is small; the direction is the same in
every row.

A whole check takes, in this order, the rig's merge slot (shared with the other
checks, alone for a landing) and then the gate lock, for the rig's tests and again
for the changed specs, and gives both back when they end. The order is the
close-out's: `mw next` holds the slot alone while it waits for the lock, so a check
that held the lock and waited for the slot would wait for a close-out that waits for
it. Every wait of a whole check is one deadline, counted from the start of the check:
the slot, the lock and a calm host before the tests, and after them the slot and lock
the changed specs take again and the second wait for a calm host (the run again of
tests that failed while the host was busy). Each gets what the earlier ones left
(mw-gq6.915, mw-gq6.918); a deadline the tests have spent leaves a wait of nothing,
which is one try, not a wait. The tests themselves take as long as they take, and are
not under it.

Two waits of a check are shorter than its deadline, the waits for a test-runner slot
(`builder_test_runs`) outside its gate: before the rig's `changelog_check`
(`application/changelogcheck.go`) and before it lists the tests of the acceptance's
`go test ... -run` criteria (`no-tests-to-run`, `application/closeoutnotests.go`).
`mw check` waits at most 1 minute in all for those slots, for the changelog check and all
the criteria together (`application.ListingSlotWait`), and less when less than a minute is
left of the Builder's call; a free slot is taken at once. When the wait ends with none,
the check goes on and is not refused for it: a note names the changelog command that was
not run, or each criterion whose tests were not listed, because the host's test-runner
slots were taken, and the close-out runs or lists them. `mw next`'s close-out waits as
long as it takes, and refuses a changelog check that fails and a criterion that picks no
test (mw-gq6.2245, mw-gq6.2270: a check whose gate result was already kept waited over
9 minutes for a slot, and the call was killed).

The gate of a whole check that runs in the call takes its test-runner slot inside the one
deadline above (`runSlotChecks`, mw-gq6.2305). A wait that ends with no slot gives the
merge slot and the gate lock back, runs and counts nothing, and ends in one line naming who
holds the slots and the command to run again; a slot that comes too late for the gate to
end inside the call does the same. The wait is no part of the time kept for the gate. A
check started with `--background` or `--wait`, and the check's own worker process, wait for
the slot as long as it takes.

**Which slot a step takes.** A story whose branch is an epic branch, `epic/<epic id>`
(`docs/epic-branch.md`), takes a merge slot of that branch's own, never the rig's
(mw-svhwiaj.9): on this host the file `<rig>.merge-slot.epic-<epic id>` beside the
rig's `<rig>.merge-slot`, and across hosts the key `merge-slot.<rig>.epic-<epic id>`
(its turn under `merge-turn.`, the same). `mw next` and `mw check`, parts and changed
specs included, take it where this page says "the rig's merge slot". So two steps of
one epic branch take turns, and a step and a story of main, or a batch of main, never
wait for each other on a slot. The gate lock stays one for the host: a step's tests
still wait while another gate runs, and two gates never run at once on one host.

How long the deadline is depends on whether the call can outlast a Builder's tool
call, which is cut off at 600 seconds with no words (mw-gq6.939); that is the harness's default cap, which
`BASH_MAX_TIMEOUT_MS` raises (see *A rig's longer call* below):

- **Foreground, no `--wait`** (what the formulas tell a Builder to run): the deadline is
  `CheckPartSlotWait`, 9 minutes. A wait that runs out keeps the check's place in the
  queue for `CheckKeepPlace`, 10 minutes, and ends the check in one line with exit 0
  and nothing run: what is still held, by whom and since when, *your place N of M in
  the queue is kept for 10 minutes: run the same command again to go on waiting*
  (`Check.KeepPlace`, `CheckReport.Waiting`). A busy host has no queue, so its line
  says no place is kept. The Builder runs the same command again in a fresh Bash call,
  as many times as the session's time allows, and hands back (a comment naming the
  holder) only when the session's turn cap nears. The gate itself is not under the
  deadline, so a check that won the gate lock after a long wait could start a gate
  the call cannot finish: it is then cut off at 600 seconds with the lock held
  (mw-gq6.940). So when the lock is won and the rig's usual gate on this host (the
  median of the last gates in the vault's bench lines, `GateExpectedFor`) with a quarter
  more for a slow run (mw-gq6.2134: a gate of 8m17s started with 8m37s left was cut off)
  is more than what is left of `CheckCallBudget`, 540 seconds from the check's start, the check
  gives the lock back, keeps its place and ends in one line, exit 0: *the gate needs
  about G and only R is left in this call; your place N of M in the queue is kept for
  10 minutes: run the same command again to start it; if it keeps saying so, run `mw check <story> --background` instead, which is not kept to a call* (`Check.CallBudget`,
  `QueuePlace.Late`; a gate whose usual time is just over what a call has left may never fit one, mw-gq6.1197); run at once it takes the place up and starts the gate, saying
  *gate expected about G, R left in this call*. A gate that with its quarter more does not
  fit a whole call (a usual 7m12s or longer of 540 seconds) is never late, since no call
  would fit it: it, and a rig with no figure, is run as a process of its own that outlives
  the call (mw-gq6.1273, mw-gq6.1290); a check that cannot start one refuses the first in
  one line and starts the second saying it may be cut off. The same test is made again once the
  wait for a calm host that follows the lock is over (mw-gq6.945), with the time left
  then, since a calm wait of several minutes can eat the fit the lock's win had: a
  gate that no longer fits is not started, the lock is given back, the place is put
  back in the queue (`PlaceKeeper`, `Next.AfterCalm`) and the same line is said. The
  changed specs' run after the gate and the rerun after a failure on a far-over host
  are not under this test: neither has a figure of its own to compare.
  The 9 minutes and the 540 seconds both start with the call, not with the check's
  first wait: `mw check` reads the clock when the command starts (`Check.CallBegan`),
  before the configuration, the story and the vault, so a host at load 43, where every
  tracker call waits for the host to be quiet, spends that slow start out of the
  deadline instead of ahead of it (mw-gq6.1251; before it a start of two minutes made
  the check end two minutes after the tool's 600 seconds, in its silence). The check's
  log, runs/<story>/check-<attempt>.log, is written as the check prints, from the
  moment the story's attempt is known, so a check the tool kills still leaves what it
  said.
- **`--wait` or `--background`**: the deadline is `mw check --wait` (40 minutes by
  default; mw-gq6.938: nine minutes handed a Builder back three times in 45 minutes
  behind two long gates). A wait that outlasts it ends in one line saying the wait
  limit was reached, naming the holder, and that the Builder hands back at once and
  does not run it again (`Check.HandBackAtOnce`): no place is kept. `--background`
  detaches the check with `--wait` 40m (the log is the story's `check-N.log`). When
  the rig's tests pass, such a check begins its deadline afresh for what follows them,
  the changed specs' slot, gate lock and calm host above all: a wait of their own, as
  long as `--wait` again (mw-gq6.2382: a check that had waited most of its 40m for the
  gate lock refused the specs after under a second, its tests just passed).
  A wait for the merge slot that such a check can tell will reach its limit is not made
  (mw-gq6.2194, `Check.batchOutlasts`; the changed specs' own process is one such check):
  the slot is held alone by a batch landing (`SlotHolderReader.HeldAlone`) that is expected
  to be done the rig's usual gate time on this host after it took it, and that is later
  than the wait would last, or has already run past that time and a quarter more, so that
  when it ends is not known. The check ends at once in the same words to hand back and
  leaves the same limit record, and the close-out runs what it did not run. With no usual
  gate time, or a holder that is no batch, it waits as above.
- **`mw check --part N`** is run one call per part to fit the 600 seconds and keeps
  `CheckPartSlotWait` and the kept place whether or not `--wait` is given; its line is
  that part's name, *did not start*, and the same words. A part that passed keeps how
  long it took, by part number and host, in the story's run
  (`runs/<story>/check-<attempt>-part-<n>.took`, `application.PartTime`, read back from
  every story's run by `vault.PartTimes`). A part that needs the merge slot and wins it
  with less of `CheckCallBudget` left than its usual time on this host (the median of
  its last ten passing runs, `GatePartExpectedFor`, `Check.PartExpected`) is not
  started, as a whole check's gate is not: it gives the slot back (`QueuePlace.Late`,
  honoured by `rig.Slots` as by `hostlock.Gate`), keeps its place and ends in one line,
  *part N of M (name) did not start: the merge slot of <rig> is free, but the part needs
  about P and only R is left in this call; your place ... is kept for 10 minutes: run the
  same command again to start it* (an error, like the part's other did-not-start lines,
  with nothing run). A part that needs no merge slot (nothing to wait for, so the whole
  call is left) is run by a process of its own that outlives the call; so is a part that
  takes the slot and has no figure yet on this host (mw-gq6.1331) or whose usual time and
  quarter more do not fit a whole call (mw-gq6.1289, mw-gq6.2134): that process waits for the slot itself and holds
  it until the part is done. Only a check with no way to start such a process (no part
  starter or logs, as with `--log-is-stdout`) runs a no-figure part in the call, saying
  first that it may be cut off, and ends before a part known to outrun a call starts.

**A rig's longer call** (mw-t5shinh.14). The 600 seconds are the harness's default: Claude Code reads
`BASH_MAX_TIMEOUT_MS` as the cap on a foreground Bash call. A rig's file may say `builder_call = "55m"`
(10m to 55m, `domain.EpicRequirements.BuilderCall`); a story's session on that rig is started with the
variable set to it (`claude.WithBuilderCalls`; a seat's session is not given it). A foreground
`mw check` reads the variable from its own environment (`application.CheckCallLimitsFor`): when it
is above 600000 the call budget (`Check.CallBudget`) is the call less 50 seconds, and the waits
(`Check.PartSlotWait`: slot, gate lock, calm host, a part or the specs still running) may spend it;
unset, empty, not a number or no larger than 600000, every value is the one above (540 s, 9 minutes).
The kept place stays 10 minutes.

A place is kept by the queue itself (`infrastructure/ticketq`): the ticket of a waiter
that asked (`application.QueuePlace`, put on the wait's context) is not removed when
its wait ends at the deadline, but marked `keep <until>`. A ticket whose process is
gone is otherwise cleared by the next walk of the queue; a kept one counts as live
until its keep time passes, for the holder of the lock and for `mw next`'s own walk, so
it stands in front of the tickets taken after it and a close-out behind it waits for it,
for up to 10 minutes. The same story's next call (key `check <story>`) takes it up again:
the same ticket, so the same place, not the back of the queue. A place not taken up is
dropped when its keep time passes. The calm host is not queued for: the lock a check
won is given back while it waits for a calm host (mw-gq6.1420), and its ticket is put
back under its key, kept for what is left of that wait and two minutes more, so it
takes the lock again in the place it had, ahead of everyone who asked after it, not
behind them (mw-gq6.1534: mw-gq6.1521's check won the lock at load 53 of 20 and was
passed by the checks and close-outs that asked after it until its 40m wait ran out). A
close-out's gate, which waits under no key, still takes the lock again at the back.

While it waits it says every minute who holds the lock now and since when. It is a wait
inside one call, not a loop that spends the Builder's turns. The wait for a calm host
that follows the lock (mw-gq6.819) is taken only once the lock is held, so the load
waited on is not another gate's. `mw check --no-slot` takes neither the slot nor the
lock.

What the Builder does when a foreground check ends in that line is to run the same
command again; a check that reached its `--wait` limit is not run again. When a wait
ended a check by another route (an older mw, `KeepPlace` unset): run `mw check
<story>` again; if the same wait ends it again, comment on the story naming the
holder or the load and hand back. What the run again does with the tests depends on
where the hand-back came:

- the changed specs' slot or lock (after the tests passed at a clean tip): the pass is
  kept in `runs/<story>/check-N-tests.rec` with the commit and the command, so the
  next `mw check` at that commit does not run the tests again and takes neither slot,
  lock nor calm host for them; it goes to the specs, with a fresh deadline. A new
  commit, or uncommitted work, makes the tests run again;
- the second calm wait (tests failed while the host was far over its cores): nothing
  is kept, because the first failure is not counted, and the run again is what the
  next `mw check` makes first, after its own wait for a calm host.

`mw suite` and so the nightly suite (which starts it) takes the gate lock too, for each
command line it runs, and not before its wait for a calm host (`Suite.GateLock`,
mw-gq6.914 and mw-gq6.917). It takes no merge slot: it runs on a throwaway worktree and
touches no target branch. It never waits for a test-runner slot (`builder_test_runs`)
with the lock held: with none free it gives the lock back, waits without it, and gives way
again to what is queued before it tries for both (`Suite.runSlot`, mw-gq6.2138). Its order
is: the wait for a calm host (`--calm-bound`, up to
2 hours) without the lock; then the lock, held while the worktree is cut and the rig's
tests run, and given back; then the lock again for the changed specs, given back; then
the lock again for each re-run of a failing file. A close-out's gate or a Builder's check
that comes while the suite runs therefore waits behind the one command line in hand, not
behind the suite: the lock is first come first served, so when the line ends the gate
that waited has the lock and the suite's next line waits behind it. A suite waits for the
lock as long as the lock's own cap, `hostlock.GateCap` (3 hours), saying every minute
whom it waits for and since when, and if it cannot take it again it ends with nothing
kept, naming the command lines it had run and who holds the lock: it does not run beside
a gate. Before mw-gq6.914 the suite waited only for a calm host and ran anyway, and the
nightly Lampas suite was among the load sources of the Laptop at 40 to 80 of 20 cores
(handoff 726). The numbers above are its reason: a gate with another run beside it takes
three to four times as long.

A single story's close-out gate takes the lock by turns when its rig's gate is named as
parts on the host (`[test_parts.<rig>]`): it runs the parts one after another, as the
rig's one line runs its steps, gives the lock back after each and takes it again behind
whoever queued for it meanwhile (`application/gateturns.go`, mw-gq6.1275, mw-gq6.1301).
A close-out of a batch rig's story that has a pass of some parts at its queued tip runs only
the others: the turns are taken between the parts that run (`application/nextparts.go`,
mw-6ww.119.11.1.1, `docs/land-rush.md` "Where a story waits"). A batch's gate keeps the
lock across its parts (mw-gq6.1450): a batch takes precedence over single stories' checks and
close-outs in every queue it waits in on the host, the gate lock, the test-runner slots
(`builder_test_runs`) and its rig's merge slot, through a ticket that stands ahead of
every ordinary one (`application.WithQueuePrecedence`, `ticketq.Queue.JoinFirst`). Lampas
batch 555, of 12 stories, gave the lock back after each of its 11 parts and queued behind
single stories' close-outs, and its parts waited for test-runner slots that went from one
Builder's run to the next: it took hours. A batch still gives the lock back for a wait for
a calm host (mw-gq6.1420) and asks for it again at the head of the queue. A check that
finds the lock held says so in one line: who holds it (a batch named with its rig, that it
goes ahead of single stories, and, when it runs its rig's parts, that it keeps the lock
across them), since when, and that the check waits for its turn up to what its deadline
has left.

A batch's gate of a rig that names a `[related_tests]` line runs that line, on the files
its stories changed, and not the rig's parts (mw-svhwiaj.2). From 2026-11-14 to 2026-12-23
a batch ran the parts in the line's place, so that other gates could go between them
(mw-gq6.1275); since mw-gq6.1450 nobody goes between, and the whole suite was only cost.
A batch of a rig with parts and no line runs the parts, and so does one that only deleted
files, which leaves nothing to give the line. A single story's close-out runs the parts,
whatever line the rig names. The run after a batch's fixer is the line again. `gate.log`'s
first line names the command that ran, and the batch's line in `metrics/factory.jsonl`
has `gate_kind` beside `gate_minutes`: `related`, or `whole` when any of its runs was the
rig's whole tests. The way back is to delete the rig's `[related_tests]` line, on each host: a
Boost copies the line (docs/boost-bootstrap.md), and deleting it on the home does not delete it
there. Delete it on the home, run `mw config export-boost`, then delete it on each Boost (in the
other order `mw sync` appends it again).

The first of those short landings are each checked by the whole suite, on the same commit
(`application/shadowsuite.go`, mw-svhwiaj.5). `[shadow_suite] <rig> = 10` in the home's
config.toml says how many. A landed batch's line in `metrics/factory.jsonl` names its
`commit`; the home's follower (the job `shadow@<host>`) finds the oldest such line with
`gate_kind` `related` and no record yet, whichever host landed it, and runs `mw suite <rig>
--shadow <batch>` in a process of its own, one at a time, on another host with room while
the home is busy. No landing knows of it, so none waits for it: the batch is over before
the run starts. The shadow run lets every gate in the queue go first, as the suite does,
and a gate that comes while it runs ends its command line, takes the lock, and the line is
run again after it. A line ended 3 times (`application.ShadowYields`) is not ended again: its
next run goes to its end while the gate waits, once, for as long as that one line takes
(about 2 minutes for a part of a split run), and the gate takes the lock before the next line
begins (mw-svhwiaj.38). Each line, the run of a failing file alone too, counts its own 3.
That is the only time a gate waits for a shadow run. The run's output says which line was let
finish. It runs the whole `[tests]` line, or every part
of `[test_parts.<rig>]` even after one that failed, and no changed specs, which the landing
ran; then each failing file once more alone, after a wait for a calm host. A line that only
installs (`npm ci ...`, a part of its own) takes no gate lock in a shadow run (mw-svhwiaj.34):
no gate waits for it and none ends it. It still takes a test-runner slot, as every line does.
The suite that is no shadow run installs under the lock.

An ended line loses everything it had run, so a shadow run whose parts are longer than the
gaps between close-outs never ends. A rig may split its shadow run finer than its gate with a
`[shadow_parts.<rig>]` table (mw-svhwiaj.26), written as `[test_parts.<rig>]` is: each key a
part's name, each value its command line, in order. The shadow run runs those parts in place
of the gate's, all of them, so the table names every step the run needs (the install too); without the table it splits as the gate does, and `mw check`, the gate and the
nightly suite never read it. A part that ended with its result is not run again. The table is
read on the host that makes the run: another host gets the home's table as it gets its
`[test_parts.<rig>]` one (`mw config export-boost`, then `mw sync` or a Boost's bootstrap
appends it where the host has none; `docs/boost-bootstrap.md`).

What it found is one line of `metrics/factory.jsonl`, `kind` `shadow`: `batch`, `commit`,
`short_minutes` (one run of the short gate), `whole_minutes`, and the failing files under
`misses` (failed again alone: a real miss), `false_alarms` (passed alone), `known` (failed
again, on an open bug older than the batch or filed for a batch checked before it, so one
fault left on main counts once) and `not_told` (its run alone said nothing). Each file under
`misses` gets a held `[bug]` under the rig's `suite_epic` naming the file and the batch, and
the Mayor one mail with the files for the rig's smoke list. The second real miss, counted
by test file, puts the rig back on its whole gate on every host whose vault holds the
lines: `mw next` and `mw land` then read no `[related_tests]` line for it, the Mayor is
mailed, `mw status` says `SHORT GATE OFF` with the command, and no more shadow runs start.
`mw suite <rig> --shadow-clear` ends that, and the rig's next short landings are its first
again. After the last of the ten one mail has the table, from the records alone. A run that
fails is tried again each hour, and a batch landed over 3 days before is then recorded as
`not_run`. The way back is to delete the key: no more runs start and no more mails are
sent. A rig already on its whole gate stays there until it is cleared.

Who starts a suite run (`application.Suite`), and whether it can run beside a gate:

| Caller | What runs | Beside a gate? |
|-|-|-|
| `mw suite <rig>` by hand (cmd/mw/suite.go) | the tests, changed specs, failing files alone | No: the gate lock, one command line at a time |
| the nightly suite, here or on another host (cmd/mw/suitenightly.go, cmd/mw/nightlyroom.go): `mw suite <rig> --file` | the same, and `Suite.Alone` before a new bug | No: the gate lock, for `Suite.Alone` too |
| the shadow run (cmd/mw/shadowsuite.go): `mw suite <rig> --shadow <batch>` | the whole tests, failing files alone | No: the lock, and a gate that comes ends its line, but not one already ended 3 times: the gate waits for that run; a part that only installs takes no lock |
| the nightly timing run (application/timingnightly.go) | the rig's timing tests only; of `Suite` just its worktree and its calm wait | No: the gate lock, as `timing <rig>` |
| `mw dispatch`, a suite bug's recheck (`Suite.Recheck`, `Suite.RecheckBetween`) | one spec | No: the caller holds the lock (`rerunUnderGate`) |
| `mw next`, a handed-back bug's check (application/nexthandback.go) | one spec | No: `rerunUnderGate` |
| `mw next`, `mw land`, `mw tester`: a finding's command (`Suite.RecheckFinding`, `Suite.RecheckFindingAt`) | one command | No for its command: `rerunUnderGate` |

A story that changes only a rig's data files is gated by the data's own check, in place of
the rig's parts (`application/datascope.go`, mw-gq6.1589). A host names, in the home's
config.toml (hosts/boost-config.toml for the boxes), a table `[data_parts.<rig>]` beside
`[test_parts.<rig>]`: `paths`, globs of the rig's data files (a file, a directory or a
glob, `**` for any number of directories), and `command`, the data's own checks. When every
file the story's branch changes against its base is inside `paths`, `mw check <story>` (the
whole check, and each `--part`) has one part, "data scope", that runs `command`; the check
says so in its first lines ("data scope  N changed file(s), every one inside the
[data_parts.<rig>] paths"), the log keeps the line, and the last call reads the one part's
record at the tip and says "the gate ran in its data scope". One changed file outside `paths`,
a branch that changes no file, or a rig with no table: the rig's whole gate and its parts,
as before. `mw next` trusts a pass of the data scope at the tip as it trusts the parts, on a
rig that lands in batches (the queue) and on one that lands each (the close-out's gate in
the worktree is not run again, and a merge that is not a fast-forward is still tested whole);
the ledger line says "tested by mw check, data scope at <commit>: pass (N changed file(s))".
Whichever pass it is, `mw next` tells a data-scope pass from a whole one: a whole check's log
that says data scope is not trusted once the story has a file outside `paths`, and a part's
record of the rig's own parts is never read as the data part's. A part of the rig's gate that
a Builder ran before a later commit added a data-only change is not the data part's pass:
the record is per commit. mw keeps no time for the data part, and the time of the rig's own
part 1 is not its: in a foreground call the data part's length is not known, so one that takes
the merge slot is run by a process of its own that takes the slot itself, as any part with no
figure is, and the call ends "still running" inside its 540 seconds; the line names no usual
time, and the part's silence is judged by the fixed ceiling, not by ten times the rig's part
(mw-2k3zxmt: before it such a part was run in the call, which the tool cut off at ten minutes
with nothing said). What still runs everything: the batch gate (`mw land`), which tests
the merged result whole, and the nightly suite (`mw suite`); neither reads the key, and the
paths are the files whose own tests are the data's, so a data story's failure that only the
whole gate would find is found at the batch. The way back is to delete the table: the next
check and close-out gate the story whole. A Boost copies the table, so it is deleted on each
host: on the home, then `mw config export-boost`, then on each Boost.

A Builder's own check can be gated by the tests its change reaches, in place of the rig's
parts (`application/reachedgate.go`, mw-svhwiaj.3). Over the 145 Lampas stories queued since
batch 1000 the median session was 163 minutes, 3.9 of them the model's, and nearly all the rest
`mw check` and its parts. `[builder_gate] <rig> = "related"` in the config.toml of a host makes
`mw check <story>` there run the rig's `[related_tests]` line, with the files the branch added,
copied, modified or renamed since its merge-base with its target and the rig's `[always_run]`
tests, as the one part of the story's gate, "reached". It works as the data scope does, which
goes first where both would apply: the first lines say so ("reached  N changed file(s)"),
`--part 1` runs it, by a process of its own that outlives the call, and the last call reads its
record at the tip. The merge slot is judged by the line and not by the file names put in it, and
`npm run test:reached` is known to keep to the worktree, so lampas's line takes no slot.
`--part 2` is refused in one line. `mw next` trusts the pass at the tip, on a rig that lands in
batches and on one that lands each, and its ledger line says "tested by mw check, reached at
<commit>: pass (N changed file(s))"; a pass of an earlier commit is not trusted, nor is one kept
while the key was set once it is gone.

`mw check <story> --whole` puts the one part aside, the reached one or the data scope, and runs
every part of the rig's gate, as without the key; on a rig that lands in batches `mw next`
trusts its last call and its parts, and one that lands each trusts its last call alone, where the
target has moved (below). Both gates have a part 1 in the same run directory, so the
first line of a part's record says which it is of: `tip <commit> reached`, `tip <commit> whole`,
or no word for the rig's parts and the data scope when nothing was put aside. A record of one is
never read as the other's, and an mw from before the word reads neither, and runs the gate.
A branch that leaves no file for the line (it only deleted some), a rig with no
`[related_tests]` line, and one whose shadow runs put it back on its whole gate, are gated
whole, and the check's first lines say why. The batch gate and the nightly suite do not read
the key. The way back is to delete it.

On a rig that lands each story, `mw next` tests a story `mw check` has passed once more, not
twice (`trustOnAMovedTarget`, `application/nextqueue.go`, mw-svhwiaj.53). Of millwright's 260
landings of 13 to 27 December, the 174 that met a moved main took a median of 18.6 minutes of
tests, for a run in the worktree and one on the merged result; the 86 that met none took 8.0.

| The last `mw check` of the attempt | The target at origin | What `mw next` runs |
|-|-|-|
| whole, passed at the branch's tip | has commits the branch lacks | the merged result alone, whole, with its changed specs; red there is `merged-tests-fail` and nothing is pushed |
| whole, passed at the branch's tip | has not moved | the worktree, since no other run follows |
| not passed whole, but the rig's tests are kept as passed at the tip by the command `mw next` would run | has commits the branch lacks | the merged result alone, whole, with its changed specs (they did not pass in the check) |
| passed at an earlier commit, failed, or none, with no such kept pass | either | the worktree, then the merged result if there is one |
| the data scope or the reached part alone | either | as above: its record at the tip is trusted for the worktree, and a merged result is tested whole |

The ledger line of the first says "tested by mw check at <commit>: pass; the merged result was
tested by mw next". The kept pass is `runs/<story>/check-N-tests.rec`, which a whole check
writes when its tests passed and it was then handed back on the changed specs, or ran them in a
process of its own (mw-svhwiaj.61). Its line says "the rig's tests passed in mw check at
<commit>; its changed specs did not finish there and ran on the merged result". It is not trusted
for another commit or command, a rig whose gate is named as parts, a story gated by one part of
its own, or where the last check was of that one part. A step of an epic branch reads it the same way, where its
epic branch has moved. A rig that lands in batches does not read it: its worktree run stands.
Parts of the rig's gate that passed with no last `mw check` after them are not
trusted there. The way back is to revert the commit: no key turns it off.

A step of an epic branch needs no key (mw-svhwiaj.10, docs/epic-branch.md). A story whose branch is
`epic/<epic id>`, of a rig that names a `[related_tests]` line in force, is checked as above: the line
runs on the files changed since the epic branch, which is the story's target, and the first lines say
"a step of epic/<epic id>" where they would name the key. Its landing on main is preceded by a whole run,
so a step need not wait for the week of batches the key waits for. `mw next` trusts its pass at the tip
and runs no test again on a fast-forward; a branch that moved since is not trusted. The step's changed
specs run as before, and `--whole` runs every part. A rig with no line, or a step that leaves no file for
it, is gated whole. `CheckedByReached` (`application/reachedgate.go`) is the one answer to which stories
are gated so: the gate and the boot both ask it. The way back is to delete the rig's `[related_tests]`
line, on each host as above.

The story that puts an epic branch on main is checked whole, whatever the host's keys say
(`application/epiclanding.go`, mw-svhwiaj.11). It is a story on main labelled `epic-landing`, whose
epic branch is `epic/<its epic's id>`. `mw check` of it runs every part of the gate and the changed
specs, and says why in its first lines: the `[builder_gate]` key and a data scope are put aside, as
`--whole` puts them. `mw next` trusts no shorter pass: with the reached or the data check alone passed
at the tip it refuses, naming `mw check <story>`; with no pass at all it runs the whole gate itself,
as for any story. No `[related_tests]` line runs for it in the gate of `mw next`, nor in the gate of a
batch that holds it, and its boot does not tell it that its check is one part. `mw check`, its `--part`
calls and `mw next` refuse it (`epic-landing`) while the epic branch at origin, as the rig last saw it,
has commits the story's branch lacks, naming how many and the merge to make, and when there is no such
branch. A check does not fetch, so it sees a step another host pushed only after a `git fetch`;
`mw next` fetches first. A batch asks the same again of each such story it takes, after its fetch and
of the story's branch at origin, since a step may be pushed after it was queued (mw-svhwiaj.30): one
that lacks a commit is set aside with those words, the rest of the batch goes on, no fixer is given it
to merge, and like any story set aside twice it is handed back to a Builder. A step may also be pushed
while a gate or a fixer runs, so each push of such a story fetches and asks once more
(`application/batchepicgained.go`, mw-svhwiaj.35). A batch that would push one lacking a step pushes
nothing: the story is set aside and the rest stay queued. When the story is one its fixer merged after
the first push, only the second push is left out. `mw next` refuses its own push the same way. From
there it is a story like any other: queued, one version, one What's new line, one deploy. The way back
is to take the label off.

The numbers behind the order and the rule, from the vault's `runs/suite/lampas` of the 21
nights 2026-10-13 to 2026-11-02: the whole suite ran 16 to 131 minutes (median 36), from
08:00 to 09:44 UTC. Taking the lock before the calm wait made a close-out wait for that and
for the wait too (up to 2 hours more); 7 of the Laptop's 111 gates of the 7 days to
2026-11-03 fell in 08:00 to 12:00 UTC, and stories are worked there then, so the nightly
suite has the Laptop's gates and Builders to share it with. The wait for a calm host is made without
the lock, which means the load it sees may be a gate's; that is the lesser cost, for a
gate runs 3 to 25 minutes, the suite takes the lock only after it, and the lock is not
the suite's before that gate has ended. The rig's runner takes one shell line, so the
suite cannot yield inside a line: the longest a close-out waits behind a suite is the
longest single line, the rig's tests (its vitest run alone was 9 to 45 minutes in the 10
nights 10/20 to 11/02, inside a line that also installs, type-checks, lints and builds) or
its changed specs (Playwright's own count 9 to 33 minutes), and not the 36 minute median
or 131 minute longest of the whole suite. A Builder's whole `mw check` hands back after
9 minutes with one line naming the holder (`suite lampas`), since when, and the command to
run again; the second hand-back in an attempt says the same and to comment on the story
and hand back if the lock is held a third time. So a line of up to 27 minutes is waited
out within one check's three calls, and a longer one ends with the Builder's comment, not
with turns spent. The result file's `gate_waited_seconds` is the part of `duration_seconds`
the suite spent waiting to take the lock again, and its `lines` are the command lines run, in
order (the tests, each re-run alone, the changed specs, each re-run alone), each with its `command` and
`seconds` run, not counting the wait for the lock: the longest of them is what a close-out
can wait behind, and the figures above that rest on vitest's and Playwright's own counts can
be checked against it from the nights kept after 2026-11-04 (a result kept before has no
`lines`, and is read as one with none). The nightly `mw timing` waits for a calm
host first and then takes the lock in the same way (the suite's lock is given back between
its lines, so timing can run between them), and runs only after the suite's result of the
day is kept when the rig asks for both; on a night when main is still at the newest result's
sha the home makes no suite, so timing waits for none (mw-svhwiaj.50). `Suite.Recheck` (the bug recheck) takes no lock
itself: its callers hold it (`rerunUnderGate`).

What a re-run alone runs (mw-gq6.924): for a failing file of the `[tests]` line, the one step
of that line that runs unit tests (`npm test`, `pnpm test`, `yarn test`, `vitest`, `jest`,
with any `VAR=value` before it) with the file given to it (`TZ=UTC npm test -- <file>`), in
the tree the whole run installed in, and none of the line's other steps. Before it, the file
was added to the end of the whole line, so it landed on the last step (`npm run build <file>`)
and `npm test` ran every file again: Lampas's suite of 2026-11-03 ran its 828 files four
times, 3.9 of 5.5 hours, and its 'failed alone' was another whole run under load. A rig
whose `[tests]` line has no such step (a make target, a wrapper script) has its failing
file marked `recheck void`, with the reason, run again by nothing and filed as nothing; a
re-run whose output says it ran more than one test file (vitest's `Test Files ... (N)`,
jest's `Test Suites: ... N total`) is `recheck void` too, so that `alone` is said only of a
run that was alone. A failing spec of `[changed_specs]` is run with that command and just
the spec, as before.

`mw check --part N` does not follow the rule. Its parts are named by a host for a rig
whose whole gate outruns a foreground call, each sized to fit one; a part that only
runs tools in the worktree takes no merge slot at all (`PartNeedsSlot`, mw-gq6.814),
so that a landing does not hold it back; a `$( )` that only lists files, one `grep` or one
`git ls-files` with nothing in it that expands, redirects, chains or escapes, is taken out
before that is judged (mw-gq6.2002), so the data scope's part, which lists the tests that
read the data, is slot-free when the rest of its command is. A part that does take the slot
says why (`PartSlotReason`, mw-gq6.2003): before any wait it prints "note    <part> takes the
merge slot of <rig>: <reason>; a landing holds that slot alone through its tests", and the
lines a wait for the slot ends with (handed back, place kept, the one a repeat gets, and the
too-late and cannot-detach lines) end with "the part takes the slot because <reason>", the
reason naming the first forbidden character, the `$( )` left whole, or the first step that is
none of `slotFreeRunners`. The data scope's "data scope" line is not changed: mw next reads
it. Putting a part behind a gate
that holds the lock for 9 to 25 minutes would reverse that with no measurement of parts to say it
should: the bench above is of the whole check of an unsplit rig, and the parts' records
keep no times. Measuring parts is reported to the Mayor to file as a follow-up.

A part run by a process of its own (`PartStarter`, mw-gq6.1029) that writes nothing
past its ceiling is hung, not running (mw-82lb97i.12): the call that waits for it kills
the process and everything it started (`PartStarter.Kill` takes the whole process
group: the worker is sent SIGTERM so that it stops its command, whose group is its
own, and the group is then killed), keeps the part's record as `hung`, and ends in one
line, "part N of M (name) hung on <host>: no output for <time>", naming `mw check
<story> --part N`, which starts the part again. "Writes" is the part's out file
(`CheckPartOutFileName`) or `check-<attempt>-part-<n>.prog`, the file a part worker
copies what its command prints to as it prints it (`WithRunProgress`, `rig.runLine`),
growing; a slow part that prints is never killed. The ceiling (`PartHungCeilingFor`) is
ten times the part's usual run on this host (`Check.PartExpected`, the median of its
last passing runs) when mw has one, else the fixed `CheckPartHungCeiling` of 20
minutes (`Check.PartHungAfter` in a test). Not under the ceiling: a part run in the
call itself (a part that takes the merge slot, which the tool call's own limit ends),
the changed specs' process (`SpecsStarter`), the whole check's process (`GateStarter`) and a `--background` check, which queue
for the slot and gate lock for up to 40 minutes and write nothing while they wait, so
silence is not a hang there.

Under all of those, the adapter itself bounds every command line a rig's tests are run by
(`rig.Checks`: the gate, a batch's gate, the changed specs, the related and named lines, the
changelog check, mw-gq6.2329): one that writes nothing for `rig.SilenceCeiling` (30 minutes;
silence, never total time) has its process group ended, its output ends with an `mw:` line
naming the command, the silence, the ceiling and the last it printed, and the run is a red
run like any other, never the host's fault, as an endless loop in the story's code looks the
same. What the host gave way is no part of the silence (`rig.WithGaveWay`, the host's
give-way record read once the ceiling has passed by the clock, mw-gq6.2338): a give-way
stops the command, which can write nothing then, and the line says the silence without the
span. The same is taken off the run of an `npm ci` or `npm install` in such a line
(`rig.InstallBound`) and off the hung ceiling of a detached part (`Check.GaveWay`). With no
record, or one that cannot be read, every span counts. A landing's generator is bounded by
`rig.RegenerateLimit` (10 minutes) in all.

A foreground whole check of an unsplit rig whose gate usually takes at least the whole
call on this host (`Check.GateExpected` at or past `CheckCallBudget`) is not started in
the call, which the tool would cut off at 600 seconds with nothing said and the gate
lock held (mw-gq6.1273, cloud8's 12m47s gate). The whole check is run by a process of
its own (`GateStarter`, `mw check <story> --gate-worker --wait 40m`), which takes the
merge slot and gate lock itself under the story's key, and keeps its verdict in
`check-<attempt>-gate.result` and what it printed in `check-<attempt>-gate.out`. The call
waits for it for what is left of the call and ends in one line naming both files;
`mw check <story>`, run again, waits for the same process, and once it has ended reads
that the tests passed at the tip (as a pass an earlier call kept) or else its verdict.

A part does wait for a calm host, as a whole check does (`Check.calmForPart`,
mw-gq6.987): before it starts, and before its slot, up to the same nine minutes (what
the wait leaves is what the slot is waited for in), saying every minute that it is
waiting. A host still busy at the end of it hands the part back in one line naming the
load and `mw check <story> --part N`, counted once for the attempt when repeated
(`check-<attempt>-part-<n>-calm.slot`); a part that then no longer fits what is left of
its call is not started either. Before this a part started at any load, and on the
desktop's three or four suites at once (load 25 to 30 of 16 cores) outran the call.

Every wait for a calm host (a close-out's gate, a batch's, `mw suite`, a whole check, a
part) takes the factory's own part workers off the load it tests (`LoadReading.Busy`,
mw-gq6.1422): the `mw check <story> --part N --part-worker --no-slot` processes running
their part's command, counted from `/proc` by `hostload.Proc`, at `PartWorkerLoad` (4.0,
measured on the Laptop at `builder_jobs` 4) each. They run outside the gate lock and the
merge slot by design and keep coming, so on the Laptop two of them held the load at 18 to
26 of 20 and every wait ran to its bound. The wait's line says the share taken off ("load
26.0 of 20 cores, 8.0 of it its 2 running part workers' (4.0 each) and taken off, so
18.0"). A host at twice its cores or more on the load as read, part workers counted
(`FarOver`), is still waited on and refused, and whether a failed run is run again is
still judged on the load as read (`LoadReading.OverCores`).

A part that fails while the host is at twice its cores or more (read before it began or
after it ended, `GateFarOver`) is run once more after the same wait for a calm host, as a
whole check's tests are (`Check.runPartAgain`, mw-gq6.1060, after mw-gq6.228): only the
second run counts and is the part's record, and the output says the part ran twice. A
wait that ends with the host still busy, or with too little of the call left, hands the
part back (first failure not counted, nothing kept) with the command to run it again. A
part run by its own process (`PartWorker`) judges by the load after it only.

A failure read between the cores and twice them, or on a calm host, does not count at once
where its output names the failing tests (`Check.runPartAlone`, mw-gq6.2303): they are run
alone in the story's worktree, as the landing gates, a batch and `mw epic level` run theirs
(`Next.passesOnTheFailedTree`, through the rig's named-tests line, with a test-runner slot
of the part's own, after the same wait for room). Main is not asked. Where they pass there,
the part is run again whole, once, after the wait for a calm host, and that run is the
part's record; the output says what passed alone and at what loads. Where they fail there
too, the output names no test, or the run alone cannot be made, the failure stands and a
line says which. All of it ends inside the call: where the run alone or the run again no
longer fits what is left of it, and the run alone did not fail, the part is handed back, the
failure not counted. It is done once at most for a part in an attempt
(`check-<attempt>-part-<n>.alone` in the story's run): the next red of that part counts at
once.

A command line of `mw suite` that fails while the host is that busy is run once more the same
way (mw-gq6.1069). A `[tests]` line run as parts, a shadow run's too, runs again only the
parts that had not passed: the failed one, and in a suite, which stops at its first red part,
those after it. The output of the passed parts is carried over, and the run's note names the
parts run again (mw-svhwiaj.32).

The nightly `mw timing` run does the same (`NightlyTiming.runRig`, mw-gq6.1063): its tests,
failed with the host at twice its cores or more (read after the run), are run once more after
the wait for a calm host that a part makes (`Next.waitToRunAgain`, the one function both
call), and only the second run counts: a pass files nothing, a second failure files the
second run's failing files, and the result (`ran_twice`) and the output say it ran twice. The
first run's output is kept, and committed, in `runs/timing/<rig>/<date>.flaked-<time>.log`,
whose path ends the note of a run that then passed (mw-gq6.2373). A
host still far over its cores at the end of the wait skips the night with one line, files
nothing and keeps nothing, and the next night tries again. A failure read between the cores
and twice them is filed at once.

The run of the failing tests on main alone (`Next.mainAlone`, mw-gq6.1064) does the same:
a failure read with the host at twice its cores or more (before the run or after it) waits
for the host to calm (`Next.waitToRunAgain` again) and runs the named tests on main once
more, and the second run's result stands, with a note that it ran twice. A host still far
over its cores at the end of the wait does not call main red: the tests are labelled
"not run" with the load as the reason, and the branch's failure stands as if main were
unknown. A failure on a calm host, or a busy one under twice its cores, is main's at once.
A run on main alone that names no test keeps its output in `main-alone.log`; a later one of the
same close-out or batch is added to that file, under a line that says which gate it was for
(mw-gq6.2273). A run alone, on main or on the tree, that is made again on a calmed host has
both runs in that file, each under a line that says which it is; `mw check`, which writes no
such file, keeps the first as it keeps a gate's first run (mw-gq6.2373).

Changed specs run again keep the first run's output as a gate's is kept
(`check-<attempt>-gate.flaked.out`, `Next.keepFirstRun`, mw-gq6.2373), and the note of a second
run that passed ends with the file's path.

When main alone passes them and the failed run was a story's own gate or a batch's, the same
tests are run by name once on the tree that failed too (`Next.passesOnTheFailedTree`, mw-gq6.2209,
mw-gq6.2231, mw-gq6.2232), in the same gate turn, under the same bound and after the same wait
for room. Failing there too,
the failure is the story's: the label is "branch only". Passing there, it is no verdict on the
story: the gate that failed is run once more whole, after the wait for a calm host, however far
under twice its cores the first failure was read, and only that run counts. It passes: the
close-out goes on, with a note of the tests, both loads and both times. It fails: today's stop
stands and says the tests passed alone on that tree. A run that cannot be made (no room, cut at
its bound, the tests skipped themselves) leaves today's words and says why in a note.

A failing test the branch added, which main does not have, is not asked of main and is run alone
on the tree that failed all the same (mw-gq6.2233). What counts as new is told by the runner
(`namesOnTarget`, mw-gq6.2255), looking at a worktree of the target:

| The runner | The test is named by | It is new when | Still asked of main |
|-|-|-|-|
| Playwright | its file, line and title | the target's spec file holds no test of that title | a test that only moved, at main's line |
| vitest (and jest) | its file | the target has no file at that path, at its root or below a directory | a new title in a file the target has: the name holds no title to look for |
| go test | its name, and the `FAIL<tab><package>` line after it | no `_test.go` file of that package on the target declares `func <name>`; a package the target does not have is such a package | a new subtest of a test the target has; a test new in only one of the packages it failed in |

Where it cannot be told (the worktree cannot be read, the output names no package, no `go.mod`
of the target holds the package) the test is not new and main is asked. The wait for a calm host
before the run on main is made only when main has something to run (mw-gq6.2257): when every
failing test is new the only wait is the one before the run on the tree. To know that, the target
is looked at before the wait where a test may be new, and on a host with no room the worktree is
taken away for the wait and opened again after it.

| The failing tests | Run on main | Run alone on the tree | Passing there |
|-|-|-|-|
| every one new | none | all of them | no verdict, and the gate is run again whole; each is labelled "not on main: the branch added it, passes alone on ...", and nothing says main passed it |
| main passes the rest, some new | the rest | all of them | as above; a note says which main passes and which the branch added |
| main fails some | the ones main has | the ones main does not fail, new or not | they are labelled "passes alone on ...", not "branch only", no second gate is run, and the story is held on main's red for the ones main fails (below) |

Failing there too, or not run there, each keeps its label ("not on main: the branch added it" or
"branch only") and today's words.

A story whose failures are partly main's and partly not shown to be its own, main failing some and
every other one passing alone on the tree, is held on main's red (mw-gq6.2256), as when main fails
them all: it is not refused or sent back and no attempt is counted, and its close-out runs again,
alone, once the bead that carries main's red is closed. That run judges the others afresh. The bead
names only the tests main fails, by main's own names; on a host that is not the home, the home is
asked for those alone before it is called main's red rather than the host's gap. A batch is held on
main's red the same way, its stories queued and none left out for the others. Where the story cannot
be held (no carrier found or filed, or the wait not written), the close-out goes on as before but
the send-back is kept, and the reason names main's tests and those that passed alone. One failing
alone on the tree too, or not run there, leaves the story refused or sent back as before. Where main
fails none of the story's failing tests (it fails others), nothing is held and no bead is filed;
if they all pass alone on the tree, the story is refused but the send-back is kept, and the reason
says they passed there (mw-gq6.2295).

| The gate that failed | The tree the tests are run alone on | A second failure |
|-|-|-|
| in the story's worktree (`Next.rigsGate`, the gate before the landing) | the worktree | refused `tests-fail` |
| with the target merged in (a batch rig, or `mw check` on a moved target: `batchRunOnTheMerge`) | the target merged into the branch again, in a throwaway landing worktree; the gate is run again there too | refused `tests-fail` |
| on the merged result of the landing (`Next.landJudged`) | the branch merged into the same target commit again, in a throwaway landing worktree | stops without sending the story back; this run takes the merge slot again, as any landing does |
| a batch's (`mw land`, `BatchLand.judgedGateOnTheBatch`) | the landing worktree that gate ran in, still there | today's road, from the second run's failing tests (below) |

The order for the worktree's gate is therefore: the gate, then (where the target has moved and the
rig lands each story) the merged result instead, or (a batch rig, a check) the target merged in,
then main alone, then that tree alone, then the gate again. `mw check` makes the same runs and
says the same words, and writes nothing to the bead.

A story's changed specs are judged on the tree alone too (`Next.specsRunAgainIfAlonePasses`,
mw-gq6.2244), in the worktree's run and on a merged result's. A run of them that fails with the
host not far over its cores has the failing specs run by name once on the tree that failed (the
worktree, or the landing worktree of the merged result), in a turn of the gate lock, after the same
wait for room and under the same bound. Main is not asked first: a spec the story changed may not
be on main as it is here.

| The failing specs alone | What follows |
|-|-|
| fail there too | refused as before, same words (main is then asked for the labels, in the worktree) |
| pass there | no verdict: the changed specs are run again whole, once, after the wait for a calm host. They pass: the close-out goes on, with a note of the specs and both loads. They fail: the stop stands and says they passed alone on that tree, and a merged result's keeps the send-back |
| cannot be run (no room, cut at its bound, no command to run by name) | the stop's words as before, and the reason in a note |

A run that failed with the host at twice its cores or more is run again once the host calms, as
before, and nothing more: the changed specs are never run whole more than twice. A run
again that fails and ends with the host at twice its cores or more is the host's, as the gate's
own second run is: the story is handed back `host-busy`, both runs' output kept, and no attempt
is counted (mw-gq6.2360). A second run that fails on a host not that far over is the story's, and
one that passes counts whatever the load. A host that does not calm before the run again is
tests-not-run. `mw check`'s process for the changed specs keeps with its result that it was the
run again, so a call that ended while it ran starts no third one; a run again that ended far over
it keeps as not run (`run_again`), and the call that reads it says the same `host-busy`. A
batch's changed specs are part of its gate, judged as the next paragraph says.

A batch's red gate is judged this way before a story is left out or a fixer is started, and
before the batch is held after its fixer (`BatchLand.judgedGateOnTheBatch`, mw-gq6.2232,
mw-gq6.2258). Main alone passes the failing tests and the batch alone passes them too: no story
is left out, no fixer is started, and the gate (the changed specs included) is run again whole,
once, after the wait for a calm host, and only that run counts. It passes: the batch goes on to
land, with a note of the tests, both loads and both times. It fails: today's road for that gate,
from the second run's failing tests, which are not run alone again, and `Held` says the first
run's passed alone on the batch. Failing alone on the batch too, failing on main alone, or not
run (no room, cut at its bound: a note says why), the batch is judged as that gate was before.

What passed alone on the tree that failed, and what main alone fails too, is named as failing by
no words of the red (mw-gq6.2324): a story's refusal, an epic level, and the story left out of a
batch name only the tests left to answer for, and tell the others on a line of their own (`passed
alone on <tree>: ...`, `fails on main alone too: ...`; a batch's in its notes, not in the story's
words). Where none is left the words say so. A gate run again whole that failed again keeps its
own words.

| The gate of the batch | The tree the tests are run alone on | Today's road, when the gate is red |
|-|-|-|
| the first, of the batch as merged | its landing worktree | the batch is held on main's red, or a story is left out, or the fixer is started |
| of the batch made again without a story (`leaveRedStoryOut`) | the worktree it was made again in | the fixer is started, or the batch held |
| after the batch's fixer (a batch every branch of which conflicted has this one first) | the landing worktree the fixer left | the batch is held |
| on what a fixer merged after the batch's push (`fixAfterPush`) | the landing worktree the fixer left | what landed stands, the stories stay set aside |

Each of these trees is run again once at most. Only the first gate of a batch no fixer has worked
on holds the batch on main's red; at the others main's red is a note. A run again that reaches
no verdict (the host still busy, given way, or far over its cores) holds the batch for that
reason, its records and mail kept, and that gate is not kept as red: the batch is red only if an
earlier gate of it was, so a first gate's unjudged run does not have the drain split the batch in
parts.

The gate on what a fixer merged after the batch's push (`application/batchfixafterpush.go`,
mw-gq6.2273) is judged the same way, its tree being the landing worktree the fixer left. Passing
when run again, the fixer's work is pushed. Red still, or no verdict, its work is not pushed, what
the batch landed stands and the stories stay set aside. The landed batch's line is never red for
this gate, nor is the batch ever held on main's red by it.

A level of an epic branch (`mw epic level`, `EpicLevel.runAgainIfAlonePasses`, mw-gq6.2274) is
judged on the merged tree alone as well, main not being asked: where the failing tests pass there,
the tests are run again whole, once for each level, after the wait for a calm host, and only that
run counts; a red that stands is mailed as before, saying how the tests did alone.

Every place mw runs the rig's tests, and what it takes (for a step of an epic branch, "Merge slot" is its branch's own):

| Where | Merge slot | Gate lock | Follows the rule |
|-|-|-|-|
| `mw next` close-out, gate in the worktree | no (taken after it) | yes | yes |
| `mw next` close-out, gate on the merged result | yes, alone | yes, kept to the end of the landing | yes |
| `mw land` batch gate (and its changed specs) | yes, alone, yielded while it waits for the lock or calm | yes | yes |
| `mw check`, whole, rig not split | yes, shared | yes (after the slot) | yes |
| `mw check`, changed specs | yes, shared | yes | yes |
| `mw check --part N` | only a part that is not slot-free, taken after the calm wait | no | yes, before the part and before its slot, within the same 9 minutes, ending in one line naming the load and `--part N` (mw-gq6.987); a part that failed far over its cores is run once more after the same wait (mw-gq6.1060); any other red part has the failing tests it names run alone in the story's worktree, and where they pass there it is run again whole, once, after the same wait, once at most for a part in an attempt (mw-gq6.2303) |
| `mw check --no-slot` | no | no | no, the escape hatch |
| `mw dispatch` bug recheck and `mw next` fixed-on-main recheck (`rerunUnderGate`) | no | yes, a short wait, else "not re-checked" | yes |
| nightly `mw timing` | no | yes | yes; tests that failed while the host was far over its cores are run once more after the same wait, and the second run counts (mw-gq6.1063) |
| the run of the failing tests on main alone (`mainAlone`) | no | yes, the close-out's own | yes; a failure read far over the cores is run once more after the same wait (mw-gq6.1064) |
| `mw suite` and the nightly suite it is started by | no (it runs on a throwaway worktree of the rig's origin) | yes, taken after the wait for a calm host, for one command line at a time (the tests, the changed specs, each re-run of a failing file) and given back between them; a lock it cannot take ends the suite with nothing kept (`Suite.GateLock`, mw-gq6.914, mw-gq6.917) | yes |
| `mw epic level` (application/epiclevel.go): the related-tests line, or the tests of a rig with none, on an epic branch with main merged in | its branch's, alone, for the push only, once the gate lock is given back | yes | yes |
| a landing's after-landing command (deploy, shots) | its own after-landing slot | no | no: it is not the rig's tests; the shots run after the landing's gate has ended |
| `mw grist eval` and `mw grist smoke` | no | no | not the rig's tests: they run the mill, under its own grind slots (`hostlock.GrindSlots`) |

## A close-out tries the merge before the gate

A close-out (`mw next`) goes in this order (`application/nexttrial.go`, mw-gq6.2249):

1. The cheap refusals: commits, signatures, lockfiles, formula steps, the closing comment and the rest.
2. The trial merge: the target is fetched and the story's branch merged into it in a throwaway landing worktree, by
   the rig's merge rules as the landing uses them (union, trim-safe, the generated files the rig lists), then the
   worktree is taken away. Nothing is committed to the branch or pushed. A branch that holds all of the target is not
   tried, nor is a rig that lands in batches (`mw land` has its own rule for a conflict, mw-gq6.1833).
3. The rig's gate, under the gate lock, then the landing, whose own merge still decides.

A branch that conflicts goes from step 2 straight to what a `merge-conflict` does: sent back to rebase, within the
send-back limits, or, on a host with no room or that gives way, handed back for its close-out alone. No gate runs, so a
story handed back for room costs one trial merge a tick. A trial that could not be made for another reason is a note,
and the close-out goes on to the gate. `mw check` makes no trial.

## The stop floor, before any gate

`no-room` only refuses stories that have not started, and the ones already running can fill a disk on their own: on
2026-11-18 the Builders running on the desktop filled the last of D: with four sessions stalled (mw-6ww.183). So a
tick that is about to dispatch asks the disk first (`application.DiskGuard`, `cmd/mw/diskguard.go`), before it
syncs, claims or starts anything, and before the `give-way` look below it reads the marker the guard leaves.

- **The floor.** `stop_free_gb` of the `[dispatch]` table, beside `min_root_free_gb`: 5 by default, `0` turns the
  guard off. It is read of the same two spaces the room reads: the root filesystem on every host, and on a WSL host
  the Windows drive of its vhdx. Either one under it is under the floor. A space the reading cannot learn is held to
  nothing. A `--dry-run` runs no guard.
- **Under it.** The host freezes every Builder process where it stands, through give way's own machinery
  (`GiveWayProcesses`, `GiveWayMarkers`; the heartbeats go on, so no lease lapses), then runs `mw host sweep`,
  `mw host tidy go-cache` and `mw host tidy tmp`, and the dispatch below finds the marker and starts nothing.
  Nothing is killed and nothing is lost. A tick still under the floor renews the marker and stops nothing twice; it
  runs the sweep and the tidy again after an hour, no sooner.
- **Back.** Once every space it reads is over `stop_free_gb` plus 5 GB, the guard lets the Builders go on, as
  `mw giveway off` does, and a session that died while frozen is retried. Between the floor and the floor plus 5 the
  host stays frozen.
- **One mail an episode.** The Mayor gets one mail, from the first tick that froze the host: the host, the free
  space and the floor, what the sweep and the tidy freed and, when they could not get it back over the line, that it
  stays frozen and the five largest directories under the home directory. A tick that lifts the freeze straight away
  says so in that mail and names no directories.
- **A person's give way is hers.** The guard's marker carries a `disk` mark. A marker without it is a person's
  (`mw giveway on`, the Windows tasks): the guard neither lifts it nor adds its own over it, and a person's `on` over
  the guard's takes the freeze from it, so the guard does not lift that. `mw giveway status` says `frozen for its disk
  since <time>` for the guard's marker and `gives way since <time>` for hers.
- **The home too.** Unlike `mw giveway on`, the guard also freezes the Builders of the home: a full disk there stops
  the whole factory. It lowers, and never stops, the factory's own entries (`mw dispatch`, the Millhand's tick), as
  give way always does.
- **Not renewed.** The guard renews the marker on every tick it is under the line; a marker nobody renews for
  `giveway_stale` is lifted by the next tick, as give way's is, so a host whose dispatch stops being run does not stay
  frozen for good.
