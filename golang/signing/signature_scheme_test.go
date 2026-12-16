package signing

import (
	"errors"
	"strings"
	"testing"

	"github.com/blagojsk/e-faktura/golang/internal/refusal"
)

// The two SignatureSchemes of JwsRs256Signer. With a software key both are plain crypto.Signer calls, so what this
// proves is that they agree; that the Windows provider wants the second can be proven only on Windows.

var schemePayload = []byte(`{"requestTimestamp":"2026-01-05T12:00:00"}`)

func TestSignatureScheme_bothSchemesGiveByteIdenticalTokens(t *testing.T) {
	credential := must(LoadPkcs12(keystoreBytes(t, "test-signing-key.p12"), fixturePassword()))

	digestInfo := must(must(NewJwsRs256SignerWithScheme(credential.PrivateKey, nil, DigestInfoRaw)).
		SignCompact(schemePayload))
	sha256WithRsa := must(must(NewJwsRs256SignerWithScheme(credential.PrivateKey, nil, Sha256WithRsa)).
		SignCompact(schemePayload))

	if sha256WithRsa != digestInfo {
		t.Fatal("the schemes give different tokens")
	}
	if !Verifies(sha256WithRsa, credential.CertificateChain[0]) {
		t.Fatal("does not verify")
	}
}

func TestSignatureScheme_theConstructorsWithoutASchemeKeepTheDigestInfoBehavior(t *testing.T) {
	credential := must(LoadPkcs12(keystoreBytes(t, "test-signing-key.p12"), fixturePassword()))

	explicit := must(must(NewJwsRs256SignerWithScheme(credential.PrivateKey, credential.CertificateChain,
		DigestInfoRaw)).SignCompact(schemePayload))

	withChain := must(must(NewJwsRs256SignerWithChain(credential.PrivateKey, credential.CertificateChain)).
		SignCompact(schemePayload))
	if withChain != explicit {
		t.Fatal("the chain constructor is not DigestInfoRaw")
	}
	keyOnly := must(must(NewJwsRs256Signer(credential.PrivateKey)).SignCompact(schemePayload))
	explicitKeyOnly := must(must(NewJwsRs256SignerWithScheme(credential.PrivateKey, nil, DigestInfoRaw)).
		SignCompact(schemePayload))
	if keyOnly != explicitKeyOnly {
		t.Fatal("the key-only constructor is not DigestInfoRaw")
	}
}

func TestSignatureScheme_theSha256WithRsaSchemeStillWritesX5cWhenAChainIsGiven(t *testing.T) {
	credential := must(LoadPkcs12(keystoreBytes(t, "test-signing-key.p12"), fixturePassword()))

	jws := must(must(NewJwsRs256SignerWithScheme(credential.PrivateKey, credential.CertificateChain,
		Sha256WithRsa)).SignCompact(schemePayload))

	header := string(decodePart(t, strings.Split(jws, ".")[0]))
	if !strings.HasPrefix(header, `{"alg":"RS256","typ":"JWT","x5c":[`) {
		t.Fatalf("header %s", header)
	}
}

// Java refuses a null scheme with a NullPointerException naming "scheme"; Go has no null enum, so the refusal is of
// a value that is neither scheme.
func TestSignatureScheme_aNullSchemeIsRefused(t *testing.T) {
	credential := must(LoadPkcs12(keystoreBytes(t, "test-signing-key.p12"), fixturePassword()))

	for _, scheme := range []SignatureScheme{-1, 2, 99} {
		_, err := NewJwsRs256SignerWithScheme(credential.PrivateKey, nil, scheme)

		if !errors.Is(err, refusal.ErrInvalidArgument) {
			t.Fatalf("scheme %d: got %v", scheme, err)
		}
		if !strings.Contains(err.Error(), "scheme") {
			t.Fatalf("scheme %d: message %q", scheme, err.Error())
		}
	}
}

func TestGo_theSchemesAreNamedAsTheJavaEnumNamesThem(t *testing.T) {
	names := map[SignatureScheme]string{
		DigestInfoRaw:       "DIGEST_INFO_RAW",
		Sha256WithRsa:       "SHA256_WITH_RSA",
		SignatureScheme(42): "UNKNOWN",
	}
	for scheme, want := range names {
		if got := scheme.String(); got != want {
			t.Errorf("%d: %s, want %s", int(scheme), got, want)
		}
	}
	if DigestInfoRaw != 0 {
		t.Fatal("DigestInfoRaw is the zero value, so a signer built without a scheme has it")
	}
}
