// Package pkcs11 signs with a private key that never leaves a PKCS#11 hardware token: the USB qualified-certificate
// tokens (issued by bodies such as KIBS or Makedonski Telekom) that the gateway's certificate-based signing
// expects, used through the token vendor's own PKCS#11 module. It is the counterpart of the Java library's
// Pkcs11KeyStores (SunPKCS11), with the same refusals, and needs no cgo: on Windows the module DLL is loaded by its
// full path with the standard library's syscall package, on Linux and macOS with github.com/ebitengine/purego,
// which opens a shared library without a C compiler.
//
// A token is opened with its module's path, the slot or token to use and the PIN, and its key is then found by the
// label of the key object (the alias, as SunPKCS11 names it) or by the serial number of its certificate (as the
// Windows certificate store is addressed):
//
//	token, err := pkcs11.Open(pkcs11.Config{Library: `C:\Windows\System32\eTPKCS11.dll`}, pin)
//	defer token.Close()
//	credential, err := token.LoadBySerial("1A2B3C")
//	signer, err := signing.NewJwsRs256Signer(credential.PrivateKey)
//
// The key signs with CKM_RSA_PKCS over the DER DigestInfo, one C_Sign per signature: the DigestInfoRaw scheme of
// signing.NewJwsRs256Signer, and the call a qualified-signature key (CKA_ALWAYS_AUTHENTICATE) needs. It accepts
// Sha256WithRsa as well, adding the DigestInfo itself, so either scheme produces the same signature, which equals
// the .p12 key's byte for byte: RSASSA-PKCS1-v1_5 is deterministic.
package pkcs11

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/blagojsk/e-faktura/golang/internal/cryptoki"
	"github.com/blagojsk/e-faktura/golang/internal/refusal"
	"github.com/blagojsk/e-faktura/golang/signing"
)

// Config is which module and which token Open uses: SunPKCS11's library, slot and slotListIndex.
type Config struct {
	// Library is the absolute path of the token vendor's PKCS#11 module (a .dll, .so or .dylib). It is loaded by
	// that path and never searched for, so a planted copy elsewhere on a search path is not loaded instead.
	Library string
	// Token chooses the token. The zero value is the one slot holding a token, and refuses when there are
	// several rather than guessing.
	Token TokenSelector
}

type selection int

const (
	soleToken selection = iota
	bySlotID
	bySlotListIndex
	byTokenLabel
)

// TokenSelector chooses a token: by slot ID, by index in the list of slots holding a token, or by token label.
// The zero value chooses the sole token present.
type TokenSelector struct {
	by    selection
	slot  uint64
	index int
	label string
}

// SlotID chooses the token in the slot with this ID: SunPKCS11's slot.
func SlotID(id uint64) TokenSelector { return TokenSelector{by: bySlotID, slot: id} }

// SlotListIndex chooses the token in the index-th slot holding one, counting from zero: SunPKCS11's
// slotListIndex.
func SlotListIndex(index int) TokenSelector { return TokenSelector{by: bySlotListIndex, index: index} }

// TokenLabel chooses the token with this label, compared without the blank padding PKCS#11 adds.
func TokenLabel(label string) TokenSelector { return TokenSelector{by: byTokenLabel, label: label} }

// keyStoreError is a refusal that errors.Is matches to signing.ErrKeyStoreUnreadable (the token cannot be opened:
// the JDK's IOException from KeyStore.load) or signing.ErrKeyEntry (the token opens but the entry is not usable:
// its KeyStoreException), as the alias-addressed PKCS#12 methods do. No message carries the PIN.
type keyStoreError struct {
	kind    error
	message string
	cause   error
}

func (e *keyStoreError) Error() string        { return e.message }
func (e *keyStoreError) Is(target error) bool { return target == e.kind }
func (e *keyStoreError) Unwrap() error        { return e.cause }

