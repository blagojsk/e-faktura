package net.simonovski.efaktura.signing;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.security.GeneralSecurityException;
import java.security.KeyStore;
import java.security.KeyStoreException;
import java.security.PrivateKey;
import java.security.Provider;
import java.security.ProviderException;
import java.security.Security;
import java.security.cert.X509Certificate;
import java.util.List;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import javax.security.auth.login.LoginException;

/**
 * Loads a private key directly off a PKCS#11 hardware token — the USB qualified-certificate tokens
 * (issued by bodies such as KIBS or Telekom) that integrator accounts describe UJP as requiring for
 * cert-based auth, used without ever exporting the key from the token.
 *
 * <p>This pathway is documented, not exercised by this library's own test suite: it needs a
 * physical token and a vendor-supplied native PKCS#11 module, neither of which a CI runner has. It
 * is excluded from this project's JaCoCo coverage gate for that reason (see {@code pom.xml}) — that
 * is a statement about what CI can reach, not about this code's importance. The lookup by serial
 * alone is tested, against in-memory keystores.
 */
public final class Pkcs11KeyStores {

  private static final Pattern LIBRARY = Pattern.compile("\\s*library\\s*=\\s*(\\S.*?)\\s*");

  private Pkcs11KeyStores() {}

  /**
   * The alias's private key on a PKCS#11 token, configured by a SunPKCS11 config file pointed at
   * the token vendor's native module. {@code pin} is the token PIN — PKCS#11 tokens have no
   * separate per-key password, only the token PIN.
   *
   * <p>Typical config file, pointed at the vendor module for the KIBS or Telekom token:
   *
   * <pre>{@code
   * name = UjpToken
   * library = /usr/lib/pkcs11/vendor-pkcs11.so
   * }</pre>
   *
   * @throws IOException when the token cannot be opened, with the stage's message and the JDK's
   *     failure as its cause
   * @throws java.security.InvalidKeyException when the entry's key is not an RSA key
   * @throws KeyStoreException when reading the key or its algorithm fails inside the provider
   */
  public static PrivateKey loadPrivateKey(
      final Path pkcs11ConfigFile, final char[] pin, final String alias)
      throws GeneralSecurityException, IOException {
    return loadPrivateKey(open(pkcs11ConfigFile, pin), pin, alias);
  }

  static PrivateKey loadPrivateKey(final KeyStore token, final char[] pin, final String alias)
      throws GeneralSecurityException {
    try {
      return KeyStoreEntries.requireRsa(KeyStoreEntries.privateKeyEntry(token, alias, pin), alias);
    } catch (ProviderException e) {
      throw new KeyStoreException(
          "Could not read the key for alias '" + alias + "': " + e.getMessage(), e);
    }
  }

  /**
   * The alias's full certificate chain on a PKCS#11 token, for use as a JWS {@code x5c} header.
   *
   * @throws KeyStoreException {@code Could not search the token: <cause>} when the provider fails
   *     reading the chain
   */
  public static List<X509Certificate> loadCertificateChain(
      final Path pkcs11ConfigFile, final char[] pin, final String alias)
      throws GeneralSecurityException, IOException {
    return loadCertificateChain(open(pkcs11ConfigFile, pin), alias);
  }

  static List<X509Certificate> loadCertificateChain(final KeyStore token, final String alias)
      throws GeneralSecurityException {
    try {
      return KeyStoreEntries.certificateChain(token, alias);
    } catch (ProviderException e) {
      throw new KeyStoreException("Could not search the token: " + e.getMessage(), e);
    }
  }

