package pkcs12

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/des"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"hash"
	"math/big"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// Go-specific tests of the decoder's branches: stores built from scratch with encoding/asn1, so each refusal is
// provoked by exactly one malformed or unsupported part. The JDK-written fixtures cover the happy paths.

var (
	oidSignedData = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 2}
	oidMD5        = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 5}
	oidCrlBag     = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 10, 1, 4}
	oidSdsiCert   = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 22, 2}
	oidAES128GCM  = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 6}
)

func mm(t *testing.T, v any) []byte {
	t.Helper()
	b, err := asn1.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// ctx0 is the [0] element whose content is inner, as a RawValue the structs of this package marshal verbatim.
func ctx0(inner []byte) asn1.RawValue {
	return asn1.RawValue{Class: asn1.ClassContextSpecific, Tag: 0, IsCompound: true, Bytes: inner}
}

func params(t *testing.T, v any) asn1.RawValue {
	t.Helper()
	return asn1.RawValue{FullBytes: mm(t, v)}
}

func algorithm(oid asn1.ObjectIdentifier, parameters asn1.RawValue) algorithmIdentifier {
	return algorithmIdentifier{Algorithm: oid, Parameters: parameters}
}

func bmpString(t *testing.T, s string) asn1.RawValue {
	t.Helper()
	var body []byte
	for _, u := range utf16.Encode([]rune(s)) {
		body = append(body, byte(u>>8), byte(u))
	}
	return asn1.RawValue{FullBytes: mm(t, asn1.RawValue{Class: asn1.ClassUniversal, Tag: asn1.TagBMPString, Bytes: body})}
}

// ---- keys, certificates and ciphers

func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func pkcs8Of(t *testing.T, key any) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// newCertificate is a certificate for key named cn, issued by parent (nil: self-issued).
func newCertificate(t *testing.T, cn string, key *ecdsa.PrivateKey, parent *x509.Certificate,
	parentKey *ecdsa.PrivateKey) *x509.Certificate {
	t.Helper()
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: cn},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	signer, issuer := key, template
	if parent != nil {
		signer, issuer = parentKey, parent
	}
	der, err := x509.CreateCertificate(rand.Reader, template, issuer, &key.PublicKey, signer)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return certificate
}

func hmacHashes() map[string]struct {
	prf asn1.ObjectIdentifier
	h   func() hash.Hash
} {
	return map[string]struct {
		prf asn1.ObjectIdentifier
		h   func() hash.Hash
	}{
		"sha1":   {oidHmacWithSHA1, hmacDigestFor(oidHmacWithSHA1)},
		"sha224": {oidHmacWithSHA224, hmacDigestFor(oidHmacWithSHA224)},
		"sha256": {oidHmacWithSHA256, hmacDigestFor(oidHmacWithSHA256)},
		"sha384": {oidHmacWithSHA384, hmacDigestFor(oidHmacWithSHA384)},
		"sha512": {oidHmacWithSHA512, hmacDigestFor(oidHmacWithSHA512)},
	}
}

// testCipher is a PBES2 scheme with its derived key, to encrypt what the decoder is to decrypt.
type testCipher struct {
	alg   algorithmIdentifier
	block cipher.Block
	iv    []byte
}

func newPBES2(t *testing.T, scheme, prf asn1.ObjectIdentifier, password []byte) testCipher {
	t.Helper()
	keyLength := map[string]int{oidAES128CBC.String(): 16, oidAES192CBC.String(): 24, oidAES256CBC.String(): 32,
		oidDESEDE3CBC.String(): 24}[scheme.String()]
	salt := []byte("0123456789abcdef")
	h := hmacDigestFor(prf)
	var prfAlgorithm algorithmIdentifier
	if len(prf) > 0 {
		prfAlgorithm = algorithm(prf, asn1.NullRawValue)
	}
	key, err := pbkdf2.Key(h, string(password), salt, 2048, keyLength)
	if err != nil {
		t.Fatal(err)
	}
	var block cipher.Block
	if scheme.Equal(oidDESEDE3CBC) {
		block, err = des.NewTripleDESCipher(key)
	} else {
		block, err = aes.NewCipher(key)
	}
	if err != nil {
		t.Fatal(err)
	}
	iv := bytes.Repeat([]byte{7}, block.BlockSize())
	kdf := algorithm(oidPBKDF2, params(t, pbkdf2Params{Salt: salt, IterationCount: 2048, Prf: prfAlgorithm}))
	return testCipher{block: block, iv: iv, alg: algorithm(oidPBES2, params(t, pbes2Params{
		KeyDerivationFunc: kdf, EncryptionScheme: algorithm(scheme, params(t, iv))}))}
}

// raw encrypts whole blocks as they are, with no padding.
func (c testCipher) raw(plain []byte) []byte {
	out := make([]byte, len(plain))
	cipher.NewCBCEncrypter(c.block, c.iv).CryptBlocks(out, plain)
	return out
}