func unreadable(cause error, format string, args ...any) error {
	return &keyStoreError{kind: signing.ErrKeyStoreUnreadable, message: fmt.Sprintf(format, args...), cause: cause}
}

func entryError(cause error, format string, args ...any) error {
	return &keyStoreError{kind: signing.ErrKeyEntry, message: fmt.Sprintf(format, args...), cause: cause}
}

// Token is one logged-in session on one token. It is safe for concurrent use: the keys it hands out share its
// session, and their signatures are made one at a time, since a PKCS#11 session runs one operation at a time.
// Close it when done; closing the last session of a token logs it out.
type Token struct {
	mu            sync.Mutex
	module        *native
	slot          uint64
	label         string
	session       uint64
	pin           []byte
	protectedPath bool
	closed        bool
}

// Open loads config's module (once per process: a PKCS#11 module is process-wide state, so it is loaded and
// initialized at the first Open of its path and kept), finds the token, opens a session and logs the user in
// with pin. pin is the token's PIN as bytes the caller may clear when Open returns; the token keeps a copy, cleared
// by Close, for a key that asks for the PIN at every signature (CKA_ALWAYS_AUTHENTICATE). An empty pin logs in
// through the token's protected authentication path (a PIN pad, or middleware that asks the person itself) when
// it has one.
//
// A Library that is not an absolute path, and a negative slot list index, are refused with
// efaktura.ErrInvalidArgument. A module that does not load, a token that is not found or not uniquely chosen, and
// a login that fails are refused with an error matching signing.ErrKeyStoreUnreadable, naming the PKCS#11 return
// value (CKR_PIN_INCORRECT, CKR_PIN_LOCKED, ...).
func Open(config Config, pin []byte) (*Token, error) {
	if err := validate(config); err != nil {
		return nil, err
	}
	module, err := modules.get(filepath.Clean(config.Library))
	if err != nil {
		return nil, unreadable(err, "Could not load the PKCS#11 module %s: %v", config.Library, err)
	}
	return open(module, config.Token, pin)
}

func validate(config Config) error {
	if config.Library == "" {
		return refusal.Argument("library is required: the absolute path of the token vendor's PKCS#11 module")
	}
	if !filepath.IsAbs(config.Library) {
		return refusal.Argument("The PKCS#11 module is loaded by its absolute path only, got: '%s'", config.Library)
	}
	if config.Token.by == bySlotListIndex && config.Token.index < 0 {
		return refusal.Argument("slotListIndex must not be negative, got: %d", config.Token.index)
	}
	return nil
}

func open(module *native, selector TokenSelector, pin []byte) (*Token, error) {
	slot, info, err := selectToken(module, selector)
	if err != nil {
		return nil, err
	}
	session, err := module.openSession(slot)
	if err != nil {
		return nil, unreadable(err, "Could not open a session on the token '%s' in slot %d: %v", info.Label, slot, err)
	}
	token := &Token{module: module, slot: slot, label: info.Label, session: session,
		protectedPath: info.Flags&cryptoki.CKF_PROTECTED_AUTH_PATH != 0}
	if err := token.logIn(info, pin); err != nil {
		_ = module.closeSession(session)
		return nil, err
	}
	if len(pin) > 0 {
		token.pin = bytes.Clone(pin)
	}
	return token, nil
}

func (t *Token) logIn(info cryptoki.TokenInfo, pin []byte) error {
	if len(pin) == 0 && info.Flags&cryptoki.CKF_LOGIN_REQUIRED == 0 {
		return nil
	}
	if len(pin) == 0 && !t.protectedPath {
		return unreadable(nil, "The token '%s' in slot %d requires a PIN", t.label, t.slot)
	}
	var given []byte
	if len(pin) > 0 {
		given = pin
	}
	err := t.module.login(t.session, cryptoki.CKU_USER, given)
	if rv, ok := returnValue(err); ok && rv == cryptoki.CKR_USER_ALREADY_LOGGED_IN {
		// Login state is per application and token: another Token of this process on the same token logged in.
		return nil
	}
	if err != nil {
		return unreadable(err, "Could not log in to the token '%s' in slot %d — check the PIN: %v", t.label,
			t.slot, err)
	}
	return nil
}