  /**
   * The private key and certificate chain of the one entry of a PKCS#11 token whose certificate has
   * serial number {@code certificateSerialHex}, as {@link WindowsKeyStores#load} finds an entry of
   * the Windows store and with its refusals. The Go module's {@code Token.LoadBySerial} is the
   * counterpart.
   *
   * @param certificateSerialHex the serial in hexadecimal, in any case; spaces, colons and leading
   *     zeros are ignored
   * @throws IllegalArgumentException when {@code certificateSerialHex} is not hexadecimal
   * @throws SigningException when the token holds no entry, several entries, or an entry that is
   *     not a private key, for that serial, or it cannot be listed, or its key is not an RSA key or
   *     cannot be read
   * @throws IOException when the token cannot be opened, with the stage's message and the JDK's
   *     failure as its cause
   */
  public static SigningCredential loadBySerial(
      final Path pkcs11ConfigFile, final char[] pin, final String certificateSerialHex)
      throws GeneralSecurityException, IOException {
    WindowsKeyStores.parseSerial(certificateSerialHex);
    return loadBySerial(open(pkcs11ConfigFile, pin), certificateSerialHex, pin);
  }

  static SigningCredential loadBySerial(
      final KeyStore token, final String certificateSerialHex, final char[] pin) {
    return WindowsKeyStores.find(token, certificateSerialHex, pin, "PKCS11 keystore");
  }

  /** The three calls that open a token, each of which can fail on its own. */
  interface Calls {

    Provider configure() throws Exception;

    KeyStore keyStore(Provider provider) throws Exception;

    void load(KeyStore keyStore) throws Exception;
  }

  /** Opens a token with {@code calls}, refusing a failed call with Go's message for its stage. */
  static KeyStore open(final String library, final Calls calls) throws IOException {
    KeyStore keyStore;
    try {
      keyStore = calls.keyStore(calls.configure());
    } catch (Exception e) {
      throw new IOException(
          "Could not load the PKCS#11 module " + library + ": " + deepestMessage(e), e);
    }
    try {
      calls.load(keyStore);
    } catch (Exception e) {
      throw new IOException(
          (loginFailure(e)
                  ? "Could not log in to the token — check the PIN: "
                  : "Could not read the PKCS11 keystore: ")
              + deepestMessage(e),
          e);
    }
    return keyStore;
  }

  /** The config file's {@code library} value when it gives one plainly, else the file's path. */
  static String libraryOf(final Path pkcs11ConfigFile) {
    try {
      return Files.readAllLines(pkcs11ConfigFile).stream()
          .map(line -> line.contains("#") ? line.substring(0, line.indexOf('#')) : line)
          .map(LIBRARY::matcher)
          .filter(Matcher::matches)
          .map(matcher -> matcher.group(1))
          .filter(value -> !value.contains("${") && !value.contains("\"") && !value.contains("'"))
          .findFirst()
          .orElse(pkcs11ConfigFile.toString());
    } catch (IOException | RuntimeException e) {
      return pkcs11ConfigFile.toString();
    }
  }

  private static KeyStore open(final Path pkcs11ConfigFile, final char[] pin) throws IOException {
    Provider base = Security.getProvider("SunPKCS11");
    if (base == null) {
      throw new IllegalStateException(
          "The SunPKCS11 security provider is not available on this JDK/platform");
    }
    return open(libraryOf(pkcs11ConfigFile), new SunPkcs11(base, pkcs11ConfigFile, pin));
  }

  private static boolean loginFailure(final Throwable failure) {
    for (Throwable cause = failure; cause != null; cause = cause.getCause()) {
      if (cause instanceof LoginException) {
        return true;
      }
    }
    return false;
  }

  private static String deepestMessage(final Throwable failure) {
    Throwable deepest = failure;
    while (deepest.getCause() != null && deepest.getCause() != deepest) {
      deepest = deepest.getCause();
    }
    return deepest.getMessage() != null ? deepest.getMessage() : deepest.toString();
  }

  private record SunPkcs11(Provider base, Path config, char[] pin) implements Calls {

    @Override
    public Provider configure() {
      Provider configured = base.configure(config.toString());
      Security.addProvider(configured);
      return configured;
    }

    @Override
    public KeyStore keyStore(final Provider provider) throws KeyStoreException {
      return KeyStore.getInstance("PKCS11", provider);
    }

    @Override
    public void load(final KeyStore keyStore) throws IOException, GeneralSecurityException {
      keyStore.load(null, pin);
    }
  }
}
