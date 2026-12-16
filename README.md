# e-faktura

A library for the North Macedonian UJP e-Faktura e-invoicing gateway, in Go and in Java at full behavioural parity: a
serialization-agnostic document model, RS256 JWS signing (a PKCS#12 file, the Windows certificate store, or a PKCS#11
hardware token), and an HTTP client. Both are maintained, each versioned on its own, and both read the same fixtures in
`testdata/`.

- **Go**: the module `github.com/blagojsk/e-faktura/golang` in `golang/`, Go 1.27, tags `golang/vX.Y.Z`. Its one
  dependency is `github.com/ebitengine/purego`, which opens a token vendor's PKCS#11 module without a C compiler.
- **Java**: `net.simonovski:e-faktura` on Maven Central, in `java/`, Java 25, tags `vX.Y.Z`, zero runtime
  dependencies. See "Java".

> [!WARNING]
> **Do not use this to file yet.**
>
> This library writes the document UJP's published documentation describes. It was checked field by field
> against the per-type tables, and its arithmetic figure by figure against UJP's worked examples; the fixtures in
> `testdata/` are synthetic and pin independently computed figures. Filing still waits on three things
> outside this library: a qualified certificate, its registration in the УЈП portal, and the granted privileges.
> Twenty-four fields also stay `ProvisionalSpec` until UJP publishes the schema it validates documents against. Read
> [`docs/specification-status.md`](docs/specification-status.md) before depending on anything here.

**This project is not affiliated with, endorsed by, or reviewed by УЈП (the Public Revenue Office of
the Republic of North Macedonia).** It is an independent, best-effort client built from public
research. Read the section below before using it against anything but a sandbox.

[`docs/specification-status.md`](docs/specification-status.md) holds the sources and the complete provisional
inventory, and [`docs/languages.md`](docs/languages.md) how the two languages are kept at parity. This README is the
short version.

## Specification status

This is the most important section in this README.