func selectToken(module *native, selector TokenSelector) (uint64, cryptoki.TokenInfo, error) {
	slots, err := module.slotList(true)
	if err != nil {
		return 0, cryptoki.TokenInfo{}, unreadable(err, "Could not list the slots of the PKCS#11 module %s: %v",
			module.path, err)
	}
	pick := func(slot uint64) (uint64, cryptoki.TokenInfo, error) {
		info, err := module.tokenInfo(slot)
		if err != nil {
			return 0, cryptoki.TokenInfo{}, unreadable(err, "Could not read the token in slot %d: %v", slot, err)
		}
		return slot, info, nil
	}
	switch selector.by {
	case bySlotID:
		for _, slot := range slots {
			if slot == selector.slot {
				return pick(slot)
			}
		}
		return 0, cryptoki.TokenInfo{}, unreadable(nil, "No token is present in slot %d of the PKCS#11 module %s",
			selector.slot, module.path)
	case bySlotListIndex:
		if selector.index >= len(slots) {
			return 0, cryptoki.TokenInfo{}, unreadable(nil, "slotListIndex %d is out of range: %d slots of the "+
				"PKCS#11 module %s hold a token", selector.index, len(slots), module.path)
		}
		return pick(slots[selector.index])
	}
	if len(slots) == 0 {
		return 0, cryptoki.TokenInfo{}, unreadable(nil, "No token is present in any slot of the PKCS#11 module %s",
			module.path)
	}
	var matches []uint64
	var infos []cryptoki.TokenInfo
	var present []string
	for _, slot := range slots {
		info, err := module.tokenInfo(slot)
		if err != nil {
			return 0, cryptoki.TokenInfo{}, unreadable(err, "Could not read the token in slot %d: %v", slot, err)
		}
		present = append(present, fmt.Sprintf("slot %d '%s'", slot, info.Label))
		if selector.by == soleToken || info.Label == selector.label {
			matches = append(matches, slot)
			infos = append(infos, info)
		}
	}
	switch {
	case len(matches) == 1:
		return matches[0], infos[0], nil
	case selector.by == soleToken:
		return 0, cryptoki.TokenInfo{}, unreadable(nil, "Several tokens are present: [%s]; choose one by slot ID, "+
			"slot list index or token label", strings.Join(present, ", "))
	case len(matches) == 0:
		return 0, cryptoki.TokenInfo{}, unreadable(nil, "No token is labelled '%s': [%s]", selector.label,
			strings.Join(present, ", "))
	default:
		return 0, cryptoki.TokenInfo{}, unreadable(nil, "Several tokens are labelled '%s': [%s]", selector.label,
			strings.Join(present, ", "))
	}
}

// Slot is the ID of the token's slot.
func (t *Token) Slot() uint64 { return t.slot }

// Label is the token's label, without its blank padding.
func (t *Token) Label() string { return t.label }

// Close closes the session and clears the PIN. A second Close does nothing.
func (t *Token) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil
	}
	t.closed = true
	clear(t.pin)
	t.pin = nil
	return t.module.closeSession(t.session)
}

func (t *Token) requireOpen() error {
	if t.closed {
		return refusal.State("The PKCS#11 token is closed")
	}
	return nil
}

// object is a key or certificate object on the token, with the attributes that identify it.
type object struct {
	handle uint64
	label  string
	id     []byte
}

func classTemplate(class uint64, l cryptoki.Layout, extra ...cryptoki.Attribute) []cryptoki.Attribute {
	return append([]cryptoki.Attribute{{Type: cryptoki.CKA_CLASS, Value: l.ULongValue(class)}}, extra...)
}

