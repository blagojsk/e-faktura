package net.simonovski.efaktura.signing;

import java.nio.charset.StandardCharsets;
import java.security.GeneralSecurityException;
import java.security.PublicKey;
import java.security.Signature;
import java.security.cert.X509Certificate;
import java.security.interfaces.RSAPublicKey;
import java.util.Base64;
import java.util.Objects;

/**
 * Checks the compact JWS this library writes: RS256, which is {@code SHA256withRSA} over {@code
 * BASE64URL(header) + "." + BASE64URL(payload)} (UJP's FAQ, section 2 „Генерирање на JWS барање"),
 * against the public key of an {@link X509Certificate}.
 *
 * <p>The use is the agent path. A consumer holds each company's registered certificate, which is
 * public, and checks the JWS an agent signed before it sends it, so a wrong key or a broken
 * signature is caught locally instead of drawing {@code E5012} or a signature refusal from the
 * gateway. It is not a general JOSE verifier: it reads no header, trusts no {@code x5c}, and checks
 * no certificate path or validity period, because the certificate to verify against is the caller's
 * own.
 */
public final class JwsRs256Verifier {

  private JwsRs256Verifier() {}

  /**
   * Whether {@code compactJws} carries a valid RS256 signature made by the private key that belongs
   * to {@code certificate}. {@code false} for a bad signature, a malformed token and a key that is
   * not RSA; it never throws for those.
   */
  public static boolean verifies(final String compactJws, final X509Certificate certificate) {
    Objects.requireNonNull(compactJws, "compactJws");
    Objects.requireNonNull(certificate, "certificate");
    PublicKey publicKey = certificate.getPublicKey();
    String[] parts = parts(compactJws);
    if (parts == null || !(publicKey instanceof RSAPublicKey)) {
      return false;
    }
    try {
      Signature signature = Signature.getInstance("SHA256withRSA");
      signature.initVerify(publicKey);
      signature.update((parts[0] + "." + parts[1]).getBytes(StandardCharsets.US_ASCII));
      return signature.verify(Base64.getUrlDecoder().decode(parts[2]));
    } catch (GeneralSecurityException | IllegalArgumentException e) {
      // A signature of the wrong length is a SignatureException from some providers and a plain
      // false from
      // others, and a part that is not base64url is an IllegalArgumentException: all are "does not
      // verify".
      return false;
    }
  }

  /**
   * The decoded payload of {@code compactJws}, without checking its signature.
   *
   * @throws IllegalArgumentException when the token is not three non-empty dot-separated parts, or
   *     its payload is not base64url
   */
  public static byte[] payload(final String compactJws) {
    Objects.requireNonNull(compactJws, "compactJws");
    String[] parts = parts(compactJws);
    if (parts == null) {
      throw new IllegalArgumentException("A compact JWS has three non-empty dot-separated parts");
    }
    try {
      return Base64.getUrlDecoder().decode(parts[1]);
    } catch (IllegalArgumentException e) {
      throw new IllegalArgumentException("The JWS payload is not base64url", e);
    }
  }

  private static String[] parts(final String compactJws) {
    String[] parts = compactJws.split("\\.", -1);
    if (parts.length != 3 || parts[0].isEmpty() || parts[1].isEmpty() || parts[2].isEmpty()) {
      return null;
    }
    return parts;
  }
}
