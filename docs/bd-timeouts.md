# bd's timeouts, and the one that cannot be set (bd 1.3.0)

One list of the timeouts a bd command meets on a host that talks to a served Dolt
(`~/.config/mw/beads.env`), so the next friction about a timeout starts here. Read from the
bd 1.3.0 source (`github.com/steveyegge/beads` at f45b249) and checked by running the binary
on 2026-11-07.

| timeout | default | how it is set | set here |
| --- | --- | --- | --- |
| pool read deadline (per I/O, every query) | 10 s | `BEADS_DOLT_POOL_READ_TIMEOUT`, `dolt.pool-read-timeout` | not set, and **ignored by the `bd` command** (below) |
| pool write deadline (per I/O) | 10 s | `BEADS_DOLT_POOL_WRITE_TIMEOUT`, `dolt.pool-write-timeout` | not set, and ignored the same way |
| pre-push fsck | 30 s | `BEADS_FSCK_TIMEOUT` | `15m` in `beads.env` (laptop, and the member template in `application/member.go`); `docs/home-move.md` step 6 relies on it |
| `dolt push`/`pull`/`fetch` transfer | 5 min | `BEADS_CLI_TRANSFER_TIMEOUT` | not set |
| auto-push | 30 s | `dolt.auto-push-timeout` | not set |
| Dolt server read / write (server side) | 8 h (28,800,000 ms) | `read_timeout_millis`, `write_timeout_millis` in `.beads/dolt/config.yaml` | commented defaults |
| Dolt server idle (`wait_timeout`) | 30 s | the server's | bd retires its idle connections at 20 s |
| mw units' `TimeoutStartSec` | dispatch 45 min, millhand-tick 45 min, postern-mirror 30 min, report 5 min, mail-notify 4 min, usage-read 20 min, doctor 2 min, unit-failed 2 min | the unit files | the `beads.conf` drop-ins only add `EnvironmentFile=beads.env` |

<!-- toc -->

