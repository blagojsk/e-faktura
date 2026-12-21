package pkcs12

import (
	"bytes"
	"crypto/cipher"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the keystores this package builds in testdata/keystores")

func TestBuiltKeystoresAreRewrittenOnUpdate(t *testing.T) {
	if !*update {
		t.Skip("run with -update to rewrite the keystores this package builds")
	}
	write := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join("..", "..", "..", "testdata", "keystores", name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("no-mac-wrong-password-unpads.p12", noMacStoreWhoseWrongPasswordUnpads(t))
	write("mac-contents-decrypt-to-garbage.p12", macStoreWhoseContentsDecryptToGarbage(t))
}

// The certificate's key is drawn at random until the wrong password "another" unpads the encrypted contents, which
// happens one time in 256; a rerun writes a different store with the same property.
func noMacStoreWhoseWrongPasswordUnpads(t *testing.T) []byte {
	t.Helper()
	right := newPBES2(t, oidAES256CBC, oidHmacWithSHA256, password)
	wrong := newPBES2(t, oidAES256CBC, oidHmacWithSHA256, []byte("another"))
	for range 100000 {
		bag := certBagOf(t, newCertificate(t, "No MAC Test", newKey(t), nil, nil), "no-mac-certificate", nil)
		sealed := right.seal(mm(t, []safeBag{bag}))
		plain := make([]byte, len(sealed))
		cipher.NewCBCDecrypter(wrong.block, wrong.iv).CryptBlocks(plain, sealed)
		n := int(plain[len(plain)-1])
		if n < 1 || n > len(plain) || !bytes.Equal(plain[len(plain)-n:], bytes.Repeat([]byte{byte(n)}, n)) {
			continue
		}
		return unprotectedPfx(t, encryptedContents(t, right, sealed))
	}
	t.Fatal("no store whose wrong password unpads")
	return nil
}

func macStoreWhoseContentsDecryptToGarbage(t *testing.T) []byte {
	t.Helper()
	right := newPBES2(t, oidAES256CBC, oidHmacWithSHA256, password)
	return protectedPfx(t, password, encryptedContents(t, right, right.seal([]byte{5})))
}

func encryptedContents(t *testing.T, c testCipher, sealed []byte) contentInfo {
	t.Helper()
	ed := encryptedData{Version: 0, EncryptedContentInfo: encryptedContentInfo{ContentType: oidData,
		ContentEncryptionAlgorithm: c.alg, EncryptedContent: sealed}}
	return contentInfo{ContentType: oidEncryptedData, Content: ctx0(mm(t, ed))}
}
