# Timing tests

A timing test is one that needs a real clock to mean anything: it measures or
waits for time itself (a debounce that fires after 300 ms, a service worker's
retry back-off, a token that expires). It is not a test that merely uses time.
Try the rig's test preset and fake timers first; a test that still cannot be
made exact with them is a timing test. Such a test is slow or flaky under load,
so a rig can keep it out of the landing gate and run it on its own schedule.

<!-- toc -->

- [How a rig tags one](#how-a-rig-tags-one)
- [What mw does with the key](#what-mw-does-with-the-key)
- [The nightly timing run](#the-nightly-timing-run)
- [The rig's wiring](#the-rigs-wiring)
- [When to set the key](#when-to-set-the-key)

<!-- /toc -->

## How a rig tags one

1. The test's file matches a glob in the rig's `timing_tests` key, in the rig's
   file in the vault (`rigs/<rig>.toml`):

   ```toml
   timing_tests = ["tests/timing/**", "**/*.timing.test.ts"]
   ```

   The key is a list of strings, like `union_merge_files`; the default is none.
   A value that is not a list of strings is refused, naming the key. A landing
   still reads a file with a key this mw does not know.
2. Go tests are also named with a `Timing` suffix (`TestRetryBackoffTiming`), so
   the rig's Makefile can pass `-skip Timing` or `-run Timing`.
3. A test says which files it covers with a `covers:` line in the first ten
   lines of its file, in the comment above it: the globs of the files whose
   change makes it worth running, separated by commas or spaces
   (`// covers: src/sw/**, src/retry.ts`). A test with no such line covers the
   whole rig. Say why the test needs a real clock on another line.

## What mw does with the key

For a rig that has `timing_tests`, every run of its `[tests]` or
`[changed_specs]` command is handed two environment variables:

- `MW_TIMING=skip`: leave the timing tests out;
- `MW_TIMING_TESTS`: the globs, joined by commas.

That is the close-out gate, `mw check` (and its parts), the merged-result gate,
the batch gate of Land Rush, and `mw suite`; the Builder's own session gets the
same two, so `npm test` run by hand matches the gate. A rig without the key is
run exactly as before: neither variable is set. mw never deletes or moves a
tagged file; the rig's test setup reads the variables.

The specs a branch changed are handed to `[changed_specs]` without the tagged ones
(and the files to `[related_tests]`), the same globs the nightly run matches by:
the rig's config leaves them out of every run under `MW_TIMING=skip`, so a
command named on one alone finds nothing to run. The gate log says
`left out: timing test, runs nightly: <spec>`.

## The nightly timing run

The home's follower runs the tagged tests itself: the job `timing@<host>`. From
the suite's hour (`suite_hour`, 08:00 UTC unless the config says another), after
the night's suite of a rig that asks for one (a rig whose file names `suite_every`
and `suite_host` has its suite run on that host whenever main has moved, so the
timing run does not wait for a suite of today, nor when main is
still where the newest suite ran, since the home then makes none), a rig with `timing_tests` is run
when a file a tagged test covers has changed between the commit of its last
passing night and origin's main (`git diff --name-only`). A test's covered files
are the globs of its `covers:` line, or the whole rig without one, and the test
file itself always counts; a rig with no passing night yet is always due. When
nothing changed, nothing runs: the log says so, and nothing is kept. A rig with
`timing_tests` and no `suite_epic` is not run: the log says it has none.

Due rigs are run one after the other, the longest waiting first (mw-gq6.2416): a
rig with no kept timing result before any with one, then the oldest newest
result, name order only between equals. A run handed to another host that is
still under way when the follower restarts is taken up before the others.

The run waits for the host to calm by the rule `mw suite` uses, for at most two
hours. A host that never calms skips the night: the log and the job's event name
the load, nothing is kept and no bug is filed. Otherwise it takes the host's gate
lock and runs the rig's `[tests]` command in a throwaway worktree of origin's
main with `MW_TIMING=only` and `MW_TIMING_TESTS` (the rig's globs).

The host's wall clock is watched while that command runs, as `mw suite` watches it
(mw-gq6.2306). A red run during which the clock stepped back over 20 times (a run
under an hour is counted as an hour) skips the night: one line names the host and
the count, nothing is kept, filed or commented on, and the next night tries again.
A green run counts as ever. The night's run is also not started on a host whose
last doctor run named `clock-steps` or `windows-state` faulty while another can
take it.

While the home is busy (its load at its cores, or its gate lock held by a gate) and
another host has the rig checked out, a free gate lock and a load under its cores,
the run is made there instead, by `mw timing <rig>` over ssh, so that it does not
wait for the home's calm, to a host whose mw has `mw timing` (its `mw land <rig> --room`
prints a `timing: yes` line; an older mw prints none, and is passed over); the nightly
suite is handed on the same way, to any host with room. `mw status`
says it under SUITE as `timing lampas on cloud9`. `mw timing <rig>` is also the way
to run a rig's timing tests by hand: it runs them whether or not they are due.

A run handed to a host may find that host's gate lock held by the time it gets
there (mw-gq6.2153), or find the host too busy to start (mw-gq6.2171). While it
runs there the follower looks at the room again every three minutes, at most 40
times; once that lock is held or queued for by another, or the host is busy with
the lock not the run's own, and the home or a third host has room, it writes an
ask on the host
(`mw timing <rig> --hand-on ask`, `mw suite <rig> --hand-on ask`, and
`--shadow-hand-on ask` for a shadow run). Only a run the follower began there
(`MW_HAND_ON=read`) reads it, and only while it waits, before its first test, for
the host to calm or for its first turn at the gate lock: it ends with nothing run
or kept, exit 9, and is made again on the
home, when it has calmed, or on the other host. A host that handed a run on is
not asked for room for it again. An older mw on the host refuses the ask, which
is said, and the run waits there.

A run the home makes itself, whether it began there or was handed back, is
watched for the home's gate lock (mw-gq6.2170): once that lock is held or queued
for by another and a host has room, the follower writes the ask in the run's
state dir on the home, and a run still waiting before its first test, for the
home to calm or for its first turn, ends with nothing run and is made on that
host. A home that is only busy, its gate lock free, is not asked. The suite and
shadow processes the follower begins are told to read the ask
(`MW_HAND_ON=read`); the timing run is in the follower itself. A home that handed
a run on is not handed it back.

The result is kept in the vault as `runs/timing/<rig>/<date>.json` (and the
output as `<date>.log`): the commit, whether it passed, the failing files, the
host's `uptime` before and after, and the duration. Each failing test file is
filed as one held `[bug]` under the rig's `suite_epic`, labelled `bug,timing`,
naming the commit, the covered files that changed and the load; a file that
already has an open timing bug gets a dated comment on it and no second bug. A
failure that names no file files nothing and fails the pass, which mails the
Mayor.

## The rig's wiring

vitest and Playwright read the variables through `pwa-kit/test-preset`'s
`timingFilter`, which turns `MW_TIMING=skip` and the globs into an `exclude`.
A Makefile for Go reads `MW_TIMING` and passes `-skip Timing` (or `-run Timing`
for the run that wants only them).

## When to set the key

The Mayor sets `timing_tests` on a rig only once this mw runs on every host
that lands that rig's stories: a host with an older mw would ignore the key and
run the tagged tests in its gate, and the gate would then differ from host to
host. The key changes which tests a landing gate runs, so the Governor sees it
before it is set.
