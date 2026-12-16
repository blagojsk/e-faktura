package net.simonovski.efaktura.signing;

import java.io.IOException;
import java.math.BigInteger;
import java.security.GeneralSecurityException;
import java.security.KeyStore;
import java.security.KeyStoreException;
import java.security.ProviderException;
import java.security.cert.Certificate;
import java.security.cert.X509Certificate;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Objects;
import java.util.regex.Pattern;

/**
 * Loads a signing identity from the Windows certificate store, the personal store ({@code
 * Windows-MY}) that the JDK reads with the {@code SunMSCAPI} provider. Windows lists there every
 * certificate installed for the user, whether it was imported from a {@code .pfx} or sits on a USB
 * token whose vendor middleware registered it, so a caller that finds its key here needs no
 * per-vendor PKCS#11 module (compare {@link Pkcs11KeyStores}). That is why the agent that signs on
 * a company's own machine is built on this class first.
 *
 * <p>The entry is addressed by the <strong>serial number of its certificate</strong>, which the
 * certificate dialog of Windows shows and which the gateway wants in {@code X-SERIAL-NUMBER}
 * anyway. An alias in this store is a generated string with no meaning outside the machine, and
 * enumeration would be guessing on someone else's computer.
 *
 * <p>The key is never exported: {@link SigningCredential#privateKey()} is a handle that signs
 * inside the CSP, which asks the person for the token's PIN itself. Sign it with the signer from
 * {@link #signerFor}, not with {@code new JwsRs256Signer(key)}: see {@link
 * SignatureScheme#SHA256_WITH_RSA}.
 */
public final class WindowsKeyStores {

  private static final String WINDOWS_STORE = "Windows-MY";
  private static final Pattern HEX = Pattern.compile("[0-9a-fA-F]+");

  private WindowsKeyStores() {}

  /**
   * The private key and certificate chain of the one entry of the current user's Windows personal
   * store whose certificate has serial number {@code certificateSerialHex}.
   *
   * @param certificateSerialHex the serial in hexadecimal, in any case; spaces, colons and leading
   *     zeros are ignored, so what the certificate dialog shows works as it is
   * @throws IllegalStateException on a JDK without the {@code Windows-MY} keystore type, which is
   *     every JDK but a Windows one
   * @throws IllegalArgumentException when {@code certificateSerialHex} is not hexadecimal
   * @throws SigningException when the store cannot be opened or listed ({@code Could not read the
   *     Windows-MY keystore}), or holds no entry, several entries, or an entry that is not a
   *     private key, for that serial, or the key is not an RSA key or cannot be read
   */
  public static SigningCredential load(final String certificateSerialHex) {
    BigInteger serial = parseSerial(certificateSerialHex);
    KeyStore store;
    try {
      store = KeyStore.getInstance(WINDOWS_STORE);
    } catch (KeyStoreException e) {
      throw new IllegalStateException(
          "The "
              + WINDOWS_STORE
              + " keystore type is not available on this JDK: "
              + "the Windows certificate store can be read only on Windows (SunMSCAPI)",
          e);
    }
    try {
      store.load(null, null);
    } catch (IOException | GeneralSecurityException e) {
      throw new SigningException(
          "Could not open the Windows certificate store: " + e.getMessage(), e);
    }
    return find(store, serial, null, null);
  }

  /**
   * A signer for a key from the Windows store: key only, so no {@code x5c}, and {@link
   * SignatureScheme#SHA256_WITH_RSA}. The scheme is set here because the default one, {@link
   * SignatureScheme#DIGEST_INFO_RAW}, hands {@code SunMSCAPI} a {@code DigestInfo} that its {@code
   * NONEwithRSA} wraps a second time, and the signature then verifies against nothing; a caller who
   * has to remember that will forget it once.
   */
  public static JwsRs256Signer signerFor(final SigningCredential credential) {
    Objects.requireNonNull(credential, "credential");
    return new JwsRs256Signer(credential.privateKey(), List.of(), SignatureScheme.SHA256_WITH_RSA);
  }

  /**
   * {@link #load} without the store: the entry of {@code store} whose certificate has that serial.
   */
  static SigningCredential find(final KeyStore store, final String certificateSerialHex) {
    return find(store, parseSerial(certificateSerialHex), null, null);
  }

  /**
   * As {@link #find(KeyStore, String)}, for a store whose entries are protected by {@code
   * password}: the Windows store needs none, an in-memory PKCS#12 store does.
   */
  static SigningCredential find(
      final KeyStore store, final String certificateSerialHex, final char[] password) {
    return find(store, parseSerial(certificateSerialHex), password, null);
  }

  /** As above, naming the store {@code description} in a refusal instead of by its type. */
  static SigningCredential find(
      final KeyStore store,
      final String certificateSerialHex,
      final char[] password,
      final String description) {
    return find(store, parseSerial(certificateSerialHex), password, description);
  }

  private static SigningCredential find(
      final KeyStore store,
      final BigInteger serial,
      final char[] password,
      final String description) {
    String named = description == null ? describe(store) : description;
    List<String> matches = matching(store, serial, named);
    if (matches.isEmpty()) {
      throw new SigningException(
          "No entry in the " + named + " has a certificate with serial " + serial.toString(16));
    }
    if (matches.size() > 1) {
      throw new SigningException(
          "Several entries in the "
              + named
              + " have a certificate with serial "
              + serial.toString(16)
              + ": "
              + matches);
    }
    String alias = matches.getFirst();
    try {
      if (!store.isKeyEntry(alias)) {
        throw new SigningException(
            "The entry '"
                + alias
                + "' with serial "
                + serial.toString(16)
                + " is a certificate alone: it has no private key");
      }
      return new SigningCredential(
          KeyStoreEntries.requireRsa(
              KeyStoreEntries.privateKeyEntry(store, alias, password), alias),
          KeyStoreEntries.certificateChain(store, alias));
    } catch (GeneralSecurityException | ProviderException e) {
      throw new SigningException(
          "The key entry for serial "
              + serial.toString(16)
              + " cannot be used for signing: "
              + e.getMessage(),
          e);
    }
  }

  private static List<String> matching(
      final KeyStore store, final BigInteger serial, final String named) {
    List<String> matches = new ArrayList<>();
    try {
      for (String alias : Collections.list(store.aliases())) {
        Certificate certificate = store.getCertificate(alias);
        if (certificate instanceof X509Certificate x509 && x509.getSerialNumber().equals(serial)) {
          matches.add(alias);
        }
      }
    } catch (KeyStoreException | ProviderException e) {
      throw new SigningException("Could not read the " + named + ": " + e.getMessage(), e);
    }
    return matches;
  }

  private static String describe(final KeyStore store) {
    return store.getType() + " keystore";
  }

  static BigInteger parseSerial(final String certificateSerialHex) {
    Objects.requireNonNull(certificateSerialHex, "certificateSerialHex");
    String digits = certificateSerialHex.replaceAll("[\\s:]", "");
    if (!HEX.matcher(digits).matches()) {
      throw new IllegalArgumentException(
          "A certificate serial number is hexadecimal digits, got: '" + certificateSerialHex + "'");
    }
    return new BigInteger(digits, 16);
  }
}
