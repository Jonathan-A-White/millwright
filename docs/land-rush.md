# Land Rush

Land Rush is a per-rig mode in which a rig's stories are queued as they pass
close-out and landed together, tested once, in a batch. The design is
`plans/0117-land-rush-design.md` in the vault; this page says what was built.
Lampas is the trial rig. Every other rig stays on `landing = "each"`, which is
what millwright always did: one story, one merge, one gate run.

Why: on lampas a story's tests ran three times on the same code (the Builder's
`mw check`, `mw next` in the worktree, `mw next` on the merged result), and one
lock per host serialised them. A batch runs the merged result's tests once, and
gives the conflicts and the "passes alone, fails together" cases one fixer
instead of a fresh Builder session each.

<!-- toc -->

- [What a rig turns on](#what-a-rig-turns-on)
- [Where a story waits](#where-a-story-waits)
- [The batch](#the-batch)
  - [A busy home hands its batch to a host with room](#a-busy-home-hands-its-batch-to-a-host-with-room)
  - [A branch set aside does not hold the rest](#a-branch-set-aside-does-not-hold-the-rest)
  - [A red story does not hold the rest](#a-red-story-does-not-hold-the-rest)
  - [Rigs land side by side](#rigs-land-side-by-side)
  - [After a batch is held red](#after-a-batch-is-held-red)
  - [When a batch is held](#when-a-batch-is-held)
- [The fixer](#the-fixer)
- [Records](#records)
- [The stop rule](#the-stop-rule)
- [Rollback](#rollback)

<!-- /toc -->

## What a rig turns on

Seven keys in the rig's file, `rigs/<rig>.toml` in the vault. They are read
leniently: a value this mw cannot read becomes the default, with a warning,
and never stops a landing.

| Key | Default | Meaning |
|---|---|---|
| `landing` | `"each"` | `"batch"` turns the mode on; `"each"` is the way back |
| `batch_every` | `"30m"` | how long the oldest queued story must have waited |
| `batch_min` | `2` | stories that must be queued before a batch is due |
| `batch_max` | `6` | queued stories at which a batch is due at once, however recent; also the most a batch takes (the oldest queued; the rest wait for the next batch) |
| `batch_fixer_model` | `"sonnet"` | the model of a batch's one fixer |
| `batch_fixer_effort` | `"high"` | the fixer's effort |
| `batch_fixer_turns` | `60` | the fixer's turn cap |

```toml
landing            = "batch"
batch_every        = "30m"
batch_min          = 2
batch_max          = 6
batch_fixer_model  = "sonnet"
batch_fixer_effort = "high"
batch_fixer_turns  = 60
```

All of these are PROVISIONAL. `mw status` has a LAND RUSH section, for each
rig that lands in batches: what is queued, the oldest wait, the last batch and
the batches held in a row.

## Where a story waits

`mw next` runs today's refusals unchanged. Then, on a batch rig, it does not
merge: it pushes the story's branch to `origin/mw/<story>`, marks the run
`queued`, writes a ledger line "queued for batch landing", closes the session
and dispatches the next story. `mw status`, the sweep, dispatch and the quiet
alarm all call a queued story alive. The worktree stays until the story is
landed or held. On a batch rig nothing but `mw land` pushes the target branch, with
one exception, an epic branch.

A story whose `branch` is `epic/<epic id>` ([epic-branch.md](epic-branch.md)) is never
queued, whatever the rig's `landing` says (`application/epicbranch.go`, mw-svhwiaj.8).
`mw next` pushes it to that branch by itself, trusting a pass of `mw check` at its tip:
a fast-forward runs no test again, and a branch that has moved is merged and tested once
on the result. No version is raised, no What's new line is written, and no after-landing
command, live check, grist smoke or backend swap follows; the mail, the close reason and
the ledger line say "landed on epic/<epic id> and not on main yet", and Postern asks the
Governor nothing of it. The epic's last story, whose `branch` is `main`, is queued like
any other and does each of those once. The way back is `branch=main` on the stories.

The rig's tests are not run again for a story that was tested at the commit it is
queued at (`application/nextparts.go`, mw-6ww.119.11.1.1). A whole `mw check` that
ends "tip / passed" at that commit is trusted, and the ledger line says "tested by mw
check at <commit>". Where it did not, and the rig's gate is named as parts on the
host (`[test_parts.<rig>]`), the close-out reads the parts' records of the attempt
(`check-<n>-part-<k>.log`: a record names a tip only when the worktree was clean at it).
Every part passed at the tip: no part is run, and the changed specs are, unless their
record is a pass at the tip; the line says "tested by mw check, parts at <commit>: pass;
changed specs run at close-out". Some parts passed: the gate runs the others alone, and
the line names both ("parts 2, 3 of 3 at <commit>: pass; part 1 (lint) run at
close-out"). The batch's own gate still runs the whole suite and the specs on what is
pushed, which is why only a batch rig does this.

A rig that lands each story by itself trusts a whole `mw check` that passed at the tip too,
but only where the target has moved (`trustOnAMovedTarget`, `application/nextqueue.go`,
mw-svhwiaj.53): the landing is then a merge commit, and `mw next` runs the whole suite and the
changed specs on it before it pushes. [dispatch-gates.md](dispatch-gates.md) has the cases.

## The batch

The follower's `batch-land` job (home only, never on the Boost) runs
`mw land <rig>` when a batch is due: `batch_min` queued and the oldest has
waited `batch_every`, or `batch_max` queued. By hand:

```sh
mw land lampas --dry-run   # the batch it would make, oldest queued first; changes nothing
mw land lampas             # merge, test once, push main only when green
```

In a landing worktree detached at the origin's target branch, the queued
branches are merged oldest queued first, by the rig's `union_merge_files`
rules. A branch that does not merge is set aside with git's conflict list and
stays queued; so is a branch whose commits carry AI attribution. The version
is raised once, with one changelog entry per story. The rig's tests run once on
the merged result, under the host's gate lock and calm rule. Main moves only
when they pass, and as a fast-forward: a red main would refuse every Builder's
close-out and is what the VPS serves.

### A busy home hands its batch to a host with room

The follower looks at the home's room when it starts each landing of a due batch:
the whole queue, each story of a drain, and each part of a held batch look
separately, so a drain whose home calms down lands the rest at home. The home is
busy when its load has reached its cores (the part workers' share taken out), when
its gate lock is held by another gate, or when other gates are queued for the lock
(mw-gq6.1915): a lock free at the look and a load under the cores say nothing of
the gates already waiting, and a batch that joined that queue waited behind them
for hours (batch 943, 2h40m) while another host sat idle. A busy home hands the
batch to the host of the book with room and the lowest load for its cores (a room
with its gate lock held, or gates queued for it, is no room: mw-gq6.1918), among
the rig's `batch_hosts` when it names any, else its `data_hosts` when it names any
(`mw land <rig> --room` asks each host);
a host whose disk guard would refuse a new Builder (a WSL host blind to its
Windows drive, or a drive or root disk under its floor) says `disk: <why>` there,
takes no batch or nightly run from another host, and is named with that why, since
the same guard would refuse the lone runs and the fixer of a batch that failed on
it (mw-gq6.2299);
a host under its memory floor (`room_min_free_mb`) says `memory: <why>` there and
is passed over and named the same way, though a batch already running on a host
whose memory falls stays on it (mw-gq6.2302);
with no host that has room it lands at home and waits at the gate, as before.

`batch_hosts` (mw-gq6.2009) is an optional key of the rig's file, a list of host
names, and it defaults to `data_hosts`. It exists because `data_hosts` does two
jobs: it also keeps a story that names the rig's data files off a host that holds
none (the dispatch gate `data-host`), while a batch's gate gets that data from
`level_data` and may be landed on a cloud host. Only this handing-on of a busy
home's batch reads `batch_hosts`: the home still lands its own batch when it is
not busy, dispatch's data-host gate and the nightly run's placement still read
`data_hosts`, and a rig that names no `batch_hosts` behaves as it did.

While a landing at home runs, the follower looks at the room again every three
minutes, for two hours at most (mw-gq6.1917): a batch begun with the home calm
can find other gates holding the lock and queued for it by the time it gets
there. Once the home is busy and a host has room, the follower writes
`hand-on` in the rig's landing state (`~/.local/state/mw/land/<rig>/`). mw land
reads it every ten seconds while it waits for its first turn at the gate lock,
and only then: it gives up the wait, runs no test, pushes nothing and starts no
fixer, holds the batch saying it was handed on with its stories still queued,
and exits 9. The follower then lands the batch on the host with room. A landing
that already had the gate lock when the ask came lands as it was, and no other
host lands the batch. The follower removes the ask once the landing ends, and
before it begins one.

A landing the follower began on another host is watched the same way, on the
same cadence and limit (mw-gq6.2149; a batch of spell-forge waited at the
desktop's gate behind a run of 1h45m while cloud1 was free). It is asked once
that host's gate lock is held or queued for, so that the landing may be waiting
for it, and there is room elsewhere: the home, if it is not busy, else the
freest other host of the book, chosen as above. The ask goes over ssh, as
`mw land <rig> --hand-on ask` on the host where the landing runs, and
`--hand-on drop` removes it there before a landing begins and once it has
ended. A host that cannot be reached is not asked, the follower's log says so,
and the wait goes on. So does an ask that fails, as on a host whose mw has no
`--hand-on`.

A host that handed a batch on is not asked for room for that batch again, so a
batch is not passed to and fro. Each landing of a drain or part of a held batch
is a batch of its own here. A landing adopted from a follower that has since
restarted is waited for and not watched.

### A branch set aside does not hold the rest

When some branches of a batch merge and others are set aside, the ones that
merged land first: they are tested as merged, under the same gate, and pushed
without waiting for anything. The green part is never held for a set-aside
story, and nothing is pushed that has not passed the whole gate as merged. No
fixer is started for the ones set aside before the push (batch 595 of lampas
once held five clean stories about 13 hours for one fixer).

A story set aside for a conflict with its batch mates for the second time (the
next set-aside would hand it back) is given the batch's one fixer once the green
part has pushed (mw-qqxlwm3.4): a steady arrival of green stories kept every
batch mixed, and the story was handed back without the fixer ever seeing it. The
fixer merges the story into the batch as it landed; what it merges is given its
What's new line, tested again, and pushed after the first push. A fixer that
cannot start, fails, merges nothing, or leaves a red batch changes nothing that
landed: a note says so, and the story is handed back as before. One story whose
comments cannot be read for its What's new line is set aside too, queued with a
note, and holds none of the others (mw-qqxlwm3.5).

A story that conflicts only with its batch mates stays queued (`run=queued`,
open and claimed, its branch untouched and never pushed untested). A note says
why, on the story itself ("Set aside by batch N of the rig: ...", with the
conflicted files) and in the batch's report; the Mayor's "Set aside" mail names
it and its conflict. The next batch takes it with the others.

A story that conflicts with main alone cannot be cleared by waiting
(mw-gq6.1609). Once a merge into the batch conflicts, mw tries the branch on the
target without its batch mates, in a landing worktree of its own (not needed
while nothing has merged: the batch is then the target). When that conflicts too,
the story is handed back at once: its run state is cleared, its claim given back,
a comment says it "conflicts with main, not the batch", and the next
dispatch tick takes it as a new attempt to rebase it. A batch that landed and
handed back all it set aside asks the Mayor for nothing and mails nothing
(mw-gq6.2371). The one exception is a
batch of which nothing merged: it is given its one fixer (see
[The fixer](#the-fixer)), and when that merges nothing, fails or cannot start,
the batch is held and its stories stay queued for the next, to be handed back on
their second set-aside.

Whatever the cause, a story set aside by a second batch is handed back the same
way and not queued again (mw-gq6.1631, mw-gq6.1632). Only a red gate on the
merged part holds the merged part. The one exception to the count is a merge git
would not make with no file in conflict (a lock left behind, a full disk, an
unrelated history): that is no verdict on the story, which is set aside
uncounted and stays queued, the report saying why (mw-gq6.2293).

Green with nothing set aside lands the batch: each story is closed
`run=landed` with a ledger line naming the batch, a chain stamp and a Landed
mail; the after-landing command and the grist smoke run once. No fixer is
started and no fuel is spent.

### A red story does not hold the rest

When the rig's tests are red on the merged batch and the batch can say which
story made them red, that story is left out and the green rest lands first. It
can say in two ways: one story's branch alone changed the files of the failing
tests (read from the gate's output, as the batch's `suspect` is), or the batch's
fixer ended badly and said, in its `CAUSE` or `TOUCHED` lines, that one story
was the cause. The batch is then made again in a fresh landing worktree from the
same base without that story, the version raised again, and the tests run on it
as merged; green is pushed, so nothing is pushed that has not passed the whole
gate as merged. The story left out stays queued (`run=queued`, open and claimed)
with a note on it, "Set aside by batch N of the rig: its tests failed on the
batch (failing: ...)", and the Mayor's "Set aside" mail names it. It is not counted
as set aside for a conflict, which would hand it to a Builder to rebase: when it
is queued alone and red again it is held red alone, as before.

This is done once for a batch. A batch that cannot name one story (a failing
test that names no file, a file two branches changed, two stories' tests red)
is held as it was, and is landed in parts (below); so is one that is red again
without the story left out, which then names no suspect. A red batch whose
first run named its story is not given a fixer before the green rest lands. A
fixer that failed on a red batch whose cause it did name gives its commits to
`fixer.bundle` as always, and its word counts for nothing: the batch's line is
green, not fixed.

### Rigs land side by side

One rig has one landing at a time; different rigs do not wait for each other.
Each due rig is landed on its own, and while any landing runs, the job looks
again every minute for a rig that has fallen due and lands that one too. A slow
rig's batch (lampas, whose grist smoke can run most of an hour) does not hold
back a fast rig's: a rig that was queued and due during it is landed at once.
What keeps them from colliding is the locks, not the order: the rig's merge
slot is per rig, and the host's gate lock stays one for all rigs, so the rigs'
tests still run one after another (and under `contrib/mw-heavy`, as always).

### After a batch is held red

A batch of several stories held red after its tests ran (one that could not name
the one story whose tests failed, or that was red again without it: see above) is
landed again by the follower at once, not after `batch_every`, and in parts, not one story a batch
(28 one-story batches cost 26 gate-hours in 4.3 days, mw-6ww.119.11.1.2). The
parts are read from the batch's line in `metrics/factory.jsonl`:

- The line names a `suspect` when the batch's fixer named one story as the
  cause (its `CAUSE <story>:` lines; else the one story of its `TOUCHED`
  lines), or when one story's branch alone changed the files of the failing
  tests (read from the gate's output). The suspect is left out: the others land
  as one batch (`mw land <rig> --only <ids>`), then it lands alone.
- With no suspect the stories land as two halves, oldest first.
- A part of several held red again goes one story at a time, stopping at the
  first held red alone; that story is left out of later batches until the rig
  lands again (as `mw-gq6.1246` made it). A part held does not stop the next.

Every part is a whole gate on the batch as merged, so what is pushed has passed
as always; a wrong suspect costs one more gate, never a landing. A story the
fixer named is a guess, never recorded as the cause.

The follower rests no more than it must (mw-gq6.2141):

- A landing still owed from before is waited for and is that rig's landing in
  the pass: it is never taken for the landing of a part asked for after it.
- A landing that ends with no new batch line in `metrics/factory.jsonl` (another
  host's line reaches the home minutes later) is followed by no landing in parts
  of the old batch until a line arrives (for a part that failed, a line of its
  own stories), or `batch_every` has passed.
- A part that took nothing or failed rests for `batch_every`, and it alone: the
  rest of the queue lands meanwhile (but under a harness hold the whole rig
  waits).

In each case the rest of the queue lands without the resting stories when it is
due (`mw land <rig> --without <ids>`).

By hand: `mw land <rig> --without <story>` makes one batch of the rest of the
queue, `--only <story>[,<story>]` of just those, and `mw land <rig> --set-aside
<story> --why "..."` takes a story out of the queue and lands nothing: its
branch is kept, its claim is given back held, and a `SET-ASIDE` comment carries
the why. The next `mw land` takes the rest as one batch; `mw release <story>`
puts it back.

### When a batch is held

Every way a batch is held, who it holds and what frees them. "Held" means
nothing was pushed and every story named stays queued (`run=queued`, open and
claimed), unless it was handed back to a Builder (see above). The middle column says whether one story's trouble holds stories
that are green: a batch that sets branches aside for conflicts lands the rest
first (above), and so does a red batch that can name the one story whose tests
failed, also when its fixer fails (above); a red batch that cannot name one story
still holds the green ones for one gate and then lands in parts (below), and one
story's unreadable changelog entry holds the batch.

| Case | Who is held | What frees it |
|---|---|---|
| Some branches merged, others set aside for conflicts, AI attribution or unreadable comments | No one: the merged ones land; one that conflicts with main alone is handed back, the others stay queued with a note | The next batch takes the queued ones; a second set-aside gives a conflicting story the fixer once the rest has landed, and hands back what it does not merge |
| Every branch set aside for conflicts, and no fixer is started (host gives way, no room, harness hold) | The stories set aside, which are all of that batch | The host calm again; the next batch, after `batch_every`; one set aside a second time is handed back |
| Every branch set aside for conflicts, and the fixer fails (out of turns, error, killed, stopped by the harness) | The stories set aside, all of that batch; the fixer's uncommitted files are kept as `fixer-uncommitted.diff` | After a failure: the next batch gives them a fixer afresh, after `batch_every`; after a harness stop, once its hold has passed; one set aside a second time is handed back |
| The rig's tests are red on the merged part, and one story's branch alone changed the failing tests' files | That story only: it is left out with a note naming its failing tests, and the green rest is tested as merged without it and lands in the same batch | The story is taken by the next batch; queued alone and red again it is held red alone |
| The rig's tests are red on the merged part, and no one story can be named | The whole merged part: one story's red holds the green ones for this one gate | The follower lands again at once, in parts: two halves, else one story at a time; the story held red alone is left out until the rig lands again |
| The tests are red and the fixer fails (out of turns, error, killed), and it or the failing tests' files name one story | That story only, as above: its fixer's commits are kept in `fixer.bundle`, the green rest lands without waiting for the drain | The story is taken by the next batch |
| The tests are red and the fixer ends badly with no one story named (fails, leaves changes uncommitted, drops a merged story's change, or its re-gate is red) | The whole merged part, as above | The same parts rule, the suspect the fixer named left out when it named one; a fixer stopped by the harness is tried again once the stop has passed |
| The tests are red again without the story left out | The whole merged part that was made again, the story left out among the stories queued | The parts rule, with no suspect: two halves |
| The tests are red and no fixer can start (host gives way, no room, harness hold) | The whole merged part | The host calm again, then the parts rule |
| Main is red: the failing tests fail on the target branch alone | The whole batch, not the stories' fault | The bead that carries main's red is fixed; the next batch |
| The rig's tests could not be run (host busy, host gives way, command did not start) | The whole batch, not the stories' fault | The next landing, when the host is calm |
| The changelog entry of one merged story could not be read, or the version could not be raised | The whole batch: one story's unreadable comments hold the rest | The next landing, when the tracker or the files read again |
| The push is refused (the target moved on) or fails | The whole batch, not the stories' fault | The next landing, made on the target as it now is |
| A landing could not be opened, or its commit could not be read | The whole batch, not the stories' fault | The next landing |
| A story is held red alone since the rig last landed | That story only: it is left out of later batches | A batch of the rig lands; or nothing else is queued |
| `mw land <rig> --without <story>`, or `--set-aside <story>` | That story only: the rest land as one batch | A `--without` story is taken by the next batch; a `--set-aside` story by `mw release <story>` |

## The fixer

A batch of which every branch was set aside for its conflicts, or whose tests
are red, is given one fixer (a batch of which some branches merged lands them
first, without a fixer, and so does a red batch whose failing tests name one
story: see above): a
Builder session (`SeatBoot.BatchFix`) in the batch's landing worktree, named
`batch-<rig>-<n>`, on the rig's fixer model, effort and turn cap. Its boot file
names every branch, which merged, git's conflict list and the tests' last
lines. When the rig raises a version (`version_files`) and keeps a changelog
(`changelog_files`), it also names, for each story, the What's new line mw writes
into those files at landing (the same reading `mw next` makes: the story's
newest `What's new:` comment, else its title), and says that the line and the
version land after the fixer exits, so a test that reads those files meets them
and a `What's new:` comment on the story changes the line. The Held mail of a
batch whose failing tests name a changelog file says mw wrote that line itself,
and prints it.

It may merge the branches that were set aside, resolve conflicts keeping both
stories' intents, fix code or tests, and run the suite.

It may not push; revert a branch; drop a story's change; or delete, skip or
loosen a test without saying so on that story. It comments on each story it
touched, naming the files.

When it exits, mw runs the tests on the batch itself, because the fixer's word
is not the gate. Green lands the batch with "resolved by the fixer" in each
affected ledger line, and the fixer's word on the cause recorded as
unbisected. Red holds the batch: every story stays queued, the Mayor is mailed,
and no second fixer is started. A fixer the harness stops for a limit holds the
batch until the reset, mailing nothing, and a held batch is not tried again until
`batch_every` has passed. An expired login is mailed: only a person logging in
again ends it.

A fixer that ends on anything but success (it ran out of turns, ended in an
error, or its session was killed) is a failed fixer, and the batch is held. What
it left uncommitted is discarded from the landing and kept as a diff,
`fixer-uncommitted.diff`, in the batch's records beside `fixer.bundle`; mw does
not test what it left. The outcome says how it ended ("the fixer ran out of
turns") and the Held mail names the story set aside as the cause.

## Records

- `runs/batch/<rig>/<n>/` in the vault keeps the batch: merge order, gate log,
  fixer result, and, for a held batch, the commits its fixer left
  (`fixer.bundle`). A fixer commit that touches one story's files only is also
  pushed to that story's branch at the origin, so the next batch merges it; the
  Held mail says where. One that spans stories stays in the bundle alone.
- `metrics/factory.jsonl` gets one batch line for each batch: stories, gate
  runs and minutes, the fixer and its tokens, the outcome, red minutes.
- A ledger line for each story, naming the batch.

## The stop rule

The trial is judged per week against the baseline of lampas 10-11..15, after
its big files were split. Flip the rig to `each` and keep the code if:

- two batches are held in a row; or
- more than 25% of batches need a fixer; or
- tokens per landing rise more than 20%, fixer fuel included; or
- bugs per landing from the nightly suite rise more than 50%: the canary for
  a fixer that weakens tests; or
- anyone finds that a story's intent was dropped (at once, with no threshold).

The go/no-go is after 7 days of the trial.

## Rollback

Set `landing = "each"` in the rig's file. The queue is then drained singly: the
follower runs `mw land <rig> --one` for the oldest queued story until none
remains, and new close-outs land as before. Flip it only once both hosts run a
rebuilt mw; an older `mw next` would still merge directly.
