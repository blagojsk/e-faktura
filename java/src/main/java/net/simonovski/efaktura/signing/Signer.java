package net.simonovski.efaktura.signing;

/**
 * Produces a compact JWS (RFC 7515) over a payload. One implementation ships with this library,
 * {@link JwsRs256Signer}, using RS256, the algorithm UJP's FAQ states (efakturawiki.ujp.gov.mk,
 * {@code /ЧПП}, section 2). This interface exists so a different algorithm, or a hardware-backed
 * signer that never exposes the private key to this process at all, is a new implementation rather
 * than a change to anything in {@code net.simonovski.efaktura.transport}.
 */
public interface Signer {

  /**
   * Signs {@code payload} and returns the compact serialization: base64url(header) + "." +
   * base64url(payload) + "." + base64url(signature).
   */
  String signCompact(byte[] payload);
}
