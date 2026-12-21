package net.simonovski.efaktura.signing;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.UncheckedIOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.security.KeyStore;
import java.security.cert.X509Certificate;
import java.util.Collections;
import java.util.List;
import org.junit.jupiter.api.Test;

/**
 * The fixtures this suite shares with the Go one, under {@code testdata/}: the keystores the Go
 * tests read where this suite builds them in memory ({@link KeyStoreFixture}), and the tokens each
 * language signed for the other to verify. Run with {@code -Dfixtures.regenerate=true} to write the
 * keystores and {@code java-signed.jws} again; {@code go-signed.jws} is written by the Go suite
 * ({@code go test ./signing -run CrossFixtures -update}).
 *
 * <p>RS256 is RSASSA-PKCS1-v1_5, which is deterministic: the two languages signing one payload with
 * one key must produce the same token, byte for byte, and each test below asserts that as well as
 * the verification.
 */
class SharedFixturesTest {

  private static final Path TESTDATA = Path.of("../testdata");
  private static final Path KEYSTORES = TESTDATA.resolve("keystores");
  private static final Path CROSS = TESTDATA.resolve("cross");

  @Test
  void theDerivedKeystoresAreWhatTheGoSuiteIsToldTheyAre() throws Exception {
    if (Boolean.getBoolean("fixtures.regenerate")) {
      Files.createDirectories(KEYSTORES);
      Files.write(KEYSTORES.resolve("two-key-entries.p12"), KeyStoreFixture.withTwoKeyEntries());
      Files.write(KEYSTORES.resolve("no-key-entry.p12"), KeyStoreFixture.withoutAnyKeyEntry());
      Files.write(
          KEYSTORES.resolve("key-under-different-password.p12"),
          KeyStoreFixture.withKeyUnderADifferentPassword());
      Files.write(
          KEYSTORES.resolve("secret-key-only.p12"), KeyStoreFixture.withOnlyASecretKeyEntry());
      Files.write(KEYSTORES.resolve("certificate-only.p12"), certificateOnly());
    }
    assertThat(aliases("two-key-entries.p12")).containsExactlyInAnyOrder("first", "second");
    assertThat(aliases("no-key-entry.p12")).isEmpty();
    assertThat(aliases("certificate-only.p12")).containsExactly("just-a-certificate");
    assertThat(open("certificate-only.p12").isCertificateEntry("just-a-certificate")).isTrue();
    assertThatThrownBy(
            () ->
                Pkcs12KeyStores.load(
                    bytes("key-under-different-password.p12"), KeyStoreFixture.PASSWORD))
        .isInstanceOf(SigningException.class)
        .hasMessageContaining("Could not recover the key");
    assertThatThrownBy(
            () -> Pkcs12KeyStores.load(bytes("secret-key-only.p12"), KeyStoreFixture.PASSWORD))
        .isInstanceOf(SigningException.class)
        .hasMessageContaining("not a private key entry");
  }

  /**
   * The store has no MAC, and the wrong password {@code another} happens to unpad its encrypted
   * certificates (one time in 256 for CBC): the JDK still calls that an incorrect password, and so
   * must the Go reader, which would otherwise call the garbage a malformed store.
   */
  @Test
  void aWrongPasswordThatUnpadsAStoreWithoutAMacIsAnIncorrectPassword() throws IOException {
    byte[] store = bytes("no-mac-wrong-password-unpads.p12");

    assertThatThrownBy(() -> Pkcs12KeyStores.load(store, "another".toCharArray()))
        .isInstanceOf(SigningException.class)
        .hasMessageEndingWith(": keystore password was incorrect");
    assertThatThrownBy(() -> Pkcs12KeyStores.load(store, KeyStoreFixture.PASSWORD))
        .isInstanceOf(SigningException.class)
        .hasMessage("Expected exactly one private key entry in the PKCS#12 keystore, found 0: []");
  }

  /** With a verified MAC, contents that decrypt to garbage are still an incorrect password. */
  @Test
  void contentsThatDecryptToGarbageUnderAMacAreAnIncorrectPassword() throws IOException {
    byte[] store = bytes("mac-contents-decrypt-to-garbage.p12");

    assertThatThrownBy(() -> Pkcs12KeyStores.load(store, KeyStoreFixture.PASSWORD))
        .isInstanceOf(SigningException.class)
        .hasMessageEndingWith(": keystore password was incorrect");
  }

