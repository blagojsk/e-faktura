package pkcs11

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/blagojsk/e-faktura/golang/internal/cryptoki"
	"github.com/blagojsk/e-faktura/golang/internal/refusal"
	"github.com/blagojsk/e-faktura/golang/signing"
)

// testPIN is a throwaway PIN of the fake token; no real token has it.
const testPIN = "fake-token-pin-0000"

var layouts = []struct {
	name   string
	layout cryptoki.Layout
}{{"unix", cryptoki.Unix64}, {"windows", cryptoki.Windows64}}

type keyFixture struct {
	key  *rsa.PrivateKey
	cert *x509.Certificate
}

func testdata(parts ...string) string {
	return filepath.Join(append([]string{"..", "..", "..", "testdata"}, parts...)...)
}

func loadFixture(t *testing.T, name string) keyFixture {
	t.Helper()
	credential, err := signing.LoadPkcs12File(testdata("keystores", name), []byte("changeit"))
	if err != nil {
		t.Fatal(err)
	}
	return keyFixture{key: credential.PrivateKey.(*rsa.PrivateKey), cert: credential.CertificateChain[0]}
}

func readText(t *testing.T, parts ...string) string {
	t.Helper()
	data, err := os.ReadFile(testdata(parts...))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimRight(string(data), " \t\r\n")
}

func (f *fakeModule) addKey(slot uint64, label string, id []byte, key *rsa.PrivateKey) uint64 {
	handle := f.addObject(slot, map[uint64][]byte{
		cryptoki.CKA_CLASS: f.ulong(cryptoki.CKO_PRIVATE_KEY), cryptoki.CKA_KEY_TYPE: f.ulong(cryptoki.CKK_RSA),
		cryptoki.CKA_LABEL: []byte(label), cryptoki.CKA_ID: id, cryptoki.CKA_PRIVATE: {1}, cryptoki.CKA_SIGN: {1},
		cryptoki.CKA_MODULUS: key.N.Bytes(), cryptoki.CKA_PUBLIC_EXPONENT: big.NewInt(int64(key.E)).Bytes(),
		cryptoki.CKA_PRIVATE_EXPONENT: key.D.Bytes(),
	})
	f.objects[handle].key = key
	f.objects[handle].sensitive[cryptoki.CKA_PRIVATE_EXPONENT] = true
	return handle
}

func (f *fakeModule) addCertificate(slot uint64, label string, id, der []byte) uint64 {
	return f.addObject(slot, map[uint64][]byte{
		cryptoki.CKA_CLASS: f.ulong(cryptoki.CKO_CERTIFICATE), cryptoki.CKA_CERTIFICATE_TYPE: f.ulong(cryptoki.CKC_X_509),
		cryptoki.CKA_LABEL: []byte(label), cryptoki.CKA_ID: id, cryptoki.CKA_VALUE: der, cryptoki.CKA_PRIVATE: {0},
	})
}

func (f *fakeModule) addToken(slot uint64, label string, flags uint64) *fakeToken {
	token := &fakeToken{info: cryptoki.TokenInfo{Label: label, Manufacturer: "Fake", Model: "F1",
		SerialNumber: "0001", Flags: flags}, pin: testPIN}
	f.addSlot(slot, token)
	return token
}

const loginFlags = cryptoki.CKF_LOGIN_REQUIRED | cryptoki.CKF_TOKEN_INITIALIZED | cryptoki.CKF_USER_PIN_INITIALIZED

// standardModule is one token in slot 3 holding the fixture's key and certificate, as an imported .p12 sits on a
// token: a private key labelled ujp-test with CKA_ID 01, and its certificate.
func standardModule(t *testing.T, layout cryptoki.Layout) (*fakeModule, keyFixture) {
	f := newFakeModule(layout)
	fixture := loadFixture(t, "test-signing-key.p12")
	f.addToken(3, "UJP Token", loginFlags)
	f.addKey(3, "ujp-test", []byte{1}, fixture.key)
	f.addCertificate(3, "ujp-test", []byte{1}, fixture.cert.Raw)
	return f, fixture
}

func openFake(t *testing.T, f *fakeModule, selector TokenSelector, pin string) (*Token, error) {
	t.Helper()
	module := f.native()
	if err := module.initialize(); err != nil {
		t.Fatal(err)
	}
	var given []byte
	if pin != "" {
		given = []byte(pin)
	}
	return open(module, selector, given)
}

func mustOpen(t *testing.T, f *fakeModule) *Token {
	t.Helper()
	token, err := openFake(t, f, TokenSelector{}, testPIN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = token.Close() })
	return token
}

func goldenPayload(t *testing.T) []byte {
	return []byte(readText(t, "golden", "invoice-ordinary.json"))
}

