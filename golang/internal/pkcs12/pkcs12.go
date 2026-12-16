// Package pkcs12 reads a PKCS#12 keystore (RFC 7292) the way the JDK's PKCS12 KeyStore reads one, with the
// standard library alone: every entry under its alias, the MAC checked under the store's password at load, the
// certificates decrypted at load, and each key decrypted only when it is asked for, under a password that may
// differ from the store's.
//
// golang.org/x/crypto/pkcs12 is frozen and reads one key and one certificate; software.sslmate.com/src/go-pkcs12
// decodes whole stores but exposes neither aliases, nor the count of key entries, nor a key protected by a
// password other than the store's, all of which the signing package refuses by name, as the Java library does.
//
// Supported: integrity by HMAC under the PKCS#12 key derivation (SHA-1, SHA-224, SHA-256, SHA-384, SHA-512) or by
// PBMAC1; privacy by PBES2 (PBKDF2 with an HMAC-SHA PRF, and AES-CBC or DES-EDE3-CBC), the JDK's default since
// JDK 18 and OpenSSL 3's, and by the legacy pbeWithSHAAnd3-KeyTripleDES-CBC and pbeWithSHAAnd40BitRC2-CBC of older
// exports. Public-key integrity and privacy modes, which no keystore tool writes for a signing credential, are
// refused.
package pkcs12

import (
	"bytes"
	"crypto"
	"crypto/hmac"
	"crypto/x509"
	"encoding/asn1"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
)

// ErrIncorrectPassword is a store whose MAC does not verify under the password, the JDK's "keystore password
// was incorrect".
var ErrIncorrectPassword = errors.New("keystore password was incorrect")

// ErrUnrecoverableKey is a key that does not decrypt under the password it was asked for with.
var ErrUnrecoverableKey = errors.New("the key cannot be recovered under this password")

// FormatError is bytes that are not a PKCS#12 store this package reads: truncated, not DER, or of an unsupported
// algorithm.
type FormatError struct {
	Message string
	Cause   error
}

func (e *FormatError) Error() string {
	if e.Cause != nil {
		return e.Message + ": " + e.Cause.Error()
	}
	return e.Message
}

func (e *FormatError) Unwrap() error { return e.Cause }

func formatError(cause error, format string, args ...any) error {
	return &FormatError{Message: fmt.Sprintf(format, args...), Cause: cause}
}

// EntryKind is what an entry holds.
type EntryKind int

const (
	// PrivateKeyEntry is a private key with its certificate chain.
	PrivateKeyEntry EntryKind = iota + 1
	// SecretKeyEntry is a symmetric key.
	SecretKeyEntry
	// CertificateEntry is a certificate alone.
	CertificateEntry
)

// Entry is one entry of a store.
type Entry struct {
	// Alias is the entry's friendlyName in lower case, as the JDK's PKCS12 KeyStore lists it; an entry without a
	// friendlyName is named by its localKeyId in hexadecimal.
	Alias string
	Kind  EntryKind
	// Chain is the leaf first and its issuers after it, as far as the store holds them, for a private key entry;
	// the certificate alone for a certificate entry; empty for a secret key entry.
	Chain []*x509.Certificate

	encrypted []byte // EncryptedPrivateKeyInfo, or for an unencrypted keyBag the PrivateKeyInfo
	plain     bool
}

// IsKeyEntry is the JDK's KeyStore.isKeyEntry: true for a private and a secret key alike.
func (e *Entry) IsKeyEntry() bool {
	return e.Kind == PrivateKeyEntry || e.Kind == SecretKeyEntry
}

// Certificate is the entry's own certificate (the leaf for a key entry), or nil.
func (e *Entry) Certificate() *x509.Certificate {
	if len(e.Chain) == 0 {
		return nil
	}
	return e.Chain[0]
}

