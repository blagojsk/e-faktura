#!/usr/bin/env bash
# Usage: test-check-columns.sh — self-test of check-columns.sh in a throwaway repo with a bare origin.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export HOME="$tmp/home" GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.test GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.test
mkdir -p "$HOME"

fails=0
ok() { echo "ok   - $1"; }
bad() { echo "FAIL - $1"; fails=$((fails + 1)); }
expect() { if [ "$2" = "$3" ]; then ok "$1"; else bad "$1 (expected '$2', got '$3')"; fi; }
run() { out=$("$@" 2>"$tmp/err") && rc=0 || rc=$?; }
rep() { perl -CSA -e 'print $ARGV[0] x $ARGV[1]' "$1" "$2"; }

git init -q --bare "$tmp/origin.git"
git -C "$tmp/origin.git" symbolic-ref HEAD refs/heads/master
git clone -q "$tmp/origin.git" "$tmp/repo" 2>/dev/null
cd "$tmp/repo"
git symbolic-ref HEAD refs/heads/master
rep x 200 > old.md; echo >> old.md
git add . && git commit -q -m "docs: old long line" && git push -q origin master
git fetch -q origin
cc="$here/check-columns.sh"

git checkout -q -b feat
rep "ж" 100 > cyr.md; echo >> cyr.md
rep x 120 > exact.sh; echo >> exact.sh
rep x 300 > big.ts; echo >> big.ts
mkdir -p db/migrations; rep x 300 > db/migrations/V1.sql; echo >> db/migrations/V1.sql
mkdir -p java; rep x 200 > java/mvnw; echo >> java/mvnw; rep x 200 > mvnw.cmd; echo >> mvnw.cmd
git add . && git commit -q -m "feat: files"
run "$cc"
expect "100 Cyrillic characters and exactly 120 pass; owned files skipped" 0 "$rc"

printf 'short\n%s\n' "$(rep ж 121)" > cyr2.md
git add . && git commit -q -m "docs: long cyrillic"
run "$cc"
expect "121 Cyrillic characters fail" 1 "$rc"
expect "offender line" "cyr2.md:2: 121 characters" "$out"

git reset -q --hard HEAD~1
printf '| a | b |\n|---|---|\n| %s | c |\n' "$(rep t 200)" > table.md
printf '| %s |\n' "$(rep t 200)" > table.sh
git add table.md && git commit -q -m "docs: wide table"
run "$cc"
expect "a Markdown table row is exempt" 0 "$rc"
git add table.sh && git commit -q -m "ci: pipe line"
run "$cc"
expect "a pipe-led line outside Markdown is checked" 1 "$rc"
expect "pipe offender" "table.sh:1: 204 characters" "$out"

git reset -q --hard HEAD~2
printf 'a\nb\n%s\n' "$(rep y 150)" >> exact.sh
run "$cc"
expect "uncommitted change is checked" 1 "$rc"
expect "uncommitted offender" "exact.sh:4: 150 characters" "$out"

git add exact.sh
run "$cc"
expect "staged change is checked" 1 "$rc"

run "$cc" origin/master 150
expect "max argument" 0 "$rc"

git checkout -q -- . 2>/dev/null || true
git reset -q --hard HEAD
rep z 130 > Makefile; echo >> Makefile
run "$cc"
expect "untracked is out of scope" 0 "$rc"
git add Makefile
run "$cc"
expect "Makefile is checked" 1 "$rc"

git reset -q --hard HEAD
rep z 130 > java/mvnw.sh; echo >> java/mvnw.sh
git add java/mvnw.sh
run "$cc"
expect "a name that only starts with mvnw is checked" 1 "$rc"

run "$cc" nosuchbase
expect "unknown base" 2 "$rc"

[ "$fails" -eq 0 ] && echo "all passed" || { echo "$fails failed"; exit 1; }
