# A part check behind a batch gate: the cause, the numbers, the fix

Design for mw-gq6.1978 (story mw-gq6.1995, 2026-12-13). A Builder's `mw check <story> --part 1` on lampas
waited 9 minutes for the rig's merge slot, was told a batch landing held it, ran again, and after seven calls
over an hour and a half handed back with the part never run (mw-u2w5klk.165, 2026-12-09, behind batch 940).

The short of it: the part that waited was not one of the lampas gate's 11 parts. Those have taken no merge slot
since mw-gq6.814 and run beside a batch gate today. It was the one part of a **data-scope** story, and it took
the slot only because its command line holds a `$(grep ...)`, which `PartNeedsSlot` refuses on sight. The fix
recommended here is option (d), which the Mayor's three did not name: teach that rule the one shape, so the
data part takes no slot. Options (a), (b) and (c) are weighed below and set aside, each with its numbers.

<!-- toc -->

- [The cause](#the-cause)
- [The measured gate](#the-measured-gate)
- [The options](#the-options)
  - [(a) Run the batch gate's shards side by side](#a-run-the-batch-gates-shards-side-by-side)
  - [(b) Let checks that take the slot run beside the batch's tests, under a load cap](#b-let-checks-that-take-the-slot-run-beside-the-batchs-tests-under-a-load-cap)
  - [(c) The part's wait queues, with a place in line and a hard cap](#c-the-parts-wait-queues-with-a-place-in-line-and-a-hard-cap)
  - [(d) The data part takes no slot: teach `PartNeedsSlot` the read-only listing](#d-the-data-part-takes-no-slot-teach-partneedsslot-the-read-only-listing)
- [The choice](#the-choice)
- [Build stories](#build-stories)
  - [Story 1: a part whose command lists its tests with `$(grep ...)` takes no merge slot](#story-1-a-part-whose-command-lists-its-tests-with-grep--takes-no-merge-slot)
  - [Story 2: a part that takes the merge slot says why](#story-2-a-part-that-takes-the-merge-slot-says-why)
- [What was read, and what was not](#what-was-read-and-what-was-not)

<!-- /toc -->

## The cause

Three things meet.

**1. A batch landing holds the rig's merge slot alone through its tests.** `mw land` takes the slot at
`application/batchland.go:459` (`n.Slot.Take`, an exclusive hold). It gives the hold up to shared only for
waits of its own, the fixer, the gate lock, a calm host (`application/batchslot.go:8-21`,
`application/landing.go:586-599`), and holds it alone while it merges, tests and pushes. That is mw-4hqh0en,
whose acceptance criterion 3 reads "a batch running its tests still keeps one out". So a check that asks for
the slot while the batch's tests run waits until the batch has pushed.

**2. The part asked for the slot, though it only reads its own worktree.** A part takes the slot only when
`PartNeedsSlot` says so (`application/checkparts.go:296-297` in the call, `:373` in a part's own process,
`application/checkpartdetached.go:216` when the process is started). `PartNeedsSlot` knows a short list of
tools that touch the story's worktree alone (`slotFreeRunners`, `checkparts.go:157-160`) and refuses any
command holding one of ``;|<>`$(){}`` or a newline before it looks further (`checkparts.go:172`). mw-u2w5klk.165
changed one file, `data/lxx/choices/1ch-06.tsv`, so its gate was the data scope's one part
(`application/datascope.go:49-51`), and the command the Mayor 998 placed in the Laptop's
`[data_parts.lampas]` on 2026-11-21 (his comment on mw-gq6.1589) is:

```
npm ci --no-audit --no-fund && npm run typecheck && TZ=UTC npx vitest run $(grep -rlE "lxx|msb-david|audio-timings" tests/unit)
```

Its three steps are all on the list. The `$(grep ...)`, which only lists the unit tests that read the data,
is what makes the whole command "not known to leave the merge target alone". Run for this design, with a
throwaway test that was not committed: `PartNeedsSlot` is **true** for the command above, **false** for the
same line with `tests/unit/lxx-*.test.ts` in place of the substitution, and false for a lampas shard
(`TZ=UTC npx vitest run --shard 1/6`). I could not read the Laptop's config from cloud1; the command is as the
Mayor's comment gives it, and the Builder's own report ("my place 2 of 2 in the queue" for the merge slot)
is only reached by a part that `PartNeedsSlot` sent to the slot.

**3. The wait is nine minutes a call, and the gate is an hour.** `CheckPartSlotWait` is 9 minutes
(`application/checkparts.go:24`), chosen to end inside one 600-second foreground call. The formula step that
runs the part is tdd-feature's "Run the full build, tests and vet" (`formulas/tdd-feature.formula.json:61`;
chore's Verify step at `formulas/chore.formula.json:27` has the same words). It tells the Builder to run the
same command again while the last line says its place is kept for 10 minutes (`CheckKeepPlace`,
`checkparts.go:31`; the line is written at `application/checkgatelock.go:432-446`), "as many times as the
session's time allows". The Builder of mw-u2w5klk.165 did so about seven times by its own count, wrote its
comment at 23:24Z and stopped, 24 minutes before batch 940's tests ended (23:48Z; the Mayor's reading has the
slot held to about 23:57Z).

What this is not: the lampas gate's own parts being held. The gate's 11 parts (`[test_parts.lampas]`: install,
six vitest shards, typecheck, lint, build, vitest-build) are all slot-free by `PartNeedsSlot`; each runs as a
process of its own outside the merge slot and the gate lock (`application/hostload.go:52-55`,
`docs/dispatch-gates.md:480-486` and the table's row at `:573`). "Every Builder's part run on lampas fails
while a batch gates" was true of data-scope stories, which are most of what lampas lands: of the 223 stories
in batches 880 to 977, 189 are under the Septuagint epic mw-u2w5klk.

## The measured gate

From the vault's `runs/batch/lampas/<n>/gate.log`, batches 880 to 977 (2026-12-05 to 2026-12-13): 96 batches
have a log, 85 landed, 11 were held. Times are vitest's own `Start at` and `Duration` lines; the log carries no
other clock. A "complete pass" is one run of the whole line, from shard 1's start to the end of vitest-build
(the `npm ci` before it is not counted: 27 s in batch 940). All 85 landed batches have one.

Wall minutes, over the 85 complete passes:

| | min | median | max |
|-|-|-|-|
| vitest shard 1/6 | 3.9 | 7.2 | 13.6 |
| vitest shard 2/6 | 3.9 | 8.5 | 15.8 |
| vitest shard 3/6 | 4.1 | 10.3 | 19.0 |
| vitest shard 4/6 | 3.3 | 11.6 | 19.3 |
| vitest shard 5/6 | 4.7 | 11.0 | 18.9 |
| vitest shard 6/6 | 4.0 | 7.8 | 13.3 |
| typecheck, lint and build together (the gap before vitest-build) | 1.7 | 3.3 | 5.8 |
| vitest-build | 0.5 | 0.7 | 1.5 |
| the six shards summed | 24.1 | 58.0 | 93.7 |
| a complete pass | 26.2 | 61.5 | 100.5 |

45 of the 85 passes ran over 60 minutes, 4 over 90 (p90 83.5).

A batch often runs more than one pass: 15 of the 85 ran a pass that failed, waited for a fixer, and ran a
complete one. Counting from the batch's first vitest start to its last vitest end (the fixer's wait inside,
when the slot is shared): median 65.6 minutes, p90 105.8, max 217.0 (batch 909); 15 batches over 90 minutes,
8 over 120. Of the 25 failing vitest runs, 13 were shard 1, 6 shard 2, 3 shard 3, 2 shard 5, 1 shard 6.

Batch 940, the one the Builder waited on: slot taken 21:52:49Z; shard 1 failed (started 22:01:21, 7.2 min);
the fixer ran; the complete pass ran 22:30:34 to 23:48:06, 77.5 minutes (shards 9.7, 12.3, 14.3, 15.1, 14.2,
8.4; vitest-build 0.7), with the slot held alone throughout.

**The same gate takes 32 minutes on a quiet host.** By the host that landed the batch:

| Host | complete passes | min | median | max | over 60 min |
|-|-|-|-|-|-|
| laptop (20 cores, 47 GB in WSL) | 59 | 29.8 | 72.0 | 100.5 | 42 |
| desktop | 20 | 26.2 | 45.0 | 84.6 | 3 |
| cloud1 (8 cores, 15 GB) | 4 | 32.0 | 32.2 | 32.8 | 0 |
| cloud2 | 2 | 30.2 | 33.2 | 36.2 | 0 |

On the laptop the shards' medians are 8.6, 10.4, 11.4, 13.4, 12.5 and 9.3 minutes, their minima 4.4, 4.6, 4.3,
3.3, 4.7 and 4.1. Each shard keeps 3.9 vitest workers busy whatever the host (median over all passes, min 3.4,
max 4.1: vitest's phase times over the shard's wall time; the note at `application/hostload.go:73-77` gives
`VITEST_MAX_WORKERS` 4 for the Laptop), yet the
worker-minutes the six shards cost go from 95.7 to 363.6 (median 224.3). The same tests cost 2.3 times the
processor time at the median: the gate is slow on the laptop because of what runs beside it, not because of
what it runs. What ran beside each batch was not measured here.

## The options

Each is weighed against the fault as it was: a data-scope part that needs about 9 to 13 minutes of its own
(the Builders' ledger gives 9 and 13 for the lxx unit tests) and cannot start.

### (a) Run the batch gate's shards side by side

*Wall time.* The floor is the quiet pass, 26.2 minutes: 24.1 of shards and about 2 of the rest. Two lanes of
three shards: about 12 + 3.3 + 0.7, so 16 to 17 minutes on a quiet host, and no better than 37 at the laptop's
median (66 minutes of shards halved, plus 4). Three lanes: 12 to 13 quiet, no better than 26 at the laptop's
median. These are floors: the table above says added load makes the same work cost more.
*Host load.* A shard is 4 workers. Two lanes hold 8 of the laptop's 20 cores for the pass, three hold 12, six
at once is 24 and over the cores alone. Memory was not measured; the one reading at hand, kept in
mw-u2w5klk.165's result when batch 942 landed it, is 37 GB free of 47 at load 7.
*What it breaks.* A pass now stops at the first failing shard, and 13 of 25 failures are shard 1, after 7 to 10
minutes at 4 workers; lanes throw the other lanes' work away or must kill it. The fixer reads one `gate.log`
in order; lanes interleave it. One gate would weigh as two or three in the host's one-gate-at-a-time rule
(`docs/dispatch-gates.md`, the gate lock). mw-4hqh0en stays whole.
*Files.* `application/batchland.go`, `application/gate.go`, `infrastructure/rig/checks.go`, a lanes key in
`infrastructure/config`, `features/batch_land.feature`, `docs/dispatch-gates.md`. Size L, after a measuring
story.
*Against the fault.* Even three lanes on a quiet host is 12 minutes, over the 9-minute wait. It turns seven
calls into two to four; it never lets the part start in the first.

### (b) Let checks that take the slot run beside the batch's tests, under a load cap

*Wall time.* No wait for the slot. *Host load.* One part's process is 4.0 (`PartWorkerLoad`,
`application/hostload.go:77`), and the cap would be the calm wait a part already makes (`calmForPart`,
`application/checkcalm.go:120`).
*What it breaks.* mw-4hqh0en acceptance criterion 3 and its scenario in `features/batch_land.feature` ("...and
not while it runs the tests"), and with them the ground the lock order stands on: `gateslotlock.go:9-27` and
four fixes (mw-gq6.1316, .1351, .1457, .1603) take "the batch is alone in the slot while it tests" as given.
The load cap would replace nothing that criterion gives, because the criterion is not about load: the checks
that still take the slot are the ones mw cannot say leave the merge target alone (postern's `npm run
gate:shots`, a whole check of a rig that is not split, the changed specs). Load beside a gate is already
bounded elsewhere, by the calm wait and by how many Builders dispatch starts.
*Files.* `application/batchland.go`, `application/batchslot.go`, `application/gateslotlock.go`,
`application/landing.go`, `infrastructure/rig/slot.go`, `features/batch_land.feature`. Size L.
*Against the fault.* It would cure it, by opening the slot to every check to let in one that should never have
asked.

### (c) The part's wait queues, with a place in line and a hard cap

*This is mostly built.* Since mw-gq6.939 a wait that runs out keeps the Builder's place for 10 minutes and says
"your place 2 of 2 in the queue is kept"; the formula says to run the command again. What is missing is only a
cap for a part (a whole check has one, mw-gq6.1506).
*Wall time.* The wait is whatever is left of the gate: on the laptop a 72-minute pass at the median, 100 at the
worst, more with a fixer. *Host load.* None from the wait; the session stays open through it. mw-u2w5klk.165
ran 91 minutes and 49 turns for 30 minutes of work.
*What it breaks.* Nothing. *Files.* `application/checkparts.go`, `application/checkgatelock.go`,
`formulas/*.formula.json`. Size M.
*Against the fault.* It makes an hour's wait orderly. A cap long enough to outlast a laptop gate is over two
hours, four times the story's work.

### (d) The data part takes no slot: teach `PartNeedsSlot` the read-only listing

`PartNeedsSlot` learns one more shape it can vouch for: a `$( ... )` whose whole content is one `grep` or one
`git ls-files`, with no substitution, backtick, redirect, `;`, `&`, backslash or parenthesis inside it, and no
`|` outside its quotes. Such a substitution only reads the worktree and prints file names. With it taken out,
the rest of the command is judged as it is today. Everything else that holds a `$(` keeps the slot, `$(ls)`
included, as `TestPartNeedsSlotListsTheLampasGateAsNeedingItForNoPartButTheShots` asserts today.

*Wall time.* No wait for the slot. The data part becomes what the gate's 11 parts already are: started as a
process of its own (`detachesPart`, `application/checkpartdetached.go:115-120`) after the wait for a calm host.
*Host load.* One more part process, 4.0 of the laptop's 20 cores for 9 to 13 minutes, beside a gate that keeps
3.9 busy. A code story already runs its six shards there, one after another, each of that weight. The bound
is the one all parts
have: a part does not start while the load, less 4.0 for each running part process, has reached the cores
(`LoadReading.Busy`, `application/hostload.go:58-66`).
*What it breaks.* Nothing. mw-4hqh0en criterion 3 stands as written: a check that takes the slot is still kept
out of a batch's tests. This is mw-gq6.814's rule applied to one more command, not a new exception to the slot.
*Files.* `application/checkparts.go`, a new `application/partslotfree.go` and its test,
`features/check_parts.feature`, `docs/dispatch-gates.md`. Size S. `PartNeedsSlot` keeps its signature, so its
six callers do not change.

Two lesser ways to the same end, both set aside. A key in the table (`slot = false` under
`[data_parts.<rig>]`) is less code, but it must be placed by hand on every host, and a host without it has the
fault silently; the vault's `hosts/boost-config.toml` carries no `[data_parts.lampas]` at all today
(mw-gq6.1600, held). Rewriting the placed command with no change to mw loses what the Mayor chose the grep for:
a glob on file names misses about 30 of the 76 data tests he counted, and `xargs` needs a pipe.

## The choice

**(d), with one small story after it that makes the next such case say its own cause.**

Why: it is the cause. The landing did nothing wrong in holding the slot, and the wait did nothing wrong in
ending; the part should not have been in the queue. (d) costs no wall time, adds the load of one part process
that every code story already adds for each of its six shards, reopens nothing, and is the smallest change of
the four.
It needs no hand on any host: the Laptop's config stays as the Mayor placed it.

Why not the others:

- **(a)** does not fix the fault at any lane count (12 minutes at best against a 9-minute wait) and spends 4
  to 8 more cores through every lampas gate to try. The numbers do say the lampas gate is worth shortening for
  its own sake, but they point somewhere else first: the pass is 32 minutes on cloud1 and 72 on the laptop,
  so where a batch gates, and what runs beside it, moves it more than lanes would. That is a question for a
  measuring story of its own, not part of this fix.
- **(b)** reopens a criterion and a lock order that four later fixes lean on, to admit a check that needs no
  admission. If a check that truly needs the slot is ever shown to starve behind batch gates, (b) should be
  weighed then, for that check.
- **(c)** is already the behaviour, less a cap, and its cost is the fault: a session held open for an hour.

What (d) leaves waiting behind a batch's tests, by design: a part whose command mw still cannot vouch for
(postern's shots part), a whole `mw check` on a rig whose gate is not split, and the changed specs' run of the
last `mw check` (`docs/dispatch-gates.md:571-572`). Those wait as today, with their place kept. Nothing in the
logs read for this design shows one of them stopped by it; the second build story makes such a wait name its
reason, so that the next one is seen for what it is the first time.

How to tell it worked, once story 1 has landed and the Laptop's mw is rebuilt: a lampas data-scope story's
`mw check <story> --part 1`, run while `mw land lampas` is in its tests, starts the part and prints no line
about the merge slot; and no data-scope story's run keeps a `check-<attempt>-part-1.slot` record from then on.

## Build stories

Two stories, the cause first. Both: rig millwright, branch main, harness claude, model sonnet, effort high,
formula tdd-feature, host auto. The Mayor files them; this story files nothing.

### Story 1: a part whose command lists its tests with `$(grep ...)` takes no merge slot

**Title.** [bug] A lampas data-scope part waits for the merge slot behind a batch's tests because its command
holds `$(grep ...)`: `PartNeedsSlot` lets a read-only listing be slot-free (for mw-gq6.1978)

**What.** In a new `application/partslotfree.go`, a function that takes the read-only listings out of a command
line (the shape under option (d) above: one `grep` or one `git ls-files` in a `$( )`, nothing that expands,
redirects, chains or escapes inside it, `|` allowed only between quotes), and says whether any `$(` is left.
`PartNeedsSlot` (`application/checkparts.go:170`) calls it before its test of the forbidden characters. An
unclosed `$(`, a nested one, and any other command inside one keep the slot. Update the comment over
`PartNeedsSlot` and the paragraph at `docs/dispatch-gates.md:480` to say the data scope's part is slot-free
when its command is.

**Acceptance criteria.**

1. `go test ./application -run TestPartNeedsSlotLetsAReadOnlyListingGoWithoutTheSlot` passes. It asserts
   `PartNeedsSlot` is false for the command placed on the Laptop, quoted whole from "The cause" above, and for
   the same line with `$(git ls-files tests/unit)`; and true for each of: `npx vitest run $(ls)`,
   `npx vitest run $(grep -rl lxx tests/unit | head -3)`, `npx vitest run $(grep -rl "$(cat x)" tests)`,
   ``npx vitest run $(grep -rl `cat x` tests)``, `npx vitest run $(grep -rl lxx tests > /tmp/x)`,
   `npx vitest run $(grep -rl lxx tests; rm -rf x)`, `npx vitest run $(grep -rl lxx tests`,
   `npx vitest run $(grep -rl lxx tests) ; rm -rf x`, and `make test $(grep -rl lxx tests)`.
2. `go test ./application -run TestPartNeedsSlotListsTheLampasGateAsNeedingItForNoPartButTheShots` passes with
   the test unchanged.
3. `go test ./application -run TestADataScopePartRunsAtOnceWhileALandingHoldsTheSlot` passes: a story whose
   every changed file is inside the data paths, the data command as placed on the Laptop, and a landing holding
   the rig's slot alone (as `checkpartshare_test.go:286-300` sets one up); `mw check <story> --part 1` runs the
   part and returns no error naming the merge slot. The test fails before the change with "merge slot" in the
   error.
4. `MW_FEATURE=check_parts.feature go test -tags beads_integration ./features -run TestFeatures` passes with a
   new scenario, "A data-scope part whose command lists its tests with grep runs while a landing holds the
   rig's merge slot (mw-gq6.1978)", beside the data-scope scenarios of mw-gq6.1589.
5. `make test` and `make lint` pass.
6. Sweep, in the closing comment: every `[test_parts.*]`, `[data_parts.*]` and `[changed_specs]` command in
   the host's `~/.config/mw/config.toml` and in the vault's `hosts/boost-config.toml`, each with what
   `PartNeedsSlot` says of it after the change.

**Files.** `application/partslotfree.go`, `application/partslotfree_test.go`, `application/checkparts.go`,
`features/check_parts.feature`, `features/steps/check_parts_steps.go`, `docs/dispatch-gates.md`,
`docs/codemap-detail.md`.

**Size.** S. **Path.** rig millwright, branch main, model sonnet, effort high, formula tdd-feature, host auto.
`callers_ok`: `PartNeedsSlot` keeps its signature and its answer for every command that holds no `$(`.

### Story 2: a part that takes the merge slot says why

**Title.** `mw check --part N` says which piece of a part's command makes it take the merge slot, in its first
lines and in the line it ends a wait with (for mw-gq6.1978)

**Why.** The Builder of mw-u2w5klk.165 read "the merge slot of lampas is still held by mw land" and reported
the landing, as anyone would; the bug then sat four days as the landing's. One line naming the `$(` would
have named the cause on the day.

**What.** Beside story 1's function, `PartSlotReason(part GatePart) string`: empty exactly when `PartNeedsSlot`
is false, else the piece that decided it: the first forbidden character outside a read-only listing, or the
first step that begins with none of `slotFreeRunners`. A part that takes the slot prints, before any wait,
`  note    <label> takes the merge slot of <rig>: <reason>; a landing holds that slot alone through its
tests`, and the lines a slot wait ends with (`slotRefusal` and `placeKept` for a part,
`application/checkparts.go:594`, `application/checkgatelock.go:432`) end with the same reason. A data-scope
check's "data scope" line (`dataGate.words`, `application/datascope.go:58`) is left as it is: mw next reads it.

**Acceptance criteria.**

1. `go test ./application -run TestPartSlotReasonIsEmptyExactlyWhenThePartNeedsNoSlot` passes, over a table
   that holds every command of story 1's first criterion and every part of `lampasParts()` in
   `checkpartshare_test.go`.
2. `go test ./application -run TestAPartThatTakesTheSlotSaysWhyBeforeItWaits` passes: for `npm run gate:shots`
   the note names the step `npm run gate:shots`; for `npm ci; npm test` it names `;`; for
   `npx vitest run $(ls)` it names `$(ls)`. A slot-free part prints no such note.
3. `go test ./application -run TestAPartHandedBackOnTheSlotNamesWhyItTookIt` passes: with a landing holding the
   slot and a wait of a few milliseconds, the error of `mw check <story> --part N` holds both the holder and the
   reason, with a place kept and with none.
4. `go test ./application -run TestACheckLogOfTheDataScopeIsToldFromAWholeOne` passes with the test unchanged
   (the data-scope line mw next reads is not moved).
5. `make test` and `make lint` pass.

**Files.** `application/partslotfree.go`, `application/partslotfree_test.go`, `application/checkparts.go`,
`application/checkgatelock.go`, `application/checkpartdetached.go`, `docs/dispatch-gates.md`.

**Size.** S. **Path.** rig millwright, branch main, model sonnet, effort high, formula tdd-feature, host auto.
After story 1: both write `application/partslotfree.go`.

## What was read, and what was not

- Read: `application/batchland.go`, `batchslot.go`, `gateslotlock.go`, `landing.go`, `checkparts.go`,
  `checkpartdetached.go`, `checkgatelock.go`, `checklimit.go`, `checkcalm.go`, `datascope.go`, `hostload.go`;
  `infrastructure/config/dataparts.go`; `docs/dispatch-gates.md`; the beads mw-gq6.1978, mw-u2w5klk.165 (its
  closing comment and `runs/mw-u2w5klk.165/result.json`), mw-4hqh0en and mw-gq6.1589; the 96 gate logs and
  merge orders of `runs/batch/lampas/880` to `977`.
- Run: `PartNeedsSlot` on the placed command and three others, in a throwaway test deleted before the commit.
- Not read: the Laptop's `~/.config/mw/config.toml` (this story ran on cloud1). The data command is taken from
  the Mayor 998's comment of 2026-11-21 on mw-gq6.1589; if it has been changed since, story 1's first criterion
  should quote the line as it now stands.
- Not measured: what ran beside each batch gate, memory through a gate, and how long the data part itself
  takes on the laptop (the 9 and 13 minutes are Builders' notes in the ledger, not log times).
- A difference from the bead: the Mayor 1202 counted 14 batches whose tests ran over 90 minutes; by first
  vitest start to last vitest end this reading counts 15 (890, 909, 939 to 943, 945, 951, 953, 954, 956, 959,
  970, 972).