**The library is built from the official documentation** at
[efakturawiki.ujp.gov.mk](https://efakturawiki.ujp.gov.mk/), read on 2026-09-13, 2026-10-19 and 2026-10-24. The
sources are:

- the „API Спецификација";
- the per-document-type field tables;
- the worked JSON examples of 21.10.2026;
- the code lists and the error catalogue;
- the gateway's published `einvoice_api` OpenAPI.

Each is listed with its retrieval date in `docs/specification-status.md`. None is copied into this repository: the
fixtures under `testdata/` are synthetic. The documentation host serves its certificate without the intermediate, so
fetch it with a client that completes the chain itself (`curl` does).

| Area | Status |
|---|---|
| The signed document: `{requestTimestamp, document:{header, docReferences, seller, buyer, docPayment, docItems, docTotals, vatTotals}}` | **Built from the type tables and examples.** Kinds 100 (with storno and correction), 110, 120, 130 and 310; kind 170 from its table alone |
| Amounts | **Checked against every line, document and VAT total UJP prints** in its examples; the synthetic goldens pin independently computed figures. HALF_UP; lines carried unrounded to 4 decimals, totals rounded to 2; the UJP08 amounts whole in MKD |
| VAT groups and tax indicators | **Built:** `DDV-A` 18%, `DDV-V` 10%, `DDV-B` 5%, `DDV-G` 0%, and the dated indicator catalogue |
| Storno and correction | **Built:** a separate `docStorno` axis, referencing the original with `ST` (storno) or `KR` (correction) |
| The request envelope, the four mandatory headers, the send path, server time, the throttle | **Built** and checked against the published API description |
| Status polling and the error catalogue | **Built:** a signed `current-status` call; error codes namespaced per API |
| The schema the gateway validates documents against | **Unpublished.** The optional/mandatory choices it would settle stay `ProvisionalSpec`  |
| The production base URL | **Unpublished.** Every document names only the sandbox, and the library has no default host |
| An invoice to a natural person (kind 170) | **Built from its type table alone**: the page prints the code as "????" and no example exists, so the code, the buyer group and the missing payment and VAT totals groups are `ProvisionalSpec` |

Every field, endpoint and code that a document has not confirmed carries `ProvisionalSpec`, a paragraph of its doc
comment (`@ProvisionalSpec` in the Java library). Nothing is promoted to verified without citing the specific
section of an obtained document that confirms it. A sandbox that behaves as expected is evidence rather than
confirmation.

The legal timeline is a draft law, not yet adopted (October 2026). Under it, use is mandatory for VAT payers from
1 April 2027. Treat that as a planning assumption.

## Architecture

Independent layers, so a corrected spec touches as little as possible:

```
model            Document and the types of UJP's type pages (Header, Party, Line, Payment, VatGroup,
  |              TaxIndicator, DocumentKind, Mode, ...) in UJP's own concepts. It names no wire field
  |              and knows no JSON. Totals are computed from the lines, never accepted.
  |
serialization    Serializer interface. UjpJSONSerializer is the one shipped implementation, writing the
  |              JSON UJP's type pages and worked examples describe. A UBL serializer would be a new
  |              implementation of Serializer, not a change to `model`.
  |
signing          Signer interface. JwsRs256Signer signs with crypto/rsa, holds no static state, and is
  |              built per organization from that organization's own key. LoadPkcs12 and
  |              LoadWindowsStore load a key; signing/pkcs11 signs with a key on a hardware token.
  |
transport        Client (net/http) composes a Serializer and a Signer to submit a Document and poll its
                 status, reading the gateway's clock for every request timestamp and spacing requests
                 one second apart. Every endpoint lives in endpoints.go, cited to its source.
```

`decimal` and `civil` carry the amounts and dates the model's API speaks in (Go has no `BigDecimal` or `java.time`);
the packages under `internal/` are not importable.

## Quickstart

> [!CAUTION]
> This shows the shape of the API. **Do not run it against a real UJP host:** the `Client` ban stands. It is never
> called for a real submission until the specification is verified, a qualified certificate is registered and its
> privileges are granted. The calls that would reach the gateway are commented out on purpose.

```go
import (
	"context"
	"time"

	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/model"
	"github.com/blagojsk/e-faktura/golang/serialization"
	"github.com/blagojsk/e-faktura/golang/signing"
	"github.com/blagojsk/e-faktura/golang/transport"
)

// 1. Build the document. Its kind says which fields it must carry, and a missing one is refused by name
//    (a *model.DocumentValidationError) before anything is signed. Totals are computed from the lines; a
//    document whose totals disagree with its lines cannot be constructed. Every constructor returns an
//    error; they are elided here.
today := civil.DateOfTime(time.Now())
header, _ := model.NewHeader("INV-2026-0001", "1", today)
sellerAddress, _ := model.NewAddress("Bul. Partizanski Odredi", "1", "1000", "Skopje")
seller, _ := model.Company("Seller DOOEL", "4030012345678", sellerAddress)
buyerAddress, _ := model.NewAddress("Ul. Makedonija", "10", "7000", "Bitola")
buyer, _ := model.Company("Buyer DOO", "4057098765432", buyerAddress)
line, _ := model.NewLineBuilder().
	Description("Consulting services").Unit("hour").Quantity("2").UnitPrice("100").
	StandardRate(model.DdvA).Build()
invoice, _ := model.NewDocumentBuilder(model.Invoice).
	Header(header.WithTurnoverDate(today)).
	Seller(seller).Buyer(buyer).
	Payment(model.PaymentOf(model.P12)).
	Line(line).
	Build()

// 2. Load the signing key. One store per organization, straight from bytes: nothing touches disk, and the
//    single private key entry is found without being told its alias. For a qualified certificate on its
//    issuing USB token, see signing/pkcs11.
credential, _ := signing.LoadPkcs12(p12Bytes, password)

// 3. Build the client. Nothing defaults: the host, the signer's e-УЈП id, the company's ЕДБ and the
//    certificate's serial number are all yours to state. The signer below writes the header exactly as UJP's
//    FAQ shows it, {"alg":"RS256","typ":"JWT"}; the gateway identifies the certificate by X-SERIAL-NUMBER, so
//    the key alone is passed. NewJwsRs256SignerWithChain would add an x5c claim that no obtained document
//    mentions, and whether the gateway accepts it is unknown.
signer, _ := signing.NewJwsRs256Signer(credential.PrivateKey)
client, _ := transport.NewClient(transport.ClientConfig{
	BaseURL:                 gatewayHost, // a URL you chose deliberately; there is no default
	EujpID:                  eujpID,
	Edb:                     "4030012345678",
	CertificateSerialNumber: serialNumber,
	Serializer:              serialization.NewUjpJSONSerializer(),
	Signer:                  signer,
})

// 4. These would call the gateway. Each first reads its server time, so each takes at least a second:
//
// receipt, err := client.Submit(ctx, invoice)                  // receipt.Euid, receipt.QrLink, receipt.Timestamp, ...
// status, err := client.Status(ctx, receipt.Euid)              // status.Code, status.Name as the gateway serves them
// status.Is(transport.StatusAccepted)                          // a code outside the ten known ones passes through
// history, err := client.StatusHistory(ctx, receipt.Euid, civil.DateOf(2026, 1, 1)) // dateFrom's format is provisional
//
// A refusal is a *transport.UjpError: HTTPStatus, Namespace (EinvoiceAPI or JSONReceiver), ErrorCode,
// Known() against the published catalogue, and ResponseBody exactly as received. A request that never
// completed, or an answer that could not be read, is a *transport.UjpTransportError.
```

A `JwsRs256Signer` holds no process-global state, so a process serving many organizations builds one per
organization and each signs with its own key. A `Client` is throttled per instance to the gateway's limit of one
request per second per user, so keep one instance per user, and it is safe for concurrent use.

`*transport.Client` implements `transport.Gateway`, the calls a consumer makes (`Submit`, `Status`, `StatusHistory`,
and the prepare and send halves below). Depend on the interface, and a test can substitute
`transport.NewRecordingGateway`, an in-memory double that serializes with the `Serializer` you give it, keeps what it was
sent, issues EUIDs and lets you script statuses and failures. It never signs and never opens a socket:

```go
gateway, _ := transport.NewRecordingGateway(serialization.NewUjpJSONSerializer())
```

When the key is not on your server (an agent on the company's own machine holds a token or a software
certificate), build the client **without a `Signer`** and use the two halves of each call: `PrepareSubmit`,
`PrepareStatus` and `PrepareStatusHistory` read the gateway's clock and return a `*PreparedRequest`, the bytes to
sign, which `ToJSON()` stores until the agent answers; `Send(ctx, prepared, compactJws, certificate)` posts it, after
checking that it has not expired (four minutes, `*PreparedRequestExpiredError`) and that the JWS signs exactly those
bytes. Give `Send` the company's registered certificate and it verifies the signature too, so a wrong key is caught
locally instead of as `E5012`; `nil` skips that check. The one-call methods of a client without a signer refuse with
`efaktura.ErrIllegalState`. Before it signs, the agent shows `prepared.Describe(serializer)`: a `PreparedSummary` read
from the payload's own bytes (the document's type, number, parties, amounts and currency for a submission, the EUID for
a status read), which refuses a payload that disagrees with the request it came in, so the agent never hard-codes a
wire field.

