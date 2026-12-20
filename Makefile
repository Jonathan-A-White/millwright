# millwright — build, test and lint.
#
# Every go command here runs as many processes as JOBS, which defaults to the
# host's cores (the gate was once pinned to one for the 1 vCPU, ~1 GB VPS; on a
# small box run `make test JOBS=1`). Run one target at a time; do not use make -j.

GO ?= go
BIN ?= bin/mw
HANDS_ROOT_BIN ?= bin/mw-hands-root
PKG ?= ./...
# The build tags make test and make lint compile in. beads_integration is the
# real-bd cases of infrastructure/beads, most of the suite's clock, which a
# plain `go test` therefore skips.
TAGS ?= beads_integration

JOBS ?= $(shell nproc)

# Timing tests (docs/timing-tests.md): Go tests that need a real clock are named
# with a Timing suffix. MW_TIMING=skip leaves them out, MW_TIMING=only runs
# nothing else; unset runs every test. No test is named so yet.
TIMING_FLAGS :=
ifeq ($(MW_TIMING),skip)
TIMING_FLAGS := -skip Timing
endif
ifeq ($(MW_TIMING),only)
TIMING_FLAGS := -run Timing
endif

# The package timeout go test is given, stated rather than left at Go's 10 min
# default: infrastructure/beads alone took 167 s (go test -count=1, host load
# 6 to 12, 2026-10-21) and the gate runs other packages beside it, so 20m is
# about seven times that and still ends a hung package.
TEST_TIMEOUT ?= 20m

export GOFLAGS := -p=$(JOBS)
export GOMAXPROCS := $(JOBS)

.PHONY: all build test lint clean check-formulas check-bootstrap

all: build test lint

# mw-hands-root runs as root through sudo: built static, so no loader or
# library outside the binary has any say in what it does.
build:
	$(GO) build -o $(BIN) ./cmd/mw
	CGO_ENABLED=0 $(GO) build -o $(HANDS_ROOT_BIN) ./cmd/mw-hands-root

# The gate ends by saying, in its own output, when the scorer's full tests could
# not run on this host (no venv, no espeak-ng): the Go test for them skips there
# without a word (mw-gq6.644). It starts with scripts/check-file-length.sh, which
# reads only the tree and takes a moment: the rig's gate is make test, not make
# lint, so two landings that each passed it (one grew a file past the ceiling,
# one put the ceiling into make lint) left main's lint red (mw-gq6.1237).
# The same goes for the other fast parts of make lint (mw-gq6.1260): the checks
# that read only the tree and take under 2 s each (gofmt, realclock, test sleeps, chain stamps
# doc, shellcheck directives, gate jobs, tracked binaries, private terms,
# template, respawn launcher) run first, and go vet runs after go test, which has by then built
# what vet reads (about 2 s, where vet alone on a cold cache took 60 s). They
# stay in make lint too, so make lint alone still holds every rule. The slow
# parts (deadcode, toc, the installer and bootstrap checks, tmux and the rest)
# stay in make lint only: running all of it was 3m45s on a gate of 8m25s.
test:
	scripts/check-file-length.sh
	scripts/check-gofmt.sh
	scripts/check-realclock.sh
	scripts/check-test-sleeps.sh
	scripts/check-chain-stamps-doc.sh
	scripts/check-shellcheck-directives.sh
	scripts/check-gate-jobs.sh
	scripts/check-tracked-binaries.sh
	scripts/check-private-terms.sh
	@if git rev-parse --verify -q origin/main >/dev/null; then scripts/check-private-terms.sh --commits=origin/main..HEAD; fi
	scripts/check-template.sh
	scripts/check-respawn-launcher.sh
	$(GO) test -tags $(TAGS) -timeout $(TEST_TIMEOUT) $(TIMING_FLAGS) $(PKG)
	$(GO) vet -tags $(TAGS) $(PKG)
	contrib/scorer/test.sh --gate-note

