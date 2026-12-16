package signing

import (
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"strings"
	"testing"

	"github.com/blagojsk/e-faktura/golang/internal/refusal"
)

// Verifies and Payload against tokens JwsRs256Signer wrote with the committed fixture keys.

var verifierPayload = []byte(`{"invoiceNumber":"INV-1"}`)

// ecCertificate is a throwaway self-signed certificate on an EC key (secp256r1), made once with keytool; nothing
// sensitive.
const ecCertificate = `-----BEGIN CERTIFICATE-----
MIIBPjCB5KADAgECAgkA32uEkBaf3wowCgYIKoZIzj0EAwMwEjEQMA4GA1UEAxMH
ZWMtdGVzdDAgFw0yNjEwMjcyMzA2MDlaGA8yMTI2MTAwMzIzMDYwOVowEjEQMA4G
A1UEAxMHZWMtdGVzdDBZMBMGByqGSM49AgEGCCqGSM49AwEHA0IABMwy3KDEn7ND
JBvJSxX01VfQ5CZoOOpeXGkQvgR+OkGQVsqwb74LCI1Z7biZquCOVrsqab35zP5J
oxfhFvykbNujITAfMB0GA1UdDgQWBBSA4oDsqrnXU9QAieC2Yk9eBHY59zAKBggq
hkjOPQQDAwNJADBGAiEA5sE+LhHGt3D+YjHRKhTnKsr9TTL4oChHMnPtZjypVc4C
IQDaVXRR1lyOvKvuuHEElfSvyLOtq8SHBBUCRpxVun6xeQ==
-----END CERTIFICATE-----
`

func encode(text string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(text))
}

func TestJwsRs256Verifier_aTokenTheSignerWroteVerifiesUnderItsOwnCertificate(t *testing.T) {
	credential := loadFixture(t, "test-signing-key.p12")

	jws := must(must(NewJwsRs256Signer(credential.PrivateKey)).SignCompact(verifierPayload))

	if !Verifies(jws, credential.CertificateChain[0]) {
		t.Fatal("does not verify")
	}
}

func TestJwsRs256Verifier_aTokenWithAnX5cHeaderVerifiesToo(t *testing.T) {
	credential := loadFixture(t, "test-signing-key.p12")

	jws := must(must(NewJwsRs256SignerWithChain(credential.PrivateKey, credential.CertificateChain)).
		SignCompact(verifierPayload))

	if !Verifies(jws, credential.CertificateChain[0]) {
		t.Fatal("does not verify")
	}
}

func TestJwsRs256Verifier_aTokenSignedWithAnotherKeyDoesNotVerify(t *testing.T) {
	signer := loadFixture(t, "test-signing-key.p12")
	other := loadFixture(t, "test-signing-key-2.p12")

	jws := must(must(NewJwsRs256Signer(signer.PrivateKey)).SignCompact(verifierPayload))

	if Verifies(jws, other.CertificateChain[0]) {
		t.Fatal("verifies under another organization's certificate")
	}
}

func TestJwsRs256Verifier_aTamperedPayloadOrHeaderDoesNotVerify(t *testing.T) {
	credential := loadFixture(t, "test-signing-key.p12")
	certificate := credential.CertificateChain[0]
	parts := strings.Split(must(must(NewJwsRs256Signer(credential.PrivateKey)).SignCompact(verifierPayload)), ".")

	tamperedPayload := parts[0] + "." + encode(`{"invoiceNumber":"INV-2"}`) + "." + parts[2]
	tamperedHeader := encode(`{"alg":"RS256","typ":"JWS"}`) + "." + parts[1] + "." + parts[2]

	if Verifies(tamperedPayload, certificate) {
		t.Fatal("a tampered payload verifies")
	}
	if Verifies(tamperedHeader, certificate) {
		t.Fatal("a tampered header verifies")
	}
}

