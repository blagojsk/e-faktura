package signing

import (
	"bytes"
	"crypto/rsa"
	"crypto/x509"
	"errors"
	"os"
	"strings"
	"testing"
)

func keystorePath(name string) string {
	return testdata("keystores", name)
}

func fixturePassword() []byte { return []byte("changeit") }

func subjectContains(certificate *x509.Certificate, text string) bool {
	return strings.Contains(certificate.Subject.String(), text)
}

func requireSigningError(t *testing.T, err error) *SigningError {
	t.Helper()
	var signingErr *SigningError
	if !errors.As(err, &signingErr) {
		t.Fatalf("not a *SigningError: %T %v", err, err)
	}
	return signingErr
}

func requireMessage(t *testing.T, err error, contains ...string) {
	t.Helper()
	for _, text := range contains {
		if !strings.Contains(err.Error(), text) {
			t.Errorf("message %q lacks %q", err.Error(), text)
		}
	}
}

func TestPkcs12KeyStores_loadsThePrivateKeyFromAPkcs12File(t *testing.T) {
	key, err := LoadPkcs12PrivateKey(keystorePath("test-signing-key.p12"), fixturePassword(), "ujp-test")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := key.Public().(*rsa.PublicKey); !ok {
		t.Fatalf("not an RSA key: %T", key)
	}
}

func TestPkcs12KeyStores_loadsTheCertificateChainFromAPkcs12File(t *testing.T) {
	chain, err := LoadPkcs12CertificateChain(keystorePath("test-signing-key.p12"), fixturePassword(), "ujp-test")
	if err != nil {
		t.Fatal(err)
	}
	if len(chain) == 0 {
		t.Fatal("empty chain")
	}
	if !subjectContains(chain[0], "UJP Test Signer") {
		t.Fatalf("subject %s", chain[0].Subject)
	}
}

func TestPkcs12KeyStores_rejectsAnUnknownAlias(t *testing.T) {
	_, err := LoadPkcs12PrivateKey(keystorePath("test-signing-key.p12"), fixturePassword(), "no-such-alias")

	if !errors.Is(err, ErrKeyEntry) {
		t.Fatalf("got %v", err)
	}
	if errors.Is(err, ErrKeyStoreUnreadable) {
		t.Fatal("an unknown alias is not an unreadable store")
	}
}

// The JDK reports a bad PKCS#12 password as an IOException, not a GeneralSecurityException, which the Java method
// passes through; here that is ErrKeyStoreUnreadable.
func TestPkcs12KeyStores_rejectsAWrongPassword(t *testing.T) {
	_, err := LoadPkcs12PrivateKey(keystorePath("test-signing-key.p12"), []byte("wrong-password"), "ujp-test")

	if !errors.Is(err, ErrKeyStoreUnreadable) {
		t.Fatalf("got %v", err)
	}
	if errors.Is(err, ErrKeyEntry) {
		t.Fatal("a wrong store password is not a key entry failure")
	}
}

func TestPkcs12KeyStores_rejectsAnUnknownAliasForCertificateChain(t *testing.T) {
	_, err := LoadPkcs12CertificateChain(keystorePath("test-signing-key.p12"), fixturePassword(), "no-such-alias")

	if !errors.Is(err, ErrKeyEntry) {
		t.Fatalf("got %v", err)
	}
}

func TestPkcs12KeyStores_theFileTheByteAndTheStreamFormsYieldTheSameCredential(t *testing.T) {
	data := keystoreBytes(t, "test-signing-key.p12")
	fromPath := must(LoadPkcs12File(keystorePath("test-signing-key.p12"), fixturePassword()))
	fromBytes := must(LoadPkcs12(data, fixturePassword()))
	fromStream := must(LoadPkcs12Reader(bytes.NewReader(data), fixturePassword()))

	for name, other := range map[string]SigningCredential{"bytes": fromBytes, "stream": fromStream} {
		if !other.PrivateKey.(*rsa.PrivateKey).Equal(fromPath.PrivateKey) {
			t.Errorf("%s: another private key", name)
		}
		if len(other.CertificateChain) != len(fromPath.CertificateChain) {
			t.Fatalf("%s: another chain length", name)
		}
		for i := range other.CertificateChain {
			if !other.CertificateChain[i].Equal(fromPath.CertificateChain[i]) {
				t.Errorf("%s: another certificate at %d", name, i)
			}
		}
	}
	if !subjectContains(fromPath.CertificateChain[0], "UJP Test Signer") {
		t.Fatalf("subject %s", fromPath.CertificateChain[0].Subject)
	}
}