func (t *Token) objects(class uint64, extra ...cryptoki.Attribute) ([]object, error) {
	handles, err := t.module.findObjects(t.session, classTemplate(class, t.module.layout, extra...))
	if err != nil {
		return nil, err
	}
	out := make([]object, 0, len(handles))
	for _, h := range handles {
		values, err := t.module.attributes(t.session, h, cryptoki.CKA_LABEL, cryptoki.CKA_ID)
		if err != nil {
			return nil, err
		}
		out = append(out, object{handle: h, label: string(values[cryptoki.CKA_LABEL]), id: values[cryptoki.CKA_ID]})
	}
	return out, nil
}

func (t *Token) labelled(class uint64, alias string) ([]object, error) {
	return t.objects(class, cryptoki.Attribute{Type: cryptoki.CKA_LABEL, Value: []byte(alias)})
}

// certificate is an X.509 certificate object, parsed; cert is nil when its value is not a certificate.
type certificate struct {
	object
	cert *x509.Certificate
}

func (t *Token) certificates() ([]certificate, error) {
	l := t.module.layout
	objects, err := t.objects(cryptoki.CKO_CERTIFICATE,
		cryptoki.Attribute{Type: cryptoki.CKA_CERTIFICATE_TYPE, Value: l.ULongValue(cryptoki.CKC_X_509)})
	if err != nil {
		return nil, err
	}
	out := make([]certificate, 0, len(objects))
	for _, o := range objects {
		values, err := t.module.attributes(t.session, o.handle, cryptoki.CKA_VALUE)
		if err != nil {
			return nil, err
		}
		parsed, _ := x509.ParseCertificate(values[cryptoki.CKA_VALUE])
		out = append(out, certificate{object: o, cert: parsed})
	}
	return out, nil
}

// leafOf is the key's certificate: the one with the key's CKA_ID, the PKCS#11 convention SunPKCS11 follows, or,
// for a key without an ID, the one with its label.
func leafOf(key object, certificates []certificate) (certificate, bool) {
	for _, c := range certificates {
		if len(key.id) > 0 && bytes.Equal(c.id, key.id) {
			return c, true
		}
	}
	for _, c := range certificates {
		if len(key.id) == 0 && key.label != "" && c.label == key.label {
			return c, true
		}
	}
	return certificate{}, false
}

// chainOf is leaf followed by its issuers among the token's certificates, as far as the token holds them: leaf
// first, the order x5c wants.
func chainOf(leaf *x509.Certificate, certificates []certificate) []*x509.Certificate {
	chain := []*x509.Certificate{leaf}
	for current := leaf; len(chain) < 10 && !bytes.Equal(current.RawIssuer, current.RawSubject); {
		var issuer *x509.Certificate
		for _, c := range certificates {
			if c.cert != nil && bytes.Equal(c.cert.RawSubject, current.RawIssuer) && !inChain(chain, c.cert) {
				issuer = c.cert
				break
			}
		}
		if issuer == nil {
			break
		}
		chain = append(chain, issuer)
		current = issuer
	}
	return chain
}

func inChain(chain []*x509.Certificate, cert *x509.Certificate) bool {
	for _, c := range chain {
		if c.Equal(cert) {
			return true
		}
	}
	return false
}

// keyByAlias is the one private key labelled alias, refused as Java's KeyStoreEntries refuses.
func (t *Token) keyByAlias(alias string) (object, error) {
	keys, err := t.labelled(cryptoki.CKO_PRIVATE_KEY, alias)
	if err != nil {
		return object{}, unreadable(err, "Could not search the token: %v", err)
	}
	if len(keys) == 1 {
		return keys[0], nil
	}
	if len(keys) > 1 {
		return object{}, entryError(nil, "Several private keys on the token have the label '%s'", alias)
	}
	secrets, err := t.labelled(cryptoki.CKO_SECRET_KEY, alias)
	if err != nil {
		return object{}, unreadable(err, "Could not search the token: %v", err)
	}
	if len(secrets) > 0 {
		return object{}, entryError(nil, "Alias '%s' is not a private key entry", alias)
	}
	return object{}, entryError(nil, "No such alias in keystore: '%s'", alias)
}

