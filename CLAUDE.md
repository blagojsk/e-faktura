# e-faktura — repository rules

## What this is

A client library for North Macedonia's UJP e-Faktura e-invoicing gateway in two maintained languages at full
behavioural parity: Go, the module `github.com/blagojsk/e-faktura/golang` in `golang/`, and Java,
`net.simonovski:e-faktura` in `java/` (packages `net.simonovski.efaktura.*`, Java 25, zero runtime dependencies,
published to Maven Central). `docs/`, `CLAUDE.md`, `gate.sh`, `scripts/`, `.github/`, `.claude/` and the fixtures both
suites read (`testdata/`) are at the root. **Read `docs/specification-status.md` before touching `serialization/`,
`transport/`, or anything marked `ProvisionalSpec`.**

## Two languages, one behaviour

- **A behaviour change lands in both languages on the same branch**, proven by a fixture in `testdata/` that both suites
  read (`golden/`, `cross/`, `keystores/`, `ujp/`).
- **A `ProvisionalSpec` marker (Go) or `@ProvisionalSpec` (Java) added, moved or removed on one side is added, moved or
  removed on the other in the same commit**, with the inventory in `docs/specification-status.md`.
- A divergence kept on purpose is recorded in `docs/languages.md`, never left undocumented. The Java public API does not
  break unless the commit says so with `!`.
- No test calls the live UJP service: Java uses the recording gateway or WireMock, Go `httptest`; both assert the wire.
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

## Releases

Each language is versioned on its own from the conventional commits that touch its directory (`scripts/next-version.sh
--prefix v --path java`, `--prefix golang/v --path golang`). A push to master tags and releases a language once it has a
first tag; the first tag of each is pushed by hand, so the repository is pushed without tags. Maven Central refuses to
overwrite a version, so the workflow skips the deploy of a version that is already on Central and only cuts the GitHub
release (the safe re-run). A broken release needs the next version: a releasable commit under `java/`, or a `Release-As:
vX.Y.Z` footer on a commit under `java/` (`golang/vX.Y.Z` under `golang/`). Only `blagojsk/e-faktura` tags or
publishes: the workflow's jobs and `release-tag.sh` both check the repository's name.
