package net.simonovski.efaktura.signing;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.junit.jupiter.api.Assumptions.assumeTrue;

import java.io.ByteArrayInputStream;
import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.security.InvalidKeyException;
import java.security.InvalidParameterException;
import java.security.KeyPairGenerator;
import java.security.KeyStore;
import java.security.KeyStoreException;
import java.security.NoSuchAlgorithmException;
import java.security.PrivateKey;
import java.security.Provider;
import java.security.ProviderException;
import java.security.Security;
import java.security.cert.CertificateException;
import java.security.cert.X509Certificate;
import java.util.List;
import javax.security.auth.login.FailedLoginException;
import javax.security.auth.login.LoginException;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

/**
 * {@link Pkcs11KeyStores#loadBySerial} driven with in-memory PKCS#12 keystores built from the
 * shared {@code test-signing-key.p12} and {@code test-signing-key-2.p12}: a token needs hardware.
 * The not-hexadecimal, no-entry and several-entries refusals are the ones the Go module's {@code
 * TestLoadBySerialRefusalsAreTheWindowsStores} asserts.
 */
class Pkcs11KeyStoresTest {

  private static final char[] PIN = KeyStoreFixture.PASSWORD;

  @Test
  void anEntryIsLoadedByItsCertificatesSerialWhateverTheSpelling() throws Exception {
    KeyStore store = twoKeysStore();
    X509Certificate first = certificate(store, KeyStoreFixture.ALIAS);
    X509Certificate second = certificate(store, "ujp-test-2");

    assertThat(load(store, hex(first)).certificateChain().getFirst()).isEqualTo(first);
    assertThat(load(store, hex(second)).certificateChain().getFirst()).isEqualTo(second);
    assertThat(load(store, "00:" + hex(first).toUpperCase()).certificateChain().getFirst())
        .isEqualTo(first);
    assertThat(load(store, " " + hex(first) + " ").privateKey().getAlgorithm()).isEqualTo("RSA");
  }

  @Test
  void theRefusalsAreTheWindowsStoresInThePkcs11Wording() throws Exception {
    KeyStore store = twoKeysStore();
    X509Certificate second = certificate(store, "ujp-test-2");
    store.setKeyEntry(
        "copy", store.getKey("ujp-test-2", PIN), PIN, store.getCertificateChain("ujp-test-2"));
    String serial = hex(second);

    assertThatThrownBy(() -> load(store, "not hex"))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessage("A certificate serial number is hexadecimal digits, got: 'not hex'");
    assertThatThrownBy(() -> load(store, "0"))
        .isInstanceOf(SigningException.class)
        .hasMessage("No entry in the PKCS11 keystore has a certificate with serial 0");
    assertThatThrownBy(() -> load(store, serial))
        .isInstanceOf(SigningException.class)
        .hasMessageStartingWith(
            "Several entries in the PKCS11 keystore have a certificate with serial "
                + serial
                + ": [")
        .hasMessageContaining("ujp-test-2")
        .hasMessageContaining("copy");
  }

  @Test
  void aCertificateAloneIsRefusedByNameAndSerial() throws Exception {
    KeyStore source = twoKeysStore();
    X509Certificate certificate = certificate(source, KeyStoreFixture.ALIAS);
    KeyStore certificateOnly = KeyStore.getInstance("PKCS12");
    certificateOnly.load(null, PIN);
    certificateOnly.setCertificateEntry("ca", certificate);

    assertThatThrownBy(() -> load(certificateOnly, hex(certificate)))
        .isInstanceOf(SigningException.class)
        .hasMessage(
            "The entry 'ca' with serial "
                + hex(certificate)
                + " is a certificate alone: it has no private key");
  }

  @Test
  void aKeyThatCannotBeUsedIsRefusedWithTheSerialAndTheCauseOfTheFailure() throws Exception {
    KeyStore store = twoKeysStore();
    String serial = hex(certificate(store, KeyStoreFixture.ALIAS));
    String prefix = "The key entry for serial " + serial + " cannot be used for signing: ";

    assertThatThrownBy(() -> Pkcs11KeyStores.loadBySerial(store, serial, "wrong".toCharArray()))
        .isInstanceOf(SigningException.class)
        .hasMessage(
            prefix + "Could not recover the key for alias 'ujp-test' — check the password/PIN");
  }

  @Test
  void aSerialThatIsNotHexadecimalIsRefusedBeforeTheTokenIsOpened() {
    assertThatThrownBy(() -> Pkcs11KeyStores.loadBySerial(Path.of("no-such.cfg"), PIN, "not hex"))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessage("A certificate serial number is hexadecimal digits, got: 'not hex'");
  }

