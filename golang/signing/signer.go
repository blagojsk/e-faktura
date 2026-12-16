// Package signing is the compact JWS, RS256, that UJP's FAQ describes, built from the standard library's crypto
// and this library's own JSON writer, with no JOSE library; loading the private key and certificate chain from a
// PKCS#12 keystore or the Windows certificate store; and verifying a JWS it wrote against a certificate. It
// depends on neither model nor serialization.
//
// The overriding constraint is per-organization isolation: a process serving many organizations builds one
// signer per organization, and none of them can disturb another. Nothing here holds package-level mutable
// state.
package signing

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"slices"

	"github.com/blagojsk/e-faktura/golang/internal/jsontree"
	"github.com/blagojsk/e-faktura/golang/internal/refusal"
)

// Signer produces a compact JWS (RFC 7515) over a payload. One implementation ships with this library,
// JwsRs256Signer, using RS256, the algorithm UJP's FAQ states (efakturawiki.ujp.gov.mk, /ЧПП, section 2). This
// interface exists so a different algorithm, or a hardware-backed signer that never exposes the private key to
// this process at all, is a new implementation rather than a change to transport.
type Signer interface {
	// SignCompact signs payload and returns base64url(header) + "." + base64url(payload) + "." +
	// base64url(signature).
	SignCompact(payload []byte) (string, error)
}

// SignatureScheme is how JwsRs256Signer computes the RS256 signature of the JWS signing input. Both produce the
// same bytes for the same key and input, because RSASSA-PKCS1-v1_5 is deterministic (RFC 8017 §9.2); they differ
// in the call the key's crypto.Signer sees, and a key that does not take one of them needs the other.
type SignatureScheme int

const (
	// DigestInfoRaw is the default, and the scheme of every signer built without one: the signer hashes the input
	// with SHA-256 and has the key sign the DER DigestInfo as it is (crypto.Signer.Sign with crypto.Hash(0)), a
	// single C_Sign on a PKCS#11 token. A qualified-signature key on a token carries CKA_ALWAYS_AUTHENTICATE, and
	// its middleware asks for the per-signature PIN only on a single-part C_Sign.
	DigestInfoRaw SignatureScheme = iota
	// Sha256WithRsa hands the key the SHA-256 hash with crypto.SHA256, for a key from the Windows certificate
	// store (LoadWindowsStore), whose provider adds the DigestInfo itself, so handing it the DigestInfo as
	// DigestInfoRaw does would wrap it twice and produce a signature that verifies against nothing.
	Sha256WithRsa
)

// String is the scheme's Java name.
func (s SignatureScheme) String() string {
	switch s {
	case DigestInfoRaw:
		return "DIGEST_INFO_RAW"
	case Sha256WithRsa:
		return "SHA256_WITH_RSA"
	}
	return "UNKNOWN"
}

// sha256DigestInfoPrefix is the DER DigestInfo of SHA-256 before the hash (RFC 8017 §9.2 note 1). A string, not
// a []byte, so no signer can reach shared mutable state.
const sha256DigestInfoPrefix = "\x30\x31\x30\x0d\x06\x09\x60\x86\x48\x01\x65\x03\x04\x02\x01\x05\x00\x04\x20"

// JwsRs256Signer signs a payload as a compact JWS using RS256 (RSASSA-PKCS1-v1_5 with SHA-256), built from the
// standard library and this library's own minimal JSON writer for the header, rather than a JOSE library: RS256
// is four moving parts (a header, a base64url encode, a PKCS#1 v1.5 signature, another base64url encode), and the
// contract held here is far smaller than a general-purpose one's (always RS256, always JWS, never verifying a
// token it did not itself produce).
//
// The protected header is exactly {"alg":"RS256","typ":"JWT"}, as UJP's FAQ states it (efakturawiki.ujp.gov.mk,
// /ЧПП, page updated-at 2026-06-09, retrieved 2026-10-19, section 2 „Генерирање на JWS барање": the header example
// {"alg":"RS256","typ":"JWT"} and signature = RSA-SHA256(BASE64URL(header) . BASE64URL(payload))). The gateway's
// API description shows a truncated example token whose header decodes to {"alg":"RS256"}; that example has an
// empty payload and is not a statement of the header, so the FAQ is followed.
//
// x5c is opt-in, and its acceptance is unconfirmed. No obtained document mentions it: the gateway identifies the
// signing certificate by the one registered for the company plus the X-SERIAL-NUMBER request header (E5012,
// serial mismatch). So NewJwsRs256Signer writes no x5c, and the header is the two members above. Only a signer
// handed a certificate chain adds x5c (RFC 7515 §4.1.6, base64 DER, leaf first). Whether the gateway accepts,
// ignores or rejects the claim is not known.
//
// The key is any crypto.Signer whose public key is RSA: an *rsa.PrivateKey, or a handle that signs inside a
// token or a certificate store and never shows the key to this process. The signature scheme is per key and a
// constructor argument, never inferred from the key, because a wrong guess signs a token that verifies against
// nothing.
type JwsRs256Signer struct {
	key    crypto.Signer
	chain  []*x509.Certificate
	scheme SignatureScheme
}

