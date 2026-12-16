#!/usr/bin/env bash
# Runs the Go tests with the race detector and a coverage profile, and fails when any package's statement
# coverage is below the floor: 90%, the line floor of the Java build's JaCoCo gate. Usage, from anywhere:
#
#   golang/scripts/coverage.sh            # the gate, as ./gate.sh runs it
#   RACE= golang/scripts/coverage.sh      # without -race, where cgo is not available (the race detector needs it)
#
# Two things are not measured, each for a stated reason:
#   - internal/testsupport is test fixtures that tests in several packages import; the Java test sources are not
#     measured either;
#   - signing/windows_store_windows.go is the Windows certificate store through CNG, which needs a certificate
#     with a private key in the current user's store that the gate's machine does not have. It is the counterpart of
#     the Java gate's exclusion of Pkcs11KeyStores, and it compiles only on Windows anyway.
set -euo pipefail

cd "$(dirname "$0")/.."
floor="${COVERAGE_FLOOR:-90}"
race="${RACE--race}"
case "$race" in
  "" | -race) ;;
  *) echo "coverage.sh: RACE must be empty or -race, got: $race" >&2; exit 2 ;;
esac
profile="$(mktemp)"
trap 'rm -f "$profile"' EXIT

# shellcheck disable=SC2086 # $race is a flag or nothing
go test -count=1 $race -covermode=atomic -coverprofile="$profile" ./...

module="$(go list -m)"
awk -v floor="$floor" -v module="$module/" '
  NR == 1 { next }
  {
    split($1, location, ":")
    file = location[1]
    if (file ~ /\/internal\/testsupport\// || file ~ /\/signing\/windows_store_windows\.go$/) next
    package = file
    sub(/\/[^\/]*$/, "", package)
    sub("^" module, "", package)
    if (package == module || package == substr(module, 1, length(module) - 1)) package = "."
    key = $1
    statements[key] = $2
    if ($3 > 0) hit[key] = 1
    packages[key] = package
  }
  END {
    for (key in statements) {
      total[packages[key]] += statements[key]
      if (key in hit) covered[packages[key]] += statements[key]
    }
    failed = 0
    for (p in total) {
      percent = 100 * covered[p] / total[p]
      status = percent + 1e-9 >= floor ? "ok  " : "FAIL"
      if (status == "FAIL") failed = 1
      printf "%s %-32s %6.1f%% of %d statements\n", status, p, percent, total[p]
    }
    if (failed) {
      printf "coverage below the %d%% floor\n", floor
      exit 1
    }
    printf "every package meets the %d%% floor\n", floor
  }
' "$profile" | sort -k2
exit "${PIPESTATUS[0]}"