  @Test
  void aCallThatFailsOpeningTheTokenIsRefusedWithTheMessageOfItsStage() throws Exception {
    String module = "Could not load the PKCS#11 module /opt/vendor.so: ";
    String login = "Could not log in to the token — check the PIN: ";
    String read = "Could not read the PKCS11 keystore: ";
    Exception missing = new ProviderException("Library /opt/vendor.so does not exist");
    Exception removed = new ProviderException("Initialization failed", new IOException("CKR_GONE"));
    Exception noKeyStore = new KeyStoreException("no PKCS11 keystore");
    Exception wrongPin =
        new IOException("load failed", new FailedLoginException("CKR_PIN_INCORRECT"));
    Exception locked =
        new IOException("load failed", new IOException("x", new LoginException("CKR_PIN_LOCKED")));
    Exception unlistable =
        new IOException("load failed", new KeyStoreException("CKR_DEVICE_ERROR"));
    Exception badCertificate = new CertificateException("cannot parse");
    Exception unchecked = new UnsupportedOperationException("not supported");
    List<Opening> rows =
        List.of(
            new Opening(missing, null, null, module + "Library /opt/vendor.so does not exist"),
            new Opening(removed, null, null, module + "CKR_GONE"),
            new Opening(
                new InvalidParameterException("bad config"), null, null, module + "bad config"),
            new Opening(unchecked, null, null, module + "not supported"),
            new Opening(null, noKeyStore, null, module + "no PKCS11 keystore"),
            new Opening(null, null, wrongPin, login + "CKR_PIN_INCORRECT"),
            new Opening(null, null, locked, login + "CKR_PIN_LOCKED"),
            new Opening(null, null, unlistable, read + "CKR_DEVICE_ERROR"),
            new Opening(null, null, badCertificate, read + "cannot parse"),
            new Opening(
                null,
                null,
                new ProviderException("Token has been removed"),
                read + "Token has been removed"));

    for (Opening row : rows) {
      assertThatThrownBy(() -> Pkcs11KeyStores.open("/opt/vendor.so", row))
          .describedAs(row.message())
          .isExactlyInstanceOf(IOException.class)
          .hasMessage(row.message())
          .hasMessageNotContaining(new String(PIN))
          .cause()
          .isSameAs(row.failure());
    }
  }

  @Test
  void aTokenThatOpensIsReturned() throws Exception {
    KeyStore token = StubKeyStores.failing(twoKeysStore(), "none", new IllegalStateException());

    assertThat(Pkcs11KeyStores.open("lib", new Opening(null, null, null, null).returning(token)))
        .isSameAs(token);
  }

  @Test
  void theLibraryIsTheConfigFilesWhenItGivesOnePlainlyElseTheFilesPath(@TempDir final Path dir)
      throws Exception {
    Path plain = dir.resolve("plain.cfg");
    Files.writeString(
        plain, "# library = /ignored\nname = Ujp\n  library =  /usr/lib/vendor.so  \n");
    Path quoted = dir.resolve("quoted.cfg");
    Files.writeString(quoted, "library = \"/usr/lib/vendor.so\"\n");
    Path variable = dir.resolve("variable.cfg");
    Files.writeString(variable, "library = ${HOME}/vendor.so\n");
    Path commented = dir.resolve("commented.cfg");
    Files.writeString(commented, "library = /usr/lib/vendor.so # the vendor module\n");
    Path none = dir.resolve("none.cfg");
    Files.writeString(none, "name = Ujp\n");
    Path missing = dir.resolve("missing.cfg");

    assertThat(Pkcs11KeyStores.libraryOf(plain)).isEqualTo("/usr/lib/vendor.so");
    assertThat(Pkcs11KeyStores.libraryOf(commented)).isEqualTo("/usr/lib/vendor.so");
    assertThat(Pkcs11KeyStores.libraryOf(quoted)).isEqualTo(quoted.toString());
    assertThat(Pkcs11KeyStores.libraryOf(variable)).isEqualTo(variable.toString());
    assertThat(Pkcs11KeyStores.libraryOf(none)).isEqualTo(none.toString());
    assertThat(Pkcs11KeyStores.libraryOf(missing)).isEqualTo(missing.toString());
  }

