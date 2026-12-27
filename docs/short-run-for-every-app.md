# The short run, app by app

Design, mw-svhwiaj.7, 2026-12-27. The code was read at 67679fe3: lines move, names stay.

In short: Postern gets the short run now, Kestrel after it. The factory itself does not: a short run would save it nothing,
but two landings in three test twice, and once is enough. Every other app keeps running everything.

## For the Governor

Postern's tests take 25 minutes a landing. I expect about 12: half its changes reach under a tenth of the tests, and four in
ten cannot change a picture, which is the slowest part. Kestrel's gain is smaller, 12 minutes to about 9, so it waits for
Postern's result. Everything will run every night, for each app that changed that day.

One caution: only one of Lampas's short landings has been checked against a whole run. It missed nothing, but one is not
enough, so Postern's first ten are checked too. Nothing is needed from you.

## 1. Each app: minutes now, short run or not

Median minutes of the rig's tests per landing (`gate_seconds` in `runs/<story>/result.json`, waits not counted), 13 to 27
December. Under about 10 minutes an app runs everything.

| Rig | Minutes | Short run | Why |
|-|-|-|-|
| lampas | 45.7 | **Yes**, since 23 December | 60 landings since the switch; the 203 before it took 80.1 |
| postern | 25.4 | **Yes**, first | 63 landings; a change reaches a median of 6% of its test files |
| millwright | 13.6 | No | 8.0 when main has not moved, 18.6 when it has: two runs. A short run saves nothing (section 5) |
| spell-forge (Kestrel) | 10.2 | **Yes**, second | 12.0 since 20 December; the gain is about a quarter |
| legend | 3.2 | No | under 10 minutes: everything, every time |
| trade-tracker | 3.1 | No | under 10 minutes |
| whisper-hid | 2.7 | No | under 10 minutes; one landing |
| voice-kit | 1.8 | No | under 10 minutes |
| night-stack | 1.2 | No | under 10 minutes |
| pwa-kit | 1.0 | No | under 10 minutes |
| sermon-index | 1.0 | No | under 10 minutes |
| cairn | 0.7 | No | under 10 minutes |
| bsv-kit | 0.6 | No | under 10 minutes |
| nac-service-media | 1.8 | No | no landing since 21 November; its 12 landings |
| leaderboard | 0.7 | No | no landing since 5 November; its last 2 |
| myshape | 0.7 | No | no landing since October; its 3 landings |
| msb-audio | 0.3 | No | no landing since October; its 2 landings |
| rotator-cuff-pt | 0.3 | No | no landing since October; its 2 landings |
| learn-kit | 0.2 | No | no landing since 2 December; its 14 landings |
| audible-kit | 0.1 | No | no landing since October; its 2 landings |
| fellowship | 0.0 | No | no landing since October; one landing |
| argus | none | No | a guest repo; mw has never landed a story in it |

To 23 December it was 74, 18, 9 and 8, as he was told. Three grew in four days unseen, so `names-slow` has `mw status` name them.

## 2. What the ten Lampas landings taught

From `metrics/factory.jsonl` and each batch's `gate.log`:

| Batch | Minutes | Test files run | |
|-|-|-|-|
| 1085 | 69.2 | 1011 of 1324 | one of its four stories touched `parseCode.ts`: 953 files alone |
| 1086 | 57.6 | 1090 of 1325 | the data layer, and the reach script itself |
| 1087 | 37.8 | 1325 of 1325 | a dependency changed |
| 1088 | 48.9 | 1326 of 1326 | one line in a file the set-up loads |
| 1089 | 7.8 | 76 of 1326 | |
| 1090 | 68.7 | 728 of 1327 | |
| 1091 | 53.8 | 764 of 1327 | `Reader.tsx`, `readAloud.ts` |
| 1092 | 21.5 | 199 of 1328 | |
| 1093 | 36.9 | 191 of 1328 | 17 minutes of it the Septuagint scripts' tests on the real data |
| 1094 | 86.1 | 1329 of 1329 | the same set-up file; needed the fixer |

Median 51 minutes, against 74 for the 19 green ones before. Of the 30 green short landings to batch 1119: under 10% of the
files, about 10 minutes; 10 to 25%, 37; over 25%, 58; everything, 61.

1. **Reach decides the gain.** Past a quarter of the files it saves little. So replay an app's old landings first.
2. **The slowest piece sets the floor.** 191 files took 37 minutes. Look for the piece that reach does not choose.
3. **One wide story makes its batch wide.** Not worth sorting for: two runs cost the host more than one.
4. **What every test stands on must be small.** That set-up file made 5 of the first 16 batches whole, and mw-svhwiaj.33 cured it.
5. **It is not proof yet.** One comparison has finished (1086: nothing missed, 58 minutes against 78). The three nightly runs
   since the switch found no unit or step test that failed twice. Encouraging, not proof: count comparisons, not landings.

## 3. Postern

A whole check on the Yoga is 23 minutes: tests 12.7, pictures 8.8, the rest 1.7. Lampas's rule, replayed over the 75 landings
on main since 13 December: 41 reach under a tenth of the files, 23 over half, 11 of those everything.

- **Pictures** (`postern-pictures`): 32 of the 75 changed nothing that can change one. This needs no other story, so it goes first.
- **Tests** (`postern-reached`): Lampas's rule, moved to pwa-kit (`kit-reached`) so that there is one copy.
- **Landing in batches** (`postern-switch`): needed. A rig split in parts that lands each story runs them all whatever line
  it names (`timedChecks`, `application/benchmarkrecord.go`), and the whole-run check of the first ten reads batches only.
  It also ends the second run of section 5. A story then waits up to 10 minutes for its batch.

Expected: a median of 12 minutes, from the replay at the Yoga's pace. 17 when pictures are needed.

## 4. Kestrel

Six minutes of tests, 5 of phone specs, one of the rest. A change reaches 18% of the files but 44% of their seconds. The
replay gives 9 minutes against 12. If its median is under 10 once Postern's ten are done, `kestrel-reached` is not built.

## 5. Millwright: test once, not twice

Go's own unit is the package, and "the packages that import what changed" is nearly all of them: `features`, the slowest,
imports everything. Of 298 landings since 13 December, 244 reach over 95% of the test time.

What costs is the second run. When main has moved (174 landings of 260) the tests run on the story's branch, which `mw check`
has passed already, and again on the merged result, which is what lands. `tested-once` drops the first. Postern pays the
same today (35 against 19), and Trade Tracker (6 against 3).

## 6. Every night, only what changed

Only Lampas has a nightly run, and it runs whether or not anything landed (`dueAt`, `application/suitenightly.go`).
`nightly-moved` makes it ask first whether main moved. Then `nightly-switch` turns it on for each app, Postern's before its
short run. About 65 minutes of tests in all, on a night when every app but Lampas changed.

## The build stories

`mw file docs/short-run-for-every-app.plan.json --parent mw-svhwiaj` files them held.

| Story | Waits for |
|-|-|
| `postern-pictures` (S), `kit-reached` (M), `nightly-moved` (M), `names-slow` (M), `tested-once` (S) | nothing |
| `postern-reached` (M) | `kit-reached` |
| `nightly-switch` (the Mayor) | `nightly-moved` |
| `postern-switch` (the Mayor) | `postern-pictures`, `postern-reached`, `nightly-switch` |
| `kestrel-reached` (M), then `kestrel-switch` (the Mayor); `lampas-on-kit` (S) | `postern-switch` |
