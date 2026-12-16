//go:build windows && (amd64 || arm64)

package pkcs11

// Loading a module on Windows with the standard library: the DLL by its absolute path (Open refuses any other, so
// no search order applies to the module itself), and its functions through syscall.SyscallN, whose convention is
// the one 64-bit Windows has. Excluded from the coverage floor with cmodule.go: no CI runner has a token module.

import (
	"syscall"

	"github.com/blagojsk/e-faktura/golang/internal/cryptoki"
)

func loadNative(path string) (*native, error) {
	dll, err := syscall.LoadDLL(path)
	if err != nil {
		return nil, err
	}
	getFunctionList, err := dll.FindProc("C_GetFunctionList")
	if err != nil {
		return nil, err
	}
	return functionList(cryptoki.Windows64, path, getFunctionList.Addr(), windowsCall)
}

func windowsCall(fn uintptr, args ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(fn, args...)
	return r
}