func TestPkcs12KeyStores_findsTheSoleKeyEntryWithoutBeingToldItsAlias(t *testing.T) {
	credential := must(LoadPkcs12(keystoreBytes(t, "test-signing-key.p12"), fixturePassword()))

	if _, ok := credential.PrivateKey.Public().(*rsa.PublicKey); !ok {
		t.Fatalf("not an RSA key: %T", credential.PrivateKey)
	}
	if len(credential.CertificateChain) != 1 {
		t.Fatalf("chain of %d", len(credential.CertificateChain))
	}
}

// closeTrackingReader remembers being closed, to prove this library never closes the caller's stream.
type closeTrackingReader struct {
	*bytes.Reader
	closed bool
}

func (c *closeTrackingReader) Close() error {
	c.closed = true
	return nil
}

func TestPkcs12KeyStores_leavesTheCallersStreamOpenForTheCallerToClose(t *testing.T) {
	stream := &closeTrackingReader{Reader: bytes.NewReader(keystoreBytes(t, "test-signing-key.p12"))}

	must(LoadPkcs12Reader(stream, fixturePassword()))

	if stream.closed {
		t.Fatal("the stream was closed")
	}
}

func TestPkcs12KeyStores_doesNotRetainThePasswordSoTheCallerCanZeroIt(t *testing.T) {
	password := fixturePassword()

	credential := must(LoadPkcs12(keystoreBytes(t, "test-signing-key.p12"), password))
	clear(password)

	// The key is fully materialized before the call returns, so zeroing the caller's slice cannot reach back
	// into it, which is what makes handing this method a []byte worth anything.
	signed := must(must(NewJwsRs256Signer(credential.PrivateKey)).SignCompact([]byte("payload")))
	if signed == "" {
		t.Fatal("empty token")
	}
}

func TestPkcs12KeyStores_refusesAWrongPasswordWithoutQuotingIt(t *testing.T) {
	data := keystoreBytes(t, "test-signing-key.p12")

	_, err := LoadPkcs12(data, []byte("hunter2-not-the-password"))

	requireSigningError(t, err)
	requireMessage(t, err, "PKCS#12", "password")
	if strings.Contains(err.Error(), "hunter2-not-the-password") {
		t.Fatalf("the message quotes the password: %v", err)
	}
}

func TestPkcs12KeyStores_refusesTruncatedKeystoreBytes(t *testing.T) {
	truncated := keystoreBytes(t, "test-signing-key.p12")[:64]

	_, err := LoadPkcs12(truncated, fixturePassword())

	signingErr := requireSigningError(t, err)
	requireMessage(t, err, "truncated")
	if signingErr.Cause == nil {
		t.Fatal("no cause")
	}
}

func TestPkcs12KeyStores_refusesATruncatedStreamTheSameWay(t *testing.T) {
	truncated := bytes.NewReader(keystoreBytes(t, "test-signing-key.p12")[:64])

	_, err := LoadPkcs12Reader(truncated, fixturePassword())

	requireSigningError(t, err)
	requireMessage(t, err, "PKCS#12")
}

func TestPkcs12KeyStores_refusesAKeystoreHoldingNoKeyAtAllAndSaysHowMany(t *testing.T) {
	_, err := LoadPkcs12(keystoreBytes(t, "no-key-entry.p12"), fixturePassword())

	requireSigningError(t, err)
	requireMessage(t, err, "exactly one private key entry", "found 0")
}

func TestPkcs12KeyStores_refusesAKeystoreHoldingTwoKeysAndNamesThem(t *testing.T) {
	_, err := LoadPkcs12(keystoreBytes(t, "two-key-entries.p12"), fixturePassword())

	requireSigningError(t, err)
	requireMessage(t, err, "found 2", "first", "second")
}

func TestPkcs12KeyStores_refusesAKeyEntryThatIsNotAPrivateKey(t *testing.T) {
	_, err := LoadPkcs12(keystoreBytes(t, "secret-key-only.p12"), fixturePassword())

	requireSigningError(t, err)
	requireMessage(t, err, "not a private key entry")
}

func TestPkcs12KeyStores_refusesAKeyProtectedByADifferentPassword(t *testing.T) {
	_, err := LoadPkcs12(keystoreBytes(t, "key-under-different-password.p12"), fixturePassword())

	requireSigningError(t, err)
	requireMessage(t, err, "Could not recover the key")
	if strings.Contains(err.Error(), "changeit") {
		t.Fatalf("the message quotes the password: %v", err)
	}
}

// failingReader is a stream that drops mid-read.
type failingReader struct{}

func (failingReader) Read([]byte) (int, error) {
	return 0, errors.New("the object store dropped the connection")
}

