//go:build windows

package signing

// The Windows certificate store through CryptoAPI and CNG, with the standard library's syscall package. This file
// is excluded from the coverage floor: it needs a certificate with a private key in the current user's store,
// which no CI runner has, and it has not been run against a token. The Java counterpart (SunMSCAPI) was run on a
// Makedonski Telekom qualified certificate on 2026-10-28; this one is untried.

import (
	"crypto"
	"crypto/rsa"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

const (
	certKeyProvInfoPropID         = 2
	cryptAcquireOnlyNCryptKeyFlag = 0x00040000
	certNCryptKeySpec             = 0xFFFFFFFF
	bcryptPadPKCS1                = 0x00000002
)

type bcryptPKCS1PaddingInfo struct {
	algID *uint16
}

var (
	crypt32Once, ncryptOnce sync.Once
	crypt32DLL, ncryptDLL   *syscall.DLL
	crypt32Err, ncryptErr   error
)

// systemDLL loads a DLL from the System32 directory by its full path, never by a search that could find a
// planted copy first.
func systemDLL(name string) (*syscall.DLL, error) {
	root := os.Getenv("SystemRoot")
	if root == "" {
		return nil, errors.New("SystemRoot is not set")
	}
	return syscall.LoadDLL(filepath.Join(root, "System32", name))
}

func crypt32Proc(name string) (*syscall.Proc, error) {
	crypt32Once.Do(func() { crypt32DLL, crypt32Err = systemDLL("crypt32.dll") })
	if crypt32Err != nil {
		return nil, crypt32Err
	}
	return crypt32DLL.FindProc(name)
}

func ncryptProc(name string) (*syscall.Proc, error) {
	ncryptOnce.Do(func() { ncryptDLL, ncryptErr = systemDLL("ncrypt.dll") })
	if ncryptErr != nil {
		return nil, ncryptErr
	}
	return ncryptDLL.FindProc(name)
}

func openWindowsStore() ([]storeEntry, func(), error) {
	name, _ := syscall.UTF16PtrFromString("MY")
	store, err := syscall.CertOpenSystemStore(0, name)
	if err != nil {
		return nil, nil, &SigningError{Message: "Could not open the Windows certificate store: " + err.Error(),
			Cause: err}
	}
	var entries []storeEntry
	var contexts []*syscall.CertContext
	closeStore := func() {
		for _, ctx := range contexts {
			_ = syscall.CertFreeCertificateContext(ctx)
		}
		_ = syscall.CertCloseStore(store, 0)
	}
	var ctx *syscall.CertContext
	for {
		ctx, err = syscall.CertEnumCertificatesInStore(store, ctx)
		if err != nil || ctx == nil {
			break
		}
		encoded := unsafe.Slice(ctx.EncodedCert, ctx.Length)
		cert, parseErr := x509.ParseCertificate(append([]byte(nil), encoded...))
		if parseErr != nil {
			continue
		}
		kept := duplicate(ctx)
		contexts = append(contexts, kept)
		entries = append(entries, storeEntry{alias: cert.Subject.String(), cert: cert, isKey: hasPrivateKey(kept),
			chain: chainOf(kept, cert), key: func() (crypto.Signer, error) { return newCNGKey(kept, cert) }})
	}
	return entries, closeStore, nil
}

func hasPrivateKey(ctx *syscall.CertContext) bool {
	proc, err := crypt32Proc("CertGetCertificateContextProperty")
	if err != nil {
		return false
	}
	var size uint32
	ok, _, _ := proc.Call(uintptr(unsafe.Pointer(ctx)), certKeyProvInfoPropID, 0, uintptr(unsafe.Pointer(&size)))
	return ok != 0
}

// chainOf is the chain Windows builds for the certificate, leaf first, as SunMSCAPI returns it; the leaf alone
// when Windows builds none.
func chainOf(ctx *syscall.CertContext, leaf *x509.Certificate) []*x509.Certificate {
	para := syscall.CertChainPara{}
	para.Size = uint32(unsafe.Sizeof(para))
	var chainCtx *syscall.CertChainContext
	if err := syscall.CertGetCertificateChain(0, ctx, nil, ctx.Store, &para, 0, 0, &chainCtx); err != nil {
		return []*x509.Certificate{leaf}
	}
	defer syscall.CertFreeCertificateChain(chainCtx)
	if chainCtx.ChainCount == 0 {
		return []*x509.Certificate{leaf}
	}
	simple := unsafe.Slice(chainCtx.Chains, chainCtx.ChainCount)[0]
	var chain []*x509.Certificate
	for _, element := range unsafe.Slice(simple.Elements, simple.NumElements) {
		raw := unsafe.Slice(element.CertContext.EncodedCert, element.CertContext.Length)
		cert, err := x509.ParseCertificate(append([]byte(nil), raw...))
		if err != nil {
			return []*x509.Certificate{leaf}
		}
		chain = append(chain, cert)
	}
	if len(chain) == 0 {
		return []*x509.Certificate{leaf}
	}
	return chain
}

// cngKey signs inside the key storage provider: the key never leaves it, and the provider asks for the PIN.
type cngKey struct {
	ctx    *syscall.CertContext
	public *rsa.PublicKey
}

func newCNGKey(ctx *syscall.CertContext, cert *x509.Certificate) (crypto.Signer, error) {
	public, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("the certificate's key is %T, not RSA", cert.PublicKey)
	}
	key := &cngKey{ctx: duplicate(ctx), public: public}
	runtime.AddCleanup(key, func(c *syscall.CertContext) { _ = syscall.CertFreeCertificateContext(c) }, key.ctx)
	return key, nil
}

