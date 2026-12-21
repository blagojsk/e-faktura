#!/usr/bin/env bash
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
script="${RELEASE_TAG:-$here/release-tag.sh}"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
pass=0
fail=0
prefix=""
tpath=""
repo=blagojsk/e-faktura

# The fakes answer only the call the script must make, so a dropped flag fails every case that expects success.
fake_next() {
  {
    echo '#!/usr/bin/env bash'
    echo "want='--prefix $prefix --path $tpath --v0-breaking-minor --at abc123 --push'"
    echo '[ "$*" = "$want" ] || { echo "next-version called with $*" >&2; exit 9; }'
    echo "$1"
  } > "$work/next"
  chmod +x "$work/next"
}

fake_gh() {
  {
    echo '#!/usr/bin/env bash'
    echo "want='release view ${prefix}1.3.0 --json tagName'"
    echo '[ "$*" = "$want" ] || { echo "gh called with $*" >&2; exit 9; }'
    echo "$1"
  } > "$work/gh"
  chmod +x "$work/gh"
}

# Lists the tags in $work/tags for this prefix; any other call but the merge-base check fails.
fake_git() {
  {
    echo '#!/usr/bin/env bash'
    echo "if [ \"\$*\" = 'tag --list ${prefix}[0-9]*' ]; then cat '$work/tags'; exit 0; fi"
    echo '[ "$*" = "merge-base --is-ancestor HEAD origin/master" ] || { echo "git called with $*" >&2; exit 9; }'
    echo "$1"
  } > "$work/git"
  chmod +x "$work/git"
}

# An optional fifth argument is text the error must carry, so a message that sends the operator astray fails.
check() {
  local name=$1 ref=$2 want_out=$3 want_rc=$4 want_err=${5:-} out rc=0
  out=$(GH_REPO="$repo" EVENT_NAME=push REF_NAME="$ref" SHA=abc123 PREFIX="$prefix" TAG_PATH="$tpath" \
    NEXT_VERSION="$work/next" GH="$work/gh" GIT="$work/git" "$script" 2> "$work/err") || rc=$?
  [ "$rc" = 0 ] || rc=1
  local err_ok=yes
  [ -z "$want_err" ] || grep -qF -- "$want_err" "$work/err" || err_ok=no
  if [ "$out" = "$want_out" ] && [ "$rc" = "$want_rc" ] && [ "$err_ok" = yes ]; then
    pass=$((pass + 1))
  else
    fail=$((fail + 1))
    echo "FAIL: [$prefix] $name (got '$out', exit $rc, stderr: $(cat "$work/err"))"
  fi
}

suite() {
  prefix=$1
  tpath=$2
  local tag="${prefix}1.3.0" other=v1.2.3
  [ "$prefix" = v ] && other=golang/v1.2.3
  local released='echo "{\"tagName\":\"'"$tag"'\"}"'
  local unreleased='echo "release not found" >&2; exit 1'
  fake_gh "$unreleased"
  : > "$work/tags"
  fake_git 'exit 0'
  fake_next 'echo "next-version must not run" >&2; exit 9'
  check "a merge before the prefix's first tag is skipped" master skip 0 "pushed by hand"

  echo "${prefix}1.2.0" > "$work/tags"
  fake_next "echo $tag"
  check "a feature merge builds the new tag" master "build $tag" 0

  fake_next 'exit 3'
  check "a merge of only chores is skipped" master skip 0

  fake_next "echo $tag; exit 3"
  check "a re-run whose tag has no release builds it" master "build $tag" 0

  fake_gh "$released"
  check "a re-run whose tag is released is skipped" master skip 0

  fake_gh 'echo "HTTP 502" >&2; exit 1'
  check "a failed release lookup fails" master "" 1 "Could not look up"

  fake_gh "$unreleased"
  fake_next 'exit 1'
  check "next-version exit 1 fails" master "" 1

  fake_next "echo $tag; exit 2"
  check "next-version exit 2 fails" master "" 1

  fake_next 'echo oops'
  check "a tag that is not a version fails" master "" 1 "not a"

  fake_next "echo $other"
  check "the other language's tag from next-version fails" master "" 1 "not a"

  fake_git 'exit 1'
  check "a tag push off master fails" "$tag" "" 1 "not on master"

  fake_git 'exit 0'
  check "a tag push on master builds" "$tag" "build $tag" 0

  fake_gh "$released"
  check "a released tag push fails" "$tag" "" 1 "released already"

  fake_gh 'echo "HTTP 502" >&2; exit 1'
  check "a failed lookup on a tag push fails" "$tag" "" 1 "Could not look up"

  fake_git 'echo "git must not be asked" >&2; exit 9'
  check "the other language's tag is skipped" "$other" skip 0

  fake_git 'exit 0'
  fake_gh "$unreleased"
  check "a branch that is not master fails" topic "" 1 "neither master"
  check "a tag that is not a version fails on push" "${prefix}1.3" "" 1 "neither master"

  # Outside blagojsk/e-faktura nothing is asked and nothing is tagged, on a merge or on a tag push.
  fake_next 'echo "next-version must not run" >&2; exit 9'
  printf '#!/usr/bin/env bash\necho "git must not be asked" >&2\nexit 9\n' > "$work/git"
  fake_gh 'echo "gh must not be asked" >&2; exit 9'
  for repo in old-owner/e-faktura someone/e-faktura blagojsk/e-faktura-fork ""; do
    check "a merge in '$repo' is skipped" master skip 0 "releases nothing"
    check "a tag push in '$repo' is skipped" "$tag" skip 0 "releases nothing"
  done
  repo=blagojsk/e-faktura
  fake_git 'exit 0'

  local saved=$prefix
  for prefix in x v1 golang/ ""; do
    check "PREFIX '$prefix' fails" master "" 1 "not v or golang/v"
  done
  prefix=$saved
}

suite v java
suite golang/v golang

echo "release-tag: $pass passed, $fail failed"
[ "$fail" = 0 ]