# go vet, then that gofmt -l lists no file (scripts/check-gofmt.sh), then that
# deadcode finds no function unreachable from main and every test
# (scripts/check-deadcode.sh), then the code map check: docs/codemap.md must be under its size
# limit, name only paths that exist, and leave out no port, use case or
# cmd/mw command. Then mw toc check: every long document's table of contents
# must be current (mw toc fix writes them). Then the timer
# units: systemd-analyze must accept them where it exists. Then the seat's tmux server unit against a real, throwaway
# --user systemd unit on its own tmux socket (never the host's real session
# "0"): killing its server must bring a new one up within RestartSec; it
# skips this live proof, rather than failing, where no --user systemd or no
# tmux is reachable; then scripts/check-seat-tmux-leak.sh kills a run of that
# check with SIGKILL and proves it leaves only bounded units that cannot reach
# the real socket. Then the health script, run against stand-in commands
# for every reading it takes. Then template/, which must hold no personal or
# host-bound detail. Then the installer, run against stand-in commands, and
# its pins. Then the unit installer, run against a stand-in systemctl and a
# throwaway HOME. Then mw-heavy, against a stand-in systemd-run and a real
# flock on a throwaway lock file. Then wg-enrol, against temp files with
# WG_SYNC=0 (and, for the syncconf scenario, stand-in wg and wg-quick). Then
# contrib/install-sops-age.sh, against a stand-in curl serving made-up releases
# and a throwaway MW_BIN: its pins, its checksum refusals, and that a second run
# changes nothing. Then boost-bootstrap, against stand-in apt, git, curl,
# systemctl and wg and a fake root, twice over: the second run must change
# nothing. Then contrib/vultr-boost, against stand-in mw, terraform, ssh, age and
# curl and a throwaway vault (terraform fmt, validate and tflint where installed).
# Then the
# gate's parallelism: GOFLAGS and GOMAXPROCS must follow JOBS. Then that no
# tracked file is an ELF or Mach-O executable or over 2 MB outside testdata/
# (scripts/check-tracked-binaries.sh). Then the beads restore drill, against a
# stand-in bd (scripts/check-beads-restore-drill.sh). Then that no tracked line
# holds more of a term of the vault's private list than the baseline beside it
# allows (scripts/check-private-terms.sh; it reads the list and baseline in the vault and passes, saying "skipped", where the
# list or the baseline is missing, and the same check runs in make test), and no
# commit not yet on origin/main adds one (--commits, which a landing's push runs
# too: a term added in one commit and taken out in the next is in the history
# the push sends, mw-gq6.1543). Then
# that application/ code that is not a test holds no time.Now() or time.Since(
# beyond the per-file counts in scripts/realclock-baseline.txt: a wait or
# timeout bound takes the injected clock, and a deliberate real-clock use says
# why with //mw:realclock <why> (scripts/check-realclock.sh, mw-gq6.1140). Then
# that no *_test.go file holds more real-time waits (time.Sleep(, or a time.After(,
# time.NewTimer( or context.WithTimeout( with a literal duration) than the
# per-file counts in scripts/test-sleeps-baseline.txt, unless the line or the line
# above says '// a real-time wait: <reason>' (scripts/check-test-sleeps.sh,
# mw-t5shinh.52; it also runs in make test). Then
# that no non-test Go file is over 2,500 lines unless it is on the list of long
# files in scripts/check-file-length.sh, and that no listed file has grown past
# its ceiling (scripts/check-file-length.sh, with its test
# scripts/check-file-length_test.sh, mw-6ww.175.16). Then the vault's
# bin/respawn-mayor and bin/mayor-up, copied into a temp vault and run against
# stand-ins: the launcher must run and send the prompt exactly for any note, and a
# Mayor window that died at once must be exit 4, not 'started'
# (scripts/check-respawn-launcher.sh, mw-gq6.1812; it says it skips, and passes,
# on a vault whose scripts do not carry that fix yet, and it also runs in make test). Every
# other check here reads only this repository (and a temporary directory)
# and starts nothing.
lint:
	$(GO) vet -tags $(TAGS) $(PKG)
	scripts/check-gofmt.sh
	scripts/check-deadcode.sh
	scripts/check-codemap.sh
	$(GO) run ./cmd/mw toc check
	scripts/check-timer-units.sh
	scripts/check-seat-tmux-respawn.sh
	scripts/check-seat-tmux-leak.sh
	scripts/check-health.sh
	scripts/check-template.sh
	scripts/check-install.sh
	scripts/check-install-units.sh
	scripts/check-beads-restore-drill.sh
	scripts/check-heavy.sh
	scripts/check-wg-enrol.sh
	scripts/check-install-sops-age.sh
	scripts/check-boost-bootstrap.sh
	scripts/check-vultr-boost.sh
	scripts/check-vultr-boost_test.sh
	scripts/check-gate-jobs.sh
	scripts/check-chain-stamps-doc.sh
	scripts/check-shellcheck-directives.sh
	scripts/check-tracked-binaries.sh
	scripts/check-private-terms.sh
	@if git rev-parse --verify -q origin/main >/dev/null; then scripts/check-private-terms.sh --commits=origin/main..HEAD; fi
	scripts/check-realclock.sh
	scripts/check-test-sleeps.sh
	scripts/check-respawn-launcher.sh
	scripts/check-file-length_test.sh
	scripts/check-file-length.sh

clean:
	rm -rf bin

# Checks formulas/*.formula.json against a throwaway beads database.
# Not part of `make test`: needs bd on PATH and takes real wall-clock time.
check-formulas:
	scripts/check-formulas.sh

# Proves scripts/install.sh works from nothing in a clean container. Not part
# of build, test or lint: it needs docker and the network. Skips itself with
# exit 0 and prints "skipped: no docker" on a host without docker (the VPS
# must never run this).
check-bootstrap:
	scripts/check-bootstrap.sh
