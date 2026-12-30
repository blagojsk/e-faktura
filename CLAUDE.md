# e-faktura — repository rules

## What this is

A client library for North Macedonia's UJP e-Faktura e-invoicing gateway in two maintained languages at full behavioural
parity: Go, the module `github.com/blagojsk/e-faktura/golang` in `golang/`, and Java, `net.simonovski:e-faktura` in
`java/` (packages `net.simonovski.efaktura.*`, Java 25, zero runtime dependencies, published to Maven Central). `docs/`,
`CLAUDE.md`, `gate.sh`, `scripts/`, `.github/` and the fixtures both suites read (`testdata/`) are at the root. **Read
`docs/specification-status.md` before touching `serialization/`, `transport/`, or anything marked `ProvisionalSpec`.**

## Two languages, one behaviour

- **A behaviour change lands in both languages on the same branch**, proven by a fixture in `testdata/` that both suites
  read (`golden/`, `cross/`, `keystores/`, `ujp/`).
- **A `ProvisionalSpec` marker (Go) or `@ProvisionalSpec` (Java) added, moved or removed on one side is added, moved or
  removed on the other in the same commit**, with the inventory in `docs/specification-status.md`.
- A divergence kept on purpose is recorded in `docs/languages.md`, never left undocumented. The Java public API does not
  break unless the commit says so with `!`.
- No test calls the live UJP service: Java uses the recording gateway or WireMock, Go `httptest`; both assert the wire,
  never only a round trip.
- **Fixtures are synthetic.** Never commit UJP's documents, its examples' parties or identifiers, or a real
  certificate. The keystores are throwaway test keys (`testdata/keystores/README.md`).

## Never, at all

**Nothing marked `ProvisionalSpec` (a paragraph beginning "ProvisionalSpec:" in an element's doc comment; the Java
library's `@ProvisionalSpec`), and no endpoint in `transport/endpoints.go`, may be promoted to verified without citing
the specific section of the official specification (efakturawiki.ujp.gov.mk's "API Спецификација") that confirms
it.** A sandbox account behaving as expected is evidence, not confirmation. Cite the section, update the field or
endpoint, remove its marker, and update `docs/specification-status.md` in the same change.

## Never, unless explicitly asked

- **Push a tag, or publish.** A merge into master is released by `release.yml` (Java `vX.Y.Z` to Maven Central, Go
  `golang/vX.Y.Z`). A version tag pushed by hand is a release too, and a Maven Central version can never be replaced.
- Add a module dependency to the Go module. It requires exactly one, `github.com/ebitengine/purego`, which
  `signing/pkcs11` uses to open a token vendor's PKCS#11 module without cgo; everything else is the standard library.
- Add a runtime dependency to the Java library. It has none; test dependencies only (JUnit, AssertJ, WireMock).
- Set a secret. The release workflow names the ones it reads; the maintainer sets them.

## Signing on another machine

The library supports signing where the key is: `transport.PreparedRequest` (prepare on the server, sign elsewhere,
send), PKCS#12, the Windows certificate store, and PKCS#11 tokens without cgo. Secrets and signatures are compared in
constant time (`crypto/subtle`, `MessageDigest.isEqual`), never with `==`.

## Before a commit

A new rule or invariant discovered while making a change belongs in the relevant `docs/` page in the same commit as
the code.

```bash
# every gate, in the background; read its exit code
mkdir -p logs && ./gate.sh > logs/check.log 2>&1
```

- **`./gate.sh --quick`** is the part without the long tests: formatting, vet, staticcheck, shellcheck and actionlint,
  the tests of the release and gate scripts, and lines of at most 120 characters in what a branch adds.
- **The heavy part** is the Go tests with the race detector, `mvn verify` and govulncheck. It waits for the machine's
  one lock (`scripts/gate-lock.sh`). Never two gates or Maven builds in one tree; read their own exit code.
- It needs JDK 25 (`JAVA_HOME_25`; found by itself on macOS), a C toolchain, for the race detector, and shellcheck and
  actionlint. Maven run by hand needs `JAVA_HOME` at JDK 25.
- **Floors, which only go up**: Go 90% of statements per package, except `internal/testsupport` and
  `signing/windows_store_windows.go` (`golang/scripts/coverage.sh`); Java 90% of lines and 80% of branches, except the
  PKCS#11 path, which needs a hardware token. A changed gate or floor is first seen failing on a deliberate violation.
- staticcheck and govulncheck run at pinned versions through `go run`, never from `go.mod`.
- A Go refusal is a typed error with the Java library's message (`docs/languages.md`). No signature in either language
  takes a consumer's domain type. Java here is plain: records, `final` parameters, no Lombok.

## From a branch to master

- Branch from master, with a pull request. Merge master in; never rebase or force-push. Conventional commits. No commit,
  pull request or file credits a tool. New behaviour comes with a test that fails without it. A slow or flaky test is
  fixed at its cause, never skipped or given a longer timeout. A comment gives only a reason that is not obvious, an
  invariant or a workaround.
- **Every pull request is reviewed by someone other than its author**, each finding is checked against the code before
  it is fixed or rejected, and the fixes are confirmed.
- **It merges only on the maintainer's explicit approval, for that branch at that commit**, once the gate passed there
  with current master in it and the review's findings are addressed, as a merge commit. A check that could not run has
  failed: name it when you ask.
- **GitHub runs only its security checks** (code and secret scanning, `dependency-review.yml`) and the release. They
  must have passed at that commit too, or the maintainer names and accepts what they found: read them before you ask.
  Dependency review sees only a version that a `pom.xml` or `go.mod` states for the package itself: not what a package
  brings along, not what an imported BOM sets, no action and no tool of `gate.sh`.
- GitHub opens a pull request by itself for a package with a known vulnerability. Its commit is a `build`, which
  releases nothing, so the raise ships with the next release. Where users cannot wait, raise it on a branch of our own
  as `fix(java)` or `fix(golang)` and close GitHub's. Every other dependency is raised by hand.
- Never commit or print a secret, an `.env` file, a database dump, personal data or a real certificate.

## Releases

Each language is versioned on its own from the conventional commits that touch its directory
(`scripts/next-version.sh --prefix v --path java`, `--prefix golang/v --path golang`). A push to master tags and
releases a language once it has a first tag; the first tag of each is pushed by hand, so the repository is pushed
without tags. Maven Central refuses to overwrite a version, so the workflow skips the deploy of a version that is
already on Central and only cuts the GitHub release (the safe re-run). A broken release needs the next version: a
releasable commit under `java/`, or a `Release-As: vX.Y.Z` footer on a commit under `java/` (`golang/vX.Y.Z` under
`golang/`). Only `blagojsk/e-faktura` tags or publishes: the workflow's jobs and `release-tag.sh` both check the
repository's name. The release build runs no tests, since the gate ran before the merge, and only it uses the Maven
profile `release`, which signs and publishes. A failed release is run again, never tagged again. Below 1.0.0 a breaking
change raises the minor, and a `!` on a ci, docs, chore, test, style or build commit raises nothing.