  /**
   * The legacy keystore was exported by OpenSSL with pbeWithSHAAnd3-KeyTripleDES-CBC for the key,
   * pbeWithSHAAnd40BitRC2-CBC for the certificate and a SHA-1 MAC, as older exports are: the JDK
   * reads it, and so must the Go reader.
   */
  @Test
  void theLegacyKeystoreHoldsTheFixturesKey() throws Exception {
    SigningCredential legacy =
        Pkcs12KeyStores.load(bytes("legacy-3des-rc2-sha1.p12"), KeyStoreFixture.PASSWORD);
    SigningCredential fixture =
        Pkcs12KeyStores.load(KeyStoreFixture.bytes(), KeyStoreFixture.PASSWORD);

    assertThat(legacy.privateKey().getEncoded()).isEqualTo(fixture.privateKey().getEncoded());
    assertThat(legacy.certificateChain()).isEqualTo(fixture.certificateChain());
  }

  @Test
  void aTokenTheGoSuiteSignedVerifiesHereAndIsTheTokenThisLibrarySigns() throws Exception {
    SigningCredential credential =
        Pkcs12KeyStores.load(KeyStoreFixture.bytes(), KeyStoreFixture.PASSWORD);
    X509Certificate certificate = credential.certificateChain().getFirst();
    String goSigned = text(CROSS.resolve("go-signed.jws"));

    assertThat(JwsRs256Verifier.verifies(goSigned, certificate)).isTrue();
    assertThat(JwsRs256Verifier.payload(goSigned)).isEqualTo(crossPayload());
    assertThat(goSigned)
        .isEqualTo(new JwsRs256Signer(credential.privateKey()).signCompact(crossPayload()));
    // And not under another organization's certificate.
    X509Certificate other =
        Pkcs12KeyStores.load(KeyStoreFixture.secondaryBytes(), KeyStoreFixture.PASSWORD)
            .certificateChain()
            .getFirst();
    assertThat(JwsRs256Verifier.verifies(goSigned, other)).isFalse();
  }

  @Test
  void theTokenThisLibrarySignsForTheGoSuiteIsCurrent() throws Exception {
    SigningCredential credential =
        Pkcs12KeyStores.load(KeyStoreFixture.bytes(), KeyStoreFixture.PASSWORD);
    String signed = new JwsRs256Signer(credential.privateKey()).signCompact(crossPayload());
    if (Boolean.getBoolean("fixtures.regenerate")) {
      Files.createDirectories(CROSS);
      Files.writeString(CROSS.resolve("java-signed.jws"), signed + "\n", StandardCharsets.US_ASCII);
    }

    assertThat(text(CROSS.resolve("java-signed.jws"))).isEqualTo(signed);
  }

  /**
   * The signed payload of both tokens: the golden ordinary invoice, as the serializer writes it.
   */
  private static byte[] crossPayload() {
    return text(TESTDATA.resolve("golden").resolve("invoice-ordinary.json"))
        .getBytes(StandardCharsets.UTF_8);
  }

  private static byte[] certificateOnly() throws Exception {
    KeyStore source = open(KeyStoreFixture.bytes());
    KeyStore target = KeyStore.getInstance("PKCS12");
    target.load(null, KeyStoreFixture.PASSWORD);
    target.setCertificateEntry("just-a-certificate", source.getCertificate(KeyStoreFixture.ALIAS));
    java.io.ByteArrayOutputStream out = new java.io.ByteArrayOutputStream();
    target.store(out, KeyStoreFixture.PASSWORD);
    return out.toByteArray();
  }

  private static List<String> aliases(String name) throws Exception {
    return Collections.list(open(name).aliases());
  }

  private static KeyStore open(String name) throws Exception {
    return open(bytes(name));
  }

  private static KeyStore open(byte[] bytes) throws Exception {
    KeyStore keyStore = KeyStore.getInstance("PKCS12");
    try (InputStream in = new ByteArrayInputStream(bytes)) {
      keyStore.load(in, KeyStoreFixture.PASSWORD);
    }
    return keyStore;
  }

  private static byte[] bytes(String name) throws IOException {
    return Files.readAllBytes(KEYSTORES.resolve(name));
  }

  /** A text fixture without its trailing line break, whichever one a checkout gave it. */
  private static String text(Path path) {
    try {
      return Files.readString(path, StandardCharsets.UTF_8).stripTrailing();
    } catch (IOException e) {
      throw new UncheckedIOException(e);
    }
  }
}