func TestTheTokenKeySignsTheGoldenInvoiceAsThePkcs12KeyAndTheJavaLibraryDo(t *testing.T) {
	for _, l := range layouts {
		t.Run(l.name, func(t *testing.T) {
			f, fixture := standardModule(t, l.layout)
			token := mustOpen(t, f)
			credential, err := token.LoadBySerial(fixture.cert.SerialNumber.Text(16))
			if err != nil {
				t.Fatal(err)
			}
			if len(credential.CertificateChain) != 1 || !credential.CertificateChain[0].Equal(fixture.cert) {
				t.Fatalf("chain %v", credential.CertificateChain)
			}
			for _, scheme := range []signing.SignatureScheme{signing.DigestInfoRaw, signing.Sha256WithRsa} {
				f.signs = nil
				signer, err := signing.NewJwsRs256SignerWithScheme(credential.PrivateKey, nil, scheme)
				if err != nil {
					t.Fatal(err)
				}
				jws, err := signer.SignCompact(goldenPayload(t))
				if err != nil {
					t.Fatal(err)
				}
				if jws != readText(t, "cross", "go-signed.jws") || jws != readText(t, "cross", "java-signed.jws") {
					t.Fatalf("%v: the token's JWS is not the .p12's and Java's", scheme)
				}
				if !signing.Verifies(jws, fixture.cert) {
					t.Fatalf("%v: the token's JWS does not verify", scheme)
				}
				if len(f.signs) != 1 {
					t.Fatalf("%v: %d C_Sign calls, want exactly one", scheme, len(f.signs))
				}
				digest := sha256.Sum256([]byte(jws[:strings.LastIndexByte(jws, '.')]))
				if string(f.signs[0]) != sha256DigestInfoPrefix+string(digest[:]) {
					t.Fatalf("%v: C_Sign was not given the DigestInfo of the signing input", scheme)
				}
			}
			if f.initFlags != cryptoki.CKF_OS_LOCKING_OK {
				t.Fatalf("C_Initialize flags %d, want CKF_OS_LOCKING_OK", f.initFlags)
			}
		})
	}
}

func TestAWindowsModulesUndefinedHighBitsAreIgnored(t *testing.T) {
	f, fixture := standardModule(t, cryptoki.Windows64)
	f.garbage = true
	token := mustOpen(t, f)
	if _, err := token.LoadBySerial(fixture.cert.SerialNumber.Text(16)); err != nil {
		t.Fatal(err)
	}
}

func TestEveryBufferIsFreedAfterEachCall(t *testing.T) {
	f, fixture := standardModule(t, cryptoki.Unix64)
	token := mustOpen(t, f)
	credential, _ := token.LoadBySerial(fixture.cert.SerialNumber.Text(16))
	signer, _ := signing.NewJwsRs256Signer(credential.PrivateKey)
	if _, err := signer.SignCompact([]byte("{}")); err != nil {
		t.Fatal(err)
	}
	if n := f.memory.live(); n != 0 {
		t.Fatalf("%d buffers are still handed out", n)
	}
}

