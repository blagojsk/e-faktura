package signing

import (
	"crypto/rsa"
	"crypto/x509"
	"errors"
	"math/big"
	"runtime"
	"strings"
	"testing"

	"github.com/blagojsk/e-faktura/golang/internal/pkcs12"
	"github.com/blagojsk/e-faktura/golang/internal/refusal"
)

// findInPkcs12 (Java's WindowsKeyStores.find) driven with PKCS#12 keystores, which is all this repository can do:
// the code that opens the Windows personal store needs Windows and a real certificate.

func decodeFixtureStore(t *testing.T, name string) *pkcs12.Store {
	t.Helper()
	return must(pkcs12.Decode(keystoreBytes(t, name), fixturePassword()))
}

func fixtureStore(t *testing.T) *pkcs12.Store {
	t.Helper()
	return decodeFixtureStore(t, "test-signing-key.p12")
}

func certificateOf(store *pkcs12.Store, alias string) *x509.Certificate {
	return store.Entry(alias).Certificate()
}

func hexOf(certificate *x509.Certificate) string {
	return certificate.SerialNumber.Text(16)
}

func spaced(hex, separator string) string {
	var out strings.Builder
	for i := 0; i < len(hex); i += 2 {
		if i > 0 {
			out.WriteString(separator)
		}
		out.WriteString(hex[i:min(i+2, len(hex))])
	}
	return out.String()
}

func TestWindowsKeyStores_anEntryIsFoundByItsCertificatesSerial(t *testing.T) {
	store := fixtureStore(t)
	certificate := certificateOf(store, "ujp-test")

	credential, err := findInPkcs12(store, hexOf(certificate), fixturePassword())

	if err != nil {
		t.Fatal(err)
	}
	if !credential.CertificateChain[0].Equal(certificate) {
		t.Fatal("another certificate")
	}
	if _, ok := credential.PrivateKey.Public().(*rsa.PublicKey); !ok {
		t.Fatalf("not an RSA key: %T", credential.PrivateKey)
	}
}

func TestWindowsKeyStores_theSerialIsReadWithoutRegardToCaseLeadingZerosSpacesOrColons(t *testing.T) {
	store := fixtureStore(t)
	certificate := certificateOf(store, "ujp-test")
	hex := hexOf(certificate)

	for _, spelling := range []string{
		strings.ToUpper(hex),
		"000" + hex,
		"00" + strings.ToUpper(hex),
		spaced(hex, " "),
		spaced(strings.ToUpper(hex), ":"),
		"  " + spaced(hex, " ") + "  ",
	} {
		credential, err := findInPkcs12(store, spelling, fixturePassword())
		if err != nil {
			t.Errorf("serial written as '%s': %v", spelling, err)
		} else if !credential.CertificateChain[0].Equal(certificate) {
			t.Errorf("serial written as '%s': another certificate", spelling)
		}
	}
}

func TestWindowsKeyStores_aSerialNoCertificateHasIsRefusedByName(t *testing.T) {
	store := fixtureStore(t)
	other := new(big.Int).Add(certificateOf(store, "ujp-test").SerialNumber, big.NewInt(1)).Text(16)

	_, err := findInPkcs12(store, other, fixturePassword())

	requireSigningError(t, err)
	requireMessage(t, err, "No entry", other)
}

func TestWindowsKeyStores_twoEntriesWithTheSameSerialAreRefusedWithTheirAliases(t *testing.T) {
	store := decodeFixtureStore(t, "two-key-entries.p12")

	_, err := findInPkcs12(store, hexOf(certificateOf(store, "first")), fixturePassword())

	requireSigningError(t, err)
	requireMessage(t, err, "Several entries", "first", "second")
}

func TestWindowsKeyStores_aMatchThatIsNotAPrivateKeyIsRefused(t *testing.T) {
	certificateOnly := decodeFixtureStore(t, "certificate-only.p12")
	certificate := certificateOf(certificateOnly, "just-a-certificate")

	_, err := findInPkcs12(certificateOnly, hexOf(certificate), fixturePassword())

	requireSigningError(t, err)
	requireMessage(t, err, "just-a-certificate", "no private key")
}