func TestPkcs12KeyStores_refusesAStreamThatFailsMidRead(t *testing.T) {
	_, err := LoadPkcs12Reader(failingReader{}, fixturePassword())

	requireSigningError(t, err)
	requireMessage(t, err, "the object store dropped the connection")
}

func TestPkcs12KeyStores_refusesAMissingFileByName(t *testing.T) {
	_, err := LoadPkcs12File(keystorePath("no-such-directory/no-such-keystore.p12"), fixturePassword())

	signingErr := requireSigningError(t, err)
	requireMessage(t, err, "no-such-keystore.p12")
	if signingErr.Cause == nil {
		t.Fatal("no cause")
	}
}

func TestGo_aMissingFileIsAnUnreadableStoreForTheAliasAddressedMethods(t *testing.T) {
	path := keystorePath("no-such-directory/no-such-keystore.p12")

	if _, err := LoadPkcs12PrivateKey(path, fixturePassword(), "a"); !errors.Is(err, ErrKeyStoreUnreadable) {
		t.Fatalf("key: %v", err)
	}
	if _, err := LoadPkcs12CertificateChain(path, fixturePassword(), "a"); !errors.Is(err, ErrKeyStoreUnreadable) {
		t.Fatalf("chain: %v", err)
	}
}

// The store has no MAC, and the wrong password "another" happens to unpad its encrypted certificates (one time in
// 256 for CBC): the JDK still calls that an incorrect password.
func TestPkcs12KeyStores_aWrongPasswordThatUnpadsAStoreWithoutAMacIsAnIncorrectPassword(t *testing.T) {
	store, err := os.ReadFile(keystorePath("no-mac-wrong-password-unpads.p12"))
	if err != nil {
		t.Fatal(err)
	}

	_, err = LoadPkcs12(store, []byte("another"))
	if err == nil || !strings.HasSuffix(err.Error(), ": keystore password was incorrect") {
		t.Fatalf("wrong password: %v", err)
	}
	_, err = LoadPkcs12(store, fixturePassword())
	if err == nil || err.Error() != "Expected exactly one private key entry in the PKCS#12 keystore, found 0: []" {
		t.Fatalf("right password: %v", err)
	}
}

// With a verified MAC, contents that decrypt to garbage are still, as the JDK says, an incorrect password.
func TestPkcs12KeyStores_contentsThatDecryptToGarbageUnderAMacAreAnIncorrectPassword(t *testing.T) {
	store, err := os.ReadFile(keystorePath("mac-contents-decrypt-to-garbage.p12"))
	if err != nil {
		t.Fatal(err)
	}

	_, err = LoadPkcs12(store, fixturePassword())
	if err == nil || !strings.HasSuffix(err.Error(), ": keystore password was incorrect") {
		t.Fatalf("got %v", err)
	}
}

func TestGo_aCertificateOnlyEntryIsNotAKeyForTheAliasAddressedMethods(t *testing.T) {
	path := keystorePath("certificate-only.p12")

	if _, err := LoadPkcs12PrivateKey(path, fixturePassword(), "just-a-certificate"); !errors.Is(err, ErrKeyEntry) {
		t.Fatalf("key: %v", err)
	}
	if _, err := LoadPkcs12CertificateChain(path, fixturePassword(), "just-a-certificate"); !errors.Is(err, ErrKeyEntry) {
		t.Fatalf("chain: %v", err)
	}
}

func TestGo_aSecretKeyEntryIsNotAPrivateKeyForTheAliasAddressedMethods(t *testing.T) {
	_, err := LoadPkcs12PrivateKey(keystorePath("secret-key-only.p12"), fixturePassword(), "secret")

	if !errors.Is(err, ErrKeyEntry) {
		t.Fatalf("got %v", err)
	}
	requireMessage(t, err, "not a private key entry")
}

func TestGo_aKeyUnderAnotherPasswordIsAKeyEntryErrorForTheAliasAddressedMethods(t *testing.T) {
	_, err := LoadPkcs12PrivateKey(keystorePath("key-under-different-password.p12"), fixturePassword(), "ujp-test")

	if !errors.Is(err, ErrKeyEntry) || errors.Unwrap(err) == nil {
		t.Fatalf("got %v", err)
	}
}

func TestGo_theLegacyExportLoadsToo(t *testing.T) {
	legacy := must(LoadPkcs12(keystoreBytes(t, "legacy-3des-rc2-sha1.p12"), fixturePassword()))
	modern := must(LoadPkcs12(keystoreBytes(t, "test-signing-key.p12"), fixturePassword()))

	if !legacy.PrivateKey.(*rsa.PrivateKey).Equal(modern.PrivateKey) {
		t.Fatal("the legacy key differs")
	}
}
