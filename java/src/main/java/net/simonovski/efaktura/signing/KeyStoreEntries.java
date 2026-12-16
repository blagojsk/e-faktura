package net.simonovski.efaktura.signing;

import java.security.GeneralSecurityException;
import java.security.InvalidKeyException;
import java.security.Key;
import java.security.KeyStore;
import java.security.KeyStoreException;
import java.security.PrivateKey;
import java.security.UnrecoverableKeyException;
import java.security.cert.Certificate;
import java.security.cert.X509Certificate;
import java.util.ArrayList;
import java.util.List;

/** The alias-lookup logic shared by {@link Pkcs12KeyStores} and {@link Pkcs11KeyStores}. */
final class KeyStoreEntries {

  private KeyStoreEntries() {}

  static PrivateKey privateKeyEntry(
      final KeyStore keyStore, final String alias, final char[] password)
      throws GeneralSecurityException {
    Key key;
    try {
      key = keyStore.getKey(alias, password);
    } catch (UnrecoverableKeyException e) {
      throw new KeyStoreException(
          "Could not recover the key for alias '" + alias + "' — check the password/PIN", e);
    }
    if (key == null) {
      throw new KeyStoreException("No such alias in keystore: '" + alias + "'");
    }
    if (!(key instanceof PrivateKey privateKey)) {
      throw new KeyStoreException("Alias '" + alias + "' is not a private key entry");
    }
    return privateKey;
  }

  /** The key itself, or a refusal when it is not RSA: RS256 needs one. */
  static PrivateKey requireRsa(final PrivateKey key, final String alias)
      throws InvalidKeyException {
    if (!"RSA".equals(key.getAlgorithm())) {
      throw new InvalidKeyException("Alias '" + alias + "' is not an RSA key: RS256 needs one");
    }
    return key;
  }

  static List<X509Certificate> certificateChain(final KeyStore keyStore, final String alias)
      throws GeneralSecurityException {
    Certificate[] chain = keyStore.getCertificateChain(alias);
    if (chain == null) {
      throw new KeyStoreException("No certificate chain for alias: '" + alias + "'");
    }
    List<X509Certificate> result = new ArrayList<>(chain.length);
    for (Certificate certificate : chain) {
      if (!(certificate instanceof X509Certificate x509)) {
        throw new KeyStoreException(
            "Non-X.509 certificate found in chain for alias: '" + alias + "'");
      }
      result.add(x509);
    }
    return result;
  }
}
