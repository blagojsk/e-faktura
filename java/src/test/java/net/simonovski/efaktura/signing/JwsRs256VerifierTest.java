package net.simonovski.efaktura.signing;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import java.io.ByteArrayInputStream;
import java.nio.charset.StandardCharsets;
import java.security.cert.CertificateFactory;
import java.security.cert.X509Certificate;
import java.util.Base64;
import org.junit.jupiter.api.Test;

/**
 * {@link JwsRs256Verifier} against tokens {@link JwsRs256Signer} wrote with the committed fixture
 * keys.
 */
class JwsRs256VerifierTest {

  private static final byte[] PAYLOAD =
      "{\"invoiceNumber\":\"INV-1\"}".getBytes(StandardCharsets.UTF_8);

  /**
   * A throwaway self-signed certificate on an EC key (secp256r1), made once with keytool; nothing
   * sensitive.
   */
  private static final String EC_CERTIFICATE =
      """
            -----BEGIN CERTIFICATE-----
            MIIBPjCB5KADAgECAgkA32uEkBaf3wowCgYIKoZIzj0EAwMwEjEQMA4GA1UEAxMH
            ZWMtdGVzdDAgFw0yNjEwMjcyMzA2MDlaGA8yMTI2MTAwMzIzMDYwOVowEjEQMA4G
            A1UEAxMHZWMtdGVzdDBZMBMGByqGSM49AgEGCCqGSM49AwEHA0IABMwy3KDEn7ND
            JBvJSxX01VfQ5CZoOOpeXGkQvgR+OkGQVsqwb74LCI1Z7biZquCOVrsqab35zP5J
            oxfhFvykbNujITAfMB0GA1UdDgQWBBSA4oDsqrnXU9QAieC2Yk9eBHY59zAKBggq
            hkjOPQQDAwNJADBGAiEA5sE+LhHGt3D+YjHRKhTnKsr9TTL4oChHMnPtZjypVc4C
            IQDaVXRR1lyOvKvuuHEElfSvyLOtq8SHBBUCRpxVun6xeQ==
            -----END CERTIFICATE-----
            """;

  @Test
  void aTokenTheSignerWroteVerifiesUnderItsOwnCertificate() throws Exception {
    SigningCredential credential =
        Pkcs12KeyStores.load(KeyStoreFixture.bytes(), KeyStoreFixture.PASSWORD);

    String jws = new JwsRs256Signer(credential.privateKey()).signCompact(PAYLOAD);

    assertThat(JwsRs256Verifier.verifies(jws, credential.certificateChain().getFirst())).isTrue();
  }

  @Test
  void aTokenWithAnX5cHeaderVerifiesToo() throws Exception {
    SigningCredential credential =
        Pkcs12KeyStores.load(KeyStoreFixture.bytes(), KeyStoreFixture.PASSWORD);

    String jws =
        new JwsRs256Signer(credential.privateKey(), credential.certificateChain())
            .signCompact(PAYLOAD);

    assertThat(JwsRs256Verifier.verifies(jws, credential.certificateChain().getFirst())).isTrue();
  }

  @Test
  void aTokenSignedWithAnotherKeyDoesNotVerify() throws Exception {
    SigningCredential signer =
        Pkcs12KeyStores.load(KeyStoreFixture.bytes(), KeyStoreFixture.PASSWORD);
    SigningCredential other =
        Pkcs12KeyStores.load(KeyStoreFixture.secondaryBytes(), KeyStoreFixture.PASSWORD);

    String jws = new JwsRs256Signer(signer.privateKey()).signCompact(PAYLOAD);

    assertThat(JwsRs256Verifier.verifies(jws, other.certificateChain().getFirst())).isFalse();
  }

  @Test
  void aTamperedPayloadOrHeaderDoesNotVerify() throws Exception {
    SigningCredential credential =
        Pkcs12KeyStores.load(KeyStoreFixture.bytes(), KeyStoreFixture.PASSWORD);
    X509Certificate certificate = credential.certificateChain().getFirst();
    String[] parts = new JwsRs256Signer(credential.privateKey()).signCompact(PAYLOAD).split("\\.");

    String tamperedPayload =
        parts[0] + "." + encode("{\"invoiceNumber\":\"INV-2\"}") + "." + parts[2];
    String tamperedHeader =
        encode("{\"alg\":\"RS256\",\"typ\":\"JWS\"}") + "." + parts[1] + "." + parts[2];

    assertThat(JwsRs256Verifier.verifies(tamperedPayload, certificate)).isFalse();
    assertThat(JwsRs256Verifier.verifies(tamperedHeader, certificate)).isFalse();
  }

