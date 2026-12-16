//go:build (linux || darwin || freebsd || windows) && (amd64 || arm64)

package pkcs11

// The call into C_GetFunctionList and the read of the function list from the module's own memory. With the two
// loaders, this is what the coverage floor excludes: it needs a real module, and the SoftHSM test drives it.

import (
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"github.com/blagojsk/e-faktura/golang/internal/cryptoki"
)

// functionList calls C_GetFunctionList at getFunctionList and reads the module's CK_FUNCTION_LIST up to C_Sign.
func functionList(layout cryptoki.Layout, path string, getFunctionList uintptr, call caller) (*native, error) {
	list := new(unsafe.Pointer)
	var pinner runtime.Pinner
	pinner.Pin(list)
	defer pinner.Unpin()
	rv := layout.Result(call(getFunctionList, uintptr(unsafe.Pointer(list))))
	if err := check("C_GetFunctionList", rv); err != nil {
		return nil, err
	}
	if *list == nil {
		return nil, errors.New("C_GetFunctionList returned no function list")
	}
	// The list is the module's static data, alive while the module is loaded, which is the life of the process.
	raw := unsafe.Slice((*byte)(*list), layout.FunctionListSize(cryptoki.Functions))
	major, minor, functions := layout.FunctionList(raw, cryptoki.Functions)
	if major < 2 {
		return nil, fmt.Errorf("the module implements PKCS#11 %d.%d; 2.x or later is needed", major, minor)
	}
	for _, f := range []int{cryptoki.FnInitialize, cryptoki.FnGetSlotList, cryptoki.FnGetTokenInfo,
		cryptoki.FnOpenSession, cryptoki.FnCloseSession, cryptoki.FnLogin, cryptoki.FnGetAttributeValue,
		cryptoki.FnFindObjectsInit, cryptoki.FnFindObjects, cryptoki.FnFindObjectsFinal, cryptoki.FnSignInit,
		cryptoki.FnSign} {
		if functions[f] == 0 {
			return nil, fmt.Errorf("the module's function list has no function at index %d", f)
		}
	}
	return &native{layout: layout, fns: functions, call: call, newArena: newPinnedArena, path: path}, nil
}
