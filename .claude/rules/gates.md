# Gates, branches and releases

## Every check runs locally

- **GitHub runs no quality check, only its own security checks**: code scanning, secret scanning, and
  `dependency-review.yml`, which fails a pull request that brings in a package with a known vulnerability. It sees only
  a version that a `pom.xml` or `go.mod` states for the package itself: not what a Java package brings along, not a
  version that comes from an imported BOM, not an action, since ours are pinned by commit, and not the tools `gate.sh`
  pins. A pull request merges only once they have passed too: whoever asks for the approval reads them first, at that
  commit, and names any that failed or still runs. Dependency review follows GitHub's list of known vulnerabilities, so
  it may fail with no change of ours: then the package is updated, or the approver names the finding and accepts it. The
  only other workflow is the release (`release.yml`), on a push to master or a version tag. Tests, linters, type checks
  and scans run in the one gate command, `./gate.sh`.
- **The quick part runs on its own** (`./gate.sh --quick`): gofmt, vet, staticcheck, spotless, shellcheck and
  actionlint, the release-decision tests (`.github/scripts/test-release-tag.sh`), the check that the Java release job
  outlives Central's publish wait (`.github/scripts/check-release-timeout.sh`, with its test), the tests of the gate's
  own scripts (`scripts/test-*.sh`), and `scripts/check-columns.sh`, which fails a line the branch adds or changes that
  is over 120 characters in a file no formatter owns (a Markdown table row is exempt).
- **The heavy part** (the Go tests with the coverage floor, `mvn verify`, govulncheck) runs through
  `scripts/gate-lock.sh`, which holds one lock per machine (`$HOME/.local/state/gate/gate.lock`, whatever
  `XDG_STATE_HOME` says), so two heavy gates queue instead of starving each other.
- Run long gates in the background, output in `logs/*.log`, and read the exit code. A gate that could not run has
  failed: report it by name. Never two gate runs in one tree.
- When a gate or a coverage floor changes, show it failing on a deliberate violation before trusting it to pass.
- The gate runs on the branch with current master merged in (a merge, never a rebase).
- New behaviour comes with a test that fails without it. A slow or flaky test is fixed at its cause, never skipped or
  given a longer timeout.

## Commits and secrets

- No AI attribution anywhere: no `Co-Authored-By` trailer, no generated-by line in a commit, pull request or file.
- Never commit personal data, a database dump, an `.env` file, a credential or a real certificate. Never print a
  secret, in a log, a commit or a message.
- GitHub opens a pull request itself for a package with a known vulnerability and a fixed version, and for nothing else.
  It goes through the gate and the approver like any other. Every other dependency is bumped by hand, through the gate.
  GitHub's commit is a `build`, which releases nothing, so its raise ships with the next release. When the users of the
  library cannot wait for that, the raise is made on a branch of our own as a `fix(java)` or `fix(golang)` commit, and
  GitHub's pull request is closed.

## Branches and pull requests

- Branch from master; every branch has a pull request. Never rebase or force-push.
- Conventional commits (`feat`, `fix`, `docs`, `ci`, …): they decide the next version. A `!` or a `BREAKING CHANGE`
  footer on a ci, docs, chore, test, style or build commit bumps nothing.
- Every pull request gets an independent review before it merges: never by the change's author, each finding
  validated against the code before it is fixed or rejected, and a confirm round on the fixes.
- A branch merges into master only on the maintainer's explicit approval for that branch at that commit, after its gate
  passed there, its review is addressed, and GitHub's security checks passed or the approver accepted, by name, what
  they found. The merge is the pull request's merge commit.
- Lines are at most 120 characters in every file no formatter owns. Comments only when necessary: a non-obvious why,
  an invariant, a workaround.

## Releases

- A merge into master is a release for each language whose commits call for one: `scripts/next-version.sh` versions
  it from the conventional commits since that language's last tag, and the workflow tags the merge and builds it.
  Below 1.0.0, a breaking change bumps the minor.
- The first release of each language is a tag pushed by hand; until a language has a tag, a merge skips it.
- The build runs no tests: the gate ran before the merge. A failed release is re-run, never re-tagged; a fix is a
  new version.
