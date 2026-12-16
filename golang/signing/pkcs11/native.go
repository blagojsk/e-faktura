package pkcs11

import (
	"runtime"
	"unsafe"

	"github.com/blagojsk/e-faktura/golang/internal/cryptoki"
)

// caller calls a C function of the module by its address with arguments that fit in a register, and returns
// its raw return register. On Windows it is syscall.SyscallN, elsewhere purego.SyscallN.
type caller func(fn uintptr, args ...uintptr) uintptr

// arena hands out the addresses of Go buffers a module reads or writes during one operation, and keeps them
// pinned until free: a structure handed to C may hold the address of another buffer, which the garbage collector
// must neither move nor free while the module can reach it.
type arena interface {
	// ptr is the address of b's first byte, or 0 (a null pointer) for an empty b.
	ptr(b []byte) uintptr
	free()
}

// pinnedArena is the arena of a real module: runtime.Pinner, so a buffer referenced only from another buffer is
// still pinned.
type pinnedArena struct {
	pinner runtime.Pinner
}

func newPinnedArena() arena { return &pinnedArena{} }

func (a *pinnedArena) ptr(b []byte) uintptr {
	if len(b) == 0 {
		return 0
	}
	a.pinner.Pin(&b[0])
	return uintptr(unsafe.Pointer(&b[0]))
}

func (a *pinnedArena) free() { a.pinner.Unpin() }

// native is one loaded and initialized PKCS#11 module: its function list, the layout of its structures, and the
// way to call it. Every method marshals Go values into the module's layout, calls one or a few functions, and
// unmarshals the answer; the token logic above it never sees an address.
type native struct {
	layout   cryptoki.Layout
	fns      []uintptr
	call     caller
	newArena func() arena
	path     string
}

// ckError is a PKCS#11 function that answered something other than CKR_OK.
type ckError struct {
	function string
	rv       uint64
}

func (e *ckError) Error() string { return e.function + " failed: " + cryptoki.ReturnValueName(e.rv) }

func check(function string, rv uint64) error {
	if rv == cryptoki.CKR_OK {
		return nil
	}
	return &ckError{function: function, rv: rv}
}

// returnValue is the CK_RV err carries, when it carries one.
func returnValue(err error) (uint64, bool) {
	if e, ok := err.(*ckError); ok {
		return e.rv, true
	}
	return 0, false
}

func (n *native) invoke(function int, args ...uintptr) uint64 {
	return n.layout.Result(n.call(n.fns[function], args...))
}

// maxAttribute bounds the length a module may claim for one attribute value: a certificate or a modulus is a few
// kilobytes, and a module that claims more is not trusted with an allocation of that size.
const maxAttribute = 1 << 20

// maxObjects bounds how many objects one search reads, so a module that never ends a search cannot loop here.
const maxObjects = 10_000

func (n *native) initialize() error {
	a := n.newArena()
	defer a.free()
	rv := n.invoke(cryptoki.FnInitialize, a.ptr(n.layout.InitializeArgs(cryptoki.CKF_OS_LOCKING_OK)))
	if rv == cryptoki.CKR_CRYPTOKI_ALREADY_INITIALIZED {
		// Another part of this process initialized the module first; it is the same module.
		return nil
	}
	return check("C_Initialize", rv)
}

