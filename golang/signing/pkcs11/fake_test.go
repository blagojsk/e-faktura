package pkcs11

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"fmt"
	"sync"

	"github.com/blagojsk/e-faktura/golang/internal/cryptoki"
)

// A PKCS#11 module written in Go, behind the same caller and arena a real module is called through: the tests
// drive every line of native.go and token.go with it, in either platform's layout, without a token or cgo.
//
// It never turns an address back into a pointer. Its arena hands out made-up addresses and remembers which Go
// buffer each one names, and its functions read and write those buffers: so what a test checks is exactly the
// bytes a real module would have received.

type fakeMemory struct {
	mu      sync.Mutex
	next    uintptr
	buffers map[uintptr][]byte
}

func newFakeMemory() *fakeMemory {
	return &fakeMemory{next: 0x10000, buffers: map[uintptr][]byte{}}
}

type fakeArena struct {
	memory    *fakeMemory
	addresses []uintptr
}

func (m *fakeMemory) arena() arena { return &fakeArena{memory: m} }

func (a *fakeArena) ptr(b []byte) uintptr {
	if len(b) == 0 {
		return 0
	}
	m := a.memory
	m.mu.Lock()
	defer m.mu.Unlock()
	address := m.next
	m.next += uintptr(len(b)) + 0x1000
	m.buffers[address] = b
	a.addresses = append(a.addresses, address)
	return address
}

func (a *fakeArena) free() {
	m := a.memory
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, address := range a.addresses {
		delete(m.buffers, address)
	}
}

func (m *fakeMemory) at(address uintptr) []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.buffers[address]
	if !ok {
		panic(fmt.Sprintf("the module was handed address %#x, which no live arena gave out", address))
	}
	return b
}

func (m *fakeMemory) live() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.buffers)
}

type fakeObject struct {
	slot      uint64
	attrs     map[uint64][]byte
	key       *rsa.PrivateKey
	sensitive map[uint64]bool
}

type fakeToken struct {
	info     cryptoki.TokenInfo
	pin      string
	loggedIn bool
}

type fakeSession struct {
	slot        uint64
	found       []uint64
	finding     bool
	signKey     uint64
	signing     bool
	contextAuth bool
}

type fakeModule struct {
	layout   cryptoki.Layout
	memory   *fakeMemory
	slots    []uint64
	tokens   map[uint64]*fakeToken
	objects  map[uint64]*fakeObject
	sessions map[uint64]*fakeSession

	nextHandle  uint64
	initialized bool
	initFlags   uint64

	calls   []string
	signs   [][]byte
	fail    map[int]uint64
	failAt  map[int]int // function → the call number (1-based) to fail with fail[function]
	counts  map[int]int
	logins  []string
	onCall  func(function int)
	garbage bool // set the high bits of a return register a Windows module leaves undefined
}

const fakeFunctionBase = 0x7000

var fakeNames = map[int]string{
	cryptoki.FnInitialize: "C_Initialize", cryptoki.FnGetSlotList: "C_GetSlotList",
	cryptoki.FnGetTokenInfo: "C_GetTokenInfo", cryptoki.FnOpenSession: "C_OpenSession",
	cryptoki.FnCloseSession: "C_CloseSession", cryptoki.FnLogin: "C_Login",
	cryptoki.FnGetAttributeValue: "C_GetAttributeValue", cryptoki.FnFindObjectsInit: "C_FindObjectsInit",
	cryptoki.FnFindObjects: "C_FindObjects", cryptoki.FnFindObjectsFinal: "C_FindObjectsFinal",
	cryptoki.FnSignInit: "C_SignInit", cryptoki.FnSign: "C_Sign",
}

func newFakeModule(layout cryptoki.Layout) *fakeModule {
	return &fakeModule{layout: layout, memory: newFakeMemory(), tokens: map[uint64]*fakeToken{},
		objects: map[uint64]*fakeObject{}, sessions: map[uint64]*fakeSession{}, nextHandle: 100,
		fail: map[int]uint64{}, failAt: map[int]int{}, counts: map[int]int{}}
}

