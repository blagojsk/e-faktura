package signing

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"strings"

	"github.com/blagojsk/e-faktura/golang/internal/refusal"
)

// Verifies reports whether compactJws carries a valid RS256 signature made by the private key that belongs to
// certificate: SHA256withRSA over BASE64URL(header) + "." + BASE64URL(payload) (UJP's FAQ, section 2
// „Генерирање на JWS барање"). It is false for a bad signature, a malformed token, a nil certificate and a key
// that is not RSA, and never panics for those.
//
// The use is the agent path. A consumer holds each company's registered certificate, which is public, and checks
// the JWS an agent signed before it sends it, so a wrong key or a broken signature is caught locally instead of
// drawing E5012 or a signature refusal from the gateway. It is not a general JOSE verifier: it reads no header,
// trusts no x5c, and checks no certificate path or validity period, because the certificate to verify against is
// the caller's own.
func Verifies(compactJws string, certificate *x509.Certificate) bool {
	if certificate == nil {
		return false
	}
	publicKey, ok := certificate.PublicKey.(*rsa.PublicKey)
	parts := jwsParts(compactJws)
	if parts == nil || !ok {
		return false
	}
	signature, err := decodeBase64URL(parts[2])
	if err != nil {
		return false
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	return rsa.VerifyPKCS1v15(publicKey, crypto.SHA256, digest[:], signature) == nil
}

// Payload returns the decoded payload of compactJws, without checking its signature. It refuses with
// efaktura.ErrInvalidArgument a token that is not three non-empty dot-separated parts, or whose payload is not
// base64url.
func Payload(compactJws string) ([]byte, error) {
	parts := jwsParts(compactJws)
	if parts == nil {
		return nil, refusal.Argument("A compact JWS has three non-empty dot-separated parts")
	}
	payload, err := decodeBase64URL(parts[1])
	if err != nil {
		return nil, refusal.ArgumentCause(err, "The JWS payload is not base64url")
	}
	return payload, nil
}

func jwsParts(compactJws string) []string {
	parts := strings.Split(compactJws, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return nil
	}
	return parts
}

// decodeBase64URL reads base64url with or without padding, as Java's URL decoder does; it refuses the line
// breaks Go's decoder would otherwise skip.
func decodeBase64URL(s string) ([]byte, error) {
	if strings.ContainsAny(s, "\r\n") {
		return nil, base64.CorruptInputError(strings.IndexAny(s, "\r\n"))
	}
	if strings.HasSuffix(s, "=") {
		return base64.URLEncoding.DecodeString(s)
	}
	return base64.RawURLEncoding.DecodeString(s)
}

// DecodeBase64URL is the decoder Payload and Verifies use, for transport's own checks of a JWS.
func DecodeBase64URL(s string) ([]byte, error) {
	return decodeBase64URL(s)
}
