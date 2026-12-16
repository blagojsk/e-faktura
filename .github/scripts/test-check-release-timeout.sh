#!/usr/bin/env bash
# Usage: test-check-release-timeout.sh — self-test of check-release-timeout.sh on edited copies of the real files.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
root=$(cd "$here/../.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
check="$here/check-release-timeout.sh"

fails=0
ok() { echo "ok   - $1"; }
bad() { echo "FAIL - $1"; fails=$((fails + 1)); }
# case <name> <expected exit> <sed for release.yml> <sed for pom.xml>
case_() {
  sed -e "$3" "$root/.github/workflows/release.yml" > "$tmp/release.yml"
  sed -e "$4" "$root/java/pom.xml" > "$tmp/pom.xml"
  "$check" "$tmp/release.yml" "$tmp/pom.xml" > /dev/null 2>&1 && rc=0 || rc=$?
  if [ "$rc" = "$2" ]; then ok "$1"; else bad "$1 (expected exit $2, got $rc)"; fi
}
java_job='/^  java:$/,/^  [a-z-]*:$/'

case_ "the repository's files pass" 0 '' ''
case_ "a job under the wait plus 10 min fails" 1 "${java_job}s/^    timeout-minutes: .*/    timeout-minutes: 39/" ''
case_ "a longer wait fails" 1 '' 's:<waitMaxTime>1800<:<waitMaxTime>3600<:'
case_ "no waitMaxTime fails" 1 '' '/<waitMaxTime>/d'
case_ "a commented-out waitMaxTime on its own line is not read" 0 '' \
  's:<waitMaxTime>1800</waitMaxTime>:<!-- <waitMaxTime>3600</waitMaxTime> -->\n<waitMaxTime>1800</waitMaxTime>:'
case_ "a non-numeric job timeout fails" 1 \
  "${java_job}s/^    timeout-minutes: .*/    timeout-minutes: \${{ vars.JAVA_TIMEOUT }}/" ''
case_ "no job timeout fails" 1 "${java_job}{/^    timeout-minutes:/d;}" ''
case_ "a step timeout in the java job fails" 1 \
  "${java_job}s/^      - name: Set the release version and publish to Maven Central/&\\n        timeout-minutes: 20/" ''
case_ "another job's timeout is not read" 0 \
  '/^  go:$/,/^  [a-z-]*:$/s/^    timeout-minutes: .*/    timeout-minutes: 1/' ''

if [ "$fails" -eq 0 ]; then echo "all passed"; else echo "$fails failed"; exit 1; fi