// PrivateKey decrypts the entry's key under password (UTF-8). It returns ErrUnrecoverableKey when the password
// does not decrypt it, and for a secret key entry the decrypted key's type is reported by ok false.
func (e *Entry) PrivateKey(password []byte) (key crypto.Signer, ok bool, err error) {
	if !e.IsKeyEntry() {
		return nil, false, nil
	}
	der := e.encrypted
	if !e.plain {
		var info encryptedPrivateKeyInfo
		if rest, err := asn1.Unmarshal(e.encrypted, &info); err != nil || len(rest) > 0 {
			return nil, false, formatError(err, "the key entry '%s' is not an EncryptedPrivateKeyInfo", e.Alias)
		}
		der, err = decrypt(info.Algorithm, info.EncryptedData, password)
		if err != nil {
			if errors.Is(err, ErrUnrecoverableKey) {
				return nil, false, err
			}
			return nil, false, err
		}
		defer clear(der)
	}
	if e.Kind == SecretKeyEntry {
		return nil, false, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		// A wrong password that happens to unpad correctly (one time in 256 for CBC) decrypts to garbage.
		return nil, false, ErrUnrecoverableKey
	}
	signer, isSigner := parsed.(crypto.Signer)
	if !isSigner {
		return nil, false, nil
	}
	return signer, true, nil
}

// Store is a decoded PKCS#12 keystore.
type Store struct {
	Entries []*Entry
}

// Aliases lists the entries' aliases in the order the store holds them.
func (s *Store) Aliases() []string {
	aliases := make([]string, len(s.Entries))
	for i, e := range s.Entries {
		aliases[i] = e.Alias
	}
	return aliases
}

// Entry returns the entry with this alias, compared without regard to case as the JDK does, or nil.
func (s *Store) Entry(alias string) *Entry {
	lower := strings.ToLower(alias)
	for _, e := range s.Entries {
		if e.Alias == lower {
			return e
		}
	}
	return nil
}

var (
	oidData            = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 1}
	oidEncryptedData   = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 6}
	oidKeyBag          = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 10, 1, 1}
	oidShroudedKeyBag  = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 10, 1, 2}
	oidCertBag         = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 10, 1, 3}
	oidSecretBag       = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 10, 1, 5}
	oidSafeContentsBag = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 10, 1, 6}
	oidX509Certificate = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 22, 1}
	oidFriendlyName    = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 20}
	oidLocalKeyID      = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 21}
)

type contentInfo struct {
	ContentType asn1.ObjectIdentifier
	Content     asn1.RawValue `asn1:"tag:0,explicit,optional"`
}

type pfx struct {
	Version  int
	AuthSafe contentInfo
	MacData  macData `asn1:"optional"`
}

type algorithmIdentifier struct {
	Algorithm  asn1.ObjectIdentifier
	Parameters asn1.RawValue `asn1:"optional"`
}

type digestInfo struct {
	Algorithm algorithmIdentifier
	Digest    []byte
}

type macData struct {
	Mac        digestInfo
	MacSalt    []byte
	Iterations int `asn1:"optional,default:1"`
}

type encryptedData struct {
	Version              int
	EncryptedContentInfo encryptedContentInfo
}

type encryptedContentInfo struct {
	ContentType                asn1.ObjectIdentifier
	ContentEncryptionAlgorithm algorithmIdentifier
	EncryptedContent           []byte `asn1:"tag:0,optional"`
}

type safeBag struct {
	ID         asn1.ObjectIdentifier
	Value      asn1.RawValue `asn1:"tag:0,explicit"`
	Attributes []attribute   `asn1:"set,optional"`
}

type attribute struct {
	ID     asn1.ObjectIdentifier
	Values []asn1.RawValue `asn1:"set"`
}

type certBag struct {
	ID   asn1.ObjectIdentifier
	Data []byte `asn1:"tag:0,explicit"`
}

type secretBag struct {
	ID    asn1.ObjectIdentifier
	Value asn1.RawValue `asn1:"tag:0,explicit"`
}

type encryptedPrivateKeyInfo struct {
	Algorithm     algorithmIdentifier
	EncryptedData []byte
}