// NewJwsRs256Signer is a key-only signer with DigestInfoRaw: a header of two members, a single C_Sign. This is
// the default, which sends exactly what the FAQ shows.
func NewJwsRs256Signer(key crypto.Signer) (*JwsRs256Signer, error) {
	return NewJwsRs256SignerWithScheme(key, nil, DigestInfoRaw)
}

// NewJwsRs256SignerWithChain is a signer that puts chain in x5c, with DigestInfoRaw.
//
// ProvisionalSpec: x5c: no obtained document mentions it; the gateway identifies the certificate by the
// registered certificate and X-SERIAL-NUMBER (E5012). Written only when a chain is supplied.
func NewJwsRs256SignerWithChain(key crypto.Signer, chain []*x509.Certificate) (*JwsRs256Signer, error) {
	return NewJwsRs256SignerWithScheme(key, chain, DigestInfoRaw)
}

// NewJwsRs256SignerWithScheme is a signer with scheme for its key. An empty chain writes no x5c. A nil key, a key
// that is not RSA, and a scheme that is neither of the two are refused with efaktura.ErrInvalidArgument.
func NewJwsRs256SignerWithScheme(key crypto.Signer, chain []*x509.Certificate,
	scheme SignatureScheme) (*JwsRs256Signer, error) {
	if key == nil {
		return nil, refusal.Argument("privateKey must not be nil")
	}
	if _, ok := key.Public().(*rsa.PublicKey); !ok {
		return nil, refusal.Argument("JwsRs256Signer requires an RSA private key, got: %T", key.Public())
	}
	if scheme != DigestInfoRaw && scheme != Sha256WithRsa {
		return nil, refusal.Argument("scheme must be DigestInfoRaw or Sha256WithRsa")
	}
	for _, c := range chain {
		if c == nil {
			return nil, refusal.Argument("certificateChain must not contain nil")
		}
	}
	return &JwsRs256Signer{key: key, chain: slices.Clone(chain), scheme: scheme}, nil
}

// SignCompact signs payload. A failure of the key is a *SigningError.
func (s *JwsRs256Signer) SignCompact(payload []byte) (string, error) {
	encodedHeader := base64URL([]byte(s.header()))
	encodedPayload := base64URL(payload)
	signingInput := encodedHeader + "." + encodedPayload
	signature, err := s.sign([]byte(signingInput))
	if err != nil {
		return "", &SigningError{Message: "Failed to compute the RS256 signature", Cause: err}
	}
	return signingInput + "." + base64URL(signature), nil
}

func (s *JwsRs256Signer) header() string {
	header := jsontree.NewObject().Put("alg", jsontree.String("RS256")).Put("typ", jsontree.String("JWT"))
	if len(s.chain) > 0 {
		x5c := make(jsontree.Array, len(s.chain))
		for i, c := range s.chain {
			x5c[i] = jsontree.String(base64.StdEncoding.EncodeToString(c.Raw))
		}
		header.Put("x5c", x5c)
	}
	return jsontree.Write(header)
}

func (s *JwsRs256Signer) sign(signingInput []byte) ([]byte, error) {
	digest := sha256.Sum256(signingInput)
	if s.scheme == Sha256WithRsa {
		return s.key.Sign(rand.Reader, digest[:], crypto.SHA256)
	}
	digestInfo := append([]byte(sha256DigestInfoPrefix), digest[:]...)
	return s.key.Sign(rand.Reader, digestInfo, crypto.Hash(0))
}

func base64URL(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}
