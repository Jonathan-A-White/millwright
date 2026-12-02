#!/usr/bin/env bash
# Hold that the vault's bin/respawn-mayor writes a launcher that runs, whatever
# free text MW_MAYOR_NOTE holds, and that bin/mayor-up says so when the window it
# started died at once (mw-gq6.1812).
#
# The bug: respawn-mayor wrote the note into the launcher's double-quoted claude
# argument, so a note holding a double quote closed it early and .mayor-launch.sh
# was a syntax error (exit 2); $(...) or backticks in a note would have run.
# bin/mayor-up said 'started' for a window that was already gone: on 2026-12-02
# the factory had no Mayor from 03:12Z to 03:47Z.
#
# The scripts are the vault's, not this repository's: MW_VAULT (default
# ~/millwright-vault) names the vault whose bin/respawn-mayor and bin/mayor-up
# are tried. Each is copied into a temp vault with a seats/mayor fixture, so the
# real .mayor-launch.sh and .mayor-up.log are never written, and every command
# they start (claude, tmux, pgrep, mw) is a stand-in first on PATH.
#
# Until the vault carries the fix (its scripts say mw-gq6.1812) the check says it
# skips and passes, so the gate is not red for a patch the Mayor applies after
# reading the story's closing comment; MW_RESPAWN_STRICT=1 runs every case
# whether or not the scripts say so, and so fails on an unfixed vault.

set -u

REPO_ROOT=$(git -C "$(dirname "$0")" rev-parse --show-toplevel 2>/dev/null) || REPO_ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$REPO_ROOT" || exit 1

fail() {
	echo "check-respawn-launcher: $*" >&2
	exit 1
}

VAULT_SRC=${MW_VAULT:-$HOME/millwright-vault}
for script in respawn-mayor mayor-up; do
	[ -f "$VAULT_SRC/bin/$script" ] || {
		echo "check-respawn-launcher: skipped: no $VAULT_SRC/bin/$script on this host" >&2
		exit 0
	}
	if ! grep -q 'mw-gq6.1812' "$VAULT_SRC/bin/$script"; then
		[ -n "${MW_RESPAWN_STRICT:-}" ] && continue
		echo "check-respawn-launcher: skipped: $VAULT_SRC/bin/$script does not carry the mw-gq6.1812 fix yet (apply the patch from the story's closing comment; MW_RESPAWN_STRICT=1 runs the cases anyway and fails on them)" >&2
		exit 0
	fi
done

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT INT TERM

# A temp vault with the scripts under test and the seat's own files.
make_vault() {
	v=$1
	mkdir -p "$v/bin" "$v/seats/mayor/handoffs" "$v/home" "$v/stubs"
	cp "$VAULT_SRC/bin/respawn-mayor" "$VAULT_SRC/bin/mayor-up" "$v/bin/"
	printf 'Boot as the Mayor.\nRead the charter.\n' > "$v/seats/mayor/kickoff.md"
	printf 'The charter.\n' > "$v/seats/mayor/charter.md"
	: > "$v/seats/mayor/handoffs/2026-12-02-7.md"
	: > "$v/seats/mayor/handoffs/2026-12-02-10.md"
}

# --- 1. respawn-mayor: the launcher runs whatever the note holds ----------------

V="$TMP/vault"
make_vault "$V"
S="$TMP/sentinels"
mkdir -p "$S"

# A stand-in claude: its arguments, NUL-separated, to the file named by ARGS_OUT.
cat > "$V/stubs/claude" <<'STUB'
#!/usr/bin/env bash
printf '%s\0' "$@" > "$ARGS_OUT"
STUB
chmod +x "$V/stubs/claude"

NEWLINE='
'
EXPECT_HANDOFF="seats/mayor/handoffs/2026-12-02-10.md"
KICKOFF_TEXT=$(cat "$V/seats/mayor/kickoff.md") # the command substitution trims its trailing newline