  @Test
  void aModuleThatDoesNotExistIsRefusedAsLoadingTheModuleAndNeverShowsThePin(
      @TempDir final Path dir) throws Exception {
    assumeTrue(Security.getProvider("SunPKCS11") != null, "SunPKCS11 is not on this JDK");
    Path config = dir.resolve("token.cfg");
    Files.writeString(config, "name = Ujp\nlibrary = " + dir.resolve("no-such-module.so") + "\n");
    char[] pin = "s3cret-pin".toCharArray();

    assertThatThrownBy(() -> Pkcs11KeyStores.loadPrivateKey(config, pin, "any"))
        .isExactlyInstanceOf(IOException.class)
        .hasMessageStartingWith(
            "Could not load the PKCS#11 module " + dir.resolve("no-such-module.so") + ": ")
        .hasMessageNotContaining("s3cret-pin")
        .hasCauseInstanceOf(ProviderException.class);
  }

  @Test
  void aKeyThatIsNotRsaIsRefusedBySerialAndByAlias() throws Exception {
    KeyStore store = twoKeysStore();
    String serial = hex(certificate(store, KeyStoreFixture.ALIAS));
    KeyStore ec = StubKeyStores.keyed(store, ecKey());
    String prefix = "The key entry for serial " + serial + " cannot be used for signing: ";
    String refusal = "Alias 'ujp-test' is not an RSA key: RS256 needs one";

    assertThatThrownBy(() -> load(ec, serial))
        .isInstanceOf(SigningException.class)
        .hasMessage(prefix + refusal)
        .hasCauseInstanceOf(InvalidKeyException.class);
    assertThatThrownBy(() -> Pkcs11KeyStores.loadPrivateKey(ec, PIN, KeyStoreFixture.ALIAS))
        .isExactlyInstanceOf(InvalidKeyException.class)
        .hasMessage(refusal);
  }

  @Test
  void aKeyThatImplementsNoRsaInterfaceButSaysRsaIsAccepted() throws Exception {
    KeyStore store = twoKeysStore();
    String serial = hex(certificate(store, KeyStoreFixture.ALIAS));
    PrivateKey sensitive = new OpaquePrivateKey("RSA");
    KeyStore keyed = StubKeyStores.keyed(store, sensitive);

    assertThat(load(keyed, serial).privateKey()).isSameAs(sensitive);
    assertThat(Pkcs11KeyStores.loadPrivateKey(keyed, PIN, KeyStoreFixture.ALIAS))
        .isSameAs(sensitive);
  }

  @Test
  void aTokenThatCannotBeListedIsRefusedAsCouldNotReadTheKeystore() throws Exception {
    KeyStore store = twoKeysStore();
    String serial = hex(certificate(store, KeyStoreFixture.ALIAS));
    String prefix = "Could not read the PKCS11 keystore: ";
    ProviderException removed = new ProviderException("Token has been removed");

    for (String call : List.of("aliases", "getCertificate")) {
      assertThatThrownBy(() -> load(StubKeyStores.failing(store, call, removed), serial))
          .describedAs(call)
          .isExactlyInstanceOf(SigningException.class)
          .hasMessage(prefix + "Token has been removed")
          .hasMessageNotContaining(new String(PIN))
          .hasCause(removed);
    }
    assertThatThrownBy(() -> load(StubKeyStores.uninitialized(), serial))
        .isExactlyInstanceOf(SigningException.class)
        .hasMessage(prefix + "Uninitialized keystore")
        .hasCauseInstanceOf(KeyStoreException.class);
  }

  @Test
  void anEntryThatCannotBeReadIsRefusedAsCannotBeUsedForSigning() throws Exception {
    KeyStore store = twoKeysStore();
    String serial = hex(certificate(store, KeyStoreFixture.ALIAS));
    String prefix = "The key entry for serial " + serial + " cannot be used for signing: ";
    List<Exception> failures =
        List.of(
            new ProviderException("Token has been removed"),
            new NoSuchAlgorithmException("no algorithm"));

    for (String call : List.of("isKeyEntry", "getKey", "getCertificateChain")) {
      for (Exception failure : failures) {
        boolean checkedOnlyByGetKey =
            !(failure instanceof RuntimeException) && !call.equals("getKey");
        if (checkedOnlyByGetKey) {
          continue;
        }
        assertThatThrownBy(() -> load(StubKeyStores.failing(store, call, failure), serial))
            .describedAs(call + " " + failure)
            .isExactlyInstanceOf(SigningException.class)
            .hasMessage(prefix + failure.getMessage())
            .hasMessageNotContaining(new String(PIN))
            .hasCause(failure);
      }
    }
  }

  @Test
  void aKeyThatTheProviderCannotReadByAliasIsAKeyStoreException() throws Exception {
    KeyStore store = twoKeysStore();
    ProviderException failure = new ProviderException("Token has been removed");

    assertThatThrownBy(
            () ->
                Pkcs11KeyStores.loadPrivateKey(
                    StubKeyStores.failing(store, "getKey", failure), PIN, KeyStoreFixture.ALIAS))
        .isExactlyInstanceOf(KeyStoreException.class)
        .hasMessage("Could not read the key for alias 'ujp-test': Token has been removed")
        .hasCause(failure);
  }