// seal pads plain as PKCS#7 does, then encrypts it.
func (c testCipher) seal(plain []byte) []byte {
	n := c.block.BlockSize() - len(plain)%c.block.BlockSize()
	return c.raw(append(append([]byte(nil), plain...), bytes.Repeat([]byte{byte(n)}, n)...))
}

// ---- stores

func attributesOf(t *testing.T, name string, keyID []byte) []attribute {
	t.Helper()
	var attrs []attribute
	if name != "" {
		attrs = append(attrs, attribute{ID: oidFriendlyName, Values: []asn1.RawValue{bmpString(t, name)}})
	}
	if keyID != nil {
		attrs = append(attrs, attribute{ID: oidLocalKeyID, Values: []asn1.RawValue{{FullBytes: mm(t, keyID)}}})
	}
	return attrs
}

func bagOf(t *testing.T, id asn1.ObjectIdentifier, value []byte, name string, keyID []byte) safeBag {
	t.Helper()
	return safeBag{ID: id, Value: ctx0(value), Attributes: attributesOf(t, name, keyID)}
}

func certBagOf(t *testing.T, certificate *x509.Certificate, name string, keyID []byte) safeBag {
	t.Helper()
	return bagOf(t, oidCertBag, mm(t, certBag{ID: oidX509Certificate, Data: certificate.Raw}), name, keyID)
}

// plainKeyBag is an unencrypted keyBag for key.
func plainKeyBag(t *testing.T, key any, name string, keyID []byte) safeBag {
	t.Helper()
	return bagOf(t, oidKeyBag, pkcs8Of(t, key), name, keyID)
}

func shroudedKeyBag(t *testing.T, c testCipher, key any, name string, keyID []byte) safeBag {
	t.Helper()
	info := encryptedPrivateKeyInfo{Algorithm: c.alg, EncryptedData: c.seal(pkcs8Of(t, key))}
	return bagOf(t, oidShroudedKeyBag, mm(t, info), name, keyID)
}

func dataInfo(t *testing.T, safe []byte) contentInfo {
	t.Helper()
	return contentInfo{ContentType: oidData, Content: ctx0(mm(t, safe))}
}

func safeInfo(t *testing.T, bags ...safeBag) contentInfo {
	t.Helper()
	return dataInfo(t, mm(t, bags))
}

func encryptedInfo(t *testing.T, c testCipher, bags ...safeBag) contentInfo {
	t.Helper()
	ed := encryptedData{Version: 0, EncryptedContentInfo: encryptedContentInfo{ContentType: oidData,
		ContentEncryptionAlgorithm: c.alg, EncryptedContent: c.seal(mm(t, bags))}}
	return contentInfo{ContentType: oidEncryptedData, Content: ctx0(mm(t, ed))}
}

func authSafeOf(t *testing.T, infos ...contentInfo) []byte {
	t.Helper()
	return mm(t, infos)
}

func pfxOf(t *testing.T, authSafe []byte, mac macData) []byte {
	t.Helper()
	return mm(t, pfx{Version: 3, AuthSafe: dataInfo(t, authSafe), MacData: mac})
}

// macFor is the PKCS#12 MAC of authSafe under password, with hash.
func macFor(t *testing.T, hash asn1.ObjectIdentifier, authSafe, password []byte, iterations int) macData {
	t.Helper()
	m := macData{Mac: digestInfo{Algorithm: algorithm(hash, asn1.NullRawValue)}, MacSalt: []byte("saltsalt"),
		Iterations: iterations}
	digest, err := computeMac(&m, authSafe, password)
	if err != nil {
		t.Fatal(err)
	}
	m.Mac.Digest = digest
	return m
}

func protectedPfx(t *testing.T, password []byte, infos ...contentInfo) []byte {
	t.Helper()
	authSafe := authSafeOf(t, infos...)
	return pfxOf(t, authSafe, macFor(t, oidSHA256, authSafe, password, 2048))
}

func unprotectedPfx(t *testing.T, infos ...contentInfo) []byte {
	t.Helper()
	return pfxOf(t, authSafeOf(t, infos...), macData{})
}

func requireFormatError(t *testing.T, err error, contains string) {
	t.Helper()
	var formatErr *FormatError
	if !errors.As(err, &formatErr) {
		t.Fatalf("not a *FormatError: %T %v", err, err)
	}
	if !strings.Contains(err.Error(), contains) {
		t.Fatalf("message %q lacks %q", err.Error(), contains)
	}
}

// ---- Decode

