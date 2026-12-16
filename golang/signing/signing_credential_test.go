package signing

import (
	"crypto/x509"
	"errors"
	"testing"

	"github.com/blagojsk/e-faktura/golang/internal/refusal"
)

func TestSigningCredential_carriesTheKeyAndChainItWasBuiltFrom(t *testing.T) {
	fixture := loadFixture(t, "test-signing-key.p12")

	credential := must(NewSigningCredential(fixture.PrivateKey, fixture.CertificateChain))

	if credential.PrivateKey != fixture.PrivateKey {
		t.Fatal("another private key")
	}
	if len(credential.CertificateChain) != len(fixture.CertificateChain) {
		t.Fatalf("chain of %d, want %d", len(credential.CertificateChain), len(fixture.CertificateChain))
	}
	for i, certificate := range fixture.CertificateChain {
		if credential.CertificateChain[i] != certificate {
			t.Fatalf("another certificate at %d", i)
		}
	}
}

// Java's NullPointerException for a null key is ErrInvalidArgument here.
func TestSigningCredential_rejectsANullPrivateKey(t *testing.T) {
	_, err := NewSigningCredential(nil, nil)

	if !errors.Is(err, refusal.ErrInvalidArgument) {
		t.Fatalf("got %v", err)
	}
}

// Java hands back an immutable list that cannot be cleared; Go has no immutable slice, so what is kept is the
// copy: the caller's slice, changed after construction, does not change the credential's chain.
func TestSigningCredential_certificateChainIsDefensivelyCopied(t *testing.T) {
	fixture := loadFixture(t, "test-signing-key.p12")
	source := append([]*x509.Certificate(nil), fixture.CertificateChain...)
	credential := must(NewSigningCredential(fixture.PrivateKey, source))

	clear(source)

	if len(credential.CertificateChain) != len(fixture.CertificateChain) || credential.CertificateChain[0] == nil {
		t.Fatal("the credential's chain follows the caller's slice")
	}
}

func TestGo_aCredentialMayHoldNoChain(t *testing.T) {
	fixture := loadFixture(t, "test-signing-key.p12")

	credential := must(NewSigningCredential(fixture.PrivateKey, nil))

	if len(credential.CertificateChain) != 0 {
		t.Fatalf("chain of %d", len(credential.CertificateChain))
	}
}
