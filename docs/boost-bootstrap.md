# Boost bootstrap: a fresh machine becomes a Boost

`contrib/boost-bootstrap.sh` turns a fresh Ubuntu 24.04 machine into a **Boost**
(`CONTEXT.md`: the host that is not home; it builds, dispatching against the
home's beads server, whenever it is on). The desktop was set up by hand over
many sittings (`hosts/desktop.md` in the vault); a cloud box or the 2020 Lenovo
needs the same in one command.

```sh
cp contrib/boost-bootstrap.env.example ~/boost.env && chmod 600 ~/boost.env   # fill in the blanks
contrib/boost-bootstrap.sh --dry-run --env-file ~/boost.env   # every step, none run
contrib/boost-bootstrap.sh           --env-file ~/boost.env   # the real run
rm ~/boost.env
```

Run it as root (a cloud box usually is) or as a user with passwordless `sudo`;
without either it stops at the first step that needs root and says so. Run from
a checkout of the rig it uses that checkout; run as a loose file it clones the
rig to `$MW_HOME` (default `~/millwright`). It runs as the user the Boost will
dispatch as, because the timer, the env files and the tokens are that user's.

<!-- toc -->

- [Inputs](#inputs)
- [The thirteen steps](#the-thirteen-steps)
  - [hosts/boost-config.toml](#hostsboost-configtoml)
- [Where the secrets go](#where-the-secrets-go)
- [A vault with empty git objects](#a-vault-with-empty-git-objects)
- [A rig checkout with empty git objects](#a-rig-checkout-with-empty-git-objects)
- [What it does NOT do](#what-it-does-not-do)
- [After it](#after-it)

<!-- /toc -->

## Inputs

Environment variables, or a small env file of `NAME=VALUE` lines
(`--env-file FILE` or `BOOST_ENV_FILE`). The file is read as data, never run, and
is refused unless group and others cannot read it (`chmod 600`). A variable in
the environment wins over the same name in the file.
`contrib/boost-bootstrap.env.example` lists every name.

| Name | | What it is |
| --- | --- | --- |
| `BOOST_HOST` | required | this host's name, the `host =` line of its `config.toml` |
| `BOOST_WG_ADDRESS` | required | its WireGuard address, `10.88.0.x` (no mask) |
| `BOOST_WG_HUB_PUBKEY` | required | the hub's public key |
| `BOOST_BEADS_HOST` | required | the home's address on WireGuard, where its Dolt server listens |
| `BOOST_WG_PRIVATE_KEY` | | else made here by `wg genkey` and kept in `wg0.conf`; the public key is printed for `wg-enrol` |
| `BOOST_WG_ENDPOINT` | | the hub's public `host:port` (default: `wg-enrol`'s) |
| `BOOST_BEADS_PORT`, `BOOST_BEADS_USER`, `BOOST_BEADS_PASSWORD` | | the Dolt server's port (3307), user and password |
| `BOOST_RIGS` | | `"name=git-url name=git-url"`: the rigs to clone, to `BOOST_RIGS_DIR/name` |
| `BOOST_RIGS_DIR`, `BOOST_VAULT`, `BOOST_VAULT_REPO` | | where the rigs and the vault go, and the vault's url |
| `BOOST_CAP` | | sessions at once in `config.toml` (default 2) |
| `BOOST_GITHUB_TOKEN` | | a token that can read the vault and the rigs |
| `BOOST_CLAUDE_TOKEN` | | a Claude Code token (`claude setup-token`) |
| `BOOST_GIT_NAME`, `BOOST_GIT_EMAIL` | | the git identity |
| `BOOST_NODE_VERSION` | | the Node to install when Node 22+ is absent (default 24.21.0) |
| `MW_HOME` | | where the rig is cloned when the script is not inside it |

Tokens are passed in; the script never fetches, mints or logs in for one.

## The thirteen steps

Each is printed as `==> [n/13] name: what`, checks before it acts, and says
`skip:` when the machine is already as the step wants it, so a second run
changes nothing. `--dry-run` prints `would:` where a run would act, and writes,
installs and starts nothing.

1. **packages**: `git tmux jq ripgrep python3 curl ca-certificates gh make xz-utils wireguard-tools ffmpeg` (apt, root).
   A rig's file in the vault (`rigs/<rig>.toml`) may add its own with `system_packages = ["ffmpeg", ...]` (Debian package names): the step installs the union of the two, each once, and a re-run on an old box adds the missing ones (mw-gq6.1396).
2. **node**: Node 22+ from nodejs.org at `BOOST_NODE_VERSION`, its tarball checked against the published `SHASUMS256.txt`, unpacked under `~/.local/lib` and linked into `~/.local/bin`.
3. **git**: your identity; a `credential.https://github.com.helper` that reads `$GH_TOKEN` when git asks (so no token is in git's config); `~/.config/mw/github.env`.
4. **wireguard**: `/etc/wireguard/wg0.conf` (mode 600) with this host's address and the hub as the one peer, `wg-quick@wg0` enabled and up. An existing key in `wg0.conf` is kept.
5. **rig**: clones millwright if the script is not inside it, then runs `scripts/install.sh`, which installs Go and bd at the versions in `scripts/pins.env`, builds `mw` and links it into `~/.local/bin`. It is skipped when `install.sh --dry-run` has nothing to do. A millwright clone that is already there is first brought level with `origin/main`: the step asks origin for main, and when the clone is behind it runs `git fetch` and `git merge --ff-only`, says `fast-forwarded <dir> from <old> to <new>`, and `install.sh` then builds `mw` from the new sources, all before the dispatch step starts the box's timer. A clone that is dirty, on a branch but `main`, or has commits origin's main lacks is never reset or merged: it is left as it is and a note says why, and so is one when origin cannot be reached. A box made from a snapshot runs this step again, which is how it gets an `mw` newer than the snapshot's: cloud1 was made after `mw check --part` landed and still had an `mw` without it, because an `mw` that old has no self-update to run (mw-gq6.632).
6. **claude**: Claude Code through npm into `~/.local`; `~/.config/mw/claude.env` (`CLAUDE_CODE_OAUTH_TOKEN`).
7. **vault**: a plain `git clone` of the vault. Not `mw init --join`, which would also bootstrap a beads database of its own; a Boost keeps none. Its `.beads` is then set to mode 700: a clone makes it at the umask's mode, and bd warns `recommended: 0700` on every call at any other (mw-gq6.451). The clone is given `core.fsync = committed` where it has none, so git flushes the objects it writes to disk and a power cut does not leave them empty (mw-gq6.2192, below). Steps 5 and 8 set it in each rig checkout likewise, so a Builder's unpushed commits there reach the disk (mw-gq6.2196).
8. **rigs**: every rig in `BOOST_RIGS`.

   A checkout already there (5, 7 and 8; a box made from a snapshot has them all) is checked: for object files that are empty, then `git status` and `git fsck --connectivity-only`. A broken one is repaired: its empty objects removed, `git fetch`, `git reset --hard origin/<its branch>`. When that does not mend it, it is moved aside to `<dir>.broken-<time>` and cloned again, with its old `.git/config` copied in. The log says `repaired ...` or `re-cloned ...`. A snapshot of cloud1 once carried a vault whose HEAD was a zero-byte object, and every dispatch on the boxes made from it failed before claiming (mw-5gr3k0.8). The checkout the script is run from is only checked; what is wrong with it is a note.
9. **config**: `~/.config/mw/config.toml` with `host`, `vault`, `cap`, `beads_sync = "auto"`, `beads_server_host`, the `[rigs]` table, and a `[tests]` line for each rig it cloned (and a `[changed_specs]` line, a `[named_tests]` line, the command that runs just the tests that failed by name on main alone, a `[related_tests]` line, the `[always_run]` test files that line is always given, a `[data_parts.<rig>]` table, the check of a rig's data files, and a `[test_parts.<rig>]` table, which splits that rig's gate into parts for `mw check <story> --part N`, where there is one, with a `[shadow_parts.<rig>]` table, a shadow run's own parts, the same way, and the `[session]` table of deny rules every story session is refused, where the vault's file has one), only if there is no config. In an existing one only the `host` line is ever edited: it is set to `BOOST_HOST` when it names another host, as a config a snapshot carries does, and every other line is kept; the additions are a `[named_tests]`, `[related_tests]` or `[always_run]` table the config has no header for, appended with the vault's lines of the rigs it has (mw-gq6.1223, mw-svhwiaj.39), a `[test_parts.<rig>]`, `[shadow_parts.<rig>]` or `[data_parts.<rig>]` table the config has no header for, which is appended whole, so a Boost made before a rig's gate was split runs it in parts after a re-run (mw-gq6.592), and the home's `millwright` line in `[after_landing]` when that table has no `millwright` key (a host's own value, even `""`, is kept; the line comes from the vault's `hosts/boost-config.toml`, where `mw config export-boost` puts it, and is `make build` when the home has none), so a landing of a millwright story rebuilds the box's `mw` and `after-landing-agrees` finds the box level with the home (mw-gq6.632, mw-gq6.1790). No other rig's `[after_landing]` line is copied: a deploy names the home's own hosts and keys, and a box with no line for a rig runs nothing for it. The other lines it lacks are listed. The `[tests]`, `[changed_specs]`, `[named_tests]`, `[related_tests]` and `[always_run]` lines and the `[test_parts.<rig>]`, `[shadow_parts.<rig>]` and `[data_parts.<rig>]` tables are copied, as written, from the vault's `hosts/boost-config.toml` (below), never typed per box. A rig that file does not name is said, not guessed: without its `[tests]` line `mw next` gates the rig with `make test`, which a rig with no Makefile refuses (mw-gq6.453). `mw doctor rig-tests` names such a rig on a Boost later.
10. **browsers**: for each cloned rig whose `package.json` depends on `@playwright/test` (lampas's `[changed_specs]` and postern's `gate:shots` drive a browser), `npx playwright@<the version its package-lock.json holds> install --with-deps chromium`, run in the rig, so the browser is the revision that rig's own Playwright wants. It needs root for the system libraries. Skipped when that version's chromium was installed before.
11. **beads**: `~/.config/mw/beads.env` (mode 600): `BEADS_DOLT_SERVER_HOST`, `_PORT`, and the user and password if given. This is what makes `bd` reach the home's server instead of making a second, empty database.
12. **profile**: a marked block in `~/.profile` that puts `~/.local/bin`, `~/.local/go/bin` and `/usr/local/go/bin` on `PATH` (each guarded on its own; an older block is replaced in place) and reads the three env files.
13. **dispatch**: `~/.config/mw/dispatch.env` (the `PATH` line, if absent; the host owns it), a systemd drop-in `mw-dispatch.service.d/boost-env.conf` naming the env files (no secret in it), a timer drop-in `mw-dispatch.timer.d/boost-pace.conf` (`OnCalendar=` then `OnCalendar=*:0/5`), `loginctl enable-linger`, then `scripts/install-units.sh --enable mw-dispatch mw-doctor mw-host-sweep`, and, when the step changed the dispatch's own units, one `systemctl --user start --no-block mw-dispatch.service`. A Boost runs `mw doctor` and `mw host sweep` like any host: without the doctor's timer the home's `mw status` names the box 'no doctor report' and its disk, beads-server and rig-origins faults go unseen (mw-gq6.1524). A box made before that gets both timers on a re-run, with no dispatch started for them; the one line that does it by hand is `sh ~/millwright/scripts/install-units.sh --enable mw-doctor mw-host-sweep`. The home's other timers (mail-notify, health, the two Millhand's, report, usage-read, needs-nightly, postern-mirror, view-follow) serve the Mayor's seat or the home's data, and parent-note a member's host: a Boost enables none of them. The timer's own pace is hourly, the home's fallback for an event its follower missed; a Boost has no follower, so without the timer drop-in a box just made waited up to an hour for its first dispatch (mw-5gr3k0.7).

### hosts/boost-config.toml

The one file in the vault that says what a Boost's `[tests]`, `[changed_specs]`, `[named_tests]`, `[related_tests]`, `[always_run]`, `[test_parts.<rig>]`, `[shadow_parts.<rig>]`, `[data_parts.<rig>]` and `[session]` hold: the same lines as the home's `config.toml`, one per rig, each on one line; a `[test_parts.<rig>]` table is one rig's gate in parts, one `"part name" = "command"` line each, in the order `--part N` counts them. A `[shadow_parts.<rig>]` table, a shadow run's own parts, is written and copied the same way (mw-svhwiaj.31). So a Boost gates a story and a batch as the home does (mw-svhwiaj.39): `[related_tests]` is one line a rig, `[always_run]` one array of test files a rig on one line, and `[data_parts.<rig>]` a rig's table of a `paths` array and a `command`.

```toml
[tests]
lampas = "npm ci --no-audit --no-fund && TZ=UTC npm test && npm run typecheck && npm run lint && npm run build"
postern = "npm ci --no-audit --no-fund && TZ=UTC npm test && ... && npm run gate:shots"

[changed_specs]
lampas = "npm run build && TZ=UTC npx playwright test --project=shots {specs}"

[named_tests]
postern = "npm test -- --grep \"{tests}\""

[related_tests]
lampas = "npm run test:reached -- {files}"

[always_run]
lampas = ["tests/unit/open-tutor-only.test.ts"]

[data_parts.lampas]
paths = ["data/lxx/**", "docs/lxx-*.md"]
command = "npm ci && npx vitest run tests/unit/lxx-*.test.ts"

[test_parts.lampas]
"install" = "npm ci --no-audit --no-fund"
"vitest 1/6" = "TZ=UTC npx vitest run --shard 1/6"

[session]
deny = ["Bash(mw release *)", "Read(~/.ssh/**)"]
```

`[session] deny` is the home's list of permission rules every story session is refused
(README, "The `[session]` table"), on one line, copied whole into a new Boost's config; a Boost
already up is brought level by `mw cloud check`, which runs `contrib/vultr-boost set-session-deny`
on a box whose kept list is not the home's (mw-t5shinh.33).

It is written by `mw config export-boost`, run on the home: it rewrites the file from the
home's `[tests]`, `[changed_specs]`, `[named_tests]`, `[related_tests]`, `[always_run]`, `[test_parts.<rig>]`, `[shadow_parts.<rig>]`, `[data_parts.<rig>]` and `[session]` deny and its `[after_landing]` millwright line (nothing else of the config), names each line it
brings level, and commits the file in the vault (mw-gq6.456). When a rig's line changes in
the home's `config.toml`, run it again, or the next Boost gets the old line; `mw doctor
boost-config`, on the home, says when the two differ, naming each rig, and cures it by running
that same export, which commits `hosts/boost-config.toml` by that path alone (mw-gq6.1241); a
commit that fails (a dirty file, a git error) fails the cure, saying why, and the damper holds it, while a cure that worked (here or on a Boost) ends the fault's episode, so a line changed again right after is cured too (mw-gq6.2362); on a Boost it says when a line the Boost holds differs from the file's (a `[tests]`, `[changed_specs]`, `[named_tests]`, `[related_tests]`, `[always_run]`, `[test_parts.<rig>]`, `[shadow_parts.<rig>]` or `[data_parts.<rig>]` line, or the `[session]` deny list, mw-t5shinh.61), naming both values and the `mw config set` that levels it (a table is replaced by hand) (a line the Boost lacks is not faulty: `mw sync` appends it). Only the rigs in
`BOOST_RIGS` are copied, in the order of `[rigs]`.

The home's other per-rig tables are not copied, on purpose (a Boost's `mw` still follows
main: a host with the millwright checkout and no `millwright` key in `[after_landing]` runs
`make build` for it, README "How each host's mw is rebuilt"): `[after_landing]` (but for its millwright line, copied above) and
`[after_landing_limit]` run on the host whose checkout a landing moved (a deploy from the
home), `[heavy_net]` only matters on a metered network, which a Boost is not, and `[tester]`
springs the Tester's stories from the home's dispatch. `[builder_gate]` is left out on purpose too:
it is a switch set host by host, saying on which hosts a Builder's own check runs the
`[related_tests]` line (docs/dispatch-gates.md).

A line or table taken off the home is not taken off a Boost: nothing on a Boost is removed, so
delete it there by hand, after `mw config export-boost` has taken it out of the vault's file (else
the next `mw sync` appends it again).

## Where the secrets go

Only to files of mode 600, under `~/.config/mw` (mode 700 when the script makes
it) and `/etc/wireguard/wg0.conf`: `github.env`, `claude.env`, `beads.env`,
`wg0.conf`. A file is written through a temp file made mode 600, then moved
into place. No secret is put in a command line, in git's config, in the unit
drop-in, in `config.toml` or in anything the script prints, and nothing is
written into the rig or the vault. `scripts/check-boost-bootstrap.sh` holds all
of that, with fake tokens, in `make lint`.

## A vault with empty git objects

git does not flush loose objects to disk by default (`core.fsync`, git-config(1)),
so a power cut soon after a pull can leave the newest objects of a vault clone as
empty files. Every git call that reads one then fails (`object file ... is
empty; fatal: bad object HEAD`), and so every `mw sync` and `mw dispatch` on the
host. `mw doctor vault-objects`, part of the table every host's doctor timer
works, deals with both halves (mw-gq6.2192):

- it sets `core.fsync = committed` in the vault clone where the clone has none;
- it mends empty objects when that loses nothing: it fetches origin's commits
  into a scratch repository beside the vault, then moves the empty objects and
  files to `<vault>.empty-objects-<time>` (nothing is deleted), links the good
  objects in and brings the branch to origin's.

It changes nothing, and says why, when the clone holds a commit origin does not
have, when that cannot be told (origin cannot be asked, a `.git/index.lock` or
a stopped rebase is there, a ref file is empty), when a change is staged that
origin never had, or when a file differs from both its staged copy and origin's
and is not empty. Mend it by hand then: keep a copy of what origin lacks, move
the empty files under `.git/objects` (and any lock) out of the vault, point the
branch and `origin/<branch>` at the last commit origin has, `git fetch`,
fast-forward, and put back what you kept.

## A rig checkout with empty git objects

A rig checkout needs `core.fsync = committed` more than the vault does: a
Builder's commit is nowhere else until it is pushed, and a power cut soon after
it can leave its objects empty. A worktree reads its checkout's config, so the
setting covers every Builder's branch. `mw doctor rig-objects`, part of the
table every host's doctor timer works, goes over every checkout `[rigs]` names
that is a git clone here (mw-gq6.2196):

- it sets `core.fsync = committed` in a checkout that has none of its own; a
  value already there is left, and no worktree is written to;
- it names a checkout with an empty object file, and the number of them, and
  never mends it: no object, ref or file of a rig is touched, since a Builder's
  unpushed work may be there.

Mend a named checkout by hand, with no Builder running in it or its worktrees:

1. Copy the whole checkout and its worktrees aside (`cp -a`). Work on the
   originals only after that.
2. List the empty files: `find <rig>/.git/objects -type f -size 0`.
3. See what names them: `git -C <rig> fsck --connectivity-only`, and each
   branch's tip in `.git/refs/heads` and `.git/packed-refs` against origin. A
   commit origin lacks is unpushed work: its files may still be whole in the
   worktree it was made in, to be committed again.
4. Move the empty files out of `.git/objects` (do not delete them). Clone
   origin anew beside the rig (`git clone <url> <rig>.fresh`) and copy its
   objects in without overwriting any: `cp -Rn <rig>.fresh/.git/objects/.
   <rig>/.git/objects/`. A plain `git fetch` can pass over an object a ref
   already names.
5. Point each branch that named a lost commit at the last commit that is whole,
   commit the files from the worktree again, and check with `git fsck`.

## What it does NOT do

- It never holds the **age key** or a **BSV key**: those stay with the Governor and are put in place by hand.
- It never logs in to anything, never fetches a token, and never reads a secret from anywhere but what it is given.
- It does not enrol the host on the WireGuard hub: it prints the `wg-enrol NAME PUBKEY` line to run there. The tunnel is up but silent until the hub has the key.
- It does not create the Dolt user for this host on the home, or set `beads_sync` on the home; `mw doctor beads-server` says whether `bd` reaches the database.
- It does not update anything already present: an existing millwright checkout is only fast-forwarded (a broken one is repaired, above; a rig's other checkouts are not pulled), an existing `config.toml` is not edited but for its `host` line, a `[test_parts.<rig>]`, `[shadow_parts.<rig>]`, `[data_parts.<rig>]`, `[named_tests]`, `[related_tests]` or `[always_run]` table and the `[after_landing]` millwright line, an existing `dispatch.env` is not edited, an existing Node 22+ or `claude` is left alone.
- It does not change the home, arm any timer but `mw-dispatch`, or point any story at this host: that is `host = <name>` on the story's path.
- It does not run on anything but Ubuntu (it refuses another OS with nothing changed) and has not been run on a real fresh machine yet; its test uses stand-in commands and a fake root.

## After it

Open a new login shell, give the hub the public key it printed, and check:

```sh
mw doctor beads-server
mw status
```

`bd` reads the Dolt server's address from `beads.env`; a `bd` run before step 10
or without it opens a second database under `.beads/embeddeddolt`, which `mw
doctor` flags.
