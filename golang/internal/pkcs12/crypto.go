package pkcs12

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/des"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/asn1"
	"hash"
)

var (
	oidPBES2            = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 13}
	oidPBKDF2           = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 12}
	oidPBMAC1           = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 14}
	oidPBEWithSHA3DES   = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 1, 3}
	oidPBEWithSHARC2_40 = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 1, 6}
	oidHmacWithSHA1     = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 7}
	oidHmacWithSHA224   = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 8}
	oidHmacWithSHA256   = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 9}
	oidHmacWithSHA384   = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 10}
	oidHmacWithSHA512   = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 11}
	oidSHA1             = asn1.ObjectIdentifier{1, 3, 14, 3, 2, 26}
	oidSHA224           = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 4}
	oidSHA256           = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 1}
	oidSHA384           = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 2}
	oidSHA512           = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 3}
	oidAES128CBC        = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 2}
	oidAES192CBC        = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 22}
	oidAES256CBC        = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 42}
	oidDESEDE3CBC       = asn1.ObjectIdentifier{1, 2, 840, 113549, 3, 7}
)

type pbeParams struct {
	Salt       []byte
	Iterations int
}

type pbes2Params struct {
	KeyDerivationFunc algorithmIdentifier
	EncryptionScheme  algorithmIdentifier
}

type pbkdf2Params struct {
	Salt           []byte
	IterationCount int
	KeyLength      int                 `asn1:"optional"`
	Prf            algorithmIdentifier `asn1:"optional"`
}

type pbmac1Params struct {
	KeyDerivationFunc algorithmIdentifier
	MessageAuthScheme algorithmIdentifier
}

// maxIterations bounds the work a hostile store can ask for.
const maxIterations = 10_000_000

func digestFor(oid asn1.ObjectIdentifier) func() hash.Hash {
	switch {
	case oid.Equal(oidSHA1):
		return sha1.New
	case oid.Equal(oidSHA224):
		return sha256.New224
	case oid.Equal(oidSHA256):
		return sha256.New
	case oid.Equal(oidSHA384):
		return sha512.New384
	case oid.Equal(oidSHA512):
		return sha512.New
	}
	return nil
}

func hmacDigestFor(oid asn1.ObjectIdentifier) func() hash.Hash {
	switch {
	case len(oid) == 0, oid.Equal(oidHmacWithSHA1):
		return sha1.New
	case oid.Equal(oidHmacWithSHA224):
		return sha256.New224
	case oid.Equal(oidHmacWithSHA256):
		return sha256.New
	case oid.Equal(oidHmacWithSHA384):
		return sha512.New384
	case oid.Equal(oidHmacWithSHA512):
		return sha512.New
	}
	return nil
}

func computeMac(m *macData, authSafe, password []byte) ([]byte, error) {
	alg := m.Mac.Algorithm.Algorithm
	if alg.Equal(oidPBMAC1) {
		var params pbmac1Params
		if _, err := asn1.Unmarshal(m.Mac.Algorithm.Parameters.FullBytes, &params); err != nil {
			return nil, formatError(err, "the PBMAC1 parameters are malformed")
		}
		h := hmacDigestFor(params.MessageAuthScheme.Algorithm)
		if h == nil {
			return nil, formatError(nil, "PBMAC1 scheme %s is not supported", params.MessageAuthScheme.Algorithm)
		}
		key, err := pbkdf2Key(params.KeyDerivationFunc, password, 0)
		if err != nil {
			return nil, err
		}
		defer clear(key)
		mac := hmac.New(h, key)
		mac.Write(authSafe)
		return mac.Sum(nil), nil
	}
	h := digestFor(alg)
	if h == nil {
		return nil, formatError(nil, "MAC algorithm %s is not supported", alg)
	}
	if m.Iterations < 1 || m.Iterations > maxIterations {
		return nil, formatError(nil, "MAC iteration count %d is out of range", m.Iterations)
	}
	bmp, err := bmpPassword(password)
	if err != nil {
		return nil, err
	}
	defer clear(bmp)
	key := pkcs12KDF(h, 3, bmp, m.MacSalt, m.Iterations, h().Size())
	defer clear(key)
	mac := hmac.New(h, key)
	mac.Write(authSafe)
	return mac.Sum(nil), nil
}

func pbkdf2Key(kdf algorithmIdentifier, password []byte, keyLength int) ([]byte, error) {
	if !kdf.Algorithm.Equal(oidPBKDF2) {
		return nil, formatError(nil, "key derivation %s is not supported", kdf.Algorithm)
	}
	var params pbkdf2Params
	if _, err := asn1.Unmarshal(kdf.Parameters.FullBytes, &params); err != nil {
		return nil, formatError(err, "the PBKDF2 parameters are malformed")
	}
	if params.IterationCount < 1 || params.IterationCount > maxIterations {
		return nil, formatError(nil, "PBKDF2 iteration count %d is out of range", params.IterationCount)
	}
	h := hmacDigestFor(params.Prf.Algorithm)
	if h == nil {
		return nil, formatError(nil, "PBKDF2 PRF %s is not supported", params.Prf.Algorithm)
	}
	if keyLength == 0 {
		keyLength = params.KeyLength
	}
	if keyLength <= 0 || keyLength > 64 {
		return nil, formatError(nil, "PBKDF2 key length %d is out of range", keyLength)
	}
	key, err := pbkdf2.Key(h, string(password), params.Salt, params.IterationCount, keyLength)
	if err != nil {
		return nil, formatError(err, "PBKDF2 failed")
	}
	return key, nil
}

