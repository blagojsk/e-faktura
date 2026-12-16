#!/usr/bin/env bash
# What release.yml does for one language on this push, on stdout: `build <tag>` or `skip`; any failure exits non-zero.
#   EVENT_NAME  github.event_name; REF_NAME  the branch or tag pushed; SHA  the pushed commit.
#   PREFIX      the language's tag prefix, `v` (Java) or `golang/v` (Go); TAG_PATH  its directory, `java` or `golang`.
#   GH_REPO     owner/name of the repository; anything but blagojsk/e-faktura is a skip, so a fork or an old copy of
#               the history never tags or releases.
# A push to master tags the commit through next-version.sh (exit 3 means nothing new to tag), once the prefix has a
# tag: until then it is skipped, so the first release is a tag pushed by hand. A hand-pushed tag of this prefix must be
# on master and not yet released, and a tag of the other prefix is that language's own run.
# NEXT_VERSION, GH and GIT are replaced by the test.
set -euo pipefail

next="${NEXT_VERSION:-scripts/next-version.sh}"
gh="${GH:-gh}"
git="${GIT:-git}"

fail() {
  echo "::error::$1" >&2
  exit 1
}

prefix="${PREFIX:-}"
path="${TAG_PATH:?}"
case "$prefix" in
  v | golang/v) ;;
  *) fail "PREFIX is '$prefix', not v or golang/v." ;;
esac
tagre="^${prefix}[0-9]+\.[0-9]+\.[0-9]+\$"
anytagre='^(v|golang/v)[0-9]+\.[0-9]+\.[0-9]+$'

# Sets is_released to yes or no. A lookup that fails for any reason but a missing release fails the run.
# Not a command substitution: a fail inside one would end only its subshell.
released() {
  local out rc=0
  out=$("$gh" release view "$1" --json tagName 2>&1) || rc=$?
  if [ "$rc" = 0 ]; then
    is_released=yes
  elif [[ "$out" == *"release not found"* ]]; then
    is_released=no
  else
    fail "Could not look up the release of $1: $out"
  fi
}

case "${EVENT_NAME:?}" in
  push) ;;
  *) fail "Unexpected event ${EVENT_NAME}." ;;
esac
ref="${REF_NAME:?}"

if [ "${GH_REPO:-}" != blagojsk/e-faktura ]; then
  echo "${GH_REPO:-This repository} is not blagojsk/e-faktura: it releases nothing." >&2
  echo skip
  exit 0
fi

if [ "$ref" = master ]; then
  tags=$("$git" tag --list "${prefix}[0-9]*")
  if [ -z "$tags" ]; then
    echo "No ${prefix}X.Y.Z tag yet: the first release is a tag pushed by hand." >&2
    echo skip
    exit 0
  fi
  rc=0
  out=$("$next" --prefix "$prefix" --path "$path" --v0-breaking-minor --at "${SHA:?}" --push) || rc=$?
  case "$rc" in
    0)
      [[ "$out" =~ $tagre ]] || fail "next-version.sh printed '$out', not a ${prefix}X.Y.Z tag."
      echo "build $out"
      ;;
    3)
      if [ -z "$out" ]; then
        echo skip
      elif [[ ! "$out" =~ $tagre ]]; then
        fail "next-version.sh printed '$out', not a ${prefix}X.Y.Z tag."
      else
        released "$out"
        case "$is_released" in
          yes) echo skip ;;
          *) echo "build $out" ;;
        esac
      fi
      ;;
    *) fail "next-version.sh failed with exit $rc." ;;
  esac
  exit 0
fi

if [[ "$ref" =~ $tagre ]]; then
  "$git" merge-base --is-ancestor HEAD origin/master \
    || fail "$ref is not on master. Merge first, then tag the merge commit."
  released "$ref"
  [ "$is_released" = no ] || fail "$ref is released already. A release is immutable: tag a new version."
  echo "build $ref"
elif [[ "$ref" =~ $anytagre ]]; then
  echo skip
else
  fail "$ref is neither master nor a vX.Y.Z or golang/vX.Y.Z tag."
fi
