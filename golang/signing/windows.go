package signing

import (
	"crypto"
	"crypto/x509"
	"errors"
	"math/big"
	"regexp"
	"slices"
	"strings"

	"github.com/blagojsk/e-faktura/golang/internal/pkcs12"
	"github.com/blagojsk/e-faktura/golang/internal/refusal"
)

// ErrWindowsStoreUnavailable is LoadWindowsStore's refusal on a system without the Windows certificate store:
// Java's IllegalStateException on a JDK without Windows-MY. It matches efaktura.ErrIllegalState too.
var ErrWindowsStoreUnavailable = errors.New("the Windows-MY certificate store can be read only on Windows")

const windowsStore = "Windows-MY"

// storeEntry is one entry of a keystore as find sees it, whatever the store: a PKCS#12 store in memory or the
// Windows personal store.
type storeEntry struct {
	alias string
	cert  *x509.Certificate
	isKey bool
	chain []*x509.Certificate
	key   func() (crypto.Signer, error)
}

// LoadWindowsStore returns the private key and certificate chain of the one entry of the current user's Windows
// personal store (Windows-MY) whose certificate has serial number certificateSerialHex. Windows lists there every
// certificate installed for the user, whether it was imported from a .pfx or sits on a USB token whose vendor
// middleware registered it, so a caller that finds its key here needs no per-vendor PKCS#11 module. That is why
// the agent that signs on a company's own machine is built on this first.
//
// The entry is addressed by the serial number of its certificate, which the certificate dialog of Windows shows
// and which the gateway wants in X-SERIAL-NUMBER anyway; an alias in this store means nothing outside the
// machine. The serial is hexadecimal in any case; spaces, colons and leading zeros are ignored, so what the
// certificate dialog shows works as it is.
//
// The key is never exported: the credential's PrivateKey signs inside the key storage provider (CNG), which asks
// the person for the token's PIN itself. Sign with WindowsSignerFor.
//
// It refuses a serial that is not hexadecimal with efaktura.ErrInvalidArgument before touching any store,
// returns ErrWindowsStoreUnavailable off Windows, and a *SigningError when the store cannot be read, or holds no
// entry, several entries, or an entry that is not a private key, for that serial.
//
// The Windows path compiles only on Windows and is excluded from the coverage floor, as the Java library excludes
// its PKCS#11 class: it needs a certificate with a private key in the user's store, which no CI runner has.
func LoadWindowsStore(certificateSerialHex string) (SigningCredential, error) {
	serial, err := parseSerial(certificateSerialHex)
	if err != nil {
		return SigningCredential{}, err
	}
	entries, closeStore, err := openWindowsStore()
	if err != nil {
		return SigningCredential{}, err
	}
	defer closeStore()
	return find(windowsStore+" keystore", entries, serial)
}

// WindowsSignerFor is the signer for a key from the Windows store: key only, so no x5c, and Sha256WithRsa. The
// scheme is set here so that it is not left for a caller to remember.
func WindowsSignerFor(credential SigningCredential) (*JwsRs256Signer, error) {
	return NewJwsRs256SignerWithScheme(credential.PrivateKey, nil, Sha256WithRsa)
}

// findInPkcs12 is LoadWindowsStore's lookup over a PKCS#12 store, whose entries are protected by password: what
// the tests drive, since the Windows store needs Windows and a real certificate.
func findInPkcs12(store *pkcs12.Store, certificateSerialHex string, password []byte) (SigningCredential, error) {
	serial, err := parseSerial(certificateSerialHex)
	if err != nil {
		return SigningCredential{}, err
	}
	entries := make([]storeEntry, 0, len(store.Entries))
	for _, e := range store.Entries {
		entry := e
		entries = append(entries, storeEntry{alias: e.Alias, cert: e.Certificate(), isKey: e.IsKeyEntry(),
			chain: e.Chain, key: func() (crypto.Signer, error) { return privateKeyEntry(store, entry.Alias, password) }})
	}
	return find("PKCS12 keystore", entries, serial)
}

func find(describe string, entries []storeEntry, serial *big.Int) (SigningCredential, error) {
	hexSerial := serial.Text(16)
	var matches []storeEntry
	for _, e := range entries {
		if e.cert != nil && e.cert.SerialNumber.Cmp(serial) == 0 {
			matches = append(matches, e)
		}
	}
	if len(matches) == 0 {
		return SigningCredential{}, &SigningError{Message: "No entry in the " + describe +
			" has a certificate with serial " + hexSerial}
	}
	if len(matches) > 1 {
		aliases := make([]string, len(matches))
		for i, m := range matches {
			aliases[i] = m.alias
		}
		return SigningCredential{}, &SigningError{Message: "Several entries in the " + describe +
			" have a certificate with serial " + hexSerial + ": [" + strings.Join(aliases, ", ") + "]"}
	}
	match := matches[0]
	if !match.isKey {
		return SigningCredential{}, &SigningError{Message: "The entry '" + match.alias + "' with serial " + hexSerial +
			" is a certificate alone: it has no private key"}
	}
	key, err := match.key()
	if err != nil {
		return SigningCredential{}, &SigningError{Message: "The key entry for serial " + hexSerial +
			" cannot be used for signing: " + err.Error(), Cause: err}
	}
	return SigningCredential{PrivateKey: key, CertificateChain: slices.Clone(match.chain)}, nil
}

var (
	serialSeparators = regexp.MustCompile(`[ \t\n\x0B\f\r:]`)
	hexDigits        = regexp.MustCompile(`^[0-9a-fA-F]+$`)
)

func parseSerial(certificateSerialHex string) (*big.Int, error) {
	digits := serialSeparators.ReplaceAllString(certificateSerialHex, "")
	if !hexDigits.MatchString(digits) {
		return nil, refusal.Argument("A certificate serial number is hexadecimal digits, got: '%s'",
			certificateSerialHex)
	}
	serial, _ := new(big.Int).SetString(digits, 16)
	return serial, nil
}

// windowsUnavailable is the error openWindowsStore returns off Windows.
func windowsUnavailable() error {
	return &unavailableError{}
}

type unavailableError struct{}

func (*unavailableError) Error() string {
	return "The " + windowsStore + " keystore type is not available on this system: the Windows certificate store " +
		"can be read only on Windows"
}

func (*unavailableError) Is(target error) bool {
	return target == ErrWindowsStoreUnavailable || target == refusal.ErrIllegalState
}
