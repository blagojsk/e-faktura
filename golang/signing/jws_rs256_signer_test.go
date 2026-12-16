package signing

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/blagojsk/e-faktura/golang/internal/refusal"
)

// Signs with JwsRs256Signer and verifies independently, using nothing but crypto/rsa against the matching public
// key, so this proves the compact serialization is standards-shaped (base64url, header.payload.signature) and not
// just self-consistent.

// must is the value of a call that cannot fail on valid fixtures; an error panics, which fails the test with the
// error as its message.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// keystoreBytes is a committed fixture keystore, as the Java KeyStoreFixture's bytes() are.
func keystoreBytes(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(testdata("keystores", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func generateRsaKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// verifiesIndependently is SHA256withRSA over parts[0] + "." + parts[1], checked with crypto/rsa alone.
func verifiesIndependently(parts []string, publicKey *rsa.PublicKey) bool {
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	return rsa.VerifyPKCS1v15(publicKey, crypto.SHA256, digest[:], signature) == nil
}

func decodePart(t *testing.T, part string) []byte {
	t.Helper()
	return must(base64.RawURLEncoding.DecodeString(part))
}

func TestJwsRs256Signer_producesAVerifiableCompactJws(t *testing.T) {
	key := generateRsaKey(t)
	signer := must(NewJwsRs256Signer(key))
	payload := []byte(`{"invoiceNumber":"INV-1"}`)

	compact := must(signer.SignCompact(payload))

	parts := strings.Split(compact, ".")
	if len(parts) != 3 {
		t.Fatalf("%d parts", len(parts))
	}
	if header := string(decodePart(t, parts[0])); header != `{"alg":"RS256","typ":"JWT"}` {
		t.Fatalf("header %s", header)
	}
	if !bytes.Equal(decodePart(t, parts[1]), payload) {
		t.Fatal("payload differs")
	}
	if !verifiesIndependently(parts, &key.PublicKey) {
		t.Fatal("the signature does not verify")
	}
}

func TestJwsRs256Signer_theSignatureIsByteForByteTheSha256WithRsaSignature(t *testing.T) {
	// The signer signs a DigestInfo with crypto.Hash(0) so a token's single-part C_Sign is used; PKCS#1 v1.5 is
	// deterministic, so that must be exactly the signature SHA256withRSA computes, not merely one that verifies.
	key := generateRsaKey(t)
	signer := must(NewJwsRs256Signer(key))
	parts := strings.Split(must(signer.SignCompact([]byte(`{"invoiceNumber":"INV-1"}`))), ".")

	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	reference := must(rsa.SignPKCS1v15(nil, key, crypto.SHA256, digest[:]))

	if !bytes.Equal(decodePart(t, parts[2]), reference) {
		t.Fatal("the signature is not the SHA256withRSA signature")
	}
}

func TestJwsRs256Signer_aTamperedPayloadFailsIndependentVerification(t *testing.T) {
	key := generateRsaKey(t)
	signer := must(NewJwsRs256Signer(key))
	parts := strings.Split(must(signer.SignCompact([]byte("original"))), ".")

	tamperedPayload := base64.RawURLEncoding.EncodeToString([]byte("tampered"))
	tampered := []string{parts[0], tamperedPayload, parts[2]}

	if verifiesIndependently(tampered, &key.PublicKey) {
		t.Fatal("a tampered payload verifies")
	}
}

func TestJwsRs256Signer_aDifferentKeyPairFailsVerification(t *testing.T) {
	signingKey, otherKey := generateRsaKey(t), generateRsaKey(t)
	signer := must(NewJwsRs256Signer(signingKey))
	compact := must(signer.SignCompact([]byte("payload")))

	if verifiesIndependently(strings.Split(compact, "."), &otherKey.PublicKey) {
		t.Fatal("another key pair verifies the token")
	}
}

func TestJwsRs256Signer_rejectsNonRsaPrivateKeys(t *testing.T) {
	ecKey := must(ecdsa.GenerateKey(elliptic.P256(), rand.Reader))

	_, err := NewJwsRs256Signer(ecKey)

	if !errors.Is(err, refusal.ErrInvalidArgument) {
		t.Fatalf("got %v", err)
	}
	if !strings.Contains(err.Error(), "RSA") {
		t.Fatalf("the refusal does not say RSA: %v", err)
	}
}

// Java's NullPointerException for a null key is the same refusal in Go.
func TestJwsRs256Signer_rejectsNullPrivateKey(t *testing.T) {
	_, err := NewJwsRs256Signer(nil)

	if !errors.Is(err, refusal.ErrInvalidArgument) {
		t.Fatalf("got %v", err)
	}
}

// A signer whose public key is RSA (so the constructor accepts it) but whose Sign fails: the failure must come out
// as this library's own SigningError, with its cause, not as the provider's bare error.
type failingRsaSigner struct{ err error }

func (f failingRsaSigner) Public() crypto.PublicKey { return &rsa.PublicKey{} }
func (f failingRsaSigner) Sign(io.Reader, []byte, crypto.SignerOpts) ([]byte, error) {
	return nil, f.err
}

func TestJwsRs256Signer_wrapsASigningFailureAsSigningException(t *testing.T) {
	cause := errors.New("the token was removed")
	signer := must(NewJwsRs256Signer(failingRsaSigner{err: cause}))

	_, err := signer.SignCompact([]byte("payload"))

	var signingErr *SigningError
	if !errors.As(err, &signingErr) {
		t.Fatalf("got %T %v", err, err)
	}
	if !errors.Is(err, cause) {
		t.Fatal("the cause is lost")
	}
}

func TestJwsRs256Signer_embedsTheCertificateChainAsX5cWhenSupplied(t *testing.T) {
	credential := loadFixture(t, "test-signing-key.p12")
	signer := must(NewJwsRs256SignerWithChain(credential.PrivateKey, credential.CertificateChain))

	parts := strings.Split(must(signer.SignCompact([]byte("payload"))), ".")
	header := decodePart(t, parts[0])

	var headerJson struct {
		Alg string   `json:"alg"`
		Typ string   `json:"typ"`
		X5c []string `json:"x5c"`
	}
	if err := json.Unmarshal(header, &headerJson); err != nil {
		t.Fatal(err)
	}
	if headerJson.Alg != "RS256" || headerJson.Typ != "JWT" {
		t.Fatalf("header %s", header)
	}
	if got := memberNames(t, header); strings.Join(got, ",") != "alg,typ,x5c" {
		t.Fatalf("members %v", got)
	}
	chain := credential.CertificateChain
	if len(headerJson.X5c) != len(chain) {
		t.Fatalf("x5c has %d items, the chain %d", len(headerJson.X5c), len(chain))
	}
	if want := base64.StdEncoding.EncodeToString(chain[0].Raw); headerJson.X5c[0] != want {
		t.Fatal("x5c[0] is not the leaf's DER")
	}
	if !verifiesIndependently(parts, chain[0].PublicKey.(*rsa.PublicKey)) {
		t.Fatal("the signature does not verify under the leaf")
	}
}

// memberNames is the member names of a JSON object, in the order it writes them.
func memberNames(t *testing.T, object []byte) []string {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(object))
	must(decoder.Token())
	var names []string
	for decoder.More() {
		names = append(names, must(decoder.Token()).(string))
		var skipped json.RawMessage
		if err := decoder.Decode(&skipped); err != nil {
			t.Fatal(err)
		}
	}
	return names
}

func TestGo_theSignerRefusesANilCertificateInTheChain(t *testing.T) {
	key := generateRsaKey(t)

	_, err := NewJwsRs256SignerWithChain(key, []*x509.Certificate{nil})

	if !errors.Is(err, refusal.ErrInvalidArgument) {
		t.Fatalf("got %v", err)
	}
}

func TestGo_theSignerCopiesItsChain(t *testing.T) {
	credential := loadFixture(t, "test-signing-key.p12")
	chain := append([]*x509.Certificate(nil), credential.CertificateChain...)
	signer := must(NewJwsRs256SignerWithChain(credential.PrivateKey, chain))
	chain[0] = nil

	if _, err := signer.SignCompact([]byte("payload")); err != nil {
		t.Fatal(err)
	}
}
