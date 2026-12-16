//go:build (linux || darwin || freebsd) && (amd64 || arm64)

package pkcs11

// Loading a module on Linux, macOS and FreeBSD without cgo: purego opens the shared library with the system's
// dlopen and calls its functions with the C calling convention. Excluded from the coverage floor with
// cmodule.go; the SoftHSM test drives it.

import (
	"github.com/ebitengine/purego"

	"github.com/blagojsk/e-faktura/golang/internal/cryptoki"
)

func loadNative(path string) (*native, error) {
	handle, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, err
	}
	getFunctionList, err := purego.Dlsym(handle, "C_GetFunctionList")
	if err != nil {
		return nil, err
	}
	return functionList(cryptoki.Unix64, path, getFunctionList, unixCall)
}

func unixCall(fn uintptr, args ...uintptr) uintptr {
	r, _, _ := purego.SyscallN(fn, args...)
	return r
}
