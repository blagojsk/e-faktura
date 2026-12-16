#!/usr/bin/env bash
# Usage: test-next-version.sh — self-test of next-version.sh in a throwaway repo with a bare origin.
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

git init -q --bare "$tmp/origin.git"
git -C "$tmp/origin.git" symbolic-ref HEAD refs/heads/master
git clone -q "$tmp/origin.git" "$tmp/repo" 2>/dev/null
cd "$tmp/repo"
git symbolic-ref HEAD refs/heads/master
echo a > a && git add a && git commit -q -m "feat: first"
git tag -a v1.9.0 -m v1.9.0
git tag -a golang/v0.3.0 -m golang/v0.3.0
git push -q origin master --tags
echo b > b && git add b && git commit -q -m "feat: second" && git push -q origin master
nv="$here/next-version.sh"

run "$nv"
expect "computed minor bump" "v1.10.0" "$out"
run "$nv" --as 2.0.0
expect "--as replaces the version" "v2.0.0" "$out"
grep -q "Computed v1.10.0; using v2.0.0" "$tmp/err" && ok "computed version reported" || bad "computed version reported"
run "$nv" --as 1.9.0
expect "--as equal to latest tag refused" 2 "$rc"
run "$nv" --as 1.2.0
expect "--as below latest tag refused" 2 "$rc"
run "$nv" --as 1.9
expect "--as needs three parts" 2 "$rc"
run "$nv" --as 08.0.0
expect "--as rejects leading zeros" 2 "$rc"
run "$nv" --as 2.00.0
expect "--as rejects leading zeros in any part" 2 "$rc"
run "$nv" --as v2.0.0
expect "--as rejects a prefix" 2 "$rc"
run "$nv" --as 1.9.x
expect "--as rejects non-numbers" 2 "$rc"
run "$nv" --as 1.10.0
expect "--as may equal the computed version" "v1.10.0" "$out"
run "$nv" --prefix golang/v
expect "prefix computed" "golang/v0.4.0" "$out"
run "$nv" --prefix golang/v --as 0.10.0
expect "prefix with --as, numeric compare" "golang/v0.10.0" "$out"
run "$nv" --prefix golang/v --as 0.2.9
expect "prefix with lower --as refused" 2 "$rc"

run "$nv" --push --as 1.9.1
expect "--push with --as" "v1.9.1" "$out"
expect "tag reached the scratch origin" "refs/tags/v1.9.1" \
  "$(git ls-remote --tags origin v1.9.1 | awk '{print $2}')"
run "$nv"
expect "origin/master tagged already" 3 "$rc"

fresh() {
  rm -rf "$tmp/o2.git" "$tmp/r2"
  git init -q --bare "$tmp/o2.git"
  git -C "$tmp/o2.git" symbolic-ref HEAD refs/heads/master
  git clone -q "$tmp/o2.git" "$tmp/r2" 2>/dev/null
  cd "$tmp/r2"
  git symbolic-ref HEAD refs/heads/master
  echo a > a && git add a && git commit -q -m "feat: first" && git tag -a v1.0.0 -m v1.0.0
  git push -q origin master --tags
}
commit() { echo "$RANDOM" >> f && git add f && git commit -q -m "$1" && git push -q origin master; }

fresh; commit "ci!: gates run locally"
run "$nv"
expect "a ci! commit alone releases nothing" 3 "$rc"
commit "feat: new screen"
run "$nv"
expect "ci! with a feat is a minor bump" "v1.1.0" "$out"
fresh; commit "$(printf 'docs: rewrite\n\nBREAKING CHANGE: the old page is gone')"
run "$nv"
expect "a BREAKING CHANGE footer on docs releases nothing" 3 "$rc"
commit "$(printf 'fix: parser\n\nBREAKING CHANGE: input format changed')"
run "$nv"
expect "a BREAKING CHANGE footer on a fix is a major bump" "v2.0.0" "$out"
fresh; commit "refactor(api)!: rename endpoints"
run "$nv"
expect "a scoped breaking refactor is a major bump" "v2.0.0" "$out"

fresh; commit "fix: a bug"
printf '#!/bin/sh\nexit 1\n' > "$tmp/o2.git/hooks/pre-receive" && chmod +x "$tmp/o2.git/hooks/pre-receive"
run "$nv" --push
expect "a refused push fails" 1 "$rc"
expect "a refused push leaves no local tag" "" "$(git tag -l v1.0.1)"
rm "$tmp/o2.git/hooks/pre-receive"
run "$nv" --push
expect "the retry pushes the tag" "v1.0.1" "$out"

