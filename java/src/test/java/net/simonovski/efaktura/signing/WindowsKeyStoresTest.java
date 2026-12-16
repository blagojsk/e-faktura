package net.simonovski.efaktura.signing;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.junit.jupiter.api.Assumptions.assumeFalse;

import java.io.ByteArrayInputStream;
import java.nio.charset.StandardCharsets;
import java.security.KeyPairGenerator;
import java.security.KeyStore;
import java.security.ProviderException;
import java.security.cert.X509Certificate;
import java.util.Base64;
import org.junit.jupiter.api.Test;

/**
 * {@link WindowsKeyStores#find} driven with in-memory PKCS#12 keystores, which is all this
 * repository can do: the one line that opens {@code Windows-MY} needs Windows and a real
 * certificate.
 */
class WindowsKeyStoresTest {

  private static final char[] PASSWORD = KeyStoreFixture.PASSWORD;

  @Test
  void anEntryIsFoundByItsCertificatesSerial() throws Exception {
    KeyStore store = fixtureStore();
    X509Certificate certificate = certificateOf(store);

    SigningCredential credential = WindowsKeyStores.find(store, hexOf(certificate), PASSWORD);

    assertThat(credential.certificateChain().getFirst()).isEqualTo(certificate);
    assertThat(credential.privateKey().getAlgorithm()).isEqualTo("RSA");
  }

  @Test
  void theSerialIsReadWithoutRegardToCaseLeadingZerosSpacesOrColons() throws Exception {
    KeyStore store = fixtureStore();
    X509Certificate certificate = certificateOf(store);
    String hex = hexOf(certificate);

    for (String spelling :
        new String[] {
          hex.toUpperCase(),
          "000" + hex,
          "00" + hex.toUpperCase(),
          spaced(hex, " "),
          spaced(hex.toUpperCase(), ":"),
          "  " + spaced(hex, " ") + "  ",
        }) {
      assertThat(WindowsKeyStores.find(store, spelling, PASSWORD).certificateChain().getFirst())
          .describedAs("serial written as '%s'", spelling)
          .isEqualTo(certificate);
    }
  }

  @Test
  void aSerialNoCertificateHasIsRefusedByName() throws Exception {
    KeyStore store = fixtureStore();
    String other =
        certificateOf(store).getSerialNumber().add(java.math.BigInteger.ONE).toString(16);

    assertThatThrownBy(() -> WindowsKeyStores.find(store, other, PASSWORD))
        .isInstanceOf(SigningException.class)
        .hasMessageContaining("No entry")
        .hasMessageContaining(other);
  }

  @Test
  void twoEntriesWithTheSameSerialAreRefusedWithTheirAliases() throws Exception {
    KeyStore store = KeyStore.getInstance("PKCS12");
    store.load(new ByteArrayInputStream(KeyStoreFixture.withTwoKeyEntries()), PASSWORD);

    assertThatThrownBy(
            () -> WindowsKeyStores.find(store, hexOf(certificateOf(store, "first")), PASSWORD))
        .isInstanceOf(SigningException.class)
        .hasMessageContaining("Several entries")
        .hasMessageContaining("first")
        .hasMessageContaining("second");
  }

  @Test
  void aMatchThatIsNotAPrivateKeyIsRefused() throws Exception {
    KeyStore source = fixtureStore();
    X509Certificate certificate = certificateOf(source);
    KeyStore certificateOnly = KeyStore.getInstance("PKCS12");
    certificateOnly.load(null, PASSWORD);
    certificateOnly.setCertificateEntry("just-a-certificate", certificate);

    assertThatThrownBy(() -> WindowsKeyStores.find(certificateOnly, hexOf(certificate), PASSWORD))
        .isInstanceOf(SigningException.class)
        .hasMessageContaining("just-a-certificate")
        .hasMessageContaining("no private key");
  }

  @Test
  void aKeyThatCannotBeRecoveredIsAnErrorOfThisLibrary() throws Exception {
    KeyStore store = fixtureStore();

    assertThatThrownBy(
            () -> WindowsKeyStores.find(store, hexOf(certificateOf(store)), "wrong".toCharArray()))
        .isInstanceOf(SigningException.class)
        .hasMessageContaining("cannot be used for signing");
  }

