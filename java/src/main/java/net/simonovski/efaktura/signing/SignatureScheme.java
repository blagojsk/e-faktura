package net.simonovski.efaktura.signing;

/**
 * How {@link JwsRs256Signer} computes the RS256 signature of the JWS signing input. Both produce
 * the same bytes for the same key and input, because RSASSA-PKCS1-v1_5 is deterministic (RFC 8017
 * §9.2); they differ in the calls the key's provider sees, and a provider that does not take one of
 * them needs the other.
 */
public enum SignatureScheme {

  /**
   * The default, and the behavior of every signer built without a scheme: the signer hashes the
   * input with SHA-256 and signs the DER {@code DigestInfo} with {@code NONEwithRSA}, a single
   * {@code C_Sign}. A key on a PKCS#11 token carries {@code CKA_ALWAYS_AUTHENTICATE}, and its
   * middleware asks for the per-signature PIN only on a single-part {@code C_Sign}; the multi-part
   * path {@code SHA256withRSA} takes on SunPKCS11 fails with {@code CKR_USER_NOT_LOGGED_IN}.
   */
  DIGEST_INFO_RAW,

  /**
   * {@code SHA256withRSA}, for a key from the Windows certificate store ({@link WindowsKeyStores}).
   * The {@code NONEwithRSA} of SunMSCAPI takes a bare hash and adds the {@code DigestInfo} itself,
   * so handing it the {@code DigestInfo} as {@link #DIGEST_INFO_RAW} does would wrap it twice and
   * produce a signature that verifies against nothing. The CSP asks for the PIN itself.
   */
  SHA256_WITH_RSA
}
