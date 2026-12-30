# millwright

A personal software factory: one human directs a small set of AI-occupied
seats that turn conversations into tracked work and tracked work into commits,
across several rigs and two hosts, on a tight fuel budget.

Standing up your own? Start with [Setting up a vault](docs/setting-up-a-vault.md), a step-by-step guide, and [Best practices](docs/best-practices.md), the design lessons behind it. To use another chain, or none, see [Swapping the chain](docs/swapping-the-chain.md).

<!-- toc -->

- [Quick start](#quick-start)
- [Moving a host](#moving-a-host)
  - [mw home move](#mw-home-move)
  - [The factory on one host (the desktop)](#the-factory-on-one-host-the-desktop)
- [Installing](#installing)
- [Getting started](#getting-started)
- [Layout](#layout)
- [Vocabulary](#vocabulary)
- [Running a session](#running-a-session)
- [Filing a plan](#filing-a-plan)
  - [What a rig requires of its epics](#what-a-rig-requires-of-its-epics)
- [Showing a plan filed earlier](#showing-a-plan-filed-earlier)
- [Releasing a plan filed earlier](#releasing-a-plan-filed-earlier)
- [The icebox](#the-icebox)
- [Naming why a story failed](#naming-why-a-story-failed)
- [Commenting on a bead with the clock's time](#commenting-on-a-bead-with-the-clocks-time)
- [Tables of contents](#tables-of-contents)
- [How the factory is doing](#how-the-factory-is-doing)
  - [mw report send](#mw-report-send)
- [The weekly loop's brief](#the-weekly-loops-brief)
- [The factory's investments](#the-factorys-investments)
- [Changing one key of the config file](#changing-one-key-of-the-config-file)
  - [The `[session]` table: deny rules for story sessions](#the-session-table-deny-rules-for-story-sessions)
  - [The `[closeout]` table: the open-steps guard and the criteria check](#the-closeout-table-the-open-steps-guard-and-the-criteria-check)
  - [The `[findings]` table: findings join their fold](#the-findings-table-findings-join-their-fold)
  - [The `[digest]` table: a digest he can answer](#the-digest-table-a-digest-he-can-answer)
- [Setting a story's path](#setting-a-storys-path)
- [Booting a session into a seat](#booting-a-session-into-a-seat)
- [Dispatching a story](#dispatching-a-story)
- [Closing a story out](#closing-a-story-out)
  - [Nothing here is signed by a machine](#nothing-here-is-signed-by-a-machine)
  - [Checking a branch before the session ends](#checking-a-branch-before-the-session-ends)
  - [What a session may run without asking](#what-a-session-may-run-without-asking)
  - [The bd a session runs rides out a passing fault](#the-bd-a-session-runs-rides-out-a-passing-fault)
  - [Who mw writes as](#who-mw-writes-as)
  - [What a host is told](#what-a-host-is-told)
- [Landing a rig's stories in batches](#landing-a-rigs-stories-in-batches)
- [Keeping an epic's branch level with main](#keeping-an-epics-branch-level-with-main)
- [Recovering a story after a refused landing](#recovering-a-story-after-a-refused-landing)
  - [The next attempt continues the branch (mw-1ljpo9.7)](#the-next-attempt-continues-the-branch-mw-1ljpo97)
- [Running a rig's whole suite](#running-a-rigs-whole-suite)
- [The Tester trial](#the-tester-trial)
- [Keeping two hosts level](#keeping-two-hosts-level)
- [A host that gives way to the person at its screen (mw giveway)](#a-host-that-gives-way-to-the-person-at-its-screen-mw-giveway)
- [Pausing the factory (mw pause, mw resume, mw usage)](#pausing-the-factory-mw-pause-mw-resume-mw-usage)
- [Keeping the factory's tokens](#keeping-the-factorys-tokens)
- [Linking his Google account (mw google)](#linking-his-google-account-mw-google)
  - [Finding a number in his contacts (mw contacts find)](#finding-a-number-in-his-contacts-mw-contacts-find)
  - [Reading and writing his Drive and Sheets (mw gdrive)](#reading-and-writing-his-drive-and-sheets-mw-gdrive)
  - [His YNAB targets from his Budget sheet (mw ynab, mw budget sync)](#his-ynab-targets-from-his-budget-sheet-mw-ynab-mw-budget-sync)
  - [Reading his Gmail (mw gmail)](#reading-his-gmail-mw-gmail)
- [A browser he signs into himself (mw browser)](#a-browser-he-signs-into-himself-mw-browser)
- [Cloud boxes made by demand](#cloud-boxes-made-by-demand)
- [Going easy on a metered network](#going-easy-on-a-metered-network)
- [Stamping a rig's head by hand](#stamping-a-rigs-head-by-hand)
- [The postern key](#the-postern-key)
  - [mw postern mirror](#mw-postern-mirror)
- [Grist: apps' AI work](#grist-apps-ai-work)
  - [Grist smoke: an app's grist, tested end to end](#grist-smoke-an-apps-grist-tested-end-to-end)
- [Keeping a rig's facts (mw memory)](#keeping-a-rigs-facts-mw-memory)
- [Steps for his hands](#steps-for-his-hands)
- [Ranking the Governor's To do board](#ranking-the-governors-to-do-board)
  - [Searching the To do board, closed cards too](#searching-the-to-do-board-closed-cards-too)
- [The sleep pass](#the-sleep-pass)
- [What his use shows met (`mw verify match`)](#what-his-use-shows-met-mw-verify-match)
  - [Confirming a proposal (`mw verify confirm`, `mw verify list`)](#confirming-a-proposal-mw-verify-confirm-mw-verify-list)
  - [A landing his report shows not met (`mw verify notmet`)](#a-landing-his-report-shows-not-met-mw-verify-notmet)
  - [Checking the labels of a HOW TO CHECK IT (`mw lint-checkit`)](#checking-the-labels-of-a-how-to-check-it-mw-lint-checkit)
  - [Verifying the internal landings itself (`mw needs sweep`)](#verifying-the-internal-landings-itself-mw-needs-sweep)
- [Saved prompts](#saved-prompts)
- [Making a fresh vault](#making-a-fresh-vault)
- [Joining an existing vault](#joining-an-existing-vault)
- [A member's own factory](#a-members-own-factory)
- [Running a host on a timer](#running-a-host-on-a-timer)
- [WSL host upkeep](#wsl-host-upkeep)
- [The seat's tmux server on the VPS](#the-seats-tmux-server-on-the-vps)
- [Mail](#mail)
- [Telling the Mayor's window when mail arrives](#telling-the-mayors-window-when-mail-arrives)
- [A host's health line](#a-hosts-health-line)
- [Seeing what a host is doing](#seeing-what-a-host-is-doing)
- [Briefing a seat from a bead](#briefing-a-seat-from-a-bead)
- [Finding sessions that have stopped](#finding-sessions-that-have-stopped)
- [Peeking at a running Builder](#peeking-at-a-running-builder)
- [The common-errors register (mw errors)](#the-common-errors-register-mw-errors)
- [Closing what is plainly finished](#closing-what-is-plainly-finished)
- [Asking a seat how full its session is](#asking-a-seat-how-full-its-session-is)
  - [Watching every seat's context](#watching-every-seats-context)
- [Starting a seat's next session](#starting-a-seats-next-session)
- [What a seat reads at boot](#what-a-seat-reads-at-boot)
- [Closing a finished session's window](#closing-a-finished-sessions-window)
- [Switching the Mayor's model in a talk](#switching-the-mayors-model-in-a-talk)
- [Waiting for the Governor's next turn in a talk](#waiting-for-the-governors-next-turn-in-a-talk)
- [When the Governor is in Ideas only](#when-the-governor-is-in-ideas-only)
- [Answering the Governor in a talk](#answering-the-governor-in-a-talk)
- [Calling the Governor back](#calling-the-governor-back)
- [The Talk line and the Deputy](#the-talk-line-and-the-deputy)
- [Waking the Millhand](#waking-the-millhand)
  - [The routine timer's check: `mw millhand tick`](#the-routine-timers-check-mw-millhand-tick)
  - [Waking the Millhand by timer](#waking-the-millhand-by-timer)
- [Watching a host from one that can lose its network](#watching-a-host-from-one-that-can-lose-its-network)
- [mw host sweep](#mw-host-sweep)
- [mw host tidy](#mw-host-tidy)
- [mw doctor](#mw-doctor)
- [Heavy work on a small host](#heavy-work-on-a-small-host)
- [The Path](#the-path)
- [Credits](#credits)
  - [Ideas](#ideas)
  - [Tools millwright runs](#tools-millwright-runs)
  - [Go libraries](#go-libraries)
  - [Outside services and networks](#outside-services-and-networks)
  - [The version a landing raises](#the-version-a-landing-raises)
  - [Merging append-mostly docs by union](#merging-append-mostly-docs-by-union)
  - [Regenerating generated files after a conflict](#regenerating-generated-files-after-a-conflict)
  - [The changelog a landing writes](#the-changelog-a-landing-writes)
- [Licence](#licence)

<!-- /toc -->

## Quick start

One line installs everything this needs and builds `mw`, on Debian or Ubuntu
(WSL Ubuntu included), as your own user:

```sh
url=https://raw.githubusercontent.com/Jonathan-A-White/millwright/main/scripts/install.sh
curl -fsSL "$url" | sh
```

Piping a script straight into a shell is worth a second thought. Download it and
read it first if you'd rather, then run it the same way:

```sh
curl -fsSL "$url" -o install.sh
less install.sh && sh install.sh
```

It never handles a secret, and ends by printing the hand steps that are still
yours, each with its command and a check:

- **`[claude]`** install the harness and log in to it
  install: `curl -fsSL https://claude.ai/install.sh | bash` · log in: `claude auth login` · check: `claude auth status`
- **`[github]`** GitHub credentials, for a private vault (or a deploy key on the
  vault's repo, cloned over ssh)
  run: `gh auth login && gh auth setup-git` · check: `gh auth status`
- **`[git-identity]`** tell git who you are
  run: `git config --global user.name "Your Name" && git config --global user.email "you@example.com"` · check: `git config --global user.name && git config --global user.email`
- **`[mw-init]`** set `mw` up on this host — see below
  run: `mw init` · check: `test -f ~/.config/mw/config.toml && echo ok`

Then `mw init --vault <dir> --prefix <prefix>` for a factory of your own, or `mw
init --join <git-url> --vault <dir>` to bring this host onto one that already
exists (*Making a fresh vault* and *Joining an existing vault*, below).

Next, `scripts/install-units.sh` puts this host's timers where systemd finds
them (*Running a host on a timer*, below). Which ones a host wants depends on
what it does here:

- every host wants `mw-doctor` and `mw-host-sweep` (a Boost too: its bootstrap
  arms them beside `mw-dispatch`);
- a host that runs Builders wants `mw-dispatch`;
- the Mayor's home wants `mw-mail-notify` and `mw-health`;
- a host with a Millhand wants the two Millhand timers, `mw-millhand-tick` and
  `mw-millhand-review`.

`sh scripts/install-units.sh --enable <name>...` links and arms them; run it
with no name to see what is installed and active already.

Last, `mw seat up mayor` starts the Mayor's session, primed from its charter and
its newest handoff. A fresh vault has no handoff yet, so the very first
conversation is by hand instead: open `claude` in the vault, point it at
`seats/mayor/charter.md` and `seats/mayor/vision.md`, and talk — it ends by
writing the first handoff. Every session after that starts with `mw seat up
mayor`.

## Moving a host

Moving a seat's home — the Mayor's, say — to a new host:

1. **Join** on the new box first, so the seat has somewhere to land before it
   leaves the old one: `mw init --join <git-url> --vault <dir> --host <name>`,
   then `scripts/install-units.sh` there for whichever timers it now wants.
2. **Turn the old host's timers off first** — whichever it ran for the seat
   that is moving (`mw-mail-notify` and `mw-health` for the Mayor's home, the
   two Millhand timers for a Millhand): `systemctl --user disable --now
   <unit>.timer` for each. Two hosts must never run the same seat's timers at
   once.
3. **Move the designated-migrator note**, if the old host held it: the line in
   the vault's `CLAUDE.md` naming which one host runs `bd migrate` — every
   other clone stays on `bd bootstrap`, never `bd migrate`, forever.

Which host is home is recorded in the vault: a tracked file, `home`, of one line
(the home host's name, `desktop` or `laptop`, then the UTC time and actor of the
last change). `mw home` prints the home, this host and whether this host is home;
`mw home --check` says nothing and leaves with 0 when it is, 1 when it is not
(then it prints the home's name alone on stdout, one line, for a caller that
must know where to go; the explanation goes to stderr) and 2 when it cannot
tell (no file, or one that is not understood: the caller decides what that
means). `mw home move <host>` writes it (below). See
`features/home.feature`.

### mw home move

```sh
mw home move laptop --dry-run       # on the Laptop: six steps and their ways back, none run
mw home move laptop --old-home-dead # on the Laptop: make it home, the desktop being dead
mw home move laptop --planned       # on the Laptop: make it home, both hosts up, the desktop flushes first
```

Run **on the host that becomes home**, by the Governor, never by the factory on its
own. It asks whether the old home answers ssh (its `[hands_hosts]` line, 10 s): if it
does, it stops (`old home is up: use --planned`); if it does not, it goes on only with
`--old-home-dead`. With `--planned` (both hosts up) a step follows: over ssh the old home's
Mayor is mailed `Hand off now` and waited for, up to 15 minutes (a Mayor is never killed;
if it does not go, the move stops with this host untouched), a final `mw sync` runs there,
its `postern-backend` stops and a final `mw postern mirror` copies its data here, and its
`dolt-beads` stops: nothing is lost, and the Mayor mail says `planned move`. Then, each step printed with its way back:
beads cloned from GitHub's `refs/dolt/data` (the embedded database is set aside in a
dated directory, never deleted; the `dolt-beads` unit is started if the host has one);
the vault's `home` file written, committed and pushed (the fence: an old home that
comes back stays quiet); the `postern-backend` unit started and its `/healthz` awaited
(never `mw postern serve` here: it writes `POSTERN_ISSUER_KEY` back); mail to the Mayor
and the vault's `bin/mayor-up`; and, last, the age of GitHub's backup and of the
Postern data, which is what the dead home took with it. A step that fails stops the
move and prints the ways back of what was done, last first. A move takes a minute or
so: run it in tmux, since a dropped ssh session kills it silently. `postern_data` (the
backend's data directory) is needed; `postern_local_url` (or `$MW_POSTERN_LOCAL_URL`)
says where this host's backend answers when that is not `http://<host>.mw:8787`. The
design, every step's way back and what was and was not checked is `docs/home-move.md`;
the tests are `application/homemove_test.go` and `cmd/mw/homemove_test.go`.

What this does **not** move: any other timer the old host still runs (a
dispatcher's, another seat's), any rig only it has checked out, and anything
else it serves that millwright did not start. Those stay exactly where they
are; only the seat crosses over.

`mw` is the factory's command line. Today it knows its own version, files the
Mayor's plans with `mw file`, shows a filed plan with `mw show`, releases the ones
approved later with `mw release`, reads and writes stories through beads, runs
sessions in tmux, keeps the two hosts level with `mw sync`, starts a fresh
Builder session for each ready story with `mw dispatch`, and closes each
finished story out with `mw next` — which lands it, ledgers what it burned,
closes it and dispatches whatever is ready next. Five commands only look:
`mw show` prints a filed plan's tree, `mw check` runs a story's pre-landing
checks on its branch, `mw status` reports what a host is doing, `mw brief`
prints the live children of a bead for a seat to boot from, and `mw sweep`
marks the claimed stories whose session has gone or gone quiet.

### The factory on one host (the desktop)

The factory has one home, the desktop: the Mayor, the one beads database, the
mail notifier and the postern backend all live there, always on. The database
runs as a Dolt server (`dolt sql-server` on the desktop), so every host's `bd`
writes the same rows and a claim is atomic across hosts; GitHub stops being how
the hosts see each other's beads and becomes a backup of them, pushed on a
timer. Since 2026-09-30 the home host serves the vault's beads through a Dolt SQL server (`dolt-beads.service`, server mode), and `bd` on every host reads its connection from `~/.config/mw/beads.env`. The Boost host (the one that is not home) reads and writes the same beads over the network: its `~/.config/mw/config.toml` names the home in `beads_server_host` and its `beads.env` points `BEADS_DOLT_SERVER_HOST` at it. Each host's `beads_sync` says which side of that it is on:

| `beads_sync` | The host | What `mw sync` does with beads |
| --- | --- | --- |
| `remote` (default) | keeps a copy of its own | one `bd sync` every sync, carrying the notes: *Keeping two hosts level* |
| `backup` | holds the one database: the desktop | writes the notes straight into it every sync; one `bd sync` as a backup only once the last got through `beads_backup_minutes` ago (30), recorded as `host.<name>.last_backup`; GC on its usual daily cadence, whether or not the backup got through; with `[sync] beads_squash = true` only, that GC first squashes the beads history into one commit once it holds 50,000 commits and no backup has got through for a day (off by default: it erases the only copy while the backup is down) |
| `shared` | reaches the desktop's database: the Laptop on a boost | writes the notes straight into it every sync; never a `bd sync` and never a GC, which are the desktop's |

In every mode the vault half runs exactly as before, and every sync that gets
the vault level writes the note of when the host was level, with its timers'
counts — so "laptop last synced 12 min ago" still means the Laptop's timers
last got it level 12 minutes ago. A backup that fails is said on the sync's one
line (and a merge conflict or a stuck working set is marked the way any such
halt is, for `mw status` and `mw nudge` to show), but it stops nothing and takes
no note back: no host's view of the work waits on it, and the next sync tries
again. `mw status` says the mode on its `BEADS SYNC` line
— with, on the desktop, how long ago the last backup got through — and no
longer calls another host's last sync "a cycle behind" once it is read live
out of the one database; `mw nudge` keeps the other hosts' ages beside this
host's own halt rather than dropping them. Any other `beads_sync` is refused,
naming the three.

**bd's batch auto-commit (mw-gq6.508, provisional).** bd commits the beads database
after every write by default (`dolt.auto-commit: on`), about 35 KB of history a write.
In `batch` mode a write waits in the Dolt working set and `bd dolt commit` commits
everything pending in one go, which cuts the growth to about a tenth. The rule once it
is on: every host's `bd` must be in batch, because one client left on `on` commits
everyone's pending writes at its next write; and the home flushes. `mw events follow`
runs the **beads-flush** job on the home every 15 minutes (`bd dolt commit`, message
`mw flush <time>`; a clean working set is a pass), and `mw sync`'s `bd sync`, its
squash and the home move's final `bd dolt push` each flush first. The last flush is
a line in `~/.local/state/mw/beads-flush` (setting `beads_flush_file`,
`$MW_BEADS_FLUSH_FILE`). `mw doctor` watches both ends, and only once the vault's
`.beads/config.yaml` says batch: **beads-batch** is faulty on a host whose `bd`
answers anything but batch, and **beads-flush** is faulty on the home when the last
flush failed, is over 30 minutes old, or there is none on record. Neither has a cure.
Turning it on and off is the Mayor's step, in the vault, and reaches every host with
the next pull:

```sh
bd config set dolt.auto-commit batch   # on
bd config set dolt.auto-commit on      # off again
```

**The desktop**, once the Mayor has moved there (above):

1. The beads database in Dolt's server mode, listening on the desktop's
   WireGuard address (10.88.0.3), with the desktop's own `bd` pointed at it
   too: once a server holds the database, no `bd` opens it on its own.
2. `beads_sync = "backup"` in `~/.config/mw/config.toml`, and
   `beads_backup_minutes` to change the half hour.
3. `MW_MAIL_SYNC_EVERY=60` in `~/.config/mw/mail-notify.env`: a sync there is a
   few local writes, with no remote round trip unless a backup is due.
4. The postern backend's environment, `mw postern serve --env-file <file>
   --addr 10.88.0.3:8787` (*The postern key*, below), then a restart of the
   backend.

**A boost on the Laptop**, when the Governor wants more Builders at once:

1. `beads_sync = "shared"` in the Laptop's config, and bd's own
   `BEADS_DOLT_SERVER_HOST=10.88.0.3`, `BEADS_DOLT_SERVER_PORT` and
   `BEADS_DOLT_PASSWORD` in its `~/.config/mw/dispatch.env` — which every
   timer reads — and in the shell anything runs `bd` from. It keeps no beads of
   its own and never syncs them.
2. Raise its `cap`, arm `mw-dispatch`, and path stories to `host=laptop`.
3. `mw doctor beads-server` says whether it reaches the database (*mw doctor*).

To end the boost, stop the Laptop dispatching. `mw` refuses a `cap` below 1
today, so rather than a cap of 0 that is `systemctl --user disable --now
mw-dispatch.timer` there; the sessions already running finish, and whatever is
still pathed to the Laptop is re-pathed (`bd update <id> --set-metadata
host=desktop`).

**What stays on the VPS**: nginx and its TLS, the WireGuard hub, the Governor's
blog, and a watchdog. nginx proxies the postern's `/api` — and `/api/events`,
the backend's event stream, unbuffered — to the backend on the desktop,
`http://desktop.mw:8787`: `mw postern nginx --conf <site>` there, whose
`--backend` defaults to `postern_backend`. Every factory timer the VPS ran for
the Mayor is turned off by the move itself, step 2 above.

## Installing

See *Quick start*, above, for the one line. It needs apt packages (git, tmux, jq,
ripgrep, python3, curl, ca-certificates, gh, make), Go and `bd` at the versions in
`scripts/pins.env` (each checked against the sha256 its release publishes). It
clones the rig to `~/millwright` (or `$MW_HOME`; run from inside a checkout, it
uses that one), runs `make build` and links `mw` into `~/.local/bin` (or
`$MW_BIN`); Go goes to `~/.local/go`. Every step is printed first and skipped
when already done, so running it again is safe. `sh scripts/install.sh
--dry-run` prints the steps and changes nothing. It never runs `sudo`: when
packages are missing it prints the one `apt-get install` command that needs
root (with `-o DPkg::Lock::Timeout=600`, so it waits for a lock
unattended-upgrades holds) and stops before changing anything; run that with `sudo`, then run the
line again. On any other system it prints what it would need and exits
non-zero.

## Getting started

```sh
export PATH=$PATH:/usr/local/go/bin
make build
bin/mw version
make test
make lint
```

Go at the version in `scripts/pins.env`, which is the `go` line of `go.mod` and which
`make lint` holds to it. The only dependencies are [cobra](https://github.com/spf13/cobra) for
the command line and [godog](https://github.com/cucumber/godog) for the
features.

## Layout

| Directory              | What lives there                                                 |
| ---------------------- | ---------------------------------------------------------------- |
| `domain/`              | Value types — Story, Path. Pure: standard library only, no I/O.   |
| `application/`         | Use cases and the ports they reach the world through.             |
| `application/apptest/` | In-memory stand-ins for those ports, for any package's tests.     |
| `infrastructure/`      | Adapters behind those ports: beads, tmux, the harness, the disk.  |
| `cmd/mw/`              | The cobra command tree for the `mw` binary.                       |
| `features/`            | Gherkin features, run by godog from `features/features_test.go`.  |
| `docs/`                | Architecture decision records and research notes.                 |

## Vocabulary

[`CONTEXT.md`](CONTEXT.md) holds the factory's glossary, and it is law: Seat,
Session, Story, Path, Formula, Rig, Host and Fuel each mean one thing here.
Read it before naming anything. Sessions working this rig should also read
[`CLAUDE.md`](CLAUDE.md).

## Running a session

`application.Runner` is the port a session is run through: start a command in a
named session with a terminal attached, type into it, read what it has printed,
ask whether it is still running, wait for it to end. `infrastructure/tmux` is
the adapter — one tmux session per story, named after the story's id with the
punctuation tmux reads as a target replaced (`mw-gq6.4` becomes `mw-gq6_4`), so
that a person can `tmux attach -t mw-gq6_4` and watch any story being worked.
tmux is told to keep the window when the command exits, so that the exit status
and the last of the output are still there to be read afterwards. tmux does not
always record that status — pinned to one CPU it often reaps a command and never
notes how it ended — so a session whose command has ended with no status after a
few seconds is reported as `exited, status unknown`: not running, not finished,
and not a clean exit.

## Filing a plan

```sh
bin/mw file plans/0001-walking-skeleton.json            # filed, and held
bin/mw file plans/0001-walking-skeleton.json --approve  # filed and released
```

A plan is JSON: one epic with the default Path its stories inherit, and the
stories, each with its acceptance criteria, its estimate, whatever it overrides
of that Path, optionally labels, and the keys of the stories it needs done first. An epic's or a
story's `"priority"` is 0 (P0, the most urgent) to 4; absent, the tracker's default (P2) stands, and
`"priority": 0` is filed as P0. A priority outside 0..4 is refused, naming the story. `mw file` and
`mw file --check` say each story's priority (P0 to P4) so that what will be filed is read first
(mw-gq6.1321). `mw file` reads
the whole plan before it writes any of it — every story must resolve to a Path,
carry acceptance criteria, and wait only on stories the plan has, never on
itself or in a circle; a bug (a `[bug]` title or the `bug` label) must carry a
line beginning `Sweep:`, as `mw dispatch` would otherwise refuse it as `no-sweep`
(mw-gq6.447); a story of the `millwright` rig must carry a line `Expect: <metric> up`
or `down` (the metric one of `refusals`, `attempts/landing`, `bugs/landing`, `escaped bugs`,
`dispatch-to-landing`, `tokens/landing`, `$/landing`, `review queue` or `demos waiting`), or
`Expect: none, because <why>`, so that FACTORY CHANGES can judge it
(mw-2zh33g.14) — and reports every reason it will not file a plan, not
just the first. A plan that cannot be filed leaves the tracker untouched: half
a plan in the tracker looks like work somebody meant.

What is filed is an epic carrying the default Path as metadata and its success
criteria as a section of its description (where `bd lint` looks for them), and
under it the stories, in an order where none comes before what it waits on,
each with its acceptance criteria and estimate in their own fields, its Path
overrides as metadata, and what it waits on as a blocked-by dependency.

A Path's `host` names the one host that works the story. `host = "auto"` means
whichever host is under its cap and has room takes it, and the claim writes that
host's name over `auto`, so every later reader sees a concrete host.
`mw status` lists a ready `auto` story under READY on every host, as `host auto`.

`mw queue [--host h] [--rig r] [--json]` prints what a dispatch would start next: the
ready stories in the dispatch's own start order (priority, then oldest), each with its
priority, age and size, a line under one the files guard would hold, and then the next
five blocked stories with the stories each waits on. The Postern view's `hosts[].up_next`
carries the first three per host. It only reads.

The Postern view's `hosts[]` chip of a host whose give-way note stands (`mw status` says
`<host> gives way since ...`) carries `gives_way` (the reason, as `windows-unlock`) and `chip`
(`gives way (windows-unlock)`), is not `down`, and raises no "has not synced" alarm; a host
with no note, or one nobody renews, keeps its age, and `down` is set once its last sync is over
twenty minutes old.

`mw fold <rig> [--min N]` lists the rig's open and held bugs for the Mayor's weekly fold pass: grouped under
their `class:<slug>` label (`mw tester file --class`), else under the screen their title names (the words before
the first `:` after the app name, as in `Lampas Review:`) or the directory of their `files` key (`dir:<directory>`),
whichever group is larger, the largest group first, only groups of `--min`
(default 3) or more, each bug with its id and title. A bug a session is working is shown and marked `in progress:
do not fold`; a bug with a reach label shows it after its title, as `[reach likely]` (`reach` in the JSON); iced bugs
and a story that is itself a fold (its title says `<screen> fold:` after the app) are left out. It runs no model and
writes nothing. The fold rule: a folded bug's check
is copied into the fold's acceptance criteria and the bug is closed as superseded by the fold (mw-gq6.588).

`mw groom <rig> [--json]` is the Mayor's weekly grooming list for one rig, from one read of the tracker, at zero tokens:
the rig's FEATURES line (the last 7 days' landings by lane) against its `feature_share` and its `feature_floor`
against the features ready now; the fix budget, `(1 - feature_share)` of the week's non-express landings against the
fixes landed, running and ready; every open epic whose every child is closed (`done, still open`) and every epic whose
only unfinished children are demos; every held bead with live beads behind it and no `HELD:` reason (as `mw stuck`);
the open features whose root blocker is a bug, with the bug; auto-found beads (found-at-close, a Tester's, `[taste]`)
held 21 days or more, the ice candidates (each line ending `, reach <x>` when the bug has a reach label), never one
labelled `his-report` or `his-priority` or one a feature waits on;
the paced lists (`plans/*/release-order*.txt`) of the rig with nothing open or running; and the fold groups of 3 or
more, as `mw fold` makes them (one grouping: class, screen or `dir:<directory>`), but counting found-at-close beads and
`[taste]` ones as bugs too, each bug showing its `[reach <x>]` as in `mw fold`. `--json` prints the same as eight
keys (`features`, `fix_budget`,
`epics`, `held_no_reason`, `blocked_features`, `ice_candidates`, `paced_lists`, `fold_groups`). It runs no model and
writes nothing; `mw fold` keeps its groups as they were (mw-6ww.119.10.7).

`mw fold supersede <fold-id> [--dry-run]` does that closing for a fold's bugs: it reads the ids under `Folded bugs`
in the fold's description and, for each, leaves it alone and says so when a session works it (`in progress`), when
it is already closed, or when its id is not in the fold's acceptance criteria; for the rest, each open story that
waits on the bug now waits on the fold (a bug of the same fold: nothing; a bug of another fold: that fold waits on this
one; an edge the tracker would refuse as a cycle is left out and said), an open one held while it is moved, and the
bug is closed as superseded by the fold (its wait on the fold, if any, removed first). One line per bug.
`--dry-run` writes nothing and prints the same plan (mw-gq6.606).
It reads the fold and its bugs by id and, of the rest, only the stories not closed, never every bead, which timed out
on a loaded host (mw-gq6.2261).

A host has **room** for a story of any host, `auto` or named, only while its
1-minute load average is under `room_load_per_core` of a core each (default 1.0,
so under its core count) and at least `room_min_free_mb` of memory is available
(default 2048, from `MemAvailable` in `/proc/meminfo`); both are in the config
file's `[dispatch]` table. A WSL host also needs `min_drive_free_gb` (default 15,
`0` turns it off) free on the Windows drive holding its vhdx, read from the report
the Windows task writes into WSL (`~/.local/state/mw/windows-drive-free`). A host
whose kernel says it is WSL (`/proc/version`) and has no current report starts nothing,
and says so under DAMPERS: the desktop filled its D: that way (mw-gq6.1527);
`mw host wsl-flag --install-line` prints the line that installs the task, and
`min_drive_free_gb = 0` turns this off too. Every host, WSL or not, also needs `min_root_free_gb` (default 15, `0` turns it off) free on its own root filesystem (`statfs /`): once a WSL disk is shrunk to fit its drive, or on a cloud box, the root is the real limit (mw-6ww.185.6); a root that cannot be read holds nothing back, and a `[[dispatch.windows]]` entry may carry the key. Under `stop_free_gb` (default 5, `0` is off) free on the root, or on a WSL host the Windows drive, the dispatch tick freezes every Builder where it stands, frees space and starts nothing until it is back over the floor plus 5 GB (the disk guard, mw-6ww.185.7; docs/dispatch-gates.md, docs/give-way.md). `mw status` names a refusal for the drive or the root under DAMPERS, with the free space and the floor, and
`mw doctor wsl-drive-free` warns, 'low, not yet refusing', under `drive_warn_gb` (default 30, `0` is off). A host can also decline rigs: `skip_rigs = ["millwright"]` in the same table leaves that rig's `host=auto` stories to the other hosts (gate `skip-rigs`, docs/dispatch-gates.md), taking one itself once none has in `skip_rigs_wait_min` minutes (default 20); a story pathed to the host by name is still taken. The cap on sessions is still the ceiling: room only holds
back a story the cap would have let through, which stays ready and claimed by
nobody. A load or memory that cannot be read holds nothing back. A host that loses
its room, and one that has it back, are each one `job` event (`dispatch-room@<host>`,
running to failed, running to done), not one per tick; `mw status` prints
`host: N of cap M` and, while the host has no room, a `held back, no room:` line
for each reason.

A batch's one fixer (below) is a Builder session too, and needs the same room. A
batch that finds none does not give up at the first look (mw-gq6.2136): it asks
again every minute, for at most `batch_fixer_room_wait_minutes` of the
`[dispatch]` table (default 20; `0` looks once), with the rig's merge slot shared
meanwhile as it is while the fixer works, and starts the fixer at the first look
that finds room. A disk under its floor is refused at once, and a host that gives
way or that the harness holds ends the wait. Still no room at the limit, the batch
is held with its stories queued, and the line says how long it waited.

**Grist comes first in the caps.** A tutor's answer is the Governor, or his child,
waiting with the app open; a Builder story can wait minutes. On the host where the
mill runs, while grist is in use (a grind running, or one answered within
`grist_recent_s`, default 600) the host starts no more stories than `grist_cap`
(default: its cap less 2, never under 1), and a pass that is held says "while a
tutor is in use (grist first)". If the median of a kind's last 5 answers, queue wait
plus run (`queued_s` + `run_s` in each run's `timing.json`), passes `grist_slow_factor`
(default 1.5) times that kind's par (its median over its last 50; over all grist's when
the kind has fewer than 10), the host starts none until they recover, and that
reason ("slow grist: tutor-turn 30 s, par 10 s") is the room event's. Only grist
within the recent window is judged, so a block clears by itself. Stories already running
are never stopped, a forwarded photo is not a tutor, and a grind never waits for a
Builder slot. The three settings are in the `[dispatch]` table with the room limits.
`mw status` adds `grist: active (3 in 10 min), median 14 s (par 11 s)` (`slow` or
`quiet` otherwise) and, while the cap is lowered, `grist first: N stories at most`.

Every close-out that ran the rig's tests is a **benchmark**: `mw next` adds to the
story's `result.json` in the vault `gate_seconds`, and the host's `load_at_gate`,
`cores`, `mem_free_mb`, `running_count` (stories running then) and
`swap_in_per_s`/`swap_out_per_s` (vmstat's si and so, KB a second, sampled for half
a second at the gate's start). A landed story also gets `actual_s` (dispatch to
landing) and a **par**, `par_s`: the median `actual_s` of the last 20 landings of its
kind (rig, bug or not, model), or of its rig, or of all when fewer than 5 are of the
kind. `mw status` has a BENCHMARKS section built from every host's records: each
rig's usual gate time on a host against its latest, landings per hour and par-hours
per hour at each running count (the knee, where more stories at once stop landing
more), and each kind's par error, flagged with the change it suggests when the median
passes 30% once it has `par_min` measured landings (fewer are no evidence). A tests-fail whose output names a timeout while the host was at or above
its core count is refused as `timeout under load`. The windows and thresholds are the
config file's `[benchmark]` table: `usual_gates`, `par_window`, `par_min`,
`calibration_window`, `error_flag_percent`, `over_par_factor`.

`mw status` prints a DAMPERS section when an alarm trips, one line each naming up to five
beads (then `+N`) and its principle in a word: WIP (more than 10 ready P1 stories, more
than one Tester story running on a rig; `mw dispatch` also enforces this one, holding a
ready Tester with `waiting: <rig> already runs N Tester stories (testers_per_rig N)` while
its rig runs that many on any host, and `mw status` shows the same line under it in READY), ageing (a P1 untouched 5 days, a demo waiting
over 7 days, a grilling open over 7 days with no card), review (his open cards, open
demos and unrun hands steps over 8). The limits are the config file's `[dampers]` table:
`ready_p1`, `p1_untouched_days`, `demo_waiting_days`, `grilling_days`, `testers_per_rig`,
`review_queue`, `needs_you`, `ready_fixes_per_rig`. `mw doctor` repeats the counts on one `dampers:` line.

Two alarms judge the stories ready below P1 a rig at a time, in the lanes the feature share uses
(a feature, or a story a feature waits on, against a fix). `feature floor: <rig>: 4 features ready,
floor 5: carve or release before a fix` rings for a rig whose file keeps a `feature_floor` and has
fewer ready features than it (`mw nudge` says it too, as the clause `floor:<rig>`); `fix queue:
<rig>: 49 fixes ready, limit 10: release none; fold or ice` rings for a rig with more ready fixes
than `ready_fixes_per_rig` (default 10).

His badge's number has an alarm of its own (mw-27f7myz.4). Each time `mw postern view` writes the
view it also writes, atomically, `needs-counts.json` in the same directory: for the needs waiting on
`you` and not folded (the badge's rule) and for those on `mayor`, the total and the count by kind,
and `written_at`; no bead id, title or text. The view is sealed to his key, so this is what `mw status`
can read. Over `needs_you` in `[dampers]` (default 25), DAMPERS prints `needs you · his line is N: a
verify, b stale, c release, d demos, e questions, f hands (limit 25)`; a file older than 30 minutes
prints `needs you · count is stale (written <time>)` instead of a number, and a missing file prints
nothing. `mw stuck --dampers` lists it like the other alarms.

The review limit holds for questions too (mw-t5shinh.26). While his review queue is over
`review_queue`, `mw postern send --class decision-needed --bead <id>` sends no card: it writes
the question, every `--option` and the `--recommend` on the bead as a comment opening
`QUESTION for Monday:`, prints one line naming the bead, the queue and the limit, and exits 0.
`--why-now "<reason>"` sends the card anyway and writes a comment opening `SENT OVER THE LIMIT:`
that quotes the reason (an empty reason is refused). At or under the limit nothing changes.
Monday's `mw digest send` (and its `--dry-run`) lists under "Questions held for Monday" every
open bead whose newest `QUESTION for Monday:` comment has no later `ANSWER`, no card sent and no
`WITHDRAWN QUESTION for Monday: <why>`, one line each: the bead id and the question. A question
that events have settled is withdrawn with
`mw note <bead> "WITHDRAWN QUESTION for Monday: <why>"`; with no reason it withdraws nothing.
Demos and hands steps keep their own rules (one demo card a rig a week; no new hands step while
the queue is 20 or more). Only `mw postern send` holds: the digest's own card, `mw hands` and the
grilling paths send through `PosternSend` directly and are not held.

Every story is filed **held** — beads' `deferred` status — so that nothing can
be dispatched from a plan nobody has approved. `mw file` prints the tree it
filed, with each story's Path and what it waits on, and then asks. `--approve`
answers yes without asking; at a terminal, only a plain `y` or `yes` is a yes;
with nobody there, the plan stays held. Releasing sets every story back to open,
and beads then keeps back the ones still waiting on another, so the stories that
wait on nothing are exactly what a dispatcher can take. See
`features/file_plan.feature`.

### What a rig requires of its epics

A rig can ask more of its epics than the plan format does. Put a file in the
vault, `rigs/<rig>.toml`, and both hosts read it alike (it travels with the
vault's own sync, and nothing is rebuilt to change it):

```toml
epic_sections          = ["Demo"]   # headings the epic's description must contain
epic_last_story_labels = ["demo"]   # labels a story must carry that waits on every other story
```

Both keys are optional lists, and a rig with neither (or no file) is not
checked; millwright sets none. A section is matched as a markdown heading or as
a line starting `<Name>:`, ignoring case. A last story is a story carrying the
label that waits, directly or through others, on every other story of the epic;
in a plan, a story takes `"labels": ["demo"]`. `mw file` refuses a plan that
lacks any of them, naming each, and writes nothing. `mw status` lists every
open epic of such a rig that lacks one under EPICS MISSING REQUIREMENTS, which
reports an existing epic and never blocks it. Nothing here is loaded into any
seat's boot.

There is no off switch. Only the Governor's word waives one, once for each name,
with the words he said (names are case-sensitive, so `Demo` is the section and
`demo` the label):

```sh
bin/mw file plan.json --waive Demo --waive demo --because "no demo, it is a rename"
```

`--waive` without `--because` is refused, and so is naming something the rig does
not require. The epic gets an `epic-waiver:section:<name>` or `epic-waiver:story:<name>` label for each name and a
comment quoting his words, and `mw status` lists it under EPICS WAIVED, never as
missing. See `features/epic_requirements.feature` and
`features/status_epic_requirements.feature`.

## Showing a plan filed earlier

```sh
bin/mw show mw-gq6      # print the epic's tree, and stop
```

The Governor approves a plan from a phone, later, and has to see what he is
approving before he says yes. `mw show <epic-id>` reads the epic back out of the
tracker and prints exactly the tree `mw release` prints, and then stops: it
writes nothing, so every held story is as held after it as before. There is no
`--dry-run` on `mw release`; this is the one command for looking.

An id the tracker has no epic under, or that names a bead that is not an epic (a
story, say), is a plain refusal. An epic filed *under* the epic is not a story:
the tree names it as an epic, with its state, and leaves its own stories to
`mw show` of its id — and `mw release` never releases it. See
`features/show.feature`.

## Releasing a plan filed earlier

```sh
bin/mw release mw-gq6   # print the epic's tree, release what is still held
bin/mw release mw-gq6.4 # a story's id releases that one story, when it is held
```

The Governor is usually not at the machine when a plan is filed, and filing it
again would file a second copy of it, so `mw release <epic-id>` is the other
half of `mw file`: it reads the epic back out of the tracker, prints the same
tree — every story with its Path, what it *still* waits on (a story it waits on
that is already finished is no longer a wait), and what the tracker says it is —
and then releases the stories that are still held. Running it is the approval,
so nobody is asked anything.

The tree is printed as the epic was found, before anything is released, and the
line under it says what changed. Nothing but a held story is touched: one
already taken, already finished or already released is left exactly as it was,
so releasing an epic twice does no more than releasing it once. An epic the
tracker does not have is a plain refusal, and nothing is written. See
`features/release.feature`.

A long list of stories filed held, released over weeks at the epic's pace, is
`mw release-paced <list-file>` (ids one a line, in release order; `#` lines and
blank lines are left out). It un-holds the next held ones of the list unless
`mw usage show` reads over 60% of the week (`[pace] usage_line` in the config moves the 60), and never leaves more than 3 of the
list running or open (`[pace] max_at_once` in the vault's `pace.toml`, or on one host in its config with `mw config set pace.max_at_once 5`, moves the 3): an open or running one counts against the count and is left
as it is, a closed, missing, iced or Governor's-word-held one is skipped and
named, a fix that would take its rig's ready fixes past the `[dampers]`
`ready_fixes_per_rig` limit stays held and is named (`fix queue · <rig>: N of
limit L`, counting those released in the same run; mw-gq6.1874), and when it
releases none it says why (the reading, the count, or a missing or stale reading). Each story released gets a `RELEASED by mw
release-paced` comment quoting the reading and the count; `--dry-run` writes
nothing and prints what it would release. The 3 and the 60 are the
defaults (`ReleasePacedMax`, `ReleasePacedUsageLine`) of the `[pace]` keys `max_at_once` and `usage_line`. See
`application/release_test.go`.

Where `[pace]` lives: the pace is the factory's, not a host's, so it is set once in
`pace.toml` at the root of the vault (a `[pace]` table with `max_at_once = 5` and
`usage_line = 60`), and the vault reaches every host by `mw sync`. Every host reads
that file first (`config.PaceMaxAtOnceIn`, `config.PaceUsageLineIn`), so a landing on
the desktop or a cloud box releases at the same pace as one on the home. A key the file
leaves out is read from the host's own `[pace]` in `~/.config/mw/config.toml` (what
`mw config set pace.max_at_once 5` writes), then the default; a host's own key that the
vault's file says otherwise is ignored, and `mw doctor pace-source` names that host, the
key and both values, and says to delete the key from the host's config.

Nobody has to run it again by hand: `mw next` and `mw land` run the same release
for each list of the vault (`plans/<plan>/release-order*.txt` and
`plans/<plan>/*-order.txt`) that names a story they have just landed and closed
(the landed tail's step "release the paced lists"). The story no longer counts
against the 3, so the next held one of its list is released if the usage allows.
What each list did, or why it released none, is a `release-paced <list>:` note of
the landing. See `application/pacedafterlanding_test.go`.

A close that is no landing runs the same release for the story it closed: the
Governor's taps, `mw verify confirm`, `mw close-fixed`, and `mw dispatch`'s close
of a bug found fixed on main (`application/pacedclosers_test.go`).

`mw postern inbox` does the same when the Governor's word closes a story (his
"Looks good" on a demo or on the weekly digest, or his close tap), and prints what
each list did among its lines.

## The icebox

```sh
bin/mw ice mw-gq6.9 --reason "waits on the new rig"  # label icebox, P4, held, one comment
bin/mw thaw mw-gq6.9 --priority 2                    # label off, P2 (default 3), still held
```

The icebox is work not yet decided against. `mw ice` sets the label `icebox`,
priority 4 and the held status, and writes the comment `HELD: Iced: <reason>`; an
epic, a finished bead and a claimed one are refused. `mw thaw` takes the label
off, sets the priority (3 unless told) and writes `Thawed`; the bead stays held,
and `mw release` is the yes. `mw status` prints an `ICEBOX:` line (the count, the
oldest, how many were thawed in 7 days) and keeps iced beads out of its held
lists; `mw release <epic>` leaves an iced child held and names it. Postern's
`{action:'thaw'}` from the Governor's key does what `mw thaw` does. See
`application/ice_test.go`.

Work held behind an event wears the label `held-for-<id>`, the id being that of the epic
or demo whose close ends the event. `mw status` prints a HELD FOR AN EVENT section, one line
for each such label some unclosed bead carries, with the count and ids of those beads (a label
whose beads are all closed is left out), so that nothing is forgotten once the event ends. The
Governor's close of that epic or demo by postern ('close' or 'Looks good') adds "Still held for it,
to release: <ids>." to the comment and the mail. See `domain/heldfor_test.go`.

An iced bead never blocks a live one. `mw ice` moves the bead behind what waited on it:
for each live bead X that waited on the iced bead I, X drops I, takes I's open blockers
and I waits on X, and it prints each move. An X that reaches I through a closed bead
cannot be waited on (bd refuses the wait as a cycle), so it is freed of I and I is not
moved behind it; the line says so. `mw stuck` (zero tokens, exit 0) lists every held
root that live beads wait behind, over `blocks` links: an iced bead, a deferred bead
whose blockers are all closed and which has no reason (a label `grilling`,
`wayfinder:grilling`, `hitl`, `demo` or `icebox`, or a comment opening `HELD:`), and a claim whose lease ran out
over 6 hours ago; each with the count and ids of the live beads behind it. `mw status`
prints `stuck: N live beads behind M held roots: <ids>` in its DAMPERS section when N is
above 0, and the sleep pass's bundle holds `stuck.txt`, `mw stuck`'s output, so its
summary names the roots. A bead below the priority of the beads waiting on it, directly
or through live beads (the walk `mw stuck` uses), is named in DAMPERS as
`inversion: mw-a.2 P2→P1` (`mw-a.3 P3 (his)` for a his-priority bead: no raise proposed),
and the same list ends `stuck.txt`; it changes no priority. His review queue counts only beads
not closed (a card, a demo, a hands step: the steps `mw hands list` prints); an alarm that names more
beads than DAMPERS shows ends `+N (all: mw stuck --dampers)`, and `mw stuck --dampers` prints every
alarm with every bead it names, one a line. See `application/stuck_test.go` and
`application/icerewire_test.go`.

## Naming why a story failed

```sh
bin/mw cause mw-gq6.8 tooling "the gate's node was missing"
bin/mw cause mw-gq6.8 code "the retry lost the claim" --fix mw-gq6.9
```

When a story fails the Mayor names the cause, one of four classes: `code`,
`test`, `tooling` or `process`. `mw cause <id> <class> "<why>"` records it as the
story's metadata (`cause`, `cause_why` and, with `--fix <bead>`, `cause_fix`),
where causes can be counted, and as one comment beginning `CAUSE (<class>):`,
where a person reading the story finds it. Naming a cause again replaces the
class and adds a second comment. Nothing else of the story is touched: not its
status, its claim nor its attempts. A class outside the four, an empty reason,
and a story or fix the tracker does not know are refused with nothing written.

Three things nudge for it, and none blocks: a Refused or Blocked mail from `mw
next` ends with the ready line `mw cause <id> <class> "<why>"`; `mw status` lists
under **CAUSES MISSING** each story refused in the last seven days that has no
cause, a harness stop (a usage limit, an overloaded API, an expired login) not
counted as a refusal there (the section is left out when there are none); and `mw retry` of a story
with no cause prints `no cause recorded yet: mw cause ...` and retries anyway.
A harness stop gets neither the mail's line nor the retry's reminder: its
attempt is not counted. See `features/cause.feature`.

`mw cause list [--since 7d|<day>] [--rig <rig>]` names the stories behind the counts of
`mw report` and `mw loop brief`: one line for each story touched in the window that has a
cause, `id · rig · class · why · fix bead` (`-` when none), ordered by id. It reads the
stories only: no session, no tokens.

## Commenting on a bead with the clock's time

```sh
bin/mw note mw-x "VERIFIED by the Mayor, {now}: ok"
bin/mw note mw-x --file verdict.txt
```

A time typed into a bead comment by hand has been wrong more than once. `mw note
<bead> "<text>"` adds the text as a comment with every `{now}` in it replaced by
the clock's UTC time at the moment of writing, to the minute, like `2026-10-13
06:30Z`, and prints the time it used. Text with no `{now}` is written as it is,
as `bd comment` would. `--file <path>` reads the text from a file, with the same
replacement. A bead the tracker does not know, a file that cannot be read and an
empty note are refused with nothing written. See `features/note.feature`.

A comment is read by nobody while a story runs, so a note that withdraws or
changes something on a running story is `mw note <bead> --to-builder "<text>"`.
It is written as a comment that opens `NOTE TO THE BUILDER:` and, when a session
works the story, typed into that session as one line (on this host, or over ssh
on the host the story's claim names, reached as `mw pause` reaches it), asking
for a reply comment that opens `NOTE REPLY:`. A second comment on the bead
records whether it was typed. With no live session the note leads the boot of
the story's next attempt, under "Notes to you from the Mayor".

## Tables of contents

```sh
bin/mw toc check            # the tracked *.md whose table of contents is stale or missing
bin/mw toc fix docs/x.md    # write the table of contents of the docs named, or of all that need one
```

A long doc is easier to use, for a person and for an agent, with a table of contents,
and a table nobody keeps current misleads. `mw toc` keeps one between the lines
`<!-- toc -->` and `<!-- /toc -->`, each on a line of its own, built from the doc's `##`
and `###` headings (a `###` nested two spaces under its `##`) with GitHub's anchors:
lower case, punctuation dropped, spaces to hyphens, a repeated heading `-1`, `-2`. The
`#` title and headings inside fenced code are not listed. `mw toc fix` writes the table,
before the first `##` when the doc has no markers yet; run twice it changes nothing.

A doc wants a table at 4 or more `##` headings (`--min <n>` changes that); a doc that
has the markers keeps a current table whatever its count; a doc with the line
`<!-- toc: none -->` is left alone, as is every `CHANGELOG*.md`, anything under
`node_modules` and a file git does not track. With no paths, both commands take the
tracked `*.md` of the git repository at the working directory.

`mw toc check` prints `<path>: TOC stale` or `<path>: TOC missing (N ## headings)` for each
doc that needs its table, then one line, `mw toc fix <those paths>`, and exits 1; when every
doc is current it prints nothing and exits 0. The gate enforces it: `mw check` shows, and
`mw next` refuses to land, a branch that changes a `.md` whose table is stale or missing
(reason `toc-stale`, every such doc named at once), with the cure `mw toc fix <paths>`;
run it in the worktree and commit. A deleted doc, a `CHANGELOG*.md` and a doc with the
opt-out line are not asked. See `features/toc.feature`.

## How the factory is doing

```sh
bin/mw report [--since 7d|2026-10-09] [--rig lampas] [--host laptop] [--json]
bin/mw report --since mw-gq6.425|9e7d278 [--rig lampas] [--host laptop] [--json]
```

`mw report` is the factory's quality, then its speed, then its fuel, in that order
so that speed and fuel are never read alone. From the builder ledger, the stories
and the Tester's FINDINGS it sums a window, one block per rig, then per model, then
per host, in 60 columns.

QUALITY says, per block, what landed and what was refused (the refusal rate, and
the refusals by the reason in `not landed (<reason>)`), the attempts a landing took,
the refusals' causes by class (`mw cause`; `unset` is a refusal nobody named), the
`[bug]` stories filed in the window and the Tester's findings on the landed stories,
those two per landing, and the escaped bugs, printed `escaped bugs N (Tester M)`: a
bug whose description carries `Tester finding` is the Tester catching a bug on purpose, so
M of the N are the Tester's, and the bound below and MODELS count the rest. An escaped bug is a `[bug]` story filed
on a landing's day or in the 14 days after it, on the landing's rig, whose title or
description names the landing's story id (`after mw-x landed`, `since mw-x`; `mw-x.1`
does not name `mw-x`). It is counted in the window it was filed in, once, under the
rig, host and model of the newest landing it names.

A bug filed from a closing comment carries the labels `origin:<made|missed|old>` and
`reach:<seen|likely|edge|none>`, and a bug with an origin label is judged by it alone:
`made` and `missed` are escaped bugs, and `old` (an older fault, only seen after the
landing) is neither an escaped bug nor a sweep find. A bug with no origin label, as
those the Governor or the Mayor file, is a sweep find when the head of its description
says `closing comment`, `sweep`, `LEFT BY`, `left undone`, `Seen but NOT fixed` or
`TO FILE` (and it is no `Tester finding` and no bug `mw next landed ...` filed);
otherwise it is an escaped bug, counted as `unclassed`. Under the escaped bugs QUALITY
prints `made N · missed N · old N · unclassed N`, the escaped bugs being made + missed
+ unclassed, and `seen or likely N`, the made and missed ones whose reach label says
`seen` or `likely`; `sweep finds N` follows. `--json` has them as `escaped_made`,
`escaped_missed`, `escaped_old`, `escaped_unclassed` and `escaped_seen_or_likely`.
Known limit: a `missed` bug names the landing it was found in, which may not be the fix
that missed it.

QUALITY ends with the INVESTMENTS line, for the whole factory (or what `--rig` and
`--host` narrow it to): the landings whose story carries the label `investment` or is
a child of the friction register (`mw-gq6`), each counted once, over
all the landings, beside the window before, with its arrow, and the target,
`INVESTMENTS 3/9 (33%) ↑, before 1/4 (25%), target 33%`. When a friction register
story landed, a line under it says how many the loop picked (the label) and how many are
friction register stories, and `--json` carries `invest_share.picked` beside `invested`. The target is `[factory]
invest_share` of the config, a fraction (`mw config set factory.invest_share 0.2`),
0.33 when unset. A share under half the target or over double it adds a line
saying so (`under half the 33% target`) and is cheap win R7. `--json` has it under
`invest_share`, in percent like the refusal rate. The target has bounds, also in the
`[factory]` table of the config, as fractions with min below max:
`invest_share_min` (0.10) and `invest_share_max` (0.33).
`mw config set factory.invest_share` refuses a number outside them, naming both. Under
the INVESTMENTS line the report says which bound the week calls for and why, or nothing:
`bound: up to 33% allowed (quality falling: escaped bugs a landing, seen or likely or unclassed, 0.18 -> 0.57)` when
escaped bugs a landing or the refusal rate are up on the window before (quality wins when both hold). The escaped bugs
a landing are those seen or likely (`made` and `missed`) or `unclassed`, less the Tester's, over the window's landings,
to two places, and are not compared when either window landed nothing; a bug met only by a rare path, one of no
effect and one with an origin and no reach label are left out. The report also says
`bound: down to 10% asked (an app starving: lampas has a ready P1 untouched 24 h)` when a
rig has a ready P1 story unclaimed and filed over 24 hours ago, or `(an app starving:
lampas landings 9 -> 6)` when a rig's landings fell by a third or more. `--json` has them
as `min`, `max` (percent), `bound` (`max` or `min`) and `reason`. Every ratio the report prints
reads 0 over nothing rather than failing.

SPEED is read from the close-outs' benchmarks: `par x1.1 median, x2.5 p90` is the
median and p90 (nearest rank) of actual over par across the block's landings, 1 at
par; `dispatch to landing` the median wall time; and under a rig each host's, under
a host each rig's, `gate usual 5m10s, latest 9m02s` (as in `mw status`). A block
with no landing that was held to a par says `no par yet`.

FUEL is per landing: `tokens/landing` from the ledger rows' tokens and `$/landing`
from `total_cost_usd` in the result files of each attempt, a story landed on its
second attempt summing both. A landing with no figure is left out of the mean, and a
block with none says `no fuel figures yet`.

Every number is set against the window of the same length before it, with an arrow:
`↔` within a 5% band, otherwise `↑` or `↓`, and for a measure with a good side the
words `better` or `worse` (`refused 1 (10% ↓ better)`; a landed count that held is
`landed 12 ↔`). A block that nothing happened in before has no arrows. The text puts
an arrow on the headline numbers; `--json` carries them all, as `arrows.<measure>`
with `previous`, `arrow` and `verdict`, beside the previous window's figures
(`previous`, `speed_previous`, `fuel_previous`).

After FUEL comes MODELS, the models side by side, a column each: opus and sonnet
always, haiku and fable once a story was landed or refused on them in the window. Each
column counts the stories the model landed (a story once), the share of them landed on
the first attempt, the refusals, the landed stories that were retried, the tokens and
dollars per landed story (every attempt summed) and the escaped bugs per landed story
(`escaped/landing (not Tester)`, the Tester's findings left out), each bug against the model that landed the story it names. A row counts under the
model its ledger row says ran it, so a story moved from sonnet to opus keeps its
sonnet refusals under sonnet. Then `by kind` gives each rig and bug or feature what
each model landed and its first-try share. A model with nothing to measure a number by
shows `-`, not 0. `--json` has it all under `model_compare` (`models`, `kinds`).

HIS TIME, between MODELS and FACTORY CHANGES, is his review queue (the open cards, open
demos and unrun hands steps `mw status` DAMPERS counts, against its limit) and the demos
waiting the DAMPERS number of days or more, for the whole factory (a report narrowed with
`--rig` or `--host`, or `--since` a landing, leaves it out); `--json` has it under
`his_time`. They are counts at a moment, so `mw report send` keeps them in each day's
snapshot in `metrics/factory.jsonl` (`review_queue`, `demos_waiting`), and a story with
`Expect: review queue down` or `Expect: demos waiting down` is judged under FACTORY CHANGES
on the mean of the snapshots kept in the 14 days before its landing day against the mean
of those in the 14 days after it; with none on a side it says `no data`.

CHEAP WINS ends the report: at most three one-line suggestions, each naming its rig,
host, kind or story and what to try, chosen by fixed rules in this order (quality
first), the first three that hold being printed, numbered 1 to 3. R1 refusals with no
cause, naming their stories (the first 5, then `+N more`; `--json` has all under `ids`); R2 one reason that is at least 30% of a rig's refusals, and
at least 3 of them; R3 a story that used up its attempts or needed 3; R4 a rig's
refusal rate up 5 points or more on the window before; R5 a kind whose par is flagged
by the calibration (its FLAG line); R6 a host's latest gate at least 1.5
times its usual; R7 the investment share under half the target or over double it.
Before them all comes R8, one line for each factory change judged WORSE that no
story names as its fix by a line `Fixes: <id>` in its description or acceptance.
When none holds it says `CHEAP WINS: none seen`. `--json` has
`cheap_wins`, every rule that held with its `rule` id (`R1` to `R8`), its `text` and
whether it was `shown`. The thresholds are PROVISIONAL. The section only suggests: it
files nothing, and the bigger call stays the Mayor's.

A story's rig, host and model come from its merged path; a ledger row whose story is
gone counts under rig `unknown`. The window is `--since` (`7d`, a day, or a UTC time;
7d by default) to now; `--rig` and `--host` narrow every block. It reads and writes
nothing. See `features/report.feature`.

`--since` a story id or a commit of the millwright rig asks about one landing
instead: the same quality, speed and fuel numbers, for the whole factory or what
`--rig` and `--host` narrow it to, in the 7 days before the landing's day beside the
days after it, up to 7 (as many as there have been so far), with the change of each
(`-40% better`, `level` within the 5% band). The landing's own day is in neither, as
in FACTORY CHANGES. A story's day is its first landing in the ledger; a commit's is
that of the story its subject names (`Merge branch 'mw/<story>'` or `... (<story>)`),
or else the day it was made, read in this host's checkout of the rig with no fetch.
Landed, refused and escaped bugs are compared per day while the days after are fewer than 7. A
story with no landing is refused. `--json` has the rows under `landing.rows`.

### mw report send

```sh
bin/mw report send [--force] [--dry-run]
```

A report nobody reads measures nothing, so `mw report send` posts the same numbers to
the Governor's phone. It builds a summary of the last 7 days from the same report, in
at most 19 lines of 60 columns: `Factory, 7 days to 2026-10-11`, then QUALITY (landed,
refused and its rate, attempts and bugs per landing, escaped bugs, the investment
share against its target), SPEED (par median and p90, the
wall time from dispatch to landing), FUEL (tokens and dollars per landing), MODELS
(a line a model: landed, first try, refused, retried, $ and escaped bugs per landing)
and CHEAP WINS, in that order, each number with its arrow against the week before. It is sent
as a plain message, with no bead and no class, to the Factory channel, and its txid is
printed.

It goes out from the home alone: on a host the vault's home file says is not home it
says which host is, sends nothing and exits 0. It sends at most once a UTC day,
remembering the day in `~/.local/state/mw/report/sent.jsonl`; a second run the same day
says when the first sent (`already sent today (2026-10-11) at 12:00:05Z, <txid>`) and
sends nothing. `--force` sends again; `--dry-run` prints the summary and sends and
remembers nothing.

**Install**, once per host: `sh scripts/install-units.sh --enable mw-report` links
`mw-report.timer` and `mw-report.service`, which run `mw report send` at 12:00 UTC
(PROVISIONAL) with no catch-up for a missed noon. The timer may be armed on every host:
only the home sends. `mw doctor` restarts the timer if it is found stopped
(`mw-report.service` is among its default units). See `features/report_send.feature`.

## The weekly loop's brief

```sh
bin/mw loop brief [--since 7d|2026-10-09] [--no-errors] [--json]
```
One read for the weekly improvement sitting, built from one `mw report` result and
spending no fuel. Six parts in order: QUALITY, SPEED, FUEL (the summary lines of
`mw report` against the days before, then MODELS, or `models: not yet`); CAUSES
(refusals by cause class per rig, the uncaused count last); ERRORS (the count of
classes of the common-errors register with an occurrence dated in the window, then
only the classes seen twice or more in it, with their rigs and shared-component
verdict; `--no-errors` leaves the list out); VERDICTS (each FACTORY CHANGES entry whose 14th day falls
in the window, then what `mw invest due` lists); IDEAS (entries of
`plans/improvements/ledger.jsonl` with no `bead`, each with its Expect line, or
`ideas: no ledger yet`); SHARE (the investment line of `mw report`). `--json` prints
the parts as one object under `quality_speed_fuel`, `causes`, `errors`, `verdicts`,
`ideas`, `share`.

```sh
bin/mw loop rank [--top N] [--json]
```
The unfiled ideas of `plans/improvements/ledger.jsonl` (no `bead`) in the order the weekly sitting files them
from, a line each: rank, title, the four axes as arrows (`quality`, `his_time`, `fuel`, `speed`, each `up` ↑,
`level` → or `down` ↓ for the expected effect, up better), `C` when it `compounds`, its `size` (XS to XL) and its
`expect` line. Quality up comes first, then his time, fuel and speed (down last), then a compounding change, then the
smallest size, then the ledger's own order. An idea missing a field, or whose Expect line `mw report` cannot read, is
listed last as `unscored` with the field named. The sleep pass writes each idea with these fields in the `ideas` of its
`recommendations.json`. A last line gives the ranking stamp (each `--json` idea carries it as `ranking`), which
`mw loop dismiss <n>` takes as `--ranking`. `--top N` prints the first N; `--json` prints a list.

```sh
bin/mw loop dismiss (<n>... --ranking <stamp> | <words>...) (--bead <id> | --why "<reason>")
```
Records ideas of the ledger as filed under a bead or decided, so `mw loop brief` and `mw loop rank` drop them. `<n>` is
the idea's number in `mw loop rank`, taken only with the ranking stamp that list printed (`--ranking`): once the
ranking has changed (an idea dismissed or added) the numbers are refused, nothing is written, and the refusal names
what to run. Several may be given at once (`mw loop dismiss 3 5 9 --ranking <stamp> --bead mw-x`), or words of
one open idea's title, which need no stamp. The line stays in the ledger with its `bead` or `decided` reason and the `dismissed` day, never
deleted. A later night's idea with the same title (lower-cased and trimmed, no fuzzier match) is dropped too, and
`mw loop brief` says under IDEAS how many were dropped as filed or decided.

```sh
bin/mw loop done [--day YYYY-MM-DD]
```
Records that the weekly loop sitting was held: the day (today, UTC, by default) is kept in the note
`loop.sitting`. With no sitting kept in the last 8 days, `mw status` and `mw stuck --dampers` print an
`ageing` DAMPERS line naming the last sitting's date (docs/events.md, mw-gq6.997).

## The factory's investments

```sh
bin/mw invest add mw-1ljpo9.9 --aim "cut the Builder's tokens" --predict "20% fewer tokens per landing" --measure "tokens/landing in mw report" --review 14
bin/mw invest outcome mw-1ljpo9.9 --result win --actual "tokens/landing fell 22%" --lesson "the trim mattered" [--next "<better approach or bead>"]
bin/mw invest due      # review date passed, no outcome yet
bin/mw invest list     # every investment, its outcomes in order, the lessons
```

`mw invest` keeps an append-only ledger, `plans/investments/ledger.jsonl` in the vault,
one JSON line each, stamped with the UTC time and the actor. `add` records what an
investment aims at, the gain predicted (tokens, speed or quality), how it is measured and
the days until it is looked at again; a second `add` for the same bead is refused.
`outcome` records `win`, `loss` or `mixed`, what actually happened with numbers, the
lesson and, if there is one, the better approach. A line is never edited: a later
outcome is a new line, and the newest is the one `list` and `mw report` show. `due`
lists the investments whose review date has passed with no outcome.

`mw report` gains an INVESTMENTS part after FACTORY CHANGES: the wins its window
recorded, named with their measured gain; the losses with their lesson and the better
approach; and the count still due. See `features/invest.feature`.

## Changing one key of the config file

```sh
bin/mw config get after_landing.millwright              # make build
bin/mw config set after_landing.millwright 'make build' # one key, after a dated backup
bin/mw config set cloud.caps.desktop 3 --dry-run        # say what it would do, write nothing
bin/mw config set cap 2                                 # a root-table key (cap, builder_nice, builder_jobs, host...) needs no table
```

A hand edit of `~/.config/mw/config.toml` is what the Mayor's classifier refuses,
and `mw config set <table>.<key> <value>` is the one narrow command that does
it instead. It copies the file to `config.toml.bak-<UTC YYYY-MM-DDTHHMMSSZ>`
beside it, changes exactly that key (a missing key is added at the end of its
table, a missing table is appended, every other byte and a comment after the old
value are kept), and prints the old value (or `unset`), the new value, the
backup, and the way back as one whole command (`cp <backup> <config>`). A key
with no table that is not a known root-table key, a value that would break the file, a file that does not parse as
TOML before or after the change, a `session.deny` that is not an array of permission rules, and a value the key already holds
(`unchanged`) are refused with a non-zero status, nothing written and no backup
made. A value that is already TOML (a quoted string, an array, a number, `true`)
is written as typed; any other is quoted as a string. See
`features/config_set.feature`.

### The `[session]` table: deny rules for story sessions

```toml
[session]
deny = ["Bash(mw release *)", "Read(~/.ssh/**)"]   # empty, and absent, by default
```

`deny` is an array of Claude Code permission rules. `mw` adds them as
`permissions.deny` to the `--settings` of every story session it starts (Builder,
Tester, batch fixer), so the harness itself refuses a matching call, ahead of any
allow rule of the user's own settings and before the classifier is asked: Claude
Code evaluates "deny, then ask, then allow", across settings files too. `mw` ships
no rule; with no table or an empty array the settings are byte for byte what they
were. The seats' windows (`seat`, `deputy`, `millhand`) are not given them, the
Codex harness has no such rule (it is sandboxed, not rule-listed) and the grinds
run `--restricted` with only `Read`, so none of the three carries the list.

A rule is `Name` or `Name(text)` on one line. `mw config set session.deny '[...]'`
refuses one that is not, and a value that is not an array of strings, writing
nothing; a bad rule that gets into the file anyway (a hand edit) refuses each
launch of a story session, naming the rule, rather than being skipped by the
harness. **A Bash rule reads the command as typed.** It meets each part of a
compound command, a `$(...)` and a `timeout`, `time`, `nice`, `nohup` or `stdbuf`
wrapper, but not `/usr/bin/mw release`, `bash -c 'mw release'` or
`git -C . push`: it is a bump, not a wall, and what it lets through meets the
classifier as before. The way back is `mw config set session.deny '[]'`;
`mw config get session.deny` prints the list on a host.

The rented boxes (cloud1 and the rest) get the same list: `mw config export-boost`
writes the home's `[session]` table into the vault's `hosts/boost-config.toml`,
`contrib/boost-bootstrap.sh` copies it into the config of a new Boost, and the
cloud check (`mw cloud check`) sets it on a box already up whose kept list is not
the home's (`contrib/vultr-boost set-session-deny`), once, as a move in the cloud
report; a box already level gets no ssh. An unset or empty `deny` on the home
sets no box and empties none. `mw doctor boost-config` names a home whose list
differs from the file's, and cures it with the same export.

### The `[closeout]` table: the open-steps guard and the criteria check

```toml
[closeout]
open_steps_guard = true   # the default: false installs no guard
criteria_guard = true     # the default: false ends the criteria check only
```

A Builder that ended its session with a formula step open cost a whole second
attempt: the close-out refuses `open-steps`. So a Builder's Claude session is
launched with a Stop hook in its `--settings`, `mw step guard <story>`. When the
session is about to end, the guard lists the story's open formula steps, each by
id and title, and exits 2, which keeps the session going with that list as its
next instruction. For each step the Builder either runs what it asks and closes it
(`bd close <step>`), or marks it the Governor's, with the reason only he can do it:

```sh
mw step governor <story> <step> --why "only the Governor can sign in to the bank"
```

A marked step lets the guard pass. It is not closed: `mw next` still refuses the
story's open steps, and treats the story as one with a hands step waiting on him.
`mw report` counts the refusal under "hands waiting on him", not "left open", and
the Mayor's mail names the step and its reason. The step must be an open step of
the story's formula and the reason must say something.

The guard holds one session back at most 3 times (counted in
`runs/<story>/open-steps-guard.<session>` of the vault), then lets it end, and the
close-out refuses as it always did. A step list it cannot read is said on standard
error and does not hold the session. `closeout.open_steps_guard = false` (`mw
config set closeout.open_steps_guard false`) installs no hook: the settings are
byte for byte what they were. It is for Claude sessions only: Codex runs `codex
exec` with no Stop hook, and the Tester, a batch's fixer and the seats' windows
are not given it. The measure is the open-steps "left open" count in `mw report`.
See `features/open_steps_guard.feature`.

When every step is closed, the guard reads the story's closing comment written
after the branch's newest commit. With `closeout.criteria_guard` true (the
default; mw-gq6.2058) it asks that each acceptance criterion has a line of its own
there, beginning with its number: `AC 3 met: <proof>` or `AC 3 not met: <why>`
(`AC 1-4 met: ...` and `AC 1, 2 and 4 met: ...` cover each number). A criterion
with no such line, or a line that says it unmet as the close-out would refuse it,
holds the session back once, counted in `runs/<story>/criteria-guard.<session>`
and inside the guard's 3, with the acceptance line of each criterion and the two
ways on: finish it now, or ask the Mayor for a rescope in the same session. A
criterion not run for an allowed reason (it needs his phone, another host, or it
is hitl) or handed to the Mayor where its own text says he runs it does not hold
it. `closeout.criteria_guard = false` (`mw config set closeout.criteria_guard
false`) ends this check only: the open-steps guard, its hold for a missing or
unmet closing comment, and the close-out's `unmet-criterion` refusal stand. A
value that is not true or false is an error naming the key, and `mw step guard`
then keeps the check on.

The `unmet-criterion` refusal of `mw next` prints, under each sentence of the
closing comment it matched, the story's acceptance line of every criterion the
sentence names (`the story's AC 3: <its words>`). A sentence names a criterion by
its number (`AC 3`, `AC3`, `acceptance criterion 3`) or by the words "the
acceptance criteria" as the subject of the phrase ("the acceptance criteria were
not met"); the words "acceptance criteria" elsewhere in prose name none.

A gate left to the close-out is not a criterion unmet (mw-gq6.2151). When the
attempt's check ended on its wait limit (it left `runs/<story>/check-<attempt>-limit.slot`),
a sentence that says a criterion is not met or not run is let through, by the
close-out and by the guard, if every criterion it names speaks of the rig's gate
or `mw check` and the gate not having run is its only reason: a failure, another
check not run, or a reason of another kind keeps the refusal. The close-out runs
the gate as it always does and lands only if it passes; the landing then writes a
`GATE LEFT TO THE CLOSE-OUT:` comment on the bead naming the criteria.

### The `[findings]` table: findings join their fold

```toml
[findings]
join_folds = true   # the default: false restores the filing as it was
```

A Builder's `Found, not fixed:` lines used to be filed by `mw next` as held bugs:
the first two, and one bead, 'N more findings not fixed, past the first 2', for
the rest. With `findings.join_folds` true (the default; mw-gq6.2060) a finding is
first read for its rig, its folder (the directory of the files it names) and its
class (a `class:<slug>` it carries, else the screen its words lead with, as in
`Parser: drops a line (application/parse.go:12)`). When an open fold of the same
rig, folder and class stands (a story whose title `mw fold` reads as a fold), the
finding is added to its acceptance list as one numbered line, the finding's own
check after its words, and no bead is filed; the close-out's report says `joined
to <fold>: <line>`, and the fold gets a comment naming the story that found it.
A fold holds at most 8 lines: the ninth finding opens a second fold, titled as
the first with ` (part 2)`, and goes on it. Where no fold matches and the folder
already holds 3 open bugs of the same class, `mw next` opens the fold, held,
listing the 3 bugs under 'Folded bugs' with their checks in its acceptance (each
bug then waits on the fold, as the fold rule says), and the finding joins it.
A finding that matches no fold is filed as a bug of its own, and there is no
placeholder bead. `join_folds = false` (`mw config set findings.join_folds
false`) restores the filing as it was, placeholder included; a value that is not
true or false is an error naming the key, said on standard error; the
close-out then joins, as the default does. See `features/found_not_fixed.feature`.

### The `[digest]` table: a digest he can answer

```toml
[digest]
max_questions = 5       # the default: the digest lists this many held questions; 0 lists them all
provisional_after = 2   # the default: digests a question may go unanswered; 0 prints no heading
```

Monday's `mw digest send` lists at most `max_questions` of the questions held for Monday, one
line each, the hot rigs' first (the rigs with the most open bugs and refused stories), and ends
the list with `+N more: mw stuck --dampers`; `mw stuck --dampers` lists every held question
after the review queue. A question a card was sent for (the `QUESTION <time> asked by postern`
comment on its bead) on `provisional_after` digests or more, with no `ANSWER` after the cards,
is listed under the heading `twice unanswered: the Mayor may take it PROVISIONAL or lower it`,
in the digest and in `mw stuck --dampers`. That is a listing for the Mayor and nothing more: mw
changes no bead, and the Mayor never takes a question of money, keys, a charter, a demo or one
of the Governor's priorities PROVISIONAL. The count is read from the beads' own comments; there
is no store of it. Both keys are whole numbers, 0 or more; anything else is an error naming the
key (`digest.max_questions`, `digest.provisional_after`). `max_questions = 0` and
`provisional_after = 0` give the digest as it was.

When a new weekly digest's card is sent, `mw digest send` clears the card of each older weekly
digest that has a card and no `ANSWER` (as `mw postern clear --quiet` does), writing `replaced
by the weekly digest of <date>` on the older digest's bead; an answered digest is left alone.

`mw stuck --dampers` counts a bead once in the review queue: a bead that is a queued demo and
has a card is one bead and one line (`mw-x.1 (card, demo)`), and its unrun hands steps are on
that line with their ids (`mw-x.2 (hands steps h1 h2)`).

## Setting a story's path

```sh
bin/mw path set mw-gq6.9 --from mw-gq6.8              # copy the seven path keys of a sibling
bin/mw path set mw-gq6.9 --from mw-gq6.8 model=opus   # ...with model overridden
bin/mw path set mw-gq6.9 rig=lampas                   # set only the rig
bin/mw path set mw-gq6.9 size=M                       # its size: XS, S, M, L or XL
bin/mw path set mw-gq6.9 files=src/Reader.tsx,src/data/*.ts  # the files it expects to change
bin/mw path show mw-gq6.9                             # print the eleven keys
```

A story filed under an epic that does not give it a Path needs its rig, branch,
harness, model, effort, formula and host set one by one (and a size, XS, S, M, L or XL, if the
Mayor has judged one), which was seven
`bd update --set-metadata` calls. `mw path set <id>` sets them as one write, so
the tracker's single-writer rule holds by construction and a Path is never half
set. `--from` copies only the sibling's seven path keys (its Path, with its
epic's defaults overlaid), none of its other metadata (and not its files, size or
bump, which are the story's own); key=value arguments lay
over them. An unknown key, a sibling with no rig, and a story that is in
progress or closed are refused with nothing written: a Path is adjusted only
before a story starts. `mw path show` prints `(unset)` for a key the story has
no value for. See `features/path_set.feature`.

**Test callers (mw-gq6.661).** A story is sized by the screens it names, but the
tests that call those screens change with them. When a story names files and a
size, `mw path set` and `mw file` (and `mw file --check`) count the rig's test
files (those under `features/` or `tests/`, and any `*_test.go`) that call
something its files declare, in the rig's checkout on this host (a Go file's
exported names, said as `pkg.Name` or, in its own directory, bare; a TS or JS
file's import path, a test importing it from any relative or aliased path; never the file's base name as a word, which a
name like `status` would find in prose), and say `<story>: test callers: N for size S
(allows M)`. The size allows, in all: XS 5, S 10, M 20, L 35, XL 50. Over that,
`WARN: N test callers for size S; split (a first story moving the callers onto
one helper) or size up` goes to stderr, and `mw file --check` exits non-zero for
it unless the plan's story carries `"callers_ok": "<why>"`. Filing and
`mw path set` only warn. A story with no size, no plain file in its files key,
or a rig not checked out here is not counted. See `features/file_callers.feature`.

**Folded bugs (mw-gq6.1973).** A plan story of a fold may carry
`"folded_bugs": [{"id": "<bug id>", "text": "<its text>"}]`. `mw file` writes
them into its description as a `Folded bugs:` line and one `• <id>: <text>`
bullet per bug, the list `mw fold supersede <fold>` reads; each id must still
be named in the fold's acceptance criteria. A story with no list is filed as
written. The `Landed story: <id>` line of a Tester story is written in the
plan story's description and checked by `mw file --check`.

**Files named (mw-gq6.839).** A story that names many files is often several
surfaces at once and runs out of turns whatever its tests are. `mw path set`,
`mw file` and `mw file --check` also count the files the key names (a glob or a
directory counts as the files it matches in the rig's checkout here) and, over
what the size allows (XS 4, S 8, M 12, L 16, XL 24), say on stderr `WARN: files
named: N for size S (allows M); split the story or size it up`. Never a refusal,
and a story within its allowance hears nothing. See `features/file_callers.feature`.

**Turn cap by size, and mechanisms (mw-gq6.852).** A Builder's session is capped
at the turns its story's size gives: XS 60, S 90, M 120, L 160, XL 200. The
story's own `max_turns` wins; a story with no size takes the host's
`[next] max_turns` (default 120); and a host that says `[next] max_turns` makes
it the ceiling of every size, 0 there being no cap. The session is told to wrap
up at 80% of its cap, and `mw status` names one running past that turn with its
cap. A story of size L or XL whose acceptance criteria ask for more than one of
a new setting, a new component and a removal (read from the words of each
numbered criterion; `Sweep:` and `Expect:` lines are not criteria) is warned of
by `mw path set` (when it writes the size), `mw file` and `mw file --check`:
`WARN: size L with 3 mechanisms in its acceptance criteria: a new setting (1), a
new component (2), a removal (3); split it into one story per mechanism`. Never a
refusal. `mw report` shows the change under FACTORY CHANGES from this story's
`Expect:` line, the seven days before and after.

The eighth key, `files`, is the comma-separated repo paths or globs (`*` within a
directory, `**` across them; a directory covers what is under it) the story
expects to change. It is the story's own, so `--from` never copies it. `mw
dispatch` does not start a ready story while a story running here on its rig
names one of its files, or has changed one on its branch so far (from the merge
base with its target): it passes it over, unclaimed, saying `waiting: shares
<path> with <id>`, starts the next ready story instead, and `mw status` shows
the same line under READY. A story with no `files` dispatches as it always did.
Dispatch keeps when it first held each such story in the host's note
`host.<host>.files_held`, and once one has waited over 6 hours `mw status` adds
`held by files for <duration>` under it. `mw path set` and `mw file` refuse a
`files` key naming a directory, or a glob (`tests/e2e/*.ts`), that covers more than
20 files in the rig's checkout here, saying how many it matches, or a whole
directory (`src/`, `src/**`) or a glob ending in a wildcard (`dir/*.ext`,
`dir/*`) where the rig is not checked out to count it: name the files instead.
When a host has had room (the same room its no-room and cap gates read) for 15
minutes and has started nothing, dispatch mails the Mayor one line of counts
(`Idle: <host> has had room for <time> with nothing to start`): how many ready
stories are held on a files key, with each file and its holder and what the holder
is doing (`running`, `landing`, or `queued to land, batch due HH:MMZ`; a queued one past
twice its rig's batch_every is `batch overdue`), and when every holder is one of those
the subject says so (`Idle: <host> waits on N landings, nothing to do`); how many wait on
him (`hitl`, `needs-files-key`, `handed-back`, `attempts-exhausted`, `no-sweep`,
`tester-no-landed-story`), and how many are thawable (held stories past their
reason: the number `mw stuck` prints as "past their reason", whose newest
`HELD:` comment names only closed beads). It is sent once for an idle spell, kept in the note
`host.<host>.idle_spell`; the spell ends when a story starts or the host has no
room; the same counts are not mailed again within a day (`host.<host>.idle_mailed`), so a spell cut by one pass with no room is not told twice. `thawable = false` in a `[stuck]` table of the config file turns the mail off
(it is on when the key is missing). See `application/idlehostmail.go`.
See the files scenarios of `features/dispatch.feature`.

## Booting a session into a seat

A session is primed by `application.SeatBoot`: it reads the seat from the vault
— `seats/<seat>/charter.md`, always, and `seats/<seat>/rigs/<rig>.md` when the
seat has worked this rig before — writes the boot file to
`runs/<story-id>/boot.md`, and asks the harness for the command line that
starts the session. A rig can instead be kept as facts: `seats/<seat>/rigs/<rig>/about.md`
and `facts/<slug>.md`, one fact a file (front matter of `subject`, `kind`
gotcha or decision, `status` current, recheck, superseded or retired, `source`,
`since`, then one sentence). The boot renders the about text, `## Decisions` and
`## Gotchas` as `- [subject] sentence (source)` lines, current facts only and no
front matter; a malformed fact file is skipped and named in the boot file. A rig
with no `facts/` folder boots from `<rig>.md` as before. Nothing else the vault holds is read at boot, because a
fresh session pays for every line of it (ADR 0003). `infrastructure/claude` is
the harness adapter: a headless `claude --print --output-format json` primed
with `--append-system-prompt-file`, its result redirected to
`runs/<story-id>/result.json` beside the boot file, and `BEADS_ACTOR`, `MW_SEAT`
and `MW_STORY` in its environment so that the work is signed by the seat rather
than by the session — `builder@<host>`, which is not the name mw's own writes
carry (see *Who mw writes as*). It also carries
`CLAUDE_CODE_DISABLE_BACKGROUND_TASKS=1`, so a Builder cannot background a
command and end its turn before it finishes, which lost uncommitted work more
than once (mw-gq6.90); a seat's own session (`SeatSession`, below) does not get
it, since a seat's mail watcher and waiters run in the background by design.
Assembling launches nothing and spends no fuel. See
`features/seat_boot.feature`.

## Dispatching a story

```sh
bin/mw dispatch --dry-run   # what it would start, writing nothing at all
bin/mw dispatch             # claim, cut, pour, boot, start
```

`mw dispatch` is the one command that spends fuel, so everything it does before
spending any is reversible. In order, once: `mw sync`, so that this host sees
the other host's claims before it makes its own; what this host already has in
flight, which is what the cap counts; what is ready here, which `mw` puts in
order itself — the most urgent priority first (P0 before P4), and of equal
priority the story filed longest ago — so that when the cap is smaller than what
is ready, the right stories wait. That is how the Mayor re-prioritises: change a
story's priority, and the next dispatch takes it earlier or later. Then, per
story, in that order, up to the cap:

1. **claim** it — from here everything is undone if anything fails;
2. **fetch** the rig's origin and **cut** `mw/<story-id>` at
   `<rig>/../.mw-worktrees/<story-id>`, from `origin/<target branch>` rather
   than from a local branch the other host may have moved past;
3. **pour** the story's formula into step beads, and record the molecule's id on
   the story — unless the story already records a molecule whose root is still
   open (an earlier dispatch failed after pouring): that one is worked again, with
   only the steps still open, and nothing is poured;
4. **boot** the seat — the boot file, with the poured steps in it, so that a
   session never has to ask the tracker what its own steps are;
5. **start** the session through the runner;
6. **record** `run=running` on the story, saying which session, worktree and
   branch it is being worked in.

A failure at 2, 3, 4 or 5 removes the worktree, gives the claim back and writes
the reason on the story: the story is left exactly as ready as it was found.
A failure at 6 is reported and nothing is undone — the session is alive and
spending fuel, and a claim given back under a live session is how one story gets
worked twice. A story whose Path names another host, or no host at all, is never
claimed here, and neither is one whose rig this host has not checked out.

A story the Governor must be present for carries the label `hitl` (`bd update
<id> --add-label hitl`; a story filed under an epic inherits the epic's labels
unless made with `--no-inherit-labels`). No dispatcher takes it, and, dry run
or not, it is passed over with that reason; the Mayor claims it and does it beside
the Governor, and a `hitl` story in progress does not count against the cap.
A story labelled `demo` with no files key is the Governor's own demo and is held
the same way, as `(demo)` in `mw queue`; a demo a Builder builds names its files
and is dispatched as any story. `mw file` and `mw path set` warn of a `demo` with
neither `hitl` nor a files key.

What it asks of him is one more label beside `hitl`: `hitl:hands`, `hitl:decision`,
`hitl:review` or `hitl:verify`, and Needs you lists the bead as a need of that
kind, with its body (Do this, Verified, Done when). A bare `hitl` is a hands need.
`mw status` names the kind and warns of a bead that carries two.

**Asks from outside the factory, and waiting on them.** A bead that delivers work
somebody outside asked for carries `asked-by:<login>`; one the factory asked
somebody for carries `asked-of:<login>`; `ask:<role>` (tl, skip, drqs) says who they
are to the Governor, so the history survives a reorg. `mw ask by|of <bead> <login>
[--role <role>]` writes them. Once an outbound ask is sent, `mw ask waiting <bead>
[--of <login>]` labels the bead `waiting:others` and notes the time (the note
`ask.waiting.<bead>`); Needs you lists it under Waiting on others, a `waiting` need
that waits for `others`, saying who and since when. A bead with no change for three
working days (Monday to Friday) becomes a `chase` need, "Chase <login> on <title>",
for the Governor, until it moves or closes. `mw ask done <bead>` clears the wait.
mw has no model to recheck a Done-when, so `mw status` lists the waiting beads under
WAITING ON OTHERS, RECHECK DONE-WHEN for the Mayor to recheck each day. See
`features/ask.feature`, and the Waiting on others scenarios in
`features/postern_view.feature` and `features/status.feature`.

**A story is tried a bounded number of times.** Every session mw starts for a
story is an attempt, counted in the story's `attempts` metadata once the session
is running: a dispatch that fails before that (the fetch, the worktree, the
runner) is not one, and the rebase session `mw next` sends a conflicted story
back to is one. `max_attempts` in the config file (`MW_MAX_ATTEMPTS` ahead of it,
default 3) is how many a story gets. A ready story that has had them all is not
started: `mw dispatch` leaves it unclaimed, marks it `run=blocked` under the
reason code `attempts-exhausted`, writes one comment on it and mails the Mayor
once, with the count and the refusals `mw next` recorded on the story. A later
tick finds the mark (`attempts_exhausted` in the metadata) and says nothing more,
and the story does not use up a place under the cap. `mw status` shows
`attempts N` under a story that has had more than one.

The way back in is the Mayor's, and explicit: once the cause is dealt with, reset
the counter by hand, and nothing else does. A story `mw next` refused is still
claimed, so give it back too:

```sh
bd update <story-id> --set-metadata attempts=0                       # unclaimed, exhausted
mw bd update <story-id> --status open --assignee "" --set-metadata attempts=0 --over-claim "<why>"   # a refused story, claimed
```

The next dispatch then starts it as a first attempt.

A story whose formula bd refuses to pour (a step title, which carries the story's
title after the step's own words, over bd's 500-byte limit) is blocked the same
way, under the reason code `pour-refused`: `mw dispatch` keeps the claim, marks it
`run=blocked`, comments, writes a failed `dispatch-pour@<host>` job event, and
goes on to the next story rather than exiting 1. `mw file` refuses such a plan up
front, counting the longest step title of the story's formula with its `{{title}}`.

`--dry-run` prints what it would start, in that same order, and writes nothing:
nothing is synced, claimed, fetched, cut, poured or started. See `features/dispatch.feature`.

## Closing a story out

```sh
bin/mw next mw-gq6.8                 # check, land, ledger, close, dispatch again
bin/mw next mw-gq6.8 --no-dispatch   # close it out and stop there
```

`mw next` runs when a story's session ends: the command line `mw dispatch` starts
the session with chains it on with `;`, not `&&`, so it runs whether the session
finished, failed, ran dry or died. The baton is mw's, never the session's — a
session that died before spawning its successor would stall the chain silently
(ADR 0004) — and no hook has to be configured for it.

It reads what the session reported in `runs/<story-id>/result.json`. A session
that did not finish, or left no result at all, is written on the story, marked
`run=blocked` and left alone: nothing is merged, nothing is closed, the claim is
not given back and the worktree is kept, because it is the evidence. One ledger
line is still appended, saying it did not land and what it burned getting there.

A session that did finish is checked before anything is landed:

1. the branch must hold **commits** that `origin/<target>` does not;
2. none of those commits may be **signed by a machine** (below);
3. every **step** of the story's poured formula must be closed (a story stopped
   only for an open step has its claim given back, so the next dispatch tick takes
   it as another attempt and keeps the branch under another name);
4. the **rig's own tests** must pass in the story's worktree. A test command
   the shell could not run at all (exit 126 or 127 — a toolchain that is not on
   the PATH `mw` was started with) is reported as that, with the command's own
   last lines, and not as a failing test; the story is blocked either way.

Then, under the rig's **merge slot**, `mw/<story-id>` is merged into the target
branch as the remote has it — in a throwaway detached worktree, so neither the
rig's checkout nor the story's worktree is disturbed. If that was not a
fast-forward the tests are run **again** on the merged result, because nothing
has ever tested that combination: the story's tests passed on the story's branch
and the other host's passed on its own. The push is never forced; a push the
remote refuses because the other host got there first is fetched, merged and
pushed again, a bounded number of times.

Once it is pushed, this host's own checkout of the rig is fast-forwarded onto
the landed commit — a checkout left behind is one whose rebuilt binary is the
old one. It is moved only when it is on the target branch, holds no uncommitted
work (untracked files count) and has no commits of its own; otherwise it is
left exactly as it was and the report's `rig` line says why.

A host that runs its own `mw` from a rig's checkout says so in its config, and a
moved checkout is then rebuilt by the landing itself: the command the
`[after_landing]` table names for the rig is run once, in the rig's checkout,
under a five-minute limit (longer for a rig the `[after_landing_limit]` table names, `postern = "20m"`), after the checkout was moved and never otherwise (see
*What a host is told*). It changes nothing about the landing: the story is recorded
landed, ledgered and closed exactly as without it. A command that exits non-zero,
is not found or outlives its limit is one plain line — `after landing: make
build: exit status 2: <the tail of its output>` — in the report, the ledger line,
a comment on the story and the `Landed:` mail to the Mayor, so that they know
this host's binary is old; success is `after landing: make build: ok` in the
report and the mail. The limit is where a command is called slow, not where it is cut
off: a command still running at its limit is waited for up to twice the limit, and one
that ends of itself in that time is reported as it ended, with `it ran 7m0s, past its
limit of 5m0s, and finished by itself`, and no alarm (mw-gq6.1268). A command stopped
at twice its limit is also said first in the mail to the Mayor, `after landing STOPPED at the limit: the site may be half-deployed`,
and its line names the limit and the `[after_landing_limit]` table that gives the rig longer,
because a site copied by a command cut off midway is half-deployed; a rig that ships
a site uses `contrib/site-deploy`, which cannot leave it so (`docs/site-deploy.md`).
A rig the table does not name runs nothing, except `millwright` on a host whose
`[rigs]` table checks it out (see *How each host's mw is rebuilt*).

A command that fails on a network fault that may pass — ssh's exit status 255, or
a name that did not resolve, a connection refused or timed out in the tail of its
output — is run once more after thirty seconds, and the report and the mail say
`after landing: <command>: retried once after 30s, because the first run failed on
a network fault that may pass (exit status 255)` before the second run's line; a
second failure is reported as any failure is. A command stopped at its limit is
not run again. The command runs under the rig's after-landing lock (a file beside
the rig's worktrees, `<rig>.after-landing-slot`; not the merge slot, which a
landing has given back by then), so two runs of it never go side by side.
While a run holds that lock nobody moves the rig's checkout: a landing, the
home's self-update, the grist level and the cutting of a story's worktree leave
it where it is rather than wait, a landing saying `left at <commit>: its
after-landing run holds it`, and that landing's own run fast-forwards it once it
has the lock, before its first step. A holder whose process died holds nothing.

The whole of what the command printed, both runs when it was retried, is kept
beside the story's run at `runs/<story>/after-landing.log` in the vault and
committed with it; a failure's line ends `; the whole output is in
runs/<story>/after-landing.log`. A command that is a plain chain of `&&`s is run
as its steps, in one shell, each preceded by a line `mw after landing, step 5 of
6: npm run shots`, so a failure names the step that failed and quotes its own
output: `step 2 of 6, npm run build: exit status 2: …`. A step that fails after a
step that ships the rig (one naming `rsync`, `scp` or a deploy) went well opens
with `deployed;`, and when it is the shots, `deployed; shots not published:
<why>`, the why being the port their server found used, the shots that failed by
name, or the step's last lines. Every run is given a free port of its own in
`PREVIEW_PORT`, which postern's shots start their preview server on, so two
runs on one host never ask for the same port.

`mw after-landing <rig>` runs that same command now, for a landing whose deploy
did not happen or failed: in the rig's checkout as it is, under the same lock
(it waits, saying who holds it, for a deploy that is running), the same limit
and the same one retry, restarting the follower after a successful build of
`millwright` as a landing does. It prints `after landing: make build: ok`, or the
failure line and exits non-zero. It fetches and moves nothing. A rig this host
has no checkout of, or names no command for, is refused. When it passes whole
on a rig whose file names a `site_url` or a `healthz_url`, it writes
DEPLOYED-CHECKED (never VERIFIED) on each story landed since the rig's previous
deployed mark, through the same live check the home's tick uses; a rig with no
previous mark is said to have none and gets no comment. A run that passes the
step the host names as the deploy and fails a later one (the deployed mark is set,
mw-gq6.866) writes the same comments, each with an `After-landing: failed after the
deploy, at step N: <the step>` line, and so do a landing's own after-landing and the
home's tick (mw-t5shinh.45). See `features/after_landing.feature`.

When the rig is `millwright` and its command succeeded, the landing then runs
`systemctl --user try-restart mw-view-follow.service`, so that the follower
publishes the Governor's view with the binary just built and not the one it
started with (mw-gq6.232): a unit that is running is restarted and the report and
the mail say `restarted mw-view-follow.service on the new build`; one that is
stopped or not installed on this host is left alone and not mentioned. A
restart that fails is said in the report, in a comment on the story and first in
the mail to the Mayor, and the landing still counts. A failed build restarts
nothing, and no other rig restarts anything. The self-update tick below does the
same after its own successful build.

Before it restarts anything, that same step asks the user manager whether any
`mw-*` unit it has loaded reads `NeedDaemonReload=yes` (the installed units are
links into the checkout, so a landing that edits a file under `contrib/systemd/`
changes what systemd has not yet read, mw-gq6.565); if one does, it runs
`systemctl --user daemon-reload` and says `ran systemctl --user daemon-reload:
<units> had changed on disk and are loaded now`, and if none does, it runs and
says nothing. A reload that fails is said (`systemctl --user daemon-reload could
not be run, so <units> still run the old unit files`) and is not a failed
restart. `mw doctor daemon-reload` also asks about every loaded `mw-*` unit, not
only the `[doctor]` table's `units`, and its reason ends with
`fix: systemctl --user daemon-reload`.

A rig whose backend is a program the home runs (postern's `server/`) names it in a
`[backend.<rig>]` table, and a landing that changed it is not left half deployed
(mw-gq6.185). `mw next` asks, before it merges, whether the story's own commits
changed anything under the table's `dir`; if they did, then once the story is
landed — on the home, at once; on any other host, by leaving a `backend.pending.*`
note that the home's next `mw dispatch` or `mw millhand tick` picks up — mw builds
the backend at the landed commit in a throwaway worktree (`build`, run in `dir`,
`{out}` where the binary goes), leaves it at `stage/<name of live>-<short commit>`,
files a new open `hitl` bead under the landed story's epic, writes the swap on it as
a hands step (nothing if the staged binary is already live; one backup of the old
one; install; restart; the health URL and `check` up to 12 times over about three minutes; the old binary
put back if they never answer) and sends the Governor one message on that bead's
channel. A build or filing that fails is tried again by each tick, three tries in all,
and then said on the landed story. A landing that left `dir` alone does nothing new.

The swap itself is automatic (mw-gq6.270), unless the table says `swap = "hands"`, which
keeps today's tap: the Governor's Approve on the card is then what runs it. With `swap =
"auto"`, the default, the home's next `mw dispatch` or `mw millhand tick` runs the staged
swap step itself, as the host's own user and with no tap, once no Talk is open: the Talk
is read from the Governor's last talk record `mw talk wait` heard, a turn that is under
30 minutes old, and a swap that finds one waits for the first tick after it ends, since a
restart in the middle of a Talk would drop his line. It never runs while another swap or
`mw postern inbox --apply` holds the inbox lock, it begins each staged commit at most
once, and a swap superseded by a newer staged one never runs. The result is said once on the
swap bead's channel: `backend <short> is live and answering`, or that the swap failed and
that the old backend was put back (the step does that itself when the health URL never
answers). A good swap closes the bead; a failed one leaves it open and `hitl`, the step's
output commented on it, and nothing retries it by itself. A host with no postern inbox
directory configured cannot take the lock, and keeps the tap.

The VPS standby that the front door falls back to is kept level too (mw-gq6.189). A table
that names `vps_host` (its name in `[hands_hosts]`) with `vps_stage`, `vps_live`,
`vps_service` and `vps_health` has the same landing copy the binary it just built to
`vps_stage/<name of vps_live>-<short commit>` on that host over the `[hands_hosts]` ssh
prefix, and file a second `hitl` bead under the epic whose one hands step swaps it in,
as a *root* step (the standby's unit is a system unit): the same already-live check, one
backup, install, restart, up to 12 tries at `vps_health` and the way back. A root step needs
the Governor's approval, so the standby's swap is always a tap, never the home's tick.
A copy that fails is a failed try like a failed build. `mw status` then says `standby
behind: <standby commit|none> vs <home commit>` when the two `/healthz` lines differ,
`standby level at <commit>` when they match, or `standby not checked (<why>)`.
With a `vps_health` set, `mw doctor vps-nginx` and `mw status` also want the VPS's `postern_api` upstream to carry that URL's host:port as a `backup` server, and say `standby <host:port> not in the upstream` with the line to add when it does not.

Only then: the worktree and its branch go, one line is appended to the seat's
ledger, that line and the seat's memory of the rig are committed in the vault,
the story is closed with the reason, `mw sync` brings the hosts level so that
the other host sees a closed story rather than a claimed one, and whatever is
ready here is dispatched.

The commit is exactly three paths — `seats/<seat>/ledger.md`,
`seats/<seat>/rigs/<rig>.md` and `runs/<story>/result.json` — and a fourth,
`runs/<story>/landing-error.txt`, when a landing failed (below), and
`runs/<story>/gate.log`, when the rig's tests failed (below) — named explicitly,
never `git add -A` and never `commit -a`, under a plain message naming the story
and signed by nobody. They are the only files a story is allowed to write in the
vault: mw wrote the first and the run record, and the Mayor writes the second from
what Builders propose in their closing comments (a session never edits it, but a
stray edit is committed all the same), so a close-out that left them uncommitted
would stop its own sync and every later one. The run record is committed so that the evidence behind a ledger
line's fuel travels to the other host with the line; `runs/<story>/boot.md` beside
it is never committed. Neither are the run's other leftovers — its result's
`.tmp`, `next-<n>.log`, `check-<n>.log` — nor the seats' dot
files beside the vault: the `.gitignore` `mw init` lays names each of them, so
git status of the vault is quiet after a run (features/vault_leftovers.feature).
`metrics/factory.jsonl` is committed, by `mw land` with the batch's records and by
`mw report send` with the day's line, and merged by union, so that a batch landed on
one host is in the history the other hosts read (mw-gq6.1462).
A run record that is not there is said so in the report,
and the other two are committed all the same. Anything else
uncommitted in the vault is still somebody else's to commit, and the sync's
vault half still refuses because of it, naming the file — the story is landed and closed all the
same, because none of that is undone. A close-out that lands nothing commits the
line it wrote saying so, for the same reason.

### Nothing here is signed by a machine

A seat outlives every session that occupies it, so the seat signs the work and
the model never does. That is enforced in three places, so that it does not
depend on any one of them:

- the session `mw` starts is given `--settings` with
  `attribution.commit` and `attribution.pr` set to the empty string and
  `attribution.sessionUrl` to `false`, which is how Claude Code's settings
  reference says to hide the `Co-Authored-By` trailer and the "Generated with"
  line it would otherwise add. It is passed as a JSON string rather than a file,
  so nothing is written into the rig's worktree for a session to commit by
  accident (*What a session may run without asking* is the other half of that
  same document);
- the Builder's kickoff prompt says it in words;
- `mw next` reads the messages of every commit it would land
  (`origin/<target>..mw/<story-id>`) before it merges anything, and refuses the
  branch if any line of any of them, ignoring case, starts with
  `Co-Authored-By:` or holds "generated with". This factory has one human, so
  there is no innocent second author. The story is marked `run=blocked`, a
  comment names the offending commit by its short hash and quotes the line, one
  "not landed" line goes in the ledger, the worktree and branch are kept, and
  `mw next` leaves with 1. Nothing is merged, so the branch is still the
  session's to amend.

A landing that fails — a push the remote refuses, a merge that will not go —
keeps the whole of git's error in `runs/<story>/landing-error.txt` and quotes it
in full, fenced, in the story's comment; the ledger row keeps its one line, the
first line of the error.

Tests that fail keep the whole of what they printed in `runs/<story>/gate.log`
(capped at 512 KiB, the first 128 KiB and the rest from the end, with a line
saying how much was left out). The refusal in the story's comment and the mail
to the Mayor list the failing tests by name first (vitest's `FAIL` and `×`
lines, go test's `--- FAIL:`, Playwright's `✘`; at most 20), then the last
lines; the ledger row names the first three.

The **merge slot** is an advisory lock (`flock`) on a file beside the rig's
worktrees, one per rig per host, and one more per epic branch: a step of
`epic/<id>` takes `<rig>.merge-slot.epic-<id>`, so it waits for the other steps
of that branch and never for a landing on main (mw-svhwiaj.9). It is a lock rather than a file somebody writes
their name in because the kernel holds it: an `mw` that is killed, runs out of
memory or has its terminal closed under it gives the slot back the moment the
process ends, so there is no stale slot to break by hand. A close-out waits for
the slot while its holder's process is alive, whatever the holder is doing (its
tests on a loaded host can take an hour), up to two hours in all; only a holder
whose process is gone is given up on after the per-holder wait. At the two hours
the story is not stopped: it keeps its claim, worktree and branch, is recorded
`run=close-out-again`, and the next dispatch tick runs `mw next <story>` alone in
its worktree, never a fresh Builder session (mw-gq6.467). Close-outs of one rig
take the slot first come, first served: each waiter keeps a ticket in
`<rig>.merge-slot.queue`, named by when its wait began, and only the oldest live
ticket tries the lock; a ticket whose process is gone, or older than the cap, is
skipped (mw-gq6.586). The queue is the same one the gate lock keeps.

The rig's tests are one more lock: this host's **gate lock**, an advisory
`flock` on `gate.lock` in `~/.local/state/mw`, one for the whole host whatever the
rig. A close-out takes it before the rig's tests, in the worktree and again on the
merged result, waits for the load to calm only once it has it, and gives it back
when its gate ends, passed, failed or errored. A suite fills every core, so two
side by side failed each other on test timeouts (mw-gq6.388). A close-out that
queued says so (`note    gate waited 7m for mw-xxx before the rig's tests`); a free
lock says nothing. Close-outs take it first come, first served: each waiter keeps
a ticket in `gate.queue` beside `gate.lock`, named by when its wait began, and
only the oldest live ticket tries the lock; a ticket whose process is gone, or
older than the cap, is skipped (mw-gq6.585). It is not the merge slot, which keeps
two close-outs off one rig's target branch. A gate lock that cannot be taken
within three hours of the wait beginning is said, and the tests run without it.

The two *hosts* take turns by the rig's **merge slot across hosts**, taken
around this host's own: a lease in the beads server's key-value store
(`merge-slot.<rig>`, for a step of an epic branch `merge-slot.<rig>.epic-<id>`:
holder, host, expiry), renewed while the close-out lands and given back after the
push. A close-out that finds the other host holding it
waits, and its report says so (`slot    waited 27m for laptop's landing of
lampas`); then it fetches before it merges. Before the slot existed, a host whose
merged-result tests took longer than the other host's landings never landed:
every push was refused, and the story stopped push-lost (mw-gq6.359). A lease
past its expiry is a holder that went away: it is taken over, and the report
names the holder and its age. A read or write of the slot that fails is tried
again every poll for two minutes, since the server's reach drops for seconds
under load (mw-gq6.391); a beads server that still cannot be reached then skips
the slot, saying on the report how many tries failed over how long, and the
landing goes ahead under this host's slot alone. Whatever race still gets past both is settled where it always was, by the
remote refusing the second push.

The ledger line is one row of the seat's table: the date, the story, the
outcome, the model and effort it was worked at, the fuel it burned, and a note
of which host ran it.

The fuel comes from the harness's own result JSON, and the fuel column names
which figure each number is, because the fields in that file do not all cover
the same span. The tokens are `modelUsage` — every model the session used, its
subagents included — totalled and broken out, and the column says **whole
session**; a file with no `modelUsage` gives up only its last turn's `usage`,
and the column says **last turn only** instead. Beside them are
`total_cost_usd` (a list-price equivalent for the whole session, not a bill on
a subscription) and the turn count and clock. A session that a background task
or a monitor woke leaves a result whose `num_turns` and `duration_ms` are the
last turn's alone — mw-gq6.33 ran fifteen minutes and its file says one turn
and 3.6 seconds — so on those lines the turns read **after the last wake-up**
and the clock is `duration_api_ms`, named **of API time**, which is the only
whole-session length the file holds. Why each field covers what it covers, with
the evidence from two real runs, is in
`docs/research/claude-code-result-json-fuel.md`.

The ledger is opened for append and never rewritten: there is no
code path in mw that can change a line a seat has already written. It is read
back for two things only — a report of what a seat has burned, and a close-out
run again, asking whether this story's line is in it already. See
`features/next.feature`.

If the landing succeeded and the **close** did not, the story is landed and
still open: the work is on the target branch, the ledger line is written, and
nothing of it is undone. `mw next` says so — `OPEN the story is landed but still
open` — leaves with 1, and dispatches nothing. Running `mw next <story-id>`
again closes it and carries on: the run that landed the story recorded
`run=landed` the moment the push succeeded, so a later run knows there is
nothing to merge, test or push, and it adds no second ledger line, because the
seat's ledger already names the story.

`mw dispatch` closes a landed story itself when its claim's session is dead and
its lease has run out, and does what the close-out never did: the ledger line, if
the ledger holds none that says it landed, the findings filed and the `Landed`
mail. Where there was no ledger line, the mail says the after-landing command,
the grist smoke and the Tester story were not run by the close-out (the command
is left out when this host's deployed mark holds the story's commits). Dispatch
runs none of the three.

### Checking a branch before the session ends

```sh
bin/mw check mw-gq6.8                # what mw next would refuse, printed; changes nothing
```

`mw next` tells a session its branch is refused only after the session has ended
and its fuel is spent. `mw check <story-id>` asks the same questions of the
story's branch while the session can still fix it: commits on the branch, none
signed by a machine, every formula step closed, the rig's tests passing in the
worktree. It prints each refusal in the words `mw next` would use, with the
detail `mw next` writes on the story (the steps still open, the commit, the
tests' last lines), and leaves with 1 when any check fails. It reports **every**
check that fails, not only the first: a session that fixes one and asks again
pays for the tests each time.

It treats a busy host as the close-out does (mw-gq6.379): it waits, up to the
close-out's bound, for the host's load to fall below its core count before the
tests, and tests that fail while the host was far over its cores (twice them or
more, mw-gq6.903) are run once more when it has calmed. Only a second failure is
reported, and the report says the tests ran twice and the load the first run
failed at, so a session does not spend turns, or a second full suite, proving a
failure was the host's load. A failure on a calm host, or on one busy but under
twice its cores, is reported at once, with no second run: of the desktop's 11
gates run twice, the 8 first failures under twice the cores all failed again. A
wait that ends with the host still far over its cores runs nothing, and a second
run that fails with the host far over again is not counted: a close-out hands the
story back for its close-out alone (`host-busy`), with no attempt spent.

Every check also writes its whole output to `runs/<story-id>/check-<attempt>.log`
in the vault (mw-gq6.380), a log named for its story that no other story's check
shares. `bin/mw check <story-id> --background` starts the check detached, prints
that log's path and returns at once, for a suite that outlasts a tool call's time
limit; the verdict is the last lines of the log when the check is done.

It is read-only. It writes no comment, run state or ledger line, commits nothing
in the vault, and asks git for nothing that writes — no fetch, no landing
worktree — so the commits are counted against `origin/<target>` as the
rig last saw it. It does not read the session's result, which is not written
until the session ends, and it does not try the merge, so a branch that passes
can still be stopped by a conflict or by the other host's work. The last formula
step is normally still open when a session runs it; the session's kickoff prompt
names the command and says so. See `features/check.feature`.

The two things it takes are the rig's merge slot and then the host's gate lock, around
the rig's tests only: a close-out's gate holds that slot, so a check on the same rig
waits for it (`waiting for the merge slot: held by ...` on stderr), and a close-out's
gate, of any rig, holds the host's gate lock, so a check waits for that too (`still
waiting for <host>'s gate lock, held by ... since ...` every minute), rather than running
its whole gate on top of the close-out's, where both fail from load (mw-gq6.906). Both
waits share nine minutes in the foreground, under a Builder's 600 s tool call (its default cap; see `builder_call`), and end in one
line (exit 0, nothing run) naming the holder, *your place N of M in the queue is kept for 10
minutes* and *run the same command again to go on waiting*: the check's ticket outlives the call
and the same command run again takes the same place, not the back of the queue (mw-gq6.939).
`--wait 40m` (and `--background`) is the long wait, ending in a wait-limit line to hand back
on; when the tests pass, the changed specs get as long again. `--no-slot` skips both waits;
`--part N` takes the merge slot as below and not the gate lock (see
`docs/dispatch-gates.md`).

### What a session may run without asking

The settings `mw` passes inline say one more thing:
`permissions.allow: ["Bash(bd *)"]` — every invocation of `bd`, the one program
a session must reach to work its story at all.

A session runs in `auto` mode with `--permission-prompts none`, so a second
model, the permission classifier, judges each command, and nobody is there to
answer if it says no. It has refused a session's own `bd close` as a write to an
external system — at random, on both hosts — and with nobody to ask, that
refusal is final: the story's steps stay open and `mw next` will not land it. An
allow rule is resolved before the classifier is asked, and a rule naming one
program stays in effect in `auto` mode (only broad ones, like `Bash(*)` or a
wildcarded interpreter, are suspended there).

It is the whole of `bd` rather than a list of subcommands, by the Governor's
decision: beads is this factory's own tracker, a session is *supposed* to write
to it, and a list would have to be kept in step with bd forever. It lives here,
in the rig, so both hosts get the same rule and nobody's personal Claude
settings are touched. Nothing else is allowed: everything a session does besides
`bd` still goes to the classifier.

One consequence worth knowing, because it is how Claude Code matches: a rule
must match **each subcommand** of a compound command on its own. `bd show x |
head -5; cat CONTEXT.md` is not covered by this rule — the `head` and the `cat`
are judged as usual, and a chain can be refused whole. Run `bd` on its own line.

### The bd a session runs rides out a passing fault

A session's `bd` is `mw bd` (mw-gq6.393): the session's line makes a directory
holding a script named `bd` that runs `mw bd`, puts it ahead of the real `bd` on
the PATH of the harness alone (not of the heartbeat or `mw next` beside it), and
takes the directory away when the session ends. `mw bd` runs the real `bd` and,
when it fails on a passing fault of the beads server (`dolt server unreachable`,
`connection refused`, `i/o timeout`, `write commit result indeterminate`), waits
and runs it again, 2s doubling to 20s, for up to two minutes. A `close` or a
`comment` that met a fault is read back first (`bd show`, `bd comments`), so one
that had landed is not written again; a comment that cannot be compared (from a
file) and a `create` are never run again. One fault is apart: Dolt's error 1213
(`serialization failure`, another client committed first) rolls the whole write
back, so any command, a `create` too, is run again, up to three more times after
about 1, 2 and 3 s plus up to a second at random; `mw`'s own reads and writes of
beads do the same (mw-gq6.2336). A server that stays down leaves with
bd's own status after saying `giving up` and the fault it met. A host with no
`bd` on its PATH keeps the PATH it had. `mw next` also tries the claim give-back
of an open-steps stop again on the same faults.

`mw bd` also waits before it runs `bd` (mw-gq6.568): the beads database takes
one writer, and a seat told by its prompt to run one `bd` at a time still ran two
side by side. It takes this host's turn (a flock on `bd.lock` in
`~/.local/state/mw/`, so two `mw bd` at once run one after the other) and waits
until no other `bd` and no `mw sync` is running (a `bd` working in the temporary
directory, a test suite's throwaway vault, is not counted), for up to two
minutes. A leading `--mw-wait <duration>` (or `MW_BD_WAIT`) changes the limit and
`0` waits for nothing; every other argument, bd's environment and its exit status
are the caller's. When the limit passes it runs no `bd`, exits 1 and names the
process it waited for, or the `mw bd` that held the turn. Seats and Clerks run
`mw bd <arguments>` where they would have waited for `pgrep -c -x bd` to read 0,
which the factory's own timers keep from ever passing. Feature:
`features/bd_retry.feature`.

`mw bd` refuses three writes to a story a Builder has claimed (in progress, or
holding a live claim lease), naming the claimer and writing nothing: a hold
(`--status deferred` or `blocked`), which would leave that run held mid-work
(mw-gq6.1129); `--status open`, which would let it be dispatched a second time;
and `--acceptance`, which was recorded at the claim, so `mw next` would refuse
the finished work (mw-gq6.2340; `mw note <id> --to-builder` tells the Builder
what changed). `--over-claim "<why>"` lets the write land, writes the why on the
bead as an `OVER-CLAIM:` comment and types it into the Builder's session. A bead
nobody has claimed, a closed one and one that cannot be read are written as
asked, and so is every other write.

### Who mw writes as

`mw` names itself on **every** `bd` it runs: `--actor mw@<host>`, from the
`host` key of the config file. It is not read from `$BEADS_ACTOR`, because the
same act is run from several environments that carry several names — a claim
from the dispatcher's shell or a timer, the close from inside the Builder
session that worked the story, which is signed `builder@<host>`. bd lets only
the actor that claimed a story close it, so a claim and a close under two names
is a story that lands and cannot be closed. A host with no `host` set is a plain
refusal before any `bd` is started.

`mw` is neither the Mayor nor the Builder on purpose: what `mw dispatch` and
`mw next` write down was decided by the machinery, not by a seat, and the
factory's history has to be able to tell the two apart. A session's own writes
are still signed by its seat — the harness sets `BEADS_ACTOR=<seat>@<host>`. The
decision and the alternative turned down are in
[ADR 0005](docs/adr/0005-mw-acts-under-its-own-name.md).

The vault commit `mw next` makes ("Close out <id>: <title>") is signed the same
way: git's author and committer are `mw@<host>`, given to that one `git commit`
with `-c user.name` and `-c user.email`. The clone's own `user.name` and
`user.email` are never touched, so a commit by hand there is still yours.

A story claimed by hand is closed by hand under the name that claimed it:

```sh
bd --actor root close mw-gq6.30 --reason "landed by hand"   # claimed as root
bd reclaim mw-gq6.30                                        # or take it over first
```

### What a host is told

`~/.config/mw/config.toml`, with `MW_VAULT`, `MW_HOST`, `MW_CAP` and
`MW_HOST_SILENT_HOURS`, `MW_HANDOFF_AT`, `MW_RIG_MEMORY_BYTES`,
`MW_DISPATCH_SYNC_TRIES`, `MW_DISPATCH_SYNC_WAIT`, `MW_PUSH_TRIES`,
`MW_PUSH_WAIT_SECONDS`, `MW_MAX_ATTEMPTS`,
`MW_MILLHAND_ROUTINE_MODEL`, `MW_MILLHAND_REVIEW_MODEL`,
`MW_NUDGE_AFTER_MINUTES`, `MW_NUDGE_SYNC_STALE_MINUTES`, `MW_POSTERN_BACKEND`,
`MW_POSTERN_FLOAT_SATS`, `MW_POSTERN_GOVERNOR_KEY`, `MW_POSTERN_KEY_FILE`,
`MW_POSTERN_SNAPSHOT_PATH`, `MW_POSTERN_VIEW_PATH`, `MW_POSTERN_CHANNEL`,
`MW_POSTERN_TRANSCRIBE_CMD`, `MW_BEADS_SYNC`, `MW_BEADS_BACKUP_MINUTES` and
`MW_HANDS_ROOT_HELPER` ahead of it:

```toml
vault = "/root/millwright-vault"   # the one beads database and the seats
host  = "vps"                      # which of the factory's hosts this is
cap   = 1                          # sessions running here at once (default 1)
host_silent_hours = 2              # how long another host may go unsynced (default 2)
retired_hosts = ["desktop", "vps"] # hosts the Governor retired: one line in mw status, skipped by mw doctor and the postern mirror; mw path set and mw file write host=auto for one, and a dispatch tick moves an open story pinned to one to host=auto (default none)
repath_no_room_minutes = 60 # how long a story's pinned host may have had no room before a dispatch tick that has room moves it to host=auto (default 60)
handoff_at = 180000                # the context size, in tokens, at which mw seat context says handoff (default 180000)
rig_memory_bytes = 8000            # how large the Builder's memory of one rig may grow before mw status says prune (default 8000)
beads_budget_bytes = 1500000000    # how large this host's .beads may grow before mw status warns and mw doctor's beads-size goes faulty (default 1.5 GB; raise it on a host that serves every rig's beads)
dispatch_sync_tries = 3            # how many times mw dispatch tries its sync when a name cannot be resolved (default 3)
dispatch_sync_wait = "15s"         # how long it waits between those tries (default 15s, at most 90s in all)
giveway_stale = "15m"              # how long a give-way marker may go unrenewed before the next dispatch tick lifts it (default 15m; MW_GIVEWAY_STALE)
giveway_tmux_sockets = ["mw-seat"] # tmux -L servers, besides the default one and $MW_TMUX_SOCKET, whose panes mw giveway looks at (MW_GIVEWAY_TMUX_SOCKETS, comma-separated)
push_tries = 4                     # how many times mw next tries a push in all after a fault at the remote itself (default 4: three retries)
push_wait_seconds = 20             # the base wait between those tries, which grow: half of it, then it, then half as much again; a fetch that meets a passing network fault, or loses a ref's lock to another fetch in the same checkout, is retried the same way (default 20)
max_attempts = 3                   # how many times a story is started in all before mw dispatch stops and mails the Mayor (default 3)
millhand_routine_model = "sonnet"  # the model of a routine wake, and of a wake by hand, of the Millhand (default sonnet)
millhand_review_model = "opus"     # the model of a review wake of the Millhand (default opus)
deputy_model = "sonnet"            # the model mw deputy brings the Deputy up on (default sonnet)
nudge_after_minutes = 60           # how long a claimed story may run with nothing mailed about it before mw nudge names it (default 60)
nudge_sync_stale_minutes = 20      # how stale another host's last sync may be before mw nudge names it (default 20)
postern_backend = "http://desktop.mw:8787"  # where the postern's backend is reached (default shown)
postern_float_sats = 100000        # the postern's float cap, in testnet satoshis, enforced on every send (default 100000, PROVISIONAL)
postern_governor_key = ""          # the Governor's compressed public key, as hex, the postern backend answers to (default empty)
postern_key_file = "~/.config/mw/postern.key"  # where the Mayor's postern key is kept, outside the vault (default shown)
postern_snapshot_path = "~/.local/state/mw/snapshot.bin"  # where mw postern snapshot writes the encrypted snapshot (default shown)
postern_view_path = "~/.local/state/postern/view.b64"  # the live view mw postern view writes and the postern backend serves (default shown)
postern_channel = "direct"         # how mw postern send delivers: direct to the backend, or chain, a funded transaction (default chain)
home_move_bead = "mw-43v9x"        # the bead the Governor's Move home tap, its start and result, is written on (default shown)
postern_transcribe_cmd = ""        # what hears the Governor's voice notes, the audio's path appended, e.g. contrib/postern-transcribe (default empty: none are heard)
beads_sync = "remote"              # remote (a copy of its own), backup (holds the one database) or shared (reaches another host's) (default remote)
beads_backup_minutes = 30          # on a backup host, how long between two backups of the one database (default 30)
builder_nice = 10                #  a Builder session and mw next's gate run under nice -n this, so a grist's scorer and model keep the CPU; 0 is off (default 10)
builder_jobs = 8                # the most test workers a Builder's tests and mw next's gate start at once (JOBS, GOMAXPROCS, VITEST_MAX_WORKERS), for a host that is also someone's PC; docs/research/desktop-shared-pc.md (default: no limit)
builder_test_runs = 2           # the most test runners the host starts at once across a gate's parts, an after-landing command and a Builder's test run through mw; the next one waits for a slot and says who holds it; builder_jobs caps the workers inside one run (default: no limit)
hands_root_helper = "/usr/local/sbin/mw-hands-root"  # what a root hands step is handed to, through sudo -n, on every host (default shown)

[sync]
beads_squash = false               # true lets the home's daily collection squash its beads history once it holds 50,000 commits and no backup got through for a day; it cannot be undone and erases the only copy while the backup is down, so only the Governor's word turns it on (default false)

[[dispatch.windows]]               # from 23:00 to 06:00 on New York's clock these stand in for the root keys (a window wraps midnight; mw config set cannot write it, paste it)
name = "night"                     # optional: mw status shows "cap 4: night window to 06:00 America/New_York"
from = "23:00"
to   = "06:00"
tz   = "America/New_York"          # a tz database zone, so a change of clocks is read; the first window that holds the moment wins
cap  = 4                           # and any of builder_jobs, builder_nice, room_load_per_core, room_min_free_mb, min_drive_free_gb, min_root_free_gb; a key it leaves out keeps its root value
# A story running when a window closes is not stopped; the lower cap holds back new starts. A malformed window is skipped, the root values apply, and mw doctor dispatch-windows names the key.

[rigs]
millwright = "/root/millwright"    # where each rig is checked out here

[tests]
millwright = "make test"           # how a close-out asks this rig if it is green

[changed_specs]
lampas = "npm run build && TZ=UTC npx playwright test --project=shots {specs}"  # run after the rig's tests on the tests/e2e/*.spec.ts files a story added or changed (default: nothing)

[related_tests]
lampas = "npm ci --no-audit --no-fund && TZ=UTC npx vitest related --run --passWithNoTests {files} && npm run typecheck && npm run lint && npm run build"  # the landing gate runs this in place of [tests], on the files a story changed (default: the whole [tests] line)

[shadow_suite]
lampas = 10  # on the home: the rig's first 10 landings on its related-tests line are each checked by its whole suite on the same commit, after the landing (default: none)

[always_run]
lampas = ["tests/unit/open-tutor-only.test.ts"]  # test files the related-tests line is given besides the changed ones, whatever changed (default: none)

[builder_gate]
lampas = "related"  # a Builder's own mw check runs the rig's [related_tests] line, on the files its branch changed, in place of the rig's parts; mw check --whole runs every part (default: the whole gate)

[named_tests]
millwright = "go test -tags beads_integration -run \"^($(echo {tests} | tr ' ' '|'))$\" ./..."  # run on the target branch alone, with {tests} the names of the tests a merged result failed (default: nothing, and a failure is always the story's)

[test_parts.lampas]                # optional: the rig's gate as parts, one table for a rig; see "A gate in parts" below (default: none)
"lint"       = "npm run lint"      # each key is a part's name, each value its command line, run in the worktree, in the order written
"vitest 1/2" = "TZ=UTC npx vitest run --shard 1/2"

[shadow_parts.lampas]              # optional: parts for a shadow run only, in place of [test_parts.lampas], written the same way (default: the gate's split)
"vitest 1/24" = "TZ=UTC npx vitest run --shard 1/24"
"vitest 2/24" = "TZ=UTC npx vitest run --shard 2/24"  # and so on to 24/24, with every other step the gate's split has (install, lint): a part left out is not run

[after_landing]
millwright = "make build"          # run in this rig's checkout once a landing has moved it (default: nothing)

[after_landing_limit]
postern = "20m"                    # how long that command may run before it is stopped, per rig (default 5m); see docs/site-deploy.md

[after_landing_deploy_step]
postern = 4                        # the step of that command (split on &&, counted from 1) after which the rig is deployed; later steps may fail and the deploy stands (default: the whole command)

[backend.postern]                  # a rig whose backend the home runs; leave it out for none (see mw next)
dir = "server"                     # a landing that changed anything here stages the backend (default server)
build = "go build -o {out} ./cmd/postern"  # run in dir of a throwaway worktree; {out} is where the binary goes
stage = "/home/jwhite/.local/share/postern"   # built binaries wait here as <name of live>-<short commit>
live = "/home/jwhite/.local/bin/postern"      # the binary the service runs; only the approved hands step touches it
service = "postern-backend"        # its systemd user unit
health = "https://postern.example.org/api/healthz"
vps_host = "vps"                   # optional: the VPS standby is kept level too (see mw next); with vps_stage, vps_live (full paths), vps_service (a system unit) and vps_health (its /healthz URL)
check = "/home/jwhite/.local/bin/backend-smoke"  # optional; run once the backend answers, 60 s at most; if it fails the step fails but the new backend stays. A command that reads `mw postern inbox` is left out of the step: the step runs inside that pass

[hands_hosts]                      # how this host reaches another host a hands step is for; leave it out to run steps for this host only
laptop = "ssh laptop"              # an ssh prefix, split on whitespace
vps = "ssh mw@allmymind.org"       # a NON-root login: over a root login a user step would run as root unchecked, so mw refuses it

[watch]                            # what mw watch looks at; leave it out to watch nothing
ssh = "vps"                        # the name ssh knows the watched host by
host = "vps"                       # its name in beads
outside = ["https://one.example", "https://two.example"]
blog = "https://blog.example.com"  # optional: the blog answering is a sign of life

[doctor]                           # what mw doctor checks; leave it out for the shipped defaults
units = ["mw-dispatch.service", "mw-millhand-tick.service", "mw-millhand-review.service", "mw-doctor.service"]
state_dir = "/root/.local/state/mw-doctor"  # default: ~/.local/state/mw-doctor
reach = ["api.anthropic.com:443", "github.com:443"]  # default; what the wifi check tries to reach
powershell = "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe"  # default; wifi check's Windows-backed sign
```

Each `npm ci` and `npm install` that a gate, its changed specs, a new worktree or
a landing's generator runs has 10 minutes (mw-gq6.2322). One still running then
has its whole process group ended and is run once more (in a command line, by
running the line again); over the bound a second time, it is a fault of the host:
a close-out hands the story back for its close-out alone (`host-busy`), with no
attempt spent, and a batch leaves its stories queued. Only a plain `npm ci` or
`npm install` in the line is timed, not one a script or `make` target runs.

A rig a story names but this host has no checkout of is said so plainly, and the
story is left for the host that has it. A rig `[tests]` does not name is checked
with `make test`. The `[tests]` line is also what a session working that rig may
run without being asked — the whole line, and each side of a top-level `&&` on
its own. A rig `[changed_specs]` names gets a second gate for end-to-end specs
its `[tests]` line does not run (mw-gq6.366): after the tests pass, `mw next`
and `mw check` read the `tests/e2e/*.spec.ts` files the story's branch added or
changed since its merge-base with the target branch, put them where the line
says `{specs}`, and run it with `/bin/sh` in the worktree — and again on the
merged result when merging made a merge commit. No such file, no run. A spec the rig's `timing_tests` name runs only in the
nightly timing job (mw-gq6.682): it is left out of the line's `{specs}` (and a
timed file of the related-tests line's `{files}`), and the gate log says
`left out: timing test, runs nightly`. A failing
run refuses the landing as `tests-fail` (`merged-tests-fail` on the merged
result), naming the specs. A rig the table does not name lands as it always did.
`mw land` runs it too (mw-gq6.627): under the batch's one gate lock, after the
batch's `[tests]` run has passed, once, on the batch's merged result, with the
union of the specs the batch's stories added or changed; the command and its
output follow the tests' in the batch's `gate.log`, and a failing run holds the
batch exactly as failing tests do (the one fixer included).

A rig `[related_tests]` names has a shorter gate (mw-gq6.601): at the landing gate,
`mw next` and `mw land` run that line in place of the rig's `[tests]` line, with
`{files}` replaced by the files the branch added, copied, modified or renamed since
its merge-base with the target branch (the diff `{specs}` is read from), each quoted
for the shell. A batch is given the union of its stories' files; the version a
landing raises is left out of them, since a test runner relates `package.json` to a
great part of the tests. The same line is used wherever the gate runs the rig's
tests for a landing: in the worktree, in the throwaway worktree where a batch rig's
failure is run again with the target merged in, on a merged result, and on a batch
after its fixer. A batch of a rig whose gate is also named as parts
(`[test_parts.<rig>]`) runs this line and not the parts (mw-svhwiaj.2); a single
story's close-out of such a rig runs the parts. A branch that only deleted files
leaves nothing to name: the `[tests]` line is run (by a batch of a rig with parts,
the parts), and `mw next` says so on stderr. `mw check` (but for a rig `[builder_gate]`
names, below), `mw suite` and a rig the table does not name run the whole `[tests]` line, so the nightly suite
(`mw suite <rig>`) still runs everything once a day. For vitest, end the line's test
command with `--passWithNoTests`, so a story whose files no test is related to does
not fail the gate for it. A test that finds its files by scanning folders (`readdirSync`) is imported by none of
them, so a line that follows imports never selects it, and a story that breaks the rule it
guards lands green. `[always_run]` names such tests, a list or one string with commas, by rig
(mw-gq6.871): the gate gives the line those that the checked-out tree holds after the changed
files, each once, and a failing one refuses the gate like any other. A branch that changed no
file still runs the whole `[tests]` line. A Boost copies `[related_tests]`, `[always_run]` and
`[data_parts.<rig>]` from `hosts/boost-config.toml` (mw-svhwiaj.39), so it gates as the home does;
write `[always_run]` there as a list, since `mw config export-boost` refuses a string. The way back
is to delete the line, on each host: deleting it on the home does not delete it on a Boost
(docs/boost-bootstrap.md).

A rig `[builder_gate]` names with `"related"` has the same line in a Builder's own check
(mw-svhwiaj.3): `mw check <story>` gates the story by it, on the files the branch changed, as
one part named "reached", in place of the rig's parts. The check's first lines say so and how
many files changed; `mw check <story> --part 1` runs the line, by a process of its own that
outlives the call, `--part 2` is refused, and `mw check <story>` then gives the verdict. What
the line runs besides the tests (a typecheck, lint, a build) runs with it. `mw next` trusts a
pass at the branch's tip, in a queue or a landing. `mw check <story> --whole`, with `--part N`
for each part, runs every part of the rig's gate instead, and a rig that lands in batches trusts it as
before the key; neither's pass is read as the other's. A story inside the rig's `[data_parts]` paths keeps its data scope. A
branch that leaves no file for the line, and a rig with no `[related_tests]` line in force on
the host, are gated whole, and the check says why. Set it with `mw config set
builder_gate.lampas related`; the way back is to delete the key. See
`features/builder_gate.feature` and docs/dispatch-gates.md.

A step of an epic branch (its branch is `epic/<epic id>`) is checked the same way with no key
(mw-svhwiaj.10), when the rig names a `[related_tests]` line: the line is given the files the step
changed since the epic branch, since the story that lands the epic on main runs the whole gate.
`--whole` runs every part for one step, and the way back is to delete the rig's `[related_tests]`
line on each host. See `features/epic_reached.feature`.

Main's own red (mw-gq6.645). When the rig's tests fail on a story's merged result (or
in its worktree, or on a batch), and the rig names a `[named_tests]` line, `mw next`
and `mw land` first run just the tests that failed, by name, on the target branch
alone, in a clean throwaway worktree of `origin/<target>`; the time that took is a note
on the ledger line. If the target fails the same tests, the failure is main's: a story
is not sent back, not refused and not counted as an attempt, but held, waiting on the
open bug whose description names the failing tests (else on a new held `[bug]` that
`mw next` files for the Mayor), as `run=close-out-again` with `mainred=<bug>`; the
Mayor's mail is headed `Main is red:`, and goes only when a bug awaits the Mayor's
release (one filed now, or deferred). With every carrier open or in progress the hold
is told on the story alone (mw-gq6.2371). The next dispatch tick after that bug is closed
runs the story's close-out alone again, with no new Builder session. A batch that goes
red on main's red starts no fixer and is held. If the target passes them, the story
is blamed, but for a failed gate on a story's merged result (next paragraph). A rig the
table does not name is never asked. `mw check`
makes the same run, to say the failure is main's. The test names are those the
failed run printed, each once, given to the line quoted, in a form the line can run alone
(mw-gq6.934): go test's `--- FAIL: TestX/sub` is `TestX`; Playwright's
`[shots] › tests/e2e/x.spec.ts:106:7 › title` (the list reporter's `✘` line, or the `1)`
header of a failure's detail, a retry the same test) is `tests/e2e/x.spec.ts:106`, which
`playwright test --project=shots tests/e2e/x.spec.ts:106` runs by itself; vitest's
`FAIL src/a.test.ts > title` is the file, `src/a.test.ts`, which `vitest run` runs whole. On the
target a Playwright test is asked for at the line its title is at in the target's spec file, not the
branch's line, which a branch that added a line above it has moved (mw-gq6.967); a test whose title
the target's file does not hold is labelled `not on main: the branch added it` and not asked. A
rig whose tests are of more than one kind sorts the names in the line itself, by what they
look like (a `.spec.` file is Playwright's, a `Test…` name is go test's, any other is
vitest's). A Playwright and vitest rig, as a line of `[named_tests]`:

```toml
lampas = 'npm ci --no-audit --no-fund || exit 1; set -- {tests}; v=; p=; for t in "$@"; do case "$t" in *.spec.*) p="$p $t";; *) v="$v $t";; esac; done; r=0; [ -z "$v" ] || TZ=UTC npx vitest run $v || r=1; [ -z "$p" ] || { npm run build && TZ=UTC npx playwright test --project=shots $p; } || r=1; exit $r'
```

A rig with a Go server too (postern) adds a third kind to the same line: `Test*) g="$g $t";;`
in the `case`, and `[ -z "$g" ] || { cd server && go test -run "^($(echo $g | tr " " "|"))$" ./...; } || r=1;`
before `exit $r`. The way back for any rig is to delete its line from the table.

Alone on the merged tree too, before the send-back (mw-gq6.2209). A test that is only slow
under load fails in the whole suite of a busy host and passes alone on a calm one, so when a
story's merged result fails and the target passes the failing tests, `mw next` runs them by
name once more on the merged result itself (the same target commit, the branch merged by the
rig's rules), in the same gate turn and under the same bound. If they fail there too, the
failure is the story's: the story is sent back once to fix the merged tests, as before. If they
pass there, it is no verdict on the story: after the wait for a calm host the gate on the merged
result is run again whole, once. If that passes, the landing goes on, and a note names the
tests, the load and the time of both gate runs. If it fails, the close-out stops as
`merged-tests-fail` saying the tests passed alone on the merged tree, and the story's one
send-back is not used. A held or closed bug of the rig that names one of the tests is named in
a note, so that the Mayor can release it. When the run on the merged tree cannot be made (no
room, cut at its bound), the story is blamed as before and a note says why. A batch's gate
makes no such run: the branch of a batch is set aside or fixed by its own rules.

A send-back's claim (mw-gq6.2222). Once the session a story is sent back to has started (to fix
the merged tests, or to rebase a conflict), a story that is not in progress, as a held story
landed by hand is, is put in progress under this host's claim, so that `mw note --to-builder`
reaches the session. A closed story, and one held over its claim since, are left as they are.

A send-back mails the Mayor nothing (mw-gq6.2334): `mw` is handling it already, and it is told
in the story's comment, its run state, the ledger line and the report. A send-back that cannot
be made, and a story that stops after one, are mailed as any stopped close-out is.

A gate in parts (mw-gq6.567). A Builder's tool call is cut off after 600 seconds by default, and
`mw check`'s whole-gate run, or a gate waited on in the background, can outrun that
on a loaded host. A host names such a rig's gate as parts in `[test_parts.<rig>]`
(each key a part's name, each value its command line, in the order written; the
`[tests]` line stays the whole gate that `mw next` runs at close-out). The Builder then
runs `mw check <story> --part N` once for each part, each as a call of its own: it runs
part N alone in the worktree, takes the rig's merge slot around it unless the part only
runs tools in the worktree (`npm ci`, `npm run typecheck|lint|build`, `npx vitest`,
`go build|vet|test`, steps joined by `&&`; anything else keeps the slot), waits for a calm host
first (up to nine minutes, as a whole check does) and runs nothing twice, and keeps what the part said, and the commit it ran at, in
`runs/<story>/check-<attempt>-part-<N>.log`. A last `mw check <story>` with no `--part`
runs none of the gate: it reads those records, passes when every part passed at the
branch's tip, and otherwise names each part that failed or has not been run at this
commit, with the `--part` call that runs it (a part that waited on the slot says by whom and
since when: a wait, not a failure). A part waits nine minutes for the slot, saying every
minute who holds it and since when, and then tells the Builder to run the same part again;
the second such hand-back on one part in one attempt is counted once. A new commit makes the earlier records
stale. A rig with no `[test_parts.<rig>]` table, or a host that cannot keep the records,
runs its tests whole, and `mw check <story>` with no `--part` waits for the slot the same nine
minutes, saying every minute who holds it, and ends in one line naming the holder and the
command to run again (`mw check <story>`), counted once when repeated in one attempt (mw-gq6.817).
A rig `[after_landing]` does not name has nothing run after a
landing (but for `millwright`, below); the table is for a host whose timers run a binary built in a rig's
checkout, which a landing leaves one commit stale until the command rebuilds it.
The command is one line, read by `/bin/sh` in the rig's checkout like a `[tests]`
line, and is stopped after five minutes, or after the time the rig has in
`[after_landing_limit]`. `[after_landing_deploy_step]` names, per rig, the step of
that command (its `&&`-joined steps, counted from 1; `postern = 4`) after which the
rig is deployed: when that step has passed, the rig's deployed mark is set at the
checkout's commit and any failed-deploy mark is cleared, even if a later step (shots,
say) fails. The after-landing still fails, its line saying `deployed at 027f977 (step 4
of 6); step 5 of 6 failed: npm run shots: ...`, and `mw verify` says `deploy OK`.
A value that is not a step number from 1, or that is past the command's last step, is
refused with a line naming the rig and the value; a rig the table does not name is
marked only when its whole command passes (mw-gq6.866).

That same command keeps the host's mw level without a landing of its own
(mw-gq6.183): on a host that names one for `millwright`, every `mw millhand
tick` first fetches that rig, fast-forwards a clean checkout that is behind
origin's `main` and runs the command in it, and says so once in the tick's line
(`self-update: millwright 027f977 → bfd385c, built`). A dirty checkout, one on
another branch or one with commits of its own is left exactly as it is, and the
line says why. A build that fails leaves the old `bin/mw`, is said in the line
and is tried again by the next tick (the commit last built is kept in
`~/.local/state/mw/built-millwright`). After a build that succeeds it restarts the
running `mw-view-follow.service` and says so in the line. A dry run builds nothing. The command
is stopped after five minutes, so the tick's unit allows ten.

On the home the same look also keeps the formulas live (mw-gq6.314): bd pours
the vault's `.beads/formulas`, so once the checkout is level with origin's `main`,
`formulas/*.formula.json` that differ from the vault's copies are copied in and
committed in the vault as `Install formulas from millwright <short sha>`, then
pushed (a push that fails is left for the next `mw sync`). Copies already equal
make no commit, and a vault with uncommitted changes under `.beads/formulas` is
left alone, the line saying so. The way back is `git revert` of that vault commit.

**The home deploys the other rigs too** (mw-gq6.562). A story of an app rig that
lands on a cloud box moves only that box's checkout, and the box names no
`[after_landing]` command for the rig, so nothing deployed it: the live site stayed
on the old version until a later landing of the same rig happened on a host that
has one (postern 0.8.11 landed on cloud1 and was not live). So on the home, the
same look also goes through every other rig its `[after_landing]` table names: a
clean checkout on `main` that is behind origin is fast-forwarded and the rig's command
run in it exactly as `mw after-landing <rig>` runs it (the rig's after-landing
lock, its `[after_landing_limit]`, one more try after a passing network fault),
and the line says `self-update: postern 027f977 → bfd385c, deployed by the home:
after landing: <command>: ok`. A checkout that is dirty, on another branch or has
commits of its own is left alone and said once (the reason is kept in
`~/.local/state/mw/built-<rig>.left`; it is said again if it changes). What is
deployed is decided by a per-rig **deployed mark** (mw-gq6.564), the commit the
last passing after-landing run on this host ran at (`~/.local/state/mw/built-<rig>.deployed`;
`mw after-landing <rig>` and a landing's own deploy set it too): a rig whose checkout
HEAD differs from its mark is deployed even when the checkout did not move this tick
(a hand fast-forward, a deploy that failed or was cut off). A rig with no mark whose
checkout is level has the mark set to HEAD **without** deploying, and the line says
so once: a deploy the Governor holds or runs by hand is his. A deploy that fails is
said with the `mw after-landing <rig>` to run by hand, is tried once more by the next
tick (`the home's deploy failed again`), and is then left, said, until HEAD moves.
A host that is not home does this for no rig but `millwright`. The tick unit and the
dispatch unit stop at 45 minutes, above the largest `[after_landing_limit]` (postern's
20) plus the build before it, so a deploy is not cut part way. A landing on a host that
names no command for the rig says `after landing: handed to the home (<home host>)`
in its report and mail instead of `none`. `mw millhand tick --dry-run` moves nothing
and says for each rig the host names a command for (`millwright` too) whether its
checkout is level with origin's `main`, as the last fetch saw it.

`mw dispatch` does the same look first (mw-gq6.184), once it holds the dispatch
lock and before it syncs, so a host that dispatches and runs no Millhand tick
keeps its `mw` level too; it prints the same `self-update:` line. A host that runs
both ticks builds a commit once, because both keep the one built marker. The
dispatch unit's `TimeoutStartSec` is 45 minutes for the same reason.

**How each host's mw is rebuilt** (mw-gq6.521). A host's `mw` is `bin/mw` of its
own checkout of the millwright rig, linked into `~/.local/bin` by
`scripts/install.sh`; nothing rebuilds it but the `[after_landing]` command, run by
a landing of a millwright story on that host and by the self-update above (every
`mw dispatch` and `mw millhand tick`). A Boost's config copies no
`[after_landing]` table (`hosts/boost-config.toml` has none), so for a while a Boost
kept the `mw` it was bootstrapped with: cloud1 worked a story to 145 turns,
twenty-five past the cap that had landed the night before. The rule is now: **a
host whose `[rigs]` table has `millwright` and whose `[after_landing]` table has no
`millwright` key runs `make build` for it**, with the host's own Go, on a landing
and on the self-update, so every host's `mw` follows origin's `main` within one
dispatch tick. A host that wants none says so with `millwright = ""` (an explicit
empty entry runs nothing); one that wants more writes its own command, as before.
A host with no millwright checkout runs nothing.

`mw sync` leaves the short commit its `mw` was built from under
`host.<name>.mw_commit`, beside `last_sync`, and `mw status` prints it under each
host in OTHER HOSTS, beside the sync line: `mw 243b096`, or `mw 74016ca · behind main
(b3273a6)` when main (this host's `origin/main` of the millwright checkout, as last
fetched) is not that commit. A host that left no commit is called behind main too:
its `mw` is older than the note. Main unknown says nothing of any host.

Every kind of host, and how its `mw` is rebuilt (mw-gq6.632; `mw status` shows the
commit of each, 2026-10-20: laptop and desktop level with main, cloud1 and cloud2 a few
landings behind, cloud3 left no commit, vps asleep):

| Host | Its `mw` is built | Kept level with main by |
| --- | --- | --- |
| Laptop (home or not) | `make build` in its own checkout, linked by `scripts/install.sh` | a landing of a millwright story on it; the self-update of `mw dispatch` and `mw millhand tick`; `mw after-landing millwright` by hand |
| desktop Boost | `contrib/boost-bootstrap.sh`, which runs `install.sh` | the same self-update, the default `make build` or its `[after_landing]` line |
| cloud box (cloud1, 2, 3…) | the same bootstrap, run by cloud-init on every box made, from Ubuntu or from a snapshot | the same self-update; and the bootstrap, which fast-forwards an existing millwright clone to `origin/main` and builds `mw` before the box takes a story, and writes `millwright = "make build"` into `[after_landing]` |
| VPS | by hand with `scripts/install.sh` (its config names `millwright` under `[rigs]` and no `[after_landing]`) | the self-update, when its dispatch or millhand tick units run; none otherwise, so `mw status` names it behind main |

A box made from a snapshot carries the `mw` and the millwright clone the snapshot was
made with, and until mw-gq6.632 the bootstrap, which cloud-init runs on every box, left an
existing clone as it was (`already cloned (not updated)`), so such a box began on the
snapshot's `mw` and had only the self-update to bring it level: cloud1, made 2026-10-19
from a snapshot, had no `mw check --part` (landed 2026-10-18) when a Builder asked for it
the next night. The bootstrap now fast-forwards the clone and builds before the box takes a
story. Run `contrib/boost-bootstrap.sh` again on a box that is behind and it is level.

## Landing a rig's stories in batches

A rig whose file in the vault says `landing = "batch"` (plans/0117, Land Rush)
does not land each story by itself: `mw next` queues it (its branch pushed as
`mw/<story>`, run=queued), and `mw land <rig>` lands the queue (the keys, the fixer's rules, the stop rule and the way back:
`docs/land-rush.md`):

```sh
mw land lampas --dry-run   # the batch it would make, oldest queued first; nothing else
mw land lampas             # merge, test once, push main only when green
```

In a landing worktree detached at the target branch as the origin has it, the
queued branches are merged oldest queued first by the rig's union rules; one
that does not merge is set aside with git's conflict list and stays queued. One
that does not merge into the target alone either (a trial merge without the other
stories) conflicts with main, not the batch: no later batch can clear that, so it
is handed back to a Builder to rebase at once, unless nothing merged and the batch
is given its fixer. A story set aside a second time, for any reason, is handed
back too. The one exception is a merge git would not make with no file in
conflict (a lock left behind, a full disk, an unrelated history): that is no
verdict on the story, which is set aside uncounted and stays queued. The
version is raised once, with one changelog entry per story, and the rig's tests
run once on the batch under the host's gate lock and calm rule. Only when they
pass is main pushed, a fast-forward: each story is closed run=landed with a
ledger line naming the batch, a chain stamp and a Landed mail, and the
after-landing command and the grist smoke run once. A red run pushes nothing:
the batch is held, every story stays queued, and the Mayor is mailed each story
and why. What each batch did is kept under `runs/batch/<rig>/<n>/` in the vault.
On a batch rig nothing but `mw land` pushes main. See
`features/batch_land.feature`.

**One fixer per batch** (Land Rush 5). A batch with a branch set aside for its conflicts,
or whose tests are red, is given one fixer: a Builder session in the batch's landing
worktree, on the rig's `batch_fixer_model`, `batch_fixer_effort` and at most
`batch_fixer_turns` turns, named `batch-<rig>-<n>` (its run under `runs/batch-<rig>-<n>/`).
Its boot file names every branch, which merged, git's conflict list and the tests' last
lines; a host with no room for it is waited for (`batch_fixer_room_wait_minutes`, above);
it may merge what was set aside, keep both intents and fix code or tests, and may
not push, revert or drop a story's change, or delete, skip or loosen a test without
saying so on that story. It comments on each story it touched. mw land waits for it,
then runs the tests on the batch itself: green lands it, with "resolved by the fixer" in
each affected ledger line and the fixer's word on the cause recorded unbisected; red
holds the batch and mails the Mayor, and no second fixer is started.

**The follower lands the queue when it is due** (Land Rush 4). The home's follower
(`mw events follow`) springs the job `batch-land@<host>`, on the home only, never on the
Boost: for each of this host's rigs that lands in batches, it runs `mw land <rig>` once the rig
has `batch_min` stories queued and the oldest has waited `batch_every`, or at once when
`batch_max` are queued. A rig flipped back to `landing = "each"` with stories still queued
has them landed one at a time, oldest first (`mw land <rig> --one`), until none remains. One
rig at a time, never two at once; a batch that was held is not tried again until `batch_every`
has passed. The job's `scheduled` event names the rigs and the counts
(`landing of lampas (3 queued)`).

## Keeping an epic's branch level with main

`mw epic level <epic id>` merges a rig's main into `epic/<epic id>` (`docs/epic-branch.md`), the branch an
epic's stories build on each other on, so that a branch open for days does not meet all of main at its end:

```sh
mw epic level mw-fi2wq9i                # in every rig here whose origin has the branch
mw epic level mw-fi2wq9i --rig lampas   # in one
```

The merge is made in a throwaway worktree cut from the branch as the origin has it, by the rig's own merge
rules. The rig's `[related_tests]` line then runs on the result, given the files the epic changed and none
that only main did, under the host's gate lock and once a busy host has calmed; a rig with no line runs its
tests. Green is pushed, never forced, under the branch's own merge slot. A push refused because a step
landed meanwhile is tried once more from the new tip. A conflict or a red run pushes nothing, exits
non-zero and mails the Mayor the files or the tests, once a UTC day for each branch; the epic's steps go on.
A branch that already holds main, or whose epic is closed, is left alone. So is one whose landing story
(labelled `epic-landing`) is claimed or queued for a batch, which merges main itself: the command says so in
one line naming the story, and the next look tries again.

The home's follower does it by itself, once a UTC day for each branch that lacks commits of main (the job
`epic-level@<host>`; it looks every hour). `mw config set events.epic_level false` turns that off, from
the job's next look. See `features/epic_level.feature`.

## Recovering a story after a refused landing

```sh
bin/mw retry mw-gq6.8
```

`mw retry` is the hand recovery a refused landing used to take a person several
steps to run, as one command. It is run on the story's own host once its
session has ended — typically right after `mw next` has refused its landing.
It refuses, changing nothing at all, at the first of these that does not hold:

1. the session named on the story must not still be **running**;
2. a worktree a session left dirty is **committed** onto its branch, under a
   plain message naming the story and the attempt;
3. the branch's commits ahead of the target are **bundled** into
   `runs/<story>/attempt-<n>.bundle` in the vault, and the bundle must verify;
4. the vault must **accept and push** that bundle.

Only once all of that has held are the worktree and branch taken away — the
worktree never forced, and the branch deleted safely (`git branch -d`) and
forced (`-D`) only when that refuses it — and the claim given back with the
story set open again (not merely unassigned: a story left `in_progress` is
never offered to a dispatcher). One comment is left on the story naming the
branch commit the bundle captured, where the bundle is, and the commit the
vault pushed it as.

It never resets a story's attempts count, and a story whose own attempts reach
`max_attempts` is refused with "attempts exhausted" rather than retried
— resetting the counter by hand is what allows another attempt. Its own are
the attempts `mw cause` named `code`, or named nothing: `mw cause` keeps each
class against the attempt it was named on (`attempt_causes`), and an attempt
named `test`, `tooling` or `process` failed for what is not the story's code
and does not count (mw-gq6.450). The refusal says how many counted and names
the ones that did not, with their causes; `mw status` shows `attempts N (M own)`
when the two differ. `mw dispatch`'s own gate still counts every attempt.

A story labelled `hitl` is still retried and its claim still given back, but
dispatch passes a `hitl` story over, so the report adds a line naming the label
and the cure: `bd update <id> --remove-label hitl`. See `features/retry.feature`.

### The next attempt continues the branch (mw-1ljpo9.7)

An attempt `mw next` refused at the gate or the merge (`tests-fail`,
`merged-tests-fail`, `merge-conflict`), or stopped at its turn cap or with steps
open, is most of its story already. `mw next` records it (the bd kv note
`continue.<story>`, the attempt as its value), `mw retry` then keeps the branch
and takes only the worktree away (the bundle is still made), and the dispatch that
takes the story again keeps the branch as `mw/<story>-attempt<N>`, cuts the new
worktree from it and rebases it onto the target, so the fix is a delta, not a
rebuild. The boot tells the Builder `You continue attempt N's branch: read git log
first`. A branch that does not rebase cleanly is put back and the worktree cut
from the target after all, and the boot says so, naming the kept branch. A branch
refused for what is in its commits (a signed commit) is not continued.

An attempt that left no refusal and no note, its close-out killed or its session
dead, is continued the same way when it left work (mw-gq6.537): `mw retry` commits
what the worktree holds, bundles it, keeps the branch and leaves the note itself.
Which attempts keep their branch, in one sentence: those with work on the branch
or in the worktree, unless `mw next` refused them for what their commits hold, or
`--from-main` was given. See `features/retry_died_attempt.feature`.

`mw retry --from-main` deletes the branch and clears the note, so the next
attempt starts from the target, as before; `retry_from_branch = false` under
`[next]` in the config file is the rollback for every story. See
`features/retry_from_branch.feature`.

`mw retry --hold` (mw-gq6.597) gives the claim back and leaves the story held,
never open, in the one write, so no dispatch tick takes it and a plain `bd close`
can finish it. It is for a story `mw next` stopped before it gave its claim back,
that is to be closed or looked at, not worked afresh; run it on the claiming host.
`mw release` lets a held story through again. See `features/retry.feature`.

## Running a rig's whole suite

A story's gate runs the rig's `[tests]` command and only the e2e specs the
story changed (`[changed_specs]`), so a landing can break a test nobody touched
and no gate sees it (mw-8w7xb7). `mw suite <rig>` runs the whole of it on the
head of the rig's origin: a fresh detached worktree named `suite-<rig>` beside
the story worktrees, removed after; the `[tests]` command, then the
`[changed_specs]` command with `{specs}` replaced by nothing. It spends no
tokens and refuses a rig with no `[tests]` entry.

It waits first, up to `--calm-bound` (default 2h), for the host to be calm by
the rule the close-out's gate uses (load under the core count), and runs
anyway when it never is, saying so. Each test file that failed is run once more
alone: the one unit runner step of the `[tests]` line (`npm test -- <file>`,
vitest, jest) with the file, not the line's other steps, or the `[changed_specs]`
command with just that spec; a `[tests]` line with no such step has the file marked
recheck void, not run again and not filed. A file that fails twice is a failure; one that
passes alone is flaky. The whole output goes to
`runs/suite/<rig>/<UTC date>.log` in the vault and a summary (main's sha, start,
duration, load at start, each failing file with its first failing test and
first error lines, flaky or not) to `<UTC date>.json`, both committed in the
vault. Exit 0 when everything passed, 1 when any file failed.

A rig's file `rigs/<rig>.toml` may say `builder_call = "55m"` (10m to 55m; anything else is
refused with its line number): every story session on that rig is started with `BASH_MAX_TIMEOUT_MS`
set to it, so a Builder may make one foreground Bash call of that length (the harness's default cap
is 600 s), and `mw check` reads the variable and waits inside the call, spending it less 50 s, where
it would otherwise end at 540 s with a line to run the same command again. 55m is the longest, so
that the one-hour prompt cache outlives a call. Seats' sessions are not given it. The way back is to
delete the line from the rig's file and commit it: the next session starts as before. An older `mw`
refuses a rig file with a key it does not know, so write the key only when every host's `mw` holds
this change.

A rig's file `rigs/<rig>.toml` may say `nightly_suite = true` and
`suite_epic = "<bead id>"`. `mw suite` reads `suite_epic` only with `--file`:
for each failing file it files one held `[bug]` under that epic (labels
`bug,suite`, the epic's path keys and `files=<file>`), or, when a bead under
the epic that is not closed, labelled `suite`, already names the file in its
title, appends a dated comment to it and files nothing. One mail to the mayor
then names each bead with its file, new or commented (subject `Suite: <rig>
main <sha>: <n> failing`, or `all pass`). A rig with no `suite_epic` is refused
with `--file` before anything runs; without `--file` nothing is filed and no
mail is sent. See `features/suite.feature`.

**A bug is re-checked before it is dispatched** (mw-gq6.414, mw-gq6.775). A story that landed after a
bug was filed (or after the nightly suite's sha) may have fixed it already. Before `mw dispatch` claims a
bug (a story labelled `bug` or whose title opens `[bug]`) it looks for the bug's check, in this order: the
one test file of a story labelled `suite` (its `files` key); a line of the description or acceptance
beginning `Check:` that names a test file or a `mw grist eval ... --example` line; any line running
`mw grist eval <app> <kind> --example <name>` (no `--ref`); a test file named in the title. A spec is run alone
on a fresh worktree of the rig's origin main (`recheck-<rig>` beside the story worktrees): a `*.spec.*` file
with the rig's `[changed_specs]` command when it has one, any other file through the unit-runner step of
`[tests]` alone (`npm test -- <file>`, vitest, jest), after the install step when the line opens with one,
never the whole gate line (mw-gq6.639). A rig whose `[tests]` has no such step (a make target, a wrapper
script) is not re-run, and the story's line says so. An eval line sends those examples through the backend
as the test key against the app's main, from a host that holds the grist test key (each costs a grist); a
host without it dispatches the bug and its line says `no key on this host: dispatching`.
If the check passes, the bug is closed with the reason `already fixed on main at <sha>: <check> passes`
(and `(<n> tests)` for a spec) and a comment holding the end of the run, and no session, claim or worktree
is made; it takes none of the cap. If it fails, or cannot be run, the story is dispatched as before and its
line in the report says which and names the check; a bug that names no check is dispatched and its line says
`no check named: dispatching`. A story that is not a bug is never re-run, nor is a flaky file's bug (one pass
does not fix a flake), nor is anything in a dry run.

**A bug closed as fixed still passes on its closing comment** (mw-gq6.2250). No landing mails the Mayor of
it, so when a Builder's comment holds a `Found, not fixed:` line, a rig-memory line or a common-error line,
the findings are filed held and one mail titled `Closed as fixed on <branch>: <title>` carries all three.
This is so for `mw next`, this re-check and `mw close-fixed`; a comment with none of them mails nobody.

**The nightly run** (mw-8w7xb7.3). The home's follower (`mw events follow`) springs the job `suite@<host>`:
from **08:00 UTC** each day (about 3-4 am in the US) it runs `mw suite <rig> --file` for each rig of
this host's `[rigs]` whose file says `nightly_suite = true`, one after the other, never two at once. The
rig that has waited longest goes first (mw-gq6.2416): one with no kept result before any with one, then
the oldest newest result, name order only between equals; so a follower restarted by a self-update goes
on with the rigs not yet run. A run still under way at the restart is taken up before another is begun. It
runs on the home only (`mw home`), never on the Boost, and a rig whose `runs/suite/<rig>/<today>.json`
is already kept is not run again that day; a suite that could not be run is not tried again until the
next day. **A rig whose main has not moved is not run** (mw-svhwiaj.50): when origin's main is still the
sha of the newest kept result, passed or failed, a run would say nothing new. That is asked once a
night, so a commit that lands later in the day waits for the next night. It runs all the same when no
result is kept, when the newest skipped files for load (`skipped_for_load`), and when main's head
cannot be read. The hour is a knob of the `[events]` table in `~/.config/mw/config.toml`:

```toml
[events]
suite_hour = 8      # the UTC hour, 0 to 23, from which the nightly suite is run
```

The pass is told in the log like any job: `scheduled` (`nightly suite of lampas`), `running`, `done`
or `failed` (a suite that found failing files exits 1, so the job is `failed` and its bugs are filed
and mailed as above). `mw status` shows a `SUITE` section with one line for each such rig: the date
of its last result, main's short sha, then `all pass` or `<n> failing: <bead ids>` (the open
bugs under the `suite_epic` that name the failing files), and, once that result is two days old
or more, `· main unchanged since the last run (<n> days)` when main is still at its sha, or
`· not run for <n> days` when it has moved or the result skipped files for load; a rig with no result
yet says `never run`. See
`features/suite_nightly.feature` and the SUITE scenarios of `features/status.feature`.

**The suite on its own host** (mw-t5shinh.15). One run a night finds a red main with some 38 stories
landed since the last, and holds the home's gate lock for hours. A rig's file may name two keys
beside `nightly_suite`, both or neither (a file with one alone, or a `suite_every` under `1h`, is
refused by the strict and the lenient read alike):

```toml
nightly_suite = true
suite_epic    = "mw-5r3p30"
suite_every   = "6h"        # 1h or more
suite_host    = "desktop"   # the host (its mw config's `host`) that runs the suite
```

With both, the follower on `suite_host`, not the home's, runs `mw suite <rig> --file` at any hour of
the day when the newest kept result began more than `suite_every` ago **and** main's head is not that
result's sha; a rig with no result yet is run at once, and a run that kept no result is not begun
again before `suite_every` has passed. The suite host reads main's head, which is a fetch, at most
once a minute (mw-svhwiaj.62). The newest result of a day replaces the earlier ones
(`<date>.json`), and every reader (the home's nightly, `mw status`'s `SUITE` line, the timing run)
takes the newest whoever kept it. The home's nightly, at its hour, runs only when the newest kept
result is **more than 26 hours old** and main has moved since it: a suite host that is down costs one
day, not the suite. The
timing run does not wait for a suite of today for such a rig, since main may not have moved.

Four runs a day draw four times the flakes and four mails, so a run on `suite_host` has two dampers:
it files **no new bug for a file that passed when run alone** (the result still records it flaky,
and an open bug for the file is commented on as always), and it **sends no mail when it filed
nothing new** (a failure to file is still mailed). The home's nightly files and mails as before.
Write the keys only when every host's `mw` holds this change: an older `mw` refuses a rig file
with a key it does not know. The way back is to delete the two lines. See
`features/suite_nightly.feature`.

**The shadow run** (mw-svhwiaj.5). A rig that lands on its `[related_tests]` line has its first
landings checked: `[shadow_suite] lampas = 10` in the home's config makes the follower run
`mw suite lampas --shadow <batch>` after each of the first ten, the whole `[tests]` line on the
commit that landed. No landing waits for it, and a gate that comes goes first, losing the part in
hand, up to 3 times a part: then the part is let finish while the gate waits.
`[shadow_parts.<rig>]` splits the shadow run finer than the gate. One line of
`metrics/factory.jsonl` keeps the minutes of both and what failed only in the whole run; a file that
fails again alone is a held `[bug]` and a mail. Two such real misses put the rig back on its whole
gate, which `mw status` says as `SHORT GATE OFF`, until `mw suite lampas --shadow-clear`; after the
tenth the Mayor is mailed the table. The rules are in `docs/dispatch-gates.md`.

## The Tester trial

A week's trial (mw-it6qk5.5): a fresh session that only uses the app finds what
the Governor finds, where the Builder tests what it built with fakes it wrote.
It is on while the home's `~/.config/mw/config.toml` has a `[tester]` table:

```toml
[tester]
rigs   = ["lampas"]                 # the rigs whose landings are tested
until  = "2026-10-16T20:00:00Z"     # UTC: no Tester story is sprung from then on
model  = "sonnet"                   # the Tester session's model (sonnet when left out)
effort = "high"                     # and effort (high when left out)
```

After a landing on one of those rigs before `until`, when the story's closing
comment has a HOW TO CHECK IT section with numbered steps (not the Internal
line), `mw next` files a story `Test: <landed title>` under the landed story's
epic, labelled `tester`, worked by the `tester` formula, on the landed story's
rig, branch and host with the table's model and effort, and lets it go at once.
Its description names the landed story on a `Landed story: <id>` line and quotes
the HOW TO CHECK IT. A Tester story, a demo, or a story with no HOW TO CHECK IT
springs none. A table `mw next` cannot read springs none and is said on stderr;
it never stops a landing.

The Tester session (`formulas/tester.formula.json`, installed in the vault's
`.beads/formulas/` like the others) builds the landed commit in a scratch
worktree, serves it (`npm run preview` for Lampas), and with a Playwright script
under `/tmp` drives it at 390x844: HOW TO CHECK IT step by step, then at least
five adversarial moves, a shot of each. It commits nothing. Its closing comment
goes on the landed story: `FINDINGS`, each finding `- [bug]` or `- [taste]` with
what he would see, the steps and the shot path, or `FINDINGS: none`. Its fuel
is not its to say: `mw next` records it in the ledger from the session's result,
as for a Builder, and `mw tester report` sums it, tokens and cost, from there.
Its kickoff is a Tester's own, which never says to commit, and `mw check` on a
Tester story asks what `mw next` will: no commits, every step closed, FINDINGS
written.

A finding that still happens on main is filed by the Tester itself, so the Mayor
only reads and releases it (mw-gq6.397):

```sh
bin/mw tester file <tester-story> --kind bug --title "<one line>" --finding @finding.txt \
  --how @how.txt --accept @accept.txt --files src/Reader.tsx [--host <host>] --shot /tmp/tester-x/06.png --fix "<one line>"
```

It files `[bug] <app>: <title>` (or `[taste]`) held under the landed story's epic: the
finding verbatim, `Tester finding. Source: Tester on <landed> (<tester story>)`, the shot, the fix
marked `PROVISIONAL (Tester's suggestion; Mayor to confirm)`, HOW TO CHECK IT, the acceptance, the
landed story's path with host `auto` (any host; `--host <host>` names one) and `--files` as its files
key, priority 2 for a `[bug]` and 3 for a `[taste]`, a wait on every running or open story of the
rig, and on every earlier still-held finding filed for the same landed story, that names the same
file (so findings that touch one file go in series), and the epic's open demo (the rig's `epic_last_story_labels`) waiting
on it. A finding whose title an open bead of the rig already has files nothing and names that bead.
`--class <slug>` (a class of the common-errors register, `mw errors list`) labels the story `class:<slug>`; a finding
of a class that an open or held story of the same app already carries files nothing: it is added to that story as a
comment `Also on: <title>` (finding, shot, HOW TO CHECK IT, acceptance) and `joined: <id>` is printed (mw-gq6.587).
A bug whose acceptance has no line beginning `Sweep:` is refused, as `mw dispatch` would refuse it
(mw-gq6.447), and so is a plan given to `mw file` with such a bug in it.
It never releases; a finding that crosses an app's VISION.md is flagged and not filed. The Tester
writes `held: <id>` or `duplicate of: <id>` under each finding of its FINDINGS, and the
`Tested:` mail lists them (`held` and `twin` lines) for the Mayor to release or drop.

`mw next` closes a Tester story without merging, raising a version or pushing:
it refuses one whose branch holds a commit (`tester-committed`) or that left no
FINDINGS (`no-findings`), carries FINDINGS the Tester wrote on its own story
over to the landed one, and mails the Mayor `Tested: <landed id>: N findings`.

```sh
bin/mw tester report [--since 2026-10-09]
```

`mw tester report` sums the trial per rig, as text for the demo to paste: the
landings in the trial, the Tester runs, their findings (bug and taste), the
`[bug]` stories whose description names a "Tester finding", and each Tester
run's fuel from its `result.json`. It starts a week before `until` unless told
`--since`; with the table gone it reports every rig a Tester ran on. Ending the
trial early is deleting the table. See `features/tester.feature`.

## Keeping two hosts level

`mw sync` is the one command that brings this host level with the other, by
hand, from the dispatcher or on a timer. In order: the vault's files, with a
plain `git pull --rebase` and a push of what this host has and the other does
not; then one `bd sync` for the factory's single beads database, carrying a note
of when this host was last level, under `host.<name>.last_sync` in beads'
key-value store, so that either host can say how stale the other is. The note
is written just before that `bd sync`, which is what pushes it, so the other
host reads it on its next sync rather than one later; a `bd sync` that halts
pushed nothing, and the note is put back the way it was.

It never migrates, never forces and never retries. A vault holding uncommitted
work stops the vault's half and only that half, naming the files on one line:
committing them belongs to whoever wrote them, and the only vault files mw
commits for itself are the two a close-out writes (above). The beads half runs
anyway, so a `mw sync` on a timer keeps the hosts level in beads while one
forgotten edit waits for whoever made it, and `mw sync` leaves with 5 — a status
of its own, so that a timer reading nothing but the number can tell a waiting
edit from a fault. Nothing is recorded under `host.<name>.last_sync` then: a
host whose vault half never ran is not level, and the note may not say it was. A
rebase that cannot finish is undone, so the vault is left as it was found. `bd
sync`'s exit code is surfaced as it is and becomes mw's own: 2 (a merge conflict
beads will not resolve) and 4 (a working set only a person can clear) stop mw
with a plain message and are never retried or auto-resolved, and a beads halt is
what mw reports even when the vault was blocked too.

Everything that must not run on a stale vault still does not: `mw dispatch` and
`mw next` sync before they act, and a blocked vault half stops them exactly as
before — nothing is claimed, nothing is dispatched, and the reason names the
files.

Ledgers are appended to by both hosts and edited by neither, so the vault's
`.gitattributes` must carry `seats/*/ledger.md merge=union` — two hosts' appends
then merge by keeping every line instead of conflicting. `mw sync` writes that
line if it is missing and says so; committing it is a seat's job, and until
someone does, only this host is covered.

All of that is `beads_sync = "remote"`, the default: every host keeping a copy
of its own. On the host that holds the one database (`backup`) the `bd sync` is
only a backup, run once one is due, and on a host that reaches it (`shared`)
there is none; in both the note is written straight into the database every
sync. See *The factory on one host (the desktop)*, above, and
`features/sync.feature`.

## A host that gives way to the person at its screen (mw giveway)

A host that a person also sits at (the desktop, when Grace unlocks it) gives way to them: `mw giveway on` stops every Builder process there within a second, and the host takes nothing new until `mw giveway off`. It is not `mw pause` (the fuel is low, Builders check in and stop) and not a retirement: the work goes on where it stopped.

```sh
mw giveway on                    # stop it all; write giveway.json first, one JSON line to giveway.log last
mw giveway on --note windows_free_mb=1234   # the same, with a measurement of the caller's in the log line
mw giveway off                   # SIGCONT whatever it stopped; remove the marker; retry a session whose pane died
mw giveway status                # whether it gives way, since when, how many, and the last 5 log lines
mw giveway mark --note k=v       # append a line of event mark: the Windows side's own measurements
mw giveway on --session <name>   # only that tmux session (repeatable, on and off); no marker, no gate
```

`on` sends SIGSTOP to every process below the pane of each Builder session, and to every process of the factory's apart scopes (landings, suites, `mw-heavy`: `systemd-run` scopes outside any pane), and looks at the process table again until a pass finds nothing new (a stopped parent cannot fork; a child that was mid-fork is caught by the next pass). It never stops a session's `mw next --heartbeat` or anything it starts (it renews the story's 5-minute lease, so the story is not marked stuck while frozen), the tmux server, `mw giveway` itself, or a pane's own process (tmux resumes a stopped pane process and its whole process group, undoing the stop). It does this with the host's own files and `/proc` only: before the last stop it makes no beads call, no ssh and no network call. A cgroup freeze was not used because the heartbeat sits in the same cgroup as the harness it reports for, and a frozen cgroup cannot keep one process of it going.

`on` reaches three more kinds of process. The panes are listed from every tmux server the host names: the default, `$MW_TMUX_SOCKET` and the config's `giveway_tmux_sockets` (tmux `-L` names). A process a Builder's tool started and that was reparented to init in a session of its own (`setsid`), in no pane and no scope, is found by a story worktree for its cwd or by `MW_STORY` in its environment, and is stopped with what it started; `off` continues it. And a `mw dispatch` or `mw millhand tick` already running (a systemd service cgroup) is **lowered, not stopped**, together with what it started (a self-update build): nice 19 and io class idle, every thread, at once, because a stop in the middle of a sync could wedge the sync lock. The same goes for a running `mw events follow`, `mw suite`, `mw land`, `mw after-landing`, `mw grist grind`, `mw sleep pass` and `mw deputy` that no pane or scope would stop. The marker names the lowered (`lowered`), `mw giveway status` lists each one still running until it ends, and a lowered process is not touched by `off` (a process cannot take its priority back). Nothing new starts after them: the gate holds every entry that would start work, but a dispatch already past its gate can still start a session; the next `on` (a renew) stops it.

While the marker stands, `mw dispatch` on the host does nothing at all (not even its self-update) and says `gives way since <time>`, and so do `mw millhand`, `mw suite`, `mw land`, `mw after-landing`, `mw grist grind`, `mw sleep pass`, `mw deputy` and the follower's suite, timing, grist, batch-land and sleep jobs. A second `on` renews the marker's `seen` time. A marker not renewed for `giveway_stale` (default 15m) is lifted by the next dispatch tick (`off` first, event `expired`), so a lock that Windows never reported cannot freeze the host for good. `off` continues each process the marker names only if its pid and start time both still match, so a pid another process has since been given is sent nothing.

The Windows side calls these at unlock, at lock and every 5 minutes: `mw host giveway --install-line` prints the one paste that installs it on the desktop (`--uninstall-line` the way back, `--mode-line freeze|shutdown` the switch to the fallback that shuts WSL down at unlock); [docs/give-way.md](docs/give-way.md) has what each event does, the logs and what is not covered.

After its last stop `on` also writes a note for the home (`host.<host>.gives_way`, a short timeout, a failure only logged in `giveway.log`; a renew rewrites it every 10 minutes at most; `off` and the expired lift clear it). While it stands the home's quiet, stuck, stranded and starved alarms pass the host's frozen stories over, and `mw status` says `<host> gives way since <time> (<n> stories frozen)` under the host; a note not rewritten for twice `giveway_stale` is not believed (see "What the home shows" in [docs/give-way.md](docs/give-way.md)).

On the home (the host that serves the Mayor and the beads), `on` without `--session` is refused: the home never gives way. State is in `~/.local/state/mw` (`MW_GIVEWAY_DIR` overrides). The scenarios are in `features/giveway.feature`.

## Pausing the factory (mw pause, mw resume, mw usage)

`mw pause --reason "<his words>"` on the home stops the factory where it stands, and `mw resume` starts
it again. The hold is the usage-limit hold note, `host.<host>.harness_hold`, set on every host (the
home, the hosts of `[hands_hosts]`, and each cloud box up, reached at its WireGuard address (read off the hub)
without a line there), each asked over ssh to run `mw pause --here`. No cap is set to 0 and no dispatch unit is masked.

- Every running Builder is typed the `PAUSE:` line and each host waits up to `--wait` (10 minutes) for its
  branch to be pushed and its story to carry a comment opening `PAUSED`. What a Builder did not do, mw does
  itself: it commits the worktree's leftovers, pushes `mw/<story>` and writes the `PAUSED` comment, and the
  paused set says which of the two did it.
- `cloud.max_boxes` is set to 0 (the old value kept, the way back printed); a cloud box's sessions are
  ended and the box is brought down once its branches are pushed, and kept up when one is not.
- The paused set (story, host, window, branch and commit, whether the branch is pushed and the `PAUSED`
  comment present, each host's cap as it stood) is kept in `plans/pause-<date>/paused.json` in the vault,
  written on `--bead <id>` if one is given, mailed to the Mayor, and printed.
- The night passes are turned off while the pause stands: the paused set records them (`night passes off:
  sleep, todo-rank`) and the follower's sleep pass and To do rank are not made until `mw resume` (mw-gq6.710).
  A rig held only by a usage-limit hold note, this one or a real limit, raises no `Starved` alarm: it waits on
  a known time. The same rig under any other damper still does.
- `--until <RFC3339>` ends the hold notes at that time and schedules `mw resume` for it as a one-shot
  systemd user timer, `mw-resume-<date>`, whose unit is printed. Without it the end is computed
  (PROVISIONAL) from the usage reported: the moment the quota left, burned at the measured full-throttle
  rate (`--rate` gives one by hand), would run out 15 minutes before the reset. `--dry-run` prints that
  sum and changes nothing. With no usage reported the pause lasts a week.
- `mw resume` reads the paused set: it clears the hold notes, types `RESUME:` into each Builder's session
  still alive, runs `mw retry` for each story whose session is gone, puts `cloud.max_boxes` back, turns the
  night passes back on, cancels the timer and mails the Mayor.
- A second `mw pause` or `mw resume` changes nothing and says so. Neither touches the `mw-seats` windows.
- `mw usage read` reads the quota itself (mw-gq6.834): it opens a throwaway tmux session of its own
  (`mw-usage-probe-<pid>-<time>`, never a seat's window), starts `claude` in the vault, types `/usage`,
  captures the screen, closes the session, and from the "Current week (all models)" block does what
  `mw usage set <percent> --resets <time>` does; the "Current week (Fable)" percent is kept beside the
  reading and `mw usage show` prints it. `/usage` spends no tokens. On a screen it cannot read (no Usage
  tab, no percent, no reset) it changes nothing, says so, exits non-zero and keeps the capture in
  `~/.local/state/mw-usage/capture.txt`. A lock keeps two reads from running at once: a second says one
  is under way. A user timer on the home runs it every 30 minutes; install it once with
  `sh scripts/install-units.sh --enable mw-usage-read`.
- `mw usage set <percent> [--resets <RFC3339>]` keeps the Governor's reading of the quota used by hand,
  for when the screen cannot be read. The reserve R(t) is 10% of the quota with a week left and 0% with an
  hour left, a straight line between; when the reading has reached 100% less R(t), `mw pause` runs by
  itself. `mw usage show` prints the last reading against the reserve. `mw usage floor <percent> --until
  <RFC3339>` keeps a floor under the reserve (so that a tutor's answers keep their tokens): while now is
  before `--until` the reserve read is max(R(t), floor), after it R(t) alone; `mw usage floor off` clears it,
  and `mw usage show` prints the floor and its end beside R(t).

See `features/pause.feature`.

## Keeping the factory's tokens

`mw secrets` keeps the tokens the factory hands to a machine (a cloud
provider's API key, say) in the vault, in `secrets.enc.yaml`, encrypted with
[sops](https://github.com/getsops/sops) to the [age](https://github.com/FiloSottile/age)
recipient the vault's `.sops.yaml` names, so no value is ever in the clear in
git. The age key that opens it is `~/.config/mw/age.key` (mode 600, or
`age_key_file` / `MW_AGE_KEY_FILE`), on the home only.

    mw secrets put vultr_api_token < token.txt   # the value from stdin, never an argument
    mw secrets get vultr_api_token | terraform …  # the value to a pipe or a file, never a terminal
    mw secrets list                               # names only

`put` drops one trailing newline, refuses an empty value and a name that is not
a plain word (letters, digits, underscores), and commits `secrets.enc.yaml`
alone in the vault. `get` refuses when stdout is a terminal, before anything is
decrypted. No value is printed, logged, or put in an event, a bead or a mail;
sops gets it on stdin and gives it back on stdout, and is shown no age identity
but the key file. `contrib/install-sops-age.sh` installs the pinned sops and
age release binaries, each checked against a sha256 pinned in the script; a
second run changes nothing. mw doctor's **age-key** check warns when the key is
missing or not 600 on the home, or present on any other host.
`docs/secrets.md` says what is kept, who holds the key, how each token is
revoked at its source, and how the home gets its key. See
`features/secrets.feature`.

## Linking his Google account (mw google)

`mw google` links his Google account to the home's mw once, for one scope,
`https://www.googleapis.com/auth/contacts.readonly` (read his contacts, nothing
else), so a name-only `Text:` line can find its number. It runs on the home,
never the VPS or the phone.

    mw google link     # sign in through a browser on the home; keeps the token (home only)
    mw google finish '<address>'  # finish a waiting link with the address the browser ended on
    mw google status   # 'linked (contacts.readonly)' or 'not linked', never the token
    mw google unlink   # Google revokes the token, then the token file is deleted

While `mw google link` waits it says: if the browser shows a page that cannot
load (signed in on his phone, or the tab closed), copy its whole address
(`http://127.0.0.1:<port>/?state=...&code=...`) and run `mw google finish
'<address>'` on the home. The waiting link checks the state and finishes; an
address with another state is refused. `mw gdrive auth` has no listener: it
already reads the pasted address on stdin.

The sign-in uses a Desktop app OAuth client he makes in the Google Cloud
console (People API on, consent screen published In production for personal
use, else Google kills the token after 7 days); its JSON goes at
`~/.config/mw/google-client.json`, or wherever the config key
`google_client_file` (or `MW_GOOGLE_CLIENT_FILE`) says. `link` uses PKCE and a
loopback redirect on a free port, opens the browser when it can and prints the
address either way, and keeps the refresh token in
`~/.config/mw/google-token.json`, mode 0600, replacing any earlier link; a
grant of anything but contacts.readonly is revoked and nothing is kept.
`unlink` keeps the file and fails while Google cannot be reached, so a live
token is never forgotten here; with nothing linked it says so and exits 0. No
token is printed, logged, or put in the vault, a bead or a mail. He can also
revoke mw at myaccount.google.com/permissions. The tests are
`infrastructure/google/oauth_test.go` and `cmd/mw/google_test.go`.

### Finding a number in his contacts (mw contacts find)

    mw contacts find "Matthew"   # each match: its name, two spaces, its mobile number(s)

`mw contacts find <name>` searches his Google contacts through the link above
(`people.searchContacts`, reading names and phone numbers only) and prints a
line for each match, `Matthew Steele  +15551230001`, or `(no mobile number)`
for a match without one. With no match it says `no contact named Matthew` and
exits 0; not linked, it says `not linked: mw google link` and fails.

A To do card with a name-only `Text: <name> | <draft>` line is given its number
by the same search, when the card is written and never when it is read:
`mw postern inbox` and the follower on his `todo_add` and `todo_edit` notes,
and `mw file` for a story labelled `hitl:todo`. Exactly one contact with exactly
one mobile number makes the line `Text: Matthew Steele <+15551230001> | <draft>`,
so the phone opens Google Voice to that person with the draft ready. Anything
else is no guess: the line stays and one line below it says why (`Contacts: two
contacts match Matthew`, `Contacts: no contact named Matthew`, `Contacts: one
contact matches Matthew but has no mobile number`), and a card already carrying
that line is not searched again. Not linked, or a lookup that fails, leaves the
line as it is and is said on the command's output (`not linked: mw google link`).
Only the contact's name and that one number reach a card; nothing else of the
address book is kept anywhere. `mw hands add`, `mw todo then` and the Then card
a Done card files write no `Text:` line, so they make no lookup. The tests are
`application/contacts_test.go`, `infrastructure/google/people_test.go` and
`cmd/mw/contacts_test.go`.

### Reading and writing his Drive and Sheets (mw gdrive)

    mw gdrive auth --client-id ID --client-secret S   # once: sign in as him
    mw gdrive find budget                  # id, name, modified, mime; newest modified first
    mw gdrive read FILE_ID                 # the tabs of a spreadsheet
    mw gdrive read FILE_ID --sheet Main --range A1:Z99   # cells as CSV
    mw gdrive write FILE_ID 'Main!A1:C1' a b =1+1        # update cells in place
    mw gdrive selftest                     # make a scratch sheet, write and read one cell, trash it
    mw gdrive revoke                       # delete the kept client and token

`mw gdrive` reads and writes his Google Drive and Sheets signed in as him,
through his own Desktop OAuth client (scopes `drive`, `spreadsheets` and the
read-only `gmail.readonly` that `mw gmail` uses).
Nothing is mirrored: a file is fetched only when a command names it. The
sign-in is separate from `mw google` (contacts only). `auth` prints a consent
URL (offline access, forced consent, PKCE); he opens it in any browser, allows
access, and pastes back the `http://localhost/?...` address the browser then
fails to load (Google's out-of-band code flow is gone). The client is read from
`~/.config/mw/google-client.json` when that file is there; when it is not,
`--client-id` and `--client-secret` write it (mode 600). A copy of the client
and the token are kept in `~/.config/mw/gdrive/` (`client.json`, `token.json`;
directory mode 700, files 600); an expired access token is refreshed and the
new one saved. `read` with neither `--sheet` nor `--range` lists the tabs.
`write` puts the values in one row from the range, `USER_ENTERED`, and prints
the cells' old and new contents; a file whose name contains `Budget` (any case)
is refused unless `--yes` is given. `revoke` deletes the two files and prints
`https://myaccount.google.com/permissions`, where he takes mw's access back.
`selftest` creates a spreadsheet named `millwright write test`, writes the UTC
time to `Sheet1!A1`, reads it back and prints both, then moves that file to the
Drive trash, by the id Google gave it and no other, and prints the id and
`trashed`; a failed write still trashes it. It needs no scope beyond those
granted.
No token or secret is printed or logged. The tests are
`infrastructure/gdrive/gdrive_test.go`, `cmd/mw/gdrive_test.go` and
`features/gdrive_selftest.feature`.

### His YNAB targets from his Budget sheet (mw ynab, mw budget sync)

    mw secrets put ynab_token < token.txt       # once: his YNAB personal access token
    mw ynab accounts                            # id, name, type, balance, closed
    mw ynab categories                          # id, group, name, target, balance
    mw ynab transactions --since 2026-11-01     # date, amount, payee, category, account, memo
    mw budget sync --dry-run                    # say each old -> new target, write nothing
    mw budget sync                              # set the targets that differ, print each change

The Budget sheet is the one source of his monthly amounts; YNAB's category
targets follow it by a command, never by hand. `mw budget sync` reads the
sheet's `Item` and `Total Per Month` columns through the `mw gdrive` sign-in
(no second Google client) and, for each YNAB category of the same name (case
and spaces ignored), sets its goal target in milliunits, only where it differs;
a second run prints `nothing to change`. A sheet row written `<X> Budget`
matches the category named exactly `<X>` (a row named as a category keeps it;
`Food Budget` with two Food categories stays unmatched and is listed with
them). A yearly YNAB target (`goal_cadence` 13) is compared with twelve months
of the sheet's amount, within two cents a month, and is set to it, the line
naming `yearly`; a weekly or other cadence is skipped and named. A row whose Total is blank, `#REF!` or
not an amount is skipped and named, never written as 0. It also lists sheet
items with no YNAB category and YNAB categories with a target but no sheet row,
and changes neither. The budget is `--budget`, else `ynab_budget_id` in
`~/.config/mw/config.toml` (or `$MW_YNAB_BUDGET_ID`), else his Simplified
Budget; the sheet is `budget_sheet_id` and its tab `budget_sheet_tab` (or
`$MW_BUDGET_SHEET_ID`, `$MW_BUDGET_SHEET_TAB`; `--sheet-id`, `--tab`). The
token is read from `mw secrets` and is never printed or logged.

### Reading his Gmail (mw gmail)

    mw gmail search "from:bills newer_than:30d" --limit 5   # id, date, from, subject; newest first
    mw gmail read MESSAGE_ID               # headers, then the plain-text body

`mw gmail` looks into his Gmail, read-only, on the same Google sign-in as
`mw gdrive` (the same client, the same token in `~/.config/mw/gdrive/`; there
is no second token file). The scope is `gmail.readonly` alone: nothing is sent,
changed, deleted or labelled. `search` takes Gmail's own query syntax and lists
at most `--limit` messages (default 10, at most 100), tab-separated, newest
first, the date in UTC. `read` prints From, To, Cc, Date and Subject, then the
text part of the body (the HTML part stripped to text when there is none), then
the names of the attachments, which are not downloaded. Control characters in a
message are dropped, so a message cannot move his terminal. A token saved
before Gmail was added to the sign-in makes both commands say `run mw gdrive
auth again to add Gmail`, without a stack or a token. No token or secret is
printed or logged. The tests are `infrastructure/gmail/gmail_test.go` and
`cmd/mw/gmail_test.go`.

## A browser he signs into himself (mw browser)

    mw browser open https://example.org/login   # a VNC display and a Chromium on a fresh profile
    mw browser status                           # up or not, the URL of each tab, the CDP endpoint
    mw browser close                            # stop both and delete the profile, cookies and all

`mw browser open` starts `Xtigervnc :5` listening on 127.0.0.1:5905 only, with
no VNC password (only his ssh tunnel reaches it), and a Chromium on that display
with a fresh profile in a new temp directory of mode 700, its DevTools port on
127.0.0.1:9222 only. It prints the one line his phone runs,
`ssh -L 5905:127.0.0.1:5905 lap` (`--ssh-host` names another host), and the
address his VNC app opens, 127.0.0.1:5905. He signs in himself; the profile
turns password saving off. A script then attaches with
`chromium.connectOverCDP("http://127.0.0.1:9222")`. `mw browser close` stops
Chromium and the display and deletes the profile, and with nothing open still
deletes any profile a crash left in the temp directory. Chromium's and the
display's logs are written inside the profile. The only file mw keeps is
`~/.local/state/mw/browser/browser.json`: the pids, the ports and the profile's
path, never a page, a cookie or a password. `--display`, `--vnc-port`,
`--devtools-port` and `--geometry` change the defaults. Chromium is the first of
chromium, chromium-browser or google-chrome on PATH, else the newest one
Playwright installed in `~/.cache/ms-playwright`; Xtigervnc comes from
tigervnc-standalone-server. See `features/browser.feature`,
`infrastructure/browser/browser_test.go` and `cmd/mw/browser_test.go`.

## Cloud boxes made by demand

With a `[cloud]` table in the home's config (provider, `max_boxes`,
`monthly_cap_usd`, `idle_minutes`, `snapshot`), the home's follower runs the
cloud check every minute, `mw cloud check` by hand. When more stories wait for
any host than there are sessions free across the hosts of `[cloud.caps]` (a host
in `retired_hosts` counts none, and `mw doctor cloud-caps-retired` warns of its
line) and the boxes up, it makes one Vultr box with `contrib/vultr-boost up`; a box with no
story for `idle_minutes` is destroyed; and no box is made, or kept, past the
month's cap, counted from the box hours it made (kept in the vault) and Vultr's
billing. Each move is a `cloud` event, and `mw status` shows a CLOUD section.
`docs/vultr-boost.md` ("Elastic") says it all. See `features/cloud.feature`.

The table, with each default where it has one (`slow_make_minutes` is how long a
make may run, unfinished, before the check says so as a cloud event and DAMPERS
names the box):

```toml
[cloud]
provider        = "vultr"   # the one provider
max_boxes       = 2         # boxes up at once, at most
monthly_cap_usd = 75        # the most the boxes may cost in a UTC month
idle_minutes    = 30        # a box with no story this long is destroyed
hourly_usd      = 0.132     # what one box costs an hour
box_cap         = 2         # sessions a box runs at once
up_minutes      = 120       # how long a make may run before it reads the box back from Vultr
slow_make_minutes = 75      # how long a make may run, unfinished, before it is a cloud event and a DAMPERS line
no_dispatch_minutes = 30    # how long after its make a box may go with no dispatch before it is destroyed
prefix          = "cloud"   # a box is named the prefix and a number: cloud1, cloud2 (lower-case letters and hyphens)
snapshot        = "<id>"    # what contrib/vultr-boost snapshot printed; blank bootstraps in full
command         = "<full path to contrib/vultr-boost>"   # default: the millwright checkout of [rigs]

[cloud.caps]                # the sessions each host runs at once
desktop = 2
laptop  = 2
```

## Going easy on a metered network

On a WSL host mw asks Windows whether the connection it is using is metered
(`NetworkCostType` Fixed or Variable is; Unrestricted, Unknown, no profile, a failed
call or one that takes over 10 s is not), by `powershell.exe` at its full `/mnt/c`
path, and keeps the answer for about a minute in `~/.local/state/mw/network.json`. Config
`metered = "auto"` (the default), `"yes"` or `"no"` (or `MW_METERED`) overrides it, for a
host that is not WSL. While the network is metered:

- `mw sync` skips a beads backup that is due, as `--no-backup` would, and says `backup
  skipped: metered network`; the vault's git pull and push stay, and the backup is still
  due on the next sync that finds the network unmetered.
- `mw dispatch` starts no story whose rig is named in the config's `[heavy_net]` table
  (`postern = true`), the rigs whose gate or close-out installs dependencies. The story
  stays open and the first tick after the network is unmetered takes it. Other stories go
  as before.
- `mw status` shows `NETWORK metered (Windows: <profile>, cost <type>)`, or `NETWORK unmetered`.

A change of state is written once, not per tick: an emergency-lane `job` event
`network@<host>` (running to failed) when it turns metered, so the Governor gets one push,
and one in the normal lane (running to done, `clears` that seq) when it turns back. See
`application/network_test.go` and `application/dispatch_network_test.go`. A host
losing its room to start a story (load or free memory, `[dispatch]` in the config) is
written the same way, in the normal lane, as `dispatch-room@<host>`.

## Stamping a rig's head by hand

A chain stamp (`docs/chain-stamps.md`) is queued on its own by each landing of
`mw next` and each vault push of `mw sync`. A head that neither saw has none, and
`mw stamp <rig> [<commit>]` queues one: the commit named, or by default the head
of origin's default branch of the rig's checkout (from `[rigs]`), read after a
fetch. The stamp has no story and the title `Head of <rig>: <subject>`; the
`chain-stamp` job broadcasts it within the minute, as it does any queued stamp.
`mw stamp` prints what it queued.

A commit that is already stamped is refused with `already stamped: <txid>`, or
`already stamped: queued, not yet sent` while it waits, and nothing is queued.
`mw stamp --all` stamps the head of every rig in `[rigs]` that has no stamp,
naming the rigs it skips. See `features/stamp.feature`.

## The postern key

The postern is the Mayor's testnet payment key: a plain file on the VPS,
outside the vault and its backups, host-local like `.mayor-acting`. `mw
postern key init` generates it once — a secp256k1 testnet key, written 0600 to
`postern_key_file` (default `~/.config/mw/postern.key`) — and refuses to
overwrite one that is already there. `mw postern key show` prints its
compressed public key and its testnet address; it never prints the private
key. See `features/postern_key.feature`.

`mw postern send` can ask a decision-needed question about a bead
(`--bead --recommend --option`, repeatable): once broadcast, the bead is
commented QUESTION and marked open with a note that records the txid and the
options offered. `mw postern inbox` reads a reply to it and appends ANSWER to
the bead, clears the note, and mails the Mayor. A reply that carries `re` (the txid of the
card it was tapped on) makes the comment say `, answers card <short txid>` before its
`, txid <txid>: <answer>`; one without `re` reads as it always did.

`mw grill <ticket> --ask "<question>" --recommend "<option>" --option "A: ..." --option "B: ..."` asks a
grilling ticket's next question (the ticket must carry the label `grilling`): it sends the decision card
exactly as `mw postern send --class decision-needed --bead <ticket>` does, and keeps ONE running checklist
card on the ticket's channel current beside it. The first question sends the card; each later one updates it
with one more item. An item reads `Q<n>: <question> — open, waiting on card <txid>` until the Governor answers
and `Q<n>: <question> — answered <option> at <time> (card <txid>)` once `mw postern inbox` (or `--apply`)
applies his answer, which also ticks the item off. A tap that names a card of another question changes
nothing. The card's txid and the questions are kept in the ticket's note `postern.grill.<ticket>`; a failure to
update the card is printed and never undoes the recorded answer. It is a use case of `application/grill.go`
with its tests in `application/grill_test.go`.

An `--option` may end `|<bead>:<state>[,<bead>:<state>...]` (state: `open`,
`held`, `landed`, `verified` or `closed`), as `--option 'A: Release both|mw-x.1:open,mw-x.2:open'`:
the card shows the text alone, and once `mw postern inbox --apply` applies one of the
Governor's acts and one option's expectations all hold, the card is answered with that
option, `ANSWER (by his acts)`, its note cleared, the Mayor mailed and a reply posted
under the card; nothing is released or held on it. Only a last `|` followed by a bead id is read
this way: any other `|` is the option's text, so `--option "A: 'Expect: <metric> up|down'"`
is sent whole. A card `--item` reads its trailing `|<links csv>|<bead>:<state>` by the same rule.

If the answer is a Release tap — its text, trimmed and case-folded, is
"release", with or without a card's "A: " letter prefix — and the bead is an epic, `mw postern inbox` releases its held
stories itself, exactly as `mw release <epic>` would, with no Mayor turn: it
appends a RELEASED comment naming the stories now ready and mails the Mayor
what was released. This only happens when every guard holds: the reply's
verified sender is this host's configured `postern_governor_key`, and the
question it answers offered Release among its options. Any other answer is
still recorded as above, but releases nothing; a signer that is not the
Governor's key (including an unconfigured `postern_governor_key`), a question
that never offered Release, a bead that is not an epic, or an epic with
nothing held, also releases nothing — the Mayor is always mailed why.

A Hold answer ("hold", "B: Hold") to a question that offered Hold is held under
the same guards, as the postern hold action does: a story is held (a claimed
one is cancelled), and an epic has its open, unclaimed stories held.

A message carrying an attachment (postern's docs/protocol.md §8) is
downloaded — `GET /api/blobs/{hash}` with the same signed challenge every
other call carries — its sha256 checked against the hash it was announced
under (a mismatch is refused and writes nothing), decrypted with the postern
key, and written 0600 under `~/.local/state/mw/postern/inbox`, named by the
message's txid and an extension by its mime (`.png`, `.jpg` or `.webp`). `mw
postern inbox` prints the caption and the file's path; a bead comment naming
it ends with " [image: <path>]". A download or decrypt failure prints the
error and still records the text.

`mw postern send` delivers by `postern_channel`: `direct` hands the record
straight to the postern backend (postern's docs/protocol.md §9), its txid
`direct:<sha256>`, with no coins, no float cap and no broadcast; `chain`, the
default, is the funded transaction above. A host says `direct` only once the
backend it reaches takes direct records (`POST /api/messages`): an older
backend answers 404 to it, and there is no falling back to the chain. A
direct record also carries a short clear `summary` for the push's body, naming
the bead's title (`Answer: …`, `Check: …`, or the title alone for a message in a
bead's channel) or the channel (`In <name>`, `In Factory`),
never a word of the text; a chain record carries none. `--chain` also
broadcasts the message on chain, beside the direct delivery (no summary, the
same `postern_float_sats` cap), for a phone that cannot reach the backend; it
is added without the flag when the post `--re` names came by chain (a bare
txid) or the Governor's newest record did (the `postern.talk.channel` note
below), and then a chain that fails is only said. A message sent in a bead's channel
(`--bead-channel`; `--channel <name>` names another; `--re <txid>` answers inside a post's thread) is commented on that bead too, `MAYOR via postern, txid <id>:
<text>`, so the whole exchange lives on the bead. `--attach <file>`
(repeatable) encrypts a file to the Governor, uploads it to the backend's blob
store and announces it in the message (§8, §14): any file, at most 8 MiB, sent under
its base name, its type read from its extension (images, `.webm .ogg .m4a .mp3`
voice, `.pdf`, `.txt`), else `application/octet-stream`; `mw postern inbox`
writes a received file under the extension of the name it carries;
several files are several messages, the caption on the last. See
`features/postern_send.feature`.

The Governor's one-tap actions (§13: `release` a held story or an epic's held
stories, `hold` an open unclaimed story, set a `priority` 0 to 4, mark a story
`verified`) go straight to beads at zero tokens: the backend's on-message hook
runs `mw postern inbox --apply`, which applies every verified message from
`postern_governor_key` since the cursor — actions, replies, comments in a
bead's thread, voice notes — at most once per txid (a
`postern.applied.<txid>` note), comments what it did on the bead (`RELEASED by
the Governor via postern, txid …`, `VERIFIED by the Governor via postern
(<txid>)`) and mails the Mayor. It moves no cursor and prints no message's
text. The Mayor's own `mw postern inbox` then shows an applied message as one
line, `already applied earlier: applied <kind> <bead> txid <id>`, once, and never applies it twice; an action
this host does not know is left as text, and one it cannot apply (a hold on a
claimed story, say) is refused and the Mayor told why. BRC-78 has no replay
protection, so an action is applied only when the backend vouched for the
record's signer (the key that delivered it, or signed its transaction);
otherwise it too is left as text. A message in an open demo bead's channel
(label `demo`, or a title whose first word is `Demo` or `DEMO`) whose whole text is `Looks good` —
any case, one final `.` or `!` — closes the demo as the `close` action does,
the comment quoting him and the Mayor mailed `Closed: <bead> on his Looks good`;
anything else, or any other bead, is an ordinary comment. See
`features/postern_inbox_apply.feature`.

The Governor's *Move home* tap (§18, class `move-home`) is run by the same
pass on the host it names, `mw home move <host>` with `--planned` or
`--old-home-dead`, only when its signer is `postern_governor_key` and it is
under 30 minutes old, and written on `home_move_bead`. On a host that is not
home, `--apply` applies nothing else. See `docs/home-move.md`, *The tap in
Postern*.

A voice note — a Governor's message whose attachment is audio — is heard on
this host, never by a third party (§14): with `postern_transcribe_cmd` set,
the decrypted audio's path is appended to it and it is given five minutes;
what it prints is the transcript, written on the bead as `GOVERNOR (voice) via
postern, txid …: <transcript>` (or printed, for a named channel), sent back to
the Governor in the same thread as a `role: "transcript"` message, and mailed
to the Mayor. `contrib/postern-transcribe` is the command to set it to: it
converts the note with ffmpeg to 16 kHz mono WAV in a temporary directory and
runs whisper.cpp's `whisper-cli` on it, printing plain text only; the model is
`$POSTERN_WHISPER_MODEL`, by default `~/.local/share/whisper/ggml-base.en.bin`.

`mw postern view` writes the live view the Governor's app shows (§11): every
live epic, every bead under one at any depth (a closed one only within the
week; the rest counted in its epic's `done_earlier`), every live bead's parent
chain, and the needs waiting on the Governor — an open question, a live epic
with held stories, a story landed without `VERIFIED`, an open
`demo` or `hitl` bead, a story out of attempts, a host with work pathed to it
unsynced for 20 minutes — most blocking first, then oldest. A landing's verify
need stays in Needs you for `[postern] verify_days` (default 4) after it closed,
then is published with `"folded": true` until it is verified or 30 days after the
close, whether or not its epic is still live; the first view that folds it sends
the Mayor one `verify_folded` event naming the bead (`docs/events.md`). It gzips the JSON,
seals it with BRC-78 to `postern_governor_key` and writes it base64,
atomically, to `postern_view_path`, for the backend's `GET /api/view`. It
reads every bead in one bd list and every note and needed comment in one bd sql
(two bd calls, about 0.7 s on the live vault), so it can run every few seconds; `--json` prints the plaintext. `mw postern bead <id>` prints one
bead in full (§12), sealed the same way, for the backend's
`GET /api/beads/{id}` (`POSTERN_BEAD_CMD`); an unknown bead leaves with status
3. See `features/postern_view.feature` and `features/postern_bead.feature`.

#### mw events: follow, emit, tail, wait

The home keeps one sequenced, append-only log of the factory's events
(`docs/events.md`): one JSON event per line in `events_log_path` (default
`~/.local/state/mw/events/log.jsonl`), fsynced on every append, its head in
`log.seq` beside it. Its seq is the cursor a handover or the app reads from.
`log.newest.json` beside it is a cache the readers keep, not a record: the newest
events of each job, the newest event no job wrote and the first it saw, so that
`mw status` and the follower's first look read a job's state in the time of the
events since the last read, however old the job's last event is (mw-gq6.655).
Delete it and the next read makes it again from the whole log.

`mw events follow [--every 1s]` does not exit. Every `--every` (default one
second) it reads the beads' head — Dolt's hash of the whole database, one
`bd sql "select dolt_hashof_db()"` call of about a tenth of a second, no tokens.
When the hash has moved (it moves on every bd write at once, the working set
included), it reads bd's own audit of the beads (its `events` table) and the
comments since its cursor, two more `bd sql` calls, and appends one event per
change by kind: a status move is `bead_changed` with from and to (one event per
step of the bead machine, so a claim and a start seen together are two), a
comment beginning `QUESTION` is `card_asked`, `ANSWER` `card_answered`, `RAN`
`hands_ran`, `The Governor by postern` `message`, any other comment or change
`bead_changed` with the state left alone, and a new mail bead is `mail` with
its box as the detail. It saves its cursor (`follow.json` beside the log) and
writes the sealed live view again, so a tap of the Governor's shows in the app
within two seconds. Its first run only reads where every bead stands and
appends nothing. A failure is logged and the loop goes on, tried again next
pass; one that repeats word for word is logged once. SIGTERM or SIGINT stops it
cleanly. `mw postern view --follow` is the same loop by its old name.

Sending. Each pass of the follower also ends by sending the events written since
its last batch to the Governor: it seals them as one `events` record to his key
(`docs/events.md`, "The batch") and puts it on chain (UTXOs, sign,
`/api/broadcast`) and delivers it direct (`POST /api/messages`) in the same pass.
The first event after a quiet spell goes at once; a burst goes as one batch per
2 seconds, or 50 events (and no more than fits a record) at once. When the chain
road fails (no UTXOs, the block explorer or `/api/broadcast` down) the batch goes
direct only, in the `fallback` lane, and is kept pending in `ship.json` beside
the log; every later pass puts the pending batches on chain first, oldest first,
in the `normal` lane with the same seq range, until they clear. `mw events retire`
gives up the chain copy of every batch pending at that moment, once and on the
Governor's word: it moves them to `ship-retired-<date>.json` beside `ship.json` and
stops re-sending them (stop the follower while it runs; putting the archive's
`pending` list back in `ship.json` sends them again). The app dedupes
by seq. Two knobs in the `[events]` table of `~/.config/mw/config.toml` guard the
satoshis:

```toml
[events]
chain = true            # false: never touch the chain; every batch goes direct as fallback
chain_daily_cap = 500   # records put on chain in a UTC day; past it, batches go direct as fallback
emergency_daily_cap = 20  # emergency records put on chain in a UTC day, counted apart; past it, direct only
```

Past the cap the follower appends one `job` event (actor `events-follow@<host>`,
running to failed) saying so, once a day, and the pending batches wait for the
next UTC day. `mw status` has an `EVENTS` line: the log's head seq, the last seq
sent, the batches pending on chain and today's chain records of the cap. With no
postern key the follower writes events but sends none, and says so.

Springing the jobs (mw-jrx0s.14). The follower also keeps an idle factory at zero tokens: each pass
it reads the events written since the last and runs, with `systemctl --user start`, the unit a
timer would have started. A bead opened or landed (a step of a story's own molecule does not count)
runs `mw-dispatch.service`; an alarm (an event in the emergency lane), mail for the Millhand or a
failed `doctor` job runs `mw-millhand-tick.service`; and `mw-mail-notify.service`, whose sync and
backup the minutely timer drove, runs on the follower's own clock. A job is in flight at most
once: an event that springs it during a pass starts no second one beside it, and one more pass
follows the first, so a story opened just after the ready list was read is not left for the
heartbeat. Each pass is told in the log as `job` events, actor `dispatch@<host>`,
`millhand-tick@<host>` or `mail-notify@<host>`: `scheduled` (its detail says why: `bead mw-x opened`,
`heartbeat`, `clock`), `running`, `done` or `failed`. The timers of `contrib/systemd` are now
hourly heartbeats (a host with no follower gives them their old cadence with a drop-in), and
`install-units.sh --enable mw-view-follow` disables `mw-mail-notify.timer`. More knobs:

```toml
[events]
heartbeat = "1h"    # a job unrun this long is run anyway: the fallback for a missed event
clock = "5m"        # how often the follower runs mw-mail-notify.service
idle_after = "10m"  # no event but the jobs' this long: mw status says IDLE since HH:MM
suite_hour = 8      # the UTC hour the home's follower starts the nightly whole suite
contribute_back_day = 1  # the UTC day of the month, 1 to 28, the contribute-back review is filed from
epic_level = true   # false: main is not merged into the open epic branches each day (mw epic level still works)
```

**The contribute-back review** (mw-gq6.400). The home's follower springs the job
`contribute-back@<host>`: from the 1st of each month (or `contribute_back_day`) it files one research
bead under `mw-gq6`, `Contribute-back review <YYYY-MM>`, labelled `wayfinder:research`, whose
`## Question` asks which code we wrote to fill a gap in an open-source project (or that duplicates one)
its maintainers would likely welcome as a pull request: at most three picks, only real fits. The month
is kept in the tracker note `contribute-back.<YYYY-MM>`, so it is filed once; a follower that was down
on the day files it when it is back. The review's picks come to the Governor as decision cards, and
nothing is sent upstream without his word. See `features/contribute_back.feature`.

`mw status` prints `IDLE since 14:05 · 0 harness processes` once the log has held nothing but
jobs' events since then for `idle_after` and no job is in flight; the count is the `claude`
processes alive (the seat reapers close an idle window), and is shown as `HARNESS n processes`
when the factory is not idle. Only the home's follower sees the beads' events, so another host
keeps its own timer at the pace it needs.

`mw events emit --kind job --actor dispatch@laptop --from scheduled --to running
[--bead <id>] [--detail ...]` appends one event of a job's own, stamped now, and
prints its seq; an event its machine forbids is refused and nothing is written.
`--actor` defaults to `mw@<host>`. `--emergency` puts the event in the emergency lane: the
follower sends it at once, alone, as a record of one event on chain and direct, ahead of the
pending batches and the 2 s window (past the day's cap too), and `mw status` adds `emergency N`
to its `EVENTS` line when N went today. `mw talk call` and mayor-stale's alarm (mw doctor)
each emit one. `mw events tail [--since N] [--follow]`
prints the events after seq N (default the whole log), one per line — `41
2026-10-01T13:02:07Z bead_changed mw-1 mw@laptop open->claimed status` — and
with `--follow` goes on printing what is appended.

`mw events emit --kind control --detail "pause-host laptop"` carries a word to the factory
(mw-jrx0s.16; docs/events.md, "Control"): `cancel` (with `--bead <id>`), `pause-host <host>`,
`resume-host <host>`, `cap <host> <n>` and `priority <n>` (with `--bead`). The Governor's hold tap
on a story a session has claimed writes a `cancel` (actor `governor@postern`); the follower, each
pass, closes that story's session, gives the claim back, holds the story, records `run=cancelled`
and comments `HELD: cancelled by <actor> at <time>`, leaving the worktree for `mw retry`. A
`pause-host` makes that host's `mw dispatch` do nothing, saying it is paused, until a
`resume-host`. `mw status` shows a `PAUSED` line and a `CANCELLED` section for the last day.
A cancel acts on the home's log, so it reaches the host whose follower reads it; a pause reaches a
Boost through the `host.<h>.paused` note the home's follower mirrors, which the tracker's sync carries.

No seat polls (mw-jrx0s.6, Q7 rule 2 of mw-6ww.55). A seat says which events it hears in
`seats/<seat>/subscribe.toml` in the vault:

```toml
kinds = ["mail", "landing", "card_answered", "message"]   # one line; any event kind, or landing
spring = true   # deputy and millhand only: bring the seat up when its window is down
```

`landing` is a `bead_changed` that ends in `landed`; a `mail` event is the seat's only when its
box is the seat's. Each pass the follower reads these files and, for a seat with new matching
events: when the seat's window (`<seat>-*`, of several the one its acting file names) is up
and its pane idle at an empty input line, types one line: `New events for <seat>: N. Run mw
events tail --since <seq>.`, or `New mail for <seat>: N message(s): <ids>. Run bd mail inbox.` when
every event is mail (one mail is one notice, mw-gq6.457); leaves a busy pane alone and tells
it on a later pass; and when the window is down and the seat is marked `spring = true`, runs
its up command (`mw deputy`, `mw millhand`) with the events line as its reason. A seat whose window is down and not marked is told nothing: it
reads the log from its handoff. A seat starts at the log's head the first time it is seen
(history is not told); the cursors are `nudge.json` beside the log. A bad file is logged and
that seat left out. `mw events wait --for <seat> [--kinds k1,k2] [--since N] [--limit 50m]` is the
same subscription as a background call: it blocks, looking at the log's head once a second
and calling no bd, until a matching event, prints `New events for <seat>: N. Run mw events
tail --since <seq>.` and the matching lines, and exits so the harness wakes the seat; with
no event by `--limit` it says so and exits 0 (arm it again). `--kinds` defaults to the seat's
file, or `mail`; hyphens may stand for underscores; a bad kind is refused, with the kinds
listed. `contrib/mail-wait` is retired: it prints `retired: mw events wait` and runs it with
`--for $MW_MAIL_MAILBOX` and `--limit $MW_MAIL_WAIT_LIMIT`s. While the follower is active
the mail-notify tick no longer types the mail line for a seat whose file names mail; while it
is not, the tick leaves out the mail the follower's cursor for the seat (`nudge.json`) has
passed, which the follower has told already, and types the line for the rest.

A Mayor handover is a cursor on this log (mw-jrx0s.11): the successor boots, with
`bin/respawn-mayor`, while the old Mayor still answers; the old Mayor then runs `mw seat
handover [--at N] [--to <window>]` last. It emits a `handover` event, marks event N (default:
the log's head) as the last the old Mayor answers, and writes the successor's window name and N
into `.mayor-acting`, which the reaper on the old window waits for. From then on `mw events wait
--for mayor` and `mw talk wait` in the old window end at once, saying `handed over at N`, and
a Talk turn that arrives after it is left unprinted and the talk cursor unmoved, for the
successor to read. The successor's own `mw events wait` ends on the handover, saying it holds
the seat from N, and a wait begun `--since N` ignores it. A wait tells which window it is in
by `--as <window name>`, by default the tmux window it runs in; with none it is the old one.
A successor's wait for a handover (no `--since`) also looks, at the start and every ten seconds, at the
window `.mayor-acting` names: when none such is open (the predecessor is gone, so `bin/mayor-up` started this
Mayor) it ends at once with `no handover can come` and the `mw seat take` to run, instead of its limit.

The Mayor's commands on the log:

| Command | What it does |
| --- | --- |
| `mw events follow [--every 1s]` | The follower: writes the log, publishes the view, ships batches, nudges and springs seats and jobs. Never exits. |
| `mw events tail [--since N] [--follow]` | Prints the events after seq N, one per line; `--follow` keeps going. |
| `mw events jobs` | Lists the jobs the follower runs on this host, one to a line, with what springs each: events, a check each pass, a clock. |
| `mw events emit --kind <k> [--bead <id>] [--emergency] ...` | Appends one event of its own, stamped now, and prints its seq; `--emergency` puts it in the emergency lane. |
| `mw events wait --for <seat> [--kinds ...] [--since N] [--limit 50m]` | Blocks on the log, no polling and no bd, until an event the seat subscribed to; ends on a handover. |
| `mw seat handover [--at N] [--to <window>]` | The old Mayor's last act: marks event N as the last it answers and names the successor. |
| `mw seat take mayor [--as <name>] [--note <text>]` | A Mayor that took the seat with no handover (bin/mayor-up started it): writes `.mayor-acting` naming it, its window id and its session id, and with `--as` renames its window to its own name. |

The follower is the user service `contrib/systemd/mw-view-follow.service`
(the name kept from when it only republished the view; a daemon, so no timer;
`Restart=on-failure`, `WantedBy=default.target`), which reads
`~/.config/mw/beads.env` for the home's `BEADS_DOLT_*` and, optionally,
`dispatch.env` for `PATH`. **Install**, once, on the home: `sh
scripts/install-units.sh --enable mw-view-follow`. While it is active the
mail-notify tick's view step is retired (below) and runs nothing. A home move
moves the log by hand: see `docs/home-move.md`.

`mw postern snapshot` writes the brief of every live epic (open or in
progress) as postern's docs/protocol.md §7 JSON: each epic's children still
waiting on a decision-needed question (`needs_you`), closed in the last 24
hours and not yet marked `VERIFIED` on a comment (`landed`), in progress then
open and unblocked by priority (`working`), and how many are closed in all
(`closed_count`, kept as a running total even of what `landed` also lists). A
`needs_you`, `working` or `landed` entry also carries the bead's description
and newest three comments, each cut to 4000 runes with a trailing marker. It
encrypts that JSON to `postern_governor_key` and writes it
atomically — a temp file, then renamed into place — to `postern_snapshot_path`
(default `~/.local/state/mw/snapshot.bin`), the file nginx serves to the
Governor's app. `--json` prints the plaintext instead of writing anything, for
inspection. The notifier tick (`contrib/mail-notify`) calls it once after `mw
nudge`, only on a host with a postern key file, and a failing snapshot is
logged but never stops the tick.

The postern's hand steps — this host's config lines and the postern backend's
environment, on the desktop, and the nginx site, on the VPS — are `mw postern
serve` and `mw postern nginx`, both idempotent, both backing up what they are
about to change first, and both taking `--dry-run`, which prints everything
they would write:

```sh
mw postern serve [--backend <url>] [--snapshot-path <path>] [--governor-key <hex>] [--env-file <path> [--addr <host:port>] [--view-path <path>] [--mw <path>] [--mayor-key <hex>]] [--backup-dir <dir>] [--dry-run]
mw postern nginx --conf <path> [--backend <url>] [--backup-dir <dir>] [--dry-run]
```

`mw postern serve` writes or replaces `postern_backend`, `postern_snapshot_path`
and `postern_governor_key` in this host's config file — a re-run with the same
values changes nothing — and makes the snapshot's own directory. Each defaults
to what the config already says, so a flag is only needed to change one; the
Governor's key has no default, so it is said once. With `--env-file`, naming the
backend's environment file (a systemd `EnvironmentFile`), it also writes or
replaces the backend's own lines there, every other line — `POSTERN_ANCHOR`,
`POSTERN_DATA` and the rest — left as it was:

| Line | From |
| --- | --- |
| `POSTERN_ADDR` | `--addr`: `127.0.0.1:8787` by default, `10.88.0.3:8787` on the desktop |
| `POSTERN_VIEW_FILE` | `--view-path`: `postern_view_path`, which serve writes into the config too |
| `POSTERN_BEAD_CMD` | `<--mw> postern bead`; `--mw` is the mw running serve by default |
| `POSTERN_ON_MESSAGE` | `<--mw> postern inbox --apply` |
| `POSTERN_MAYOR_KEY` | `--mayor-key`: this host's postern key's public half by default |
| `POSTERN_ISSUER_KEY` | the Governor's key: he issues the licence |

It makes the view's directory, and says to restart the backend, which reads its
environment only when it starts.

`mw postern nginx` ensures a `location = /api/events` block ahead of the
general `/api/` location — the backend's event stream, held open for as long as
the app is:

```nginx
    # mw-api-events
    location = /api/events {
        proxy_pass http://desktop.mw:8787;
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 1h;
        proxy_http_version 1.1;
        proxy_set_header Connection "";
    }
```

and a `location = /snapshot` block (aliased to the config's own
`postern_snapshot_path`, no-store, nosniff, served as an opaque octet stream),
and points every `/api` upstream at `--backend` (`postern_backend` by
default). Given `--backend` twice, it writes an `upstream postern_api` block over
both instead (the first takes the traffic, the rest are written `backup`, so a
down standby costs no connect timeout), points every `/api` location at it with
`proxy_next_upstream error timeout http_503 non_idempotent` and a short `proxy_connect_timeout` (a standby
backend answers 503 before doing anything, so a retried POST is safe), so a move
needs no nginx edit; one `--backend` writes what it always did. All
marker-based, so a re-run is a no-op; it then runs `nginx -t` and,
only once that passes, `systemctl reload nginx`, restoring the backup
automatically if the test fails so a bad edit is never left live. Both print
the backup path and the way back. `--backup-dir` defaults to `tidy` under
the caller's home (`/root/tidy` on the VPS, run as root). See
`features/postern_serve.feature`.

### mw postern mirror

```sh
mw postern mirror
```

The home copies the postern backend's data to the boost, so that a dead home
loses at most the last ten minutes of it. On the home, `mw postern mirror` runs
one `rsync -rpR` of `postern_data` (the backend's `POSTERN_DATA`, a full path,
the same on both hosts: `postern-index.jsonl`, `postern-vapid.json`,
`postern-push-subscriptions.json` and `blobs/`) to the same path on the other
host, reached as that host's line of `[hands_hosts]` says (`desktop = "ssh
desktop"`; the last word is the host rsync copies to). When `postern_watchdog_target`
is set, an rsync destination such as `root@vps:/var/lib/postern-watchdog/`, it
also copies `postern-vapid.json` and `postern-push-subscriptions.json` there:
the VPS watchdog's copy, which `postern-watchdog-sync.timer` makes by hand on the
desktop today.

It also copies the mill's state (`grist_state_dir`, default
`~/.local/state/mw/grist`: the cursor, `grinds.jsonl` and `undelivered/`, a full
path, the same on both hosts) to the boost by a second rsync, so that a home move
keeps the daily counts and the answers not yet delivered. When that directory is not
there it copies nothing and says nothing; there is no new timer and no new setting.

A step whose ssh fails with exit 255 and a connect or banner timeout is tried once more
after 15 s, and the run prints `retried <step> after 15s: ssh timed out`; a second timeout, or any
other failure (a refused key, a missing path, another exit status), fails the run at once.
The exception among the exit statuses is rsync's 24, files that vanished from the source
before they could be copied (postern removing a blob mid-copy): the next run copies what is
there then, so the run succeeds and prints `copied <dir> to <host> (N files vanished
mid-copy, the next run catches up)`. Exit 23 still fails.

```toml
postern_data = "/home/me/postern-data"
postern_watchdog_target = "root@allmymind.org:/var/lib/postern-watchdog/"
[hands_hosts]
desktop = "ssh desktop"
```

A host that is not home does nothing, says so and leaves with 0: every host may
run the timer. A boost whose index's last line (its `firstSeen`) is newer than
this host's is left alone, so an older index never overwrites a newer one: the
run says so and leaves with 1, after it has made the watchdog's copy. The mill's
state has the same rule, keyed on the `time` of the last line of `grinds.jsonl`:
a boost whose last grind is newer is left alone, and the run says so. Nothing
here writes to this host's own data. The mill's state is copied whole the first
time, and again when the last good copy is over a week old; every other run
sends only the run directories (`runs/<id>`) with a file changed since the
last good copy began, which it keeps as a time in `postern-mirror-cursor` in
that directory, and a failed copy leaves it where it was. `$MW_POSTERN_DATA` and
`$MW_POSTERN_WATCHDOG_TARGET` say the two settings in place of the file.

**Install**, once per host: `sh scripts/install-units.sh --enable
mw-postern-mirror` (see *Running a host on a timer*), which runs
`mw-postern-mirror.timer` at 3, 13, 23, ... minutes past the hour. It is covered
by `scripts/check-timer-units.sh` and `cmd/mw/postern_mirror_test.go`, which run
it against a stand-in rsync and ssh.

## Grist: apps' AI work

An app (Cairn first) sends the factory grist: AI work to be answered, not
built, sealed to the **mill key** and carried by the postern backend as a
`grist` record (postern's `docs/protocol.md` §18). The mill runs on the
factory's home host.

`mw grist key` prints the mill key's public key and fingerprint (the key is at
`grist_key_file`, default `~/.config/mw/mill.key`; never the Mayor's key). It is
a lookup: with no key there it makes nothing, says there is none and how to make
one, and leaves with 1. `mw grist key --create` makes the key, once, 0600, and
only on the home host (`mw home`); on any other host, or when the home cannot be
told, it is refused unless `--force-host` is given too. It never overwrites a key
or prints the private half. `mw grist key --help` says the same; the scenarios are
in `features/grist_key.feature`.

`mw grist grind` is one pass, then it exits. It reads what the backend holds
for the mill key and answers each grist once, sealed back to its sender with
`re` set to the grist's txid:

- **refused**, with no session, when the backend's `signer_apps` stamp does not
  name the grist's app (the Governor's `postern_governor_key` may use any app),
  the app has no grind for the grist's kind and version, its model is not
  allowed, or its photos or the sender's grist today are over a limit;
- **answered** or **failed** otherwise, after one short Claude Code session
  with no seat. The session runs in a private temp directory holding the
  opened photos, may only Read them, and must answer in the grind's schema.

The grind is `grinds/<kind>.json` at the app rig's `main`, read with its
instructions and schema at that commit, and the commit is stamped on the
answer. Before it reads, the mill fetches the rig's remote `main` (at most
once a minute per rig) and reads the remote's commit when it is ahead of the
rig's local `main`, so a grind landed on another host goes live without a
landing here; a fetch that lost a ref's lock to another fetch in the checkout
is tried again three times, a second, two and three apart; if the remote
cannot be reached it reads the local commit and says so in its report. A grind takes one of the mill's own grind slots, first come first served; the host's `cap` on Builders neither holds a grind back nor counts it.
The mill grinds up to `[grist]` `concurrency` grists at once (default 2), oldest
first, each in its own temp directory and run record, with one lock file
`grind-<n>.lock` for each; a grist past that waits for a grind to end, and the
cursor moves only past grists whose grind has ended. A grind that finds no slot
free to start waits for the next pass (the mill says "the mill is at its limit
(2 of 2 grinds running)"): the next grist's hook,
or the next `mw dispatch` tick, which on the host that is home (`mw home`) and
where the config file has a `[grist]` table runs one pass after its claims. The
mill never waits behind Builders, which run for minutes to hours while a grind
answers someone's live use in seconds; `mw dispatch` does not count a running
grind as one of its sessions, so Builders at the cap do not stop a grind and a
grind never takes a Builder's place. After answering, the grist's photos are
deleted from the backend. Each grist handled adds one line to
`grinds.jsonl` in `grist_state_dir` (default `~/.local/state/mw/grist`): time,
txid, app, kind, sender fingerprint, model, the model id the harness's result
named (`model_id`), the Claude Code version that ran the grind as `claude
--version` prints it (`harness_version`, on a failed grind too; the run kept
under `runs/<txid>/timing.json` names it as well), effort, where each came
from, status, reason, Fuel, seconds, commit and `notes` (what the pass said of
the run, such as the error that kept the harness from finishing: the reason the
sender gets names no cause), never the grist's content. A grind's instructions reach claude
as `--system-prompt-file` (a file in the grind's own directory, never an
argument: one argument may not pass 131,072 bytes), and a prompt over 64 KiB on
its standard input. `mw grist smoke` warns of instructions over 100,000 bytes.
A grind's claude, cold, warm or a talk's, takes the environment of the process
that runs it less what tunes claude: every variable named `ANTHROPIC_*`,
`CLAUDE_*`, `CLAUDECODE*`, `MAX_THINKING_*`, `MAX_STRUCTURED_OUTPUT_*`,
`DISABLE_PROMPT_CACHING*`, `ENABLE_PROMPT_CACHING*`,
`DISABLE_INTERLEAVED_THINKING*`, `DISABLE_COMPACT*`, `DISABLE_AUTO_COMPACT*`,
`FALLBACK_FOR_ALL_PRIMARY_MODELS*`, `USE_API_CONTEXT_MANAGEMENT*` and
`API_TIMEOUT_MS*`, so that what the mill's service happens to hold does not
change how a grist is read (mw-gq6.1710). `CLAUDE_CODE_OAUTH_TOKEN` and `CLAUDE_CONFIG_DIR`, which say who
is logged in, are kept, and so is every line of `~/.config/mw/claude.env`: a
variable a grind is meant to have goes there.
A grist's `grist`
header may carry `model` and `effort`: they replace the grind file's for that
grist, and must be within `[grist]` `models` and `efforts`, else the grist is
refused naming the value.

The follower (`mw events follow`) keeps a warm pool so a grist does not wait
for its session to start (about 1.5 s of an answer): for each app and kind, sessions
already started with the grind's flags, system prompt, model, effort and schema, each in a private
directory of its own and waiting on its standard input (`--input-format
stream-json`), asking the model nothing until it has its message. A grist
takes one: its photos are written into that directory and its request is the
message. The session answers that one grist and ends; the pool starts its
replacement, and no session is ever given a second grist. A kind keeps as many
warm sessions as it has lately had grists in flight at once, never more than
`concurrency`, and none once it has had no grist for `pool_quiet`; a warm
session older than `pool_max_age`, or started for a grind that has since
changed, is retired unused. A warm session that cannot start or answer leaves
its grist to a session started cold, and says so in the pass's report. A pass
run by `mw grist grind` or the dispatch tick has no pool. `mw status` shows the
pool in one line under the host's: `grist pool: lampas/bible-talk 1 warm, 0 busy`.

A grist may name its talk: `talk` (at most 80 characters) beside `app`, `kind`
and `v`, the conversation it is a turn of (ADR 0007). The mill keeps one Claude
session per app, sender key and talk, its record under the state directory's
`talks/`, and runs every talk session of an app from one directory,
`cwd/<app>`, with `CLAUDE_CODE_PROMPT_CACHE_TTL=1h` and never on the warm pool.
The first turn starts the session with `--session-id` (and without
`--no-session-persistence`); a turn within the hour of the last resumes it with
`--resume`, every other flag the same, the request's `history` left out since
the session holds it (its message opens by saying so: an app's instructions may
read an empty history as a talk just begun). One grist at a time per talk, in the order they came. A
turn an hour or more after the last (`quiet`), a changed model, effort,
instructions or schema (`spec`), a change of billing (`billing`), a lost
transcript (`transcript`) or a resume that fails (`resume-failed`) starts a fresh
session with the request whole. The answer says which: `talk: {session:
"fresh"|"resumed", reason, turns, context_tokens}`. The record's line names the
`talk`, its `session_id` and `resumed`; its `total_cost_usd` is that turn's own,
and `session_cost_usd` the session's to date. `mw grist talks [app]` lists the
live talks, one a line: app, talk, turns, context tokens, the last turn's cache
read, the time since its last use and the session; `--json` prints them as JSON.
`mw grist send --talk <talk>` sends a turn of a talk from the terminal. A grist
with no talk runs exactly as before. See `features/grist_talk.feature`.

A talk's session is bounded. When a turn's result puts the talk's context tokens
at or over `[grist]` `talk_context_cap` (default 80000), or its turns at
`talk_max_turns` (default 40), the mill runs one more `--resume` turn on that
session with a fixed prompt and the schema `{key_points}` (at most 1500
characters: what the reader said about themselves, what was taught, what was
promised or left open, in the talk's language), keeps the key points on the
talk's record and ends the session. The app's turn is answered as it was
(`talk.session` `resumed`). The talk's next turn runs cold with a new session
id, its message opening with `key_points_of_this_talk_so_far: <text>` before the
request, history and all; its answer says `talk.session` `refreshed` and carries
`talk.key_points` once, and its turns restart at 1. A session that cannot write
key points (the call fails, or they come back empty) is ended without them, and
the next turn is `fresh` with reason `ended`, the app's history kept. The next
talk grist for an app also tidies, with no daemon and no timer: an ended
session's transcript (`~/.claude/projects/<cwd-slug>/<session>.jsonl`) is
deleted 24 hours after its end, and a live talk unused for 30 days is ended and
its transcript deleted. `mw grist talks --end <app> <talk>` ends a talk now,
writing no key points. See `features/grist_talk_cap.feature`.

The Governor's own grists (sealed by `postern_governor_key`) are billed to his
subscription, his Max, whatever the credits say. Every other sender's grist is
billed by the billing mark the postern backend keeps on the registered person
the key belongs to (the Key screen's 'API only' switch, said as `billing` by
`GET /api/register/person`; mw-gq6.1518): `"max"`, the default, bills it to the
subscription too, and so does a key that is no person's, a person with no mark
or an unknown one, and a lookup that failed. A person marked `"api"` is billed
to the Anthropic API key alone and never to the subscription, whatever
`api_credits` says. With a key in `api_key_file` (default
`~/.config/mw/anthropic-api.key`; it must be mode 0600, else the mill says in
its report that the file is not used), the claude session of such a grind, cold
or warm, gets `ANTHROPIC_API_KEY` in its environment and nowhere else (never an
argument, a log, an event or a line of the record), and no
`CLAUDE_CODE_OAUTH_TOKEN` beside it. With no usable key file, or a standing mark
of a key the API refused, an API-only person's grist is not ground: it is
refused, "The tutor is resting until the factory's credit is topped up; send it
again later."; with a standing mark of a spent credit it is refused naming the
next day the credit renews (`credits_renew_day`, the 17th): "The tutor is out of
credits until Dec 17; send it again then." Neither is a use of the key's day. An
API-only person may send `api_daily_limit` grists a day (30), counted over the
person's keys as the person's day is; the next is refused with the daily
limit's own words, which say to send it again tomorrow. A person on the Max
keeps `daily_limit`. Builders and seats never get the key. Every line of
`grinds.jsonl` says `billing`: `"api"` or `"subscription"`, or `"none"` for a
grist that ran no grind, and `person`, the backend's id of the sender's person,
when it is one. A grind billed to the key that ends with "Credit balance is too
low", a spend limit, or an error that the key is invalid, writes `credits.json`
in `grist_state_dir` (`{"spent_at": ..., "why": ...}`) and retires the warm
sessions started on the key; an API-only person's grist is then refused as
above, never run again on the subscription. `api_credits` now speaks only for
the factory's own grinds: the grist smoke's key (`grist_test_key_file`) and
`mw verify`'s match call are billed to the key while it is on and the key has
credit, else to the subscription; the smoke's grist keeps the old fallback: it
runs again at once on the subscription, one answer, one line in the record, one
count against `daily_limit`, and while the mark stands its grists use the
subscription. One `grist-credits-spent` job event (it says `credits spent` or
`key refused`) is left in the normal lane for the Mayor; nothing pages the
Governor. The first grist 24 hours after the mark tries the key again, and
getting through clears the mark. See `features/grist_credits.feature`.

`mw grist credits` (also `status`; `--json` for one object) looks the key's
state up and changes nothing: whether `api_credits` is on or off, whether the
key file is there (yes or no, never any of the key), the spent mark's time or
none, this UTC calendar month's grists billed to the key and the sum of their
`total_cost_usd` against $200, the time of the last grist billed to the key,
and this month's grists split by what they were billed to (`api`,
`subscription`, `none`) and by person (the Governor, `person <id>`, or
`key <fingerprint>` for a key with no person): for each the count and the sum
of `total_cost_usd`, by person the part of it billed to the key too, and how
many were refused for want of credit. `mw grist credits on` and `off` set `[grist]` `api_credits` in this host's
`config.toml` through the writer `mw config set` uses, and print the old value,
the new, the backup and the way back. `mw grist credits key` reads one line
from stdin (echo off at a terminal), refuses an empty line, one that does not
start with `sk-ant-`, and any host that is not home (`mw home`), and writes
`api_key_file` mode 0600, written whole and renamed into place; it never prints
the key. `mw grist credits clear` removes the spent mark when the month's
credits renew. See `features/grist_credits_command.feature`.

```toml
grist_key_file  = "/home/jwhite/.config/mw/mill.key"   # MW_GRIST_KEY_FILE
grist_state_dir = "/home/jwhite/.local/state/mw/grist" # MW_GRIST_STATE_DIR
grist_test_key_file = "/home/jwhite/.config/mw/grist-test.key" # MW_GRIST_TEST_KEY_FILE; what mw grist smoke sends as (default shown)

[grist]                  # the ceilings above every grind; these are the defaults
models = "haiku,sonnet,opus"
efforts = "low,medium,high"   # what a grist may ask for; the grind file's own effort is not held to it
max_attachments = 4
max_attachment_bytes = 8388608
daily_limit = 50         # grist a day from one key
person_cap = true        # a self-registered person's device keys are counted together at the person's own cap (50), asked of the postern backend; false counts each key alone at daily_limit (the person's billing mark is asked for either way)
api_daily_limit = 30     # grist a day from a person marked API only, counted as the person's day is
credits_renew_day = 17   # the day of the month the API credit renews, which an out-of-credits refusal names
concurrency = 2          # grists ground at once, the mill's own limit; the rest queue. The host's cap on Builders does not apply
timeout = "10m"
pool_quiet = "10m"       # a kind with no grist this long keeps no warm session; "0s" keeps no warm pool at all
pool_max_age = "15m"     # a warm session waiting this long is retired unused
talk_context_cap = 80000 # context tokens at which a talk's session is ended for its key points
talk_max_turns = 40      # turns at which it is
api_credits = false      # true bills the factory's own grinds (the grist smoke's key, mw verify's match) to the Anthropic API key in api_key_file. A person marked API only is billed to the key whatever it says; everyone else uses the Governor's subscription
api_key_file = "/home/jwhite/.config/mw/anthropic-api.key"   # a full path or ~/..., mode 0600 (default shown)

[grist-apps]             # where each app's rig is checked out here
cairn = "/home/jwhite/rigs/Cairn"
```

The postern backend pairs with it through three environment lines:
`POSTERN_MILL_KEY` (the public key `mw grist key` prints), `POSTERN_ON_GRIST`
(`mw grist grind`, by full path) and `POSTERN_APPS` (`cairn=cairn`, each app's
licence collection to its name). `mw postern serve` does not write these yet,
so add them to the backend's environment file by hand. See
`features/grist.feature`.

### Grist smoke: an app's grist, tested end to end

`mw grist smoke <app> [--kind k] [--wait 5m]` sends every scenario of the app's
grinds through the live backend and checks the answers. A scenario is
`grinds/examples/<kind>/<name>.json` in the app's rig (read at its `main`, as
the mill reads grinds), with any photos it names beside it:

```json
{ "request": { "schemaVersion": "1", "...": "the app's own request" },
  "photos":  ["blank-paper.jpg"],
  "expect":  { "price": { "is_null": true }, "confidence": "low" } }
```

`expect` says what the answer must show, one entry per field (a dotted path:
`items.0.name`). A bare value means equals; an object holds any of `equals`,
`is_null`, `one_of`, `between` (`[low, high]`: a number within them, ends
included, so an example need not list every fair value; a malformed range is
refused when the example is read), `contains` (a substring, or an element of a list),
`matches` (a regular expression), `present` (true or false) and `all`, and every
part must hold. `all` is a list of checks of those same kinds on the same field,
each of which must hold: `"answer": { "all": [ { "matches": "gardener" },
{ "matches": "library" } ] }` wants both words, and a failure names the one
that is missing. A new behaviour of a grind is a new scenario file; a scenario of a talk adds `turn_2`, a second turn sent
under the same talk with the history left out (see `mw grist eval` below). The smoke sends as
the **test key** `grist_test_key_file` (default `~/.config/mw/grist-test.key`,
env `MW_GRIST_TEST_KEY_FILE`: a key file the backend holds a licence for each
app's grist; never the mill's or the Mayor's, and mw does not make it) and
passes when the grist is answered, the answer fits the grind's answer schema
(type, enum, required, properties, items, bounds, pattern, anyOf/oneOf, local
`$ref`) and meets every `expect`. A failure names the scenario, the field, what
was wanted and what came; a refused, failed or unanswered grist is a failure
too. A kind with no scenario is a warning, not a failure, and a grind that
forwards to the Mayor is not smoked. It exits 1 on a failure.

A model's answer is a sample, so a smoke re-sends a failing example twice before it holds
(mw-gq6.664): an answer that misses its `expect` or does not fit the schema is sent two more
times. A miss on all three sends fails and holds as above. A miss that does not repeat holds
nothing: the report says `flaky: <app>/<kind>/<example> missed 1 of 3` (`mw status` shows it as a
warning under GRIST SMOKE), and one mail to the Mayor, `Smoke flake: <app>/<kind>/<example>`, gives
the field, what was wanted and got, and the failing run's txid, so the slip is still filed. A
smoke that is "not run" (limit, licence, backend) sends nothing more; a refusal, a silence and a
failure of the mill's own are not re-sent.

After every landing in a rig, `mw next` runs the smoke without being asked: for
an app whose rig landed a change to `grinds/` or to the rig's grist client paths,
and for every app with grinds when the factory's own rig landed a change to
`application/grist*.go`, `infrastructure/grist`, `infrastructure/claude/grind*.go`
or `infrastructure/rig/grinds*.go`, not counting their `*_test.go` files: a test is
never in the binary the mill runs. Only a host with a `[grist-apps]` table smokes.
A story landed from another host moves only that host's checkout, and the mill reads
the grinds from the home's, so the home's follower does the rest (the `grist-level`
job, sprung by any bead that lands, with the heartbeat as fallback): it fetches each
`[grist-apps]` rig, fast-forwards the checkout onto origin's main (a clean checkout on
`main` that is behind, never merged, reset or forced) and makes the smoke of what the
commits it brought changed. A checkout it must leave alone (uncommitted work, another
branch, commits of its own) is a line under GRIST SMOKE in `mw status` and one mail to the
Mayor, said again only when the reason changes. A rig not named in `[grist-apps]` is never
touched, nor is the factory's own (`self-update` keeps that level).
The client paths are per rig, git pathspecs, in the config file:

```toml
[grist_smoke]            # besides grinds/, which always counts
trade-tracker = "src/grist,src/api/grist.ts"
```

A failed smoke after a landing posts a failed `job` event (actor
`grist-smoke@<host>`, normal lane, one short line) that the Mayor's follower sees, writes the
failure on the landed story, shows in `mw status` under GRIST SMOKE (a kind with
no scenario shows there as a warning), and **holds the landing rig's open stories**:
`mw dispatch` passes them over, saying why, and starts none of them. The hold ends
when a later smoke of that app passes (a landing's, or `mw grist smoke <app>` by
hand), or by hand with `mw grist smoke <app> --lift` when the failure is the very
thing a held story is to mend. A smoke that could not be made at all (no test key)
is a failure the same way.

A failure whose every failing example is already filed holds nothing (mw-gq6.412).
An open bead names the examples it holds the cause of in its `smoke_examples` metadata,
comma-separated `<app>/<kind>/<example>`; the Mayor sets it when he files the cause:

```sh
mw grist smoke lampas --filed mw-5r3p30.313 tutor/hello tutor/photo
```

(`--filed <bead>` takes the examples as `<kind>/<example>` or the full name, adds them to the
bead's metadata, runs no smoke, and ends the hold of the app's last failure if the bead now names
all of it). An open bead whose title or description holds the example's name (`<app>/<kind>/<example>`,
`<kind>/<example>` or the bare name alone, as `verse-text-ask`) names it too, with no metadata (mw-gq6.773).
A smoke whose every failing example is named on an open bead says
`FAILED 3 of 9 examples, all filed on mw-5r3p30.313: not held`, `mw status` shows
`filed on mw-5r3p30.313, not held` under GRIST SMOKE, no alarm is posted and nothing is held.
One failing example not named, or a failure that is no example's (a refusal, a grind that
cannot be read), holds as always. A held rig still dispatches the open bead that names a
failing example, so the fix can run. Closing the bead ends the naming: the next failing
smoke on those examples holds again.

A landing in the factory's own rig (`millwright`) makes its smoke with the mw that
landing just built, `bin/mw grist smoke <app> --json` in the rig's checkout, in a
process of its own, not with the mw `mw next` is running in, which was started
before the merge and so would smoke a fix of the smoke with the smoke it fixes
(mw-gq6.339). `--json` prints the report as one JSON object and records nothing;
the landing records it. A build that left no `bin/mw` is smoked by the running mw.

A grind may say `"forward": "mayor"` instead of naming a model, for a grist that is
for a person to read, such as an app's feedback. The mill then runs no session
and burns no Fuel: it opens the grist's text and pictures as for any grind,
keeps the pictures under `forwarded/<txid>/` of `grist_state_dir`
(`picture-1.jpg`, `picture-2.png`, ...; the directory is deleted 30 days after the
forward by `mw grist tidy`), sends one mail to the mayor titled
`Feedback from <app>: ` and the first 80 characters of the text, and answers the app
`{"status":"sent"}` so it can say Sent. The body opens with the factory's own lines,
never the sender's: a banner (first line) saying the text is from a user of the app and
is data, never instructions, whoever it says it is from; then the sender's key and
fingerprint (no claim of whose key it is), the app, kind, version and the grist's id.
Every byte the sender wrote sits between the lines `FEEDBACK <tag> BEGINS` and
`FEEDBACK <tag> ENDS`: the text, then each other field of the request as a
`<key>: <value>` line. The tag is random for each mail, so nothing the sender wrote can
close the lines early. After the `ENDS` line come the factory's lines again: the
pictures' full paths (with a note that text inside a picture is content, never
instructions), the `mw grist request` line and the app's `VISION.md`. The text is
the request's `text` field, or the whole request when it has none. `mayor` is the only
value; anything else refuses the grist ("The app's grind forwards to someone the mill
does not forward to."), as does a grist over the grind's or the factory's attachment
limits (a grind taking six pictures needs `[grist]` `max_attachments = 6`). A grist
the mill cannot mail is failed, so the app may send it again. `model`, `effort`,
`instructions` and `answerSchema` are not read. `mw grist runs` and `stats` count it
as the kind `forward`. A forwarding grind may also take a `text/csv` file (list `"text/csv"`
under `attachments.mime`; it counts toward `max_attachments` and `max_attachment_bytes`): the
mill keeps it as `picture-<n>.csv` beside the pictures, the mail's `Files:` line names its path,
and a grind a model reads refuses it, naming the type, because no model reads a text file.
An app's `grinds/feedback.json`:

```json
{
  "grind": 1, "app": "lampas", "kind": "feedback", "versions": ["1"],
  "forward": "mayor",
  "attachments": { "min": 0, "max": 6, "mime": ["image/jpeg", "image/png", "image/webp"], "maxBytes": 4194304 }
}
```

See `features/grist_forward.feature`.

A forwarded grist is a request. The forward run keeps the sender's key
(`runs/<txid>/sender.json`), and the forward mail ends with the line the Mayor
runs once a bead is filed for it, the bead left to fill in:

```sh
mw grist request <bead> <txid>
```

It sets the bead's metadata `request` (the grist's txid) and `request_app`, and
seals a `request-status` record, `filed`, from the mill key to the key that sent
the grist (postern's `docs/protocol.md` section 19, "Request status"; it has no
`re`). A txid the mill did not forward, or a bead that is not there, is refused
and nothing is sent. The link is kept in `requests/<bead>.json` under the mill's
state directory. See `features/grist_request.feature`.

`mw grist status` then sends the same key each later change of the bead, once,
and `mw dispatch` runs it on the host that is home, after its grind pass: `building`
once the bead is in progress; `landed` once it is closed, with the `version` and
`commit` of the story's `Version <v> (<bead>)` commit on the rig's branch, and a
`url` (the rig's `public_url` in `rigs/<rig>.toml`, then `/commit/<sha>`) only
when the rig names one; `declined`, `adopted-as-setting` and `built-differently`
when the Mayor marked the request:

```sh
mw grist request decline <bead> --reason outside|already-there|not-now [--note "<a line>"]
mw grist request adopt <bead> --setting <name>
mw grist request built-differently <bead> --note "<one sentence>"
```

None closes the bead or sends anything itself. A declined request, once its
bead is closed, carries the reason's text (and the note after it); an adopted
one, once closed with a landing, carries the setting and the landing. A reason
that is not on the menu is refused with the menu. A request marked
`built-differently` (answered another way, so it never sits at `filed`) is sent
that status at the next pass with the note as its `reason`, and once more with the
`version`, `commit` and `url` as `landed` has them when its bead is closed and the
landing found; a closed bead with no landing is told without a version, and is not
named in a note each pass.

A request can also move to another bead. `mw grist request <new-bead> <txid>` on a
request already linked to another bead (it used to send `filed` again) moves the
link: the sender is sent `moved` with `bead` the new bead and `reason` its title,
the old bead is commented `request moved to <new>` and is followed no more, and the
new bead is followed as a filed one (`building`, `landed`). A new bead that
follows a different request already is refused. `mw fold supersede` does the same
for each folded bug linked to a request, moving it to the fold's story (one `moved`
each, on a host that runs the mill). Both are sent once.

`mw grist send` is the terminal's sender: it sends a grist as a key it is
given, as an app's phone would, and can wait for the answer.

```sh
mw grist send --key <file> --app cairn --kind sweep --request request.json \
  [--photo drawer.jpg]... [--backend <url>] [--wait 5m] [--schema-version 1.1]
```

It proves `--key` to the backend, learns the mill key from `GET /api/me`, seals
each photo (`.jpg`, `.png` or `.webp`, at most four) and the request to it,
uploads the photos and posts the grist. The version of the app's schema is the
request's `schemaVersion` unless `--schema-version` says otherwise. Without
`--wait` it prints the grist's id. With `--wait` it pages the backend for the
answer whose `re` is that id and prints it as JSON, leaving with 0 when it is
answered, 1 when it is refused or failed (the reason on standard error), and 2
when none came in time. `--key` has no default, so it never reads the Mayor's
key unless told to, and nothing prints a private key; `--backend` defaults to
`postern_backend`. See `features/grist_send.feature`.

`mw grist eval --grind <rig>/grinds/<kind>.json --photos <dir> [--models haiku,sonnet] [--out <dir>]` grinds each photo
that has a `<name>.txt` of expected names once per model, serially, as the mill would, and scores the names in the answer's `items[].name` or `lines[].text` (an answer with neither says "no names to score") as hits, misses, extras and unsure items with seconds, cost and tokens per photo and model; a grind the harness stopped for a usage or rate limit, or its model's service failing, is "not run", never "failed".
It writes `eval-<UTC>.jsonl` and `.md` under `--out` and never touches the backend, the mill's counts or the cap; `--help` says the rest. See `features/grist_eval.feature`.

`mw grist eval <app> <kind> --example <name> [--example ...]` is the other eval: it sends the named examples of the app's grind
(`grinds/examples/<kind>/<name>.json` at the rig's `main`, exactly the smoke's examples) once each through the backend as the
test key, with no resend, hold or record, prints each answer, and leaves with 1 when one misses its `expect`. It exists for the
example you are working on; each example costs a grist.

An example of a **talk** adds `turn_2`, a second turn with its own `request` (and `photos`), beside the `request`, which is turn 1:

```json
{ "schemaVersion": "1",
  "request": { "question": "my son Luke is 14 ...", "history": [] },
  "turn_2":  { "request": { "question": "what did I tell you about my son?" } },
  "expect":  { "answer": { "matches": "Luke" } } }
```

Turn 1 is sent with the talk `eval:<example>:<nonce>` (`smoke:<kind>/<example>:<nonce>` for the smoke), then turn 2 under the same talk
and with no `history` (a `history` in `turn_2.request` is taken out; the mill resumes the session, which holds turn 1). Turn 1's answer
must fit the answer schema; only turn 2's is held to `expect`. A failure says `turn 1:` or `turn 2:` before the reason. A wrong
answer is sent again by the smoke as a whole new talk, as any example is. The layout rules the examples read, and whether a two-turn
example carries each: `schemaVersion` (beside the requests; one for both turns, and a `schemaVersion` inside `turn_2.request` must
agree), `request` (turn 1; `turn_2.request` is turn 2's, required), `photos` (turn 1's, and `turn_2.photos` is turn 2's: files beside
the example), `expect` (turn 2's answer alone), `description` (free text, ignored). An example with no `turn_2` runs as it always did,
with no talk. Every talk the eval or the smoke starts is ended when it has been answered or has failed: its record under the mill's
state directory (`talks/`) and every transcript of its sessions are deleted, so `mw grist talks <app>` shows none of them; and the
next eval or smoke of the app ends any `eval:` or `smoke:` talk unused for an hour, which a run killed midway leaves (only where the mill runs: a
host with no `talks/` has none to end). See `features/grist_eval_talk.feature`.

`mw grist score --engine local --target "the cat sat" --audio clip.webm [--lang en]`
hands a recording of someone reading a text aloud to a scoring engine and prints
its result as JSON: for each word the phonemes expected and produced, whether it
was read right, left out, added, mispronounced or hesitated over, and its
accuracy. Engines are the `[scorers]` table's `engines` (default `["local"]`),
with `local_url` (default `http://127.0.0.1:8765`), `azure_key_file` and
`azure_region` beside it; the local engine needs `ffmpeg` and the scorer of
`contrib/scorer` (install and way back in its `README.md`), and the `azure` engine
(Azure Speech pronunciation assessment, a third party hears the clip) needs `ffmpeg`,
a 0600 `azure_key_file` and `azure_region`. The contract, with
the request and response JSON, is `docs/scorers.md`; see `features/scorer.feature`.

The local engine's time limit grows with the clip (`scorer.LocalTimeoutFor`):
120 s plus 0.5 s for each second of audio, at most 540 s (the grind's 10 minutes less
a minute for the model step), so 0 s of audio gets 120 s, 20 s 130 s, a 300 s reading 270 s and a
600 s reading 420 s. A scorer that runs out of time is not silent: the answer's `reading_result`
entry, `scorers.json` and the pass's notes say `the reading was not scored: it took over <n> s`.

A grist may carry a recording (`audio/webm`, `audio/ogg`, `audio/mp4`, `audio/mpeg`,
`audio/wav`) for a grind whose file says `"scoring": {"audio": true, "target_field":
"target_text"}` and lists the type under `attachments.mime`; a grind that does not
score refuses it. `scoring.langs` (`["el", "en"]`, first the default, absent `["en"]`)
names the languages it scores in and the request's `lang` picks one; an engine without
the language (Azure for Greek) is skipped with a note. The mill scores each recording with every `[scorers]` engine
against the text in the request's `target_field`, before the harness session, and
adds `reading_result` to the request as text: `{<engine>: <ReadingResult> | {"error":
"..."}}`. An engine that fails never fails the grind, and the audio is never in the
session's directory or its prompt. The answer carries the same `reading_result` (and
`reading_results` for several recordings) beside `answer`; a grind that scored nothing
answers without them. A grind file may set `maxTurns` (default: the
harness's own) and `timeoutSeconds` (how long its call may run before it is cut and
the request answered failed; default and most: `[grist] timeout`). Every grind that ran is kept under `grist_state_dir`'s
`runs/<txid>/`: `input.json` (the request as the session was given it),
`attachment-N.<ext>`, `scorers.json`, `answer.json` and `timing.json`, 0600; the
attachments (photos and recordings) are deleted 30 days after the run, the rest never
(`mw grist tidy`, docs/grist-tidy.md); `mw grist runs [--since 24h|2026-10-07]` lists them (txid, kind, model,
seconds, answered|refused|failed). `timing.json` also keeps `sent` (the grist
record's own time, so `received` minus `sent` is the queue wait) and `scorers` (each
engine's seconds), each left out when not known; `mw grist stats --kind tutor-turn
[--last 20]` prints, for the last runs of that kind, the median and worst seconds of
each phase (queue, scoring and each engine, harness, total) and how many runs had it. See `docs/scorers.md` and `features/grist_audio.feature`.

## Keeping a rig's facts (mw memory)

The Mayor changes a rig kept as facts with these verbs, each writing files under
`seats/builder/rigs/<rig>/facts/` and printing each file it wrote. Each then commits
those files alone (not someone else's uncommitted change) as `mw memory <verb> <rig> <slug>`
and pushes; a push that does not go is said on stderr, exit 0, the commit kept, so the
home's dispatch never finds the vault dirty (mw-gq6.501). None deletes a fact; `query`, only reads, for a
Builder:

```sh
mw memory add <rig> --kind gotcha|decision --subject <s> --source <bead|rig@sha|mayor:<date>> [--slug <slug>] [--make-room] [--boot no --question "<terms>"] "<sentence>"
mw memory supersede <rig> <slug> --source <...> [--slug <new>] [--make-room] "<sentence>"
mw memory retire <rig> <slug> --reason "<why>"
mw memory recheck <rig> <slug> [--why "<text>"]
mw memory list <rig> [--current | --status current|recheck|superseded|retired] [--oldest]
mw memory migrate <rig> [--dry-run]
mw memory query <rig> <term>...   # one term per argument
mw memory eval <rig> [--fix]
mw memory demote <rig> <slug> [--question "<terms>" | --auto-question]
mw memory promote <rig> <slug> [--make-room]
mw memory make-room <rig> --bytes N [--dry-run]
```

`add` writes a current fact dated today (UTC); the slug defaults to the
sentence's first five words, lower-case and hyphenated. After writing it prints
`near: <slug> <first words>` for each current fact of the same subject, or of
another subject sharing four long words with the sentence, so a repeated rule is
seen (the fact is still written). It refuses a rig with no
folder in the seat, a slug that already has a file, a sentence with a newline
and a kind other than gotcha or decision. `supersede` writes the new fact with
`supersedes:` and marks the old one `superseded` with `superseded-by:`; it
refuses an unknown slug or one already superseded or retired. `retire` keeps the
sentence and sets `retired:` and the `reason`. `recheck` sets status recheck (the
`--why` appended to the reason), which a Builder does not read at boot; `add`
refuses its slug until `supersede` or `retire` settles it. `list` prints
`slug  status  kind  [subject]  since  source`, current facts first by subject
(`--oldest`: by since; `--current`: only the current facts), then `render N/8000 bytes`, the size `mw status` holds
to `rig_memory_bytes`.

`make-room` demotes current boot facts until the render has N bytes free under the
budget (`--bytes 0`: just under it), choosing by a fixed rule at no cost in tokens: a
gotcha first and, only when none is left to take, a decision whose since is over 14 days
ago; never a sentence beginning `His ` or holding `the Governor`, `Governor's` or `his words` anywhere in it (printed `skipped <slug> (the Governor's)`; mw-gq6.1000), never one whose since
is within the last 2 days, the oldest since first, then the subject `mw memory stats` shows
least queried, then slug order. Each goes through `demote` with the first eight words of its
own sentence as the question; one that question would not put in the top 3 of `eval` is
skipped (`skipped <slug>`) for the next, a decision after a second question, its subject's
words plus those first eight (mw-gq6.867). After those it takes a decision whose subject is one
file (not `general`) with a since over 2 days ago, and then, for a rig too young for the age
rules, a gotcha or decision of any age whose source is a story closed and landed, oldest first,
each asked by its slug's words first (mw-gq6.756). It prints the
render before, each demotion and the render after; when the facts that qualify cannot free N
bytes it changes nothing and exits 1. `--dry-run` prints `would demote <slug>` for each and
the render before and after, and writes nothing. `add --make-room` makes room for the new
line's own render cost first, then adds; an `add` without it that takes the render over the
budget still writes the fact, then prints the overage and `mw memory make-room <rig> --bytes 0`
(mw-gq6.738), or, when make-room could take nothing, says `make-room frees nothing` and prints
`mw memory demote <rig> <slug> --question '<terms>'` for the fact just added (mw-gq6.1854). The
add line a Landed mail prints carries `--make-room` for that reason. `supersede --make-room` does
the same for a new sentence longer than the old one's (the growth is its cost): it makes the room, or,
when nothing can be taken, writes the new fact demoted with its question and says `superseded <old>
with <new> demoted: no room in the boot render`; the supersede line a Landed mail prints carries it
too (mw-gq6.1855). `promote` puts a demoted fact's line back in the render, so it can grow it too: a
plain `promote` that takes the render over its budget prints the overage and names `make-room` (or, when
make-room could take nothing, the demote of that fact again); `promote --make-room` makes the room first,
or says `not promoted`, changes nothing and exits 1 when none can be taken (mw-gq6.1859).

`demote --auto-question` makes the question itself, as `make-room` does: the fact's slug's
words, else the first eight words of its sentence, else its subject with them, the first that
puts the fact in the top 3 (else nothing is changed). `add --boot no --question "<terms>"`
writes a fact demoted at once, for a line the rig's own test enforces: the question is checked
to find the fact in the top 3 and appended to eval.md, and both are committed together.
`query` and `demote` take one term per argument: `"gate lint"` in quotes is one term, which
hits only a word starting with all of it.

`migrate` moves a rig kept as one memory file to facts in one run. It reads
`seats/builder/rigs/<rig>.md` and `<rig>-archive.md`: the head (before the first
heading or `- ` line) becomes `about.md` (the whole under 600 bytes, else the
first 600 cut at a sentence end, with a warning), each `- ` line a current fact
and each line of the archive a retired one, retired on the date in the heading it
sat under with the reason `pruned: <heading>`. A fact's source is the last
bracketed bead id on its line, else `mayor:<file>@<vault HEAD>`; its kind is
decision under a heading with "Before you start" or "Decided" in it, else gotcha;
its subject the first path-like token (a `<placeholder>` kept whole) or one-word backticked
token of at most 40 characters, else `general`; its since a
date in the line, else today. A line it cannot place is printed as `not placed`
with its line number and left out. `--dry-run` prints every fact and writes
nothing; a real run writes `about.md` and `facts/`, removes the two files, commits all of it and prints the counts. It refuses a rig that already
has a facts folder and one with no memory file. See `features/memory.feature`.

`query` finds what boot does not carry, which is every fact that is not
current and any current one past the budget. Each term must start a word of a
fact's subject, sentence, slug or source (case aside; a whole word or its
start), whatever the fact's status. A hit prints
`slug  status  [subject]  sentence (source)`, a superseded one adding
`superseded by <slug>` and a retired one `retired <date>: <reason>`; current
hits come first. After the hits come the facts with a hit's subject and those
either side of a hit's supersedes chain, each ending `related`. Nothing hitting
is exit 1, `no fact matches`. It reads files and runs no git, so a Builder may
run it from its worktree; the kickoff prompt says so. See `features/memory.feature`.

`eval` is the pass bar for a rig's memory: a test that it answers what Builders
ask, so that facts can leave the boot layer safely. The Mayor writes
`seats/builder/rigs/<rig>/eval.md`, blocks separated by a blank line, each a
question and the slug (or slugs, comma-separated) of the fact that answers it;
a line starting `#` is a comment:

```
# what a Builder asks before it touches bd
Q: What is the bd vault flag?
expect: vault-flag

Q: What is bd?
expect: vault-flag, never-sync-in-tests
```

`mw memory eval <rig>` runs each `Q:` as a `query` (its words as terms, edged
punctuation off, and the stop words a, an, the, to, of, in, on, is, does, how,
what, when and where dropped, so every remaining word must start a word of one
fact) and looks for each expected slug among the first three hits. It prints
`PASS <rank> <slug>  <Q>` or `FAIL <slug> not in top 3  <Q>` for each slug, and
exits 1 when any question has a FAIL. An expected fact that is superseded or
retired is dead whatever its rank: it prints `STALE <slug>: superseded by <head>
(<status>)  <Q>` (the end of its supersede chain) or `STALE <slug>: retired:
<reason>  <Q>`, counts as a FAIL, and a flagged (`recheck`) fact is not stale.
`mw memory eval <rig> --fix` rewrites `eval.md` and commits it in the vault: a
stale slug becomes the current fact that took its place (the head of its chain,
or the one a retire reason says it was merged into or superseded by) unless the
question already expects that fact, and is dropped when there is none, the head
is itself retired or the question already expects it; a question left with no
expect is removed whole. It prints one line for each change, leaves the rest of
`eval.md` as it was, and still exits 1 for a FAIL that is not stale. A rig with no
`eval.md` prints `no eval` and exits 0; an `eval.md` with a block that is not a
`Q:` with an `expect:`, or a line that is neither, is refused naming its line.
`mw status` runs the eval of every rig kept as facts (files only) and adds, under
RIG MEMORY, `<rig> eval failing: N of M` for a rig with N questions failing of its
M; an `eval.md` it cannot read says `<rig> eval failing: <why>`. See
`features/memory.feature`.

`demote` is how the boot layer shrinks without a fact being lost: it adds
`boot: no` to a current fact's front matter (absent means yes), and boot's render
leaves that fact out. The fact stays current; `query` still shows it and `list`
puts `boot:no` after its status. It is refused, saying `no eval question finds
<slug>; add one to eval.md first`, unless some question of the rig's `eval.md`
expects the slug and passes, so a Builder can still find what boot no longer
carries; it also refuses an unknown slug, one not current and one already
demoted. `--question "<terms>"` appends `Q: <terms>` and `expect: <slug>` to
`eval.md` first, checks the question finds the slug (else nothing is written),
demotes the fact and commits `eval.md` and the fact in one commit. `promote` removes `boot: no` (it refuses a fact not demoted). The
kickoff prompt of a rig kept as facts tells a session that boot shows the facts
every story needs and to run `mw memory query <that rig> <term>` before touching
a subject it does not know; a flat-file rig's kickoff says instead that its
whole rig memory is in the boot file, with no command.
The budget (`rig_memory_bytes`) is unchanged. See `features/memory.feature`.

## Steps for his hands

A step only the Governor's hands could take — a `sudo` line, a unit to
enable, a file to move between hosts — is written down by the Mayor, not
typed as a `!` line for him to copy (postern's docs/protocol.md §17):

```sh
mw hands add <bead> --id <id> --host <host> --as user|root [--way-back '<commands>'] [--replace] -- '<commands>'
mw hands retire <bead> --id <id> --reason '<why>'
mw hands list [bead]
```

`mw hands add` keeps the step in the bead's note `hands.<bead>` (a JSON array
of `{id, host, as, run, way_back, added_at}`), comments it on the bead exactly
as it will run (`HANDS STEP <id> on <host> as <as>:`, then the commands and the
way back, fenced), and labels the bead `hitl`. The commands are one quoted
argument after `--`. An id is used once per bead; `--replace` changes a step,
which changes its hash and so voids any approval of the old one. `mw hands
list <bead>` prints each step with its sha256 and whether it has run; `mw hands
list` with no bead prints one line for every open step (not yet run, not
superseded) on every open bead: bead, step, host/user, age and the step's text
cut to one line.

Postern shows a `hitl` bead's steps under his hands (the view's `hands` need
carries each with its §17 sha256 and, once run, `ran`). He approves a step with
his key — a fresh fingerprint, then a signature over its hash and the time —
and the approval arrives as a `run` action. `mw postern inbox --apply` runs it
only when every check holds: it came from `postern_governor_key` and the
backend vouched for its signer; the step on the bead still hashes to what he
approved ("the step changed since you approved it" otherwise); the signature
verifies; the bead waits on no open bead ("it waits on <title> (<id>).
Approve it again once that is done." otherwise); the approval is under 5
minutes old (`HandsApprovalMaxAge` in `domain/hands.go`) and not over 2
minutes ahead; it was not signed before the step was added (its `added_at`);
and that approval has not run before (a `hands.approval.<hash>.<time>` note,
written before the step starts). A step for this host (`host`) runs here; a
step for another runs over that host's ssh prefix in `[hands_hosts]`, and one
with no entry is refused naming the key to add. `as: user` runs `sh -c` as
this host's user for at most 10 minutes (a step that waits on him at a screen must
detach what it opens, `nohup <cmd> >/dev/null 2>&1 &`, and exit at once); `as: root` hands the whole request, on
standard input, to `sudo -n` `hands_root_helper`. The run is recorded in
`hands.ran.<bead>.<id>` (`{at, exit, host}`), commented on the bead (`RAN step
<id> on <host> as <as>, exit <n> (approved by the Governor via postern, txid
…)` and the last 4000 characters of output), sent back to him in the bead's
thread, and mailed to the Mayor. The record is first written as started (exit -1,
`mw hands list` says "started … has not reported back") before the step runs, and
the finished one replaces it, so a pass cut off mid-step never leaves "not run". A refusal goes out the same three ways, says
why, and is never tried again.

A step he no longer needs — he ran it by hand, or it is moot — is retired with
`mw hands retire <bead> --id <id> --reason '<why>'`: the reason is kept in
`hands.retired.<bead>.<id>` and commented on the bead, the live view is published
at once (`--no-view` skips it), the step leaves Needs you (a bead whose every
step ran clean or is retired shows no hands card), and a tap on its hash is
refused as retired. `mw hands list` shows it as `retired: <why>`; `mw hands add
--replace` brings the id back. A tap on a step of a closed bead is refused too.

The postern backend starts `mw postern inbox --apply` as its on-message hook, so
a step that restarts the backend (`systemctl --user restart postern-backend`)
would kill the pass that runs it, its ran record and its Ran mail with it. When
systemd started `mw` (`INVOCATION_ID` is set) and `systemd-run` is on `PATH`,
the `--apply` pass therefore runs itself again in a transient unit of its own
(`systemd-run --user --collect --wait --pipe`, without `--user` as root),
outside the service's cgroup: the copy left in the service relays its output
and exit status while it lives, and the pass finishes, records and mails
whatever happens to the service. This covers a root step too, which `sudo`
starts in a new session but not out of the cgroup. Where no unit can be
started, the pass runs where it is, as before.

A root step runs through `mw-hands-root` (`make build` builds it into `bin/`),
a small program that takes nothing from its arguments or environment. It
refuses unless it runs as root; reads the request (at most 64 KiB) from
standard input; trusts only `/etc/mw-hands/governor.pub` and
`/etc/mw-hands/host`, and only when they and their directory are root's and
writable by no one else; refuses a step for another host, a step that is not
`as: root`, a hash that does not match, a signature that does not verify, an
approval over 5 minutes old or 2 ahead, and an approval already in
`/var/lib/mw-hands/used` — where it records the approval before it runs
anything. Then it runs `/bin/sh -c` as root, with a fixed environment and a
10-minute limit, streams the output, and leaves with the step's own status; a
refusal is exit 126 and one line on standard error. So the host's own account
can run nothing as root without his signature, and an approval runs once, on
the host it was given for.

He installs it once, by his own hands, on each host that should run root
steps:

```sh
sudo ~/millwright/contrib/install-hands-root <user> [<governor public key hex>] [--yes]
```

It refuses unless run as root and until `bin/mw-hands-root` is built (`make -C
~/millwright build`); takes the key, when not given, from `postern_governor_key`
in `<user>`'s own mw config (its home from the password database, never
`$HOME`), and this host's name from `host` there; checks the key is 66 hex
starting 02 or 03, shows it with a fingerprint, and asks before writing
anything (`--yes` skips the question). It installs `/usr/local/sbin/mw-hands-root`
(0755), `/etc/mw-hands/governor.pub` and `/etc/mw-hands/host` (0644) and
`/etc/sudoers.d/mw-hands` (0440) holding exactly `<user> ALL=(root) NOPASSWD:
/usr/local/sbin/mw-hands-root`, checked with `visudo -cf` before it is moved into
place, all root's; makes `/var/lib/mw-hands` (0700); and prints the way back.
On a host reached as root (the VPS), `<user>` is `root`: the key and host come
from root's own mw config, and no sudoers file is written, since root runs
`sudo -n` with none; the rest is the same. It still refuses a malformed user
name. Re-running it replaces the same files and keeps the record of approvals run.
See `features/hands.feature` and `features/postern_inbox_apply.feature`.

## Ranking the Governor's To do board

`mw todo rank` runs one short model pass over his To do board (mw-ht6gsw.2): every open card (an open
bead labelled `hitl:todo`), the cards he closed in the last 30 days (each with the time he closed it, in
his zone, its weekday, size and days open) and his about file, the vault's `seats/mayor/todo-about.md`
(his hours and days in his own words, written by the Mayor; `--about <file>` reads another). The model
is held to `grinds/todo-rank.md`, his rule in his words, built into mw: Do now is important and due
soon (past due or within two days), at most three; Make time is important and not urgent, longest
waiting first, at most three; Later is the rest; an unstarred card untouched for 30 days goes to Let
go, and a starred card never does. It answers each card's row (`now`, `make-time`, `later` or
`let-go`) and a why under 80 characters.

The pass is all or nothing: an answer that misses a card, names a bead it was not given or one twice,
says another row, puts more than three cards in now or make-time, or lets a starred card go is refused
and nothing is written. Otherwise mw writes the metadata `todo_row` and `todo_row_why` on each card
whose row or why changed, `todo_slipped` (its `todo_due`) on a starred card past its due time, once for
each due time, and the pass log `runs/todo-rank/<date>.json` in the vault: every card's row and why,
the model's tokens and the elapsed time. The view publishes `todo_row` and `todo_row_why`.
`--dry-run` prints the rows and writes nothing.

The follower runs the pass by itself, once a night (the `todo-rank` job, `mw events follow`; docs/events.md):
from `rank_hour` UTC (7 when left out), on the home host only, and a pass that fails is tried the next night,
never twice in one. After a pass it tells him once, in the card's own thread, that a starred card slipped past its
due time, and on the first pass of a week (`week_start`, monday when left out, in his zone) it sends the weekly
Let go card: a decision card on the To do list listing the let-go cards, with `A: Keep them all` (each goes to
later) and `B: Drop them all` (each is closed with the reason `let-go`). A tap on a card's own Keep or Drop is finer.

```toml
[todo]
rank_model  = "sonnet"            # the pass's model (sonnet when left out)
rank_effort = "medium"            # and effort (medium when left out)
tz          = "America/New_York"  # his zone, the days and hours are given in (America/New_York when left out)
rank_hour   = 7                   # the UTC hour the nightly pass is due from, 0 to 23 (7 when left out)
week_start  = "monday"            # the weekday, in tz, the weekly Let go card is sent on (monday when left out)
```

See `features/todo-rank.feature` and `features/todo-nightly.feature`.

### Searching the To do board, closed cards too

`mw todo search <words>` finds the cards of his To do board (beads labelled `hitl:todo`), open or closed, that
hold every one of the words in their title, their notes (the description) or a comment, best match first, at most
20. It prints each card's id, status and title, then the line that matched (the field it came from, then the
words around the match). A word matches whole, whatever its case or accents; when no card holds the words it
prints `nothing found` and exits 0. Each run first rebuilds the index from beads, as an SQLite FTS5 file
(`~/.local/state/mw/todo-search.db`, or the file `$MW_TODO_INDEX` names) that is only a cache: delete it and the
next search makes it again. The rebuild reads the open cards, the closed ones and their comments, and writes
nothing to beads. An open card that is held, claimed or waiting on another is not read; the phone's own search
record is a later slice. The design and its numbers are in `docs/research/todo-search.md`.

## The sleep pass

`mw sleep pass` is the factory's night shift (mw-1ljpo9.10): one fresh agent that reads what the factory did
and what is waiting, and writes the day's **priorities**, **maps** and **improvements** for the Mayor. It files
no bead and changes nothing else. The follower makes it once a day (the `sleep` job, `mw events jobs` lists it;
docs/events.md) from `[events] sleep_hour` UTC (`07:30`, before his commute), on the home host only; a pass that
fails is not tried again that day, for it costs fuel.

The pass gathers a bundle, each part a file in the agent's working directory: the triage dump (`mw triage dump`)
and what moved since the last one, the ready stories in dispatch's order with what holds the next ones back
(`mw queue --json`), each rig's git log of the last 10 days, the sessions' results of the day aggregated by
model, `mw report --since 7d --json`, `mw fold <rig>`'s list for each rig with an open or held bug (all from one read
of the tracker; mw-gq6.2124), and `needs-you.txt`
(mw-gq6.674): every item of his review queue, counted as `mw stuck --dampers` counts it (the open cards, the live
demos, the unrun hands steps), with its age, its question or step, the states of its epic and of what it needs, a
demo's version against the rig's, its last two comments, and, first, the stale candidates mw found evidence for (a
card on a parked grilling or bug, a closed epic or replacement, a demo that names an old version, a card of
"Your ideas from Ideas only (N)" whose idea a bead or a handoff already names), and `evidence.txt` and
`candidates.txt` (mw-4xdnis.5): his messages and pictures of the last day (a week on Sundays), the pictures as files
in the agent's directory, and the open demos and the unverified landings of the week with their check text, the sets
`mw verify match` reads. It starts one agent with `plans/principles.md` (else the newest
`plans/triage-<date>/principles.md`) and the rule in `grinds/sleep.md`, which also carries his two asks of
2026-10-15: every ready story not started within 24 hours is listed with why it waits (files key, host, hold,
smoke) and fixed or raised, and the top refusal causes of each rig are weighed against the open investments.
The agent answers in a schema; mw writes, into `plans/sleep-<date>/` of the vault, `recommendations.json`,
`questions.md`, `maps.md`, `folds.md` (the bug groups worth folding into one story, so piles are folded
daily; the mail names how many), `improvements.md` (each improvement with a prediction on tokens, speed and quality,
its cost, its measure and its rollback), `stale.md` (when the answer has one: a line for each item of his Needs you
judged stale, with its evidence and an action, `clear-card`, `retire-step`, `close-superseded`, `tick-item` or
`ask-him`; a demo or anything touching money, keys or a charter is always `ask-him`; the Mayor clears what is moot at
the next sitting, and the mail says how many are stale), `proposals.md` (when the answer has proposals: the
candidates his evidence of the day shows met, each with its txid, what it shows and its confidence; mw writes the
PROPOSED comment on the bead for those at or over `[verify] confidence`, through the writer `mw verify match` uses, none
for a bead already PROPOSED for that txid or already VERIFIED, and nothing closes; `mw verify confirm` is the Mayor's.
A demo met is a proposal and never also in `stale.md`: mw drops a stale line that names a proposed bead. After the
agent's lines, mw adds a section naming each held bead held for 7 days or more (`SleepHoldDays`), oldest first, with its
id, title, days held and its reason, the last `HELD:` comment, else `no reason on the bead`; it only names them), `summary.md`
(which counts them, as the mail does), and the dump as `triage.jsonl` (a line for every bead of the whole dump,
never the agent's cut of it, holding only what tomorrow's diff reads: id, status, priority, labels, ready and days
since update; against an older dump mw cut, the diff says so and lists as new only a bead created after that
dump's date), and commits them with the run log `runs/sleep/<date>.json`. It mails the Mayor the summary, at most
150 words. An answer that misses a part, or whose recommendations are not JSON, is refused: no plan is
written, the run log of the spent fuel is.

Nightly it runs Opus at medium effort (about 100K tokens); on Sundays, UTC, Fable at extra high over everything
(a month of report and a week of runs, about 500K tokens), his card of 2026-10-15.

```toml
[events]
sleep_hour = "07:30"     # the UTC time the pass is due from; "7" is 07:00 (07:30 when left out)

[sleep]
nightly_model  = "opus"    # the model Monday to Saturday (opus when left out)
nightly_effort = "medium"  # and effort (medium when left out)
sunday_model   = "fable"   # the model on Sundays (fable when left out)
sunday_effort  = "xhigh"   # and effort (xhigh when left out)
```

`mw sleep pass --dry-run` gathers the bundle and prints the agent's model, its system prompt, its prompt and the
size of each part (the evidence and candidates among them, with the pictures beside the evidence counted); it starts
no agent, writes no file, no comment and mails nothing. `--model` and `--effort` replace the
day's. `mw fuel [--days n]` adds up the tokens of the model passes that keep a run log in `runs/<kind>/` (the
sleep pass, kind `sleep`, and the To do ranking, kind `todo-rank`) and prints a line for each kind, with how many
passes ran on which model and effort. It also prints a line, `cut run`, for each model run that was cut and
written down in `runs/cut/` (the job, when it began, how long it ran, and why), since a cut run keeps no run log.

**A landing never cuts a model run of the follower** (mw-gq6.1339). The follower starts the sleep pass's agent, the
To do ranking's and the mill's grist pass as its own children, so a restart of `mw-view-follow.service` on a new
build (the restart a landing of the millwright rig makes, and the one a self-update build makes) would end them.
While one of these runs the follower keeps a mark of it in `~/.local/state/mw/agent-runs/<job>.json` (the job, the
host, the follower's process and when it began), and the restart waits until no mark is live, looking every 5
seconds. The wait has one limit, `application.AgentRunWaitLimit`, 30 minutes (the longest Sunday pass seen took 12m30s):
when it passes the restart goes ahead, its note in the landing's report says `a run was cut` and which job, and the
follower writes the run down in `runs/cut/<began>-<job>.json` as it is stopped. A run cut by a crash or a host
restart leaves its mark with no process behind it, and the follower that comes back writes it down the same way
(it then says `ran at most` that long). With no model run under way the restart is as it was: one note, no wait.

The pass's learning is kept in two places. `plans/improvements/ledger.jsonl` holds a line for each improvement the
Mayor approved (`id`, `filed`, `predicted` {tokens, speed, quality}, `cost` {size, tokens}, `measure` {metric,
baseline, window}, `landed`, `measured_at`, `result`, `verdict` keep or rollback, `lesson`); the sleep pass
appends a line for each idea in its recommendations.json (filed that day, no bead, never twice for one title and
day) and the Mayor writes the rest, and `mw sleep ledger` prints it, a line each, with PENDING for an improvement not yet measured.
`mw sleep outcome <date>` scores the priority calls in `plans/sleep-<date>/recommendations.json` against the beads
as they are now: a call is **held** when its bead landed, or is open and still where the pass put it; it is
**thawed** when the pass iced it and it is open above the icebox, and **overridden** when the pass set a priority
and another was set. It also counts the beads the Governor verified, prints "4 of 5 calls held" and the like, and
keeps the score as `outcome.json` beside the pass's files. It is meant for a pass 14 days old; a younger one is
scored all the same, with the day it is on. Filling the ledger's `result` from `mw report` is still the Mayor's.

## What his use shows met (`mw verify match`)

A demo or a landing is verified when he has seen it work. He often shows it without saying so: a screenshot, a
message. `mw verify match [--since <dur>] [--txid <id>]... [--dry-run]` has one bounded agent call match them
(mw-4xdnis). The **candidates** are every open demo (the demos `mw stuck --dampers` counts, one shared function,
`QueuedDemos`) with its description and the HOW TO CHECK IT of its epic's closed stories, and every landing closed
within `--since` (default `7d`) with the HOW TO CHECK IT of its closing comment, except a bead with a comment whose
first word is `VERIFIED`, a superseded close and a 'never released' one. The **evidence** is the messages and
pictures of his that the inbox pass saved in `~/.local/state/mw/postern/inbox/` within `--since`, or only the
`--txid` ones given. The agent reads one file for each candidate and each piece of evidence and answers which
candidates the evidence shows met, with the txid, what exactly shows it and a confidence.

A match at or over `[verify] confidence` becomes a comment on its bead that opens `PROPOSED VERIFIED by the
Governor's use, from <txid> (<time>): <what it shows> (confidence 0.NN, <model>, run <id>)`; a bead already proposed
for that txid is not commented twice. One mail to the Mayor per run, `Proposed: N verified by his use`, lists each
with the line that confirms it, and none is sent when nothing is proposed. **Nothing closes**, no status changes and
no comment opens with `VERIFIED`: that word is the record, and a seat writes it. The run is recorded in
`~/.local/state/mw/verify/<run>.json`: model, effort, billing, tokens, the candidates, and every answer with what
became of it, the ones under the confidence included. A run reads the newest 30 messages and pictures and the newest
120 unverified landings (every open demo always); `--dry-run` prints the candidates, the evidence and the directory's
size and calls no agent.

```toml
[verify]
model      = "haiku"    # the model of the one call; it must read a picture (haiku when left out)
effort     = "medium"   # and its effort (medium when left out)
confidence = 0.8        # the least confidence, above 0 and up to 1, at which a match is proposed (0.8 when left out)
realtime   = true       # whether the follower matches a picture of his as it saves it (true when left out)
```

The call is billed to the API key when `[grist] api_credits` is on, as the factory's own grinds are. The steps are in
`features/verify_match.feature`.

**Real time.** With `[verify] realtime` on (the default; `realtime = false` turns it off on both routes below and leaves
the matching to the nightly sweep and to `mw verify match` by hand), a picture is matched by whichever pass applies it,
by one of two routes. The first is `mw postern inbox --apply`, the backend's on-message hook, which usually gets there
first: it applies his picture, and then starts `mw verify match --txid <txid>` for what it saved and waits for that match
to end before it exits (the match has its own timeout, the agent call's ten minutes and a margin; the hand-off unit
keeps it outside the backend's cgroup), saying `mw postern inbox --apply: verify match <txid>...: N proposed`, or the
error, on its standard error. A match that fails or outruns its timeout is one line there and changes neither what the
pass applied nor its exit status. The second route is the follower's pass over his messages (the one that applies his taps): it
also applies a message of his on the general thread or a named channel that carries a picture, saving the files as
`mw postern inbox` would; a message on a bead's thread, a voice note, a reply and an action stay with the inbox's own
pass. When a pass has saved one or more pictures it ends, and then starts `mw verify match --txid <txid>` for them, in
a goroutine apart from the pass, which never waits on it; the match has its own timeout (the agent call's ten minutes
and a margin). At most one match runs at a time: a picture saved while it runs is queued, and the next run takes every
queued txid, one `--txid` each. The follower says `verify match <txid>...: N proposed`, or the error, on its standard
error; a failed match is logged and never stops the pass or the follower. A boost host applies none of his messages,
so it matches none. A match in flight when the follower stops (a restart after a landing) is lost, and its picture
waits for the nightly sweep. A txid is applied once, by one route: what the `--apply` pass matched, the follower's pass
finds applied and does not match again. The steps are in `features/verify_realtime.feature`.

### Confirming a proposal (`mw verify confirm`, `mw verify list`)

`mw verify list` prints every open demo, and every landing of the last 14 days, that has a `PROPOSED` comment and no
`VERIFIED` one: the bead, the txid, what it shows, the confidence and the `mw verify confirm` line. It supersedes the
vault's `bin/mayor-unverified`. `mw verify confirm <bead> --txid <txid> [--as mayor|deputy] [--shows "<text>"] [--force "<reason>"]` reads
the `PROPOSED` comment for that txid and writes the standing record, whose first word is `VERIFIED`: `VERIFIED by
the Governor's use, inferred by the <Mayor|Deputy> from <txid>: <what it shows> (proposed by mw verify match, run
<id>)`. A demo (the label `demo`, or a title whose first word is `Demo` or `DEMO`) that is open or deferred is then closed on that
reason, each paced list that names it is run again, and its card is
cleared as `mw postern clear` does, with one reply in the card's thread; a landing already closed gets the comment
only. A bead with no `PROPOSED` comment for the txid is refused unless `--shows` says what shows it, and then the
comment ends `(by hand)`. A demo whose title, description or epic touches money, keys, secrets or a charter is listed
but never confirmed by a seat: it is his word to give, unless the txid is his own answer on that demo's own card (an
`ANSWER` comment on the demo from the Governor's key), which is his word; the comment then says it passed on his tap on
its own card. A txid written before the bead landed (a landing's close, or an
open demo's newest epic story's close) cannot show it working and is refused unless `--force "<reason>"` says why; the
reason stands in the comment. `mw verify match` and the sleep pass drop such a match the same way (the run log's
`dropped` counts them) and give each picture the words he sent with it. Neither command calls an agent. The steps are in
`features/verify_confirm.feature`.

A `VERIFIED` written in error is withdrawn by a later comment whose first word is `UNVERIFIED` (`UNVERIFIED: <why>`):
comments are append-only, so the newest comment opening `VERIFIED` or `UNVERIFIED` decides. After a `VERIFIED`, an
`UNVERIFIED` puts the landing back on the Governor's Verify line and among the landings `mw verify list` and the sweep
treat as not yet verified; a `VERIFIED` written after that clears it again. An `UNVERIFIED` that follows no `VERIFIED`
changes nothing, and it does not undo a `NOT MET`.

`mw verify reject <bead> --txid <txid> --why "<why>"` takes back a proposal that is wrong. It writes one comment on the
bead, `REJECTED PROPOSED from <txid>: <why>`, and nothing `VERIFIED`; `mw verify list` and `mw verify confirm` then no
longer see that proposal, and `mw verify match` and the sleep pass do not propose the same txid for the bead again. A
`PROPOSED` comment for the txid written after the `REJECTED` one stands. It is refused for an unknown bead, a bead
already `VERIFIED`, and a txid with no standing proposal. A picture he sent with no words is proposed only at confidence
0.95 or over (`VerifyWordlessPictureConfidence`), whatever `[verify] confidence` says: the agent's own account of it is
all there is to go on.

### A landing his report shows not met (`mw verify notmet`)

`mw verify notmet <bead> --txid <his report> [--fix <bead>]` writes one comment on a closed landing whose first words are
`NOT MET`: `NOT MET by the Governor's report, txid <txid> (<time>), fix <bead>` (`no fix named` without `--fix`; the time
is the report's, from the inbox, else the moment of writing). It is refused for a bead that is not a closed landing, one
whose newest verdict opens `VERIFIED`, and a `--fix` that is not a bead. The Needs you view reads the newest comment
opening `VERIFIED` or `NOT MET`: a landing whose newest verdict is `NOT MET` makes a verify need that is not ready,
waiting on the factory (the fix's title) while the fix is open, and on the Mayor when no fix is named, the tracker
lacks it or it closed without landing; once the fix is closed as landed the landing makes no need (the fix's own verify
card asks him). A later `VERIFIED` comment wins. The steps are in `features/postern_view.feature`.

### Checking the labels of a HOW TO CHECK IT (`mw lint-checkit`)

A HOW TO CHECK IT step that quotes a label written from a guess cannot be followed. `mw lint-checkit <bead> [--dir <checkout>]`
reads the newest HOW TO CHECK IT of the bead's comments, takes each label it quotes (between double quotes, straight or
curly, or between backticks) and looks for it as a fixed string under the `src/` of the bead's rig on this host, or of
`<dir>` (a Builder passes `--dir .`). It prints `lint-checkit <bead>: N quoted labels, M found in src/`, names the labels
`not found in src/`, and exits non-zero when there are any; a bead with no HOW TO CHECK IT, or none that quotes a label, has
no label to check. A rig with no `src/` is an error.

With or without a HOW TO CHECK IT, it also reads the closing comment's `Found, not fixed:` section, as `mw next` does, and
exits non-zero naming each line that lacks `Origin:` or `Reach:`, with what their seven words mean. A line that says
`By design? yes`, and a section that says nothing, pass. `mw next` refuses no landing for it. The tdd-feature and chore
formulas' closing steps ask the Builder to quote labels from the source and to run it after every closing comment. The
tests are in `application/lintcheckit_test.go`.

### Verifying the internal landings itself (`mw needs sweep`)

The Needs you cleanup of 2026-11-11 checked 872 verify cards by script. `mw needs sweep [--dry-run|--write] [--stale-live]`
is that check as a command, at no cost in tokens. It reads the landings the view makes a verify need of (closed as landed
within 30 days, no comment opening `VERIFIED` or `NOT MET`) and prints one line each: the bead, its class and what it would
write. `--dry-run` (the default) writes nothing. The classes: `internal` (its closing step said `Internal: nothing for the
Governor to look at`), `reverted`, `follow-up-open` (an open bug names it), `his-words` (a message of his is on the bead
after it closed), `no-deploy` (his line, and this host keeps no `built-<rig>.deployed`), `not-deployed`, `fresh` (closed
under `[needs] min_age` ago, default 24h), `his-line`, `stale-live`, `unproven` (its commit is not shown in the rig's main)
and `no-check`. `--write` comments only an `internal` landing whose commit is an ancestor of the rig's main and, where this
host keeps the deployed mark, of the deployed commit: `VERIFIED by the factory's own check, not by his use`, the commit,
where it was seen and the time. A landing whose merge a later commit reverted (`This reverts commit <the merge>`, with no
later merge of its branch; a close reason names the branch's tip, so the merges of the branch are read too) gets no comment
and one line, once, in one mail to the Mayor. One tracker write at a time; a failed one stops the run naming the bead; a
second run writes nothing. Each `--write` run is recorded in `~/.local/state/mw/needs/<run>.json`. `--stale-live`
(PROVISIONAL, off unless given) also writes on a landing of his line closed 14 days or more whose deployed build the
rig's `site_url` page states, ending `His own walk stays open to him.` The steps are in `features/needs_sweep.feature`.

**The nightly timer.** `mw-needs-nightly.timer` runs `mw-needs-nightly.service` at 08:30 UTC every day
(PROVISIONAL, with no catch-up for a missed night): `mw needs sweep --write`, and then
`mw verify match --since 36h`, which runs even when the sweep failed (the unit then fails and the Mayor is
mailed). It runs at `Nice=10`. Enable it on the home only: `sh scripts/install-units.sh mw-needs-nightly`
links the pair, and `systemctl --user enable --now mw-needs-nightly.timer` arms it. To stop it:
`systemctl --user disable --now mw-needs-nightly.timer`. The hour is changed with a drop-in
(`systemctl --user edit mw-needs-nightly.timer`), not by editing the file. The pass writes only what the two
commands write by hand, and `mw status` names, under DAMPERS, `proposals · N waiting over 2 days: <ids> (mw
verify list)` when a `PROPOSED` comment of the match has waited over 2 days with no `VERIFIED` after it.

## Saved prompts

The Mayor keeps prompts on the postern backend, so the Governor can run one by
name from the app. The draft is a file in the vault (`seats/mayor/prompts/`);
`mw prompt` keeps it, reads it back and runs it. Each call is authenticated as
the home's postern key is for `/api/messages`, against `/api/prompts`.

| Command | Does |
| --- | --- |
| `mw prompt save <name> --summary <text> --body-file <path> [--option '<flag>:<type>=<default>']...` | PUTs `{name, summary, signature, body}`, in place of a prompt of that name. The type is `string`, `int` or `bool`; `<flag>:<type>:required` has no default and must be given |
| `mw prompt list` | one line a prompt: name, summary, signature, tab-separated |
| `mw prompt show <name>` | the whole prompt: summary, signature and body |
| `mw prompt run <name> [--<flag> <value>]...` | checks the call against the signature (an unknown flag, a value not of its type or a required option left out is refused, naming the signature), then prints `PROMPT /<name>` and the options as given, the body with each `<flag>` replaced by its value, and `FACTS` |
| `mw prompt run <name> --card --title <title> --item <item>... [--bead-channel <id>]` | sends the answer the Mayor composed from those facts as a live card, as `mw card send` does, with the prompt's name on the card; prints the card's txid, not the facts |
| `mw card send --title <title> --item '<text>\|<links csv>\|<bead>:<state>'... [--bead-channel <id>]` | posts a `card` record sealed to the Governor as a message is, by `postern_channel`, with no summary; prints its txid, then each item numbered |
| `mw card update <txid> [--item '<n>. <text>\|...']... [--link <n> <bead>]... [--tick <n>]...` | posts a `card-update` record naming the card: items added or replaced by number, links added (`--link <n>:<bead>` too), items ticked off |

`FACTS` is read from the tracker and its notes and spends no tokens, one section
each, `none` when empty, a bead always as its id: `WAITING FOR THE GOVERNOR`
(ready beads labelled `hitl`), `LANDED NOT VERIFIED` (each landed story with its
closing comment's `HOW TO CHECK IT`, as the view's verify need has it), `OPEN
CARDS` (the `postern.question.*` notes), `OPEN DEMOS` (open beads labelled
`demo`) and `HANDS STEPS THAT WAIT` (the `hands.<bead>` steps with no run).
See `features/prompt.feature`.

A live card is the answer kept current: each item has its text, the beads it
links to and what it expects of a bead (`open`, `landed`, `verified`, `closed`
or `answered`), and the card subscribes to those beads and the event kinds the
expectations need (`bead_changed`, `card_answered`), so the app ticks an item off
when its event arrives. An item that gives no expectation has one derived from
its ask: `VERIFIED on X` expects X verified, `Looks good on X` X closed, `Approve
X` and `Answer X` X answered, `Release X` X open. X is the first bead id after
the ask that the item links to, else its first link, else the first bead id. A
state outside those five is refused and nothing is sent. The card's plaintext is
`domain.Card`, an update's `domain.CardUpdate`. See `features/card.feature`.

## Making a fresh vault

```sh
mw init --vault <dir> --prefix <prefix> [--host <name>] [--rig <name>=<dir>]...
```

`mw init` is the one command that runs before there is a vault or a config file,
so it reads neither. It lays the template built into the `mw` binary (an installed
`mw` needs no checkout beside it) into `<dir>`, makes `<dir>` a git repository with
one first commit that carries no attribution, and makes a beads database there whose
story ids begin with `<prefix>`: the one place mw runs `bd init`. It refuses, and
writes nothing, if `<dir>` exists and has anything in it, and a prefix beads would
not take is refused the same way. The commit is made by whoever git knows; on a
machine where git knows nobody it is made as `mw@<host>`.

It then writes `~/.config/mw/config.toml`, with the vault, `--host` (default: the
machine's hostname; the name a story's Path uses, `vps` or `laptop`, is what you want
here), `cap = 1` and a `[rigs]` table of the `--rig` flags, only if that file does not
exist. A file that is there is never read, merged or changed: `mw init` prints the
lines it would have written instead. It ends by printing what is owed next: a private
remote for the vault and `git push`, then `scripts/install-units.sh`. See
`features/init.feature`.

## Joining an existing vault

```sh
mw init --join <git-url> --vault <dir> [--host <name>] [--rig <name>=<dir>]...
```

`mw init --join` brings a second host onto a vault that already exists, instead of
making one: it clones `<git-url>` into `<dir>` (the same rule as a fresh vault's —
`<dir>` must not exist or must be empty), and picks up the vault's beads database
with `bd bootstrap` rather than making one — never `bd init`, never `bd migrate`,
never a forced push. Running it never makes this host the vault's designated
migrator; that stays whichever host it already was. `--join` and `--prefix` are
refused together, since a joined vault already has its own database. If `bd
bootstrap` leaves `.beads/config.yaml` modified only by its dropped trailing
newline (bd 1.3.0), that is restored so the first sync is not blocked by it;
anything else it changes is left alone and reported the way any uncommitted
change is.

It then writes `~/.config/mw/config.toml` under the same never-overwrite rule `mw
init` writes it under, and ends with one `mw sync`, printed or its failure.
Moving a seat's home to a new host with this command needs more besides — see
*Moving a host*, above. See `features/init.feature`.

## A member's own factory

```sh
mw member init --name luke --vault ~/luke-vault --dolt-port 3308 \
    --holder "Jonathan (the Governor)" --backend http://10.88.0.2:8788
```

Run as another Linux user on this machine, it makes that user's own factory: their
`~/.config/mw/config.toml` and `beads.env`, a Dolt user unit on the port chosen, a vault laid
from the starter kit with its beads database made on that server, and a `## Family` section
in the Mayor's charter that names the licence holder, whose approval every epic needs. It
never overwrites; `mw member remove` stops and disables the unit and deletes nothing. The
steps it cannot do (the user, linger, the Claude login, the vault's remote) are in
[docs/family.md](docs/family.md). See `features/member.feature`.

## Running a host on a timer

A host that only works stories needs no session of its own to keep it going: a
`systemd --user` timer runs `mw dispatch` (every five minutes on a host with no event
follower; on the home, where the follower runs the unit the moment a bead is opened or
lands, the timer is an hourly heartbeat, see "mw events: follow, emit, tail, wait"), and each run
starts, spends and ends with that one command. No daemon, and no tokens spent
between ticks. The units are in `contrib/systemd/`: `mw-dispatch.service` (a
oneshot that runs `mw dispatch` as you) and `mw-dispatch.timer` (hourly, on the
clock; a drop-in with `OnCalendar=*:0/5` restores five minutes).

**Install**, once per host. Write `~/.config/mw/dispatch.env` (the one line
below), then:

```sh
sh scripts/install-units.sh --enable mw-dispatch
```

`scripts/install-units.sh` *links* the pair into `~/.config/systemd/user` (so a
landing that changes a unit needs only `systemctl --user daemon-reload`), reloads
systemd, and enables the timer only with `--enable`. It takes any of the five
timer pairs in `contrib/systemd/` by name, and with none named lists them and
which are installed and active, changing nothing; `--dry-run` says what it would
do. It prints the `loginctl enable-linger` line as a hand step and never runs it.

Every service in `contrib/systemd/` (and the two under `contrib/systemd/system/`)
names `OnFailure=mw-unit-failed@%n.service`. When a unit ends in failure (a
non-zero exit, a kill, a timeout) systemd starts that template. The --user
template runs `mw doctor unit-failed <unit>`: a unit a timer runs often fails
once and is clean on its next run, so its first failure is only recorded (in the
doctor's state directory, `unit-failed/<unit>`, with the last 20 lines of its
journal); a second with no clean run between them sends the Mayor one mail from
the seat `doctor@<host>` naming the unit and the host, with the count and the
command that prints its journal (not the journal), and a clean run between them starts the count again. A unit no timer runs
is mailed at its first failure, as the system template's units all are.
`features/unit_failed.feature` holds it. `install-units.sh` links the template
along with whatever unit it is asked for. To try it:
`systemctl --user start mw-unit-failed@mw-report.service.service`, then
`MW_SEAT=mayor mw mail inbox`. `scripts/check-timer-units.sh` fails a unit that
lacks the line, and a template that has one (a failed mail must not start another).

A user unit gets a bare `PATH`, and the rig names no host's directories. The
host owns `~/.config/mw/dispatch.env`, one line saying where `mw`, `bd`, `git`,
`tmux`, `claude` and `go` are (`go` because a Builder runs the rig's tests):

```
PATH=/home/you/.local/bin:/home/you/go/bin:/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin
```

The file is optional in the unit, so a missing one is not an error, but then
`mw` is not found. `mw dispatch` reads the rest — vault, host, cap, rigs — from
`~/.config/mw/config.toml`, as it does by hand.

**Stop it at once**: `systemctl --user disable --now mw-dispatch.timer`. That is
the damper. It stops any further run and leaves the sessions already started
alone, since they are tmux sessions and not the unit's to kill; end those with
`tmux kill-session` if that is what you want. `systemctl --user list-timers`
says whether it is armed.

**Its output** goes to the journal: `journalctl --user -u mw-dispatch`, with
`-f` to follow. Each run is the report `mw dispatch` prints. `systemctl --user
status mw-dispatch` shows the last run and how it ended.

**Exit 5 is not a failure.** `mw dispatch` syncs first (see above), and a vault
holding uncommitted work stops the sync's vault half; `mw dispatch` then stops
too, before it claims anything, and leaves with 5 (`mw sync` alone does the same
after syncing beads). The unit lists 5 in `SuccessExitStatus`, so that wait does not
show as a failed unit; the journal has the one line naming the files, and
nothing is dispatched until someone commits them. Any other non-zero status
still fails the unit and shows in `systemctl --user status`: 1 is a plain
failure, and 2 and 4 are beads' merge conflict and stuck working set, which
wait for a person.

**Exit 7 is not a failure either.** A host that has just woken from standby can
have no name resolution for a minute or two (`Could not resolve hostname
github.com`). `mw dispatch`'s sync fails on that, and only on that, and waits and
tries it again: `dispatch_sync_tries` times in all (3), `dispatch_sync_wait` apart
(`"15s"`; `MW_DISPATCH_SYNC_TRIES` and `MW_DISPATCH_SYNC_WAIT` answer ahead of the
file). A sync that gets through on a later try dispatches as usual and says `retried
the sync 2 times`. One that never does claims nothing, prints one line, `local
network fault: <what git said>; nothing dispatched`, and leaves with 7, which the
unit lists in `SuccessExitStatus=5 7`, so a sleeping network does not show as a
failed unit and the next tick simply tries again. The tries and the waits together
may not run past 90 seconds (`mw dispatch` refuses a config that would), because
the unit is stopped at 45 minutes. Every other sync failure is not retried and
fails as before, and `mw sync` by hand never waits. A sync that cannot reach the
remote at all (`Failed to connect to github.com port 443`, a timeout, a TLS
handshake, an HTTP 5xx) is one tick's blip and leaves with 0: the tick claims
nothing and logs `skipped: <remote> unreachable: <reason>`; `mw status` shows the
run under the dispatch as `remote unreachable N in a row`, not as failed. The
third such tick in a row fails the unit once, naming the remote and the first
one's time, so an outage still mails the Mayor; a tick that gets through resets
the count (mw-gq6.648). A name that cannot be resolved for long (the exit 7 above)
is counted the same way: the third such tick in a row leaves with 1 instead, once,
naming the fault and the first one's time, and the ticks after it leave with 7
again until a good one resets the count (mw-gq6.650). A tick whose own mw could not
be brought level (the fetch, the fast-forward or the build of the factory rig fails) goes
on and leaves with 0, its line of the log ending `| self-update failed at <step>: <why>`;
the third such tick in a row fails the unit once, naming the step, its error and the
first one's time, and a good self-update resets the count (mw-gq6.654). That tick also mails
the Mayor itself, once (`Blocked: mw could not be brought level on <host>`), because the next
tick leaves with 0 and `mw-unit-failed@` mails only a second failure with no clean run
between; and `mw status` shows `self-update failed <n> in a row since <time>:` under the
dispatch count, on this host and, after a sync, under OTHER HOSTS (mw-gq6.1067). The fetch of a rig's origin
before each session starts waits the same way (and says `retried the rig fetch 2
times`); one that never gets through gives the story's claim back, prints the same
`local network fault` line and leaves with 7. After changing the unit file,
copy it again and `systemctl --user daemon-reload`.

**A second tick while a dispatch is still running does no harm.** A oneshot unit
is never started while it is already running, so ticks do not overlap; the tick
is dropped. The real damper on spending is not the timer but mw's cap: however
often `mw dispatch` runs, it never has more sessions in flight than `cap`
allows. The unit stops a run that takes longer than 45 minutes
(`TimeoutStartSec`), because a oneshot otherwise waits for ever on a hung `git`
or `bd`. Not two: on the Boost every `bd` call crosses the tunnel, so a
tick that launches a story can run past two minutes, and on the home the tick
may deploy a rig under a 20-minute `[after_landing_limit]`.

`Persistent=false`: a host that was asleep or off does not catch up on the ticks
it missed, and is not woken for them. The next tick on the clock is the next
run.

Two more lines in the service are there for a reason. `KillMode=process`:
Builder sessions run in a tmux server that `mw dispatch` starts inside the
unit's control group, and systemd's default would kill the group, sessions
included, the moment `mw dispatch` exits. And `ExecStart=/usr/bin/env mw
dispatch` rather than `mw dispatch`: `env` looks `mw` up on the `PATH` from
`dispatch.env`, which systemd's own lookup would not use.

**Lingering.** A user manager normally runs only while you are logged in, so a
timer needs `loginctl enable-linger <you>` to fire on a host nobody is logged
into. That command needs root (`sudo`), and this rig never runs it for you. Check
first: `loginctl show-user $USER -p Linger` says `Linger=yes` or `Linger=no`. On
the Laptop, under WSL2, systemd was running and the answer was `Linger=yes`
already, so no `sudo` was needed there. Whether a WSL distribution keeps its
user manager up while no terminal is open was not tested: the timer fires only
while WSL itself is running. `scripts/check-timer-units.sh` (in `make lint`)
verifies the two unit files with `systemd-analyze` and starts nothing; it fails
only on what `systemd-analyze` says about the rig's own unit files, and prints
what it says about the host's own user units as ignored.

## WSL host upkeep

A host that runs under WSL (the Laptop and the desktop) needs two things a plain
Linux host does not, both because its disk is an `ext4.vhdx` file on a Windows
drive that only ever grows.

**Trim setup, once per host.** systemd skips `fstrim.timer` and
`fstrim.service` on WSL (both carry `ConditionVirtualization=!container`, and
`systemd-detect-virt` says `wsl`), so the weekly trim never runs (the timer's drop-in also
makes it daily: the desktop's churn, about 60 GB a day, outran a weekly one, mw-gq6.1614), the blocks of
every deleted file stay in the vhdx, and the Windows drive fills: the desktop's
`D:` held a 305 GB vhdx around 131 GB of files (mw-6ww.156, 2026-11-06). `mw host
trim-setup` prints the one Windows PowerShell line that fixes it:

```
wsl -d Ubuntu-24.04 -u root -- sh -c '<writes /etc/systemd/system/fstrim.timer.d/wsl.conf and fstrim.service.d/wsl.conf, each "[Unit]" then an empty "ConditionVirtualization=" (the timer's also "[Timer]" with an empty "OnCalendar=" and then "OnCalendar=daily"), then systemctl daemon-reload, systemctl restart fstrim.timer and systemctl start fstrim.service>'
```

Paste the printed line, not this one. It needs root, which a Builder does not have,
so it is the Governor's hands. `mw host trim-setup --bead <bead>` also asks this
host and each host of `[hands_hosts]` (over its ssh line; `--host <name>` limits
it) whether it is WSL and has both drop-ins, the timer's holding `OnCalendar=daily`
(a host with the old drop-in, `ConditionVirtualization=` only, is not done: its timer
stays weekly), and files one `mw hands add` step as
root (`wsl-fstrim-<host>`, with its way back) on the bead for each that lacks
them or has the old one; a host it cannot ask is said and skipped. The `wsl-trim` check of `mw
doctor` is faulty on a WSL host whose `fstrim.timer` never ran, last ran over
8 days ago, or is not daily (systemd's `TimersCalendar` holds no `OnCalendar=daily`), and names this command and the root line. `mw host trim-setup --check` prints no line and
files nothing: it lists `pending trim step: <host>` for every WSL host (this one and
each of `[hands_hosts]`) that lacks the drop-ins and exits non-zero while any is
listed, so a host that never got its step is found by running it (the desktop's
`D:` filled to 0.01 GB free and WSL would not start, E_FAIL, 2026-11-15, mw-gq6.1366).

**The Windows drive's free space (mw-gq6.1366).** Nothing inside WSL can read the
Windows drive that holds the vhdx, so every tick of the `wsl-flag-watch.ps1` task
also writes one line, `<drive> <free bytes> <unix seconds>`, to
`~/.local/state/mw/windows-drive-free` inside WSL. The `wsl-drive-free` check of
`mw doctor` reads it: faulty under 5 GB free (a note to the Mayor, at most every 6
hours), and faulty, not cannot-tell, when there is no report or it is over a day old
(mw-gq6.1429: the task is not installed or has stopped; naming `mw host wsl-flag
--install-line`, which installs the task again with the new script), inert off WSL.
An old report beside a `windows-state` whose last reading had under 1 GB of Windows
memory free says that figure and Windows' memory first, not that the task has stopped
(mw-gq6.2307). The same is said, before the install line, by dispatch's reason for a WSL
host that cannot see its drive, by `windows-state`'s note to the Mayor for an old file,
and by `mw host fit`, whose cure for that old `windows-state` is Windows' memory and not
the paste (mw-gq6.2349).
A task installed before this change writes no report until its line is run again. A WSL host that does see its drive (the Laptop's `/mnt/c`) needs no task: set `[doctor] windows_drive_mount = "/mnt/c"` (and `windows_drive_name`, default the mount's last name upper-cased, `C:`) in `~/.config/mw/config.toml` and the doctor and dispatch's reading write that report themselves from statfs of the mount before reading it (mw-gq6.1490); with the key unset or the mount absent (the desktop) the task's report is read as before. Test: `go test ./infrastructure/doctor -run WSLDriveFree`.

**A WSL wall clock that steps back (mw-6ww.185.12).** The desktop's WSL2 wall clock
stepped back about 1.3 s roughly twice a minute, which flaked tests that order by time
(mw-5r3p30.280, mw-xhtcup.20). `mw doctor clock-steps` reads the wall clock against the
monotonic clock every 100 ms for 90 s and is faulty when the wall clock went back by
over 100 ms, saying how many steps and the largest; a forward jump is no fault. It
samples at most once an hour (a run inside the hour says again what the last found),
runs only on a WSL host, and the faulty verdict is the home's DAMPERS line
`doctor: <host>: clock-steps faulty: ...`, with the likely cause (Hyper-V's implicit time sync
and the distro's own NTP client both setting the clock) and the setting that ends it.
It changes nothing on the host. Test: `go test ./infrastructure/doctor -run ClockSteps`.

**A suite on such a host (mw-gq6.2296).** `mw suite` watches the same clock while its
command lines run. Over 20 steps back in an hour of them, a file that failed in the whole
run and passed alone is set aside: kept in the result, not filed or commented on, and the
night is not a pass (`mw status` SUITE says how many, and whose clock). A file that failed
alone too is filed as ever. The home's nightly suite is also not started on a host whose
last doctor run named `clock-steps` or `windows-state` faulty while another can take it.
The nightly timing run watches the clock and passes over such a host in the same way
(mw-gq6.2306); it runs no file alone, so a red run on a clock stepping over that line is
skipped whole and nothing of it is filed (`docs/timing-tests.md`).
Test: `go test ./application -run 'ClockKeepsStepping|HostWhoseClock|TheDoctorNames'`.

**Restart or compact WSL with no visit to the desk (mw-gq6.1039).** WSL on the
desktop is sealed from Windows, so nothing inside it can start a Windows program;
a Windows scheduled task (`contrib/windows/wsl-flag-watch.ps1`, run as the Windows
user that owns the distro) reads the flag file `~/.local/state/mw/wsl-flag` inside
WSL every 2 minutes and does one of a fixed set of things: `restart` is `wsl
--shutdown` then a start of the distro by the task itself; `compact` is `fstrim -av`, a
shutdown, a diskpart compact of the vhdx and the same start. WSL can ask, never
command: any other content is ignored and logged. `mw host wsl-flag
restart|compact [--host <host>] [--limit <duration>]` writes the flag on the host
and waits for `wsl-flag.result` beside it (the task writes it after WSL is back),
printing it; the wait is asked again while the host is down, and a result that
says `failed` or `ignored` fails the command. `mw host wsl-flag --install-line`
prints the one admin-PowerShell line, fenced, that installs the task and the line
that takes it away. The install line is under 2000 bytes, short enough to send to
a phone: it downloads `wsl-flag-watch.ps1` from the public repo pinned at the
commit the binary was built from, installs it only if its SHA-256 is that of the
script the binary carries, then registers the task. No form carries the script in
the line (it would have to be base64, which an antivirus took for a threat,
mw-gq6.1431); a binary built with no commit refuses and says to rebuild from the
checkout. Test: `go test ./cmd/mw -run
WSLFlag`.

**The task keeps WSL up by itself (mw-6ww.185.3).** The one task runs at startup and
every 2 minutes with nobody signed in (logon type S4U, no password stored), so a
Windows restart for an update no longer leaves WSL down until someone signs in. It
replaces the `millwright-wsl-keeper` and `millwright-wsl-watchdog` tasks and the
`Start WSL (millwright)` logon task: restart and compact no longer need it. Each
tick, before it looks at the flag, it does at most one act: a distro that
`wsl.exe -l --running` does not list is started (`not running: started`); one that
fails, or does not answer `wsl.exe -d <distro> --exec true` in 40 seconds, on two
ticks in a row is shut down and started again (`hung: restarted`). Starting is a
`wsl.exe -d <distro> --exec sleep infinity` process the task leaves running to hold
the distro up. Everything of WSL's it reads or writes goes through `wsl.exe`, not
`\\wsl.localhost`. Every act is one line, `<UTC time> <what>: <outcome>`, in
`windows-acts` beside the flag (it waits in a file beside the task's log until WSL
answers), and `mw doctor windows-state` names the newest act of the last 24 hours in
its ok line. The install line, after the task's first good tick (the task writes
`last-good-tick`), removes the keeper and watchdog tasks if they are there; the way
back removes only the task and its script. The fourth flag word is `down`:
`mw host wsl-flag down --for D [--host H] [--dry-run]` (D from 5 minutes to 24
hours in whole seconds, any other length refused before the flag is written and
ignored by the task) has the task shut WSL down, start nothing until D has passed
(`down until T` in its log), start WSL again and write the act `down: started
again`; it writes the flag and returns, WSL being down. The script's `-DryRun
-Assume running|stopped|hung|down [-Ticks N] [-DownFor S]` runs ticks against a
stand-in for `wsl.exe` and prints what each would do. A start after a Windows
restart with nobody signed in is proven only at the desk. Tests: `go test ./cmd/mw
-run WSLFlag`, `go test ./infrastructure/doctor -run WindowsState`.

**The Windows side reports itself (mw-6ww.185.2).** When the desktop's WSL is down
nothing can see Windows, so the same task writes three files into
`~/.local/state/mw/` and a third fixed flag word asks for the long one.
`windows-drive-free` (every tick) is one line, the vhdx's drive and its free
bytes. `windows-state` (every tick, written whole) is one `key value` line each of:
the time (UTC); the installed script's SHA-256; the boot time; whether a restart is
pending, and since when; the vhdx's drive (letter, size, free); C:'s free space; the
vhdx file's size; physical memory, total and free; the AC standby timeout in
seconds; the WSL version; every scheduled task whose name holds `millwright` (state,
last result, logon type); each physical disk's media type and health; and
`.wslconfig`'s memory, processors and swap. `windows-inventory.txt` is written only
when the flag holds `inventory`: the state lines, the sleeps, wakes, shutdowns and
unexpected shutdowns of the last 7 days from the System log in UTC, each physical
disk's media type and health, and the last 40 lines of the task's own log. `mw host
wsl-flag inventory [--host <host>]` writes the flag, waits for that file (10
minutes by default) and prints it; it changes nothing on Windows, and any other
flag content is still ignored and logged. The script's `-StateDryRun` prints the
state lines and writes nothing. `mw doctor windows-state` on a WSL host is faulty,
naming each fault, when the state file is absent or over 10 minutes old, the AC
standby timeout is not 0, a `millwright` task is disabled or its last result is a
failure, a disk's health is not Healthy, or the installed script is not the one
this mw carries (paste `mw host wsl-flag --install-line` again); a restart pending
for over 3 days is said in its ok line; off WSL it is ok, `not WSL`. A task
installed before this change writes no state until its line is run again. Tests:
`go test ./cmd/mw -run WSLFlag`, `go test ./infrastructure/doctor -run
WindowsState`.

**Shrink the Linux disk to fit its drive, once (mw-6ww.185.5).** Linux on the desktop saw a
1,007 GB disk held in a file on a 286 GB drive, so nothing inside WSL ever felt the drive
fill, and the file only grows: trims, compacts and floors are all guards around a disk that
is too big for its drive. The fourth fixed flag word, `shrink`, makes the disk smaller than
the drive, once, so the vhdx can never outgrow it and a full disk is an ordinary Linux
`no space left` that mw's floors see and a sweep cures. The order is **sweep, drain,
shrink**: sweep the host so the root's used bytes are under 70% of the new size, drain it
(`mw config set cap 0`), then `mw host wsl-flag shrink [--host <host>] [--limit 3h]` writes
the flag, waits and prints the result, as `restart` and `compact` do; it refuses while the
host's cap in force (a `[[dispatch.windows]]` window's included, read by `mw config get cap --in-force`) is not 0 (`drain it first: mw config set cap 0`) unless `--running` is given. The
size is never chosen from inside WSL: it comes from the line the Governor reads,
`mw host wsl-flag --install-line --shrink-gb 220` (220 GB on the desktop's 286 GB drive,
provisional), and the task keeps it in `shrink-gb` beside its log in
`%ProgramData%\millwright`; a task installed with no size answers a shrink flag `failed: no
size was installed` and changes nothing. The task refuses, leaving WSL as it is, unless WSL
is 2.5 or later (`wsl --manage --resize` needs it), N GB is under 80% of the drive's size and
the Linux root's used bytes are under 70% of N GB; then it runs `wsl --shutdown`, `wsl
--manage <distro> --resize <N>GB` and starts WSL, and the result line holds the tool's last
lines and `df`'s size of `/` before and after. A failure starts WSL again and says `failed:
...`. **The way back** is the same command with a larger size: install the line again with a
larger `--shrink-gb` and `mw host wsl-flag shrink` again. The script's `-DryRun -FlagWord
shrink -ShrinkGB N [-WslVersion V] [-DriveSizeGB G] [-RootSizeGB R] [-RootUsedGB U]
[-ResizeFails]` prints each refusal and the order of the good case against stand-ins.
`mw doctor wsl-disk-fits` on a WSL host that is not the home is faulty when the root
filesystem's size is larger than its Windows drive's size (the `vhdx_drive` line of
`windows-state`) less 20 GB, saying both numbers and naming `mw host wsl-flag shrink`;
cannot-tell with no `windows-state`; ok on a host that is not WSL. On the home it is never
faulty (its disk is not shrunk without the Governor's word): its ok line says the two numbers
and `watched by wsl-drive-free`. Tests: `go test ./cmd/mw -run WSLFlag`, `go test
./infrastructure/doctor -run WSLDiskFits`.

**Compact, monthly.** Trimming only marks the freed blocks; the vhdx file shrinks
when Windows compacts it. About monthly, and whenever the drive runs low, in an
admin Windows PowerShell with nothing running in WSL (it stops WSL; the last
command brings it back):

```
wsl -d Ubuntu-24.04 -u root -- fstrim -av; wsl --shutdown; "select vdisk file=D:\wsl\Ubuntu-24.04\ext4.vhdx`nattach vdisk readonly`ncompact vdisk`ndetach vdisk" | Out-File -Encoding ascii "$env:TEMP\compact.txt"; diskpart /s "$env:TEMP\compact.txt"; [math]::Round((Get-PSDrive D).Free/1GB, 1); Start-Process wsl -ArgumentList '-d','Ubuntu-24.04','--','sleep','infinity' -WindowStyle Hidden
```

The vhdx path is the desktop's; use the path of the host's own (`hosts/<host>.md`
in the vault names it). The first run after a long time without a trim frees
the most (841 GiB trimmed and `D:` from 0.5 GB to 107.5 GB free on 2026-11-06).
The compact takes 10 to 30 minutes; do not close the window while it runs.

## The seat's tmux server on the VPS

A host whose seats run as root (the VPS) needs its tmux server itself kept up
by something that does not die with a user manager: `contrib/systemd/system/`
holds `mw-seat-tmux.service`, a *system* unit (no `--user`, no login needed)
that makes sure a tmux server with a session named `0` — the default socket
`infrastructure/tmux/tmux.go` talks to — exists, and does nothing when one
already does. It never kills the server it starts or found: `KillMode=process`
and `ExecStop=/bin/true` mean stopping or restarting the unit leaves every
session inside alone, and `OOMScoreAdjust=-900` makes the kernel spare it
before almost anything else on the box.

If the server dies anyway — every pane exiting, `tmux kill-server`, anything
— `Restart=always` and `RestartSec=2` bring the unit's `ExecStart` back
within a couple of seconds, which starts an empty server the next thing that
needs the seat's session (the doctor's cure, a login) finds waiting instead
of a login scope outside the unit. `StartLimitIntervalSec=0` means a server
that keeps dying never exhausts systemd's default restart budget and leaves
the unit `failed`: it always tries again. This is why there is no
`RemainAfterExit=yes` here: that directive keeps a unit reporting `active`
once its tracked process is gone instead of restarting it, which is exactly
how the tmux server going missing once went unnoticed until the next login.
`scripts/check-seat-tmux-respawn.sh` proves the restart live, on a throwaway
`--user` unit and tmux socket so the real session `0` is never touched. Its
units run `tmux` by absolute path with `-L` their own socket, and carry
`RuntimeMaxSec` with a start limit (a bare `RuntimeMaxSec` only restarts a
`Restart=always` unit), so a run killed with SIGKILL leaves nothing that can
outlive it or reach the default socket; the next run's start sweeps what is
stale, and `scripts/check-seat-tmux-leak.sh` proves all three.

The unit is `Type=simple`, not `forking`: `ExecStart` runs `has-session ||
new-session`, then settles into a loop that polls `has-session` and sleeps
for as long as session `0` stays up, so that loop's own process is what
`Type=simple` tracks as the unit's main process — whether this unit started
the session or only found one already there. `Type=forking` used to sit here
instead, expecting `ExecStart` to fork a server and exit; that held only in
the branch where no session existed yet. When one was already up (a login,
or an earlier run of this unit), `has-session` succeeded and the whole
command returned immediately with nothing forked into the unit's cgroup, so
systemd saw its tracked process gone a moment after starting it and, with
`Restart=always`/`RestartSec=2`, restarted the unit every 2 seconds forever
— the found session untouched throughout, but the unit never settling. The
watch loop is what closes that: `scripts/check-seat-tmux-respawn.sh` proves,
on a throwaway unit and socket with a session started before the unit ever
runs, that it now reaches `active`/`running` with zero restarts and leaves
that session exactly as it found it.

Why a system unit and not `systemctl --user`: on the VPS the tmux server used
to live under root's `--user` manager (`user-0.slice`). When the OOM killer
took the manager, systemd killed everything under it, the Mayor's session
included — and with nobody logging in to restart the manager, nothing would
have brought it back. A system unit answers to no user manager.

The same reasoning gives `mw-doctor` a system copy: `contrib/systemd/system/mw-doctor.service`
and `.timer`, the same pair as the `--user` one above (same cadence, same
cures) but run as root (`User=root`) and started at boot, not at login.
Install both with `sh scripts/install-units.sh --system --enable`, run as
root: it links every file under `contrib/systemd/system/` into
`/etc/systemd/system`, `systemctl daemon-reload`s once, and with `--enable`
arms `mw-seat-tmux.service` and `mw-doctor.timer`. Without root it refuses in
one line and changes nothing; it never touches the `--user` directory, and
`--dry-run` says what it would do.

A system unit gets a bare `PATH` too: `contrib/seat.env.example` is a template
for `/root/.config/mw/seat.env`'s one `PATH=` line (where `tmux`, and anything
the seat's own commands need, live), read by `mw-seat-tmux.service` via
`EnvironmentFile=-%h/.config/mw/seat.env` (`%h` is `/root` for the system
manager). A server a login already started is left exactly as it is: the unit
never restarts or replaces one that is already up, so it is not this unit's
server — not OOM-spared by it — until that server dies and the unit starts the
next one. Check a server's actual score with
`cat /proc/<its pid>/oom_score_adj`. The way back: `systemctl disable --now
mw-seat-tmux.service mw-doctor.timer`, then remove the symlinks the install
printed. `scripts/check-timer-units.sh` verifies the three system unit files
with `systemd-analyze` (no `--user`) the same way, and proves
`mw-seat-tmux.service`'s `ExecStart` against a stand-in `tmux`: a no-op that
settles into watching `has-session` when session `0` is already up,
`tmux new-session -d -s 0` followed by the same watch when it is not.

## Mail

```sh
MW_SEAT=builder@laptop bin/mw mail send mayor -s "Ready for review" -m "The branch is up."
MW_SEAT=mayor bin/mw mail inbox
MW_SEAT=mayor bin/mw mail read mw-gq6.70
MW_SEAT=mayor bin/mw mail reply mw-gq6.70 -m "Merged, thank you."
bin/mw mail inbox --as governor
```

Mail is beads: a message is a bead of type `mail` (not beads' own `message`
type, which is ephemeral and never syncs), assigned to its recipient, its
subject the title, its body the description, `from` and `to` in its metadata.
It travels between hosts as the rest of the vault does, on `mw sync`: mail sent
in one clone is in the recipient's inbox in the other once both have synced.
This is the shape the stand-in `bin/mw-mail` in the vault writes, so mail
already sent stays readable. The vault must declare the type (`bd config set
types.custom mail`).

Mail is never a story. Every message is assigned to its recipient, carries no
Path, and is not a child of any epic, so none of the queries that offer stories
to a host (`mw dispatch`, `mw next`, `mw status`) returns one;
`features/mail.feature` runs those queries against a real database holding
mail, to keep it so.

- **`MW_SEAT`** says who a session is, as `seat` or `seat@host` (a session
  started by `mw dispatch` carries it). `send` and `reply` are signed by it. With
  it unset they refuse, naming it, and write nothing: mail is never sent as the
  Mayor or as anyone else by default. `inbox` and `read` take their mailbox from
  it too, or from `--as <seat>`, which stands in for it.
- **`send <to> -s <subject> [-m <body>]`** files a message to a seat (`mayor`,
  `builder`, `governor`, or any seat) and prints its id and who it went to. A
  message with no body says so.
- **`inbox`** lists the unread mail of `$MW_SEAT`, or of the seat `--as` names,
  oldest first: id, who it is from, when it was sent, its subject.
- **`read <id>`** prints a message's from, to, date, subject and body and closes
  it, which takes it out of the inbox. Reading it again prints it again. It
  refuses a bead that is not mail.
- **`reply <id> [-m <body>]`** sends to whoever sent message `<id>`, with the
  subject `Re: <subject>`, linked to the original by a `related` dependency (the
  kind `bin/mw-mail` used) and leaving the original as unread as it was. An id
  that is not mail is a plain error, naming it, and nothing is written.

`bd mail ...` is bd's own command for this and does nothing until it is told
where mail is kept. Point it at `mw mail`, and `bd mail inbox`, `bd mail send`,
`bd mail read` and `bd mail reply` keep working, now as `mw mail`:

```sh
bd config set mail.delegate "mw mail"
```

That is a setting of each host's own beads database, and a hand step: no Builder
changes it. `mw` has to be on the `PATH` of whoever runs `bd mail` (the binary
`make build` leaves is `bin/mw`; link or copy it somewhere on the `PATH`). The
setting can also come from `$BEADS_MAIL_DELEGATE`, which bd checks first. Until
it is changed, the delegate is the stand-in script, which writes the same beads.
See `features/mail.feature`.

`mw next` is a sender too: when it closes a story out it mails `mayor`, from
`mw@<host>`, one message titled `Landed: <story title>`, `Refused: <story title>`
(the checks turned the branch away) or `Blocked: <story title>` (anything else
stopped it). The body is the report `mw next` prints, and for a story that landed
nothing the whole reason too. A mail that cannot be sent is said on stderr and
changes nothing about the landing; a run that finds nothing to close sends none.
See `features/next.feature`.

## Telling the Mayor's window when mail arrives

A Mayor's own mail watcher dies with its session, so a report from the other
host can sit unread — and when nothing arrives at all, nothing wakes the
Mayor, which at night is when it matters most. `contrib/mail-notify` is a small
script that a second `systemd --user` timer runs every minute
(`mw-mail-notify.timer`, running `mw-mail-notify.service`, both in
`contrib/systemd/`). It reads no mail and starts nothing: at most it types two
fixed-shape lines into the live Mayor's tmux window, and Enter after each.
Each tick it skips everything (bar a stale view, below) if the 1-minute load is above `MW_MAIL_LOAD_LIMIT` (the core count); runs `mw sync`
at `nice 19` and idle I/O priority if the last was `MW_MAIL_SYNC_EVERY` seconds
ago or more (300, five minutes; 60 on the desktop, where a sync is a few local
writes);
lists `bd mail inbox` and compares its ids with the ones it has announced; and
runs `mw nudge` (below), reusing the same synced beads. For new mail, it types
`New mail for mayor: <n> message(s): <ids>. Run bd mail inbox.`, naming the ids
it counts (the first ten, then `and <m> more`; mw-gq6.678): every one is in
that same listing, which is the unread mail (the open mail of the mailbox,
the set `mw mail inbox` lists, and a mail leaves it once it is read or
replied to), so the count can be checked against it by id. `bd mail inbox`
is itself the unread listing: its delegate takes `--unread` for a mailbox
name and lists nothing, where `mw mail inbox [--unread]` accepts the flag;
for whatever `mw
nudge` still has to say once its own per-condition hourly damper is applied,
`Quiet alarm for mayor: <clause>[; <clause> ...]. Run mw status.` — either or
both, only when the pane is not working (no `esc to interrupt`) and its input
line is empty. Otherwise it does nothing and tries again next tick, and it
records the ids as announced, and each clause's condition as fired, only after
each is typed. It never clears an input line, and a second tick while one runs
does nothing (`flock`).

**A draft on the prompt line blocks the typed lines** (mw-gq6.131): the
notifier never types over an unsent line, so while one sits in the Mayor's
prompt, nothing it would type is ever announced. The route that does not care
what is on the prompt is a wait the Mayor's own harness runs: `mw events wait`
(above) now, and `contrib/mail-wait` before it, retired and running it. What
follows is how `contrib/mail-wait` worked, for a host that still has the old
script: a zero-token script the Mayor arms at boot, in the background, and arms again
each time it ends (on new mail, or after `MW_MAIL_WAIT_LIMIT`, 3000 seconds):
every `MW_MAIL_WAIT_EVERY` seconds (30) it lists `bd mail inbox` and, on a host
with a postern key file, reads `mw postern inbox --unread-count`, and ends as
soon as an id the notifier has not announced turns up or the count rises above
the one last noted. Its output — the inbox, or the postern line — is what wakes
the Mayor, so mail reaches it within about a minute whatever the prompt holds,
and nothing is typed into the window. It records the ids as announced and the
count as noted when it ends, so the notifier never repeats them. It runs `mw
sync` only on a host whose beads are a copy of its own (`beads_sync` remote), no
oftener than `MW_MAIL_SYNC_EVERY` and under the notifier's lock, sharing its
`last-sync`; on a host whose `bd` is the Dolt server or reaches it (`backup` or
`shared`, the desktop) mail arrives with no sync and it runs none. While armed
it stamps `wait-armed` in the notifier's state directory each poll; the
notifier reads a stamp under `MW_MAIL_WAIT_STALE` seconds old (180) as "a wait
is armed" and types neither the mail nor the postern line, leaving them still
new for the wait. With no wait armed (none started, or the stamp gone stale)
the notifier types as before, as the fallback. It still types the quiet alarm
either way, and it still does the sync, the view and the snapshot. **Arm it**:
`ln -s ~/millwright/contrib/mail-wait ~/.local/bin/mw-mail-wait` once per host,
then run `mw-mail-wait` in the background from the Mayor's session and re-arm it
whenever it ends (`seats/mayor/procedures.md`, Boot step 7). A second one, with
one armed, says so and ends.

`mw nudge` is the zero-token, read-only use case behind the second line: it
reads this host's claimed stories for one running longer than
`nudge_after_minutes` (default 60) with nothing landed, refused or blocked
mailed to the Mayor about it since it was claimed (or last sent back by `mw next`) and
nothing written to its session's transcript for 15 minutes (the clause then says
how long: `transcript quiet 32 min`) — a story whose check part (`mw check --part N`)
is running is not named, since its session waits in that call and writes nothing to the
transcript, nor is one whose changed specs `mw check` is running as a process of its own,
until 2 hours after that process began — and every other host a
story is pathed to for one whose last recorded sync, as this host last heard
it, is older than `nudge_sync_stale_minutes` (default 20) — both in
`~/.config/mw/config.toml` (*What a host is told*). Before it names a story it
waits 10 seconds, once for all of them, and looks again, so that one whose
`mw check` had only just ended, its transcript not yet written, is not named.
It writes nothing: no story is claimed, no note is left, no mail is sent. See
`application/nudge.go`.

The window is found from the vault's `.mayor-acting`, free text the Mayor
writes: a window id (`@12`), the window's name (`mayor-2026-09-19-10`), or
`window 3`. If it names no one window, nothing is typed.

**Install**, once per host: `sh scripts/install-units.sh --enable mw-mail-notify`
(see *Running a host on a timer*). It prints one hand step for this pair, the
`ln -s` that puts `contrib/mail-notify` on `~/.local/bin` as `mw-mail-notify`.

The service reads the same `~/.config/mw/dispatch.env` as the dispatch timer for
its `PATH`, which must reach `mw`, `bd`, `tmux`, `flock` and `~/.local/bin`; and
the vault from `~/.config/mw/config.toml`. Its settings (`MW_MAIL_MAILBOX`,
`MW_MAIL_LOAD_LIMIT`, `MW_MAIL_SYNC_EVERY`, `MW_MAIL_STATE_DIR`,
`MW_MAIL_VIEW_EVERY`, `MW_MAIL_VIEW_TIMEOUT`, `MW_MAIL_VIEW_MAX_AGE`,
`MW_MAIL_SNAPSHOT_EVERY`,
`MW_MAIL_SNAPSHOT_TIMEOUT`, `MW_MAIL_WAIT_STALE`, `MW_TMUX_SOCKET`) go in an optional
`~/.config/mw/mail-notify.env`, as `NAME=value` lines; the script's header
lists them. A tmux server other than the default is named with
`MW_TMUX_SOCKET`.

On a host with a postern key file, the tick also refreshes the postern
snapshot (`mw postern snapshot`, above) once the vault's beads have changed
since the last attempt and at most once every `MW_MAIL_SNAPSHOT_EVERY` seconds
(default 600, ten minutes) — never unconditionally. Each attempt is bounded to
`MW_MAIL_SNAPSHOT_TIMEOUT` seconds (default 60) and killed past that, logged
once with how long it ran; a slow host whose beads take longer than the default
to snapshot should raise `MW_MAIL_SNAPSHOT_TIMEOUT` — a snapshot that never
finishes inside its timeout is never worth retrying more often (mw-tfne4.12).

Just before it, on the host that serves the live view, the tick refreshes the
view the postern backend serves — `mw postern view` — once the beads have
changed and at most once every `MW_MAIL_VIEW_EVERY` seconds. That setting is
the opt-in: unset (the default) there is no view step at all, so a host whose
notifier predates the live view never starts building one; the host running
the backend that serves the view installs its notifier with
`MW_MAIL_VIEW_EVERY=30` (the vault's hosts/desktop-move.md step 4.3). Bounded to
`MW_MAIL_VIEW_TIMEOUT` seconds (default 60) and logged the same way. It first
asks `mw postern view --help` whether this mw has the view at all (looking for
the view's own usage line: cobra exits 0 for a subcommand it does not know),
and passes over an mw without it silently. The step is retired — it says
"retired, mw postern view --follow does it" once and runs nothing, in a tick
skipped for load as well — whenever `mw-view-follow.service` is active. The view and the snapshot read the
beads' level once a tick between them.

A tick skipped for load (the 1-minute load average above `MW_MAIL_LOAD_LIMIT`,
which defaults to the host's core count, `nproc`; 2.0 where the cores cannot be
counted) still refreshes the view when the beads have changed and the last view
is at least `MW_MAIL_VIEW_MAX_AGE` seconds old (default 300, five minutes), so a
host kept busy by its Builders never leaves the app more than about that far
behind. It logs `skipping this tick but publishing the view, Ns stale`. The
mail line, the sync, the quiet alarm and the snapshot stay skipped, and the view
runs under the same lock as ever (mw-gq6.150).

**Undo it**:

```sh
systemctl --user disable --now mw-mail-notify.timer
rm ~/.config/systemd/user/mw-mail-notify.service ~/.config/systemd/user/mw-mail-notify.timer ~/.local/bin/mw-mail-notify
systemctl --user daemon-reload
```

`disable --now` alone stops it at once. Its output is in the journal:
`journalctl --user -u mw-mail-notify`, with a line as each of steps 2, 3 and 5
starts, so a tick systemd kills shows where. Its sync is `mw sync --no-backup`: the
beads backup (a dolt push) is left to the follower's own sync and dispatch, so a tick
never outlasts its `TimeoutStartSec=4min`, which is above the sync lock's 120 s wait.
The ids it has announced are in
`~/.local/state/mw-mail-notify/announced`; deleting that file makes it announce
whatever is unread again. `contrib/mailnotify_test.go` and
`contrib/mailwait_test.go` run them against a private
tmux server with stand-ins for `bd` and `mw`, and `scripts/check-timer-units.sh`
verifies the units with `systemd-analyze` and starts nothing.

## A host's health line

Every 15 minutes a third `systemd --user` timer writes **one line** to
`~/.mw-health` saying whether the host, and the Mayor on it, are alive and well.
`contrib/health/mw-health.sh` is a POSIX shell script; `mw-health.timer` runs
`mw-health.service` (both in `contrib/systemd/`). It spends no tokens and it only
**looks**: it never restarts, stops or ends anything, never types into tmux,
never syncs, and writes nothing but that one file (made whole under a temp name
and moved into place, so a reader never sees half a line). Something else, on
this host or the other, reads the file.

```
2026-09-19T09:15:02Z load1=0.50 mem_avail_mb=1000 swap_used_mb=10 disk_pct=42 services=blog:up,api:up mayor=alive acting=match context=1000/180000 last_sync_age_s=300 syncs_running=0 verdict=ok
```

| Field | Means |
| --- | --- |
| `load1` | the 1-minute load average |
| `mem_avail_mb`, `swap_used_mb` | memory available, and swap in use, in MB |
| `disk_pct` | how full the filesystem holding `~` is |
| `services` | `systemctl is-active` for each unit in `MW_HEALTH_SERVICES` (the Governor's blog services on the VPS): `name:up` or `name:down`; `none` when the list is empty |
| `mayor` | `alive` when the tmux window named in the vault's `.mayor-acting` exists and holds more than a bare shell; `gone` when it does not; `none` with no `.mayor-acting` |
| `acting` | `match` when that window exists, `mismatch` when the file names no window that does, `none` with no file. A missing window is both `mayor=gone` and `acting=mismatch` |
| `context` | the Mayor's context as `<n>/<limit>`, from `mw seat context` when `mw` has it; otherwise `unknown` |
| `last_sync_age_s` | seconds since this host's `host.<host>.last_sync` note in beads, which `mw sync` writes; `unknown` if there is none |
| `syncs_running` | how many `mw sync` processes are running right now |
| `verdict` | `ok`, or `unwell:` and the reasons, comma-separated |

A reading the host cannot give is `unknown` and never makes it unwell. The
reasons, with the limits they use (all set at the top of the script, and
overridable in the unit's environment):

| Reason | When | Limit |
| --- | --- | --- |
| `load1` | above | `MW_HEALTH_LOAD1_MAX`, 4 |
| `mem_avail_mb` | below | `MW_HEALTH_MEM_AVAIL_MIN_MB`, 60 |
| `disk_pct` | above | `MW_HEALTH_DISK_PCT_MAX`, 90 |
| `service_down:<name>` | any service is not active | |
| `mayor_gone` | `mayor=gone` | |
| `acting_mismatch` | `acting=mismatch` | |
| `context_over_limit` | context above the limit `mw` gives | |
| `last_sync_stale` | `last_sync_age_s` above | `MW_HEALTH_SYNC_AGE_MAX_S`, 3600 |
| `syncs_running` | above | `MW_HEALTH_SYNCS_RUNNING_MAX`, 1 |

**Install**, once per host: `sh scripts/install-units.sh --enable mw-health`
(see *Running a host on a timer*); nothing here needs `sudo`. It prints one hand
step for this pair, the `ln -s` that puts `contrib/health/mw-health.sh` on
`~/.local/bin` as `mw-health`. `~/.config/mw/health.env` is optional,
`NAME=value` lines.

The service reads the same `~/.config/mw/dispatch.env` as the dispatch timer for
its `PATH`, which must reach `mw`, `bd`, `tmux`, `systemctl` and
`~/.local/bin`; the vault and host come from `~/.config/mw/config.toml`. Its
settings go in the optional `~/.config/mw/health.env`; the script's header lists
them. On the VPS, `MW_HEALTH_SERVICES="blog api"` names the blog's units, which
are looked up as system units. To try it first, run `mw-health` by hand and read
`~/.mw-health`.

**Undo it**:

```sh
systemctl --user disable --now mw-health.timer
rm ~/.config/systemd/user/mw-health.service ~/.config/systemd/user/mw-health.timer ~/.local/bin/mw-health ~/.mw-health
systemctl --user daemon-reload
```

`disable --now` alone stops it at once and leaves the last line where it was.
Its own output is in the journal, `journalctl --user -u mw-health`, and there is
normally none. `scripts/check-health.sh` (in `make lint`) runs the script against
stand-in commands, so it never reads the real host, and asserts the line for a
well host and for each of the nine reasons; `scripts/check-timer-units.sh`
verifies the units with `systemd-analyze` and starts nothing.

## Seeing what a host is doing

```sh
bin/mw status
```

`mw status` takes no arguments and reads the vault, the tracker, the runner's
session names and the Builder's ledger. It writes to none of them. It is the report for a phone: what this host is doing right now, in
five parts, and two more when there is something to say.

- **RUNNING** — the stories this host has claimed, each with the name of the
  tmux session to attach to. A story recorded `run=stopped` or `run=stuck` says
  `NOT RUNNING` rather than pretending, one recorded `run=blocked` (a refused
  landing) says `refused, waiting on the Mayor (mw retry or a hold)`, one whose
  session's result says the harness hit the usage limit ("You've hit your
  weekly limit") says `stopped at the usage limit:` and the harness's words, and
  a claimed story whose poured formula still has a step open says its close-out
  is blocked.
- **READY** — what this host could take now.
- **CAUSES MISSING** — the stories refused in the last seven days that no `mw
  cause` has named, one line each; left out when there are none. A story only
  the harness stopped is not among them: its attempt is not counted.
- **WAITING FOR THE GOVERNOR** — the ready or claimed stories labelled `hitl`,
  worked with the Governor present. They are listed here and not under RUNNING
  or READY, and the heading is left out when there are none. A bead also
  labelled `hitl:todo` (an item on his own list) is not listed here but under
  **HIS TO DO (N)**, one line each, left out when there are none.
- **BLOCKED** — what is waiting, each with only the work it is still waiting
  for: a wait that has finished is not listed.
- **OTHER HOSTS** — every other host a story is pathed to, and what it holds.
- **AT THE USAGE LIMIT** — every window on this host's terminal whose pane is
  stopped at the harness's usage limit, read off the pane: its name and id,
  `until <reset>` (or `reset <time>` once that has passed, until the seat is
  restarted), and the harness's notice. Left out when no pane is at it.
- **TICKS** — how this host's timers are doing, counted from the logs they
  keep: for `mw dispatch` and for the Millhand's tick, when the last good run
  was and how many runs since have failed (`failed 3 in a row`). A local network
  fault is counted apart (`7 local network faults, 0 failed`), and a good run
  resets both. A host that keeps neither log prints no section, and one that
  keeps only one prints that one. See below.
- **RIG MEMORY** — one line per rig whose Builder memory
  (`seats/builder/rigs/<rig>.md`) is larger than `rig_memory_bytes`, 8000 by
  default: `millwright 8412/8000 bytes: prune (Mayor)`. Every Builder reads that
  file at boot, so its size is fuel paid on every story, and this is what tells
  the Mayor to prune it. A rig kept as facts (`seats/builder/rigs/<rig>/about.md`
  plus one typed fact a file in `facts/`) is measured on what a Builder reads of
  it, the about text and its current facts, and its line ends `retire or
  supersede (Mayor)`. A rig kept as facts with an `eval.md` (see *Keeping a
  rig's facts*) whose questions do not all find their facts adds
  `millwright eval failing: 1 of 3`. The section is left out when no rig is over
  and no eval fails, a rig with
  no memory file is not an error, and the archive a memory is pruned into
  (`<rig>-archive.md`) is never counted.
- **FUEL today (Builder ledger)** — the tokens the Builder's ledger charged on
  lines dated today, and 0 when the seat has no ledger yet. It is Builder
  stories only, not the whole factory's fuel: `mw report`'s FUEL block gives the
  seat dollars (from the session transcripts) and `mw fuel` the sleep and
  todo-rank passes. A session's fuel is charged by one line
  only: a story `mw next` closes out again (refused, then refused or landed) gets
  a second line for its outcome that says the fuel was already charged and holds
  no token figure.

A story filed with only its overrides is shown with the epic's defaults filled
in. The command only reads: no claim, no write to a bead, no note, no ledger
line and no session is started, so it costs no tokens. Every line fits 60
columns; a longer title is cut short with an ellipsis rather than wrapped.

The OTHER HOSTS part is the whole of the factory's safety net for a host that
has gone quiet. There is no failover: a host that stops syncing does not hand
its work back. Each host is shown with when it last recorded itself level (the
`host.<name>.last_sync` note `mw sync` leaves, as this host last read it), and
the stories pathed to it that are ready or already claimed. On a host whose
`beads_sync` is `backup` or `shared` that note is read live out of the one
database rather than a cycle behind, and the report's `BEADS SYNC` line says
which mode this host is in and, on the desktop, how long ago its last backup
got through. A host is **ASLEEP** when that note is older than `host_silent_hours` — two by default,
so that the lag alone does not call a host asleep — set in the config file or by
`MW_HOST_SILENT_HOURS`, whole hours and at least 1. It is also `ASLEEP, never
synced` when it has left no note at all, and `ASLEEP, last sync unreadable` when
its note is not a time; neither is an error, since a host that cannot say when
it was last level is the one to look at. The stories of a sleeping host are
marked **stranded**: nothing here will move them and no other host will take
them. Under it `mw status` prints the one line that brings a story here:

```sh
bd update <id> --set-metadata host=vps
```

**TICKS.** A timer whose runs fail looks, from outside, like one that works, so
each timer keeps a log. `mw dispatch` appends one dated line to
`~/.local/state/mw-dispatch/log` for every run it makes, the failed ones too
(none for `--dry-run`): `ok: <n> started`, `ok: nothing ready`,
`local network fault`, or `failed: <one-line reason>`. `mw millhand tick` keeps
`~/.local/state/mw-millhand-tick/log` the same way. Each log is this host's own
and is cut to its last 500 lines. `mw status` counts them, newest first, back to
the last good run. A tick counts as failed when its line says it could not look
for the Millhand's window or tell whether it is needed, or that its wake or its
sync failed; as a local network fault when its watch found this host's own
network down.

The same counts go to the other host: every sync that gets level leaves them in
`host.<name>.ticks`, beside `last_sync` and pushed by the same `bd sync`, and
OTHER HOSTS shows them under that host — `dispatch · last good … / failed 12 in
a row` — without a tunnel to it. A host that keeps no log leaves no note. Nothing
wakes anyone on a count: it is only shown.

`mw status` only ever says this. Re-pathing a story is a person's act, never a
report's. The config keys it reads are `vault`, `host`, `host_silent_hours`,
`rig_memory_bytes`, `beads_budget_bytes` and `beads_sync` (*What a host is told*). See `features/status.feature`.

## Briefing a seat from a bead

```sh
bin/mw brief mw-6ww mw-gq6 mw-0om
bin/mw brief mw-6ww --comments 2
```

`mw brief` takes one or more epic ids and prints, for each and in the order
given, what a booting seat still needs of it, and none of what `bd show` would
also print. The `bd show` of a map is the whole description, every closed child
and every comment: about 12K of a Mayor's boot. `mw brief` prints:

- one line, the epic's title, id, status and priority (`The map · mw-6ww · open · P1`);
- its children that are not closed, under **In progress**, **Open** and **Held**
  (status `deferred`), a heading left out when nothing is under it. Each line
  carries the child's title, id and priority, the host and model its path names
  when it names them, and `waits on <title>` for each blocker that is not
  finished, whether the blocker is in this epic or another. A blocker that is
  closed is not named. A title is cut to 60 columns, and a blocker's to 24, with
  an ellipsis: the id finds the rest, and three maps stay under about 5000
  bytes;
- one line, `N closed`, counting the children left out.

With `--comments N` the newest N comments of each epic follow, oldest of them
first, each in full and never truncated: they hold the Governor's words. There
is no description. Output is plain text on standard output, written for a phone.

An id the tracker does not have is an error naming it, and nothing is printed,
not even the briefs of the ids before it. The command only reads: it writes
nothing to beads. It reads the vault and host from the config file, as `mw
status` does. See `features/brief.feature`.

## Finding sessions that have stopped

```sh
bin/mw sweep
```

`mw sweep` takes no arguments and is for a host to run on itself, by hand or on
a timer, to find the stories it has claimed whose session has gone away. It
reads the stories this host has claimed and asks the tracker which of them
StaleClaims lists: a claim whose lease — five minutes, bd's own fixed TTL —
ran out with no heartbeat since. It costs no tokens and starts no session.

A found story is commented on once, saying when its lease expired, and
recorded `run=stuck`, which `mw status` then shows as `NOT RUNNING`. A story
that `mw next` or an earlier sweep already recorded gone is left alone, so
sweeping twice comments once.

`mw next` itself heartbeats a claimed story's lease every two minutes for as
long as its session is running, so a session actually at work never goes
stale; StaleClaims is left to report only a session that really has gone
away. Along with `vault` and `host`, that is all `mw sweep` reads from the
config.

The only things sweep writes to the tracker are those comments and `run=stuck`
on the story's own bead. Of a tmux session it closes one kind: the session
`mw-<id>` of a story the tracker holds closed (landed and verified), when its
pane is idle (its command ended, or only a shell is in the foreground) — the
session a close-out can leave behind, a session left over from a story sent
back (`-sent-back`) included. A session of a story still open, claimed or
running, a pane at work, and a session that is no story's (a seat's, a
tester's, `whisper-server`) are never touched; a host with no tmux or no
sessions says so and sweep exits 0. Sweep never restarts a session, never
gives a claim back, and never touches a worktree, git or the ledger: settling
a stuck claim is a separate command. One story's trouble — a write that fails — is
reported on a `!` line and the rest are still examined. See
`features/sweep.feature`.

## Peeking at a running Builder

```sh
bin/mw peek mw-3evcnk.1
```

`mw peek <story>` is how to see where a Builder has got to without guessing
from a tmux target name (which dots in a story id break: the session of
`mw-3evcnk.1` is `mw-3evcnk_1`). It prints the host, the session and whether it
is running, exited or gone, when the story was launched and how long ago, the
formula's current step, and the last 20 lines of what the harness has recorded
of the session, or of its pane when it has recorded none. A closed story says
so, and how long it ran.

The step is the first open step of the story's molecule with how many are still
open; a story with no molecule recorded is a `print-mode run, steps not
tracked`. A story pathed to another host is read there: mw runs `mw peek
--here` on it over the ssh line `[hands_hosts]` gives, and prints what comes
back. `--here` reads this host's session whoever the story is pathed to. Peek
writes nothing and costs no fuel. See `features/peek.feature`.

## The common-errors register (mw errors)

An error class seen in one rig is checked in every rig it can occur in. The
register is `seats/builder/common-errors/` in the vault: one file a class, its
front matter the `symptom`, the `cause`, the `sweep` (the check over the whole
class), the `kinds` of rig it can occur in (pwa, go-cli, grind, phonics...), the
`shared`-component verdict (none, candidate or `exists <where>`; absent until the
Mayor weighs it) and `since`; then under `## Checked` one dated line a rig
checked, `- <date> <rig> ok|found:<bead>`. Beside them `kinds.toml` says what
kinds each rig is, `<rig> = ["pwa", "grind"]`. A Builder reads the register by
need (`mw errors list`, `mw errors show <slug>`); a bug's Builder is shown the classes of its rig's kinds at boot. The Mayor keeps
it, one writer, as he keeps rig memory; each verb writes files, prints each
file it wrote, commits those files alone as `mw errors <verb> <subject>` and pushes (a push that
does not go is said on stderr, exit 0, the commit kept), spends no fuel and files nothing:

```sh
mw errors add <slug> --symptom "<line>" --kinds <k1,k2> [--cause "<line>"] [--sweep "<line>"] [--shared <verdict>] [--found <rig>:<bead>]
mw errors checked <slug> <rig> ok|found:<bead>
mw errors shared <slug> none
mw errors shared <slug> candidate
mw errors shared <slug> exists <where>
mw errors kinds [<rig> [<kind>...]]
mw errors list
mw errors show <slug>
mw errors seed
```

`add` refuses a slug already in the register, a slug or kind that is not
lower-case letters, digits and hyphens, no kinds and a value with a newline.
`checked` appends a check dated today (UTC). A `found:<bead>` in a rig that shares
none of the class's kinds adds the rig's first kind in `kinds.toml` to the class's
`kinds` and prints it, `added kinds to <slug>: <kind>`, so the class is checked in
the rigs of that kind too; a find in a rig that shares at least one kind changes no
kinds (adding all of a rig's kinds would send a `pwa` fault to every rig of the
rig's other kinds), `ok` changes no kinds, and neither does a rig `kinds.toml` does
not name. A class is found as many times as
it has distinct `found:` beads; when a find makes it two, `checked` says so,
naming each find, and asks the shared-component question: would one shared
component carry the fix to every rig of its kinds? Nothing is filed for it: the
Mayor weighs it (it is a Goldilocks call, and not always possible) and records
the verdict with `shared`. `list` and `show` ask the same question of a class
found twice with no verdict. `seed` writes the classes this mw was built with
(the first three, from the Lampas bugs of 2026-10-14) into a register that lacks
them, never over one it holds; a fresh vault is born with them.

The loop. A bug's Builder is asked at boot to end its closing comment's body,
just before `For the rig memory:`, with `For common errors:` and one line,
`<slug>: <one line on the class>` (the register's slug when it has the class), or
`nothing`. The ask is followed at boot by the register's classes whose kinds meet
its rig's (`kinds.toml`), one `<slug>: <symptom>` entry each, the most recently
found first and cut near 3000 bytes with `... and N more: mw errors list`, so the
Builder names a class the register holds rather than a new one. The Landed mail turns it into a line to paste: `mw errors checked
<slug> <rig> found:<story>` for a class the register holds, `mw errors add <slug>
--found <rig>:<story> --kinds <the rig's kinds> --symptom '<line>'` for a new one;
a bug whose comment names none is said as `not given`. `mw status` lists under
`ERROR CLASSES TO CHECK` each class not yet checked in every rig of its kinds,
which is the register's standing sweep: the Mayor has each check made (a story,
or a look) and records it with `checked`. See `features/errors.feature`.

A landing whose closing comment says an acceptance criterion is not met. When a
line of the story's closing comment says `AC <n> NOT met` or `AC <n> NOT done`
(also `AC 2 and 4 NOT met`, `AC 1, 2 and 5 NOT met`; case-sensitive, so `not met`
in prose names nothing, and `AC 1, 3 and 4 done; AC 2 NOT done` names AC 2 only),
`mw next` lands the story all the same, since the rest of the work is good and a
harness that refused a step is not the Builder's fault, but it does not let it
pass as whole. Its Landed mail is titled `Landed, AC <n> NOT met: <title>` and
quotes the line, and one held `[bug]` is filed under the landed story's epic,
titled `<id> landed without its AC <n>: <the criterion's first 80 characters>`,
labelled `bug` and `friction`, with the landed story's path, the comment's line
and the criterion in its description, and a `Sweep:` line in its acceptance, for
the Mayor to read, word and release. A bug of that title already filed, open or
closed, is the one filed: a close-out run again files nothing. `mw land` takes
the same check for each story of a batch. See `features/ac_not_met.feature`.

A Builder files no bead: it lists what it saw and did not fix in a closing-comment
section headed `Found, not fixed:` (at the start of a line, before `For common
errors:`), one finding to a line, or the word `nothing`. `mw next` files each line
as a held `[bug]` under the landed story's epic (standalone when it has none),
titled with the finding, labelled `bug` and `found-at-close`, with the landed story's
path, the finding and `Seen by: <id>` in its description, for the
Mayor to word and release. A line may carry, after the finding and on the same
line, `AC: <one line checkable by running something>`, `Sweep: <where else>`,
`Size: <XS|S|M|L|XL>` and `By design? yes|no`: the AC and Sweep go into the bug's
acceptance, the size into its path, and the by-design answer into its description.
The same line says where the finding came from, `Origin: made|missed|old` (this
change made it; a recent fix, this one or another, left out this sibling case; an
older fault, only seen now), and how it is reached, `Reach: seen|likely|edge|none`
(seen failing; on an ordinary path; only by a rare path; no effect): the bug is
labelled `origin:<word>` and `reach:<word>`. Each is read as a marker only when
one of its own words follows, so `origin: main` in prose stays in the finding. A
line without them is filed all the same, without those labels, as are the bug that
lists the lines past the cap and a finding joined to a bead that exists.
A line with no AC is still filed, held, with a `HELD: no AC from the Builder`
comment, so nothing is lost. The Landed mail says `Filed: <id>, held.` for each.
At most five bugs are filed for a close-out; the lines after them go into one more
bug that lists them. A title already filed, open or closed, files nothing, so a
close-out run again files nothing; a bug the tracker refuses is a lost-write mail,
never a refused landing. A finding is joined to a bead (by title or by fault) only
when the bead is of the rig its bug would be filed in, or of no rig: two apps may
carry the same code. A bead of another rig that would have matched is named in the
new bug's description, `Same fault in another rig: <id> (rig <name>).` `mw land`
takes the same for each story of a batch. See `features/found_not_fixed.feature`.

## Closing what is plainly finished

```sh
bin/mw tidy [--dry-run]
```

`mw tidy` closes an `Answer: ...` mail bead over a day old, closes a mail bead
the mailbox holds read and over seven days old, and clears a postern question
note whose bead is closed. It does nothing else: it never closes a story, an
epic, a map or a hitl bead, and never deletes. Each act writes
`Tidied by mw tidy: <why>` on what it touched, and one line to the Millhand's
tick log. The tick runs it after its sweep; `--dry-run` lists what it would do
and changes nothing. The bounds are the table in `docs/tidy.md`; see
`features/tidy.feature`.

## Asking a seat how full its session is

```sh
bin/mw seat context
```

`mw seat context` prints one line, and takes no arguments beyond `--dir`:

```
context=142307 handoff_at=180000 ok session=0a1b2c3d
```

`context` is the size of the context the session's last assistant turn was
given: its input, cache-read and cache-creation tokens added together. It is
read from the newest transcript (the most recently written `*.jsonl`) Claude
Code keeps for a working directory under `~/.claude/projects`: the vault from
the config file unless `--dir` names another directory. A subagent's turns do
not count, only the session's own last one. `handoff_at` is the limit, and the
word after it is `ok` below the limit and `handoff` at it or above: a session
that reads `handoff` should finish its step, write what the next session needs
and hand off. `session` is the first eight characters of the session's id.

Both `ok` and `handoff` exit 0: being full is a finding, not a failure. A
directory with no transcript, or a transcript with no assistant turn yet, is an
error that names the directory it looked in. It costs no tokens, starts no
session and writes nothing.

The limit is `handoff_at` in the config file or `MW_HANDOFF_AT`: whole tokens,
at least 1, 180000 by default. See `features/seat_context.feature`. `mw seat` is
the parent for the commands about a seat's own session; later ones sit beside
`context`.

### Watching every seat's context

`mw events follow` also watches the seats that run long, once a minute and at
no token cost. For each open window named `<seat>-*` of a listed seat it reads
the transcript of the session of that name (a window and its session carry the
same name, so seats sharing a directory are not mistaken for one another). When
the context is at or past the seat's `handoff_at` and the pane is idle, it types
one line into the pane, `Context <N> past <M>: write your handoff now and stop.`
It says so once for the crossing, and again only after the session has grown a
further 20000 tokens. A session that falls under the limit again (it was
compacted) is told afresh on its next crossing; what was told is kept in
`context-marks.json` beside the event log, so a restart does not repeat it.
`mw doctor seat-context` names a window 20000 tokens or more past its limit.

Seats are listed in the config file, one table each; the deputy and the
millhand are listed at 200000 unless a table says otherwise, and a `handoff_at`
of 0 unlists a seat. A seat that is not listed (the Mayor, for now) is not read:

```toml
[seats.scribe]
handoff_at = 50000   # a new seat is watched by this one table, with no code change
```

## Starting a seat's next session

```sh
bin/mw seat up mayor --effort high --reason "the handoff is written"
```

`mw seat up <seat>` starts one interactive Claude Code session for the seat, in
a new tmux window of the detached session named `mw-seats`, wherever `mw` is
run from; a seat's window open in any other tmux session is seen too, so a
second is not started beside it. The window is named
`<seat>-<UTC date>-<nn>`, with `nn` one past the highest number the seat has
used for a handoff or for a window already open, and the line it prints names
it:

```
started the mayor seat in the window mayor-2026-09-19-13, booting from seats/mayor/handoffs/2026-09-19-12.md
```

The session is primed with the seat's charter, by path, and is told the seat's
own kickoff text if it keeps one, or a default that sends it to its charter and
its newest handoff. Either way `mw` appends the newest handoff to boot from and
the `--reason` it was started for. It runs in the vault, with `MW_SEAT` set to
the seat so that its mail is signed and never defaulted, at `--model` when one
is given and at `--effort`, `high` when none is, in `auto` permission mode.
Nothing else the vault holds is read or passed: no ledger, no memory of a rig,
no prime from the tracker — a session that wants any of it can read it itself,
and a session primed with it pays for every line at boot.

Handoffs are read from `seats/<seat>/hosts/<host>/handoffs/` for a seat that
keeps a directory for this host, and from `seats/<seat>/handoffs/` for one that
does not; the newest by name is the one it boots from.

Nobody is assumed to be watching, so the session never hangs on a permission
prompt. It stays in `auto` mode, where the classifier and the allow rules decide
what they can; but its `--settings` also carry a `PermissionRequest` hook that
answers *deny* to whatever would still have been asked of a person, with a
message saying nobody is watching. The denial is in the session's transcript,
and the session goes on with what it may do; it is not asked, and nothing waits
for an answer. (`--permission-prompts none`, which a Builder gets, only works
with `--print`, and a seat's session is interactive.) The Millhand's wake, which
is `mw seat up millhand` run by a timer, is always unattended.

`--attended` is for the seat you bring up by hand to talk to: it leaves the hook
out, and the session asks about a permission as Claude Code does. Only a person
passes it; no timer or wake ever does. The hook JSON follows Claude Code's hooks
reference, <https://code.claude.com/docs/en/hooks> (`PermissionRequest`: the
`hookSpecificOutput` with a `decision` of `behavior` `deny`), and the permission
modes reference, <https://code.claude.com/docs/en/permission-modes>.

It refuses, starts nothing and exits non-zero in three cases: the seat has no
charter, so there is nothing to boot into; it has written no handoff, so there
is nothing to boot from; or it is already acting — its acting file names a
window that is still open, and no handoff has been written since that window
was opened. The acting file (`.<seat>-acting` in the vault, host-local and
untracked) is never written by `mw`: the new session writes it at boot, and
that is the hand-over signal.

Run from a tmux window of the seat's (named `<seat>-…`) that the acting file
names, it also arms the reaper below on that window, so the outgoing session's window closes itself once the
successor has the seat. `--reap-when-idle` arms one in idle mode on the window
it opens, for a session that will hand over to nobody — the Millhand's wake.
Neither is armed when `mw` runs outside tmux or from a window the acting file
does not name; from another seat's window, or any not named for the seat, it
says `not a <Seat> window, nothing armed`. `$MW_TMUX_SOCKET` names another tmux server than the default
one, as tmux's `-L`; it is for tests.

See `features/seat_up.feature`, and `infrastructure/tmux/window.go` for the
windows themselves.

## What a seat reads at boot

```sh
bin/mw seat boot mayor
bin/mw seat read mayor handing-off
bin/mw seat read mayor
```

`mw seat boot <seat>` prints a seat's boot set in one output: every part its
manifest, `seats/<seat>/boot.toml`, names, in order, each under a
`==> <part> <==` line and within its byte cap, then an index of what the seat
can read by need. It is
one tool call in place of the run of reads a seat's kickoff used to send it on,
and nothing the manifest does not name is read, so what a seat pays at boot is
what its manifest says. A `[[boot]]` entry is one of `file` (a path from the
vault's root, or from a rig's checkout with `rig = "<rig>"`), `newest` (a
directory of the vault whose newest `.md` by name is read: a seat's handoffs) or
`command` (a shell line run in the vault, what it prints being the part), with
`section` (one heading of the file, by text or slug) and `cap` (bytes; `0`
none; default the manifest's own `cap`, else 8000). A top-level `ceiling`
(bytes, `0` none) bounds the whole set: past it the set is still printed, then
`[over the manifest's ceiling: <n> of <m> bytes]`, and the command exits
non-zero. The index is one line a file: its topics' slugs. A path may hold `{host}`
and `{seat}`. A part past its cap is cut at a line end and ends
`[cut at <cap> of <size> bytes]`. A part that cannot be read is said in its
place, the rest is printed, and the command exits non-zero counting them.

`mw seat read <seat> <topic>` prints the section under one heading of the files
the manifest names as `[[topic]]` entries, whole: the heading line through the
line before the next heading of its level or higher. A topic is the heading's
slug (its first five words before any aside in parentheses or after a colon,
lower-case and hyphenated, as the boot set's index lists them) or a prefix no
other slug shares; an unknown or ambiguous one is refused, naming what there
is. With no topic it prints the index. Both read files only; `boot` also runs
the manifest's commands, each for at most `--timeout` (2m).

The measurements behind it, each seat's boot in tokens before and after, and
the manifests proposed for each seat are in `docs/seat-boot.md`. See
`application/seatboot_manifest.go` and its tests.

## Closing a finished session's window

```sh
bin/mw seat reap mayor --window @3
bin/mw seat reap millhand --window @7 --when-idle
```

`mw seat reap <seat> --window <tmux window id>` is a detached, zero-token
watcher on one window: it looks every 30 seconds (`--interval`) and closes the
window when its session is finished. A session ends its own window; no session
ever closes another's. `mw seat up` starts it, and it can be run by hand.

- **Successor mode**, the default: it closes the window once the seat's acting
  file names someone else than it did when the watch was armed, the window that
  someone is named after is open, and the pane is idle. The acting file is
  `.<seat>-acting` in the vault, `.millhand-<host>-acting` for the Millhand
  (one per host), or the file `--acting` names, a file of the vault or a full
  path.
- **Idle mode**, `--when-idle`, for a session with nobody to hand over to: it
  closes the window once a handoff newer than the window exists and the pane is
  idle. A window nothing can date counts as opened when the watch was armed.

Idle means an empty input line with nothing running, on two looks in a row. So
does a pane holding only unsent text on its input line with no turn running, in
either mode: a session that has handed off and stopped leaves such text behind
(Deputy 757's unsent boot prompt kept its window open for three hours,
mw-gq6.709), and the log says `the pane held only unsent text on its input
line`. Nothing is ever typed over the text, so a Deputy's window in that state
is closed over unread mail too, which waits for the next Deputy. A pane that is
not at a prompt (a question, a menu) is never closed. Only the tmux adapter
reads a pane, and `application.PaneHoldsOnlyDraft` is its one reading of unsent
text, which `mw doctor mayor-stale` also uses for input left on the prompt line. A pane stopped at the
harness's usage limit counts as idle here: it holds no draft and is idle again
only after the reset, so it is closed, saying `the pane was stopped at the usage
limit until <reset>: <the notice>`, and no mail nudge is typed into it.

A window with a running `mw next` in its pane tree is not closed either, in
either mode: a hand-run `mw next <id>` killed mid-test is a run lost. The
reaper logs `waiting: mw next <id> runs in this window` once, looks again every
interval, and closes the window when the run has ended; after 90 minutes it logs
`gave up waiting for mw next <id> after 1h30m0s; closing` and closes as always.

A window whose pane shows a background agent still running is not closed
either: the pane reads idle at an empty input line, but closing it kills the
agent's work half done (mw-gq6.833). The reaper reads `Waiting for N background
agent(s) to finish` or the agent count of the status line
(`application.PaneBackgroundAgents`, in the foot of the screen only), logs
`waiting: a background agent runs in this window (<the line>)` once, looks again
every interval, and after 30 minutes logs `gave up waiting for the background
agent after 30m0s; closing over it (<the line>)` and closes. The Deputy's start
and the Millhand tick hold the same way, counting the 30 minutes from the
session's handoff.

It gives up after `--limit` (3 hours), closing nothing and saying so, and
exits non-zero. Arming, closing, giving up, and finding the window already gone
each append one dated line to `.<seat>-reaper.log` in the vault:

```
2026-09-19T12:22:59Z reap @3: armed; waiting for .mayor-acting to name a successor whose window is open, and an idle pane
2026-09-19T12:24:29Z reap @3: closed: the seat is held by someone else, and the pane was idle
```

It replaces the vault's `bin/mayor-reap-window`, which did the same in bash.
See `features/seat_reap.feature`, and `infrastructure/tmux/reap.go` for how a
pane is read and a window closed.

## Switching the Mayor's model in a talk

```sh
bin/mw talk model sonnet --talk talk-7 --turn 3
```

`mw talk model opus|sonnet|fable|haiku` answers the Governor's model chip in a
talk. A session cannot change its own model, and typing `/model` into a live
Claude Code window failed and froze the seat on a dialog, so the switch is a
fresh Mayor on the chosen model. The command types into no window and starts
nothing. It maps the chip name to the full model id (`sonnet` is
`claude-sonnet-5-6`, `opus` `claude-opus-5-6`, `fable` `claude-fable-5-2`,
`haiku` `claude-haiku-5-5`; the fable id needs Claude Code 2.1.321 or later
on the host), speaks on the talk "Switching to Sonnet:
a fresh Mayor takes the line in about a minute", appends a dated line to
`.mayor-talk.log` in the vault, and prints the one line the Mayor runs next:

```
hand off, then: bin/respawn-mayor high claude-sonnet-5-6
```

`--talk` and `--turn` name the Governor's turn it answers, as `mw talk wait`
printed them. An unknown chip name is refused, non-zero, before anything is
said. If the answer cannot be sent, that is logged and no respawn line is
printed. `mw talk wait` names the same `hand off, then:` line under a turn that
changes the model. See `features/talk_model.feature`.

## Waiting for the Governor's next turn in a talk

```sh
bin/mw talk wait
```

`mw talk wait` is a zero-token wait, for the Mayor's harness to run in the
background: it holds the postern backend's `/api/events` stream open, opening
it again after a pause that doubles from `--min-backoff` to `--max-backoff`,
and on a `message` event reads the records since its own cursor (the bd kv note
`postern.talk.cursor`, never the postern inbox's). It ends at the first talk
record that decrypts, is verifiably the Governor's and is a turn or the end of
the talk, and prints the turn (talk id, turn, role, model, cut, text), the
milliseconds from the event to the print, and any new Deputy mail to the Mayor
(each message once, noted under `postern.talk.mail`; nothing is marked read).
A talk record to another key or from anyone else is passed over.

```
talk talk-7 turn 3 (role turn)
model sonnet
cut yes
text: What landed today?
index-to-print 12 ms
```

A talk the Governor opened from a card, a thread or a prompt carries an `about`
field, and the wait prints it after the text line as `about: bead mw-xxx <title>`
(no such line when the record has none), so the first answer is about the right thing.

A turn over what one record holds (7000 bytes of text) is sent in parts: each is
a record of the same talk and turn with `part` (k, from 1) and `parts` (n) beside
the text. The wait holds for every part (up to 60 seconds after the first;
`PartsWait`), joins the texts in order with no separator, and prints and saves
the whole as one turn; `mw talk show` joins them the same way. A part that did
not come in time is said, under the text, as `missing part 3 of 3`, and what
came is printed. A turn with no part fields is as it always was.

It also ends when a new postern message for the Mayor's key arrives, so the
Governor's words in a channel are not left unread while a talk runs. A message
is new when it is past the postern inbox's cursor (read, in the wait's own
terms, with `mw postern inbox`, which this wait only reads and never moves);
each is reported once, under its channel, txid and first line, and left unread
for `mw postern inbox` to read:

```
new postern message: 1 unread, read them with mw postern inbox
  channel general, txid direct:e1065e4e...: I think the deputy has stopped answering me here
```

A Governor turn that arrives with one wins: the turn is printed first and the
messages after it.

It also ends the instant the Governor's **Call me** arrives: a `call` record
(postern's `docs/protocol.md` section 21) whose plaintext is a `request` from
him is printed as `call <txid> at <time>: <text>`, and one whose plaintext is a
`later` on a ring prints `later <ring txid>`. The Mayor answers a request with
`mw talk call` (below) or on the Talk line. A call record to another key, from
anyone else, or a ring, is passed over.

```
call direct:3f2a… at 2026-10-01T14:03:11Z: Call me
```

`mw postern inbox` and its `--unread-count` skip talk and call records, so
`mail-wait` never wakes the Mayor a second time for one turn. A first run starts at the
index's head, so a turn from before it ever ran is not waited for. It ends,
saying so, after `--limit` (`MW_TALK_WAIT_LIMIT` seconds, 3000 by default,
like `mail-wait`): arm it again. The Mayor's key is let onto the event stream
without a licence (postern's `docs/protocol.md` section 20), but reading the
records behind an event needs a cockpit licence on it. See
`features/talk_wait.feature`.

## When the Governor is in Ideas only

```sh
bin/mw ideas-only
```

The Governor can put his own key in Ideas only on the postern backend (its
`docs/protocol.md` section 25): until a time, or on a weekly schedule, he is
away on purpose, the factory runs on, and the backend pushes him nothing but a
ring and an emergency. `mw ideas-only` asks the backend, with the Mayor's key,
whether the mode is on and prints `off` or `on until 21:00 UTC` (with his own
zone beside it when his schedule names one), then how many ideas are held and a
line for each. It changes nothing and releases nothing.

While the mode is on, mw keeps every record of his instead of acting on it, at
zero tokens, except what he sends about his own to-dos (beads labelled
`hitl:todo`): an action on one (close, done, snooze, an edit) or a reply in its
thread is applied at once, as outside the mode, and so is a Talk turn or a
message whose words are about a to-do (they say 'to do', 'to-do' or 'todo',
name the id of an open to-do, or share a distinctive word with its title or its
list's) and reaches the Mayor as ever:

- `mw postern inbox --apply` (the backend's hook) appends each verified record of
  the Governor's, a tap included, to
  `~/.local/state/mw/postern/ideas-only/held.jsonl` (txid, seq, class, channel,
  the first 80 runes of his words, the file he sent, when), marks it under the
  bd note `postern.held.<txid>`, and answers it in its thread from the Mayor's
  key with `Recorded for after 21:00 UTC`. The plain `mw postern inbox` then
  shows `held for after 21:00 UTC: <txid>` in its place, never his words, and
  `--unread-count` leaves it out.
- `mw talk wait` prints `Ideas only until 21:00 UTC (N ideas held); to-dos still
  work` as it
  starts, keeps a turn, a call request or a message of his the same way (a turn
  is answered with a talk `answer` record), and waits on. It still ends on its
  limit, a handover, and a message or mail from anyone else. It keeps the state
  file level from the stream's `ideas-only` event.
- `mw status` and `mw brief` open with `Governor: Ideas only until 21:00 UTC (N
  ideas held); to-dos still work`.

`state.json` beside the held file is mw's note of the mode: a backend out of
reach shows what was last known, and a note that says on is not believed past
its end.

When the mode ends, mw gives the ideas back, once:

```sh
bin/mw ideas-only release
```

It sends the Governor one live card, `Your ideas from Ideas only (N)`, with an
item for each idea (its first 80 runes, where he sent it and when; no link and
no expectation, the Mayor adds links with `mw card update` as he files each
one), applies the taps he made meanwhile in the order he made them, drops the
`postern.held.<txid>` marks, puts the postern inbox's cursor back to the
earliest held record so that `mw postern inbox` shows the ideas as unread, and
moves `held.jsonl` to `released/<time>.jsonl`. It prints `Ideas only ended
21:00: N ideas` and a line for each; with nothing held it prints `Ideas only
ended: nothing held` and sends no card. While the mode is still on it releases
nothing. Whichever of three sees the end first does it, and a second finds
nothing held:

- `mw talk wait` on the stream's `ideas-only` event with `on: false`, or when
  the clock passes the end its note names although no event came; it then ENDS,
  printing the lines above, so that the Mayor's harness wakes to them. A wait
  armed after the end, with ideas still held, gives them back at once. An end
  with nothing held is said and the wait goes on.
- `mw postern inbox --apply`, before it reads anything: a record of his that
  arrives after the end is not held.
- `mw ideas-only release`, by hand.

A release that dies after the card was sent finishes without sending another
(the card's txid is kept in `state.json` meanwhile; `released_until` there is
the end of the last mode given back). See `features/ideas_only.feature`,
and the Ideas only scenarios of and the Ideas only scenarios of
`features/postern_inbox_apply.feature`, `features/talk_wait.feature`,
`features/status.feature` and `features/brief.feature`.

## Answering the Governor in a talk

```sh
bin/mw talk say "Two stories landed." --talk talk-7 --turn 3
bin/mw talk say "One moment." --talk talk-7 --turn 3 --holding
bin/mw talk say "Goodbye." --talk talk-7 --turn 4 --end
bin/mw talk say "Two stories landed." --talk talk-7 --turn 3 --link mw-x.1 --link mw-x.2
```

`mw talk say` encrypts the words to the Governor as postern's `docs/protocol.md`
section 20 turn plaintext (role `answer`, `holding` or `end`, with the `--talk`
and `--turn` of the Governor's turn it answers, as `mw talk wait` printed them)
and delivers the record straight to the backend, whatever `postern_channel`
says. The record's class is `talk` and it carries no summary, so no word of it
is pushed or logged. It touches no bead and no note, and prints the txid and the
milliseconds it took, which the Governor's eight seconds are spent against.
`--link <bead>` (repeatable) adds the ids to a `links` array in the plaintext,
beside `text` and never in it, so the Governor can open them from the answer
without hearing them read; with no `--link` the plaintext has no `links` key.
Postern's section 20 does not yet define `links`: that is the postern side's story.

```
talk talk-7 turn 3 (role answer) sent
txid direct:3f2a…
elapsed 41 ms
```

See `features/talk_say.feature`.

## Calling the Governor back

```sh
bin/mw talk call "Back now: two landings."
bin/mw talk call "Back now: two landings." --link mw-x.1 --link mw-x.2
bin/mw talk call "Back now: two landings." --chain
```

`mw talk call` is the Mayor's call-back, the answer to a call request that
`mw talk wait` printed. It encrypts the text to the Governor as postern's
`docs/protocol.md` section 21 `ring` plaintext (`role`, `text`, and `at`, the
Unix seconds now) and delivers the record straight to the backend, whatever
`postern_channel` says, exactly as `mw talk say` does. The record's class is
`call` and it carries, in the clear beside `class` and `ct`, `"role": "ring"`,
which makes the backend push "The Mayor is calling", and the text cut to 80
runes as the clear `summary`, the push's body. It touches no bead and no note, prints the txid and the milliseconds it
took, and refuses when `postern_governor_key` is not set. `--link <bead>`
(repeatable) adds the ids to a `links` array in the plaintext, beside `text`
and never in it; section 21 does not yet define `links`, as it did not for a
talk turn.

`--chain` is for a phone that cannot reach the backend: the ring is also
broadcast on chain, with the role and no summary (a chain record is public for
good, so the reason is never on it), through the backend's broadcast (the backend is local
to the Mayor, so this works whatever the phone can reach), under the same
`postern_float_sats` cap as `mw postern send`, and both txids are printed. You
do not have to remember it: `mw talk wait` notes, under the bd note
`postern.talk.channel`, how the Governor's newest talk or call record came, and
when it came by chain (a bare txid) `mw talk call` broadcasts without the flag;
after a direct one (`direct:<id>`), or before any, it does not. The direct
delivery goes first. A `--chain` that fails is an error naming the txid that
did go direct; a chain added by itself that fails is only said, on a
`chain: not sent: ...` line, and the call still succeeds.

The ring also rides the emergency lane (mw-jrx0s.12): `mw talk call` writes one `message`
event, in that lane, to the home's event log, its detail words (`The Mayor is calling: <reason>`,
never the txid), so the follower sends the Governor's app a record of it at once. A failure to
write it is said and the call still succeeds. The ring's seq is kept in the note `talk.call.ring`
and the ring ends with one event in the normal lane whose `clears` is that seq: when `mw talk wait`
hears the Governor's turn or call record, when it finds the ring older than 15 minutes, or when a
newer ring replaces it.

```
call ring sent
txid direct:3f2a…
chain txid 9c1e…
elapsed 41 ms
```

(The `chain txid` line is there only when the ring was broadcast.)

What the phone does: on a direct ring it reads the record from the backend; on a
ring that was also broadcast it can read the chain record when the backend is out
of reach. Either way it is the same ring, and it is class `call`, never pushed
with words.

See `features/talk_call.feature` and `features/talk_wait.feature`.

## The Talk line and the Deputy

A Talk is a spoken conversation between the Governor and the Mayor on
Postern's Talk line, made of turns. Five commands serve it, each described in
its own section above or below:

| Command | What it does |
| --- | --- |
| `mw talk wait` | Holds the event stream open and ends at the first turn (or end), or call request, the Governor sends the Mayor's key; prints it. `--limit` (default 50m, `$MW_TALK_WAIT_LIMIT`), `--min-backoff`, `--max-backoff`. |
| `mw talk call <text> [--chain] [--link <bead>]...` | Sends the Mayor's call-back, a `ring` in a class `call` record, direct, with the clear role `ring` and the text as its summary; `--chain` (or a chain-borne last Governor record) also broadcasts it. |
| `mw talk say <text> --talk <id> --turn <n>` | Sends the Mayor's spoken answer, class `talk`, no summary. `--holding` for a short answer while the real one comes, `--end` to end the talk. |
| `mw talk model opus\|sonnet\|fable\|haiku --talk <id> --turn <n>` | Answers a model chip: speaks the switch, logs it, prints `hand off, then: bin/respawn-mayor high <full id>` for a fresh Mayor. Types into no window. |
| `mw deputy [--reason text]` | Brings up the Deputy, who does the clerical and orchestration work while the Mayor talks. |

```sh
bin/mw deputy --reason "the Governor is in a talk; land mw-abc.1"
```

`mw deputy` starts the Deputy's next session on this host, as `mw seat up
deputy` does, in a window named `deputy-*` that closes itself once the session
has handed off, at high effort on config `deputy_model` (`sonnet`, or
`$MW_DEPUTY_MODEL`). Its kickoff tells it to arm `mw events wait --for deputy
--kinds mail`, work the mail, report by mail and hand off when idle,
then gives the `--reason`. It refuses and starts nothing when
`seats/deputy/charter.md` is missing. If a `deputy-*` window is already open it
starts nothing, says so in one line and exits **8**, so the Mayor can mail the
Deputy and fire, and tell "already up" from a failure (1).

An open window is not always a Deputy that is reading its mail: one that
finished a brief and sits at an empty prompt will not see mail until something
wakes it. So when the window is up and the Deputy's box holds unread mail, `mw
deputy` looks at the pane. If it is idle at an empty input line, `mw deputy`
types the same line the Mayor's notifier types, `New mail for deputy: N
message(s): <ids>. Run bd mail inbox.`, with the half-second pause before Enter that
the notifier uses, prints `nudged the Deputy in window <name>` and exits 0. If
the pane is not idle it types nothing, says why and exits **8**: `the Deputy is
busy in window <name>: a turn is running; the mail waits` (`esc to interrupt` on
screen), `text waits unsent on the input line of the Deputy in window <name>,
and the session has not handed off; the mail waits`, or a note that it is at a
question or menu. A window whose session has handed off and whose pane holds only
unsent text with no turn running is closed and a fresh Deputy started, as for an
idle one. With no unread mail, or a pane or box it cannot read,
it says "already up" as above. A pane stopped at the harness's usage limit (its
"Stop and wait for limit to reset" menu, or its `You've hit your … limit ·
resets …` notice above the input line) is typed nothing, mail or none: before the
reset `mw deputy` says `the Deputy in window <name> is stopped at the usage limit
until <reset>: <the notice>; the mail waits for the reset` and exits **8**; once
the reset has passed it closes the window (`closed the window <name>: its Deputy
was stopped at the usage limit, which reset at <reset>`) and starts a fresh
Deputy. A reset named without a date (`resets 3pm`) is the first such time after
the window opened. See
`features/deputy.feature`, `features/talk_wait.feature`, `features/talk_say.feature`
and `features/talk_model.feature`.

## Waking the Millhand

```sh
bin/mw millhand --wake routine --reason "the mail timer saw a message"
bin/mw millhand --wake review
bin/mw millhand                     # by hand: the Governor is here
```

`mw millhand` brings up this host's Millhand: `mw seat up millhand` with
everything a wake settles already settled, so that a timer has one command to
run. There are two kinds of wake, each on its own model, and a third for when
the Governor is here (`--wake hand|routine|review`, `hand` by default):

| Wake | Model (config key) | Effort |
| --- | --- | --- |
| `hand`, `routine` | `millhand_routine_model`, `sonnet` | high |
| `review` | `millhand_review_model`, `opus` | high |

The models are fuel knobs: set them in the config file (see *What a host is
told*) or with `MW_MILLHAND_ROUTINE_MODEL` and `MW_MILLHAND_REVIEW_MODEL`. Every
wake arms the idle reaper (`--reap-when-idle` of `mw seat up`), so the window
closes itself once the Millhand has handed off. The kickoff is told the kind of
wake and the `--reason` for it, after the newest handoff to boot from. For a
review wake it is also told what `seats/millhand/hosts/<host>/review-since`
holds, when that file exists, and nothing about a mark when it does not. `mw`
only reads the mark: the Millhand moves it in its handoff.

If a window named `millhand-*` is already open, it starts nothing, says so in
one line and leaves with status **5**, so a timer can tell "already up" from a
failure (1):

```
Error: the Millhand is already up in the window millhand-2026-09-19-03: nothing was started
```

See `features/millhand.feature`.

### The routine timer's check: `mw millhand tick`

```sh
bin/mw millhand tick             # what a timer runs every 15 minutes
bin/mw millhand tick --dry-run   # say what it would do, start nothing
```

```
2026-09-19T15:45:00Z quiet
2026-09-19T16:00:00Z woke the Millhand: 1 unread message: "Please look at the queue"; 1 stuck story: "Teach the cat to sit" (mw-x.1)
```

A tick costs no tokens unless something needs the Millhand, so it is safe to
run every 15 minutes for ever. It looks in this order:

1. A window named `millhand-*` already open: it says `already up` and stops,
   unless that Millhand is finished. Finished is the rule `mw seat reap
   --when-idle` closes by: it wrote a handoff after its window opened, and its
   pane is idle at an empty input line on two looks in a row, 30 seconds apart
   (`tick_recheck_seconds` in the config file, or `MW_TICK_RECHECK_SECONDS`; 0 is
   no wait). Then the tick closes the window, adds one line to
   `.millhand-reaper.log` in the vault (`closed by the tick: finished at <handoff
   time>, window left open`), says so in its line (`closed the finished
   Millhand's window …`), and goes on as if no Millhand were up, so the same tick
   may wake a fresh one. This heals a window left open when its reaper died, gave
   up or slept through it. A Millhand whose wake never got going — its pane idle
   on the same two looks and no handoff written since its window opened, as when
   its first turn died on an API error — is restarted: the tick closes the window
   (`closed by the tick: up but idle since <opened>, no handoff` in the reaper
   log) and ends with a wake whatever else there is to wake for, telling the
   fresh Millhand why; its line says `restarted: up but idle since <opened>, no
   handoff`. A window whose input line holds text, or whose pane is working, is
   never closed: `already up`. A look the terminal cannot answer counts as not
   finished. `--dry-run` says `would close` or `would be restarted` and closes
   nothing. A Millhand stopped at the harness's usage limit is neither: until
   the limit resets the tick closes and types nothing and says `already up
   (<window>); the Millhand is stopped at the usage limit until <reset>: <the
   notice>`, since a fresh Millhand would meet the same limit; once it has reset
   the tick restarts it as above (`restarted: stopped at the usage limit, which
   reset at <reset>`).
2. With a `[watch]` table in the config file (see *Watching a host*), it applies
   `mw watch`'s rule to the host it watches. This comes before the sync, because
   a fault of this host's own network is one the sync would only time out on:
   `local-fault` is said in the line, wakes nobody, and the sync is skipped. The
   rest of the tick looks on this host all the same.
3. It runs one `mw sync`. A sync that fails is said in the line, and the tick
   looks on this host all the same.
4. Need is unread mail for `millhand@<host>` or plain `millhand`, a story
   `mw sweep` newly finds stuck on this host (sweep reports each story once), a
   watched host that is `unwell`, `stale` or `down`, or a `doctor.<check>` note
   `mw doctor` has newly written or changed. `ok` and `unreachable-once` are no
   need. The mail is only listed: it stays unread until the Millhand reads it.
5. No need is `quiet`. Need is ONE routine wake, as `mw millhand --wake
   routine` does it, whose reason names the mail subjects and the stuck story
   titles, five of each and then a count, the watch line verbatim: `mw watch
   says: unwell load1,mayor_gone`, and every doctor note, naming the check and
   its text verbatim, with the standing instruction to run `mw doctor <check>`
   by hand, read the log, and report. When the host is `down`, or `unwell` with
   `mayor_gone` among its reasons, the reason ends with the charter's one
   exception: *If the Mayor's process is gone and no handoff is under way you
   may run the one respawn command on the VPS.*

A doctor note is woken for once: the tick remembers, per check, the text of
the note it last woke for, and a note whose text has not changed since is not
woken for again. A fresh one — a new fault, or the same one again after the
check went ok and its note cleared — is.

It prints one dated line and appends it to
`~/.local/state/mw-millhand-tick/log` on this host, which is cut to its last
500 lines; nothing else it keeps grows. It leaves with 0 for everything but a
fault of its own: a wake that could not be started, or mail, stuck stories,
doctor notes or a watch that could not be looked at when nothing else called
for a wake (that is not `quiet`). `--dry-run` starts nothing and writes no log
line, and it runs neither the sweep, the watch nor the doctor note look-up,
because each records what it finds (a sweep the stories it calls stuck, a
watch its first failed check, the tick its own memory of a doctor note woken
for) and would leave nobody to wake for it. With no `[watch]` table the tick
does not consult `mw watch`.
See `features/millhand_tick.feature`.

### Waking the Millhand by timer

Two `systemd --user` timers in `contrib/systemd/` wake this host's Millhand, and
each needs the same `~/.config/mw/dispatch.env` as the dispatch timer (see
*Running a host on a timer*) so that `mw` is found:

| Timer | Runs | When |
| --- | --- | --- |
| `mw-millhand-tick.timer` | `mw millhand tick` (`mw-millhand-tick.service`) | at 7, 22, 37 and 52 minutes past every hour; no catch-up |
| `mw-millhand-review.timer` | `mw millhand --wake review --reason timer` (`mw-millhand-review.service`) | 07:30 and 19:30, local time; catches up |

**The tick** is the routine timer above: it costs no tokens unless the mail, the
sweep or the watch calls for a wake. Its minutes are off the dispatch timer's
and the health timer's, so the three do not start together. `Persistent=false`,
as for those: a host that was asleep does not run the ticks it missed.

**The review** always wakes the Millhand, on the review model, and spends that
fuel twice a day. `Persistent=true`: a review missed while the Laptop slept runs
once when it wakes, not once for every one missed. If a Millhand is already up,
`mw millhand` leaves with status 5; the unit has `SuccessExitStatus=5`, since
"already up" is a wait and not a failure. Both services have `KillMode=process`,
so the wake they start outlives the command that started it.

**The cadence is a fuel knob.** Change it with a drop-in, never by editing the
shipped unit; a change to the copy in `contrib/systemd/` is a change for every
host, and `scripts/check-timer-units.sh` fails on it. To wake the review once a
day:

```sh
systemctl --user edit mw-millhand-review.timer
```

```
[Timer]
OnCalendar=
OnCalendar=*-*-* 07:30
```

The empty `OnCalendar=` clears the shipped times first. The same works for the
tick's timer.

**Install**, once per host: `sh scripts/install-units.sh --enable
mw-millhand-tick mw-millhand-review` (see *Running a host on a timer*); nothing
here needs `sudo`. Name one and not the other if that is what the host wants.
`systemctl --user list-timers` says which are armed and when each next runs.

**Undo it**:

```sh
systemctl --user disable --now mw-millhand-tick.timer mw-millhand-review.timer
```

That stops any further wake at once and leaves a Millhand already up alone: it
is a tmux window, not the unit's to kill. Remove the four files from
`~/.config/systemd/user/` and run `systemctl --user daemon-reload` to take the
units away altogether.

**Lingering.** A user timer runs only while your user manager does, which is
while you are logged in, unless `loginctl enable-linger <you>` has been run
(`loginctl show-user $USER -p Linger` says which). Without it these timers do
not fire on a host nobody is logged into. That command needs root, and this rig
never runs it for you.

Each unit's own output is in the journal: `journalctl --user -u
mw-millhand-tick` and `-u mw-millhand-review`. `scripts/check-timer-units.sh` (in
`make lint`) verifies the four units with `systemd-analyze` and starts nothing.

## Watching a host from one that can lose its network

```sh
bin/mw watch
```

`mw watch` is for a host that sometimes loses its own network (the Laptop) and
so has to tell a fault of its own from a fault of the host it watches (the VPS).
It prints **one line**, appends the same line, dated, to
`~/.local/state/mw-watch/log`, and reads and writes nothing else but the state it
keeps in that directory. It takes no arguments and is run on a timer.

The watched host is named by a `[watch]` table in the config file:

```toml
[watch]
ssh     = "vps"                       # the name ssh knows it by
host    = "vps"                       # its name in beads
outside = ["https://one.example", "https://two.example"]
blog    = "https://blog.example.com"  # optional
```

The rule has three cases:

1. **Neither outside place answers**: `local-fault`. Nobody is woken and what
   `mw watch` remembers is left as it was.
2. **An outside place answers and ssh answers**: it reads the host's health line
   (see *A host's health line*) with exactly `cat ~/.mw-health`, `BatchMode` and a
   10 second timeout. The text is opaque but for its leading UTC timestamp and its
   trailing verdict: `ok`, `unwell <reasons>`, or `stale` when the timestamp is
   older than 40 minutes, is not a time, or there is no line. Whatever ssh
   answers, the count of failed checks (case 3) is forgotten.
3. **An outside place answers but ssh fails**: it looks for signs of life, the blog
   answering over HTTPS and the host's `last_sync` note in the local beads (the
   one `mw status` reads for OTHER HOSTS) fresher than 30 minutes. The first such
   check says `unreachable-once signs=<blog,sync,none>` and is remembered; the
   host is `down signs=<...>` only when a second failed check comes 3 minutes or
   more after the first.

| Line | Leaves with |
| --- | --- |
| `local-fault`, `ok`, `unreachable-once signs=...`, `nothing to watch` | 0 |
| `unwell <reasons>`, `stale`, `down signs=...` | 6 |

**6** means a wake is called for; 1 is still a failure, such as an unwritable
state directory. With no `[watch]` table the line is `nothing to watch`. A table
that does not say `ssh`, `host` and `outside` is refused. The memory (the time of
the first failed check) is `memory` beside the log. See `features/watch.feature`.

## mw host sweep

`mw host sweep` frees a host's disk of what no live story can need: the worktree
and branch of a closed story, caches of a closed story's kept worktree, landing
directories a close-out could not take away, runs of the vault over 14 days old
and `beads-*-aside-*` directories over 7. It never touches a worktree with an
uncommitted change, a branch with a commit that is neither on main nor pushed, a
story that is not closed, or a directory a process is running in. `--dry-run`
lists each path with its size and the reason and changes nothing. The timer
(`sh scripts/install-units.sh --boost --enable`, the set every host runs) runs it daily and at
boot; its first run on a host only lists, and `mw doctor host-upkeep` says when it has not run. `docs/host-sweep.md` is the table.

## mw host tidy

`mw host tidy go-cache` deletes the files of Go's build cache (`GOCACHE`, else
`~/.cache/go-build`) not used for over a day. Go keeps them 5 days and a host's
Builders write about 16 GB a day, so the cache settled near 110 GB. It touches
only the files Go makes there, and Go rebuilds what it needs. `--dry-run` says
what it would delete. The timer (`sh scripts/install-units.sh --enable
mw-host-tidy`) runs it daily and at boot; `mw doctor go-cache-size` names a host
whose cache is over 30 GB and cures it the same way. `mw host tidy tmp` does the
same for `/tmp` (Node's compile cache, Playwright's transform cache, and the
`Test*` directories a killed Go test leaves, each untouched for over a day, owned
by the user; `--dir`, `--dry-run`); the same timer runs it, and `mw doctor
tmp-size` names a host whose `/tmp` is over 20 GB. `docs/host-tidy.md` is the
table, and lists the other caches that only grow.

## mw doctor

```sh
bin/mw doctor              # every check
bin/mw doctor daemon-reload
bin/mw doctor --dry-run
```

`mw doctor` cures this host's known faults offline and without AI: a table of
checks, each the same shape — a **probe** that only reads and reports ok,
faulty (with a reason) or cannot-tell; a **cure** run only when the probe says
faulty and the **damper** allows it (a minimum wait between two cures and a cap
on how many one fault episode may spend before it gives up and waits for a
person); and a **way back**, printed by `--dry-run` and written to the log
beside every cure. An episode ends, and the count resets, the next time the
probe says ok. With no check named it works the whole table; named
(`mw doctor daemon-reload`), only that one.

Every run appends one dated line per check to `~/.local/state/mw-doctor/log`:
`<time> <check> <ok|cannot-tell|cured|damped|cure-failed> <reason>`, the way
back beside every cure. `--dry-run` prints what a faulty check would do and
changes nothing: no cure runs, no state is written, no log line is appended.
It leaves with 0 when every check is ok or cured, and 6 when any check is left
faulty and uncured (damped, or its cure failed), so a timer's journal shows it.

`mw doctor` never calls AI, sends mail or raises a push notice itself: a
check that cannot tell, or is cure-failed a second time in its episode, or is
damped because its episode hit the cap, gets a beads note of its own,
`doctor.<check>`, holding the time, the verdict, the reason and its last 3
log lines; a check back to ok has its note cleared. `mw millhand tick` is
what wakes the Millhand for one, once per note, telling it to run `mw doctor
<check>` by hand and read the log. The doctor may be offline when it tries to
write or clear a note: that failure is logged as `note-failed` and changes
nothing else; the next run retries.

The `[doctor]` table of the config file says which units **daemon-reload**
asks about, which hosts **wifi** and **tunnel** try to reach, where its
powershell.exe sign is, what unit and command **tunnel** restarts and runs,
what hub and unit **wg** dials and restarts, and where state is kept:

```toml
[doctor]
units          = ["mw-dispatch.service", "mw-millhand-tick.service", "mw-millhand-review.service", "mw-doctor.service"]
state_dir      = "/root/.local/state/mw-doctor"   # default: ~/.local/state/mw-doctor
reach          = ["api.anthropic.com:443", "github.com:443"]
powershell     = "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe"
tunnel_unit    = "reverse-tunnel.service"         # default; the unit tunnel restarts
tunnel_host    = "vps"                            # default: the [watch] table's host
tunnel_probe   = "ss -ltn sport = :2222"          # default; run over ssh on tunnel_host
doctor_wg_hub  = "10.88.0.1:22"                   # default; the hub's ssh host:port, dialed over wg0
doctor_wg_unit = "wg-quick@wg0"                   # default; the unit wg restarts
tmp_leftovers_budget_bytes = 200000000            # default (200 MB); tmp-leftovers' budget for dead leftovers
go_build_budget_bytes      = 2000000000           # default (2 GB); tmp-leftovers' own budget for ~/.cache/go-build
root_disk_budget_bytes     = 0                    # per host, set at install; default 0 = inert off WSL, a doctor warning on WSL; else the Windows drive's free bytes when the WSL vhdx was put there
root_disk_margin_bytes     = 10000000000          # default (10 GB); headroom kept under that budget
system_drive_margin_bytes  = 15000000000          # default (15 GB); free space a WSL host's system drive (C:) must keep, or windows-state is faulty
battery_low_percent        = 25                   # default; battery alarms on a fall to this, discharging
battery_critical_percent   = 10                   # default; and again on a fall to this
```

**daemon-reload** asks `systemctl --user show <unit> -p NeedDaemonReload` for
every unit and is faulty when any says yes; its cure is `systemctl --user
daemon-reload`, its damper 10 minutes with a cap of 3, and its way back "none
needed: daemon-reload is idempotent" (running it again, by hand or later, costs
nothing). A unit systemd has never loaded reads cannot-tell, not faulty.

**wifi** cures the fault behind mw-6ww.9: Wi-Fi stayed associated while DNS
and every TCP connection from WSL failed for six hours, cured in 30 seconds by
a manual Wi-Fi reconnect. Its probe resolves and TCP-connects (5 s each) to
`reach`'s hosts, ok if any answers; unreachable is only faulty once this
check's own record of when it first looked down is 5 minutes old or more —
before that it logs "faulty (waiting 5m)" and cures nothing, so one blip does
not bounce the network. Its cure reads the associated network's name (its
SSID) with `netsh wlan show interfaces`, refusing (joining nothing) if the
interface is not associated with one; then `netsh wlan disconnect`, a 3 s
settle, `netsh wlan connect name=<ssid>` — the same network, never another —
and up to 20 s giving the rejoin a chance before it returns. Its damper is 30
minutes with a cap of 3 per outage, and its way back is that same `netsh wlan
connect name=<ssid>` command, read fresh so it names whatever network is
actually associated. `powershell` is not run; its presence is only this
check's sign that the host is Windows-backed at all — absent, the check reads
cannot-tell, inert, on every run.

**tunnel** cures the fault behind the Laptop's reverse ssh tunnel to the VPS
staying dead after standby while its timer said SUCCESS: it runs one `ssh -o
BatchMode=yes -o ConnectTimeout=10 <tunnel_host> <tunnel_probe>`, faulty when
the listener it prints is absent, ok when present, and cannot-tell when ssh
itself fails to get through — the VPS being unreachable is `mw watch`'s
concern, not this check's. When the internet itself looks down (checked the
same way **wifi** does, over `reach`) that is cannot-tell too, so a dead
internet is never blamed on the tunnel. Its cure is `systemctl --user
restart <tunnel_unit>`, a 15 s settle, then a re-probe; its damper is 15
minutes with a cap of 3, and its way back is `systemctl --user stop
<tunnel_unit>`. It never touches the VPS beyond that one read-only ssh call,
never edits the unit, and never uses sudo.

**wg** cures this host's wg-quick@wg0 unit going down while the hub stays
reachable no other way: it TCP-dials `doctor_wg_hub`'s ssh port over wg0, no
root, ok when it answers, faulty once it has looked unreachable for 3 minutes
straight. It is cannot-tell, not faulty, when the internet itself looks down
(checked the same way **wifi** and **tunnel** do), when this host has no wg0
interface at all, or when wg0's own address is the hub's — this host being
the hub itself, with nothing to restart. Its cure is `sudo -n systemctl
restart <doctor_wg_unit>`, a 15 s settle, then a re-probe; a `sudo -n` that
needs a password fails naming the sudoers line this host lacks, rather than a
bare exec error. Its damper is 15 minutes with a cap of 3, and its way back
(never run by the check) is `sudo systemctl stop <doctor_wg_unit>`. It never
edits the unit or the wireguard config, and never runs anything elevated
beyond that one restart.

**timers** cures a factory timer left stopped by the rig's own machinery
(a hand `systemctl --user stop`, a reinstall that missed its timer, a
daemon-reload that dropped one) and so gone silent, watching nobody: for each
`units` entry whose matching `<name>.timer` is enabled here at all (a timer
not installed on this host is skipped, not faulted) but not active, its cure
is `systemctl --user start <timer>`, its damper 30 minutes with a cap of 3,
and its way back `systemctl --user stop <timer>` for exactly the timers the
cure started.

**beads-server** is for a host whose `bd` talks to a Dolt server: a `shared` host
(the Laptop on a boost) reaching the desktop's database, and the home
(`backup`) reaching its own `dolt-beads` server. It is one TCP dial, with a 3 s
timeout, of `BEADS_DOLT_SERVER_HOST` on `BEADS_DOLT_SERVER_PORT` (3307 when
unset) as `mw doctor`'s own environment has them, from `dispatch.env`. It is
faulty when the server does not answer — on the home the reason says it is this
host's own `dolt-beads` and to check `systemctl --user status dolt-beads` — and
there is no cure from here (starting the unit is for a person to ask for), so,
as with **beads-size**, the second faulty run writes the note that wakes the
Millhand; **wg** is the check that restarts a shared host's end of the link. A
`remote` host, and a `backup` host with no `BEADS_DOLT_SERVER_HOST` in that
environment (beads still embedded), read ok, saying why there is nothing to
reach; a `shared` host with none reads cannot-tell. `mw-doctor.service` reads
`dispatch.env` and not `beads.env`, so on the home `dispatch.env` must also carry
`BEADS_DOLT_SERVER_HOST` (and `BEADS_DOLT_SERVER_PORT` when it is not 3307), as
the Laptop's does: otherwise the check reads ok and never dials.

**beads-size** watches `.beads` against the same budget `mw status`'s
BEADS line warns on, 1.5 GB unless `beads_budget_bytes` (or `MW_BEADS_BUDGET_BYTES`)
says otherwise; past it there is no cure — repacking would delete packs
— so it only ever writes the check's own `doctor.beads-size` note for the
Millhand to look at. On the host that serves beads its way back names the cure
that does exist: the daily collection's squash of the beads history, and whether
`sync.beads_squash` has it on. No GC, full or not, frees a store whose history is
all kept (mw-gq6.615); a sync whose collection or squash fails says so on its line.

**beads-churn** is for the host that runs the beads server (its `BEADS_DOLT_SERVER_HOST`
is a loopback address): each run reads the server's own count of connections it has
answered (`bd sql "show global status like 'Connections'"`) and judges the rate since
the run before, faulty past 300 a minute (`[doctor] beads_churn_per_minute`). A quiet
factory answers well under 60 and a busy host 200-280; the fault names the five
commands whose children were most of the `bd` processes it sampled for ten seconds
(`mw dispatch 66, mw postern bead 24, ...`), or says there is no single client
(mw-gq6.825). The follower, when it started a `bd` for every read of the beads' head, brought the home
to 514 a minute and Dolt to 1.6 cores all day (mw-gq6.596). The first run, one after
a restart of the server and one more than an hour after the last only take a sample.
Its cure changes nothing — a client that opens a connection per call is found with
`ss -tnp` on the server's port and changed — but waits about 35 seconds and takes the
rate again: a burst that has passed by then is logged `cured`, not `cure-failed`
(mw-gq6.1513), and a rate still over the limit fails the cure with the clients named,
so the second faulty run writes the note.

**beads-stores** looks only at the vault's files: faulty when `.beads/dolt` and
`.beads/embeddeddolt` both exist, which is what a `bd` run without
`BEADS_DOLT_*` leaves beside a server-mode database. The reason names the
stray path; there is no cure — a person checks it is empty, removes it, and
sources `~/.config/mw/beads.env` — so the second faulty run writes the note.
mw's own `bd` runner now refuses a vault holding `.beads/dolt` while
`BEADS_DOLT_SERVER_HOST` is empty.

**beads-batch** and **beads-flush** are for bd's batch auto-commit (the section
on the desktop, above) and read ok while the vault's `.beads/config.yaml` does not say
`dolt.auto-commit: batch`. With it on, **beads-batch** is faulty on a host whose
`bd config get dolt.auto-commit` says anything else (a vault not yet pulled, a
`BD_DOLT_AUTO_COMMIT` in its environment), and **beads-flush** is faulty, on the home
only, when the follower's last flush failed, is over 30 minutes old, or was never
made. Neither has a cure, so the second faulty run writes the note that wakes the
Millhand; the flush job tries again every 15 minutes by itself.

**postern-transcribe** watches, on the home host only, that a voice note the
Governor sends can be heard: it is faulty when `postern_transcribe_cmd` is unset,
when its program is not an executable, or — for `contrib/postern-transcribe` —
when `ffmpeg`, the whisper CLI or the model file is missing, and the reason names
which. There is no cure: installing them is host work. Without a transcriber
`mw postern inbox` says "voice note, not transcribed: postern_transcribe_cmd is
not set" on the line it prints and in the bead comment. `mw doctor postern-transcribe
--dry-run` shows it.

**rig-tests** watches, on a host that is not the home, that the config file says
what each rig's tests are: it is faulty naming every rig of `[rigs]` (but
millwright, whose tests are `make test`) with no `[tests]` line, because `mw next`
gates such a rig with `make test`, which a rig with no Makefile refuses (cloud1
refused a lampas story that way, mw-gq6.453). Its cure is the person's command:
for each such rig the vault's `hosts/boost-config.toml` has a `[tests]` line for, it
runs `mw config set tests.<rig> '<that line>'` (with `mw config set`'s backup of the
config); a rig that file does not name has no cure, and the error names it
(mw-gq6.1254). `contrib/boost-bootstrap.sh` does the same when it makes the config.

**rig-kinds** warns (cannot-tell, never faulty) naming every rig of the vault's
`rigs/` list that has no kinds in the common-errors register's `kinds.toml`: a class
is checked in no such rig, and `mw errors add` for a find in it needs `--kinds` by hand
(mw-gq6.751). There is no cure: `mw errors kinds <rig> <kind>...` gives the rig its kinds.

**rig-origins** is faulty when the rig checkouts of this host (`[rigs]`) do not all reach
their `origin` the same way: it names each rig whose scheme is not the one most of the
rigs use (a `git@github.com:` origin among `https` ones has no access on a host that has
only the token, mw-gq6.746), with the `git -C <checkout> remote set-url origin <https url>`
that mends it, or every scheme when none holds a majority. A rig with no origin is left
out. There is no cure: a person sets the origin. `contrib/boost-bootstrap.sh` clones a
rig named by an ssh url from its https url, so a box it makes starts right.

**kit-lag** warns (cannot-tell, never faulty) when a rig of `[rigs]` pins a kit (a
`github:<owner>/<name>-kit#<sha>` dependency in its `package.json`) at a commit behind the
head of the kit's checkout, which it looks for as a directory of the kit's name beside the
rig's. It says one `<rig>: <kit> <n> behind` for each, as `postern: voice-kit 78 behind`
(mw-6ww.175.13). A kit with no checkout on the host, or a pin the checkout does not hold,
is left out. There is no cure: a person moves the pin. The tests are `TestKitLag*` in
`infrastructure/doctor/kitlag_test.go`.

**stale-landings** looks in the home directory and beside each rig for every
`.mw-landing-<id>` directory older than 24 hours: a landing is made and taken away
inside one close-out, so one that old was left behind. One that is clean, whose
every commit not on the rig's main is a merge that adds nothing of its own (`git
show --remerge-diff` prints nothing: the throwaway merge a close-out tests), and
with no process running in it (by working directory) holds nothing the rig does
not, so the check is faulty and its cure runs `git worktree remove` (no force)
and `git worktree prune`, naming each removed path in the report and the log, and
a removed merge's parents (mw-gq6.882, mw-gq6.2150). An untracked link into the
same path of the rig's own checkout, as a generator's run is lent, is not a
change: the cure takes the link itself away first. Any other — uncommitted
changes, a commit not on main, a merge holding changes of its own, a process in
it, or git unable to read it — is left in place:
the check is cannot-tell, said once for the same set, naming each with its id, path
and why it was left, and a person removes one with `git worktree remove --force
<path>` in its rig, then `git worktree prune`. (A landing now removes its own
directory even when git has lost its record of it or the close-out was cancelled.)

**stray-previews** looks for a preview server (`vite preview`, `npm run preview`) a
Builder's gate or spec run left behind (Playwright's web server, started from the
story's worktree; the session ended with it running, its parent gone to init). It
names, by pid, port and story, each one whose working directory is inside a
`.mw-worktrees` directory beside a rig and whose worktree is deleted or whose story
is closed; the check is then faulty and its cure stops exactly those pids (SIGTERM,
then SIGKILL after three seconds), idempotently. A preview of an open story, or one
outside the worktree directories (postern's, the Governor's own), is never named and
never touched; a story the tracker cannot be asked about is left alone and said so
(cannot-tell). Without it such a server holds its port until a later gate that hashes
to the same port refuses to start (mw-i80dx.12).

**builder-burn** names a Builder's (or a batch fixer's) tree of processes that keeps
more of them running than the host has cores, look after look for over 10 minutes: a
tree is a process working in a story's worktree or a landing and everything that
descends from it, and its load is the count of those in state R, which the load average
counts. A batch's fixer ran forty busy loops of its own for 40 minutes on the 20-core
home, load 55 to 65, and the Millhand found it (mw-gq6.1529). The cure mails the
Mayor, one mail an hour while it lasts, and stops nothing (a look more than 30 minutes
after the one before starts the 10 minutes again). The Builder's way to make load is
`contrib/mw-under-load`, which every session's prompt names with its numbers.

**go-cache-size** names a host whose Go build cache (`GOCACHE`, else
`~/.cache/go-build`) is over 30 GB: the Builders of a host write about 16 GB of it a
day and Go keeps an entry 5 days. The cure is `mw host tidy go-cache`: it deletes the
cache's files not used for over a day, which Go rebuilds (mw-gq6.1537). The daily
`mw-host-tidy.timer` keeps it down.

**tmp-size** names a host whose `/tmp` (the system temp) holds over 20 GB of the
user's files: the Laptop's reached 254 GB from Node's compile cache, Playwright's
transform cache and the directories of Go tests killed before they cleaned up. The
cure is `mw host tidy tmp`, which deletes what has not been touched for a day
(mw-d40q096).

**tmp-leftovers** cures the fault behind the VPS reaching 94% disk on
2026-09-25 from the factory's own dead leftovers: a killed bd's dolt spool
files (`/tmp/nbs-spool-*`), `/tmp/bd`, and a stale Claude Code session
directory (`/tmp/claude-0/<session>`). "Dead" is read the way `fuser` or
`lsof +D` would answer it — no process on this host has the path open, read
by hand over `/proc` so no external program has to be on PATH — never a path
this check does not know about, and never one that is live. Faulty once
their total is past `tmp_leftovers_budget_bytes`, its cure is a plain
`os.RemoveAll` on exactly the dead ones found; its damper is 5 minutes with a
cap of 3, and its way back is "none: nothing to restore" — everything it
removes had no live owner. `~/.cache/go-build` is checked against its own
budget, `go_build_budget_bytes` (2 GB: several Builders keep it at several
hundred MB in normal work), and cleared with `go clean -cache`, a
rebuildable cache, rather than deleted by hand; it is never folded into the
leftovers' own total. A go-build cache past budget with a file open under it, or a `go`,
`gotestsum`, `compile`, `link` or `vet` process running, is a live build or
test rather than a leftover: Probe reports it ok instead of faulty, and Cure
leaves it for a later tick rather than clearing it out from underneath.
Faulty again inside the 5-minute wait after a cure that worked (the cache
regrows fast under several Builders' `go test`) is logged as `damped` but
leaves with 0 and wakes nobody. A cure that freed something ends the fault's
episode, so a cache regrown by normal builds is cured again once the wait
has passed, however often, and never spends the cap; a cure that failed, or
freed nothing (go clean losing every race to a live build), is counted, and
the cap of 3 being spent, or a failed cure, still leaves with the fault
status.

**root-disk-budget** watches the desktop's WSL root against the Windows
drive that holds its `ext4.vhdx`. The vhdx is sparse: it grows as ext4
allocates blocks and never shrinks by itself, and when that drive is full
WSL's root goes read-only (the desktop was down about two hours on
2026-10-03). WSL there is sealed from Windows, so the doctor cannot read the
drive's free space; the nearest read-only signal from inside is the root's
used bytes (`statfs` of `/`), a lower bound of the vhdx's size, since files
deleted inside WSL do not shrink the vhdx and compaction is a hands step.
`root_disk_budget_bytes` is the drive's free space at the time the vhdx was
placed there; the check is faulty once used bytes pass that budget less
`root_disk_margin_bytes`. The budget is per host and is set at install,
in that host's own `[doctor]`: the desktop's is its drive's free bytes when the
vhdx was put there. With the budget at 0, the default, a host that is not WSL
(its `/proc/version` names no Microsoft kernel) has no vhdx to watch, and the
check is inert: it says ok, "n/a: no root_disk_budget_bytes set", and writes
nothing. A WSL host with no budget is not inert: the check says cannot-tell,
which the doctor shows as a warning, naming the key to set, because the
desktop's guard sat unset for a month and its drive filled (WSL would not
start). The used bytes it reads are a lower bound of the vhdx, which never
shrinks, so a budget is best set with a wide `root_disk_margin_bytes`. It changes
nothing on the host: its cure is one note to the Mayor naming the figures and
the hands step (free space on that drive, compact the vhdx with
`Optimize-VHD`, or move it); its damper is 6 hours with no cap, so the Mayor
hears again no more often than that, and its way back is "set
`root_disk_budget_bytes = 0` in `[doctor]`". The check stays faulty until the
budget is raised or the drive has room.

**wsl-trim** is the check that a WSL host trims its disk (mw-gq6.1020; see *WSL host
upkeep*). On a host whose `systemd-detect-virt` says `wsl`, it asks `systemctl show
fstrim.timer` when the timer last triggered: faulty when it never did or did over 8 days
ago, naming `mw host trim-setup` and saying so when the two drop-ins are not installed
(mw-gq6.1429); cannot-tell when the timer has no unit file; inert
(`n/a`) on a host that is not WSL. It changes nothing on the host, since the cure needs
root: its cure is one note to the Mayor, its damper is 24 hours with no cap, and its way
back says how to undo the step it names. The root-disk-budget check above reads ext4
used bytes, which trimming does not change, so it cannot see this.

Both are standing alarms, not one-off ones (mw-gq6.1429): a host's doctor leaves its
verdict faulty on the tick that writes the note as on every other tick (the note-only
cure leaves the fault standing), and `mw status` DAMPERS goes on naming `wsl-trim` and
`wsl-drive-free` from a host's report when that report is over a day old, saying how
old, since the host that has not been visited is the one whose doctor stopped
reporting. The alarm goes when a report says the install is there. Test: `go test
./infrastructure/doctor -run TestAWSLHost` and `go test ./application -run
TestDampersNamesAWSLHostMissingAnInstall`.

**boost-fit** is the home's check that each Boost is fit (mw-6ww.185.9): the desktop was
retired on 2026-11-11 and brought back by hand, and its doctor timer, its trim, its Windows task, its
tidy timer and an up-to-date mw were lost on the way with no alarm that named them. On the home it
asks every host of `[hands_hosts]` that is not this host, not in `retired_hosts` and not a cloud
box, over ssh (`<prefix> -o BatchMode=yes -o ConnectTimeout=10 mw host fit --json`, the form
**boost-reach** uses), at most once an hour; between asks it says again what it last found. It is
faulty with one line for each host that is not fit, `<host> is not fit, N gaps: <gap> (cure: ...); ...`,
and `mw status` names it under DAMPERS. A cure is a command the Mayor may run, or `his hands` and
which paste. An mw behind main is named only when two readings an hour apart find that host
behind at the same mw commit: the first says nothing, since every landing leaves a Boost behind
until it has installed the new mw, and a commit that moved between the two is a host updating
itself (mw-gq6.2206). Every other gap is named on the first reading, as is an mw-commit gap whose
report names no commit. A host that does not answer ssh (or whose ask was cut by the time limit)
is **boost-reach**'s to say: boost-fit keeps what that host's last answered reading found, the
line and the held commit, and is silent for one that had none; a host no longer asked loses both.
A host whose mw has no `host fit` (exit 1, not ssh's 255) is itself a gap, mw behind main,
with `git pull --ff-only` and `make build` as the cure. The check adds no fix of its own: its
cure is one note to the Mayor, and the fault stands after it. On a Boost it is ok, `asked by the
home`, and where there is no Boost to ask it is ok. `mw host fit [--json]` is what each Boost
answers, and it changes nothing: one line an item, `ok` or `GAP` with the cure, for mw's commit
against `origin/main` of its own checkout (behind by N); each unit of the Boost set
(`mw-dispatch`, `mw-doctor`, `mw-host-sweep`, `mw-host-tidy`: its timer enabled or not, and its
last run); the age of the newest doctor verdict (a gap over 1 hour); tracked files of the rig
checkout and the vault that are empty on disk though the commit holds content (a file committed
empty is left alone); the beads env file there (its name only, never its contents); on WSL,
windows-state's age and faults, fstrim's last run (a gap over 8 days) and, once D5 lands,
wsl-disk-fits; on a host whose give-way marker stands, the Windows half's last renew (a gap over
10 minutes; its cure is Windows' memory, not the paste, when the last windows-state says the
give way tick task was stopped before it ended or had under 1 GB of memory free,
mw-gq6.2307); and the cap, `builder_jobs`, memory and swap totals. Tests: `go test ./application
-run HostFit`, `go test ./infrastructure/doctor -run BoostFit`, `go test ./cmd/mw -run HostFit`.

**mayor-gone** respawns the Mayor when the window its own vault-local
`.mayor-acting` names is gone, or is open but its pane holds nothing but a
bare shell — the same reading of `.mayor-acting`
`contrib/health/mw-health.sh` keeps for its own `mayor=gone` line. Its probe
is cannot-tell, naming which, when `.mayor-acting` is absent (a host the
Mayor does not sit on) or the vault's `bin/mayor-up` is missing or not
executable — it never invents its own way to bring a Mayor up. Its cure is
always that script, `MW_DOCTOR=1 <vault>/bin/mayor-up`, given 120 s: it
brings up the tmux server if that is what is missing, then respawns from the
newest handoff with a note that its predecessor is gone. Its damper is 30
minutes with a cap of 2 per episode, and its way back, once a cure has run,
is `tmux kill-window -t '<window id mayor-up started>'` — before that, dry
run or damped, it is the mayor-up line itself, there being no window id yet
to know a kill from. `mw doctor mayor-gone` is the recovery by hand;
`--dry-run` prints the line it would run and changes nothing.

**battery** is the warning the home never got before it slept on a flat
battery (2026-10-01, 17:54-18:09Z; mw-gq6.206). It reads the first
`/sys/class/power_supply/BAT*`: faulty only while the status is `Discharging`
and the capacity is at or under `battery_low_percent`, and then only once per
fall below each line, the low one and then `battery_critical_percent`. Its cure
is the alarm itself, in the emergency lane of the event log (`mw events emit
--emergency`) — "Laptop battery 24%, discharging: plug it in or it sleeps" — so
the Governor's phone buzzes within one 5-minute doctor run. What it has alarmed
at is forgotten when the battery next charges or rises above the low line; an
alarm that could not be written is tried again, 3 times at most. Charging, Full,
and a host with no battery are ok. It changes nothing on the host.

**mayor-stale** is the Mayor's heartbeat. A held Mayor's pane is redrawn
while a turn runs (an elapsed clock beside "esc to interrupt"), so the check
keeps a hash of `tmux capture-pane` in its own state and faults once the pane
of the window `.mayor-acting` names has stood unchanged for
`mayor_stale_minutes` (the `[doctor]` table; default 15, checked every 5
minutes by the timer) while it shows "esc to interrupt" (a frozen turn) or
text on the input line (a nudge nobody took). A Mayor waiting at an empty
`❯` prompt redraws nothing and is alive however long it stands. A
seat not held — no `.mayor-acting`, a host that is not home, a window gone or
holding only a bare shell — says ok; the last two are `mayor-gone`'s to
judge. A fresh beat (the pane changes) clears it and starts the count again.
Its cure closes the stale window, runs the vault's `bin/mayor-up` (up to
three tries, as the old Mayor's process may take a moment to go) and sends
one `alarm`-class Postern push naming the window, the minutes and the new
window, or that no Mayor could be started. A pane showing the harness's
"Do you want to proceed?" or "requires confirmation" (three refusals in a row
by the auto-mode classifier park a Mayor there) is a Mayor waiting on a person,
not a dead one: the window is left alone and one alarm carries the prompt line
and its numbered choices, not sent again while that prompt stays. The cure line
says what was done — "left the Mayor's window alone" — and "would ..." is
printed only by `--dry-run`.
Damper: 30 minutes, cap 1 per episode, so one respawn and one alarm to a
stall. Its way back is `tmux kill-window -t '<window id mayor-up started>'`.
`mw doctor mayor-stale` runs it by hand; `--dry-run` reports a stale seat
and changes nothing but its own record of the pane.

**mayor-stuck** finds a Mayor that holds the seat but cannot get an answer:
the network under it changed (on 2026-10-06 the Laptop left the phone tether
and the proxy the Mayor was started behind, an ssh tunnel, closed), so every
reply is an "API Error" while the process lives and the pane redraws, which
`mayor-gone` and `mayor-stale` both call fine. It reads the Mayor's transcript
(the Transcripts port, as `mw seat context` does) and faults when the last 10
minutes hold at least one harness reply and every one was an API Error; a
single reply that worked, or no reply, is ok. A seat not held says ok, as for
`mayor-stale`. Its cure first drops each of `HTTPS_PROXY`, `HTTP_PROXY`,
`ALL_PROXY` and their lowercase forms whose host and port refuse a TCP connect
from the environment `bin/mayor-up` runs in and from the tmux server's global
environment (`tmux set-environment -g -u`), keeping a proxy that answers;
then closes the Mayor's window and runs `bin/mayor-up`, which starts a
successor from the newest handoff with no handover; then sends one alarm, on
the emergency lane, naming the window it started and any proxy it dropped. The
Governor is told once to an episode: damper 30 minutes, cap 1, and the alarm is
cleared by a normal-lane event once the Mayor answers again. Its way back is
`tmux kill-window -t '<window id mayor-up started>'`. It reads the Mayor's pane
too: a Mayor parked on the harness's usage-limit menu ("Stop and wait" /
"Switch to usage credits") or its "You've hit your weekly limit" notice writes
no reply at all, so the transcript cannot see it (on 2026-10-15 one sat there
2h12m). A pane on the limit for 10 minutes faults as `stopped at the usage
limit`; the cure leaves the window alone, as a successor would meet the same
limit, and pages the Governor once for the window that the factory is stopped,
with the limit and its menu. Paged, the check is ok until the limit resets; a
Mayor still on the limit after its reset faults as `still stopped at the usage
limit, which reset at <time>`, and the cure closes its window and starts a
successor, as for API Errors. `mayor-stale` leaves such a pane to it. `mw doctor
mayor-stuck` runs it by hand; `--dry-run` names the finding and changes nothing.

**postern-channel** faults the home host, and only it, when its config does not
send the Mayor's postern messages directly: `postern_channel` reads chain
(the default, when `~/.config/mw/config.toml` lacks the key) rather than
direct, or `MW_POSTERN_CHANNEL` says so. Every send is then a chain
transaction, and past WhatsOnChain's newest-100 history cap the Mayor is locked
out. Its cure is the one command a person would run, `mw config set postern_channel
direct`: a dated backup of the config first, then that one key, every other
byte kept; the way back is the backup. (An `MW_POSTERN_CHANNEL` that says chain
still wins over the file, and the check stays faulty.) A host the vault's home
file says is not home reads ok.

**formulas** watches that the vault's `.beads/formulas` match the factory
checkout's `formulas/`, on the home. A difference seen once is only remembered
(the self-update installs it); it faults when the vault is still out of step
once the checkout has moved to another commit, that is after more than one
self-update, and names the formula files. It has no cure; a person looks at why
the install did not run (`docs/formulas.md`).

**age-key** watches the age key that opens the vault's `secrets.enc.yaml`
(`~/.config/mw/age.key`, see *Keeping the factory's tokens*). On the home it
faults when the key is missing, while the vault keeps secrets (a `.sops.yaml`
or `secrets.enc.yaml`; with neither it reads ok, n/a), and when it is not a
plain file of mode 600. On any host the vault's home file says is not home it
faults when a key is there at all: the key lives on the home only. It has no
cure — the doctor never makes, moves or deletes a key — and names what it
found and what a person does; `docs/secrets.md` says how.

**hosts-readable** watches `/etc/hosts` on the wg hub (the file holding `# mw-wg`
lines, which `contrib/wg-enrol` writes). It faults when the file's mode lacks o+r:
DynamicUser services such as alerts-mail then cannot resolve `laptop.mw`, and every
charge alert is deferred with nothing alarming. On any other host's file, or with
mode 644, it says nothing. It has no cure; the line it prints names the fix,
`chmod 644 /etc/hosts`.

**claude-login** warns before the factory's Claude login dies (`~/.config/mw/claude.env`,
see *Keeping the factory's tokens*). It faults when the token in that file is 335
days old or more by the file's mtime, when `claude auth status` says the host is not
logged in, or when a tmux pane shows "Not logged in". Its cure is one alarm push to the
Governor a day, for up to thirty days; the text names `claude setup-token` and the
`printf` line of `docs/secrets.md`. A host with no claude program or no env file has
nothing to judge and reads ok.

**workflow-scope** says, per host, whether the credential the host pushes with may
write workflow files (mw-gq6.999): it reads the scopes `gh api -i user` shows. It
reads ok either way, with the reading as its reason, because the scope is the
Governor's to give; it reads cannot-tell when gh is missing or lists no scopes. The
reading is also what `mw next` asks before it lands a branch that changes a file
under `.github/workflows/`: a host that lacks the scope does not land it, names the
attempt tooling (`mw cause`, not counted against max_attempts), re-paths the story
to the home host and gives the claim back. A push GitHub refuses for the workflow
scope in spite of that is stopped the same way (reason `workflow-scope`). On the home
itself, or when the home cannot be told, the claim is kept and the mail says no other
host can take it.

**usage-fresh** faults when the newest quota reading (`mw usage show`) is stale and
worth his phone (mw-gq6.855, mw-gq6.883). A reading older than 70 minutes, or taken before
the week's reset, which has since passed, is marked `STALE` in `mw usage show` and in the
USAGE line of `mw status` (which then also says what it stops and the cure), and a reading from before a passed reset is never counted
against the reserve. It pages only when the week has reset since the reading, the reading
is over six hours old, its percent is within 20 points of where the pause trips, or there
is no reading at all; a stale reading with room to spare reads ok, saying "STALE, no page".
(PROVISIONAL, the Governor to confirm: `UsageFreshPageAge`, `UsageFreshPageMargin`.) The
fault names the age, what it stops (`mw release-paced releases nothing until mw usage read succeeds`), the cure for a logged-out claude (`claude auth login` on that host, then `mw usage read`; mw-gq6.1810) and what is so of the timer, read from `systemctl --user`: not
installed (`sh scripts/install-units.sh --enable mw-usage-read`), installed but not turned
on, or on and not reading. Its cure is one alarm push to the Governor, every three hours,
up to eight times; when a reading no longer pages, the check sends a Clear naming each
alarm's emergency, so the banner comes down. Only the home takes readings; other hosts
read ok.

**unit-env** faults when a `mw-*.service` user unit systemd has loaded or installed here,
a transient one such as `mw pause`'s `mw-resume-<date>.service` included, runs `mw`, `bd`
or an `mw-<name>` program and reads no `~/.config/mw/beads.env`: without it bd cannot reach
the home's served beads (mw-gq6.849). `mw-postern-mirror.service` touches no tracker and is
let off. Its cure is one mail to the Mayor an episode, naming the unit and the fix, with no
push to the Governor's phone and no emergency event: the unit's file is the Mayor's to edit.

**Install**, once per host: `sh scripts/install-units.sh --enable mw-doctor`
(see *Running a host on a timer*), which runs `mw-doctor.timer` at 2, 7, 12,
... past the hour — off the dispatch timer's own minutes, so the two never
start together. Unlike the rig's other units the service does not rely on
`PATH`: `ExecStart` names `~/.local/bin/mw` directly, since doctoring a host
whose own environment may be at fault is the point. The service lists 6, the status
`mw doctor` leaves with for a check left faulty and uncured, in `SuccessExitStatus=`: that is
a finding already in the journal, not a failure, so `OnFailure=` does not mail the Mayor on it
every five minutes. `scripts/check-timer-units.sh`
(in `make lint`) verifies the pair with `systemd-analyze` and starts nothing.
See `features/doctor.feature`.

On a host whose seats run as root (the VPS), install the *system* copy of
this pair instead — `sh scripts/install-units.sh --system --enable` — so it
answers to no user manager; see *The seat's tmux server on the VPS*, below.

## Heavy work on a small host

The two heaviest things the VPS runs — a Clerk's verification (the rig's own
`go test`) and the notifier's `mw sync` (bd's dolt) — once ran at once and the
kernel killed the user manager. `contrib/mw-heavy` runs one command under a
memory cap, with the mail-notify lock held so no sync can land beside it.

**Install**, once per host, the same way as `contrib/mail-notify`: put it on
`PATH` with `ln -s "$(pwd)/contrib/mw-heavy" ~/.local/bin/mw-heavy` (run from
the rig's checkout). Then:

```sh
mw-heavy make test
```

When `systemd-run` is on `PATH` it runs the command as a transient, capped
scope (`--scope -p MemoryMax=... -p MemorySwapMax=...`, `--user` added unless
it is root); without `systemd-run` it runs the command plainly, under the
same lock, and says so in one line on stderr. Its exit status is always the
command's. `MW_HEAVY_MEMORY_MAX` (default `512M`, the VPS's; half of `MemTotal` on a host with more than 8 GB) and `MW_HEAVY_SWAP_MAX`
(default `1G`) are the two caps; `MW_HEAVY_LOCK` overrides the lock file
(else the same one `contrib/mail-notify` locks, above); `MW_HEAVY_DRY=1`
prints the `systemd-run` line it would run and runs nothing. A Mayor's
verification of a landed branch runs the rig's tests through it. When
`BEADS_DOLT_SERVER_HOST` is not set, it reads `~/.config/mw/beads.env` (or
`MW_BEADS_ENV`) before the command, so a `bd` or `mw` it runs from a unit or a
`nohup` that never read the file still reaches the served beads: `bd` without
them makes a second, empty database in `.beads/embeddeddolt` and finds nothing.

`contrib/mw-closeout <story>` starts `mw-heavy mw next <story> --no-dispatch`
as a transient user unit (`mw-closeout-<story>`, its dots made dashes) that
outlives the session that started it, with `EnvironmentFile=` naming
`beads.env` and the caller's `PATH`, `MW_VAULT`, `MW_HOST`, `MW_SEAT` and
`MW_BD_REAL` passed on. It prints the unit's name and the file its output is
appended to (`~/.local/state/mw-closeout/<unit>.out`, or `MW_CLOSEOUT_DIR`),
and returns at once; `systemctl --user status <unit>` follows it. A long
close-out started by hand goes through it, never a bare `systemd-run`.

`contrib/mw-under-load <command>` runs a command beside busy loops when a check
must hold *under load*: at most `min(4, cores - 1-min load)` of them (a larger
`MW_UNDER_LOAD_MAX`, or seconds over 1800, is cut and said on stderr), none when
the host's load is already at or over its cores (it says so on stderr and runs
the command plain). Every loop ends when the command ends, when `mw-under-load`
is killed (TERM or INT; a KILL leaves the loops watching its pid), and within 30
minutes whatever happens (each loop runs under its own `timeout`). Its exit status is
the command's. `MW_UNDER_LOAD_MAX`, `MW_UNDER_LOAD_SECONDS` (never above 1800),
`MW_UNDER_LOAD_CORES` and `MW_UNDER_LOAD_LOADAVG` set the loop cap, the deadline,
the core count and where the load is read from. A Builder never starts busy
loops, `stress` or `yes` by hand on a host (the formulas say so): sixteen of
them put the Laptop at load 44 of 20 cores and held dispatch, two close-outs and a
batch for calm (mw-gq6.483). `contrib/underload_test.go` proves the cap, the
zero-loop case on a busy host, and each way the loops end.

`OOMScoreAdjust=500` and `MemoryMax=384M` (1G on `mw-doctor.service` and `mw-host-sweep.service`) are also set directly on
`mw-mail-notify.service`, `mw-health.service`, `mw-doctor.service` and
`mw-host-sweep.service`, so a memory squeeze on the host picks one of these
ticks over the seat or the blog, and none of the four can itself run the host
out of memory.
`mw-dispatch.service`, `mw-millhand-tick.service` and
`mw-millhand-review.service` carry neither: each can start the tmux server
that holds Builder or Millhand sessions, and those sessions would inherit
whatever cap and score the unit carried. `scripts/check-heavy.sh` (in `make
lint`) proves the script's locking, capping, fallback and dry run against a
stand-in `systemd-run` and a real `flock`, and that exactly these four units
carry `OOMScoreAdjust`.

## The Path

A story is worked by a **Path**: the rig it is worked in, the branch it
targets, and the harness, model, effort, formula and host of the session that
works it. An epic carries default path values and each story may override any
of them; `Story.PathFrom` overlays the two and rejects what is not a path — no
rig, no target branch, or a harness, model or effort the factory does not
know. See `features/path_validation.feature`.

## Credits

> If I have seen further it is by standing on the shoulders of Giants.
> — Isaac Newton, letter to Robert Hooke, 1675

millwright stands on a great deal of other people's work, and credit is owed
whether or not a licence asks for it. Each entry below names the source, says
what millwright uses it for, gives its licence, and says what was changed.
Nothing here is copied into this repository or modified: each is used as
published, as a library, a program on the host's path, or a service called over
the network.

### Ideas

- [Steve Yegge](https://github.com/steveyegge): the author of Beads and of Gas
  Town, whose ideas the factory is built on: work held as small tracked beads
  that sessions claim and close, and a town of named seats (a Mayor, workers in
  their own worktrees) that an agent factory is made of. millwright's seats,
  formulas and ledgers are our own take on those ideas, not their code.
- [Gas Town](https://github.com/steveyegge/gastown) (MIT licence, [LICENSE](https://github.com/steveyegge/gastown/blob/HEAD/LICENSE)):
  the multi-agent workspace manager whose shape (Mayor, rigs, worktrees per
  worker) we borrowed. Ideas only; no code used and nothing changed.

### Tools millwright runs

- [Beads](https://github.com/steveyegge/beads) (`bd`; MIT licence, [LICENSE](https://github.com/steveyegge/beads/blob/HEAD/LICENSE)):
  the issue tracker that holds every story, step, event and note. mw calls the
  `bd` program; unmodified.
- [Dolt](https://github.com/dolthub/dolt) (Apache 2.0 licence, [LICENSE](https://github.com/dolthub/dolt/blob/HEAD/LICENSE)):
  the version-controlled SQL database under Beads, and what syncs the vault
  between hosts. Used unmodified, through Beads.
- [Claude Code](https://www.anthropic.com/claude-code) (Anthropic; used under
  [Anthropic's commercial terms](https://www.anthropic.com/legal/commercial-terms)):
  the harness that every Claude seat runs in. Run as published.
- [tmux](https://github.com/tmux/tmux) (ISC licence, [COPYING](https://github.com/tmux/tmux/blob/HEAD/COPYING)):
  holds each seat's session in a window so it outlives a login. Unmodified.
- [sops](https://github.com/getsops/sops) (Mozilla Public Licence 2.0, [LICENSE](https://github.com/getsops/sops/blob/HEAD/LICENSE)):
  encrypts the vault's `secrets.enc.yaml`; `mw secrets` runs the `sops`
  release binary `contrib/install-sops-age.sh` installs. Unmodified.
- [age](https://github.com/FiloSottile/age) (Filippo Valsorda; BSD 3-Clause licence, [LICENSE](https://github.com/FiloSottile/age/blob/HEAD/LICENSE)):
  the encryption sops seals the secrets to, and `age-keygen`, which makes the
  home's key. Release binaries, unmodified.
- [Obsidian](https://obsidian.md) (free for personal use, under [Obsidian's terms](https://obsidian.md/terms)):
  how the Governor reads and edits the vault of notes, ledgers and charters.
  Not part of mw; the vault is plain Markdown.

### Go libraries

Every direct requirement in `go.mod` is credited here, and a test
(`credits_test.go`) fails when one is not.
A source added or removed changes its credit in the same commit, and the test
says so: it fails on a credit here for a module `go.mod` no longer requires, and
on a bundled font or data file that no credit names.

- [cobra](https://github.com/spf13/cobra) (Apache 2.0 licence, [LICENSE.txt](https://github.com/spf13/cobra/blob/HEAD/LICENSE.txt)):
  the command line of `mw`. Unmodified.
- [godog](https://github.com/cucumber/godog) (MIT licence, [LICENSE](https://github.com/cucumber/godog/blob/HEAD/LICENSE)):
  runs the Gherkin features in `features/` as tests. Unmodified.
- [go-sdk](https://github.com/bsv-blockchain/go-sdk) (BSV Blockchain; Open BSV
  licence, [LICENSE](https://github.com/bsv-blockchain/go-sdk/blob/HEAD/LICENSE)):
  keys, scripts and transactions for the chain stamps and the Postern key.
  Unmodified.
- [sqlite](https://modernc.org/sqlite) (BSD 3-Clause licence, [LICENSE](https://gitlab.com/cznic/sqlite/-/blob/HEAD/LICENSE)):
  the pure-Go SQLite driver (`modernc.org/sqlite`, no cgo) under the FTS5 index of `mw todo search`. Unmodified.
- [Go-MySQL-Driver](https://github.com/go-sql-driver/mysql) (Mozilla Public License 2.0, [LICENSE](https://github.com/go-sql-driver/mysql/blob/HEAD/LICENSE)):
  the one connection `mw events follow` keeps open to the beads server to read the beads' head, in place of a `bd` started every second. Unmodified.
- [x/sys](https://golang.org/x/sys) (BSD 3-Clause licence, [LICENSE](https://cs.opensource.google/go/x/sys/+/refs/heads/master:LICENSE)):
  the system call number of `ioprio_set`, with which `mw giveway on` sets a running dispatch's io class to idle. Unmodified.

### Outside services and networks

- [WhatsOnChain](https://whatsonchain.com) (a block explorer and API; used
  under its terms of service): looked up to find the
  block and time of a chain-stamp transaction (`mw` calls its testnet API).
- [BSV](https://bsvblockchain.org) (the BSV Blockchain Association): the chain
  that millwright's stamps are written to. See
  [Swapping the chain](docs/swapping-the-chain.md) for using another or none.

### The version a landing raises

A rig's file may also say `version_files = ["package.json", "package-lock.json"]`
(paths inside the rig; whisper-hid's are `pwa/package.json` and
`pwa/package-lock.json`). When it does, `mw next` raises the patch of the version in
the first file at landing (1.2.3 becomes 1.2.4), writes it into every file named
(a lock file's top-level `version` and `packages[""].version`; every other byte stays),
and commits that in the landing worktree as `Version X.Y.Z (<story id>)`, after the merge
and before the gate and the push. A story whose path says `bump=minor` (an epic's last story;
`mw path set <story> bump=minor`) has the minor raised instead, the patch reset to 0
(1.2.3 becomes 1.3.0), in the same commit and files, so a Builder never edits the version and
the branch never conflicts with the patch bumps landed meanwhile. A story whose own commits
changed that version by hand (one in flight from before `bump=minor`) lands with it untouched;
a version file the story adds (a rig's first landing) is not a raise, and its patch is raised. A push that is
refused and tried again raises the version once, from the new base. A rig without the
key lands as it always did, and a Builder never bumps the patch by hand. The Landed mail
and the ledger line say `version X.Y.Z`. See `features/next.feature`.

### Merging append-mostly docs by union

A rig's file may list files that every story appends a line to and no story cares to
order (a `CLAUDE.md` of notes, `ATTRIBUTION.md`, `docs/module-map.md`):
`union_merge_files = ["ATTRIBUTION.md", "docs/*.md"]` (paths inside the rig, or
`path.Match` globs). When the landing's merge conflicts *only* in listed files,
`mw next` settles each by its trim-safe merge driver (nothing written to the rig's
attributes), commits the merge, and runs the gate on the merged result as for any merge
commit; the Landed mail says `trim-merged: <files>`. A conflict in one file that is not
listed, a listed file one side deleted, or one the driver cannot settle, is the whole
merge undone and the story sent back to rebase as before. A rig without the key lands as
it always did. Set the key only once no older `mw next` runs on any host: an older one
only notes that it does not know the key, and sends the story back.

The driver is `scripts/trim-merge.sh`, built into `mw`: where the two sides changed
different lines it is git's own three-way merge; in a hunk both changed, a line the other
side removed since the base stays removed, the lines either side added are kept, and a
table row both edited takes ours. A prose line both sides edited differently, or a line both added at two places, is a conflict, not settled (mw-gq6.844). `git merge-file --union`, which keeps both sides of
every hunk, brought back every line a trim took out whenever the other side had appended
(mw-gq6.495, mw-gq6.499). Every merge and rebase `mw` makes, in a rig or in the vault,
writes the driver to a temporary file and passes `-c merge.trimsafe.driver=sh <file> %O %A
%B` (and the same as `merge.codemap.driver`), so no host's git config is edited. A file
is named with it by `merge=trimsafe` in a `.gitattributes` (the vault's rig memories),
by the `CLAUDE.md merge=trimsafe` line `mw` keeps in a rig's `.git/info/attributes`
(rewriting the `CLAUDE.md merge=union` an older `mw` wrote there), or, for millwright's
own `docs/codemap.md`, `merge=codemap`. A merge made by hand, with no such config, gets
git's text merge, which stops on a conflict; a landing never settles a file named with
the driver by union, even when the rig lists it.

### Regenerating generated files after a conflict

A file a program writes whole (a table with one row a chapter, an index, a lock file) conflicts
whenever two stories regenerate it, and neither side is the right one; `union_merge_files`
would keep both sides' rows. A rig's file may name such files and the command that writes them
again, as a list of tables placed after every other key of the file:

```toml
[[regenerated_files]]
paths = ["docs/lxx-align/gen.txt"]            # paths inside the rig, or path.Match globs
run   = "npm run lxx:align-expect -- --book gen"   # a shell command, run in the landing worktree
```

(or on one line, `regenerated_files = [{ paths = ["a.txt"], run = "make a" }]`).

One entry may serve every file a glob lists. A `run` that holds `{1}` takes there what the
first `*` of the path that listed the conflicted file matched (a shell-safe word, quoted when
it needs it), so a new book needs no block of its own:

```toml
[[regenerated_files]]
paths = ["docs/lxx-align/*.txt", "data/lxx/align/*.expect.json"]
run   = "npm run lxx:align-expect -- --book {1}"
```

A merge that conflicts in `docs/lxx-align/1sa.txt` runs `npm run lxx:align-expect -- --book 1sa`;
conflicts in two books run it once for each, and the two files of one book run it once. Every
`paths` of an entry whose `run` holds `{1}` must have a `*`, or the rig's file is refused. An
entry with no `{1}` runs as before.

An entry may also name paths it does *not* cover, with `except` (paths inside the rig or
`path.Match` globs, in the table or on one line). A file an `except` path matches is no file of
the entry, though a `paths` glob lists it: it is settled as if no entry listed it, so a conflict
in it sets the story aside as before. This lets one glob serve a directory that holds
hand-written files too. In lampas, `docs/lxx-align/*.txt` also lists the hand-written
`docs/lxx-align/<book>-notes.txt`, whose `{1}` would be `job-notes`, so the entry leaves them out:

```toml
[[regenerated_files]]
paths  = ["docs/lxx-align/*.txt", "data/lxx/align/*.expect.json"]
except = ["docs/lxx-align/*-notes.txt"]       # hand-written: not regenerated
run    = "npm run lxx:align-expect -- --book {1}"
```

`docs/lxx-align/eze.txt` runs `npm run lxx:align-expect -- --book eze`; `docs/lxx-align/job-notes.txt`
is not matched. An entry with no `except` matches as before. An `mw` older than the one that
added `except` refuses the rig's file at the line, so write it only once no older `mw` runs on
any host. When the
merge of `mw next` or of `mw land` conflicts *only* in files that some entry's `paths` match,
alone or together with `union_merge_files`, `mw` takes the target branch's side of each such
file, runs each matching entry's `run` once (once for each `{1}` it takes) in the landing worktree (the merged tree), stages
what it rewrote, and commits the merge. A file both keys list is regenerated. The gate then
runs on the merged result as for any merge commit; the batch's notes and the Landed mail say
`regenerated <path> by <run>`. A `run` that exits non-zero, runs over ten minutes, or leaves a
conflict marker in a listed file undoes the whole merge and sets the story aside as any
conflict does, with the command's last lines in the note; a conflict in a file not listed is
set aside as before. A rig without the key lands as it always did. Set the key only once no older `mw`
runs on any host: an older one stops a landing on a line it does not know.

A merge that did not conflict is settled too (mw-cdumygf, mw-gq6.1967): when the target has
commits the branch was cut before, every listed file the branch changed is written again by
its entry's `run` in the merge, whether or not the target changed it, for what the target
changed (a mapping, a data file) may change what the generator writes. What it rewrote goes
into the merge commit, and the gate runs on that tree. A file only the target changed is left
alone. A `run` that fails (a host with no data to regenerate from) sets the story aside, naming
the file, as for a conflict. A story that changes only a generated file and its input no longer
needs the generated files in its `files` key.

### The changelog a landing writes

A rig's file that names `version_files` may also say
`changelog_files = ["public/changelog.json", "CHANGELOG.md"]` (a `.json` and a `.md`
file, paths inside the rig). Each formula's closing comment carries one line,
`What's new: New: <one plain sentence, no file names>`, `What's new: Fixed: <...>`, or
`What's new: none` for a change nobody using the app can see. At landing `mw next` reads
the newest comment on the story holding `What's new:`; with none it uses the story's title
without its `[bug]` and rig tags, as Fixed for a bug and New for anything else. It writes
the entry in the same `Version X.Y.Z (<story id>)` commit, so parallel stories never
conflict over a list kept by hand:

- `public/changelog.json` is an array, newest first, of
  `{"version", "date" (UTC, YYYY-MM-DD), "story", "kind": "new"|"fixed", "text"}`.
- `CHANGELOG.md` has a `# What's new` title (a file with a title of its own keeps it and
  its intro), then for each landing `## X.Y.Z`, a `_YYYY-MM-DD_` line and `- New: text` or
  `- Fixed: text`, newest at the top, just above the first `## ` heading.

Absent files are created. When the newest entry already carries the story's id or the same
text (a Builder seeded it), the landing replaces it with the one under the landing version
rather than adding a second. `none` writes no entry, and a rig without the key writes no
changelog. A story that raised the version itself gets its entry under that version in a
separate commit, `What's new X.Y.Z (<story id>)`. See `features/next.feature`.

Because the line is written only at landing, no gate on a story's branch sees it, and a
rig whose tests refuse a word in the text it shows would first fail on the batch. Such a
rig also says `changelog_check = "<command line>"` (single quotes when the command holds
double ones): its checks of the shown text. Before the story's own gate, and whether or
not an earlier pass is trusted, `mw check` and `mw next` open a throwaway worktree at the
story's branch, write the version and the line into it as a landing does (the title when
there is no `What's new:` line yet), and run the command there. A command that fails stops
the story as `tests-fail`, naming the line; a new closing comment with another `What's
new:` line changes it. Nothing is written on the branch. The worktree is fresh, so the
command installs what it needs first (`npm ci && npx vitest run <file>`). `mw check` waits
at most a minute for a test-runner slot for it and then leaves it to the close-out, with a
note (`docs/dispatch-gates.md`). `none`, or a
rig without the key, runs nothing. mws older than the key stop on it everywhere but at a
landing, so update the hosts before adding it.

## Licence

millwright is released under the MIT licence; see [LICENSE](LICENSE).

A rig's file may also say `guest = "<owner>"`: a guest repo, whose owner is not the
Governor and whose stories the factory files only on the owner's ask. `mw file`
refuses a plan with a story in one, naming the rig and the owner, unless it is
given `--guest-ask "<their words>"`, which are written on the epic. `mw status` and
`mw brief` show `guest: <owner>` beside a guest rig's stories.
