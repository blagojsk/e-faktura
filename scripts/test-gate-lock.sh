#!/usr/bin/env bash
# Usage: test-gate-lock.sh — self-test of gate-lock.sh on a lock file of its own.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export HOME="$tmp/home" GATE_LOCK="$tmp/lock"
unset GATE_LOCK_HELD XDG_STATE_HOME
gl="$here/gate-lock.sh"

fails=0
ok() { echo "ok   - $1"; }
bad() { echo "FAIL - $1"; fails=$((fails + 1)); }
expect() { if [ "$2" = "$3" ]; then ok "$1"; else bad "$1 (expected '$2', got '$3')"; fi; }
run() { out=$("$@" 2>"$tmp/err") && rc=0 || rc=$?; }

run "$gl" echo first
expect "a missing lock file is created and the command runs" "0 first" "$rc $out"
[ -e "$tmp/lock" ] && ok "the lock file exists" || bad "the lock file exists"
expect "no error on stderr" "" "$(cat "$tmp/err")"

run "$gl" echo second
expect "an existing lock file works" "0 second" "$rc $out"

run "$gl" sh -c 'exit 7'
expect "the command's exit code is kept" 7 "$rc"

run "$gl" sh -c "$(printf '%q' "$gl") echo nested"
expect "a call inside a held gate runs directly" "0 nested" "$rc $out"

"$gl" sleep 2 &
holder=$!
for _ in $(seq 50); do [ -s "$tmp/gate.who" ] && break; sleep 0.1; done
start=$(date +%s)
run "$gl" echo after
waited=$(( $(date +%s) - start ))
wait "$holder"
expect "a second gate waits for the first" "0 after" "$rc $out"
grep -q "waiting for" "$tmp/err" && ok "it says what it waits for" || bad "it says what it waits for"
[ "$waited" -ge 1 ] && ok "it waited" || bad "it waited (${waited}s)"

run env GATE_LOCK="$tmp/newdir/sub/lock" "$gl" echo made
expect "a missing parent directory is created" "0 made" "$rc $out"

: > "$tmp/afile"
run env GATE_LOCK="$tmp/afile/lock" "$gl" echo x
expect "an uncreatable lock exits 75" 75 "$rc"
expect "the command did not run" "" "$out"
expect "one stderr line" 1 "$(wc -l < "$tmp/err" | tr -d ' ')"
grep -q "afile/lock" "$tmp/err" && ok "names the lock file" || bad "names the lock file"
grep -qF "mkdir -p $tmp/afile && touch $tmp/afile/lock" "$tmp/err" \
  && ok "names the command that creates it" || bad "names the command that creates it"
[ ! -e "$tmp/home/.local/state/gate/gate.lock" ] \
  && ok "no other lock path is used" || bad "no other lock path is used"

echo "pid 1: stale" > "$tmp/gate.who"
run "$gl" true
expect "a finished gate empties gate.who" "" "$(cat "$tmp/gate.who")"
echo "pid 1: stale" > "$tmp/gate.who"
run "$gl" sh -c 'exit 7'
expect "a failed gate empties gate.who" "" "$(cat "$tmp/gate.who")"
echo "pid 1: stale" > "$tmp/gate.who"
run "$gl" sh -c 'kill -9 $$'
expect "a killed gate empties gate.who" "" "$(cat "$tmp/gate.who")"

: > "$tmp/gate.who"
perl -MFcntl=:flock -e 'open(F, "<", $ARGV[0]); flock(F, LOCK_EX); sleep 2' "$tmp/lock" &
holder=$!
sleep 0.5
run "$gl" echo after
wait "$holder"
grep -q "waiting for another gate" "$tmp/err" && ok "an empty gate.who prints another gate" \
  || bad "an empty gate.who prints another gate"

mkdir -p "$tmp/copy-a" "$tmp/copy-b"
cp "$gl" "$tmp/copy-a/gate-lock.sh"
cp "$gl" "$tmp/copy-b/gate-lock.sh"
unset GATE_LOCK
state="$tmp/home/.local/state/gate"
"$tmp/copy-a/gate-lock.sh" sleep 2 &
holder=$!
for _ in $(seq 50); do [ -s "$state/gate.who" ] && break; sleep 0.1; done
start=$(date +%s)
run "$tmp/copy-b/gate-lock.sh" echo shared
waited=$(( $(date +%s) - start ))
wait "$holder"
expect "copies at different paths share the default lock and serialize" "0 shared" "$rc $out"
[ "$waited" -ge 1 ] && ok "the second copy waited" || bad "the second copy waited (${waited}s)"
[ -e "$state/gate.lock" ] && ok "the default lock is under HOME" || bad "the default lock is under HOME"
: > "$state/gate.who"
"$tmp/copy-a/gate-lock.sh" sleep 2 &
holder=$!
for _ in $(seq 50); do [ -s "$state/gate.who" ] && break; sleep 0.1; done
start=$(date +%s)
run env XDG_STATE_HOME="$tmp/xdg" "$tmp/copy-b/gate-lock.sh" echo xdg
waited=$(( $(date +%s) - start ))
wait "$holder"
expect "XDG_STATE_HOME set: the command runs" "0 xdg" "$rc $out"
[ "$waited" -ge 1 ] && ok "XDG_STATE_HOME set: it still queues on the HOME lock" \
  || bad "XDG_STATE_HOME set: it still queues on the HOME lock (${waited}s)"
[ ! -e "$tmp/xdg" ] && ok "XDG_STATE_HOME is never touched" || bad "XDG_STATE_HOME is never touched"

if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; exit 1; fi