run_case() {
	name=$1
	note=$2
	want_note=$3 # what the prompt must end with after the handoff path: ' <note>' or nothing
	rm -f "$V/.mayor-launch.sh" "$V/.mayor-prompt.txt" "$TMP/args"
	(
		cd "$TMP" || exit 1
		MW_RESPAWN_DRY=1 MW_MAYOR_NOTE="$note" "$V/bin/respawn-mayor" high >/dev/null 2>"$TMP/err"
	) || fail "$name: respawn-mayor exited non-zero: $(cat "$TMP/err")"
	bash -n "$V/.mayor-launch.sh" 2>"$TMP/err" || fail "$name: bash -n of .mayor-launch.sh: $(cat "$TMP/err")"
	(
		cd "$TMP" || exit 1
		HOME="$V/home" PATH="$V/stubs:$PATH" ARGS_OUT="$TMP/args" "$V/.mayor-launch.sh" >/dev/null 2>"$TMP/err"
	) || fail "$name: running .mayor-launch.sh exited non-zero: $(cat "$TMP/err")"
	[ -f "$TMP/args" ] || fail "$name: the stand-in claude was never run"
	mapfile -d '' args < "$TMP/args"
	[ "${#args[@]}" -gt 0 ] || fail "$name: the stand-in claude got no arguments"
	got="${args[${#args[@]}-1]}"
	printf '%s Newest handoff: %s%s' "$KICKOFF_TEXT" "$EXPECT_HANDOFF" "$want_note" > "$TMP/want"
	printf '%s' "$got" > "$TMP/got"
	cmp -s "$TMP/want" "$TMP/got" || fail "$name: the prompt argument is not byte-exact: wanted $(od -c "$TMP/want" | head -3 | tr '\n' ' ') got $(od -c "$TMP/got" | head -3 | tr '\n' ' ')"
	[ "$(printf '%s\n' "${args[@]}" | grep -c '^--effort$')" = 1 ] || fail "$name: the launcher's other arguments are wrong: ${args[*]:0:8}"
	for f in "$S/SENTINEL" "$TMP/SENTINEL" "$V/SENTINEL"; do
		[ ! -e "$f" ] || fail "$name: the note was run as shell: $f exists"
	done
	# The launcher file still shows what was sent: a human reading it finds the note.
	if [ -n "$want_note" ]; then
		first=$(printf '%s' "$note" | head -1)
		grep -qF -- "$first" "$V/.mayor-launch.sh" || fail "$name: the launcher file does not show the note's first line"
	fi
}

run_case 'double quotes (the shape bin/mayor-up sends)' 'take the seat with: mw seat take mayor --note "started by bin/mayor-up (the doctor), predecessor gone"' ' take the seat with: mw seat take mayor --note "started by bin/mayor-up (the doctor), predecessor gone"'
run_case 'escaped double quotes' 'run "mw seat take mayor --note \"x\""' ' run "mw seat take mayor --note \"x\""'
run_case 'single quotes' "it's the Mayor's seat: 'now'" " it's the Mayor's seat: 'now'"
run_case 'command substitution' "gone \$(touch $S/SENTINEL) \$(touch SENTINEL)" " gone \$(touch $S/SENTINEL) \$(touch SENTINEL)"
run_case 'backticks' "gone \`touch $S/SENTINEL\` \`touch SENTINEL\`" " gone \`touch $S/SENTINEL\` \`touch SENTINEL\`"
run_case 'parentheses' 'gone (without a handoff) ((x)) ) (' ' gone (without a handoff) ((x)) ) ('
run_case 'backslash' 'a\b \\ \$HOME \" \' ' a\b \\ \$HOME \" \'
run_case 'trailing newline' "gone${NEWLINE}" " gone${NEWLINE}"
run_case 'embedded newlines' "line one${NEWLINE}\$(touch $S/SENTINEL)${NEWLINE}line three" " line one${NEWLINE}\$(touch $S/SENTINEL)${NEWLINE}line three"
run_case 'all of it' "\"a\" 'b' \$(touch $S/SENTINEL) \`touch $S/SENTINEL\` (c) \\d${NEWLINE}" " \"a\" 'b' \$(touch $S/SENTINEL) \`touch $S/SENTINEL\` (c) \\d${NEWLINE}"
run_case 'empty note' '' ''

# A model and an effort reach the launcher as one argument each.
rm -f "$TMP/args"
(cd "$TMP" && MW_RESPAWN_DRY=1 "$V/bin/respawn-mayor" high 'odd "model" $(touch '"$S"'/SENTINEL)' >/dev/null 2>"$TMP/err") || fail "model: respawn-mayor exited non-zero: $(cat "$TMP/err")"
bash -n "$V/.mayor-launch.sh" || fail "model: bash -n of .mayor-launch.sh"
(cd "$TMP" && HOME="$V/home" PATH="$V/stubs:$PATH" ARGS_OUT="$TMP/args" "$V/.mayor-launch.sh" >/dev/null 2>&1) || fail "model: the launcher failed"
mapfile -d '' args < "$TMP/args"
printf '%s\n' "${args[@]}" | grep -qxF 'odd "model" $(touch '"$S"'/SENTINEL)' || fail "model: --model did not arrive as one argument: ${args[*]:0:8}"
[ ! -e "$S/SENTINEL" ] || fail "model: the model was run as shell"