  @Test
  void aStoreThatCannotBeReadOrHoldsAKeyThatIsNotRsaIsRefusedWithTheStoresName() throws Exception {
    KeyStore store = fixtureStore();
    String hex = hexOf(certificateOf(store));
    ProviderException failure = new ProviderException("gone");
    KeyStore unlistable = StubKeyStores.failing(store, "Windows-MY", "aliases", failure);
    KeyStore ec =
        StubKeyStores.keyed(
            store, KeyPairGenerator.getInstance("EC").generateKeyPair().getPrivate());

    assertThatThrownBy(() -> WindowsKeyStores.find(unlistable, hex, PASSWORD))
        .isExactlyInstanceOf(SigningException.class)
        .hasMessage("Could not read the Windows-MY keystore: gone")
        .hasCause(failure);
    assertThatThrownBy(() -> WindowsKeyStores.find(ec, hex, PASSWORD))
        .isExactlyInstanceOf(SigningException.class)
        .hasMessage(
            "The key entry for serial "
                + hex
                + " cannot be used for signing: Alias 'ujp-test' is not an RSA key: RS256 needs one");
  }

  @Test
  void aSerialThatIsNotHexadecimalIsRefused() throws Exception {
    KeyStore store = fixtureStore();

    assertThatThrownBy(() -> WindowsKeyStores.find(store, "5a3c0g", PASSWORD))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("hexadecimal");
    assertThatThrownBy(() -> WindowsKeyStores.find(store, "  ", PASSWORD))
        .isInstanceOf(IllegalArgumentException.class);
    assertThatThrownBy(() -> WindowsKeyStores.find(store, "-5a", PASSWORD))
        .isInstanceOf(IllegalArgumentException.class);
    assertThatThrownBy(() -> WindowsKeyStores.find(store, null, PASSWORD))
        .isInstanceOf(NullPointerException.class);
  }

  @Test
  void theSignerForAStoreKeyUsesSha256WithRsaAndItsSignatureVerifies() throws Exception {
    KeyStore store = fixtureStore();
    SigningCredential credential =
        WindowsKeyStores.find(store, hexOf(certificateOf(store)), PASSWORD);
    byte[] payload = "{\"euid\":\"E\"}".getBytes(StandardCharsets.UTF_8);

    String jws = WindowsKeyStores.signerFor(credential).signCompact(payload);

    assertThat(JwsRs256Verifier.verifies(jws, credential.certificateChain().getFirst())).isTrue();
    // Key only: the header is the bare two members, with no x5c.
    assertThat(
            new String(Base64.getUrlDecoder().decode(jws.split("\\.")[0]), StandardCharsets.UTF_8))
        .isEqualTo("{\"alg\":\"RS256\",\"typ\":\"JWT\"}");
    // The scheme is the SHA256withRSA one, and that gives the same bytes as the DigestInfo one.
    assertThat(jws)
        .isEqualTo(
            new JwsRs256Signer(
                    credential.privateKey(), java.util.List.of(), SignatureScheme.SHA256_WITH_RSA)
                .signCompact(payload));
    assertThat(jws).isEqualTo(new JwsRs256Signer(credential.privateKey()).signCompact(payload));
  }

  @Test
  void aNullCredentialIsRefused() {
    assertThatThrownBy(() -> WindowsKeyStores.signerFor(null))
        .isInstanceOf(NullPointerException.class);
  }

  @Test
  void loadSaysSoOnAJdkWithoutTheWindowsStore() {
    assumeFalse(
        System.getProperty("os.name").startsWith("Windows"), "the Windows store exists here");

    assertThatThrownBy(() -> WindowsKeyStores.load("01"))
        .isInstanceOf(IllegalStateException.class)
        .hasMessageContaining("Windows-MY");
  }

  @Test
  void loadRefusesANonHexSerialBeforeTouchingAnyStore() {
    assertThatThrownBy(() -> WindowsKeyStores.load("not hex"))
        .isInstanceOf(IllegalArgumentException.class);
  }

  private static KeyStore fixtureStore() throws Exception {
    KeyStore store = KeyStore.getInstance("PKCS12");
    store.load(new ByteArrayInputStream(KeyStoreFixture.bytes()), PASSWORD);
    return store;
  }

  private static X509Certificate certificateOf(KeyStore store) throws Exception {
    return certificateOf(store, KeyStoreFixture.ALIAS);
  }

  private static X509Certificate certificateOf(KeyStore store, String alias) throws Exception {
    return (X509Certificate) store.getCertificate(alias);
  }

  private static String hexOf(X509Certificate certificate) {
    return certificate.getSerialNumber().toString(16);
  }

  private static String spaced(String hex, String separator) {
    StringBuilder out = new StringBuilder();
    for (int i = 0; i < hex.length(); i += 2) {
      if (i > 0) {
        out.append(separator);
      }
      out.append(hex, i, Math.min(i + 2, hex.length()));
    }
    return out.toString();
  }
}