func TestGo_aStoreBuiltFromScratchDecodesWithItsKeyChainAndCertificateEntries(t *testing.T) {
	rootKey, leafKey := newKey(t), newKey(t)
	root := newCertificate(t, "Root", rootKey, nil, nil)
	leaf := newCertificate(t, "Leaf", leafKey, root, rootKey)
	keys := newPBES2(t, oidAES256CBC, oidHmacWithSHA256, password)
	certs := newPBES2(t, oidAES128CBC, oidHmacWithSHA512, password)
	data := protectedPfx(t, password,
		safeInfo(t, shroudedKeyBag(t, keys, leafKey, "Leaf", []byte{1})),
		encryptedInfo(t, certs, certBagOf(t, leaf, "", []byte{1}), certBagOf(t, root, "root-ca", nil),
			certBagOf(t, newCertificate(t, "Unrelated", newKey(t), nil, nil), "", []byte{9})))

	store, err := Decode(data, password)

	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(store.Aliases(), ","); got != "leaf,root-ca" {
		t.Fatalf("aliases %s", got)
	}
	entry := store.Entry("LEAF")
	if len(entry.Chain) != 2 || !entry.Chain[0].Equal(leaf) || !entry.Chain[1].Equal(root) {
		t.Fatalf("chain of %d", len(entry.Chain))
	}
	key, ok, err := entry.PrivateKey(password)
	if err != nil || !ok || !key.(*ecdsa.PrivateKey).Equal(leafKey) {
		t.Fatalf("key %v %v", ok, err)
	}
	if rootEntry := store.Entry("root-ca"); rootEntry.Kind != CertificateEntry || len(rootEntry.Chain) != 1 {
		t.Fatalf("root %+v", rootEntry)
	}
}

func TestGo_everyHmacDigestOfThePkcs12MacIsChecked(t *testing.T) {
	for name, oid := range map[string]asn1.ObjectIdentifier{"sha1": oidSHA1, "sha224": oidSHA224,
		"sha256": oidSHA256, "sha384": oidSHA384, "sha512": oidSHA512} {
		authSafe := authSafeOf(t, safeInfo(t))
		for _, iterations := range []int{1, 7} {
			data := pfxOf(t, authSafe, macFor(t, oid, authSafe, password, iterations))
			if store, err := Decode(data, password); err != nil || len(store.Entries) != 0 {
				t.Errorf("%s/%d: %v", name, iterations, err)
			}
			if _, err := Decode(data, []byte("wrong")); !errors.Is(err, ErrIncorrectPassword) {
				t.Errorf("%s/%d wrong password: %v", name, iterations, err)
			}
		}
	}
}

func TestGo_aStoreWithoutAMacIsReadAndAnEmptyPasswordIsAPassword(t *testing.T) {
	key := newKey(t)
	data := unprotectedPfx(t, safeInfo(t, plainKeyBag(t, key, "k", nil)))

	store, err := Decode(data, nil)

	if err != nil || len(store.Entries) != 1 {
		t.Fatalf("%v", err)
	}
	signer, ok, err := store.Entry("k").PrivateKey(nil)
	if err != nil || !ok || !signer.(*ecdsa.PrivateKey).Equal(key) {
		t.Fatalf("an unencrypted key bag: %v %v", ok, err)
	}
	if store.Entry("k").Certificate() != nil {
		t.Fatal("a key without a certificate has no leaf")
	}
	empty := protectedPfx(t, nil, safeInfo(t))
	if _, err := Decode(empty, nil); err != nil {
		t.Fatalf("an empty password: %v", err)
	}
	if _, err := Decode(empty, password); !errors.Is(err, ErrIncorrectPassword) {
		t.Fatalf("got %v", err)
	}
}

func TestGo_aWrongPasswordWithoutAMacIsAnIncorrectPasswordWhenTheCertificatesWillNotDecrypt(t *testing.T) {
	right := newPBES2(t, oidAES256CBC, oidHmacWithSHA256, password)
	data := unprotectedPfx(t, encryptedInfo(t, right, certBagOf(t, newCertificate(t, "C", newKey(t), nil, nil), "c", nil)))

	_, err := Decode(data, []byte("another"))

	if !errors.Is(err, ErrIncorrectPassword) {
		t.Fatalf("got %v", err)
	}
}

