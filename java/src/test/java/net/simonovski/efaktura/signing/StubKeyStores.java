package net.simonovski.efaktura.signing;

import java.io.InputStream;
import java.io.OutputStream;
import java.security.Key;
import java.security.KeyStore;
import java.security.KeyStoreSpi;
import java.security.Provider;
import java.security.cert.Certificate;
import java.util.Date;
import java.util.Enumeration;

/**
 * A {@link KeyStore} that reads from a real one, except that one named call fails with the given
 * exception, checked or not, and that can hand out another key than the stored one.
 */
final class StubKeyStores {

  private static final Provider PROVIDER = new Provider("stub", "1", "a stub") {};

  private StubKeyStores() {}

  static KeyStore failing(final KeyStore delegate, final String call, final Exception failure)
      throws Exception {
    return failing(delegate, "PKCS11", call, failure);
  }

  static KeyStore failing(
      final KeyStore delegate, final String type, final String call, final Exception failure)
      throws Exception {
    return loaded(new Spi(delegate, call, failure, null), type);
  }

  static KeyStore keyed(final KeyStore delegate, final Key key) throws Exception {
    return loaded(new Spi(delegate, null, null, key), "PKCS11");
  }

  static KeyStore uninitialized() {
    return new KeyStore(new Spi(null, null, null, null), PROVIDER, "PKCS11") {};
  }

  static Provider provider() {
    return PROVIDER;
  }

  private static KeyStore loaded(final KeyStoreSpi spi, final String type) throws Exception {
    KeyStore keyStore = new KeyStore(spi, PROVIDER, type) {};
    keyStore.load(null, null);
    return keyStore;
  }

  @SuppressWarnings("unchecked")
  static <T extends Throwable> void sneaky(final Throwable failure) throws T {
    throw (T) failure;
  }

  private static final class Spi extends KeyStoreSpi {

    private final KeyStore delegate;
    private final String failingCall;
    private final Exception failure;
    private final Key key;

    Spi(final KeyStore delegate, final String failingCall, final Exception failure, final Key key) {
      this.delegate = delegate;
      this.failingCall = failingCall;
      this.failure = failure;
      this.key = key;
    }

    private void maybeFail(final String call) {
      if (call.equals(failingCall)) {
        StubKeyStores.<RuntimeException>sneaky(failure);
      }
    }

    @Override
    public Key engineGetKey(final String alias, final char[] password) {
      maybeFail("getKey");
      if (key != null) {
        return key;
      }
      try {
        return delegate.getKey(alias, password);
      } catch (Exception e) {
        throw new IllegalStateException(e);
      }
    }

    @Override
    public Certificate[] engineGetCertificateChain(final String alias) {
      maybeFail("getCertificateChain");
      try {
        return delegate.getCertificateChain(alias);
      } catch (Exception e) {
        throw new IllegalStateException(e);
      }
    }

    @Override
    public Certificate engineGetCertificate(final String alias) {
      maybeFail("getCertificate");
      try {
        return delegate.getCertificate(alias);
      } catch (Exception e) {
        throw new IllegalStateException(e);
      }
    }

    @Override
    public Enumeration<String> engineAliases() {
      maybeFail("aliases");
      try {
        return delegate.aliases();
      } catch (Exception e) {
        throw new IllegalStateException(e);
      }
    }

    @Override
    public boolean engineIsKeyEntry(final String alias) {
      maybeFail("isKeyEntry");
      try {
        return delegate.isKeyEntry(alias);
      } catch (Exception e) {
        throw new IllegalStateException(e);
      }
    }

    @Override
    public boolean engineContainsAlias(final String alias) {
      try {
        return delegate.containsAlias(alias);
      } catch (Exception e) {
        throw new IllegalStateException(e);
      }
    }

    @Override
    public int engineSize() {
      try {
        return delegate.size();
      } catch (Exception e) {
        throw new IllegalStateException(e);
      }
    }

    @Override
    public boolean engineIsCertificateEntry(final String alias) {
      try {
        return delegate.isCertificateEntry(alias);
      } catch (Exception e) {
        throw new IllegalStateException(e);
      }
    }

    @Override
    public String engineGetCertificateAlias(final Certificate certificate) {
      try {
        return delegate.getCertificateAlias(certificate);
      } catch (Exception e) {
        throw new IllegalStateException(e);
      }
    }

    @Override
    public Date engineGetCreationDate(final String alias) {
      throw new UnsupportedOperationException();
    }

    @Override
    public void engineSetKeyEntry(
        final String alias, final Key key, final char[] password, final Certificate[] chain) {
      throw new UnsupportedOperationException();
    }

    @Override
    public void engineSetKeyEntry(final String alias, final byte[] key, final Certificate[] chain) {
      throw new UnsupportedOperationException();
    }

    @Override
    public void engineSetCertificateEntry(final String alias, final Certificate certificate) {
      throw new UnsupportedOperationException();
    }

    @Override
    public void engineDeleteEntry(final String alias) {
      throw new UnsupportedOperationException();
    }

    @Override
    public void engineStore(final OutputStream stream, final char[] password) {
      throw new UnsupportedOperationException();
    }

    @Override
    public void engineLoad(final InputStream stream, final char[] password) {
      // loading the stub is a no-op: it reads from its delegate
    }
  }
}