// PrivateKey is the private key labelled alias, as a crypto.Signer that signs on the token. It refuses, matching
// signing.ErrKeyEntry, a label no private key has ("No such alias in keystore"), the label of a secret key ("is
// not a private key entry"), a label two private keys share, a key that is not RSA, and a key whose public half
// the token does not show.
func (t *Token) PrivateKey(alias string) (crypto.Signer, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.requireOpen(); err != nil {
		return nil, err
	}
	key, err := t.keyByAlias(alias)
	if err != nil {
		return nil, err
	}
	return t.signerFor(key, alias)
}

// CertificateChain is the certificate chain of the private key labelled alias, leaf first, for use as a JWS x5c
// header: the certificate with the key's CKA_ID and its issuers on the token. It refuses, matching
// signing.ErrKeyEntry, an alias without a private key or without a certificate ("No certificate chain for
// alias"), and a certificate object that is not X.509 DER ("Non-X.509 certificate found in chain").
func (t *Token) CertificateChain(alias string) ([]*x509.Certificate, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.requireOpen(); err != nil {
		return nil, err
	}
	keys, err := t.labelled(cryptoki.CKO_PRIVATE_KEY, alias)
	if err != nil {
		return nil, unreadable(err, "Could not search the token: %v", err)
	}
	if len(keys) != 1 {
		if len(keys) > 1 {
			return nil, entryError(nil, "Several private keys on the token have the label '%s'", alias)
		}
		return nil, entryError(nil, "No certificate chain for alias: '%s'", alias)
	}
	return t.chainFor(keys[0], alias)
}

func (t *Token) chainFor(key object, alias string) ([]*x509.Certificate, error) {
	certificates, err := t.certificates()
	if err != nil {
		return nil, unreadable(err, "Could not search the token: %v", err)
	}
	leaf, ok := leafOf(key, certificates)
	if !ok {
		return nil, entryError(nil, "No certificate chain for alias: '%s'", alias)
	}
	if leaf.cert == nil {
		return nil, entryError(nil, "Non-X.509 certificate found in chain for alias: '%s'", alias)
	}
	return chainOf(leaf.cert, certificates), nil
}

// Credential is PrivateKey and CertificateChain of alias in one call.
func (t *Token) Credential(alias string) (signing.SigningCredential, error) {
	key, err := t.PrivateKey(alias)
	if err != nil {
		return signing.SigningCredential{}, err
	}
	chain, err := t.CertificateChain(alias)
	if err != nil {
		return signing.SigningCredential{}, err
	}
	return signing.NewSigningCredential(key, chain)
}

const describe = "PKCS11 keystore"

var (
	serialSeparators = regexp.MustCompile(`[ \t\n\x0B\f\r:]`)
	hexDigits        = regexp.MustCompile(`^[0-9a-fA-F]+$`)
)

