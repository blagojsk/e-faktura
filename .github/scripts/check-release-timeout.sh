#!/usr/bin/env bash
# Usage: check-release-timeout.sh [release.yml pom.xml] — fails unless the Java release job outlives Central's publish
# wait. The job is killed at its timeout-minutes, and a kill mid-publish leaves a version Central may still publish but
# no GitHub release; the job's own timeout must stay at least 10 minutes above java/pom.xml's waitMaxTime, so the build
# and the release steps around the wait have room. A step of that job may carry no timeout of its own: one on the
# publish step would cut the wait short. The arguments default to the repository's files.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
workflow="${1:-$root/.github/workflows/release.yml}"
pom="${2:-$root/java/pom.xml}"
fail() { echo "check-release-timeout: $1" >&2; exit 1; }

minutes=$(awk '
  /^  [a-z][a-z0-9-]*:/ { job = $1 }
  job == "java:" && /^    timeout-minutes:/ { print $2 }
' "$workflow")
steps=$(awk '
  /^  [a-z][a-z0-9-]*:/ { job = $1 }
  job == "java:" && /^      +(- )?timeout-minutes:/ { n++ }
  END { print n + 0 }
' "$workflow")
wait=$(sed -e 's/<!--.*-->//g' "$pom" | sed -n 's:.*<waitMaxTime>\(.*\)</waitMaxTime>.*:\1:p')

[[ "$minutes" =~ ^[0-9]+$ ]] || fail "the java job in $workflow needs one numeric timeout-minutes, got '${minutes}'"
[ "$steps" -eq 0 ] || fail "a step of the java job in $workflow has its own timeout-minutes; it could cut the publish"
[[ "$wait" =~ ^[0-9]+$ ]] || fail "$pom needs one numeric waitMaxTime, got '${wait}'"
[ $((minutes * 60)) -ge $((wait + 600)) ] \
  || fail "the java job times out at ${minutes} min, under Central's ${wait}s wait plus 10 min"
echo "ok   - the java job (${minutes} min) outlives Central's publish wait (${wait}s) by at least 10 min"