func (f *fakeModule) native() *native {
	functions := make([]uintptr, cryptoki.Functions)
	for i := range functions {
		functions[i] = fakeFunctionBase + uintptr(i)
	}
	return &native{layout: f.layout, fns: functions, call: f.call, newArena: f.memory.arena,
		path: "/opt/vendor/fake-pkcs11.so"}
}

func (f *fakeModule) addSlot(slot uint64, token *fakeToken) {
	f.slots = append(f.slots, slot)
	if token != nil {
		f.tokens[slot] = token
	}
}

func (f *fakeModule) addObject(slot uint64, attrs map[uint64][]byte) uint64 {
	f.nextHandle++
	f.objects[f.nextHandle] = &fakeObject{slot: slot, attrs: attrs, sensitive: map[uint64]bool{}}
	return f.nextHandle
}

func (f *fakeModule) ulong(v uint64) []byte { return f.layout.ULongValue(v) }

func (f *fakeModule) call(fn uintptr, args ...uintptr) uintptr {
	function := int(fn - fakeFunctionBase)
	f.counts[function]++
	f.calls = append(f.calls, fakeNames[function])
	if f.onCall != nil {
		f.onCall(function)
	}
	return f.register(f.dispatch(function, args))
}

func (f *fakeModule) register(rv uint64) uintptr {
	if f.garbage && f.layout.ULong == 4 {
		return uintptr(rv) | 0xDEAD_0000_0000
	}
	return uintptr(rv)
}

func (f *fakeModule) dispatch(function int, args []uintptr) uint64 {
	if rv, ok := f.fail[function]; ok && (f.failAt[function] == 0 || f.failAt[function] == f.counts[function]) {
		return rv
	}
	switch function {
	case cryptoki.FnInitialize:
		f.initFlags = f.layout.InitializeFlags(f.memory.at(args[0]))
		if f.initialized {
			return cryptoki.CKR_CRYPTOKI_ALREADY_INITIALIZED
		}
		f.initialized = true
		return cryptoki.CKR_OK
	case cryptoki.FnGetSlotList:
		return f.getSlotList(args[0] != 0, args[1], args[2])
	case cryptoki.FnGetTokenInfo:
		token, rv := f.token(uint64(args[0]))
		if rv != cryptoki.CKR_OK {
			return rv
		}
		copy(f.memory.at(args[1]), f.layout.EncodeTokenInfo(token.info))
		return cryptoki.CKR_OK
	case cryptoki.FnOpenSession:
		if uint64(args[1])&cryptoki.CKF_SERIAL_SESSION == 0 {
			return cryptoki.CKR_ARGUMENTS_BAD
		}
		if _, rv := f.token(uint64(args[0])); rv != cryptoki.CKR_OK {
			return rv
		}
		f.nextHandle++
		f.sessions[f.nextHandle] = &fakeSession{slot: uint64(args[0])}
		f.layout.PutULong(f.memory.at(args[4]), f.nextHandle)
		return cryptoki.CKR_OK
	case cryptoki.FnCloseSession:
		session, ok := f.sessions[uint64(args[0])]
		if !ok {
			return cryptoki.CKR_SESSION_HANDLE_INVALID
		}
		delete(f.sessions, uint64(args[0]))
		for _, s := range f.sessions {
			if s.slot == session.slot {
				return cryptoki.CKR_OK
			}
		}
		f.tokens[session.slot].loggedIn = false
		return cryptoki.CKR_OK
	case cryptoki.FnLogin:
		return f.login(args)
	case cryptoki.FnFindObjectsInit:
		return f.findObjectsInit(args)
	case cryptoki.FnFindObjects:
		session, ok := f.sessions[uint64(args[0])]
		if !ok || !session.finding {
			return cryptoki.CKR_OPERATION_NOT_INITIALIZED
		}
		n := min(len(session.found), int(args[2]))
		handles := f.memory.at(args[1])
		for i, h := range session.found[:n] {
			f.layout.PutULong(handles[i*f.layout.ULong:], h)
		}
		session.found = session.found[n:]
		f.layout.PutULong(f.memory.at(args[3]), uint64(n))
		return cryptoki.CKR_OK
	case cryptoki.FnFindObjectsFinal:
		session, ok := f.sessions[uint64(args[0])]
		if !ok || !session.finding {
			return cryptoki.CKR_OPERATION_NOT_INITIALIZED
		}
		session.finding = false
		return cryptoki.CKR_OK
	case cryptoki.FnGetAttributeValue:
		return f.getAttributeValue(args)
	case cryptoki.FnSignInit:
		return f.signInit(args)
	case cryptoki.FnSign:
		return f.sign(args)
	}
	return cryptoki.CKR_GENERAL_ERROR
}

