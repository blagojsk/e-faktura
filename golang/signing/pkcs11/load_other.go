//go:build !((linux || darwin || freebsd || windows) && (amd64 || arm64))

package pkcs11

import "github.com/blagojsk/e-faktura/golang/internal/refusal"

// loadNative refuses on a platform whose C calling convention or PKCS#11 layout this package has not been built
// for: 32-bit Windows (whose modules are cdecl, which syscall does not call) and anything but amd64 and arm64.
func loadNative(string) (*native, error) {
	return nil, refusal.Unsupported("PKCS#11 tokens are supported on 64-bit Windows, Linux, macOS and FreeBSD " +
		"(amd64, arm64) only")
}
