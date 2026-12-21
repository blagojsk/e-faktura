# Go and Java

The Go module (`golang/`) and the Java library (`java/`) behave the same, proven by the fixtures both suites read in
`testdata/`: the golden documents, the test keystores, and tokens and prepared requests each language wrote for the
other to read. A behaviour change lands in both on the same branch.

Where they differ on purpose, it is recorded here and nowhere else.

## How parity is held

- **The serializers write the same bytes**, pinned by the 17 golden files in `testdata/golden/`.
- **A token signed by either language verifies in the other and is the same token**: RSASSA-PKCS1-v1_5 is
  deterministic, so `testdata/cross/java-signed.jws` and `go-signed.jws`, RS256 over the golden ordinary invoice with
  `test-signing-key.p12`, are byte for byte equal. The prepared requests in `testdata/cross/` are read the same way.
- **Refusals carry the same messages.** Go returns typed errors for the domain refusals
  (`model.DocumentValidationError`, `signing.SigningError`, `transport.UjpError`, `transport.UjpTransportError`, which
  unwraps to its `UjpError`, and `transport.PreparedRequestExpiredError`), and `efaktura.ErrInvalidArgument`,
  `ErrIllegalState` and `ErrUnsupported` under `errors.Is` for Java's general exceptions.
- **An absent Go value stands for Java's `null`**: `""`, a zero date, an undefined decimal, a zero value type. An
  optional text of whitespace alone is still refused; `""` is no value.
- **Go has one module dependency**, `github.com/ebitengine/purego`, which `signing/pkcs11` uses to open a token
  vendor's PKCS#11 module without cgo. PKCS#12 is read by `internal/pkcs12`, which reads what the JDK and OpenSSL
  write (PBES2 with PBKDF2 and AES-CBC or DES-EDE3-CBC, and the legacy 3DES and RC2-40 exports) and decrypts a key
  only under the password it is asked with. Java has no runtime dependency.

## PKCS#12 contents that do not read

The JDK calls any failure while it decrypts or reads an encrypted SafeContents "keystore password was incorrect",
under a MAC or not, and Go does the same for contents that do not unpad or are no SafeContents
(`testdata/keystores/no-mac-wrong-password-unpads.p12`, `mac-contents-decrypt-to-garbage.p12`). These stay a format
error in Go: an encryption scheme that is malformed or not supported, encrypted contents that are empty or not a
whole number of cipher blocks, and contents that are a SafeContents but hold a bag Go cannot read (a malformed
certificate or secret bag, a friendlyName that is not a BMPString), which Go reads only after it has decrypted every
ContentInfo. A wrong password produces none of them.

## PKCS#11 tokens and the Windows store

What Java cannot do as Go does, because of the JDK's `KeyStore` API. Go's behaviour does not change; Java's follows
from the JDK:

- Several private keys for one entry: Go refuses `several private keys on the token belong to the entry '<alias>'`,
  and by alias `Several private keys on the token have the label '<alias>'`, which Java lacks. The JDK refuses too, in
  its own words: `P11KeyStore.getTokenObject` throws `invalid KeyStore state: found N private keys sharing CKA_ID`,
  `engineGetKey` wraps it in a `ProviderException`, and by serial `find` turns it into `The key entry for serial <hex>
  cannot be used for signing: <cause>`. By alias it is the `KeyStoreException` `Could not read the key for alias
  '<alias>': <cause>`; a `KeyStore` alias names one entry, so the wording differs, the refusal does not.
- Go's opening stages are fused in Java: a missing token, a slot that cannot be listed or read, and a session that
  cannot be opened all read `Could not load the PKCS#11 module` in Java, where Go names the stage (`No token is
  present`, and so on).
- The token label and slot in Go's opening messages, and Go's `The token '<label>' in slot <n> requires a PIN`.
- Token selection: Java counts every slot, has no label selection and no "several tokens" refusal.
- The cause texts: `C_<function> failed: CKR_...` in Go; in Java the cause is the JDK's message, `CKR_...` for a
  failure the provider reports as such, and for `getKey` `sun.security.pkcs11.wrapper.PKCS11Exception: CKR_...`, since
  `find` and `loadPrivateKey` use `e.getMessage()` of the wrapping `ProviderException`.
- An unparseable certificate: Go skips it, Java fails the whole load.
- Go's `has no RSA public key on the token` and its closed-token refusal, which Java has no state for.
- The alias of an unlabelled certificate: `id:<hex>` in Go; in Java `P11KeyStore.getID` gives `0x<hex>` only for an ID
  with a non-printable byte, else the ID as text, and a certificate with neither label nor ID is skipped.
- The Windows store: its non-RSA wording (Go's store has its own text), and Java's listing refusal, which Go's store
  has no counterpart of.
