package signing

import (
	"crypto/rsa"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// One process, many organizations: each has its own qualified certificate, and a signer built for one must never
// sign with another's key. Nothing in JwsRs256Signer is shared or global, and these tests exist to keep it that
// way: a cache, a lazily-initialized default key or a package-level variable introduced later would fail here
// rather than in production, where the symptom is an invoice signed by the wrong taxpayer.

var perOrganizationPayload = []byte(`{"invoiceNumber":"INV-1"}`)

func publicKeyOf(credential SigningCredential) *rsa.PublicKey {
	return credential.CertificateChain[0].PublicKey.(*rsa.PublicKey)
}

func TestPerOrganizationSigner_twoSignersFromTwoKeystoresEachSignWithTheirOwnKey(t *testing.T) {
	first := loadFixture(t, "test-signing-key.p12")
	second := loadFixture(t, "test-signing-key-2.p12")

	firstSigner := must(NewJwsRs256SignerWithChain(first.PrivateKey, first.CertificateChain))
	secondSigner := must(NewJwsRs256SignerWithChain(second.PrivateKey, second.CertificateChain))

	firstJws := must(firstSigner.SignCompact(perOrganizationPayload))
	secondJws := must(secondSigner.SignCompact(perOrganizationPayload))

	if firstJws == secondJws {
		t.Fatal("two organizations produced the same token")
	}
	if !verifiesIndependently(strings.Split(firstJws, "."), publicKeyOf(first)) {
		t.Fatal("first does not verify under first")
	}
	if !verifiesIndependently(strings.Split(secondJws, "."), publicKeyOf(second)) {
		t.Fatal("second does not verify under second")
	}
	if verifiesIndependently(strings.Split(firstJws, "."), publicKeyOf(second)) {
		t.Fatal("first verifies under second")
	}
	if verifiesIndependently(strings.Split(secondJws, "."), publicKeyOf(first)) {
		t.Fatal("second verifies under first")
	}
}

func TestPerOrganizationSigner_buildingAnotherSignerDoesNotDisturbAnExistingOne(t *testing.T) {
	first := loadFixture(t, "test-signing-key.p12")
	second := loadFixture(t, "test-signing-key-2.p12")
	firstSigner := must(NewJwsRs256SignerWithChain(first.PrivateKey, first.CertificateChain))

	before := must(firstSigner.SignCompact(perOrganizationPayload))
	must(must(NewJwsRs256SignerWithChain(second.PrivateKey, second.CertificateChain)).SignCompact(perOrganizationPayload))
	must(must(NewJwsRs256Signer(second.PrivateKey)).SignCompact(perOrganizationPayload))
	after := must(firstSigner.SignCompact(perOrganizationPayload))

	// RS256 is RSASSA-PKCS1-v1_5: deterministic, so the same signer over the same payload must produce the
	// identical token. Any drift here is shared state, not randomness.
	if after != before {
		t.Fatal("the first signer's token drifted")
	}
	if !verifiesIndependently(strings.Split(after, "."), publicKeyOf(first)) {
		t.Fatal("does not verify")
	}
}

// Java's reflection over the static fields of JwsRs256Signer becomes a parse of signer.go: it declares no
// package-level variable (constants are fine, a string constant being the immutable DigestInfo prefix).
func TestPerOrganizationSigner_theSignerHoldsNoMutableStaticState(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "signer.go", nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			for _, name := range spec.(*ast.ValueSpec).Names {
				t.Errorf("signer.go declares the package-level variable %s: per-organization signers must not "+
					"share state", name.Name)
			}
		}
	}
}
