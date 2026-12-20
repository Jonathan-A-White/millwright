#!/bin/sh
# Hold that no new real-time wait reaches a *_test.go file (mw-t5shinh.52, the
# sweep of the rule Lampas built in mw-t5shinh.6). A test that sleeps, or waits
# on a literal real-time bound, fails on a loaded host: mw-gq6.897, mw-gq6.921
# and mw-gq6.1030 were each closed as a one-off fix and the next one failed
# later. The shapes counted:
#
#   - time.Sleep(
#   - time.After(, time.NewTimer( and context.WithTimeout( on a line that also
#     names a literal duration (time.Millisecond, time.Second, ...).
#
# The ones already there are counted per file in scripts/test-sleeps-baseline.txt
# ("<path> <count>" lines; # starts a comment). A file holding more than its
# baseline count is refused, naming every unmarked one in it. A line is marked,
# and not counted, when it or the line above carries
#
#   // a real-time wait: <reason>
#
# ('// a real-time hold: <reason>' counts too; the reason must not be empty). Fix
# a new one in this order: wait on the condition; inject a fake clock; only for
# a window in which nothing must happen, mark it. Lines that are only a comment,
# and files that are not *_test.go, are not read.
#
# A file below its baseline count passes with a note: lower its line in the
# baseline (scripts/check-test-sleeps.sh --print writes the whole file anew) so
# the room it left is not taken by a new one.
#
# Reads only the tree: the repository this script is in, or the directory named
# by its last argument (the tests run it on throwaway directories). Writes
# nothing; --print prints the baseline the tree holds now.

set -eu

PRINT=0
if [ "${1:-}" = "--print" ]; then
	PRINT=1
	shift
fi

if [ $# -ge 1 ]; then
	ROOT=$1
else
	ROOT=$(cd "$(dirname "$0")/.." && pwd)
fi
cd "$ROOT"

BASELINE=scripts/test-sleeps-baseline.txt

uses=$(mktemp)
trap 'rm -f "$uses"' EXIT

# One line per unmarked wait: "<path>:<line>: <code>". A file's count is its
# number of lines here.
find . \( -name .git -o -name node_modules -o -name vendor \) -prune -o \
	-type f -name '*_test.go' -print | sed 's|^\./||' | LC_ALL=C sort |
	xargs -r awk '
		FNR == 1 { prevmark = 0 }
		{
			code = $0
			sub(/^[ \t]+/, "", code)
			mark = (code ~ /\/\/ a real-time (wait|hold):[ \t]*[^ \t]/)
			if (code ~ /^\/\//) {
				prevmark = mark
				next
			}
			hit = 0
			if (code ~ /time\.Sleep\(/) hit = 1
			if (code ~ /(time\.After|time\.NewTimer|context\.WithTimeout)\(/ &&
			    code ~ /time\.(Nanosecond|Microsecond|Millisecond|Second|Minute|Hour)/) hit = 1
			if (hit && !mark && !prevmark) print FILENAME ":" FNR ": " code
			prevmark = mark
		}
	' >"$uses"

if [ "$PRINT" = 1 ]; then
	echo "# Real-time waits in *_test.go (time.Sleep(, and time.After(, time.NewTimer("
	echo "# or context.WithTimeout( with a literal duration) that"
	echo "# scripts/check-test-sleeps.sh lets pass, by file: \"<path> <count>\"."
	echo "# Written by scripts/check-test-sleeps.sh --print. Lower a count when a wait"
	echo "# is fixed; never raise one (fix the wait, or mark it '// a real-time wait: <reason>')."
	cut -d: -f1 "$uses" | uniq -c | awk '{ print $2 " " $1 }'
	exit 0
fi

if [ ! -f "$BASELINE" ]; then
	echo "check-test-sleeps: $BASELINE is missing; scripts/check-test-sleeps.sh --print writes it" >&2
	exit 1
fi

awk -v baseline="$BASELINE" '
	FILENAME == baseline {
		if ($0 ~ /^[ \t]*(#|$)/) next
		base[$1] = $2 + 0
		next
	}
	{
		path = $0
		sub(/:.*/, "", path)
		count[path]++
		line[path] = line[path] "  " $0 "\n"
	}
	END {
		bad = 0
		for (p in count) {
			if (count[p] > base[p] + 0) {
				if (!bad) {
					print "check-test-sleeps: a new real-time wait in a test. It makes the test fail on a loaded host. Fix it in this order:" > "/dev/stderr"
					print "  1. wait on the condition (poll for it, or block on a channel it closes);" > "/dev/stderr"
					print "  2. inject a fake clock (the use case'"'"'s Now or clock field) and step it;" > "/dev/stderr"
					print "  3. only for a window in which nothing must happen, mark the line (or the line above) '"'"'// a real-time wait: <reason>'"'"'." > "/dev/stderr"
					print "Not a shorter or longer bound. The waits found (a file over its baseline lists all of its unmarked ones):" > "/dev/stderr"
				}
				bad = 1
				printf "  %s: %d unmarked, the baseline (%s) allows %d\n%s", p, count[p], baseline, base[p] + 0, line[p] > "/dev/stderr"
			}
		}
		for (p in base) {
			if (count[p] + 0 < base[p]) {
				printf "check-test-sleeps: note: %s has %d, under its baseline of %d; lower it in %s\n", p, count[p] + 0, base[p], baseline
			}
		}
		if (bad) exit 1
	}
' "$BASELINE" "$uses"
echo "check-test-sleeps: ok"