func TestWindowsKeyStores_aKeyThatCannotBeRecoveredIsAnErrorOfThisLibrary(t *testing.T) {
	store := fixtureStore(t)

	_, err := findInPkcs12(store, hexOf(certificateOf(store, "ujp-test")), []byte("wrong"))

	signingErr := requireSigningError(t, err)
	requireMessage(t, err, "cannot be used for signing")
	if signingErr.Cause == nil {
		t.Fatal("no cause")
	}
}

// Java's null serial (a NullPointerException) has no Go equivalent but the empty string, which is no serial.
func TestWindowsKeyStores_aSerialThatIsNotHexadecimalIsRefused(t *testing.T) {
	store := fixtureStore(t)

	for _, c := range []struct{ serial, message string }{
		{"5a3c0g", "hexadecimal"},
		{"  ", ""},
		{"-5a", ""},
		{"", ""},
	} {
		_, err := findInPkcs12(store, c.serial, fixturePassword())
		if !errors.Is(err, refusal.ErrInvalidArgument) {
			t.Errorf("'%s': got %v", c.serial, err)
		} else if !strings.Contains(err.Error(), c.message) {
			t.Errorf("'%s': message %q lacks %q", c.serial, err.Error(), c.message)
		}
	}
}

func TestWindowsKeyStores_theSignerForAStoreKeyUsesSha256WithRsaAndItsSignatureVerifies(t *testing.T) {
	store := fixtureStore(t)
	credential := must(findInPkcs12(store, hexOf(certificateOf(store, "ujp-test")), fixturePassword()))
	payload := []byte(`{"euid":"E"}`)

	jws := must(must(WindowsSignerFor(credential)).SignCompact(payload))

	if !Verifies(jws, credential.CertificateChain[0]) {
		t.Fatal("does not verify")
	}
	// Key only: the header is the bare two members, with no x5c.
	if header := string(decodePart(t, strings.Split(jws, ".")[0])); header != `{"alg":"RS256","typ":"JWT"}` {
		t.Fatalf("header %s", header)
	}
	// The scheme is the SHA256withRSA one, and that gives the same bytes as the DigestInfo one.
	explicit := must(must(NewJwsRs256SignerWithScheme(credential.PrivateKey, nil, Sha256WithRsa)).SignCompact(payload))
	if jws != explicit {
		t.Fatal("not the Sha256WithRsa token")
	}
	keyOnly := must(must(NewJwsRs256Signer(credential.PrivateKey)).SignCompact(payload))
	if jws != keyOnly {
		t.Fatal("not the DigestInfoRaw token")
	}
}

// Java's null credential (a NullPointerException) is the zero credential in Go, which holds no key.
func TestWindowsKeyStores_aNullCredentialIsRefused(t *testing.T) {
	_, err := WindowsSignerFor(SigningCredential{})

	if !errors.Is(err, refusal.ErrInvalidArgument) {
		t.Fatalf("got %v", err)
	}
}

func TestWindowsKeyStores_loadSaysSoOnASystemWithoutTheWindowsStore(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Windows store exists here")
	}

	_, err := LoadWindowsStore("01")

	if !errors.Is(err, refusal.ErrIllegalState) || !errors.Is(err, ErrWindowsStoreUnavailable) {
		t.Fatalf("got %v", err)
	}
	requireMessage(t, err, "Windows-MY")
}

func TestWindowsKeyStores_loadRefusesANonHexSerialBeforeTouchingAnyStore(t *testing.T) {
	_, err := LoadWindowsStore("not hex")

	if !errors.Is(err, refusal.ErrInvalidArgument) {
		t.Fatalf("got %v", err)
	}
}

// What LoadWindowsStore returns off Windows is built by a function every platform compiles, so its matching is
// checked here even where the Windows store exists.
func TestGo_theUnavailableStoreErrorMatchesBothSentinelsAndNamesTheStore(t *testing.T) {
	err := windowsUnavailable()

	if !errors.Is(err, ErrWindowsStoreUnavailable) || !errors.Is(err, refusal.ErrIllegalState) {
		t.Fatalf("got %v", err)
	}
	if errors.Is(err, refusal.ErrInvalidArgument) {
		t.Fatal("matches a kind it is not")
	}
	requireMessage(t, err, "Windows-MY", "only on Windows")
}