func (f *fakeModule) token(slot uint64) (*fakeToken, uint64) {
	for _, s := range f.slots {
		if s == slot {
			if token, ok := f.tokens[slot]; ok {
				return token, cryptoki.CKR_OK
			}
			return nil, cryptoki.CKR_TOKEN_NOT_PRESENT
		}
	}
	return nil, cryptoki.CKR_SLOT_ID_INVALID
}

func (f *fakeModule) getSlotList(present bool, list, count uintptr) uint64 {
	var slots []uint64
	for _, s := range f.slots {
		if _, ok := f.tokens[s]; ok || !present {
			slots = append(slots, s)
		}
	}
	countBuffer := f.memory.at(count)
	if list == 0 {
		f.layout.PutULong(countBuffer, uint64(len(slots)))
		return cryptoki.CKR_OK
	}
	if f.layout.ULongAt(countBuffer) < uint64(len(slots)) {
		f.layout.PutULong(countBuffer, uint64(len(slots)))
		return cryptoki.CKR_BUFFER_TOO_SMALL
	}
	out := f.memory.at(list)
	for i, s := range slots {
		f.layout.PutULong(out[i*f.layout.ULong:], s)
	}
	f.layout.PutULong(countBuffer, uint64(len(slots)))
	return cryptoki.CKR_OK
}

func (f *fakeModule) login(args []uintptr) uint64 {
	session, ok := f.sessions[uint64(args[0])]
	if !ok {
		return cryptoki.CKR_SESSION_HANDLE_INVALID
	}
	token := f.tokens[session.slot]
	var pin []byte
	if args[2] != 0 {
		pin = f.memory.at(args[2])[:args[3]]
	}
	user := uint64(args[1])
	f.logins = append(f.logins, fmt.Sprintf("user %d pin %t", user, pin != nil))
	if pin == nil && token.info.Flags&cryptoki.CKF_PROTECTED_AUTH_PATH == 0 {
		return cryptoki.CKR_ARGUMENTS_BAD
	}
	if pin != nil && string(pin) != token.pin {
		return cryptoki.CKR_PIN_INCORRECT
	}
	switch user {
	case cryptoki.CKU_CONTEXT_SPECIFIC:
		if !session.signing {
			return cryptoki.CKR_OPERATION_NOT_INITIALIZED
		}
		session.contextAuth = true
		return cryptoki.CKR_OK
	case cryptoki.CKU_USER:
		if token.loggedIn {
			return cryptoki.CKR_USER_ALREADY_LOGGED_IN
		}
		token.loggedIn = true
		return cryptoki.CKR_OK
	}
	return cryptoki.CKR_USER_TYPE_INVALID
}

func (f *fakeModule) template(pointer uintptr, count uintptr) []cryptoki.RawAttribute {
	if count == 0 {
		return nil
	}
	return f.layout.ReadAttributes(f.memory.at(pointer), int(count))
}

func (f *fakeModule) findObjectsInit(args []uintptr) uint64 {
	session, ok := f.sessions[uint64(args[0])]
	if !ok {
		return cryptoki.CKR_SESSION_HANDLE_INVALID
	}
	if session.finding {
		return cryptoki.CKR_OPERATION_ACTIVE
	}
	template := f.template(args[1], args[2])
	var found []uint64
	for handle := uint64(0); handle <= f.nextHandle; handle++ {
		o, ok := f.objects[handle]
		if !ok || o.slot != session.slot {
			continue
		}
		if private := o.attrs[cryptoki.CKA_PRIVATE]; len(private) == 1 && private[0] == 1 &&
			!f.tokens[session.slot].loggedIn {
			continue
		}
		matches := true
		for _, a := range template {
			var want []byte
			if a.Length > 0 {
				want = f.memory.at(a.Pointer)[:a.Length]
			}
			if value, ok := o.attrs[a.Type]; !ok || !bytes.Equal(value, want) {
				matches = false
			}
		}
		if matches {
			found = append(found, handle)
		}
	}
	session.found, session.finding = found, true
	return cryptoki.CKR_OK
}