// slotList is the IDs of the slots, of those holding a token when tokenPresent.
func (n *native) slotList(tokenPresent bool) ([]uint64, error) {
	a := n.newArena()
	defer a.free()
	present := uintptr(0)
	if tokenPresent {
		present = 1
	}
	count := make([]byte, n.layout.ULong)
	if err := check("C_GetSlotList", n.invoke(cryptoki.FnGetSlotList, present, 0, a.ptr(count))); err != nil {
		return nil, err
	}
	// A slot can appear between the two calls; the module then answers CKR_BUFFER_TOO_SMALL with the new count.
	for range 3 {
		size := n.layout.ULongAt(count)
		if size == 0 {
			return nil, nil
		}
		if size > maxObjects {
			return nil, &ckError{function: "C_GetSlotList", rv: cryptoki.CKR_GENERAL_ERROR}
		}
		list := make([]byte, int(size)*n.layout.ULong)
		rv := n.invoke(cryptoki.FnGetSlotList, present, a.ptr(list), a.ptr(count))
		if rv == cryptoki.CKR_BUFFER_TOO_SMALL {
			continue
		}
		if err := check("C_GetSlotList", rv); err != nil {
			return nil, err
		}
		return n.ulongs(list, min(n.layout.ULongAt(count), size)), nil
	}
	return nil, &ckError{function: "C_GetSlotList", rv: cryptoki.CKR_BUFFER_TOO_SMALL}
}

func (n *native) ulongs(raw []byte, count uint64) []uint64 {
	out := make([]uint64, count)
	for i := range out {
		out[i] = n.layout.ULongAt(raw[i*n.layout.ULong:])
	}
	return out
}

func (n *native) tokenInfo(slot uint64) (cryptoki.TokenInfo, error) {
	a := n.newArena()
	defer a.free()
	info := make([]byte, n.layout.TokenInfoSize())
	if err := check("C_GetTokenInfo", n.invoke(cryptoki.FnGetTokenInfo, uintptr(slot), a.ptr(info))); err != nil {
		return cryptoki.TokenInfo{}, err
	}
	return n.layout.ReadTokenInfo(info), nil
}

// openSession opens a read-only serial session: signing needs no more.
func (n *native) openSession(slot uint64) (uint64, error) {
	a := n.newArena()
	defer a.free()
	handle := make([]byte, n.layout.ULong)
	rv := n.invoke(cryptoki.FnOpenSession, uintptr(slot), cryptoki.CKF_SERIAL_SESSION, 0, 0, a.ptr(handle))
	if err := check("C_OpenSession", rv); err != nil {
		return 0, err
	}
	return n.layout.ULongAt(handle), nil
}

func (n *native) closeSession(session uint64) error {
	return check("C_CloseSession", n.invoke(cryptoki.FnCloseSession, uintptr(session)))
}

// login logs userType in with pin; a nil pin is a null pointer, which a token with a protected authentication
// path (a PIN pad, or middleware that asks for the PIN itself) takes as "ask the person".
func (n *native) login(session, userType uint64, pin []byte) error {
	a := n.newArena()
	defer a.free()
	var copied []byte
	if pin != nil {
		// The module reads the PIN from a buffer of this package's, cleared as soon as the call returns.
		copied = append(make([]byte, 0, len(pin)), pin...)
		defer clear(copied)
	}
	return check("C_Login", n.invoke(cryptoki.FnLogin, uintptr(session), uintptr(userType), a.ptr(copied),
		uintptr(len(copied))))
}

// findObjects is the handles of the objects matching template.
func (n *native) findObjects(session uint64, template []cryptoki.Attribute) ([]uint64, error) {
	a := n.newArena()
	defer a.free()
	raw := n.layout.Attributes(template, a.ptr)
	rv := n.invoke(cryptoki.FnFindObjectsInit, uintptr(session), a.ptr(raw), uintptr(len(template)))
	if err := check("C_FindObjectsInit", rv); err != nil {
		return nil, err
	}
	const page = 16
	var found []uint64
	var err error
	for len(found) < maxObjects {
		handles := make([]byte, page*n.layout.ULong)
		count := make([]byte, n.layout.ULong)
		rv := n.invoke(cryptoki.FnFindObjects, uintptr(session), a.ptr(handles), page, a.ptr(count))
		if err = check("C_FindObjects", rv); err != nil {
			break
		}
		got := min(n.layout.ULongAt(count), page)
		found = append(found, n.ulongs(handles, got)...)
		if got < page {
			break
		}
	}
	final := check("C_FindObjectsFinal", n.invoke(cryptoki.FnFindObjectsFinal, uintptr(session)))
	if err == nil {
		err = final
	}
	if err != nil {
		return nil, err
	}
	return found, nil
}