  @Test
  void aChainThatTheProviderCannotReadByAliasIsACouldNotSearchTheTokenKeyStoreException()
      throws Exception {
    KeyStore store = twoKeysStore();
    ProviderException failure = new ProviderException("Token has been removed");

    assertThatThrownBy(
            () ->
                Pkcs11KeyStores.loadCertificateChain(
                    StubKeyStores.failing(store, "getCertificateChain", failure),
                    KeyStoreFixture.ALIAS))
        .isExactlyInstanceOf(KeyStoreException.class)
        .hasMessage("Could not search the token: Token has been removed")
        .hasCause(failure);
  }

  @Test
  void aKeyWhoseAlgorithmCannotBeReadIsRefusedByAliasAndBySerial() throws Exception {
    KeyStore store = twoKeysStore();
    String serial = hex(certificate(store, KeyStoreFixture.ALIAS));
    KeyStore keyed = StubKeyStores.keyed(store, new OpaquePrivateKey(null));

    assertThatThrownBy(() -> Pkcs11KeyStores.loadPrivateKey(keyed, PIN, KeyStoreFixture.ALIAS))
        .isExactlyInstanceOf(KeyStoreException.class)
        .hasMessage("Could not read the key for alias 'ujp-test': Token has been removed")
        .hasCauseInstanceOf(ProviderException.class);
    assertThatThrownBy(() -> load(keyed, serial))
        .isExactlyInstanceOf(SigningException.class)
        .hasMessage(
            "The key entry for serial "
                + serial
                + " cannot be used for signing: Token has been removed")
        .hasCauseInstanceOf(ProviderException.class);
  }

  private static PrivateKey ecKey() throws Exception {
    return KeyPairGenerator.getInstance("EC").generateKeyPair().getPrivate();
  }

  private record Opening(
      Exception configureFailure, Exception keyStoreFailure, Exception loadFailure, String message)
      implements Pkcs11KeyStores.Calls {

    Exception failure() {
      return configureFailure != null
          ? configureFailure
          : keyStoreFailure != null ? keyStoreFailure : loadFailure;
    }

    Pkcs11KeyStores.Calls returning(final KeyStore token) {
      return new Pkcs11KeyStores.Calls() {
        @Override
        public Provider configure() {
          return StubKeyStores.provider();
        }

        @Override
        public KeyStore keyStore(final Provider provider) {
          return token;
        }

        @Override
        public void load(final KeyStore keyStore) {}
      };
    }

    @Override
    public Provider configure() {
      fail(configureFailure);
      return StubKeyStores.provider();
    }

    @Override
    public KeyStore keyStore(final Provider provider) {
      fail(keyStoreFailure);
      return StubKeyStores.uninitialized();
    }

    @Override
    public void load(final KeyStore keyStore) {
      fail(loadFailure);
    }

    private static void fail(final Exception failure) {
      if (failure != null) {
        StubKeyStores.<RuntimeException>sneaky(failure);
      }
    }
  }

  private static final class OpaquePrivateKey implements PrivateKey {

    private final String algorithm;

    OpaquePrivateKey(final String algorithm) {
      this.algorithm = algorithm;
    }

    @Override
    public String getAlgorithm() {
      if (algorithm == null) {
        throw new ProviderException("Token has been removed");
      }
      return algorithm;
    }

    @Override
    public String getFormat() {
      return null;
    }

    @Override
    public byte[] getEncoded() {
      return null;
    }
  }

  private static SigningCredential load(final KeyStore store, final String serial) {
    return Pkcs11KeyStores.loadBySerial(store, serial, PIN);
  }

  private static KeyStore twoKeysStore() throws Exception {
    KeyStore first = open(KeyStoreFixture.bytes());
    KeyStore second = open(KeyStoreFixture.secondaryBytes());
    first.setKeyEntry(
        "ujp-test-2",
        second.getKey("ujp-test-2", PIN),
        PIN,
        second.getCertificateChain("ujp-test-2"));
    return first;
  }

  private static KeyStore open(final byte[] bytes) throws Exception {
    KeyStore store = KeyStore.getInstance("PKCS12");
    store.load(new ByteArrayInputStream(bytes), PIN);
    return store;
  }

  private static X509Certificate certificate(final KeyStore store, final String alias)
      throws Exception {
    return (X509Certificate) store.getCertificate(alias);
  }

  private static String hex(final X509Certificate certificate) {
    return certificate.getSerialNumber().toString(16);
  }
}