```go
prepared, _ := client.PrepareSubmit(ctx, document)                  // on the server
credential, _ := signing.LoadWindowsStore("5a3c0f")                 // on the agent: the Windows certificate store
agentSigner, _ := signing.WindowsSignerFor(credential)
jws, _ := agentSigner.SignCompact(prepared.Payload())
answer, _ := client.Send(ctx, prepared, jws, registeredCertificate) // on the server; answer.Submission
```

`LoadWindowsStore` reads a key from the Windows certificate store (a token whose middleware registered it there, or an
imported `.pfx`) by the certificate's serial number. That path was run by hand on 2026-10-28, with the Java library, on a
qualified certificate on a SafeNet token: one PIN window per signature, and the sandbox accepted the agent flow end to
end. The Go path is untried on a token. `signing/pkcs11` is the other way to a token, for a machine whose vendor module
is not registered in the Windows store: `pkcs11.Open(pkcs11.Config{Library: path}, pin)` opens the vendor's PKCS#11
module by its full path, with `syscall` on Windows and `purego` elsewhere, and `LoadBySerial` or `Credential(alias)`
returns a key that signs with `CKM_RSA_PKCS` inside the token. It is in progress and has so far been exercised against
a fake module only.

## Certificate registration prerequisite

Submitting invoices requires a **qualified certificate** from any North Macedonian provider of qualified trust
services, in software or on a USB token (UJP's FAQ, `/ЧПП`, section 1), pre-registered against your taxpayer account at
`eujptest.ujp.gov.mk/ureg` (sandbox) before the corresponding production registration. A certificate
that signs correctly but was never registered there is the likely cause of error `E1012`, which the official
catalogue gives as "Certificate not found" (`transport.LookupErrorCode(transport.JSONReceiver, "E1012")`).

## Install (Go)

```
go get github.com/blagojsk/e-faktura/golang@latest
```

The module lives in the `golang/` subdirectory, so its releases are the git tags `golang/vX.Y.Z`.

## Java

The Java library is published to Maven Central as `net.simonovski:e-faktura`, from the tags `vX.Y.Z`:

```xml
<dependency>
  <groupId>net.simonovski</groupId>
  <artifactId>e-faktura</artifactId>
  <version>X.Y.Z</version>
</dependency>
```

It needs JDK 25 or newer and has no runtime dependency. Build and test it with `cd java && ./mvnw -B verify`
(`JAVA_HOME` at a JDK 25): `spotless:check` runs first, and JaCoCo requires 90% line and 80% branch coverage.

## Building from source

Go:

```
cd golang
gofmt -l .                      # must print nothing
go vet ./...
bash scripts/coverage.sh        # go test -race, and a 90% statement floor per package
RACE= bash scripts/coverage.sh  # the same without -race, where cgo is unavailable
```

Requires Go 1.27. `./gate.sh` runs both languages' gates (the Java ones in `java/`: spotless, then
`./mvnw -B verify`), `staticcheck` and `govulncheck`, pinned. The fixtures the tests read are in `testdata/`, all of
them synthetic; the keystores are throwaway test keys (`testdata/keystores/README.md`). No test contacts a UJP host or
needs a token.

## License

Licensed under the [Apache License, Version 2.0](LICENSE). Copyright 2026 Blagoj Simonovski; see [NOTICE](NOTICE).
