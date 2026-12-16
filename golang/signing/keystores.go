package signing

import (
	"crypto"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/blagojsk/e-faktura/golang/internal/pkcs12"
	"github.com/blagojsk/e-faktura/golang/internal/refusal"
)

// SigningError is a signing failure: a keystore that cannot be read or holds no usable key, or a key that
// failed to sign. Its message never carries a password.
type SigningError struct {
	Message string
	Cause   error
}

func (e *SigningError) Error() string { return e.Message }

// Unwrap returns the cause, when there is one.
func (e *SigningError) Unwrap() error { return e.Cause }

// SigningCredential is one signing identity as it came out of one keystore: the private key, and the certificate
// chain that belongs to it. The two are returned together because they are read in a single pass, under a single
// password: a caller holding many organizations' credentials at once, one keystore each, never parses and
// unlocks the same bytes twice.
//
// The chain may be empty: a keystore can hold a key with no certificate, and a JWS signed without x5c is still a
// valid JWS.
type SigningCredential struct {
	PrivateKey       crypto.Signer
	CertificateChain []*x509.Certificate
}

// NewSigningCredential checks and returns the credential; the chain is copied.
func NewSigningCredential(key crypto.Signer, chain []*x509.Certificate) (SigningCredential, error) {
	if key == nil {
		return SigningCredential{}, refusal.Argument("privateKey must not be nil")
	}
	return SigningCredential{PrivateKey: key, CertificateChain: slices.Clone(chain)}, nil
}

// ErrKeyStoreUnreadable is matched by the error of an alias-addressed method when the keystore itself cannot be
// read: a missing file, bytes that are not PKCS#12, or a wrong store password. It is the JDK's IOException for
// those, which the Java methods pass through.
var ErrKeyStoreUnreadable = errors.New("the keystore cannot be read")

// ErrKeyEntry is matched by the error of an alias-addressed method when the store opens but the entry is not a
// usable key: no such alias, not a private key, or a key that does not decrypt under the password. It is the
// JDK's KeyStoreException.
var ErrKeyEntry = errors.New("the keystore entry cannot be used")

type keyStoreError struct {
	kind    error
	message string
	cause   error
}

func (e *keyStoreError) Error() string        { return e.message }
func (e *keyStoreError) Is(target error) bool { return target == e.kind }
func (e *keyStoreError) Unwrap() error        { return e.cause }

func entryError(cause error, format string, args ...any) error {
	return &keyStoreError{kind: ErrKeyEntry, message: fmt.Sprintf(format, args...), cause: cause}
}

// privateKeyEntry is the alias's private key, decrypted under password.
func privateKeyEntry(store *pkcs12.Store, alias string, password []byte) (crypto.Signer, error) {
	entry := store.Entry(alias)
	if entry == nil || !entry.IsKeyEntry() {
		return nil, entryError(nil, "No such alias in keystore: '%s'", alias)
	}
	key, ok, err := entry.PrivateKey(password)
	if err != nil {
		return nil, entryError(err, "Could not recover the key for alias '%s' — check the password/PIN", alias)
	}
	if !ok {
		return nil, entryError(nil, "Alias '%s' is not a private key entry", alias)
	}
	return key, nil
}

func certificateChain(store *pkcs12.Store, alias string) ([]*x509.Certificate, error) {
	entry := store.Entry(alias)
	if entry == nil || entry.Kind != pkcs12.PrivateKeyEntry {
		return nil, entryError(nil, "No certificate chain for alias: '%s'", alias)
	}
	return slices.Clone(entry.Chain), nil
}

