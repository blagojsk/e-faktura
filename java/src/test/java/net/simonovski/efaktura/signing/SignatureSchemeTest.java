package net.simonovski.efaktura.signing;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import java.nio.charset.StandardCharsets;
import java.util.Base64;
import org.junit.jupiter.api.Test;

/**
 * The two {@link SignatureScheme}s of {@link JwsRs256Signer}. With a software key both are plain
 * JDK providers, so what this proves is that they agree; that SunMSCAPI wants the second can be
 * proven only on Windows.
 */
class SignatureSchemeTest {

  private static final byte[] PAYLOAD =
      "{\"requestTimestamp\":\"2026-01-05T12:00:00\"}".getBytes(StandardCharsets.UTF_8);

  @Test
  void bothSchemesGiveByteIdenticalTokens() throws Exception {
    SigningCredential credential =
        Pkcs12KeyStores.load(KeyStoreFixture.bytes(), KeyStoreFixture.PASSWORD);

    String digestInfo =
        new JwsRs256Signer(
                credential.privateKey(), java.util.List.of(), SignatureScheme.DIGEST_INFO_RAW)
            .signCompact(PAYLOAD);
    String sha256WithRsa =
        new JwsRs256Signer(
                credential.privateKey(), java.util.List.of(), SignatureScheme.SHA256_WITH_RSA)
            .signCompact(PAYLOAD);

    assertThat(sha256WithRsa).isEqualTo(digestInfo);
    assertThat(JwsRs256Verifier.verifies(sha256WithRsa, credential.certificateChain().getFirst()))
        .isTrue();
  }

  @Test
  void theConstructorsWithoutASchemeKeepTheDigestInfoBehavior() throws Exception {
    SigningCredential credential =
        Pkcs12KeyStores.load(KeyStoreFixture.bytes(), KeyStoreFixture.PASSWORD);

    String explicit =
        new JwsRs256Signer(
                credential.privateKey(),
                credential.certificateChain(),
                SignatureScheme.DIGEST_INFO_RAW)
            .signCompact(PAYLOAD);

    assertThat(
            new JwsRs256Signer(credential.privateKey(), credential.certificateChain())
                .signCompact(PAYLOAD))
        .isEqualTo(explicit);
    assertThat(new JwsRs256Signer(credential.privateKey()).signCompact(PAYLOAD))
        .isEqualTo(
            new JwsRs256Signer(
                    credential.privateKey(), java.util.List.of(), SignatureScheme.DIGEST_INFO_RAW)
                .signCompact(PAYLOAD));
  }

  @Test
  void theSha256WithRsaSchemeStillWritesX5cWhenAChainIsGiven() throws Exception {
    SigningCredential credential =
        Pkcs12KeyStores.load(KeyStoreFixture.bytes(), KeyStoreFixture.PASSWORD);

    String jws =
        new JwsRs256Signer(
                credential.privateKey(),
                credential.certificateChain(),
                SignatureScheme.SHA256_WITH_RSA)
            .signCompact(PAYLOAD);

    String header =
        new String(Base64.getUrlDecoder().decode(jws.split("\\.")[0]), StandardCharsets.UTF_8);
    assertThat(header).startsWith("{\"alg\":\"RS256\",\"typ\":\"JWT\",\"x5c\":[");
  }

  @Test
  void aNullSchemeIsRefused() throws Exception {
    SigningCredential credential =
        Pkcs12KeyStores.load(KeyStoreFixture.bytes(), KeyStoreFixture.PASSWORD);

    assertThatThrownBy(() -> new JwsRs256Signer(credential.privateKey(), java.util.List.of(), null))
        .isInstanceOf(NullPointerException.class)
        .hasMessageContaining("scheme");
  }
}