func (f *fakeModule) getAttributeValue(args []uintptr) uint64 {
	if _, ok := f.sessions[uint64(args[0])]; !ok {
		return cryptoki.CKR_SESSION_HANDLE_INVALID
	}
	o, ok := f.objects[uint64(args[1])]
	if !ok {
		return cryptoki.CKR_OBJECT_HANDLE_INVALID
	}
	raw := f.memory.at(args[2])
	rv := uint64(cryptoki.CKR_OK)
	for i, a := range f.layout.ReadAttributes(raw, int(args[3])) {
		value, has := o.attrs[a.Type]
		switch {
		case o.sensitive[a.Type]:
			f.layout.PutAttributeLength(raw, i, f.layout.Unavailable())
			rv = cryptoki.CKR_ATTRIBUTE_SENSITIVE
		case !has:
			f.layout.PutAttributeLength(raw, i, f.layout.Unavailable())
			rv = cryptoki.CKR_ATTRIBUTE_TYPE_INVALID
		case a.Pointer == 0:
			f.layout.PutAttributeLength(raw, i, uint64(len(value)))
		case a.Length < uint64(len(value)):
			f.layout.PutAttributeLength(raw, i, f.layout.Unavailable())
			rv = cryptoki.CKR_BUFFER_TOO_SMALL
		default:
			copy(f.memory.at(a.Pointer), value)
			f.layout.PutAttributeLength(raw, i, uint64(len(value)))
		}
	}
	return rv
}

func (f *fakeModule) signInit(args []uintptr) uint64 {
	session, ok := f.sessions[uint64(args[0])]
	if !ok {
		return cryptoki.CKR_SESSION_HANDLE_INVALID
	}
	if session.signing {
		return cryptoki.CKR_OPERATION_ACTIVE
	}
	if f.layout.MechanismType(f.memory.at(args[1])) != cryptoki.CKM_RSA_PKCS {
		return cryptoki.CKR_MECHANISM_INVALID
	}
	key, ok := f.objects[uint64(args[2])]
	if !ok || key.key == nil || key.slot != session.slot {
		return cryptoki.CKR_KEY_HANDLE_INVALID
	}
	if !f.tokens[session.slot].loggedIn {
		return cryptoki.CKR_USER_NOT_LOGGED_IN
	}
	session.signKey, session.signing, session.contextAuth = uint64(args[2]), true, false
	return cryptoki.CKR_OK
}

func (f *fakeModule) sign(args []uintptr) uint64 {
	session, ok := f.sessions[uint64(args[0])]
	if !ok || !session.signing {
		return cryptoki.CKR_OPERATION_NOT_INITIALIZED
	}
	if args[3] == 0 {
		panic("the signer asked C_Sign for the signature's length: a PIN-per-signature token would ask twice")
	}
	key := f.objects[session.signKey]
	session.signing = false
	if always := key.attrs[cryptoki.CKA_ALWAYS_AUTHENTICATE]; len(always) == 1 && always[0] == 1 &&
		!session.contextAuth {
		return cryptoki.CKR_USER_NOT_LOGGED_IN
	}
	data := bytes.Clone(f.memory.at(args[1])[:args[2]])
	signature, err := rsa.SignPKCS1v15(nil, key.key, crypto.Hash(0), data)
	if err != nil {
		return cryptoki.CKR_DATA_LEN_RANGE
	}
	f.signs = append(f.signs, data)
	length := f.memory.at(args[4])
	if f.layout.ULongAt(length) < uint64(len(signature)) {
		return cryptoki.CKR_BUFFER_TOO_SMALL
	}
	copy(f.memory.at(args[3]), signature)
	f.layout.PutULong(length, uint64(len(signature)))
	return cryptoki.CKR_OK
}