// Decode reads data under password (UTF-8): checks the MAC, decrypts the certificates, and lists the entries.
// The keys stay encrypted until Entry.PrivateKey is called.
func Decode(data, password []byte) (*Store, error) {
	var p pfx
	rest, err := asn1.Unmarshal(data, &p)
	if err != nil {
		return nil, formatError(err, "not a DER-encoded PKCS#12 PFX")
	}
	if len(rest) > 0 {
		return nil, formatError(nil, "trailing data after the PKCS#12 PFX")
	}
	if p.Version != 3 {
		return nil, formatError(nil, "PKCS#12 version %d is not 3", p.Version)
	}
	if !p.AuthSafe.ContentType.Equal(oidData) {
		return nil, formatError(nil, "only password integrity is supported, not content type %s",
			p.AuthSafe.ContentType)
	}
	var authSafe []byte
	if _, err := asn1.Unmarshal(p.AuthSafe.Content.Bytes, &authSafe); err != nil {
		return nil, formatError(err, "the authenticated safe is not an OCTET STRING")
	}
	hasMac := len(p.MacData.Mac.Digest) > 0
	if hasMac {
		if err := verifyMac(&p.MacData, authSafe, password); err != nil {
			return nil, err
		}
	}
	var contents []contentInfo
	if _, err := asn1.Unmarshal(authSafe, &contents); err != nil {
		return nil, formatError(err, "the authenticated safe is not a SEQUENCE OF ContentInfo")
	}
	var bags []safeBag
	for _, ci := range contents {
		var safe []byte
		decrypted := false
		switch {
		case ci.ContentType.Equal(oidData):
			if _, err := asn1.Unmarshal(ci.Content.Bytes, &safe); err != nil {
				return nil, formatError(err, "a data ContentInfo is not an OCTET STRING")
			}
		case ci.ContentType.Equal(oidEncryptedData):
			var ed encryptedData
			if _, err := asn1.Unmarshal(ci.Content.Bytes, &ed); err != nil {
				return nil, formatError(err, "an encryptedData ContentInfo is malformed")
			}
			safe, err = decrypt(ed.EncryptedContentInfo.ContentEncryptionAlgorithm,
				ed.EncryptedContentInfo.EncryptedContent, password)
			if err != nil {
				if errors.Is(err, ErrUnrecoverableKey) {
					// No MAC to have caught it: the store's password is wrong.
					return nil, ErrIncorrectPassword
				}
				return nil, err
			}
			decrypted = true
		default:
			return nil, formatError(nil, "content type %s is not supported", ci.ContentType)
		}
		found, err := safeBags(safe, 0)
		if err != nil {
			if decrypted && !hasMac {
				// A wrong password that happens to unpad (one time in 256 for CBC) decrypts to garbage; the JDK
				// calls that an incorrect password too.
				return nil, ErrIncorrectPassword
			}
			return nil, err
		}
		bags = append(bags, found...)
	}
	return assemble(bags)
}

func safeBags(safe []byte, depth int) ([]safeBag, error) {
	if depth > 4 {
		return nil, formatError(nil, "safe contents nested too deeply")
	}
	var bags []safeBag
	if _, err := asn1.Unmarshal(safe, &bags); err != nil {
		return nil, formatError(err, "a SafeContents is malformed")
	}
	var all []safeBag
	for _, bag := range bags {
		if bag.ID.Equal(oidSafeContentsBag) {
			nested, err := safeBags(bag.Value.Bytes, depth+1)
			if err != nil {
				return nil, err
			}
			all = append(all, nested...)
			continue
		}
		all = append(all, bag)
	}
	return all, nil
}

func verifyMac(m *macData, authSafe, password []byte) error {
	expected, err := computeMac(m, authSafe, password)
	if err != nil {
		return err
	}
	if !hmac.Equal(expected, m.Mac.Digest) {
		return ErrIncorrectPassword
	}
	return nil
}

func attributes(bag safeBag) (friendlyName string, localKeyID []byte, err error) {
	for _, a := range bag.Attributes {
		values := a.Values
		if len(values) == 0 {
			continue
		}
		switch {
		case a.ID.Equal(oidFriendlyName):
			name, err := decodeBMPString(values[0].Bytes)
			if err != nil {
				return "", nil, formatError(err, "a friendlyName is not a BMPString")
			}
			friendlyName = name
		case a.ID.Equal(oidLocalKeyID):
			localKeyID = values[0].Bytes
		}
	}
	return friendlyName, localKeyID, nil
}

type pendingCert struct {
	cert         *x509.Certificate
	friendlyName string
	localKeyID   []byte
}

