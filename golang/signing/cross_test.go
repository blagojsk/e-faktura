package signing

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// update rewrites go-signed.jws: go test ./signing -run CrossFixtures -update. The Java suite's
// SharedFixturesTest verifies it, and writes java-signed.jws, which the tests below verify.
var update = flag.Bool("update", false, "rewrite the Go-signed cross fixture")

func testdata(parts ...string) string {
	return filepath.Join(append([]string{"..", "..", "testdata"}, parts...)...)
}

func readText(t *testing.T, parts ...string) string {
	t.Helper()
	data, err := os.ReadFile(testdata(parts...))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimRight(string(data), " \t\r\n")
}

// crossPayload is the signed payload of both tokens: the golden ordinary invoice, as the serializer writes it.
func crossPayload(t *testing.T) []byte {
	return []byte(readText(t, "golden", "invoice-ordinary.json"))
}

func TestCrossFixturesGoSignedTokenIsCurrent(t *testing.T) {
	credential := loadFixture(t, "test-signing-key.p12")
	signer, err := NewJwsRs256Signer(credential.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	signed, err := signer.SignCompact(crossPayload(t))
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.MkdirAll(testdata("cross"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(testdata("cross", "go-signed.jws"), []byte(signed+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := readText(t, "cross", "go-signed.jws"); got != signed {
		t.Fatalf("go-signed.jws is stale: rerun with -update")
	}
}

func TestCrossFixturesJavaSignedTokenVerifiesHereAndIsTheTokenThisLibrarySigns(t *testing.T) {
	credential := loadFixture(t, "test-signing-key.p12")
	javaSigned := readText(t, "cross", "java-signed.jws")

	if !Verifies(javaSigned, credential.CertificateChain[0]) {
		t.Fatal("the Java-signed token does not verify under the fixture's certificate")
	}
	payload, err := Payload(javaSigned)
	if err != nil || string(payload) != string(crossPayload(t)) {
		t.Fatalf("the Java-signed payload is not the golden invoice: %v", err)
	}
	signer, _ := NewJwsRs256Signer(credential.PrivateKey)
	signed, _ := signer.SignCompact(crossPayload(t))
	if signed != javaSigned {
		t.Fatal("RS256 is deterministic: the Go token over the same payload with the same key must be Java's")
	}
	other := loadFixture(t, "test-signing-key-2.p12")
	if Verifies(javaSigned, other.CertificateChain[0]) {
		t.Fatal("the Java-signed token verifies under another organization's certificate")
	}
}

func loadFixture(t *testing.T, name string) SigningCredential {
	t.Helper()
	credential, err := LoadPkcs12File(testdata("keystores", name), []byte("changeit"))
	if err != nil {
		t.Fatal(err)
	}
	return credential
}