func (k *cngKey) Public() crypto.PublicKey { return k.public }

// Sign signs digest with PKCS#1 v1.5 padding: a SHA-256 hash under crypto.SHA256, which the provider wraps in
// its DigestInfo, or with crypto.Hash(0) a DigestInfo the caller made, signed as it is.
func (k *cngKey) Sign(_ io.Reader, digest []byte, opts crypto.SignerOpts) ([]byte, error) {
	var padding bcryptPKCS1PaddingInfo
	switch opts.HashFunc() {
	case crypto.SHA256:
		padding.algID, _ = syscall.UTF16PtrFromString("SHA256")
	case crypto.Hash(0):
	default:
		return nil, fmt.Errorf("hash %v is not supported", opts.HashFunc())
	}
	acquire, err := crypt32Proc("CryptAcquireCertificatePrivateKey")
	if err != nil {
		return nil, err
	}
	signHash, err := ncryptProc("NCryptSignHash")
	if err != nil {
		return nil, err
	}
	freeObject, err := ncryptProc("NCryptFreeObject")
	if err != nil {
		return nil, err
	}
	var handle uintptr
	var keySpec uint32
	var callerFrees int32
	ok, _, callErr := acquire.Call(uintptr(unsafe.Pointer(k.ctx)), cryptAcquireOnlyNCryptKeyFlag, 0,
		uintptr(unsafe.Pointer(&handle)), uintptr(unsafe.Pointer(&keySpec)), uintptr(unsafe.Pointer(&callerFrees)))
	if ok == 0 {
		return nil, fmt.Errorf("CryptAcquireCertificatePrivateKey: %w", callErr)
	}
	if callerFrees != 0 && keySpec == certNCryptKeySpec {
		defer func() { _, _, _ = freeObject.Call(handle) }()
	}
	signature := make([]byte, k.public.Size())
	var written uint32
	status, _, _ := signHash.Call(handle, uintptr(unsafe.Pointer(&padding)), uintptr(unsafe.Pointer(&digest[0])),
		uintptr(len(digest)), uintptr(unsafe.Pointer(&signature[0])), uintptr(len(signature)),
		uintptr(unsafe.Pointer(&written)), bcryptPadPKCS1)
	runtime.KeepAlive(padding.algID)
	runtime.KeepAlive(digest)
	if status != 0 {
		return nil, fmt.Errorf("NCryptSignHash failed with status 0x%08x", uint32(status))
	}
	return signature[:written], nil
}

// duplicate is CertDuplicateCertificateContext, which the syscall package does not declare: a reference the
// enumeration does not free.
func duplicate(ctx *syscall.CertContext) *syscall.CertContext {
	proc, err := crypt32Proc("CertDuplicateCertificateContext")
	if err != nil {
		return ctx
	}
	dup, _, _ := proc.Call(uintptr(unsafe.Pointer(ctx)))
	// The pointer comes from crypt32, not from the Go heap, so reading it through a uintptr is sound.
	return *(**syscall.CertContext)(unsafe.Pointer(&dup))
}