// LoadPkcs12 returns the sole private key entry of an in-memory PKCS#12 keystore, with its certificate chain.
// This is the entry point to reach for: a caller keeping one keystore per organization typically holds them
// encrypted in object storage, nothing here writes a temporary file, and a decrypted keystore never touches disk.
//
// The keystore must hold exactly one private key entry, which is found by enumeration, so a caller never stores
// an alias beside the bytes; a store holding none, or several, is refused by name rather than resolved by guessing
// which one was meant. The password is UTF-8 bytes the caller may zero as soon as the call returns: nothing here
// keeps it, and no error message carries it. Every refusal is a *SigningError.
func LoadPkcs12(data, password []byte) (SigningCredential, error) {
	store, err := pkcs12.Decode(data, password)
	if err != nil {
		// A wrong password, truncated bytes and bytes that are not PKCS#12 all arrive here; the cause tells them
		// apart, and none of them can carry the password, which is why it is safe to quote.
		return SigningCredential{}, &SigningError{Message: "Could not open the PKCS#12 keystore — the password may " +
			"be wrong, or the bytes may be truncated or not a PKCS#12 keystore: " + err.Error(), Cause: err}
	}
	var keyAliases []string
	for _, entry := range store.Entries {
		if entry.IsKeyEntry() {
			keyAliases = append(keyAliases, entry.Alias)
		}
	}
	if len(keyAliases) != 1 {
		return SigningCredential{}, &SigningError{Message: fmt.Sprintf("Expected exactly one private key entry in "+
			"the PKCS#12 keystore, found %d: [%s]", len(keyAliases), strings.Join(keyAliases, ", "))}
	}
	key, err := privateKeyEntry(store, keyAliases[0], password)
	if err == nil {
		var chain []*x509.Certificate
		chain, err = certificateChain(store, keyAliases[0])
		if err == nil {
			return SigningCredential{PrivateKey: key, CertificateChain: chain}, nil
		}
	}
	return SigningCredential{}, &SigningError{Message: "The PKCS#12 keystore's key entry cannot be used for " +
		"signing: " + err.Error(), Cause: err}
}

// LoadPkcs12Reader is LoadPkcs12 over a keystore read from r, which is read to the end. Closing r, if it needs
// closing, stays with its owner.
func LoadPkcs12Reader(r io.Reader, password []byte) (SigningCredential, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return SigningCredential{}, &SigningError{Message: "Could not read the PKCS#12 keystore from the supplied " +
			"stream: " + err.Error(), Cause: err}
	}
	return LoadPkcs12(data, password)
}

// LoadPkcs12File is LoadPkcs12 over a keystore file.
func LoadPkcs12File(path string, password []byte) (SigningCredential, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return SigningCredential{}, &SigningError{Message: "Could not read the PKCS#12 keystore file: " + err.Error(),
			Cause: err}
	}
	return LoadPkcs12(data, password)
}

func openPkcs12File(path string, password []byte) (*pkcs12.Store, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &keyStoreError{kind: ErrKeyStoreUnreadable, message: err.Error(), cause: err}
	}
	store, err := pkcs12.Decode(data, password)
	if err != nil {
		return nil, &keyStoreError{kind: ErrKeyStoreUnreadable, message: err.Error(), cause: err}
	}
	return store, nil
}

// LoadPkcs12PrivateKey is the alias's private key from a PKCS#12 file, for a keystore that genuinely holds
// several identities. A store that cannot be read matches ErrKeyStoreUnreadable, an entry that cannot be used
// ErrKeyEntry.
func LoadPkcs12PrivateKey(path string, password []byte, alias string) (crypto.Signer, error) {
	store, err := openPkcs12File(path, password)
	if err != nil {
		return nil, err
	}
	return privateKeyEntry(store, alias, password)
}

// LoadPkcs12CertificateChain is the alias's full certificate chain from a PKCS#12 file, for use as a JWS x5c
// header. Its errors are LoadPkcs12PrivateKey's.
func LoadPkcs12CertificateChain(path string, password []byte, alias string) ([]*x509.Certificate, error) {
	store, err := openPkcs12File(path, password)
	if err != nil {
		return nil, err
	}
	return certificateChain(store, alias)
}