  @Test
  void aMalformedTokenDoesNotVerifyAndDoesNotThrow() throws Exception {
    SigningCredential credential =
        Pkcs12KeyStores.load(KeyStoreFixture.bytes(), KeyStoreFixture.PASSWORD);
    X509Certificate certificate = credential.certificateChain().getFirst();
    String[] parts = new JwsRs256Signer(credential.privateKey()).signCompact(PAYLOAD).split("\\.");

    assertThat(JwsRs256Verifier.verifies("", certificate)).isFalse();
    assertThat(JwsRs256Verifier.verifies("a.b", certificate)).isFalse();
    assertThat(JwsRs256Verifier.verifies("a.b.c.d", certificate)).isFalse();
    assertThat(JwsRs256Verifier.verifies("..", certificate)).isFalse();
    assertThat(JwsRs256Verifier.verifies(parts[0] + "." + parts[1] + ".", certificate)).isFalse();
    assertThat(JwsRs256Verifier.verifies(parts[0] + "." + parts[1] + ".!!!", certificate))
        .isFalse();
    // A signature of the wrong length: a SignatureException from some providers, false from others.
    assertThat(JwsRs256Verifier.verifies(parts[0] + "." + parts[1] + ".AAAA", certificate))
        .isFalse();
  }

  @Test
  void aCertificateWithoutAnRsaKeyNeverVerifies() throws Exception {
    SigningCredential credential =
        Pkcs12KeyStores.load(KeyStoreFixture.bytes(), KeyStoreFixture.PASSWORD);
    String jws = new JwsRs256Signer(credential.privateKey()).signCompact(PAYLOAD);
    X509Certificate ecCertificate =
        (X509Certificate)
            CertificateFactory.getInstance("X.509")
                .generateCertificate(
                    new ByteArrayInputStream(EC_CERTIFICATE.getBytes(StandardCharsets.US_ASCII)));

    assertThat(ecCertificate.getPublicKey().getAlgorithm()).isEqualTo("EC");
    assertThat(JwsRs256Verifier.verifies(jws, ecCertificate)).isFalse();
  }

  @Test
  void nullArgumentsAreRefused() throws Exception {
    SigningCredential credential =
        Pkcs12KeyStores.load(KeyStoreFixture.bytes(), KeyStoreFixture.PASSWORD);

    assertThatThrownBy(
            () -> JwsRs256Verifier.verifies(null, credential.certificateChain().getFirst()))
        .isInstanceOf(NullPointerException.class);
    assertThatThrownBy(() -> JwsRs256Verifier.verifies("a.b.c", null))
        .isInstanceOf(NullPointerException.class);
    assertThatThrownBy(() -> JwsRs256Verifier.payload(null))
        .isInstanceOf(NullPointerException.class);
  }

  @Test
  void thePayloadIsTheDecodedMiddlePart() throws Exception {
    SigningCredential credential =
        Pkcs12KeyStores.load(KeyStoreFixture.bytes(), KeyStoreFixture.PASSWORD);

    String jws = new JwsRs256Signer(credential.privateKey()).signCompact(PAYLOAD);

    assertThat(JwsRs256Verifier.payload(jws)).isEqualTo(PAYLOAD);
  }

  @Test
  void thePayloadOfAMalformedTokenIsRefused() {
    assertThatThrownBy(() -> JwsRs256Verifier.payload("a.b"))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("three non-empty");
    assertThatThrownBy(() -> JwsRs256Verifier.payload("a..c"))
        .isInstanceOf(IllegalArgumentException.class);
    assertThatThrownBy(() -> JwsRs256Verifier.payload("a.!!!.c"))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("base64url");
  }

  private static String encode(String text) {
    return Base64.getUrlEncoder()
        .withoutPadding()
        .encodeToString(text.getBytes(StandardCharsets.UTF_8));
  }
}
