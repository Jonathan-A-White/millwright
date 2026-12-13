# A lampas batch gate, host by host

Story mw-gq6.2001 (2026-12-13), from the finding of mw-gq6.1995: a lampas batch gate's complete pass takes a
median 72.0 minutes when the Laptop lands the batch and 32.2 on cloud1 for the same tests, and the host is
chosen by free room (`application/batchelsewhere.go:240`, `freestHost`), with no word of how long the gate
runs there. This doc measures the last 50 passes again, says what ran beside the ten slowest, and names the
one change worth making.

The short of it: the Laptop is slow even when nothing runs beside it (median 48 minutes against cloud1's 32 to
35), and slower still with Builders about (median 69 to 78). The one change worth making is to let a lampas
batch be landed on a cloud host, as it was until 2026-12-08, now that `level_data` brings the data there. A
placer that learns each host's gate time is not worth it.

<!-- toc -->

- [How it was measured](#how-it-was-measured)
- [The last 50 passes, by host](#the-last-50-passes-by-host)
- [What ran beside the slowest ten](#what-ran-beside-the-slowest-ten)
- [The sweep: the other rigs](#the-sweep-the-other-rigs)
- [Why the Laptop gets them](#why-the-laptop-gets-them)
- [The change](#the-change)
- [What was not measured](#what-was-not-measured)

<!-- /toc -->

## How it was measured

From the vault's `runs/batch/lampas/<n>/gate.log`: a **complete pass** is the last run of the whole gate line
in the log, from the `Start at` of vitest shard 1/6 to the end (`Start at` plus `Duration`) of the closing
`vitest-build` run. The `npm ci` before it is not counted. The host is the one on the first line of
`merge-order.txt` (`... on laptop`). "The last 50" is the 50 latest batches that have a complete pass: batches
920 to 977 (2026-12-08 11:20Z to 2026-12-13 09:45Z), leaving out the 8 that were held before one finished.
The batch's finish time and its story ids come from `metrics/factory.jsonl` (the `batch` records), which gives
the pass its date: the log's own clock has none.

What ran beside a pass is read from the Stories' own records: `started_at` of each bead closed since
2026-12-08 (`bd list --all --closed-after 2026-12-08`), the host and `duration_ms` of its
`runs/<story>/result.json`, and the other rigs' batches in `factory.jsonl`. A Story counts as beside when its
session (start to start plus `duration_ms`) overlaps the pass on the same host and it is not one of the
batch's own Stories.

## The last 50 passes, by host

| Host | complete passes | min | median | p90 | max | over 60 min |
|-|-|-|-|-|-|-|
| laptop | 41 | 29.8 | 71.3 | 85.7 | 100.5 | 27 |
| desktop | 8 | 27.5 | 48.2 | 83.4 | 84.6 | 2 |
| cloud1 | 1 | 32.2 | 32.2 | | 32.2 | 0 |
| all | 50 | 27.5 | 65.7 | | 100.5 | 29 |

Wall minutes. The finding's 72.0 for the Laptop (59 of 85 passes, batches 880 to 977) holds for the last 50
too: 71.3.

cloud1's one pass in this window is thin, so the older record stands beside it: the batches that ran a single
gate and came out green on cloud1, 2026-12-04 to 2026-12-08 (`factory.jsonl`, `gate_minutes`, which counts the
`npm ci` and the whole run): 10 of them, min 32.5, median 34.6, max 39.0. cloud2: 6, median 34.3. The Laptop's
same measure over its last 50 green single-gate batches: median 74.6, min 28.3, max 134.2. The desktop's
over its last 40: median 40.3, max 92.8.

The desktop's last three passes, 975, 976 and 977, took 84.6, 83.4 and 59.6 minutes, each with two or three
Builders' sessions beside; its five before them, with none or one beside, took 27.5 to 50.1.

## What ran beside the slowest ten

The ten slowest passes of the 50 are 945 (100.5 min), 970 (98.6), 972 (95.7), 953 (90.6), 967 (86.1), 931
(85.7), 975 (84.6), 936 (83.8), 942 (83.5) and 976 (83.4): eight on the Laptop, two on the desktop. No batch of
another rig gated on the same host during any of the ten (13 spell-forge batches ran since 2026-12-08, none
overlapping a lampas pass on its host). What ran beside them were Builders' sessions:

| Batch | Host | Pass (min) | Sessions beside | What they were |
|-|-|-|-|-|
| 945 | laptop | 100.5 | 2 | mw-fnvjof.17.418 (a lampas feature), mw-u2w5klk.175 (a Septuagint model Story) |
| 970 | laptop | 98.6 | 3 | mw-u2w5klk.209, .210, .211 (Septuagint model Stories, Jeremiah batches 2 to 4) |
| 972 | laptop | 95.7 | 2 | mw-fnvjof.17.436, .438 (two lampas bugs) |
| 953 | laptop | 90.6 | 2 | mw-u2w5klk.182 (Septuagint model Story), .788 (a fold bug) |
| 967 | laptop | 86.1 | 3 | mw-fnvjof.17.435, mw-u2w5klk.208, .802 |
| 931 | laptop | 85.7 | 4 | mw-u2w5klk.155, .706, .719, .349.241 |
| 975 | desktop | 84.6 | 2 | the Septuagint model Stories .217 and .213 |
| 936 | laptop | 83.8 | 5 | mw-u2w5klk.160, .161, .717, .720, .349.242 |
| 942 | laptop | 83.5 | 2 | mw-u2w5klk.169, .171 (Septuagint model Stories) |
| 976 | desktop | 83.4 | 3 | mw-u2w5klk.213, .217, mw-gq6.1966 |

Across the ten there were 28 sessions beside (2.8 a pass, 5 at the most, in batch 936), 23 of them Septuagint
(`mw-u2w5klk`) Stories, which run the lampas gate's data part or shards of vitest themselves. Weighted by the
minutes each overlapped the pass, 1.9 to 4.2 were open at a time (2.4 on average).

On the Laptop's 41 passes, by how many sessions were open beside it on average:

| beside | passes | min | median | max |
|-|-|-|-|-|
| none | 8 | 36.8 | 48.2 | 76.3 |
| under 1.5 | 14 | 50.7 | 68.9 | 82.0 |
| 1.5 to 3 | 13 | 29.8 | 77.2 | 100.5 |
| 3 or more | 6 | 41.3 | 77.7 | 85.7 |

Two readings, and one caution.

1. A Laptop pass with no Builder beside it takes a median 48 minutes, and the quietest ten take 46. cloud1
   took 32 to 35 for the same tests. The Laptop is slower alone.
2. Any Builder beside adds 20 to 30 minutes to the median (48 to 69 to 77), and the correlation of a pass's
   length with the sessions beside it is 0.46.
3. The caution: a session being open is not the load it makes, and it runs the other way too. A Builder whose
   gate waits for the slot behind a long batch stays open for as long as the batch runs (the sessions
   mw-u2w5klk.210 and .211 beside batch 970 each report 97 minutes of gate time, most of it a wait), so a long
   pass collects sessions. The table says how many were there, not how much they ran.

## The sweep: the other rigs

`runs/batch/<rig>/*/gate.log` and `factory.jsonl`, by host, over each rig's last 50 batches that ran one gate
and came out green (`gate_minutes`, wall minutes):

| Rig | Host | batches | min | median | max |
|-|-|-|-|-|-|
| lampas | laptop | 50 | 28.3 | 74.6 | 134.2 |
| lampas | desktop | 40 | 26.3 | 40.3 | 92.8 |
| lampas | cloud1 | 10 | 32.5 | 34.6 | 39.0 |
| lampas | cloud2 | 6 | 30.6 | 34.3 | 39.7 |
| spell-forge | laptop | 50 | 1.4 | 7.4 | 97.0 |
| spell-forge | desktop | 13 | 2.7 | 3.7 | 8.0 |
| spell-forge | cloud1 | 10 | 2.6 | 4.3 | 5.6 |
| spell-forge | cloud2 | 2 | 3.2 | 4.5 | 5.8 |
| spell-forge | yoga | 4 | 6.5 | 8.9 | 9.3 |
| leaderboard | laptop | 29 | 0.2 | 0.3 | 20.2 |

(The cloud hosts of the boost, `cloud3` to `cloud18`, each landed one to five lampas batches of 29 to 43
minutes; they are not listed.) The fault is not lampas's alone: spell-forge's gate is also the same on a
cloud host as on the desktop (3.7 to 4.5 minutes) and about twice as long, at the median, on the Laptop (7.4),
with one pass at 97. leaderboard runs only on the Laptop. The Laptop is the slow host for every rig that
has been measured on more than one.

## Why the Laptop gets them

`BatchLandings.freeHost` (`application/batchelsewhere.go:197`) is asked only when the home is busy
(`homeBusy`: its load at its cores, its gate lock held, or gates queued for it); it keeps the rooms of the
rig's `data_hosts` (`onDataHosts`, `:218`) and takes the one with the lowest load for its cores
(`freestHost`, `:240`). The Laptop is lampas's home, so a batch is landed on it whenever the home is not busy,
and handed on only when it is. And `rigs/lampas.toml` names `data_hosts = ["laptop", "desktop"]`, set by
mw-gq6.1909 (2026-12-08; the last cloud batch, 921, finished at 15:21Z that day): the cloud hosts held none of the rig's data
and the batches there failed on it (batches 914, 917 and 921 were held, the last two on the TVTMS file). So
since 2026-12-08 the only host a handed-on lampas batch can go to is the desktop, a host of 8 cores and about 11
GB where two or three Builders' sessions put it past 80 minutes (batches 975 and 976).

That is why the cloud hosts' 32 minutes, true as they are, are not on offer: the placer cannot choose them,
whatever it knows of their gate time. The finding's remedy, a placer that knows how long the gate takes on
each host, would pick the desktop or the Laptop by their medians (48 and 71), each worse than a cloud host's.

What has changed since mw-gq6.1909: **`level_data` landed (mw-gq6.1957, 2026-12-12)**. The rig names
`level_data` pairs in `rigs/lampas.toml` (the Laptop's `data/lxx/morpheus/` and `data/raw/` to
`~/.lampas-lxx-sources/` on the batch's host), and `mw land` rsyncs them before the gate on any host but the
source, holding the batch as a host gap if the copy fails (`application/leveldata.go`). That is the missing
data the cloud batches failed on. No batch has landed on a cloud host since it landed, so its effect there is
not measured.

## The change

One is worth making, and it is small: **let a lampas batch be handed to a cloud host.**

`data_hosts` cannot be widened to say it, because it does two jobs: it also keeps data Stories from starting
on a host that holds no data (`application/dispatchdatahost.go`), and a cloud Builder's own data part would
fail the way the batches did. So a second, optional rig key, `batch_hosts`, names the hosts a batch may be
landed on and defaults to `data_hosts`; `onDataHosts` reads it; `rigs/lampas.toml` adds `cloud1` and `cloud2`
(the vault's file, a Mayor's edit). Only `mw land`'s handing-on of a busy home's batch reads it, so nothing
else changes: the home still lands its own batch when it is not busy, and every host that is not named keeps
what it has.

What it buys: a batch handed on while the Laptop is busy lands in about 34 minutes (cloud1's median) in place of
the desktop's up-to-84. Of the 50 passes, 9 were handed to or run on another host than the Laptop (8 desktop,
1 cloud1); the three with two or three Builders beside took 60 to 85 minutes, against 34 on cloud1. It also leaves the
home's and the desktop's gate lock for the Builders' own gates.

What it costs: an rsync of `data/raw` and the Morpheus cache to the cloud host before the first gate
(the size is not measured: `data/raw` and `data/lxx/morpheus` read as 0 in the Laptop's checkout this
worktree can see, and I could not reach the Laptop), and the risk the batches of 2026-12-08 ran into: a test that
needs data `level_data` does not bring. Three of the nine last cloud batches were held on it. The first
cloud batch after the change is the proof, and the story below holds it to that.

**Not worth it:**

- A placer that weighs each host's recent gate time (the finding's remedy). With `data_hosts` as it is, the
  only choice it has is the desktop against the Laptop, and the desktop is the worse of the two when
  Builders are beside it. Its medians would also be read from passes it had caused: a host handed
  more batches is a host with more beside it. Size L for nothing the change above does not give.
- Sharding the batch gate's vitest shards in parallel: weighed in `docs/part-check-vs-batch-gate.md` (a),
  and it holds the host's cores for the pass.
- Keeping Builders off the host a batch gates on: the sessions beside are the Stories' own and most of them
  wait. It would stop dispatch, not speed the gate, and the quietest Laptop passes still took 48 minutes.

**Build story (the Mayor files it):**

- Title: a lampas batch may be landed on a cloud host: `batch_hosts`, defaulting to `data_hosts`.
  Acceptance: `go test ./application -run TestOnDataHostsReadsBatchHosts` passes (a rig that names
  `batch_hosts` has its busy home's batch offered to those hosts; one that names only `data_hosts` as before;
  one that names neither, every room); `go test ./infrastructure/vault -run TestEpicRulesReadBatchHosts` passes. After the vault adds `cloud1`, the
  first lampas batch handed to cloud1 has a `gate.log` with a complete pass under 45 minutes and lands, or the
  story names the test that failed there.
  Files: `application/batchelsewhere.go`, `domain/epicrules.go` (the rig's requirements),
  `infrastructure/vault/epicrules.go`, `features/batch_land.feature`, `docs/land-rush.md`. Size S. Path: rig
  millwright, branch main, model sonnet, effort high, formula tdd-feature, host auto.

## What was not measured

- Load. The vault holds no per-minute load of the Laptop. A session's `load_at_gate` is read once, when its gate
  begins; it was not joined to the passes, so "beside" is a count of sessions open, not of threads busy.
  The Builders' sessions were taken from the beads' `started_at` and the result's `duration_ms`; a session
  restarted by a retry may be placed early.
- What ran beside a pass that was not a Builder's: the Mayor's and the Governor's own sessions, a build, a
  deploy or the after-landing guard (`hosts/lampas-morpheus-sync.sh`). The Laptop's 8 passes with no Builder
  beside took 36.8 to 76.3 minutes, so something else sometimes runs.
- A cloud host's pass with leveled data: none has run since mw-gq6.1957 landed.
- The Laptop's data size, as above.