- [Why `bd dep add` fails at high load, and why no beads.env line fixes it](#why-bd-dep-add-fails-at-high-load-and-why-no-beadsenv-line-fixes-it)
- [mw no longer runs `bd set-state`](#mw-no-longer-runs-bd-set-state)
- [mw tester file writes its waits after the story, not with it](#mw-tester-file-writes-its-waits-after-the-story-not-with-it)
- [An unbounded `bd list --parent` of a big parent (mw-gq6.1504)](#an-unbounded-bd-list---parent-of-a-big-parent-mw-gq61504)
  - [The same refusal for a plain list and for `ready --parent` (mw-gq6.1916)](#the-same-refusal-for-a-plain-list-and-for-ready---parent-mw-gq61916)
- [Does the cycle check grow with a chain's depth or an epic's size? (mw-gq6.1857)](#does-the-cycle-check-grow-with-a-chains-depth-or-an-epics-size-mw-gq61857)
  - [What mw runs instead: `bd dep add --file --no-cycle-check`](#what-mw-runs-instead-bd-dep-add---file---no-cycle-check)
  - [The other bd calls that make a link](#the-other-bd-calls-that-make-a-link)
  - [The first measurement, on a few hundred links](#the-first-measurement-on-a-few-hundred-links)
  - [Every place mw runs `bd dep add`](#every-place-mw-runs-bd-dep-add)

<!-- /toc -->

## Why `bd dep add` fails at high load, and why no beads.env line fixes it

The `bd` command opens its store in `cmd/bd/main.go` from a hand-built `dolt.Config` and
calls `dolt.New`. The two pool settings are read only in `applyResolvedConfig`
(`internal/storage/dolt/open.go`), which the library and doctor paths (`NewFromConfig*`)
call and `dolt.New` does not. So in the command, both variables and both config keys are
ignored and the pool's 10 s read deadline always applies: a query that takes longer than
10 s on a loaded host (`bd dep add`'s cycle check is the first) ends with
`i/o timeout`, reported as `failed to check for dependency cycle: invalid connection`, and
the server logs the client's connection going away.

Checked, with a delay proxy (every reply from a scratch Dolt held 12 s) in front of a
scratch bd database:

- default: `bd dep add` fails after 10.2 s with `read tcp ...: i/o timeout` / `invalid connection`;
- `BEADS_DOLT_POOL_READ_TIMEOUT=30s BEADS_DOLT_POOL_WRITE_TIMEOUT=30s`: the same, after 10.25 s;
- `bd config set dolt.pool-read-timeout 30s` (in config.yaml): the same, after 10.24 s.

bd 1.3.4 (the newest release) has the same code. The fix is upstream: `dolt.New` (or
`applyConfigDefaults`) must read the two settings. Until then, setting the variables in a
`beads.env` would only look like a cure, so none is set. A `bd dep add` that hits the
deadline is retried when the host is calmer.

## mw no longer runs `bd set-state`

`bd set-state` files a closed event bead under the story and checks the new edge for a
dependency cycle: the read that met the 10 s deadline above. Nothing in mw read those beads
(10,295 of them, 15.7% of a week's new beads), so since mw-t5shinh.12 `SetStoryState` runs one
`bd update` instead: it swaps the story's `<dimension>:*` label for the new value and appends
one line to the story's own notes (`--append-notes`). No event bead and no cycle check, so that
cycle check cannot time out a state change, and the label-alone fall-back (mw-gq6.1046) is gone
since nothing is skipped. The event beads already filed stay.

For `run`, `rebase` and `mergedtests` the old labels are removed blind (every value mw knows),
so nothing is read first; for `mainred`, whose value names a bead, the label is read first,
over the kept connection or by one `bd show`.

The line's shape is fixed, so a later count can read it as the event beads were read:

```
<UTC time, 2006-01-02T15:04:05Z> <dimension>=<value> <actor> <whole reason>
```

for example `2026-11-10T14:41:05Z run=landed mw@laptop landed at 3f2a9c1`. The actor is the
Gateway's (`mw@<host>`), `unknown` if it has none. The reason is kept whole and as it was
given, so a reason with a newline runs over more lines, none of which begins with a time.

## mw tester file writes its waits after the story, not with it

`bd create --deps` runs the same cycle check inside the create, and a create whose check times out
is undone: nothing is filed. Until mw-gq6.1467 `mw tester file` made its waits (on the open stories
naming the same file and the held findings of the landing) that way, so a busy server filed
nothing, 4 tries of 4 on mw-rl10piw.48. It now files the finding held with no waits, then adds each
with one `bd dep add`, trying a wait again after 3 s, 6 s and 12 s when the failure is a passing
fault (`i/o timeout`, `invalid connection`); a wait that still fails is named in the error, which
exits non-zero, and the finding stays filed and held. `mw file` writes its plan's waits the same way
(mw-gq6.1495).

## An unbounded `bd list --parent` of a big parent (mw-gq6.1504)

`bd list --parent <epic> --all --limit 0` of a parent with over a thousand children hung one
seat's bd for about 25 minutes on the Laptop (2026-11-18, pid 4091466, parent mw-5r3p30) and,
with it, every `mw bd` and Builder step close behind the host's bd turn: the same class as
mw-gq6.994, where `bd ready --parent` of that epic ran past the 10 s read deadline. `mw bd` now
refuses the call when the parent has more than 500 children (`application.BdBigParentChildren`,
under half of the 1070 of the evidence): it counts them with one `bd list --parent <id> --all
--limit 501 --json`, runs nothing else, and prints the bounded forms: `mw bd list --parent <id>
--all --limit 50`, or `mw brief <map>`. bd's own default limit is 50, so a list with no limit
named is already bounded and runs as before; so does a small `--limit` and a small parent. A
parent that cannot be counted (the server does not answer) is listed as before.

### The same refusal for a plain list and for `ready --parent` (mw-gq6.1916)

On 2026-12-10 a `bd list --parent mw-u2w5klk` (an epic of about 590 children) ran from 13:25 to
13:45Z and held every host's bd turn, blocking a close-out and two mail sends. `mw bd` now also
refuses, for a parent of over 500 children, a list with a limit above 500 or with neither a
`--limit` nor `--all`, and every `bd ready --parent <id>` (it asks Dolt for every descendant,
whatever its limit). The message is:

> mw bd: <id> has more than 500 children, and listing or readying them stalls bd for every seat
> on this host: nothing was run. List a bounded page instead: mw bd list --parent <id> --all
> --limit 50 ...; for a map or its frontier, read it with the faster command: mw brief <id>.

Only the count (`list --parent <id> --all --limit 501 --json`) is run. A list with `--all` and no
limit still runs as before, as does one with a limit of 1 to 500, a parent of 500 children or
fewer, and every other bd command. The count is made inside the host's bd turn, not before it:
it needs bd, and it is one bounded read.

## Does the cycle check grow with a chain's depth or an epic's size? (mw-gq6.1857)

On 2026-12-05 a Clerk chained 15 stories of one epic of about 590 children with
`mw path set <new> --after <previous>`; the first 8 links passed and the 9th, `bd dep add
mw-u2w5klk.581 mw-u2w5klk.580`, failed 7 times in 20 minutes with the `i/o timeout` / `failed to
check for dependency cycle: invalid connection` above, at Laptop load 23-26 on 20 cores, while the
same path set with `--after none` passed at once. The question was whether the cycle check grows
with the chain's depth or the epic's size past the 10 s read deadline.

**The epic's size hardly matters; the chain's depth does, once the database has grown.** The first
measurement, on 2026-12-05, found no growth with depth. It was right about the query on a small
database and wrong about the home's, so both are kept here.

The query goes over every link of the database once for each step of the blocker's chain
(mw-gq6.1964). Measured on 2026-12-25 on a scratch database of 133,071 links (57,031 `blocks`,
76,040 `parent-child`; 19,000 closed molecules and one open epic holding a chain of 32), a private
Dolt 2.9.1 server on loopback, the real `bd` 1.3.0, host load 1.4-2.6 at the start of each run on 8
cores:

| `bd dep add <a> <b>`, blocker at chain depth | whole command | the cycle read alone |
| --- | --- | --- |
| 1 | 2.9 s | 0.7 s |
| 8 | 5.4 s | 3.3 s |
| 16 | 8.2 s | 5.9 s |
| 24 | 12.3 s | 9.9 s |
| 28 | failed, 23.3 s | over 10 s, twice |
| 32 | failed, 22.6 s | over 10 s, twice |

Each step of depth costs 0.35-0.4 s, so past a depth of about 25 on a calm host, and sooner on a
loaded one, the read passes the fixed 10 s deadline and the wait is not written.

### What mw runs instead: `bd dep add --file --no-cycle-check`

`Gateway.AddBlocker` writes the one link as a line of JSON, `{"from":"<blocked>","to":"<blocker>"}`,
to a temp file and runs `bd dep add --file <file> --no-cycle-check`. That is the one form that leaves
the recursive cycle read out. In the two-id form the same flag drops only the warning sweep after
the write, and a blocker at depth 32 still failed after 25.5 s.

On the same database the `--file` form took 1.9 s at depth 7, 5.1 s at depth 8 (the host was
busier; the slowest single read 2.2 s) and 1.6-2.9 s at depth 32 (four runs; the slowest single
read 1.2 s in the one whose reads were logged). Its cost did not grow with depth there. It still
reads the whole table (two ancestor reads and one plain read of every link), so a slow enough home
can still time it out, and the retries stay.

bd's check before its commit still refuses a cycle, closed beads included, and names the chain:
`dependency cycle would be created: C → A → B → C (no edges added; ...)`. The two-id form says
`adding dependency would create a cycle`; mw reads both as a refusal and does not try again. An id
that does not exist is refused too, exit 1 and nothing written:
`resolving issue ID <id>: no issue found matching "<id>"`.

### The other bd calls that make a link

Timed on the same database. None of them has a flag that leaves the cycle read out.

| call | time | |
| --- | --- | --- |
| `bd create --deps blocked-by:` | 13.8 s at depth 5 at load 4.8 (3.5 s calmer); failed at depth 32 after 29.5 s | the same cycle read and the ancestor reads; create first, then `AddBlocker`, as `mw file` and `mw tester file` do |
| `bd create --parent` | 0.6 s calm, 2.5 s busy (the read 1.7 s) | one cycle read from the epic, so it follows the epic's own depth |
| `bd update --parent` | 0.5 s calm, 2.1 s busy (the read 1.6 s) | the same |
| `bd mol pour`, a formula of 2 steps | 3.4 s calm, 14.4 s busy (the slowest read 3.2 s) | cycle and ancestor reads, seemingly for each link of the formula; a longer formula was not timed |

### The first measurement, on a few hundred links

A scratch database (never the served one), at a host load of 1.5-2.5 on 8 cores, with the real `bd`
1.3.0 binary and not the `mw bd` wrapper (which waits for a quiet host and would be timed with it).
One chain was built link by link under one epic and each `bd dep add <story n> <story n-1>` was
timed, so link n is the check at a chain of n stories:

| chain of | epic of 40 children | epic of 600 children |
| --- | --- | --- |
| 2 | 0.46 s | 0.78 s |
| 8 | 0.47 s | 0.63 s |
| 9 | 0.45 s | 0.62 s |
| 16 | 0.48 s | 0.64 s |
| 32 | 0.49 s | 0.71 s |

Here depth added about 0.001 s a link and the size of the epic about 0.15-0.2 s between 40 and 600
children, with the slowest link 0.78 s. What it did not show is that each step of the chain reads
the whole table: on a few hundred links that read is too small to see. So a scratch database times
`bd`'s query only when it holds about as many links as the home's.

To rerun it (about 10 minutes for 600 children, most of it `bd create`; use the real bd binary, and
unset the server's variables so the scratch database is embedded and cannot reach the served one):

```sh
BD=$HOME/.local/bin/bd   # the real bd, not the mw bd wrapper on PATH
unset BEADS_DOLT_SERVER_HOST BEADS_DOLT_SERVER_PORT BEADS_DOLT_SERVER_USER BEADS_DOLT_PASSWORD
dir=$(mktemp -d) && cd "$dir" && git init -q
$BD init -p t --non-interactive --role maintainer --skip-agents --skip-hooks -q
epic=$($BD create epic -t epic --json | grep '"id"' | head -1 | sed 's/.*"\(t-[^"]*\)".*/\1/')
ids=(); for i in $(seq 1 600); do ids+=("$($BD create "child $i" --parent "$epic" --silent)"); done
for k in $(seq 2 32); do   # link k is the check at a chain of k stories
  s=$(date +%s.%N); $BD dep add "${ids[$((k-1))]}" "${ids[$((k-2))]}" >/dev/null; e=$(date +%s.%N)
  echo "chain of $k: $(echo "$e - $s" | bc -l) s"
done
```

The same run with `seq 1 40` in place of `seq 1 600` is the small epic.

### Every place mw runs `bd dep add`

All of them go through `WorkTracker.AddBlocker` (one `bd dep add --file <file> --no-cycle-check`,
`infrastructure/beads/beads.go`), found with `grep -rn 'AddBlocker\|dep add' application/ cmd/`.
Retried when the failure is a passing fault (a timeout, `invalid connection`):

- `mw file` (`application/file.go`, `writeWaits`) and `mw tester file` (`application/testerfile.go`):
  4 tries, after 3 s, 6 s and 12 s, as above;
- `mw path set --after` (`application/pathset.go`, `writeWaits`), before anything else is written:
  the same 4 tries;
- keeping an epic's last story last when a story is filed into it (`application/tester.go`,
  `writeWaits`): the same 4 tries, then a note in the report;
- `mw ice` rewiring a story's waits (`application/icerewire.go`, `writeWaits`): the same 4 tries of each
  `bd dep add` (the `bd dep remove` is not retried);
- `mw hands add --after` (`application/hands.go`, `writeWaits`), before the step is kept: the same
  4 tries;
- `mw fold supersede` moving a wait to the fold (`application/foldsupersede.go`, `writeWaits`): the same
  4 tries; a fault still passing after them stops the supersede, and is not read as a cycle;
- the close-out's wait of a landed finding's bug on main's fix (`application/mainred.go`) and on a
  story in flight (`application/foundatclose.go`): `writeRetrying`, the close-out's retries of a
  write.

Left as they are, each returns the error (or notes it) and the command is run again when the host
is calmer, as above:

- a bare `mw bd dep add`, which is bd itself.