fresh; mkdir java golang
commit_in() {
  mkdir -p "$1" && echo "$RANDOM" >> "$1/f" && git add "$1" && git commit -q -m "$2" && git push -q origin master
}
commit_in golang "fix: go only"
run "$nv" --prefix v --path java
expect "--path: a fix outside the path releases nothing" 3 "$rc"
grep -q "under java" "$tmp/err" && ok "--path: the refusal names the path" || bad "--path: the refusal names the path"
run "$nv" --prefix v
expect "no --path: the same fix is a patch bump" "v1.0.1" "$out"
run "$nv" --prefix v --path golang
expect "--path: a fix under the path is a patch bump" "v1.0.1" "$out"
commit_in java "feat: java feature"
run "$nv" --prefix v --path java
expect "--path: a feat under the path is a minor bump" "v1.1.0" "$out"
commit_in java "docs: java notes"
run "$nv" --prefix v --path java
expect "--path: a docs commit under the path adds nothing" "v1.1.0" "$out"
run "$nv" --prefix v --path golang --path java
expect "--path repeats" "v1.1.0" "$out"
commit_in golang "feat!: go breaking"
run "$nv" --prefix v --path java
expect "--path: a breaking change outside the path is ignored" "v1.1.0" "$out"
commit_in java "feat!: java breaking"
run "$nv" --prefix v --path java
expect "--path: a breaking change under the path is a major bump" "v2.0.0" "$out"
run "$nv"
expect "no --path: all commits count" "v2.0.0" "$out"
rm -rf "$tmp/o3.git" "$tmp/r3"
git init -q --bare "$tmp/o3.git"
git -C "$tmp/o3.git" symbolic-ref HEAD refs/heads/master
git clone -q "$tmp/o3.git" "$tmp/r3" 2>/dev/null
cd "$tmp/r3"
git symbolic-ref HEAD refs/heads/master
commit_in golang "feat: go first"
run "$nv" --first 0.1.0 --path java
expect "--first ignores the path" "v0.1.0" "$out"
fresh; git tag -a v0.4.0 -m v0.4.0; git push -q origin v0.4.0
git tag -d v1.0.0 >/dev/null; git push -q origin :refs/tags/v1.0.0
commit_in java "feat!: java breaking"
run "$nv" --path java
expect "--path: a breaking change under 1.0.0 is a major bump" "v1.0.0" "$out"
run "$nv" --path java --v0-breaking-minor
expect "--path with --v0-breaking-minor is a minor bump" "v0.5.0" "$out"

fresh; commit "$(printf 'docs: notes\n\nRelease-As: v1.5.0')"
run "$nv"
expect "Release-As releases even a docs commit" "v1.5.0" "$out"
commit "$(printf 'fix: x\n\n  release-as :  v1.6.0  ')"
run "$nv"
expect "Release-As: case-insensitive key, blanks trimmed, the highest wins" "v1.6.0" "$out"
run "$nv" --as 3.0.0
expect "--as overrides Release-As" "v3.0.0" "$out"
fresh; commit "$(printf 'fix: x\n\nRelease-As: golang/v0.5.0')"
run "$nv"
expect "Release-As of another prefix is ignored" "v1.0.1" "$out"
grep -q "no tag has prefix golang/v" "$tmp/err" && ok "an unknown prefix is warned" || bad "an unknown prefix is warned"
fresh; commit "$(printf 'fix: x\n\nRelease-As: v0.9.0')"
run "$nv"
expect "Release-As not above the latest tag is ignored" "v1.0.1" "$out"
grep -q "is not above v1.0.0" "$tmp/err" && ok "a low Release-As is warned" || bad "a low Release-As is warned"
fresh; commit "$(printf 'fix: x\n\nRelease-As: 1.2.0')"
run "$nv"
expect "a malformed Release-As exits 2" 2 "$rc"
run "$nv" --as 1.3.0
expect "--as skips a malformed Release-As" "v1.3.0" "$out"

fresh; commit "fix: a"; at=$(git rev-parse HEAD); commit "feat: b"
run "$nv" --at "$at"
expect "--at counts only the commits up to it" "v1.0.1" "$out"
run "$nv" --at "$at" --push
expect "--at --push tags that commit" "$at" "$(git rev-parse 'v1.0.1^{commit}')"
run "$nv" --at "$at"
expect "--at a released commit exits 3" 3 "$rc"
expect "--at a released commit prints its tag" "v1.0.1" "$out"
run "$nv"
expect "the tip counts from the new tag" "v1.1.0" "$out"
git checkout -q -b side
echo "$RANDOM" >> f && git add f && git commit -q -m "feat!: side"
run "$nv" --at HEAD
expect "--at off origin/master previews its merge" "v2.0.0" "$out"
run "$nv" --at HEAD --push
expect "--at off origin/master refuses --push" 2 "$rc"
git checkout -q master

[ "$fails" -eq 0 ] && echo "all passed" || { echo "$fails failed"; exit 1; }