// attributes reads the values of the given attribute types of an object. A type the object does not have, or
// keeps secret, is absent from the answer: the module answers CKR_ATTRIBUTE_TYPE_INVALID or
// CKR_ATTRIBUTE_SENSITIVE and still fills in the others.
func (n *native) attributes(session, object uint64, types ...uint64) (map[uint64][]byte, error) {
	a := n.newArena()
	defer a.free()
	query := make([]cryptoki.Attribute, len(types))
	for i, t := range types {
		query[i] = cryptoki.Attribute{Type: t}
	}
	raw := n.layout.Attributes(query, a.ptr)
	if err := n.getAttributes(session, object, a, raw, len(query)); err != nil {
		return nil, err
	}
	values := map[uint64][]byte{}
	var fetch []cryptoki.Attribute
	for _, attribute := range n.layout.ReadAttributes(raw, len(query)) {
		switch {
		case attribute.Length == n.layout.Unavailable():
		case attribute.Length > maxAttribute:
			return nil, &ckError{function: "C_GetAttributeValue", rv: cryptoki.CKR_GENERAL_ERROR}
		case attribute.Length == 0:
			values[attribute.Type] = []byte{}
		default:
			fetch = append(fetch, cryptoki.Attribute{Type: attribute.Type, Value: make([]byte, attribute.Length)})
		}
	}
	if len(fetch) == 0 {
		return values, nil
	}
	raw = n.layout.Attributes(fetch, a.ptr)
	if err := n.getAttributes(session, object, a, raw, len(fetch)); err != nil {
		return nil, err
	}
	for i, attribute := range n.layout.ReadAttributes(raw, len(fetch)) {
		if attribute.Length <= uint64(len(fetch[i].Value)) {
			values[attribute.Type] = fetch[i].Value[:attribute.Length]
		}
	}
	return values, nil
}

func (n *native) getAttributes(session, object uint64, a arena, raw []byte, count int) error {
	rv := n.invoke(cryptoki.FnGetAttributeValue, uintptr(session), uintptr(object), a.ptr(raw), uintptr(count))
	switch rv {
	// CKR_BUFFER_TOO_SMALL on the second pass: a value grew since the first, and the module marked it
	// unavailable; it is left out like the others.
	case cryptoki.CKR_OK, cryptoki.CKR_ATTRIBUTE_TYPE_INVALID, cryptoki.CKR_ATTRIBUTE_SENSITIVE,
		cryptoki.CKR_BUFFER_TOO_SMALL:
		return nil
	}
	return check("C_GetAttributeValue", rv)
}

// signInit starts a CKM_RSA_PKCS signature with key: raw PKCS#1 v1.5 over what C_Sign is given, which is the
// DER DigestInfo.
func (n *native) signInit(session, key uint64) error {
	a := n.newArena()
	defer a.free()
	mechanism := n.layout.Mechanism(cryptoki.CKM_RSA_PKCS)
	return check("C_SignInit", n.invoke(cryptoki.FnSignInit, uintptr(session), a.ptr(mechanism), uintptr(key)))
}

// sign is the single C_Sign of the operation signInit started, into a buffer of the modulus's length: never a
// length query first, because a token that asks the person for a PIN per signature asks on every C_Sign.
func (n *native) sign(session uint64, data []byte, signatureLength int) ([]byte, error) {
	a := n.newArena()
	defer a.free()
	signature := make([]byte, signatureLength)
	length := make([]byte, n.layout.ULong)
	n.layout.PutULong(length, uint64(signatureLength))
	rv := n.invoke(cryptoki.FnSign, uintptr(session), a.ptr(data), uintptr(len(data)), a.ptr(signature),
		a.ptr(length))
	if err := check("C_Sign", rv); err != nil {
		return nil, err
	}
	return signature[:min(n.layout.ULongAt(length), uint64(signatureLength))], nil
}