func TestGo_aWrongPasswordThatUnpadsAStoreWithoutAMacIsAnIncorrectPassword(t *testing.T) {
	data := fixture(t, "no-mac-wrong-password-unpads.p12")

	if _, err := Decode(data, []byte("another")); !errors.Is(err, ErrIncorrectPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	store, err := Decode(data, password)
	if err != nil {
		t.Fatalf("right password: %v", err)
	}
	if got := store.Aliases(); len(got) != 1 || got[0] != "no-mac-certificate" {
		t.Fatalf("aliases %v", got)
	}
}

// With a MAC the password is known to be right, so contents that decrypt to garbage are a malformed store.
func TestGo_contentsThatDecryptToGarbageUnderAVerifiedMacAreMalformed(t *testing.T) {
	right := newPBES2(t, oidAES256CBC, oidHmacWithSHA256, password)
	garbage := encryptedData{Version: 0, EncryptedContentInfo: encryptedContentInfo{ContentType: oidData,
		ContentEncryptionAlgorithm: right.alg, EncryptedContent: right.seal([]byte{5})}}
	data := protectedPfx(t, password, contentInfo{ContentType: oidEncryptedData, Content: ctx0(mm(t, garbage))})

	_, err := Decode(data, password)

	var formatErr *FormatError
	if !errors.As(err, &formatErr) || !strings.Contains(err.Error(), "SafeContents is malformed") {
		t.Fatalf("got %v", err)
	}
}

func TestGo_theOuterStructureIsCheckedPartByPart(t *testing.T) {
	good := authSafeOf(t, safeInfo(t))
	notAnOctetString := contentInfo{ContentType: oidData, Content: ctx0(mm(t, 5))}
	cases := map[string]struct {
		data     []byte
		contains string
	}{
		"version": {mm(t, pfx{Version: 2, AuthSafe: dataInfo(t, good)}), "version 2 is not 3"},
		"public-key integrity": {mm(t, pfx{Version: 3, AuthSafe: contentInfo{ContentType: oidSignedData,
			Content: ctx0(mm(t, good))}}), "only password integrity"},
		"authSafe not an octet string": {mm(t, pfx{Version: 3, AuthSafe: notAnOctetString}),
			"authenticated safe is not an OCTET STRING"},
		"authSafe not a sequence of ContentInfo": {pfxOf(t, mm(t, 5), macData{}), "not a SEQUENCE OF ContentInfo"},
		"data not an octet string": {pfxOf(t, authSafeOf(t, notAnOctetString), macData{}),
			"data ContentInfo is not an OCTET STRING"},
		"encryptedData malformed": {pfxOf(t, authSafeOf(t, contentInfo{ContentType: oidEncryptedData,
			Content: ctx0(mm(t, 5))}), macData{}), "encryptedData ContentInfo is malformed"},
		"unsupported content type": {pfxOf(t, authSafeOf(t, contentInfo{ContentType: oidSignedData,
			Content: ctx0(mm(t, 5))}), macData{}), "is not supported"},
		"safe contents malformed": {pfxOf(t, authSafeOf(t, dataInfo(t, mm(t, 5))), macData{}),
			"SafeContents is malformed"},
		"trailing data": {append(mm(t, pfx{Version: 3, AuthSafe: dataInfo(t, good)}), 0), "trailing data"},
	}
	for name, c := range cases {
		_, err := Decode(c.data, password)
		if err == nil {
			t.Errorf("%s: no error", name)
			continue
		}
		var formatErr *FormatError
		if !errors.As(err, &formatErr) || !strings.Contains(err.Error(), c.contains) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestGo_aFormatErrorWithACauseUnwrapsToIt(t *testing.T) {
	_, err := Decode([]byte("garbage"), password)

	var formatErr *FormatError
	if !errors.As(err, &formatErr) || errors.Unwrap(err) == nil || formatErr.Cause == nil {
		t.Fatalf("got %v", err)
	}
	if !strings.Contains(err.Error(), formatErr.Cause.Error()) {
		t.Fatal("the message omits the cause")
	}
	if (&FormatError{Message: "alone"}).Error() != "alone" {
		t.Fatal("a message alone")
	}
}

func TestGo_theEncryptedDataOfAnUnsupportedSchemeIsAFormatError(t *testing.T) {
	ed := encryptedData{EncryptedContentInfo: encryptedContentInfo{ContentType: oidData,
		ContentEncryptionAlgorithm: algorithm(oidAES128GCM, asn1.NullRawValue), EncryptedContent: make([]byte, 16)}}
	info := contentInfo{ContentType: oidEncryptedData, Content: ctx0(mm(t, ed))}

	_, err := Decode(unprotectedPfx(t, info), password)

	requireFormatError(t, err, "encryption algorithm")
}

// ---- the MAC

func TestGo_theMacRefusesWhatItCannotCheck(t *testing.T) {
	authSafe := authSafeOf(t, safeInfo(t))
	for name, c := range map[string]struct {
		mac      macData
		contains string
	}{
		"unsupported digest": {macData{Mac: digestInfo{Algorithm: algorithm(oidMD5, asn1.NullRawValue),
			Digest: []byte{1}}, MacSalt: []byte("s"), Iterations: 1}, "MAC algorithm"},
		"zero iterations": {macData{Mac: digestInfo{Algorithm: algorithm(oidSHA256, asn1.NullRawValue),
			Digest: []byte{1}}, MacSalt: []byte("s"), Iterations: 0}, "iteration count 0"},
		"too many iterations": {macData{Mac: digestInfo{Algorithm: algorithm(oidSHA256, asn1.NullRawValue),
			Digest: []byte{1}}, MacSalt: []byte("s"), Iterations: maxIterations + 1}, "out of range"},
	} {
		_, err := Decode(pfxOf(t, authSafe, c.mac), password)
		if err == nil || !strings.Contains(err.Error(), c.contains) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func pbkdf2Of(t *testing.T, p pbkdf2Params) algorithmIdentifier {
	t.Helper()
	return algorithm(oidPBKDF2, params(t, p))
}

func pbmac1(t *testing.T, authSafe, password []byte, kdf algorithmIdentifier, scheme asn1.ObjectIdentifier) macData {
	t.Helper()
	salt := []byte("pbmac1-salt")
	key, err := pbkdf2.Key(sha256.New, string(password), salt, 2048, 32)
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(authSafe)
	return macData{Mac: digestInfo{
		Algorithm: algorithm(oidPBMAC1, params(t, pbmac1Params{KeyDerivationFunc: kdf,
			MessageAuthScheme: algorithm(scheme, asn1.NullRawValue)})),
		Digest: mac.Sum(nil)}, MacSalt: salt}
}

func TestGo_aPbmac1StoreIsCheckedUnderItsPassword(t *testing.T) {
	authSafe := authSafeOf(t, safeInfo(t))
	kdf := pbkdf2Of(t, pbkdf2Params{Salt: []byte("pbmac1-salt"), IterationCount: 2048, KeyLength: 32,
		Prf: algorithm(oidHmacWithSHA256, asn1.NullRawValue)})
	data := pfxOf(t, authSafe, pbmac1(t, authSafe, password, kdf, oidHmacWithSHA256))

	if _, err := Decode(data, password); err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(data, []byte("wrong")); !errors.Is(err, ErrIncorrectPassword) {
		t.Fatalf("got %v", err)
	}
}

func TestGo_aPbmac1StoreWithAnUnreadableSchemeIsRefused(t *testing.T) {
	authSafe := authSafeOf(t, safeInfo(t))
	good := pbkdf2Params{Salt: []byte("s"), IterationCount: 2048, KeyLength: 32,
		Prf: algorithm(oidHmacWithSHA256, asn1.NullRawValue)}
	malformed := macData{Mac: digestInfo{Algorithm: algorithm(oidPBMAC1, asn1.RawValue{FullBytes: mm(t, 5)}),
		Digest: []byte{1}}}
	for name, c := range map[string]struct {
		mac      macData
		contains string
	}{
		"malformed parameters": {malformed, "PBMAC1 parameters are malformed"},
		"unsupported scheme": {pbmac1(t, authSafe, password, pbkdf2Of(t, good), oidSHA256),
			"PBMAC1 scheme"},
		"not PBKDF2": {pbmac1(t, authSafe, password, algorithm(oidPBES2, asn1.NullRawValue), oidHmacWithSHA256),
			"key derivation"},
	} {
		_, err := Decode(pfxOf(t, authSafe, c.mac), password)
		if err == nil || !strings.Contains(err.Error(), c.contains) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestGo_pbkdf2RefusesWhatItCannotDerive(t *testing.T) {
	sha256Prf := algorithm(oidHmacWithSHA256, asn1.NullRawValue)
	for name, c := range map[string]struct {
		kdf       algorithmIdentifier
		keyLength int
		contains  string
	}{
		"not PBKDF2":         {algorithm(oidPBES2, asn1.NullRawValue), 16, "key derivation"},
		"malformed":          {algorithm(oidPBKDF2, asn1.RawValue{FullBytes: mm(t, 5)}), 16, "PBKDF2 parameters are malformed"},
		"no iterations":      {pbkdf2Of(t, pbkdf2Params{Salt: []byte("s"), IterationCount: 0, Prf: sha256Prf}), 16, "iteration count 0"},
		"too many":           {pbkdf2Of(t, pbkdf2Params{Salt: []byte("s"), IterationCount: maxIterations + 1, Prf: sha256Prf}), 16, "out of range"},
		"unsupported PRF":    {pbkdf2Of(t, pbkdf2Params{Salt: []byte("s"), IterationCount: 1, Prf: algorithm(oidSHA256, asn1.NullRawValue)}), 16, "PRF"},
		"no key length":      {pbkdf2Of(t, pbkdf2Params{Salt: []byte("s"), IterationCount: 1, Prf: sha256Prf}), 0, "key length 0"},
		"key length too big": {pbkdf2Of(t, pbkdf2Params{Salt: []byte("s"), IterationCount: 1, KeyLength: 65, Prf: sha256Prf}), 0, "key length 65"},
	} {
		_, err := pbkdf2Key(c.kdf, password, c.keyLength)
		if err == nil || !strings.Contains(err.Error(), c.contains) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	// A key length in the parameters is used when the caller names none, and the PRF defaults to HMAC-SHA1.
	key, err := pbkdf2Key(pbkdf2Of(t, pbkdf2Params{Salt: []byte("s"), IterationCount: 1, KeyLength: 20}), password, 0)
	if err != nil || len(key) != 20 {
		t.Fatalf("%d %v", len(key), err)
	}
}

func TestGo_theDigestTablesKnowTheirAlgorithmsAndNothingElse(t *testing.T) {
	for _, oid := range []asn1.ObjectIdentifier{oidSHA1, oidSHA224, oidSHA256, oidSHA384, oidSHA512} {
		if digestFor(oid) == nil {
			t.Errorf("no digest for %s", oid)
		}
	}
	if digestFor(oidMD5) != nil || hmacDigestFor(oidMD5) != nil {
		t.Fatal("MD5 is known")
	}
	if hmacDigestFor(nil) == nil {
		t.Fatal("an absent PRF is HMAC-SHA1")
	}
}

// ---- decryption

func TestGo_everyPbes2SchemeAndPrfDecrypts(t *testing.T) {
	plain := []byte("a secret that is longer than one block of any of the ciphers")
	for _, scheme := range []asn1.ObjectIdentifier{oidAES128CBC, oidAES192CBC, oidAES256CBC, oidDESEDE3CBC} {
		for name, prf := range hmacHashes() {
			c := newPBES2(t, scheme, prf.prf, password)
			got, err := decrypt(c.alg, c.seal(plain), password)
			if err != nil || !bytes.Equal(got, plain) {
				t.Errorf("%s/%s: %v", scheme, name, err)
			}
			if _, err := decrypt(c.alg, c.seal(plain), []byte("wrong")); !errors.Is(err, ErrUnrecoverableKey) {
				t.Errorf("%s/%s wrong password: %v", scheme, name, err)
			}
		}
	}
	c := newPBES2(t, oidAES256CBC, nil, password)
	if got, err := decrypt(c.alg, c.seal(plain), password); err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("the default PRF: %v", err)
	}
}

func TestGo_aCiphertextThatDoesNotUnpadIsUnrecoverable(t *testing.T) {
	c := newPBES2(t, oidAES256CBC, oidHmacWithSHA256, password)
	block := func(tail ...byte) []byte {
		return append(bytes.Repeat([]byte{0xAA}, 16-len(tail)), tail...)
	}
	for name, plain := range map[string][]byte{
		"pad of zero":          block(0),
		"pad past the block":   block(17),
		"pad bytes disagree":   block(1, 4),
		"pad longer than data": block(0xFF),
	} {
		if _, err := decrypt(c.alg, c.raw(plain), password); !errors.Is(err, ErrUnrecoverableKey) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestGo_aCiphertextOfTheWrongLengthIsAFormatError(t *testing.T) {
	c := newPBES2(t, oidAES256CBC, oidHmacWithSHA256, password)
	for _, data := range [][]byte{nil, make([]byte, 5), make([]byte, 17)} {
		_, err := decrypt(c.alg, data, password)
		requireFormatError(t, err, "whole number of blocks")
	}
}

func TestGo_aMalformedOrUnsupportedEncryptionSchemeIsAFormatError(t *testing.T) {
	salt := []byte("0123456789abcdef")
	kdf := pbkdf2Of(t, pbkdf2Params{Salt: salt, IterationCount: 1, Prf: algorithm(oidHmacWithSHA256, asn1.NullRawValue)})
	pbes2With := func(scheme algorithmIdentifier) algorithmIdentifier {
		return algorithm(oidPBES2, params(t, pbes2Params{KeyDerivationFunc: kdf, EncryptionScheme: scheme}))
	}
	for name, c := range map[string]struct {
		alg      algorithmIdentifier
		contains string
	}{
		"PBES2 parameters": {algorithm(oidPBES2, asn1.RawValue{FullBytes: mm(t, 5)}), "PBES2 parameters are malformed"},
		"IV malformed": {pbes2With(algorithm(oidAES128CBC, asn1.RawValue{FullBytes: mm(t, 5)})),
			"IV is malformed"},
		"scheme unsupported": {pbes2With(algorithm(oidAES128GCM, params(t, make([]byte, 12)))), "PBES2 encryption scheme"},
		"IV length":          {pbes2With(algorithm(oidAES128CBC, params(t, make([]byte, 3)))), "IV is 3 bytes"},
		"3DES IV length": {pbes2With(algorithm(oidDESEDE3CBC, params(t, make([]byte, 16)))),
			"IV is 16 bytes, not 8"},
		"KDF unsupported": {algorithm(oidPBES2, params(t, pbes2Params{KeyDerivationFunc: algorithm(oidPBES2, asn1.NullRawValue),
			EncryptionScheme: algorithm(oidAES128CBC, params(t, make([]byte, 16)))})), "key derivation"},
		"PBE parameters": {algorithm(oidPBEWithSHA3DES, asn1.RawValue{FullBytes: mm(t, 5)}), "PBE parameters are malformed"},
		"PBE iterations": {algorithm(oidPBEWithSHARC2_40, params(t, pbeParams{Salt: salt, Iterations: 0})),
			"PBE iteration count 0"},
		"unknown algorithm": {algorithm(oidSHA256, asn1.NullRawValue), "encryption algorithm"},
	} {
		_, err := decrypt(c.alg, make([]byte, 16), password)
		if err == nil || !strings.Contains(err.Error(), c.contains) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

// ---- entries

func TestGo_anEntryWithoutAFriendlyNameIsNamedByItsLocalKeyIdOrByItsPosition(t *testing.T) {
	data := unprotectedPfx(t, safeInfo(t,
		plainKeyBag(t, newKey(t), "Mixed-Case", nil),
		plainKeyBag(t, newKey(t), "", []byte{0xAB, 0xCD}),
		plainKeyBag(t, newKey(t), "", nil)))

	store, err := Decode(data, nil)

	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(store.Aliases(), ","); got != "mixed-case,abcd,entry-3" {
		t.Fatalf("aliases %s", got)
	}
	if store.Entry("MIXED-CASE") == nil || store.Entry("ABCD") == nil {
		t.Fatal("aliases compare without regard to case")
	}
}

func TestGo_safeContentsNestInsideSafeContentsBagsButNotWithoutEnd(t *testing.T) {
	cert := newCertificate(t, "Nested", newKey(t), nil, nil)
	nest := func(levels int) safeBag {
		inner := certBagOf(t, cert, "nested", nil)
		for i := 0; i < levels; i++ {
			inner = bagOf(t, oidSafeContentsBag, mm(t, []safeBag{inner}), "", nil)
		}
		return inner
	}

	store, err := Decode(unprotectedPfx(t, safeInfo(t, nest(3))), nil)
	if err != nil || store.Entry("nested") == nil {
		t.Fatalf("three levels: %v", err)
	}

	_, err = Decode(unprotectedPfx(t, safeInfo(t, nest(6))), nil)
	requireFormatError(t, err, "nested too deeply")

	malformed := bagOf(t, oidSafeContentsBag, mm(t, 5), "", nil)
	_, err = Decode(unprotectedPfx(t, safeInfo(t, malformed)), nil)
	requireFormatError(t, err, "SafeContents is malformed")
}

func TestGo_aBagThatCannotBeReadIsAFormatErrorAndOneThatIsNotWantedIsIgnored(t *testing.T) {
	cert := newCertificate(t, "C", newKey(t), nil, nil)
	badName := safeBag{ID: oidKeyBag, Value: ctx0(pkcs8Of(t, newKey(t))), Attributes: []attribute{{ID: oidFriendlyName,
		Values: []asn1.RawValue{{FullBytes: mm(t, asn1.RawValue{Class: asn1.ClassUniversal, Tag: asn1.TagBMPString,
			Bytes: []byte{0}})}}}}}
	secret := func(value asn1.RawValue) safeBag {
		return bagOf(t, oidSecretBag, mm(t, secretBag{ID: oidSecretBag, Value: value}), "s", nil)
	}
	cases := map[string]struct {
		bag      safeBag
		contains string
	}{
		"friendlyName":          {badName, "friendlyName is not a BMPString"},
		"secret bag":            {bagOf(t, oidSecretBag, mm(t, 5), "s", nil), "secret bag is malformed"},
		"secret value":          {secret(ctx0(mm(t, 5))), "secret bag's value is not an OCTET STRING"},
		"certificate bag":       {bagOf(t, oidCertBag, mm(t, 5), "c", nil), "certificate bag is malformed"},
		"certificate not X.509": {bagOf(t, oidCertBag, mm(t, certBag{ID: oidX509Certificate, Data: []byte("no")}), "c", nil), "no X.509 certificate"},
	}
	for name, c := range cases {
		_, err := Decode(unprotectedPfx(t, safeInfo(t, c.bag)), nil)
		if err == nil || !strings.Contains(err.Error(), c.contains) {
			t.Errorf("%s: got %v", name, err)
		}
	}

	ignored := bagOf(t, oidCertBag, mm(t, certBag{ID: oidSdsiCert, Data: cert.Raw}), "sdsi", nil)
	crl := bagOf(t, oidCrlBag, mm(t, 5), "crl", nil)
	noValues := safeBag{ID: oidKeyBag, Value: ctx0(pkcs8Of(t, newKey(t))), Attributes: []attribute{
		{ID: oidFriendlyName}, {ID: asn1.ObjectIdentifier{1, 2, 3}, Values: []asn1.RawValue{{FullBytes: mm(t, 1)}}}}}
	store, err := Decode(unprotectedPfx(t, safeInfo(t, ignored, crl, noValues)), nil)
	if err != nil || len(store.Entries) != 1 {
		t.Fatalf("%v", err)
	}
}

func TestGo_aChainStopsAtASelfIssuedCertificateOrAtOneTheStoreDoesNotHold(t *testing.T) {
	rootKey, midKey, leafKey, orphanKey, missingKey := newKey(t), newKey(t), newKey(t), newKey(t), newKey(t)
	root := newCertificate(t, "Root", rootKey, nil, nil)
	mid := newCertificate(t, "Mid", midKey, root, rootKey)
	leaf := newCertificate(t, "Leaf", leafKey, mid, midKey)
	missing := newCertificate(t, "Missing", missingKey, nil, nil)
	orphan := newCertificate(t, "Orphan", orphanKey, missing, missingKey)
	data := unprotectedPfx(t, safeInfo(t,
		plainKeyBag(t, leafKey, "leaf", []byte{1}), plainKeyBag(t, orphanKey, "orphan", []byte{2}),
		certBagOf(t, root, "", nil), certBagOf(t, mid, "", nil),
		certBagOf(t, leaf, "", []byte{1}), certBagOf(t, orphan, "", []byte{2})))

	store, err := Decode(data, nil)

	if err != nil {
		t.Fatal(err)
	}
	if got := store.Entry("leaf").Chain; len(got) != 3 || !got[1].Equal(mid) || !got[2].Equal(root) {
		t.Fatalf("leaf chain of %d", len(got))
	}
	if got := store.Entry("orphan").Chain; len(got) != 1 {
		t.Fatalf("orphan chain of %d", len(got))
	}
}

func TestGo_aKeyEntryThatDoesNotDecryptIsRefusedByNameOfTheReason(t *testing.T) {
	good := newPBES2(t, oidAES256CBC, oidHmacWithSHA256, password)
	shrouded := func(value []byte) *Entry {
		store, err := Decode(unprotectedPfx(t, safeInfo(t, bagOf(t, oidShroudedKeyBag, value, "k", nil))), nil)
		if err != nil {
			t.Fatal(err)
		}
		return store.Entry("k")
	}

	_, _, err := shrouded(mm(t, 5)).PrivateKey(password)
	requireFormatError(t, err, "not an EncryptedPrivateKeyInfo")

	info := mm(t, encryptedPrivateKeyInfo{Algorithm: good.alg, EncryptedData: good.seal([]byte("not a PKCS#8 key"))})
	if _, _, err := shrouded(info).PrivateKey(password); !errors.Is(err, ErrUnrecoverableKey) {
		t.Fatalf("garbage under the right password: %v", err)
	}

	unsupported := mm(t, encryptedPrivateKeyInfo{Algorithm: algorithm(oidSHA256, asn1.NullRawValue), EncryptedData: make([]byte, 16)})
	_, _, err = shrouded(unsupported).PrivateKey(password)
	requireFormatError(t, err, "encryption algorithm")

	if _, _, err := shrouded(info).PrivateKey([]byte("wrong")); !errors.Is(err, ErrUnrecoverableKey) {
		t.Fatalf("wrong password: %v", err)
	}
}

func TestGo_aKeyThatCannotSignReadsAsNoPrivateKey(t *testing.T) {
	ecdhKey, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	store, err := Decode(unprotectedPfx(t, safeInfo(t, plainKeyBag(t, ecdhKey, "k", nil))), nil)
	if err != nil {
		t.Fatal(err)
	}

	key, ok, err := store.Entry("k").PrivateKey(nil)

	if key != nil || ok || err != nil {
		t.Fatalf("%v %v %v", key, ok, err)
	}
}

func TestGo_aSecretKeyEntryDecryptsButIsNotAPrivateKey(t *testing.T) {
	c := newPBES2(t, oidAES256CBC, oidHmacWithSHA256, password)
	info := mm(t, encryptedPrivateKeyInfo{Algorithm: c.alg, EncryptedData: c.seal([]byte("0123456789abcdef"))})
	value := mm(t, info)
	bag := bagOf(t, oidSecretBag, mm(t, secretBag{ID: oidShroudedKeyBag, Value: ctx0(value)}), "s", nil)
	store, err := Decode(unprotectedPfx(t, safeInfo(t, bag)), nil)
	if err != nil {
		t.Fatal(err)
	}

	entry := store.Entry("s")

	if entry.Kind != SecretKeyEntry || !entry.IsKeyEntry() {
		t.Fatalf("kind %d", entry.Kind)
	}
	if key, ok, err := entry.PrivateKey(password); key != nil || ok || err != nil {
		t.Fatalf("%v %v %v", key, ok, err)
	}
}
