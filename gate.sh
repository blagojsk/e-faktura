#!/usr/bin/env bash
# Every gate, as GitHub runs only the release and its own security checks:
#   mkdir -p logs && ./gate.sh > logs/check.log 2>&1
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")"
mkdir -p logs
step() { printf '\n==> %s\n' "$*"; }

JAVA_HOME=${JAVA_HOME_25:-$(/usr/libexec/java_home -v 25 2>/dev/null || true)}
if [ -z "$JAVA_HOME" ]; then echo "no JDK 25 found: set JAVA_HOME_25"; exit 1; fi
export JAVA_HOME

if [ "${1:-}" != --heavy ]; then
  step "gofmt, vet, staticcheck"
  unformatted=$(cd golang && "$(go env GOROOT)/bin/gofmt" -l .)
  if [ -n "$unformatted" ]; then echo "gofmt would rewrite:"; echo "$unformatted"; exit 1; fi
  (cd golang && go vet ./... && go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...)

  step "spotless (java)"
  (cd java && ./mvnw -B -q spotless:check)

  step "shell scripts and workflows"
  scripts=()
  while IFS= read -r f; do
    if [[ "$f" == *.sh ]] || head -n 1 "$f" | grep -qE '^#!(/usr/bin/env )?(/bin/)?(ba)?sh( |$)'; then
      scripts+=("$f")
    fi
  done < <(git ls-files)
  shellcheck -x -S warning "${scripts[@]}"
  actionlint -shellcheck="shellcheck -S warning"

  step "release decision and the gate scripts"
  .github/scripts/test-release-tag.sh
  .github/scripts/check-release-timeout.sh
  .github/scripts/test-check-release-timeout.sh
  scripts/test-next-version.sh
  scripts/test-check-columns.sh
  scripts/test-gate-lock.sh

  step "line length"
  scripts/check-columns.sh

  if [ "${1:-}" = --quick ]; then exit 0; fi
  exec scripts/gate-lock.sh ./gate.sh --heavy
fi

step "go test -race with the coverage floor"
(cd golang && RACE=-race bash scripts/coverage.sh)

step "mvn verify (java: tests, JaCoCo 90% line and 80% branch)"
(cd java && ./mvnw -B verify)

step "govulncheck"
(cd golang && go run golang.org/x/vuln/cmd/govulncheck@v1.9.0 ./...)

step "every gate passed"
