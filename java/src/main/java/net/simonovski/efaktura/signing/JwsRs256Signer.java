package net.simonovski.efaktura.signing;

import java.nio.charset.StandardCharsets;
import java.security.GeneralSecurityException;
import java.security.MessageDigest;
import java.security.PrivateKey;
import java.security.Signature;
import java.security.cert.CertificateEncodingException;
import java.security.cert.X509Certificate;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Base64;
import java.util.HexFormat;
import java.util.List;
import net.simonovski.efaktura.ProvisionalSpec;
import net.simonovski.efaktura.internal.json.JsonArray;
import net.simonovski.efaktura.internal.json.JsonObject;
import net.simonovski.efaktura.internal.json.JsonString;
import net.simonovski.efaktura.internal.json.JsonValue;
import net.simonovski.efaktura.internal.json.JsonWriter;

/**
 * Signs a payload as a compact JWS using RS256 (RSASSA-PKCS1-v1_5 with SHA-256), built from
 * JDK-only primitives — {@link Signature}, {@link Base64}, and this library's own minimal JSON
 * writer for the header — rather than a JOSE library. RS256 is four moving parts (a header, a
 * base64url encode, a {@code SHA256withRSA} signature, another base64url encode); pulling in Nimbus
 * JOSE+JWT for that would trade a few hundred lines this project can read and test for a
 * dependency, its own transitive closure, and a CVE feed to track — for a JWS implementation this
 * library needs to hold to a much smaller contract than a general-purpose one does (always RS256,
 * always JWS not JWE, never has to verify a compact serialization it did not itself produce). If a
 * future requirement needs more of the JOSE surface than that, reconsider then.
 *
 * <p>The protected header is exactly {@code {"alg":"RS256","typ":"JWT"}}, as UJP's FAQ states it
 * (efakturawiki.ujp.gov.mk, {@code /ЧПП}, page {@code updated-at} 2026-06-09, retrieved 2026-10-19,
 * section 2 „Генерирање на JWS барање": the header example {@code {"alg":"RS256","typ":"JWT"}} and
 * {@code signature = RSA-SHA256(BASE64URL(header) . BASE64URL(payload))}). The gateway's API
 * description shows a truncated example token whose header decodes to {@code {"alg":"RS256"}}; that
 * example has an empty payload and is not a statement of the header, so the FAQ is followed.
 *
 * <p><strong>{@code x5c} is opt-in, and its acceptance is unconfirmed.</strong> No obtained
 * document mentions it: the gateway identifies the signing certificate by the one registered for
 * the company plus the {@code X-SERIAL-NUMBER} request header ({@code E5012}, serial mismatch). So
 * the single-argument constructor writes no {@code x5c}, and the header is the two members above.
 * Only the constructor that is handed a certificate chain adds {@code x5c} (RFC 7515 §4.1.6, base64
 * DER, leaf first), which a verifier may use to recover the certificate from the token alone.
 * Whether the gateway accepts, ignores or rejects the claim is not known.
 *
 * <p><strong>The signature scheme is per key.</strong> The default, {@link
 * SignatureScheme#DIGEST_INFO_RAW}, is one {@code C_Sign} so a token's per-signature PIN is asked
 * for; a key from the Windows store needs {@link SignatureScheme#SHA256_WITH_RSA} instead, and
 * {@link WindowsKeyStores#signerFor} builds that signer. Both produce the same bytes. The scheme is
 * a constructor argument and never inferred from the key, because a provider's name is not a
 * contract and a wrong guess signs a token that verifies against nothing.
 */
public final class JwsRs256Signer implements Signer {

  /*
   * RS256 is computed as SHA-256 here and raw RSASSA-PKCS1-v1_5 (NONEwithRSA) over the DER DigestInfo, not as
   * SHA256withRSA. The bytes are identical (RFC 8017 §9.2; PKCS#1 v1.5 is deterministic), but SunPKCS11 runs
   * SHA256withRSA as C_SignUpdate/C_SignFinal, and a qualified-signature key on a token carries
   * CKA_ALWAYS_AUTHENTICATE: the per-signature PIN its middleware asks for is only asked for on a single-part
   * C_Sign, so the multi-part path fails with CKR_USER_NOT_LOGGED_IN. NONEwithRSA is single-part on SunPKCS11.
   * Observed on a Makedonski Telekom qualified certificate under SafeNet Authentication Client, 2026-10-25.
   * This stays the default; SignatureScheme.SHA256_WITH_RSA is the alternative for a key SunMSCAPI holds.
   */
  private static final String RAW_RSA = "NONEwithRSA";

  /** A String, not a static byte[]: no signer may hold shared mutable state (signing spec). */
  private static final String SHA256_DIGEST_INFO_PREFIX = "3031300d060960864801650304020105000420";