// LoadBySerial is the private key and certificate chain of the one entry of the token whose certificate has serial
// number certificateSerialHex, as signing.LoadWindowsStore finds an entry of the Windows store, with its
// refusals: a serial that is not hexadecimal (efaktura.ErrInvalidArgument; spaces, colons, case and leading zeros
// are ignored), and, as a *signing.SigningError, no entry, several entries, a certificate without a private key,
// or a key that cannot be used. A certificate's private key is the private key with its CKA_ID.
func (t *Token) LoadBySerial(certificateSerialHex string) (signing.SigningCredential, error) {
	digits := serialSeparators.ReplaceAllString(certificateSerialHex, "")
	if !hexDigits.MatchString(digits) {
		return signing.SigningCredential{}, refusal.Argument(
			"A certificate serial number is hexadecimal digits, got: '%s'", certificateSerialHex)
	}
	serial, _ := new(big.Int).SetString(digits, 16)
	hexSerial := serial.Text(16)

	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.requireOpen(); err != nil {
		return signing.SigningCredential{}, err
	}
	certificates, err := t.certificates()
	if err != nil {
		return signing.SigningCredential{}, &signing.SigningError{Message: "Could not read the " + describe + ": " +
			err.Error(), Cause: err}
	}
	var matches []certificate
	for _, c := range certificates {
		if c.cert != nil && c.cert.SerialNumber.Cmp(serial) == 0 {
			matches = append(matches, c)
		}
	}
	if len(matches) == 0 {
		return signing.SigningCredential{}, &signing.SigningError{Message: "No entry in the " + describe +
			" has a certificate with serial " + hexSerial}
	}
	if len(matches) > 1 {
		aliases := make([]string, len(matches))
		for i, m := range matches {
			aliases[i] = aliasOf(m.object)
		}
		return signing.SigningCredential{}, &signing.SigningError{Message: "Several entries in the " + describe +
			" have a certificate with serial " + hexSerial + ": [" + strings.Join(aliases, ", ") + "]"}
	}
	match := matches[0]
	key, found, err := t.keyOf(match.object)
	if err == nil && !found {
		return signing.SigningCredential{}, &signing.SigningError{Message: "The entry '" + aliasOf(match.object) +
			"' with serial " + hexSerial + " is a certificate alone: it has no private key"}
	}
	var signer crypto.Signer
	if err == nil {
		signer, err = t.signerFor(key, aliasOf(match.object))
	}
	if err != nil {
		return signing.SigningCredential{}, &signing.SigningError{Message: "The key entry for serial " + hexSerial +
			" cannot be used for signing: " + err.Error(), Cause: err}
	}
	return signing.NewSigningCredential(signer, chainOf(match.cert, certificates))
}

// aliasOf is how an entry is named in a refusal: its label, or its CKA_ID in hexadecimal when it has none.
func aliasOf(o object) string {
	if o.label != "" {
		return o.label
	}
	return "id:" + hex.EncodeToString(o.id)
}

// keyOf is the private key of a certificate: the one with its CKA_ID, or with its label when it has no ID.
func (t *Token) keyOf(cert object) (object, bool, error) {
	match := cryptoki.Attribute{Type: cryptoki.CKA_ID, Value: cert.id}
	if len(cert.id) == 0 {
		if cert.label == "" {
			return object{}, false, nil
		}
		match = cryptoki.Attribute{Type: cryptoki.CKA_LABEL, Value: []byte(cert.label)}
	}
	keys, err := t.objects(cryptoki.CKO_PRIVATE_KEY, match)
	if err != nil {
		return object{}, false, err
	}
	if len(keys) > 1 {
		return object{}, false, fmt.Errorf("several private keys on the token belong to the entry '%s'",
			aliasOf(cert))
	}
	if len(keys) == 0 {
		return object{}, false, nil
	}
	return keys[0], true, nil
}

// signerFor reads what signing with key needs: that it is RSA, its public half (the modulus and exponent of the
// key object, or else its certificate's), and whether it asks for the PIN at every signature.
func (t *Token) signerFor(key object, alias string) (crypto.Signer, error) {
	values, err := t.module.attributes(t.session, key.handle, cryptoki.CKA_KEY_TYPE, cryptoki.CKA_MODULUS,
		cryptoki.CKA_PUBLIC_EXPONENT, cryptoki.CKA_ALWAYS_AUTHENTICATE)
	if err != nil {
		return nil, entryError(err, "Could not read the key for alias '%s': %v", alias, err)
	}
	l := t.module.layout
	keyType, ok := values[cryptoki.CKA_KEY_TYPE]
	if !ok || len(keyType) != l.ULong || l.ULongAt(keyType) != cryptoki.CKK_RSA {
		return nil, entryError(nil, "Alias '%s' is not an RSA key: RS256 needs one", alias)
	}
	public := rsaPublicKey(values[cryptoki.CKA_MODULUS], values[cryptoki.CKA_PUBLIC_EXPONENT])
	if public == nil {
		certificates, err := t.certificates()
		if err != nil {
			return nil, entryError(err, "Could not read the key for alias '%s': %v", alias, err)
		}
		if leaf, ok := leafOf(key, certificates); ok && leaf.cert != nil {
			public, _ = leaf.cert.PublicKey.(*rsa.PublicKey)
		}
	}
	if public == nil {
		return nil, entryError(nil, "Alias '%s' has no RSA public key on the token: neither its modulus nor an RSA "+
			"certificate", alias)
	}
	always := values[cryptoki.CKA_ALWAYS_AUTHENTICATE]
	return &tokenKey{token: t, handle: key.handle, public: public,
		alwaysAuthenticate: len(always) == 1 && always[0] != 0}, nil
}