// decrypt decrypts data under the password-based scheme alg. A password that does not decrypt it is
// ErrUnrecoverableKey; an unsupported or malformed scheme is a FormatError.
func decrypt(alg algorithmIdentifier, data, password []byte) ([]byte, error) {
	block, iv, err := cipherFor(alg, password)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data)%block.BlockSize() != 0 {
		return nil, formatError(nil, "the encrypted data is not a whole number of blocks")
	}
	plain := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, data)
	n := int(plain[len(plain)-1])
	if n == 0 || n > block.BlockSize() || n > len(plain) {
		clear(plain)
		return nil, ErrUnrecoverableKey
	}
	for _, b := range plain[len(plain)-n:] {
		if int(b) != n {
			clear(plain)
			return nil, ErrUnrecoverableKey
		}
	}
	return plain[:len(plain)-n], nil
}

func cipherFor(alg algorithmIdentifier, password []byte) (cipher.Block, []byte, error) {
	switch {
	case alg.Algorithm.Equal(oidPBES2):
		var params pbes2Params
		if _, err := asn1.Unmarshal(alg.Parameters.FullBytes, &params); err != nil {
			return nil, nil, formatError(err, "the PBES2 parameters are malformed")
		}
		var iv []byte
		if _, err := asn1.Unmarshal(params.EncryptionScheme.Parameters.FullBytes, &iv); err != nil {
			return nil, nil, formatError(err, "the PBES2 IV is malformed")
		}
		scheme := params.EncryptionScheme.Algorithm
		keyLength := 0
		switch {
		case scheme.Equal(oidAES128CBC):
			keyLength = 16
		case scheme.Equal(oidAES192CBC):
			keyLength = 24
		case scheme.Equal(oidAES256CBC):
			keyLength = 32
		case scheme.Equal(oidDESEDE3CBC):
			keyLength = 24
		default:
			return nil, nil, formatError(nil, "PBES2 encryption scheme %s is not supported", scheme)
		}
		key, err := pbkdf2Key(params.KeyDerivationFunc, password, keyLength)
		if err != nil {
			return nil, nil, err
		}
		defer clear(key)
		var block cipher.Block
		if scheme.Equal(oidDESEDE3CBC) {
			block, err = des.NewTripleDESCipher(key)
		} else {
			block, err = aes.NewCipher(key)
		}
		if err != nil {
			return nil, nil, formatError(err, "the cipher could not be made")
		}
		if len(iv) != block.BlockSize() {
			return nil, nil, formatError(nil, "the PBES2 IV is %d bytes, not %d", len(iv), block.BlockSize())
		}
		return block, iv, nil
	case alg.Algorithm.Equal(oidPBEWithSHA3DES), alg.Algorithm.Equal(oidPBEWithSHARC2_40):
		var params pbeParams
		if _, err := asn1.Unmarshal(alg.Parameters.FullBytes, &params); err != nil {
			return nil, nil, formatError(err, "the PBE parameters are malformed")
		}
		if params.Iterations < 1 || params.Iterations > maxIterations {
			return nil, nil, formatError(nil, "PBE iteration count %d is out of range", params.Iterations)
		}
		bmp, err := bmpPassword(password)
		if err != nil {
			return nil, nil, err
		}
		defer clear(bmp)
		iv := pkcs12KDF(sha1.New, 2, bmp, params.Salt, params.Iterations, 8)
		if alg.Algorithm.Equal(oidPBEWithSHA3DES) {
			key := pkcs12KDF(sha1.New, 1, bmp, params.Salt, params.Iterations, 24)
			defer clear(key)
			block, err := des.NewTripleDESCipher(key)
			if err != nil {
				return nil, nil, formatError(err, "the cipher could not be made")
			}
			return block, iv, nil
		}
		key := pkcs12KDF(sha1.New, 1, bmp, params.Salt, params.Iterations, 5)
		defer clear(key)
		return newRC2(key, 40), iv, nil
	}
	return nil, nil, formatError(nil, "encryption algorithm %s is not supported", alg.Algorithm)
}

// pkcs12KDF is the key derivation of RFC 7292 appendix B.2: id 1 for a key, 2 for an IV, 3 for a MAC key.
func pkcs12KDF(newHash func() hash.Hash, id byte, password, salt []byte, iterations, size int) []byte {
	h := newHash()
	u, v := h.Size(), h.BlockSize()
	d := make([]byte, v)
	for i := range d {
		d[i] = id
	}
	fill := func(src []byte) []byte {
		if len(src) == 0 {
			return nil
		}
		n := v * ((len(src) + v - 1) / v)
		out := make([]byte, n)
		for i := range out {
			out[i] = src[i%len(src)]
		}
		return out
	}
	i := append(fill(salt), fill(password)...)
	defer clear(i)
	out := make([]byte, 0, size+u)
	for len(out) < size {
		h.Reset()
		h.Write(d)
		h.Write(i)
		a := h.Sum(nil)
		for r := 1; r < iterations; r++ {
			h.Reset()
			h.Write(a)
			a = h.Sum(a[:0])
		}
		out = append(out, a...)
		if len(out) >= size {
			break
		}
		b := fill(a)[:v]
		for j := 0; j < len(i); j += v {
			// I_j = (I_j + B + 1) mod 2^(8v)
			carry := 1
			for k := v - 1; k >= 0; k-- {
				sum := int(i[j+k]) + int(b[k]) + carry
				i[j+k] = byte(sum)
				carry = sum >> 8
			}
		}
	}
	return out[:size]
}