  private static final String SHA256_WITH_RSA_ALGORITHM = "SHA256withRSA";

  private final PrivateKey privateKey;
  private final List<X509Certificate> certificateChain;
  private final SignatureScheme scheme;

  /**
   * A key-only signer with {@link SignatureScheme#DIGEST_INFO_RAW}: a header of two members, a
   * single C_Sign.
   */
  public JwsRs256Signer(final PrivateKey privateKey) {
    this(privateKey, List.of());
  }

  /**
   * A signer that puts {@code certificateChain} in {@code x5c}, with {@link
   * SignatureScheme#DIGEST_INFO_RAW}.
   */
  public JwsRs256Signer(final PrivateKey privateKey, final List<X509Certificate> certificateChain) {
    this(privateKey, certificateChain, SignatureScheme.DIGEST_INFO_RAW);
  }

  /**
   * A signer with {@code scheme} for its key. An empty {@code certificateChain} writes no {@code
   * x5c}.
   */
  public JwsRs256Signer(
      final PrivateKey privateKey,
      final List<X509Certificate> certificateChain,
      final SignatureScheme scheme) {
    if (privateKey == null) {
      throw new NullPointerException("privateKey must not be null");
    }
    if (!"RSA".equals(privateKey.getAlgorithm())) {
      throw new IllegalArgumentException(
          "JwsRs256Signer requires an RSA private key, got algorithm: "
              + privateKey.getAlgorithm());
    }
    this.privateKey = privateKey;
    if (scheme == null) {
      throw new NullPointerException("scheme must not be null");
    }
    this.certificateChain = List.copyOf(certificateChain);
    this.scheme = scheme;
  }

  @Override
  public String signCompact(final byte[] payload) {
    String encodedHeader = base64Url(header().getBytes(StandardCharsets.UTF_8));
    String encodedPayload = base64Url(payload);
    byte[] signingInput =
        (encodedHeader + "." + encodedPayload).getBytes(StandardCharsets.US_ASCII);
    String encodedSignature = base64Url(sign(signingInput));
    return encodedHeader + "." + encodedPayload + "." + encodedSignature;
  }

  private String header() {
    JsonObject.Builder builder = JsonObject.builder().put("alg", "RS256").put("typ", "JWT");
    if (!certificateChain.isEmpty()) {
      builder.put("x5c", x5c());
    }
    return JsonWriter.write(builder.build());
  }

  @ProvisionalSpec(
      "x5c: no obtained document mentions it; the gateway identifies the certificate by the "
          + "registered certificate and X-SERIAL-NUMBER (E5012). Written only when a chain is supplied.")
  private JsonArray x5c() {
    List<JsonValue> encoded = new ArrayList<>(certificateChain.size());
    for (X509Certificate certificate : certificateChain) {
      try {
        encoded.add(new JsonString(Base64.getEncoder().encodeToString(certificate.getEncoded())));
      } catch (CertificateEncodingException e) {
        throw new SigningException("Failed to DER-encode a certificate for the JWS x5c header", e);
      }
    }
    return JsonArray.of(encoded);
  }

  private byte[] sign(final byte[] signingInput) {
    try {
      return switch (scheme) {
        case DIGEST_INFO_RAW -> signDigestInfo(signingInput);
        case SHA256_WITH_RSA -> signSha256WithRsa(signingInput);
      };
    } catch (GeneralSecurityException e) {
      throw new SigningException("Failed to compute the RS256 signature", e);
    }
  }

  private byte[] signDigestInfo(final byte[] signingInput) throws GeneralSecurityException {
    byte[] digest = MessageDigest.getInstance("SHA-256").digest(signingInput);
    byte[] prefix = HexFormat.of().parseHex(SHA256_DIGEST_INFO_PREFIX);
    byte[] digestInfo = Arrays.copyOf(prefix, prefix.length + digest.length);
    System.arraycopy(digest, 0, digestInfo, prefix.length, digest.length);
    Signature signature = Signature.getInstance(RAW_RSA);
    signature.initSign(privateKey);
    signature.update(digestInfo);
    return signature.sign();
  }

  // For SunMSCAPI, whose NONEwithRSA takes a bare hash and adds the DigestInfo itself (see
  // SignatureScheme).
  private byte[] signSha256WithRsa(final byte[] signingInput) throws GeneralSecurityException {
    Signature signature = Signature.getInstance(SHA256_WITH_RSA_ALGORITHM);
    signature.initSign(privateKey);
    signature.update(signingInput);
    return signature.sign();
  }

  private static String base64Url(final byte[] data) {
    return Base64.getUrlEncoder().withoutPadding().encodeToString(data);
  }
}