func assemble(bags []safeBag) (*Store, error) {
	var entries []*Entry
	var keyIDs [][]byte
	var certs []pendingCert
	for i, bag := range bags {
		name, localKeyID, err := attributes(bag)
		if err != nil {
			return nil, err
		}
		switch {
		case bag.ID.Equal(oidShroudedKeyBag), bag.ID.Equal(oidKeyBag):
			entries = append(entries, &Entry{Alias: aliasOf(name, localKeyID, i), Kind: PrivateKeyEntry,
				encrypted: bag.Value.Bytes, plain: bag.ID.Equal(oidKeyBag)})
			keyIDs = append(keyIDs, localKeyID)
		case bag.ID.Equal(oidSecretBag):
			var sb secretBag
			if _, err := asn1.Unmarshal(bag.Value.Bytes, &sb); err != nil {
				return nil, formatError(err, "a secret bag is malformed")
			}
			var value []byte
			if _, err := asn1.Unmarshal(sb.Value.Bytes, &value); err != nil {
				return nil, formatError(err, "a secret bag's value is not an OCTET STRING")
			}
			entries = append(entries, &Entry{Alias: aliasOf(name, localKeyID, i), Kind: SecretKeyEntry,
				encrypted: value, plain: !sb.ID.Equal(oidShroudedKeyBag)})
			keyIDs = append(keyIDs, localKeyID)
		case bag.ID.Equal(oidCertBag):
			var cb certBag
			if _, err := asn1.Unmarshal(bag.Value.Bytes, &cb); err != nil {
				return nil, formatError(err, "a certificate bag is malformed")
			}
			if !cb.ID.Equal(oidX509Certificate) {
				continue
			}
			cert, err := x509.ParseCertificate(cb.Data)
			if err != nil {
				return nil, formatError(err, "a certificate bag holds no X.509 certificate")
			}
			certs = append(certs, pendingCert{cert: cert, friendlyName: name, localKeyID: localKeyID})
		}
	}
	all := make([]*x509.Certificate, len(certs))
	for i, c := range certs {
		all[i] = c.cert
	}
	for i, entry := range entries {
		if entry.Kind != PrivateKeyEntry || len(keyIDs[i]) == 0 {
			continue
		}
		for _, c := range certs {
			if bytes.Equal(c.localKeyID, keyIDs[i]) {
				entry.Chain = chainFrom(c.cert, all)
				break
			}
		}
	}
	for i, c := range certs {
		if len(c.localKeyID) == 0 && c.friendlyName != "" {
			entries = append(entries, &Entry{Alias: aliasOf(c.friendlyName, nil, len(bags)+i),
				Kind: CertificateEntry, Chain: []*x509.Certificate{c.cert}})
		}
	}
	return &Store{Entries: entries}, nil
}

func aliasOf(friendlyName string, localKeyID []byte, index int) string {
	if friendlyName != "" {
		return strings.ToLower(friendlyName)
	}
	if len(localKeyID) > 0 {
		return hex.EncodeToString(localKeyID)
	}
	return fmt.Sprintf("entry-%d", index+1)
}

// chainFrom follows issuers from leaf among the store's certificates, as the JDK does when it loads a key
// entry: each next certificate is the one whose subject is the current one's issuer, until a self-issued one or
// one the store does not hold.
func chainFrom(leaf *x509.Certificate, all []*x509.Certificate) []*x509.Certificate {
	chain := []*x509.Certificate{leaf}
	current := leaf
	for len(chain) <= len(all) && !bytes.Equal(current.RawSubject, current.RawIssuer) {
		var next *x509.Certificate
		for _, candidate := range all {
			if candidate != current && bytes.Equal(candidate.RawSubject, current.RawIssuer) {
				next = candidate
				break
			}
		}
		if next == nil {
			break
		}
		chain = append(chain, next)
		current = next
	}
	return chain
}

// bmpPassword is the password as PKCS#12's key derivation takes it: UTF-16 big-endian with two zero bytes at
// the end, and nothing at all for an empty password.
func bmpPassword(password []byte) ([]byte, error) {
	if len(password) == 0 {
		return nil, nil
	}
	runes := bytes.Runes(password)
	units := utf16.Encode(runes)
	clear(runes)
	out := make([]byte, 0, 2*len(units)+2)
	for _, u := range units {
		out = append(out, byte(u>>8), byte(u))
	}
	clear(units)
	return append(out, 0, 0), nil
}

func decodeBMPString(b []byte) (string, error) {
	if len(b)%2 != 0 {
		return "", errors.New("odd length")
	}
	units := make([]uint16, 0, len(b)/2)
	for i := 0; i < len(b); i += 2 {
		units = append(units, uint16(b[i])<<8|uint16(b[i+1]))
	}
	if n := len(units); n > 0 && units[n-1] == 0 {
		units = units[:n-1]
	}
	return string(utf16.Decode(units)), nil
}