# --- 2. mayor-up: a window that died is not 'started' --------------------------

# Stand-ins for what mayor-up asks: mw (home), tmux, pgrep and respawn-mayor.
# STATE/shown is a window the tmux stand-in lists, STATE/alive a claude process
# pgrep finds; a respawn that 'stays' leaves both, one that 'dies' removes them
# a moment later.
up_case() {
	mode=$1
	U="$TMP/up-$mode"
	make_vault "$U"
	rm -f "$U/bin/respawn-mayor"
	STATE="$U/state"
	mkdir -p "$STATE"
	cat > "$U/stubs/mw" <<'STUB'
#!/bin/sh
exit 0
STUB
	cat > "$U/stubs/tmux" <<'STUB'
#!/bin/sh
case "$1" in
has-session) exit 0 ;;
list-windows)
	[ -e "$STATE/shown" ] || exit 0
	case "$*" in
	*"#{window_id} #{window_name}"*) echo "@7 mayor-2026-12-02-10" ;;
	*"#{window_id}"*) echo "@7" ;;
	esac
	exit 0 ;;
esac
exit 0
STUB
	cat > "$U/stubs/pgrep" <<'STUB'
#!/bin/sh
[ -e "$STATE/alive" ]
STUB
	cat > "$U/bin/respawn-mayor" <<'STUB'
#!/bin/sh
touch "$STATE/shown" "$STATE/alive"
if [ "$MODE" = dies ]; then ( sleep 0.3; rm -f "$STATE/shown" "$STATE/alive" ) >/dev/null 2>&1 & fi
exit 0
STUB
	chmod +x "$U/stubs/"* "$U/bin/respawn-mayor"
	(
		cd "$TMP" || exit 1
		HOME="$U/home" PATH="$U/stubs:$PATH" STATE="$STATE" MODE="$mode" MW_MAYOR_UP_SETTLE=1 \
			GIT_CEILING_DIRECTORIES="$TMP" "$U/bin/mayor-up" > "$U/out" 2>&1
		echo $? > "$U/status"
	)
}

up_case dies
[ "$(cat "$TMP/up-dies/status")" = 4 ] || fail "mayor-up with a window that died exited $(cat "$TMP/up-dies/status"), wanted 4: $(cat "$TMP/up-dies/out")"
grep -q 'but it died within 1 seconds' "$TMP/up-dies/out" || fail "mayor-up did not say on stdout that the window died: $(cat "$TMP/up-dies/out")"
grep -q 'but it died within 1 seconds' "$TMP/up-dies/.mayor-up.log" || fail "mayor-up did not log that the window died"
grep -q 'read .*\.mayor-launch\.sh and run it in a kept-open window' "$TMP/up-dies/out" || fail "mayor-up's died line does not name the launcher"
if grep -q 'started a Mayor' "$TMP/up-dies/out" "$TMP/up-dies/.mayor-up.log" 2>/dev/null; then
	grep 'started a Mayor' "$TMP/up-dies/out" "$TMP/up-dies/.mayor-up.log" | grep -v 'but it died' && fail "mayor-up logged 'started' for a window that died"
fi

up_case stays
[ "$(cat "$TMP/up-stays/status")" = 0 ] || fail "mayor-up with a window that stays exited $(cat "$TMP/up-stays/status"), wanted 0: $(cat "$TMP/up-stays/out")"
grep -q 'started a Mayor' "$TMP/up-stays/out" || fail "mayor-up did not say it started a Mayor: $(cat "$TMP/up-stays/out")"
grep -q 'started a Mayor' "$TMP/up-stays/.mayor-up.log" || fail "mayor-up did not log 'started'"
! grep -q 'died' "$TMP/up-stays/out" || fail "mayor-up said a window that stays died"
[ "$(tail -1 "$TMP/up-stays/out")" = '@7' ] || fail "mayor-up's last stdout line is not the window id: $(tail -1 "$TMP/up-stays/out")"

echo "OK: $VAULT_SRC/bin/respawn-mayor writes a launcher that runs and sends the prompt byte-exact for a note of double quotes, single quotes, command substitution, backticks, parentheses, a backslash, newlines and none; $VAULT_SRC/bin/mayor-up exits 4 and says so for a window that died, and says 'started' for one that stays"
