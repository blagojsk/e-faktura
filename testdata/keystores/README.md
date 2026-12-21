# Test keystores

Throwaway, self-signed test keys. They sign nothing real, are registered nowhere, and their passwords are in the
tests on purpose (`changeit`; one key is under `a-different-password`). Never use them for anything but these tests.

- `test-signing-key.p12` (alias `ujp-test`, `CN=UJP Test Signer, O=Test, C=MK`) and `test-signing-key-2.p12` (alias
  `ujp-test-2`, `CN=UJP Test Signer Two, O=Test, C=MK`): RSA 2048, SHA256withRSA, made with
  `keytool -genkeypair -storetype PKCS12 -keyalg RSA -keysize 2048 -validity 3650`.
- `legacy-3des-rc2-sha1.p12`: the first key and certificate exported by `openssl pkcs12 -export` with
  `-keypbe PBE-SHA1-3DES -certpbe PBE-SHA1-RC2-40 -macalg sha1`, 2048 iterations, as older exports are.
- The rest (`two-key-entries`, `no-key-entry`, `key-under-different-password`, `secret-key-only`,
  `certificate-only`) are derived from the first key by the Java suite:
  `./mvnw -Dtest=SharedFixturesTest -Dfixtures.regenerate=true test`, which also rewrites `../cross/java-signed.jws`;
  `go test ./signing -run CrossFixtures -update` rewrites `../cross/go-signed.jws`.
- `no-mac-wrong-password-unpads.p12` and `mac-contents-decrypt-to-garbage.p12` are built by the Go suite, from
  `golang/`: `go test ./internal/pkcs12 -run BuiltKeystores -update`. The first holds one certificate (alias
  `no-mac-certificate`, `CN=No MAC Test`, a throwaway P-256 key drawn at random, so each rebuild differs) under PBES2
  AES-256-CBC with password `changeit` and no MAC, chosen so that the wrong password `another` still unpads its
  contents. The second has a MAC under `changeit` over contents that decrypt to a byte that is no SafeContents. The
  JDK calls both an incorrect password, and both suites check that they do too.
