package pkcs12

import (
	"bytes"
	"crypto/rsa"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

var password = []byte("changeit")

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "keystores", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestDecodesTheJdkKeystoreWithItsAliasKeyAndChain(t *testing.T) {
	store, err := Decode(fixture(t, "test-signing-key.p12"), password)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Aliases(); len(got) != 1 || got[0] != "ujp-test" {
		t.Fatalf("aliases %v", got)
	}
	entry := store.Entry("UJP-TEST")
	if entry == nil || entry.Kind != PrivateKeyEntry || !entry.IsKeyEntry() {
		t.Fatalf("entry %+v", entry)
	}
	if len(entry.Chain) != 1 || entry.Certificate() == nil {
		t.Fatalf("chain %d", len(entry.Chain))
	}
	key, ok, err := entry.PrivateKey(password)
	if err != nil || !ok {
		t.Fatalf("key: %v %v", ok, err)
	}
	if !key.Public().(*rsa.PublicKey).Equal(entry.Certificate().PublicKey) {
		t.Fatal("the key is not the certificate's")
	}
}

func TestAWrongPasswordFailsTheMac(t *testing.T) {
	_, err := Decode(fixture(t, "test-signing-key.p12"), []byte("wrong"))
	if !errors.Is(err, ErrIncorrectPassword) {
		t.Fatalf("got %v", err)
	}
}

func TestTruncatedAndForeignBytesAreFormatErrors(t *testing.T) {
	for name, data := range map[string][]byte{
		"truncated": fixture(t, "test-signing-key.p12")[:64],
		"not DER":   []byte("not a keystore"),
		"trailing":  append(fixture(t, "test-signing-key.p12"), 0),
	} {
		var formatErr *FormatError
		if _, err := Decode(data, password); !errors.As(err, &formatErr) {
			t.Errorf("%s: got %v", name, err)
		} else if formatErr.Error() == "" {
			t.Errorf("%s: empty message", name)
		}
	}
}

func TestTheLegacyExportDecodesToTheSameKeyAndCertificate(t *testing.T) {
	legacy, err := Decode(fixture(t, "legacy-3des-rc2-sha1.p12"), password)
	if err != nil {
		t.Fatal(err)
	}
	modern, err := Decode(fixture(t, "test-signing-key.p12"), password)
	if err != nil {
		t.Fatal(err)
	}
	a, _, err := legacy.Entry("ujp-test").PrivateKey(password)
	if err != nil {
		t.Fatal(err)
	}
	b, _, _ := modern.Entry("ujp-test").PrivateKey(password)
	if !a.(*rsa.PrivateKey).Equal(b) {
		t.Fatal("the legacy key differs")
	}
	if !legacy.Entry("ujp-test").Certificate().Equal(modern.Entry("ujp-test").Certificate()) {
		t.Fatal("the legacy certificate differs")
	}
	if _, err := Decode(fixture(t, "legacy-3des-rc2-sha1.p12"), []byte("wrong")); !errors.Is(err, ErrIncorrectPassword) {
		t.Fatalf("got %v", err)
	}
}

func TestAKeyUnderAnotherPasswordIsUnrecoverable(t *testing.T) {
	store, err := Decode(fixture(t, "key-under-different-password.p12"), password)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Entries[0].PrivateKey(password); !errors.Is(err, ErrUnrecoverableKey) {
		t.Fatalf("got %v", err)
	}
	if _, ok, err := store.Entries[0].PrivateKey([]byte("a-different-password")); err != nil || !ok {
		t.Fatalf("with its own password: %v %v", ok, err)
	}
}

func TestEntryKinds(t *testing.T) {
	cases := map[string]struct {
		aliases []string
		kind    EntryKind
	}{
		"two-key-entries.p12":  {[]string{"first", "second"}, PrivateKeyEntry},
		"secret-key-only.p12":  {[]string{"secret"}, SecretKeyEntry},
		"certificate-only.p12": {[]string{"just-a-certificate"}, CertificateEntry},
		"no-key-entry.p12":     {nil, 0},
	}
	for name, want := range cases {
		store, err := Decode(fixture(t, name), password)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := map[string]bool{}
		for _, e := range store.Entries {
			got[e.Alias] = true
			if e.Kind != want.kind {
				t.Errorf("%s: %s is kind %d", name, e.Alias, e.Kind)
			}
		}
		if len(got) != len(want.aliases) {
			t.Errorf("%s: aliases %v", name, store.Aliases())
		}
		for _, alias := range want.aliases {
			if !got[alias] {
				t.Errorf("%s: no %s in %v", name, alias, store.Aliases())
			}
		}
	}
	store, _ := Decode(fixture(t, "secret-key-only.p12"), password)
	if key, ok, err := store.Entries[0].PrivateKey(password); key != nil || ok || err != nil {
		t.Fatalf("a secret key reads as no private key: %v %v %v", key, ok, err)
	}
	store, _ = Decode(fixture(t, "certificate-only.p12"), password)
	if store.Entries[0].IsKeyEntry() || store.Entries[0].Certificate() == nil {
		t.Fatal("a certificate entry")
	}
	if key, ok, err := store.Entries[0].PrivateKey(password); key != nil || ok || err != nil {
		t.Fatal("a certificate entry has no key")
	}
	if store.Entry("nothing") != nil {
		t.Fatal("an unknown alias")
	}
}

func TestPiTableIsAPermutation(t *testing.T) {
	var seen [256]bool
	for _, b := range piTable {
		if seen[b] {
			t.Fatalf("0x%02x twice", b)
		}
		seen[b] = true
	}
}

// RFC 2268 section 5.
func TestRC2Vectors(t *testing.T) {
	vectors := []struct {
		key        string
		bits       int
		plain, enc string
	}{
		{"0000000000000000", 63, "0000000000000000", "ebb773f993278eff"},
		{"ffffffffffffffff", 64, "ffffffffffffffff", "278b27e42e2f0d49"},
		{"3000000000000000", 64, "1000000000000001", "30649edf9be7d2c2"},
		{"88", 64, "0000000000000000", "61a8a244adacccf0"},
		{"88bca90e90875a", 64, "0000000000000000", "6ccf4308974c267f"},
		{"88bca90e90875a7f0f79c384627bafb2", 64, "0000000000000000", "1a807d272bbe5db1"},
		{"88bca90e90875a7f0f79c384627bafb2", 128, "0000000000000000", "2269552ab0f85ca6"},
	}
	for _, v := range vectors {
		key, _ := hex.DecodeString(v.key)
		plain, _ := hex.DecodeString(v.plain)
		want, _ := hex.DecodeString(v.enc)
		c := newRC2(key, v.bits)
		got := make([]byte, 8)
		c.Encrypt(got, plain)
		if !bytes.Equal(got, want) {
			t.Errorf("encrypt %s/%d: %x, want %x", v.key, v.bits, got, want)
		}
		back := make([]byte, 8)
		c.Decrypt(back, want)
		if !bytes.Equal(back, plain) {
			t.Errorf("decrypt %s/%d: %x", v.key, v.bits, back)
		}
		if c.BlockSize() != 8 {
			t.Fatal("block size")
		}
	}
}

func TestBMPStrings(t *testing.T) {
	if b, _ := bmpPassword(nil); b != nil {
		t.Fatal("an empty password is no bytes")
	}
	b, _ := bmpPassword([]byte("aЖ"))
	if !bytes.Equal(b, []byte{0, 'a', 0x04, 0x16, 0, 0}) {
		t.Fatalf("%x", b)
	}
	if s, err := decodeBMPString([]byte{0, 'a', 0x04, 0x16, 0, 0}); err != nil || s != "aЖ" {
		t.Fatalf("%q %v", s, err)
	}
	if _, err := decodeBMPString([]byte{0}); err == nil {
		t.Fatal("odd length")
	}
}