func TestJwsRs256Verifier_aMalformedTokenDoesNotVerifyAndDoesNotThrow(t *testing.T) {
	credential := loadFixture(t, "test-signing-key.p12")
	certificate := credential.CertificateChain[0]
	parts := strings.Split(must(must(NewJwsRs256Signer(credential.PrivateKey)).SignCompact(verifierPayload)), ".")

	for name, token := range map[string]string{
		"empty":                     "",
		"two parts":                 "a.b",
		"four parts":                "a.b.c.d",
		"three empty parts":         "..",
		"empty signature":           parts[0] + "." + parts[1] + ".",
		"signature not base64url":   parts[0] + "." + parts[1] + ".!!!",
		"signature of wrong length": parts[0] + "." + parts[1] + ".AAAA",
	} {
		if Verifies(token, certificate) {
			t.Errorf("%s verifies", name)
		}
	}
}

func TestJwsRs256Verifier_aCertificateWithoutAnRsaKeyNeverVerifies(t *testing.T) {
	credential := loadFixture(t, "test-signing-key.p12")
	jws := must(must(NewJwsRs256Signer(credential.PrivateKey)).SignCompact(verifierPayload))
	block, _ := pem.Decode([]byte(ecCertificate))
	if block == nil {
		t.Fatal("the EC certificate is not PEM")
	}
	certificate := must(x509.ParseCertificate(block.Bytes))

	if certificate.PublicKeyAlgorithm != x509.ECDSA {
		t.Fatalf("not an EC certificate: %v", certificate.PublicKeyAlgorithm)
	}
	if Verifies(jws, certificate) {
		t.Fatal("verifies under an EC certificate")
	}
}

// Java refuses null arguments with a NullPointerException; in Go a nil certificate is false (documented on
// Verifies). A nil token has no Go equivalent: an absent token is the empty string, covered by the malformed-token
// case, and Payload's nil case is dropped.
func TestJwsRs256Verifier_nullArgumentsAreRefused(t *testing.T) {
	credential := loadFixture(t, "test-signing-key.p12")
	jws := must(must(NewJwsRs256Signer(credential.PrivateKey)).SignCompact(verifierPayload))

	if Verifies(jws, nil) {
		t.Fatal("verifies under a nil certificate")
	}
	if Verifies("a.b.c", nil) {
		t.Fatal("verifies under a nil certificate")
	}
}

func TestJwsRs256Verifier_thePayloadIsTheDecodedMiddlePart(t *testing.T) {
	credential := loadFixture(t, "test-signing-key.p12")
	jws := must(must(NewJwsRs256Signer(credential.PrivateKey)).SignCompact(verifierPayload))

	payload, err := Payload(jws)

	if err != nil || string(payload) != string(verifierPayload) {
		t.Fatalf("%q %v", payload, err)
	}
}

func TestJwsRs256Verifier_thePayloadOfAMalformedTokenIsRefused(t *testing.T) {
	cases := []struct {
		token, message string
	}{
		{"a.b", "three non-empty"},
		{"a..c", ""},
		{"a.!!!.c", "base64url"},
	}
	for _, c := range cases {
		_, err := Payload(c.token)
		if !errors.Is(err, refusal.ErrInvalidArgument) {
			t.Errorf("%s: got %v", c.token, err)
		} else if !strings.Contains(err.Error(), c.message) {
			t.Errorf("%s: message %q lacks %q", c.token, err.Error(), c.message)
		}
	}
}

// Java's URL decoder reads base64url with or without padding and refuses a line break inside; Go's own decoder
// skips line breaks, so the library's decoder must refuse them.
func TestGo_base64urlIsReadWithOrWithoutPaddingAndNeverWithLineBreaks(t *testing.T) {
	for _, encoded := range []string{"YWJj", "YWI", "YWI=", "YQ", "YQ=="} {
		if _, err := DecodeBase64URL(encoded); err != nil {
			t.Errorf("%q: %v", encoded, err)
		}
	}
	for _, encoded := range []string{"YW\nJj", "YW\r\nJj", "Y*Jj", "YWJjZ"} {
		if _, err := DecodeBase64URL(encoded); err == nil {
			t.Errorf("%q is accepted", encoded)
		}
	}
	if payload := must(Payload("a.YWI=.c")); string(payload) != "ab" {
		t.Fatalf("%q", payload)
	}
}