func rsaPublicKey(modulus, exponent []byte) *rsa.PublicKey {
	if len(modulus) == 0 || len(exponent) == 0 || len(exponent) > 4 {
		return nil
	}
	e := new(big.Int).SetBytes(exponent)
	if e.Sign() == 0 {
		return nil
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(modulus), E: int(e.Int64())}
}

// sha256DigestInfoPrefix is the DER DigestInfo of SHA-256 before the hash (RFC 8017 §9.2 note 1).
const sha256DigestInfoPrefix = "\x30\x31\x30\x0d\x06\x09\x60\x86\x48\x01\x65\x03\x04\x02\x01\x05\x00\x04\x20"

// tokenKey is a private key on the token: crypto.Signer over CKM_RSA_PKCS.
type tokenKey struct {
	token              *Token
	handle             uint64
	public             *rsa.PublicKey
	alwaysAuthenticate bool
}

func (k *tokenKey) Public() crypto.PublicKey { return k.public }

// ErrUnsupportedSignature is Sign's refusal of anything but PKCS#1 v1.5 over a DigestInfo or a SHA-256 hash: the
// key signs CKM_RSA_PKCS, and RS256 needs nothing else.
var ErrUnsupportedSignature = errors.New("the token key signs RSASSA-PKCS1-v1_5 with SHA-256 only")

// Sign signs with one C_Sign on the token. With crypto.Hash(0), digest is the DER DigestInfo and is signed as it
// is (signing.DigestInfoRaw); with crypto.SHA256 it is the hash, and the DigestInfo is added here
// (signing.Sha256WithRsa). A key with CKA_ALWAYS_AUTHENTICATE is logged in for that one signature
// (CKU_CONTEXT_SPECIFIC) with the token's PIN, or through its protected authentication path.
func (k *tokenKey) Sign(_ io.Reader, digest []byte, opts crypto.SignerOpts) ([]byte, error) {
	if _, pss := opts.(*rsa.PSSOptions); pss {
		return nil, fmt.Errorf("%w: RSASSA-PSS was asked for", ErrUnsupportedSignature)
	}
	var data []byte
	switch opts.HashFunc() {
	case 0:
		data = digest
	case crypto.SHA256:
		if len(digest) != crypto.SHA256.Size() {
			return nil, fmt.Errorf("%w: a SHA-256 hash is 32 bytes, got %d", ErrUnsupportedSignature, len(digest))
		}
		data = append([]byte(sha256DigestInfoPrefix), digest...)
	default:
		return nil, fmt.Errorf("%w: %v was asked for", ErrUnsupportedSignature, opts.HashFunc())
	}
	t := k.token
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.requireOpen(); err != nil {
		return nil, err
	}
	if err := t.module.signInit(t.session, k.handle); err != nil {
		return nil, err
	}
	if k.alwaysAuthenticate {
		if err := t.module.login(t.session, cryptoki.CKU_CONTEXT_SPECIFIC, t.pin); err != nil {
			return nil, err
		}
	}
	return t.module.sign(t.session, data, (k.public.N.BitLen()+7)/8)
}