func TestTokenSelection(t *testing.T) {
	two := func() *fakeModule {
		f := newFakeModule(cryptoki.Unix64)
		f.addToken(1, "First", loginFlags)
		f.addSlot(2, nil)
		f.addToken(5, "Second", loginFlags)
		return f
	}
	for _, c := range []struct {
		name     string
		module   *fakeModule
		selector TokenSelector
		slot     uint64
		refusal  string
	}{
		{"by slot ID", two(), SlotID(5), 5, ""},
		{"by slot list index, counting slots with a token", two(), SlotListIndex(1), 5, ""},
		{"by label", two(), TokenLabel("First"), 1, ""},
		{"several tokens and no choice", two(), TokenSelector{}, 0,
			"Several tokens are present: [slot 1 'First', slot 5 'Second']; choose one by slot ID, slot list index " +
				"or token label"},
		{"an empty slot", two(), SlotID(2), 0, "No token is present in slot 2 of the PKCS#11 module " +
			"/opt/vendor/fake-pkcs11.so"},
		{"an index out of range", two(), SlotListIndex(2), 0, "slotListIndex 2 is out of range: 2 slots of the " +
			"PKCS#11 module /opt/vendor/fake-pkcs11.so hold a token"},
		{"an unknown label", two(), TokenLabel("Third"), 0,
			"No token is labelled 'Third': [slot 1 'First', slot 5 'Second']"},
		{"no token at all", newFakeModule(cryptoki.Unix64), TokenSelector{}, 0,
			"No token is present in any slot of the PKCS#11 module /opt/vendor/fake-pkcs11.so"},
	} {
		t.Run(c.name, func(t *testing.T) {
			token, err := openFake(t, c.module, c.selector, testPIN)
			if c.refusal != "" {
				if err == nil || err.Error() != c.refusal || !errors.Is(err, signing.ErrKeyStoreUnreadable) {
					t.Fatalf("got %v, want %q", err, c.refusal)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer token.Close()
			if token.Slot() != c.slot {
				t.Fatalf("slot %d, want %d", token.Slot(), c.slot)
			}
		})
	}
	f := two()
	f.addToken(7, "First", loginFlags)
	if _, err := openFake(t, f, TokenLabel("First"), testPIN); err == nil ||
		!strings.HasPrefix(err.Error(), "Several tokens are labelled 'First'") {
		t.Fatalf("a label two tokens share: %v", err)
	}
}

func TestTheSoleTokenIsChosenAndItsLabelKept(t *testing.T) {
	f, _ := standardModule(t, cryptoki.Unix64)
	token := mustOpen(t, f)
	if token.Label() != "UJP Token" || token.Slot() != 3 {
		t.Fatalf("%q in slot %d", token.Label(), token.Slot())
	}
}

func TestOpenRefusesWhatItCannotUse(t *testing.T) {
	for _, c := range []struct {
		config Config
		want   string
	}{
		{Config{}, "library is required: the absolute path of the token vendor's PKCS#11 module"},
		{Config{Library: "eTPKCS11.dll"}, "The PKCS#11 module is loaded by its absolute path only, got: 'eTPKCS11.dll'"},
		{Config{Library: absolute("module.so"), Token: SlotListIndex(-1)}, "slotListIndex must not be negative, got: -1"},
	} {
		_, err := Open(c.config, []byte(testPIN))
		if err == nil || err.Error() != c.want || !errors.Is(err, refusal.ErrInvalidArgument) {
			t.Fatalf("got %v, want %q", err, c.want)
		}
	}
}

func absolute(name string) string {
	path, _ := filepath.Abs(name)
	return path
}

func TestOpenRefusesAModuleThatDoesNotLoad(t *testing.T) {
	missing := absolute(filepath.Join(t.TempDir(), "no-such-module.so"))
	_, err := Open(Config{Library: missing}, []byte(testPIN))
	if err == nil || !errors.Is(err, signing.ErrKeyStoreUnreadable) ||
		!strings.HasPrefix(err.Error(), "Could not load the PKCS#11 module "+missing) {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), testPIN) {
		t.Fatal("the message carries the PIN")
	}
}

func TestTheLoaderLoadsAndInitializesAModuleOncePerPath(t *testing.T) {
	f, _ := standardModule(t, cryptoki.Unix64)
	loads := 0
	l := &loader{load: func(path string) (*native, error) {
		loads++
		return f.native(), nil
	}}
	first, err := l.get("/a")
	if err != nil {
		t.Fatal(err)
	}
	second, _ := l.get("/a")
	if first != second || loads != 1 || f.counts[cryptoki.FnInitialize] != 1 {
		t.Fatalf("loaded %d times, initialized %d times", loads, f.counts[cryptoki.FnInitialize])
	}

	broken := newFakeModule(cryptoki.Unix64)
	broken.fail[cryptoki.FnInitialize] = cryptoki.CKR_DEVICE_ERROR
	l = &loader{load: func(string) (*native, error) { return broken.native(), nil }}
	if _, err := l.get("/b"); err == nil || err.Error() != "C_Initialize failed: CKR_DEVICE_ERROR" {
		t.Fatalf("got %v", err)
	}
	if _, err := l.get("/b"); err == nil || broken.counts[cryptoki.FnInitialize] != 2 {
		t.Fatal("a module whose initialization failed is kept")
	}
	l = &loader{load: func(string) (*native, error) { return nil, errors.New("dlopen failed") }}
	if _, err := l.get("/c"); err == nil || err.Error() != "dlopen failed" {
		t.Fatalf("got %v", err)
	}
}

func TestAModuleInitializedElsewhereInTheProcessIsUsed(t *testing.T) {
	f, _ := standardModule(t, cryptoki.Unix64)
	module := f.native()
	if err := module.initialize(); err != nil {
		t.Fatal(err)
	}
	if err := module.initialize(); err != nil {
		t.Fatalf("CKR_CRYPTOKI_ALREADY_INITIALIZED is not an error: %v", err)
	}
}

func TestLogin(t *testing.T) {
	t.Run("a wrong PIN is named and not quoted", func(t *testing.T) {
		f, _ := standardModule(t, cryptoki.Unix64)
		_, err := openFake(t, f, TokenSelector{}, "wrong-pin-9999")
		if err == nil || err.Error() != "Could not log in to the token 'UJP Token' in slot 3 — check the PIN: "+
			"C_Login failed: CKR_PIN_INCORRECT" || !errors.Is(err, signing.ErrKeyStoreUnreadable) {
			t.Fatalf("got %v", err)
		}
		if strings.Contains(err.Error(), "wrong-pin-9999") {
			t.Fatal("the message carries the PIN")
		}
		if len(f.sessions) != 0 {
			t.Fatal("the session of a failed login is left open")
		}
	})
	t.Run("a locked PIN", func(t *testing.T) {
		f, _ := standardModule(t, cryptoki.Unix64)
		f.fail[cryptoki.FnLogin] = cryptoki.CKR_PIN_LOCKED
		if _, err := openFake(t, f, TokenSelector{}, testPIN); err == nil ||
			!strings.HasSuffix(err.Error(), "CKR_PIN_LOCKED") {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("no PIN for a token that needs one", func(t *testing.T) {
		f, _ := standardModule(t, cryptoki.Unix64)
		if _, err := openFake(t, f, TokenSelector{}, ""); err == nil ||
			err.Error() != "The token 'UJP Token' in slot 3 requires a PIN" {
			t.Fatalf("got %v", err)
		}
		if f.counts[cryptoki.FnLogin] != 0 || len(f.sessions) != 0 {
			t.Fatal("a login was tried, or the session left open")
		}
	})
	t.Run("no PIN on a protected authentication path asks the token", func(t *testing.T) {
		f, _ := standardModule(t, cryptoki.Unix64)
		f.tokens[3].info.Flags |= cryptoki.CKF_PROTECTED_AUTH_PATH
		token, err := openFake(t, f, TokenSelector{}, "")
		if err != nil {
			t.Fatal(err)
		}
		defer token.Close()
		if len(f.logins) != 1 || f.logins[0] != "user 1 pin false" {
			t.Fatalf("logins %v", f.logins)
		}
	})
	t.Run("a token that needs no login is not logged in without a PIN", func(t *testing.T) {
		f, _ := standardModule(t, cryptoki.Unix64)
		f.tokens[3].info.Flags = cryptoki.CKF_TOKEN_INITIALIZED
		token, err := openFake(t, f, TokenSelector{}, "")
		if err != nil {
			t.Fatal(err)
		}
		defer token.Close()
		if f.counts[cryptoki.FnLogin] != 0 {
			t.Fatal("logged in")
		}
	})
	t.Run("a second token of the process on the same token shares its login", func(t *testing.T) {
		f, _ := standardModule(t, cryptoki.Unix64)
		module := f.native()
		_ = module.initialize()
		first, err := open(module, TokenSelector{}, []byte(testPIN))
		if err != nil {
			t.Fatal(err)
		}
		second, err := open(module, TokenSelector{}, []byte(testPIN))
		if err != nil {
			t.Fatalf("CKR_USER_ALREADY_LOGGED_IN is not an error: %v", err)
		}
		_ = first.Close()
		_ = second.Close()
		if f.tokens[3].loggedIn {
			t.Fatal("closing the last session does not log out")
		}
	})
	t.Run("a session that does not open", func(t *testing.T) {
		f, _ := standardModule(t, cryptoki.Unix64)
		f.fail[cryptoki.FnOpenSession] = cryptoki.CKR_TOKEN_NOT_RECOGNIZED
		if _, err := openFake(t, f, TokenSelector{}, testPIN); err == nil ||
			err.Error() != "Could not open a session on the token 'UJP Token' in slot 3: C_OpenSession failed: "+
				"CKR_TOKEN_NOT_RECOGNIZED" {
			t.Fatalf("got %v", err)
		}
	})
}

func TestTheModulesOwnFailuresWhileChoosingAToken(t *testing.T) {
	for _, c := range []struct {
		function int
		selector TokenSelector
		want     string
	}{
		{cryptoki.FnGetSlotList, TokenSelector{}, "Could not list the slots of the PKCS#11 module " +
			"/opt/vendor/fake-pkcs11.so: C_GetSlotList failed: CKR_DEVICE_ERROR"},
		{cryptoki.FnGetTokenInfo, TokenSelector{}, "Could not read the token in slot 3: C_GetTokenInfo failed: " +
			"CKR_DEVICE_ERROR"},
		{cryptoki.FnGetTokenInfo, SlotID(3), "Could not read the token in slot 3: C_GetTokenInfo failed: " +
			"CKR_DEVICE_ERROR"},
	} {
		f, _ := standardModule(t, cryptoki.Unix64)
		f.fail[c.function] = cryptoki.CKR_DEVICE_ERROR
		if _, err := openFake(t, f, c.selector, testPIN); err == nil || err.Error() != c.want {
			t.Fatalf("got %v, want %q", err, c.want)
		}
	}
}

func TestPrivateKeyAndCertificateChainByAlias(t *testing.T) {
	for _, l := range layouts {
		t.Run(l.name, func(t *testing.T) {
			f, fixture := standardModule(t, l.layout)
			token := mustOpen(t, f)
			key, err := token.PrivateKey("ujp-test")
			if err != nil {
				t.Fatal(err)
			}
			if !fixture.key.PublicKey.Equal(key.Public()) {
				t.Fatal("the key's public half is not the fixture's")
			}
			chain, err := token.CertificateChain("ujp-test")
			if err != nil || len(chain) != 1 || !chain[0].Equal(fixture.cert) {
				t.Fatalf("chain %v, %v", chain, err)
			}
			credential, err := token.Credential("ujp-test")
			if err != nil || len(credential.CertificateChain) != 1 {
				t.Fatalf("credential %v, %v", credential, err)
			}
		})
	}
}

func TestAliasRefusalsAreJavasKeyStoreEntries(t *testing.T) {
	f, fixture := standardModule(t, cryptoki.Unix64)
	other := loadFixture(t, "test-signing-key-2.p12")
	f.addObject(3, map[uint64][]byte{cryptoki.CKA_CLASS: f.ulong(cryptoki.CKO_SECRET_KEY),
		cryptoki.CKA_LABEL: []byte("a-secret"), cryptoki.CKA_ID: {9}})
	f.addKey(3, "twice", []byte{2}, fixture.key)
	f.addKey(3, "twice", []byte{3}, other.key)
	f.addCertificate(3, "cert-only", []byte{4}, other.cert.Raw)
	f.addKey(3, "no-certificate", []byte{5}, other.key)
	token := mustOpen(t, f)

	for _, c := range []struct {
		alias string
		key   string
		chain string
	}{
		{"missing", "No such alias in keystore: 'missing'", "No certificate chain for alias: 'missing'"},
		{"a-secret", "Alias 'a-secret' is not a private key entry", "No certificate chain for alias: 'a-secret'"},
		{"cert-only", "No such alias in keystore: 'cert-only'", "No certificate chain for alias: 'cert-only'"},
		{"twice", "Several private keys on the token have the label 'twice'",
			"Several private keys on the token have the label 'twice'"},
		{"no-certificate", "", "No certificate chain for alias: 'no-certificate'"},
	} {
		_, err := token.PrivateKey(c.alias)
		if c.key == "" && err != nil || c.key != "" && (err == nil || err.Error() != c.key ||
			!errors.Is(err, signing.ErrKeyEntry)) {
			t.Fatalf("PrivateKey(%q): got %v, want %q", c.alias, err, c.key)
		}
		_, err = token.CertificateChain(c.alias)
		if err == nil || err.Error() != c.chain || !errors.Is(err, signing.ErrKeyEntry) {
			t.Fatalf("CertificateChain(%q): got %v, want %q", c.alias, err, c.chain)
		}
	}
	if _, err := token.Credential("missing"); err == nil {
		t.Fatal("Credential of a missing alias")
	}
	if _, err := token.Credential("no-certificate"); err == nil {
		t.Fatal("Credential without a certificate")
	}
}

func TestAKeyThatIsNotRSAOrShowsNoPublicHalfIsRefused(t *testing.T) {
	f, fixture := standardModule(t, cryptoki.Unix64)
	ec := f.addKey(3, "ec", []byte{7}, fixture.key)
	f.objects[ec].attrs[cryptoki.CKA_KEY_TYPE] = f.ulong(cryptoki.CKK_EC)
	bare := f.addKey(3, "bare", []byte{8}, fixture.key)
	delete(f.objects[bare].attrs, cryptoki.CKA_MODULUS)
	viaCert := f.addKey(3, "via-cert", []byte{1, 1}, fixture.key)
	delete(f.objects[viaCert].attrs, cryptoki.CKA_MODULUS)
	f.addCertificate(3, "via-cert", []byte{1, 1}, fixture.cert.Raw)
	token := mustOpen(t, f)

	if _, err := token.PrivateKey("ec"); err == nil || err.Error() != "Alias 'ec' is not an RSA key: RS256 needs one" {
		t.Fatalf("got %v", err)
	}
	if _, err := token.PrivateKey("bare"); err == nil || err.Error() != "Alias 'bare' has no RSA public key on the "+
		"token: neither its modulus nor an RSA certificate" {
		t.Fatalf("got %v", err)
	}
	key, err := token.PrivateKey("via-cert")
	if err != nil || !fixture.key.PublicKey.Equal(key.Public()) {
		t.Fatalf("the certificate's key is the public half: %v", err)
	}
}

func TestRSAPublicKeyRefusesWhatIsNotOne(t *testing.T) {
	for _, c := range []struct{ modulus, exponent []byte }{{nil, []byte{1}}, {[]byte{1}, nil},
		{[]byte{1}, []byte{0}}, {[]byte{1}, []byte{1, 2, 3, 4, 5}}} {
		if rsaPublicKey(c.modulus, c.exponent) != nil {
			t.Fatalf("%x %x read as a key", c.modulus, c.exponent)
		}
	}
}

// certificateFixture is a CA and a leaf it issued, made for the test with throwaway keys.
func certificateFixture(t *testing.T) (ca, leaf *x509.Certificate, leafKey *rsa.PrivateKey) {
	t.Helper()
	caKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	leafKey, _ = rsa.GenerateKey(rand.Reader, 2048)
	caTemplate := &x509.Certificate{SerialNumber: big.NewInt(0x0CA), Subject: pkix.Name{CommonName: "Test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ = x509.ParseCertificate(caDER)
	leafTemplate := &x509.Certificate{SerialNumber: big.NewInt(0x1EAF), Subject: pkix.Name{CommonName: "Leaf"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, ca, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ = x509.ParseCertificate(leafDER)
	return ca, leaf, leafKey
}

func TestTheChainIsTheLeafAndItsIssuersOnTheToken(t *testing.T) {
	ca, leaf, leafKey := certificateFixture(t)
	f := newFakeModule(cryptoki.Unix64)
	f.addToken(0, "T", loginFlags)
	f.addKey(0, "leaf", nil, leafKey)
	f.addCertificate(0, "leaf", nil, leaf.Raw)
	f.addCertificate(0, "ca", []byte{0xCA}, ca.Raw)
	f.addCertificate(0, "broken", []byte{0xBB}, []byte("not DER"))
	token := mustOpen(t, f)

	chain, err := token.CertificateChain("leaf")
	if err != nil || len(chain) != 2 || !chain[0].Equal(leaf) || !chain[1].Equal(ca) {
		t.Fatalf("a key without an ID finds its certificate by label, then the issuer: %v, %v", chain, err)
	}
	credential, err := token.LoadBySerial("1e:af")
	if err != nil || len(credential.CertificateChain) != 2 {
		t.Fatalf("by serial: %v, %v", credential, err)
	}
	if _, err := token.LoadBySerial("CA"); err == nil || err.Error() != "The entry 'ca' with serial ca is a "+
		"certificate alone: it has no private key" {
		t.Fatalf("got %v", err)
	}
}

func TestAKeysCertificateThatIsNotDERIsRefused(t *testing.T) {
	f, fixture := standardModule(t, cryptoki.Unix64)
	f.addKey(3, "broken", []byte{6}, fixture.key)
	f.addCertificate(3, "broken", []byte{6}, []byte("not a certificate"))
	token := mustOpen(t, f)
	if _, err := token.CertificateChain("broken"); err == nil ||
		err.Error() != "Non-X.509 certificate found in chain for alias: 'broken'" {
		t.Fatalf("got %v", err)
	}
}

func TestLoadBySerialRefusalsAreTheWindowsStores(t *testing.T) {
	f, fixture := standardModule(t, cryptoki.Unix64)
	other := loadFixture(t, "test-signing-key-2.p12")
	f.addCertificate(3, "", []byte{0xAB}, other.cert.Raw)
	f.addCertificate(3, "copy", nil, other.cert.Raw)
	token := mustOpen(t, f)
	otherSerial := other.cert.SerialNumber.Text(16)

	for _, c := range []struct {
		serial string
		want   string
	}{
		{"not hex", "A certificate serial number is hexadecimal digits, got: 'not hex'"},
		{"0", "No entry in the PKCS11 keystore has a certificate with serial 0"},
		{otherSerial, "Several entries in the PKCS11 keystore have a certificate with serial " + otherSerial +
			": [id:ab, copy]"},
	} {
		_, err := token.LoadBySerial(c.serial)
		if err == nil || err.Error() != c.want {
			t.Fatalf("got %v, want %q", err, c.want)
		}
	}
	if _, err := token.LoadBySerial("x"); !errors.Is(err, refusal.ErrInvalidArgument) {
		t.Fatal("a serial that is not hex is an invalid argument")
	}
	var signingError *signing.SigningError
	if _, err := token.LoadBySerial("0"); !errors.As(err, &signingError) {
		t.Fatal("a missing entry is a SigningError")
	}
	if _, err := token.LoadBySerial("00:" + strings.ToUpper(fixture.cert.SerialNumber.Text(16))); err != nil {
		t.Fatalf("leading zeros, colons and case are ignored: %v", err)
	}
}

func TestLoadBySerialRefusesAKeyThatCannotSign(t *testing.T) {
	f, fixture := standardModule(t, cryptoki.Unix64)
	f.objects[101].attrs[cryptoki.CKA_KEY_TYPE] = f.ulong(cryptoki.CKK_EC)
	token := mustOpen(t, f)
	serial := fixture.cert.SerialNumber.Text(16)
	_, err := token.LoadBySerial(serial)
	if err == nil || err.Error() != "The key entry for serial "+serial+" cannot be used for signing: Alias "+
		"'ujp-test' is not an RSA key: RS256 needs one" {
		t.Fatalf("got %v", err)
	}

	f, fixture = standardModule(t, cryptoki.Unix64)
	f.addKey(3, "second", []byte{1}, fixture.key)
	token = mustOpen(t, f)
	if _, err := token.LoadBySerial(serial); err == nil || !strings.HasSuffix(err.Error(),
		"several private keys on the token belong to the entry 'ujp-test'") {
		t.Fatalf("got %v", err)
	}
}

func TestACertificateWithNeitherIDNorLabelHasNoKey(t *testing.T) {
	f := newFakeModule(cryptoki.Unix64)
	fixture := loadFixture(t, "test-signing-key.p12")
	f.addToken(0, "T", loginFlags)
	f.addKey(0, "", nil, fixture.key)
	f.addCertificate(0, "", nil, fixture.cert.Raw)
	token := mustOpen(t, f)
	if _, err := token.LoadBySerial(fixture.cert.SerialNumber.Text(16)); err == nil ||
		!strings.HasSuffix(err.Error(), "is a certificate alone: it has no private key") {
		t.Fatalf("got %v", err)
	}
}

func TestTheModulesFailuresWhileSearching(t *testing.T) {
	for _, function := range []int{cryptoki.FnFindObjectsInit, cryptoki.FnGetAttributeValue} {
		f, fixture := standardModule(t, cryptoki.Unix64)
		token := mustOpen(t, f)
		f.fail[function] = cryptoki.CKR_DEVICE_REMOVED
		if _, err := token.PrivateKey("ujp-test"); err == nil || !strings.HasSuffix(err.Error(), "CKR_DEVICE_REMOVED") {
			t.Fatalf("PrivateKey: %v", err)
		}
		if _, err := token.CertificateChain("ujp-test"); err == nil {
			t.Fatal("CertificateChain")
		}
		if _, err := token.LoadBySerial(fixture.cert.SerialNumber.Text(16)); err == nil ||
			!strings.HasPrefix(err.Error(), "Could not read the PKCS11 keystore: ") {
			t.Fatalf("LoadBySerial: %v", err)
		}
	}
}

func TestAFailureAfterTheKeyIsFoundIsNamed(t *testing.T) {
	f, fixture := standardModule(t, cryptoki.Unix64)
	token := mustOpen(t, f)
	// The search reads each key's label and ID, then signerFor reads its type and modulus: the fourth
	// C_GetAttributeValue (two passes each) is signerFor's first.
	f.fail[cryptoki.FnGetAttributeValue] = cryptoki.CKR_DEVICE_ERROR
	f.failAt[cryptoki.FnGetAttributeValue] = f.counts[cryptoki.FnGetAttributeValue] + 3
	if _, err := token.PrivateKey("ujp-test"); err == nil || !strings.HasPrefix(err.Error(),
		"Could not read the key for alias 'ujp-test': ") {
		t.Fatalf("got %v", err)
	}
	// The secret-key search after no private key matched.
	f.fail = map[int]uint64{cryptoki.FnFindObjectsInit: cryptoki.CKR_DEVICE_ERROR}
	f.failAt = map[int]int{cryptoki.FnFindObjectsInit: f.counts[cryptoki.FnFindObjectsInit] + 2}
	if _, err := token.PrivateKey("missing"); err == nil || !strings.HasPrefix(err.Error(), "Could not search") {
		t.Fatalf("got %v", err)
	}
	// The certificate search of a key whose public half comes from its certificate.
	f, fixture = standardModule(t, cryptoki.Unix64)
	delete(f.objects[101].attrs, cryptoki.CKA_MODULUS)
	token = mustOpen(t, f)
	f.fail = map[int]uint64{cryptoki.FnFindObjectsInit: cryptoki.CKR_DEVICE_ERROR}
	f.failAt = map[int]int{cryptoki.FnFindObjectsInit: f.counts[cryptoki.FnFindObjectsInit] + 2}
	if _, err := token.PrivateKey("ujp-test"); err == nil || !strings.HasPrefix(err.Error(),
		"Could not read the key for alias 'ujp-test': ") {
		t.Fatalf("got %v", err)
	}
	// The chain's certificate search.
	f.fail = map[int]uint64{cryptoki.FnFindObjectsInit: cryptoki.CKR_DEVICE_ERROR}
	f.failAt = map[int]int{cryptoki.FnFindObjectsInit: f.counts[cryptoki.FnFindObjectsInit] + 2}
	if _, err := token.CertificateChain("ujp-test"); err == nil || !strings.HasPrefix(err.Error(), "Could not search") {
		t.Fatalf("got %v", err)
	}
	// The key search of LoadBySerial.
	f.fail = map[int]uint64{cryptoki.FnFindObjectsInit: cryptoki.CKR_DEVICE_ERROR}
	f.failAt = map[int]int{cryptoki.FnFindObjectsInit: f.counts[cryptoki.FnFindObjectsInit] + 2}
	if _, err := token.LoadBySerial(fixture.cert.SerialNumber.Text(16)); err == nil ||
		!strings.Contains(err.Error(), "cannot be used for signing") {
		t.Fatalf("got %v", err)
	}
	// A certificate whose value cannot be read.
	f.fail = map[int]uint64{cryptoki.FnGetAttributeValue: cryptoki.CKR_DEVICE_ERROR}
	f.failAt = map[int]int{cryptoki.FnGetAttributeValue: f.counts[cryptoki.FnGetAttributeValue] + 3}
	if _, err := token.LoadBySerial(fixture.cert.SerialNumber.Text(16)); err == nil {
		t.Fatal("LoadBySerial")
	}
}

func TestSigning(t *testing.T) {
	f, fixture := standardModule(t, cryptoki.Unix64)
	token := mustOpen(t, f)
	key, _ := token.PrivateKey("ujp-test")
	digest := sha256.Sum256([]byte("payload"))

	if _, err := key.Sign(nil, digest[:], &rsa.PSSOptions{Hash: crypto.SHA256}); !errors.Is(err,
		ErrUnsupportedSignature) {
		t.Fatalf("PSS: %v", err)
	}
	if _, err := key.Sign(nil, digest[:], crypto.SHA512); !errors.Is(err, ErrUnsupportedSignature) {
		t.Fatalf("SHA-512: %v", err)
	}
	if _, err := key.Sign(nil, digest[:5], crypto.SHA256); !errors.Is(err, ErrUnsupportedSignature) {
		t.Fatalf("a short hash: %v", err)
	}
	signature, err := key.Sign(nil, digest[:], crypto.SHA256)
	if err != nil || rsa.VerifyPKCS1v15(&fixture.key.PublicKey, crypto.SHA256, digest[:], signature) != nil {
		t.Fatalf("SHA-256: %v", err)
	}

	f.fail[cryptoki.FnSignInit] = cryptoki.CKR_KEY_FUNCTION_NOT_PERMITTED
	if _, err := key.Sign(nil, digest[:], crypto.SHA256); err == nil ||
		err.Error() != "C_SignInit failed: CKR_KEY_FUNCTION_NOT_PERMITTED" {
		t.Fatalf("got %v", err)
	}
	delete(f.fail, cryptoki.FnSignInit)
	f.fail[cryptoki.FnSign] = cryptoki.CKR_FUNCTION_CANCELED
	if _, err := key.Sign(nil, digest[:], crypto.SHA256); err == nil ||
		err.Error() != "C_Sign failed: CKR_FUNCTION_CANCELED" {
		t.Fatalf("got %v", err)
	}
}

func TestAKeyThatAsksForThePinAtEverySignatureIsLoggedInForIt(t *testing.T) {
	f, fixture := standardModule(t, cryptoki.Windows64)
	f.objects[101].attrs[cryptoki.CKA_ALWAYS_AUTHENTICATE] = []byte{1}
	token := mustOpen(t, f)
	credential, _ := token.LoadBySerial(fixture.cert.SerialNumber.Text(16))
	signer, _ := signing.NewJwsRs256Signer(credential.PrivateKey)
	jws, err := signer.SignCompact(goldenPayload(t))
	if err != nil || jws != readText(t, "cross", "go-signed.jws") {
		t.Fatalf("got %v", err)
	}
	if f.logins[len(f.logins)-1] != "user 2 pin true" {
		t.Fatalf("logins %v", f.logins)
	}
	f.fail[cryptoki.FnLogin] = cryptoki.CKR_PIN_EXPIRED
	if _, err := signer.SignCompact(goldenPayload(t)); err == nil ||
		!strings.Contains(err.Error(), "Failed to compute the RS256 signature") {
		t.Fatalf("got %v", err)
	}
}

func TestAClosedTokenRefusesEverything(t *testing.T) {
	f, fixture := standardModule(t, cryptoki.Unix64)
	token, _ := openFake(t, f, TokenSelector{}, testPIN)
	key, _ := token.PrivateKey("ujp-test")
	if err := token.Close(); err != nil {
		t.Fatal(err)
	}
	if err := token.Close(); err != nil {
		t.Fatal("a second Close")
	}
	if token.pin != nil {
		t.Fatal("the PIN is kept after Close")
	}
	digest := sha256.Sum256(nil)
	for name, err := range map[string]error{
		"PrivateKey":       second(token.PrivateKey("ujp-test")),
		"CertificateChain": second(token.CertificateChain("ujp-test")),
		"LoadBySerial":     second(token.LoadBySerial(fixture.cert.SerialNumber.Text(16))),
		"Sign":             second(key.Sign(nil, digest[:], crypto.SHA256)),
	} {
		if !errors.Is(err, refusal.ErrIllegalState) || err.Error() != "The PKCS#11 token is closed" {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func second[T any](_ T, err error) error { return err }

func TestOpenKeepsACopyOfThePinThatTheCallerMayClear(t *testing.T) {
	f, _ := standardModule(t, cryptoki.Unix64)
	pin := []byte(testPIN)
	module := f.native()
	_ = module.initialize()
	token, err := open(module, TokenSelector{}, pin)
	if err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	clear(pin)
	if string(token.pin) != testPIN {
		t.Fatal("the token's PIN is the caller's buffer")
	}
}

func TestAnECCertificateIsNotAPublicHalf(t *testing.T) {
	ecKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	template := &x509.Certificate{SerialNumber: big.NewInt(77), Subject: pkix.Name{CommonName: "EC"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, _ := x509.CreateCertificate(rand.Reader, template, template, &ecKey.PublicKey, ecKey)
	f, fixture := standardModule(t, cryptoki.Unix64)
	key := f.addKey(3, "ec-cert", []byte{0xEC}, fixture.key)
	delete(f.objects[key].attrs, cryptoki.CKA_MODULUS)
	f.addCertificate(3, "ec-cert", []byte{0xEC}, der)
	token := mustOpen(t, f)
	if _, err := token.PrivateKey("ec-cert"); err == nil || !strings.Contains(err.Error(), "has no RSA public key") {
		t.Fatalf("got %v", err)
	}
}
