// Package cryptoki is the PKCS#11 (Cryptoki) binary interface the token signer calls a vendor's module through:
// the constants it uses, and the byte layout of the few C structures it passes, for the two platforms it runs on.
// It holds no pointer and calls nothing, so every rule in it is tested on any platform.
//
// The two layouts differ in two ways, both fixed by the PKCS#11 headers (pkcs11.h, "packing"):
//
//   - CK_ULONG is the C unsigned long: 4 bytes on 64-bit Windows (LLP64), 8 bytes on 64-bit Linux and macOS (LP64).
//   - Windows modules are compiled with #pragma pack(push, cryptoki, 1), so a structure has no padding at all;
//     Unix modules use the platform's natural alignment.
//
// Both platforms the signer supports are little-endian (amd64, arm64), so the byte order is fixed here.
package cryptoki

import (
	"encoding/binary"
	"fmt"
	"strings"
)

// Layout is how one platform lays out CK_ULONG, pointers and structures.
type Layout struct {
	// ULong is the size of CK_ULONG in bytes.
	ULong int
	// Pointer is the size of a pointer in bytes.
	Pointer int
	// Packed is true where structures are packed to one byte (Windows), false where they are naturally aligned.
	Packed bool
}

var (
	// Windows64 is 64-bit Windows: a 4-byte CK_ULONG and structures packed to one byte.
	Windows64 = Layout{ULong: 4, Pointer: 8, Packed: true}
	// Unix64 is 64-bit Linux and macOS: an 8-byte CK_ULONG and natural alignment.
	Unix64 = Layout{ULong: 8, Pointer: 8, Packed: false}
)

// Unavailable is CK_UNAVAILABLE_INFORMATION, the ulValueLen a module writes for an attribute it cannot return,
// as a CK_ULONG of this layout.
func (l Layout) Unavailable() uint64 {
	return l.maxULong()
}

func (l Layout) maxULong() uint64 {
	if l.ULong == 4 {
		return 0xFFFFFFFF
	}
	return ^uint64(0)
}

// PutULong writes v as a CK_ULONG at the start of b.
func (l Layout) PutULong(b []byte, v uint64) {
	if l.ULong == 4 {
		binary.LittleEndian.PutUint32(b, uint32(v))
		return
	}
	binary.LittleEndian.PutUint64(b, v)
}

// ULongAt reads the CK_ULONG at the start of b.
func (l Layout) ULongAt(b []byte) uint64 {
	if l.ULong == 4 {
		return uint64(binary.LittleEndian.Uint32(b))
	}
	return binary.LittleEndian.Uint64(b)
}

// Result masks a function's raw return register to a CK_RV of this layout: on Windows the callee sets only the
// low 32 bits.
func (l Layout) Result(raw uintptr) uint64 {
	return uint64(raw) & l.maxULong()
}

// ULongValue is v as the value of a CK_ULONG attribute (CKA_CLASS, CKA_KEY_TYPE, ...).
func (l Layout) ULongValue(v uint64) []byte {
	b := make([]byte, l.ULong)
	l.PutULong(b, v)
	return b
}

// PutPointer writes p as a pointer at the start of b.
func (l Layout) PutPointer(b []byte, p uintptr) {
	if l.Pointer == 4 {
		binary.LittleEndian.PutUint32(b, uint32(p))
		return
	}
	binary.LittleEndian.PutUint64(b, uint64(p))
}

// PointerAt reads the pointer at the start of b.
func (l Layout) PointerAt(b []byte) uintptr {
	if l.Pointer == 4 {
		return uintptr(binary.LittleEndian.Uint32(b))
	}
	return uintptr(binary.LittleEndian.Uint64(b))
}

// field is one member of a C structure: its size and its natural alignment.
type field struct{ size, align int }

func (l Layout) ulongField() field   { return field{l.ULong, l.ULong} }
func (l Layout) pointerField() field { return field{l.Pointer, l.Pointer} }
func bytesField(n int) field         { return field{n, 1} }

// structure is the offset of every field and the size of the whole, padding included.
func (l Layout) structure(fields ...field) (offsets []int, size int) {
	offset, widest := 0, 1
	for _, f := range fields {
		align := f.align
		if l.Packed {
			align = 1
		}
		widest = max(widest, align)
		offset = roundUp(offset, align)
		offsets = append(offsets, offset)
		offset += f.size
	}
	return offsets, roundUp(offset, widest)
}

func roundUp(n, to int) int {
	return (n + to - 1) / to * to
}

// Attribute is one CK_ATTRIBUTE of a template: a type and, for a template that sets or matches values, its value.
type Attribute struct {
	Type  uint64
	Value []byte
}

// RawAttribute is one CK_ATTRIBUTE as it sits in memory: the address of its value and the value's length.
type RawAttribute struct {
	Type    uint64
	Pointer uintptr
	Length  uint64
}

// attributeShape is CK_ATTRIBUTE and CK_MECHANISM alike: a CK_ULONG, a pointer, a CK_ULONG.
func (l Layout) attributeShape() ([]int, int) {
	return l.structure(l.ulongField(), l.pointerField(), l.ulongField())
}

// AttributeSize is the size of one CK_ATTRIBUTE.
func (l Layout) AttributeSize() int {
	_, size := l.attributeShape()
	return size
}

// Attributes writes a CK_ATTRIBUTE array: each value at the address addr gives it, and a nil value as a null
// pointer and a length of zero, which asks a module for the value's length.
func (l Layout) Attributes(attributes []Attribute, addr func([]byte) uintptr) []byte {
	offsets, size := l.attributeShape()
	out := make([]byte, size*len(attributes))
	for i, a := range attributes {
		at := out[i*size:]
		l.PutULong(at[offsets[0]:], a.Type)
		if a.Value != nil {
			l.PutPointer(at[offsets[1]:], addr(a.Value))
		}
		l.PutULong(at[offsets[2]:], uint64(len(a.Value)))
	}
	return out
}

// ReadAttributes reads a CK_ATTRIBUTE array of n entries back: after C_GetAttributeValue, the lengths a module
// wrote.
func (l Layout) ReadAttributes(raw []byte, n int) []RawAttribute {
	offsets, size := l.attributeShape()
	out := make([]RawAttribute, n)
	for i := range out {
		at := raw[i*size:]
		out[i] = RawAttribute{Type: l.ULongAt(at[offsets[0]:]), Pointer: l.PointerAt(at[offsets[1]:]),
			Length: l.ULongAt(at[offsets[2]:])}
	}
	return out
}

// PutAttributeLength rewrites the length of entry i of a CK_ATTRIBUTE array: what a module does.
func (l Layout) PutAttributeLength(raw []byte, i int, length uint64) {
	offsets, size := l.attributeShape()
	l.PutULong(raw[i*size+offsets[2]:], length)
}

// Mechanism writes a CK_MECHANISM without a parameter.
func (l Layout) Mechanism(mechanism uint64) []byte {
	offsets, size := l.attributeShape()
	out := make([]byte, size)
	l.PutULong(out[offsets[0]:], mechanism)
	return out
}

// MechanismType reads the mechanism of a CK_MECHANISM.
func (l Layout) MechanismType(raw []byte) uint64 {
	return l.ULongAt(raw)
}

// InitializeArgs writes a CK_C_INITIALIZE_ARGS with no mutex callbacks and flags.
func (l Layout) InitializeArgs(flags uint64) []byte {
	p := l.pointerField()
	offsets, size := l.structure(p, p, p, p, l.ulongField(), p)
	out := make([]byte, size)
	l.PutULong(out[offsets[4]:], flags)
	return out
}

// InitializeFlags reads the flags of a CK_C_INITIALIZE_ARGS.
func (l Layout) InitializeFlags(raw []byte) uint64 {
	p := l.pointerField()
	offsets, _ := l.structure(p, p, p, p, l.ulongField(), p)
	return l.ULongAt(raw[offsets[4]:])
}

// functionListShape is CK_FUNCTION_LIST up to its n-th function pointer: a CK_VERSION, then the pointers.
func (l Layout) functionListShape(n int) ([]int, int) {
	fields := []field{bytesField(2)}
	for range n {
		fields = append(fields, l.pointerField())
	}
	return l.structure(fields...)
}

// FunctionListSize is how many bytes of a CK_FUNCTION_LIST hold its version and its first n function pointers.
func (l Layout) FunctionListSize(n int) int {
	offsets, _ := l.functionListShape(n)
	return offsets[n] + l.Pointer
}

// FunctionList reads the version and the first n function pointers of a CK_FUNCTION_LIST.
func (l Layout) FunctionList(raw []byte, n int) (major, minor byte, functions []uintptr) {
	offsets, _ := l.functionListShape(n)
	functions = make([]uintptr, n)
	for i := range functions {
		functions[i] = l.PointerAt(raw[offsets[i+1]:])
	}
	return raw[0], raw[1], functions
}

// EncodeFunctionList writes a CK_FUNCTION_LIST of version major.minor and the given pointers: what a module
// returns from C_GetFunctionList.
func (l Layout) EncodeFunctionList(major, minor byte, functions []uintptr) []byte {
	offsets, size := l.functionListShape(len(functions))
	out := make([]byte, size)
	out[0], out[1] = major, minor
	for i, f := range functions {
		l.PutPointer(out[offsets[i+1]:], f)
	}
	return out
}

// TokenInfo is what the signer reads of a CK_TOKEN_INFO: the label and serial number without their blank
// padding, and the flags.
type TokenInfo struct {
	Label        string
	Manufacturer string
	Model        string
	SerialNumber string
	Flags        uint64
}

// tokenInfoShape is CK_TOKEN_INFO: four blank-padded character arrays, eleven CK_ULONGs, two CK_VERSIONs and
// the UTC time.
func (l Layout) tokenInfoShape() ([]int, int) {
	fields := []field{bytesField(32), bytesField(32), bytesField(16), bytesField(16)}
	for range 11 {
		fields = append(fields, l.ulongField())
	}
	fields = append(fields, bytesField(2), bytesField(2), bytesField(16))
	return l.structure(fields...)
}

// TokenInfoSize is the size of a CK_TOKEN_INFO.
func (l Layout) TokenInfoSize() int {
	_, size := l.tokenInfoShape()
	return size
}

// ReadTokenInfo reads a CK_TOKEN_INFO.
func (l Layout) ReadTokenInfo(raw []byte) TokenInfo {
	offsets, _ := l.tokenInfoShape()
	return TokenInfo{
		Label:        blankPadded(raw[offsets[0] : offsets[0]+32]),
		Manufacturer: blankPadded(raw[offsets[1] : offsets[1]+32]),
		Model:        blankPadded(raw[offsets[2] : offsets[2]+16]),
		SerialNumber: blankPadded(raw[offsets[3] : offsets[3]+16]),
		Flags:        l.ULongAt(raw[offsets[4]:]),
	}
}

// EncodeTokenInfo writes a CK_TOKEN_INFO: what a module returns from C_GetTokenInfo.
func (l Layout) EncodeTokenInfo(info TokenInfo) []byte {
	offsets, size := l.tokenInfoShape()
	out := make([]byte, size)
	putBlankPadded(out[offsets[0]:offsets[0]+32], info.Label)
	putBlankPadded(out[offsets[1]:offsets[1]+32], info.Manufacturer)
	putBlankPadded(out[offsets[2]:offsets[2]+16], info.Model)
	putBlankPadded(out[offsets[3]:offsets[3]+16], info.SerialNumber)
	l.PutULong(out[offsets[4]:], info.Flags)
	return out
}

// blankPadded is a PKCS#11 character array, UTF-8 padded with blanks and not terminated, without the padding.
// A module that terminates it with a NUL anyway is read up to the NUL.
func blankPadded(b []byte) string {
	if i := strings.IndexByte(string(b), 0); i >= 0 {
		b = b[:i]
	}
	return strings.TrimRight(string(b), " ")
}

func putBlankPadded(b []byte, s string) {
	n := copy(b, s)
	for i := n; i < len(b); i++ {
		b[i] = ' '
	}
}

// Bool is a CK_BBOOL value.
func Bool(v bool) []byte {
	if v {
		return []byte{1}
	}
	return []byte{0}
}

// Function indexes in CK_FUNCTION_LIST, after its version: the order of the PKCS#11 2.40 and 3.0 headers. The
// signer reads the list up to Sign.
const (
	FnInitialize        = 0
	FnFinalize          = 1
	FnGetSlotList       = 4
	FnGetTokenInfo      = 6
	FnOpenSession       = 12
	FnCloseSession      = 13
	FnLogin             = 18
	FnLogout            = 19
	FnGetAttributeValue = 24
	FnFindObjectsInit   = 26
	FnFindObjects       = 27
	FnFindObjectsFinal  = 28
	FnSignInit          = 42
	FnSign              = 43
	// Functions is how many pointers the signer reads: everything up to and including C_Sign.
	Functions = FnSign + 1
	// FnCreateObject is not called by the signer; the SoftHSM test creates its objects with it.
	FnCreateObject = 20
)

// Return values (CK_RV) the signer names; any other is shown as hexadecimal.
const (
	CKR_OK                           = 0x000
	CKR_CANCEL                       = 0x001
	CKR_HOST_MEMORY                  = 0x002
	CKR_SLOT_ID_INVALID              = 0x003
	CKR_GENERAL_ERROR                = 0x005
	CKR_FUNCTION_FAILED              = 0x006
	CKR_ARGUMENTS_BAD                = 0x007
	CKR_ATTRIBUTE_SENSITIVE          = 0x011
	CKR_ATTRIBUTE_TYPE_INVALID       = 0x012
	CKR_DATA_LEN_RANGE               = 0x021
	CKR_DEVICE_ERROR                 = 0x030
	CKR_DEVICE_REMOVED               = 0x032
	CKR_FUNCTION_CANCELED            = 0x050
	CKR_KEY_HANDLE_INVALID           = 0x060
	CKR_KEY_FUNCTION_NOT_PERMITTED   = 0x068
	CKR_MECHANISM_INVALID            = 0x070
	CKR_OBJECT_HANDLE_INVALID        = 0x082
	CKR_OPERATION_ACTIVE             = 0x090
	CKR_OPERATION_NOT_INITIALIZED    = 0x091
	CKR_PIN_INCORRECT                = 0x0A0
	CKR_PIN_INVALID                  = 0x0A1
	CKR_PIN_LEN_RANGE                = 0x0A2
	CKR_PIN_EXPIRED                  = 0x0A3
	CKR_PIN_LOCKED                   = 0x0A4
	CKR_SESSION_HANDLE_INVALID       = 0x0B3
	CKR_TOKEN_NOT_PRESENT            = 0x0E0
	CKR_TOKEN_NOT_RECOGNIZED         = 0x0E1
	CKR_USER_ALREADY_LOGGED_IN       = 0x100
	CKR_USER_NOT_LOGGED_IN           = 0x101
	CKR_USER_PIN_NOT_INITIALIZED     = 0x102
	CKR_USER_TYPE_INVALID            = 0x103
	CKR_BUFFER_TOO_SMALL             = 0x150
	CKR_CRYPTOKI_NOT_INITIALIZED     = 0x190
	CKR_CRYPTOKI_ALREADY_INITIALIZED = 0x191
)

var returnValueNames = map[uint64]string{
	CKR_OK: "CKR_OK", CKR_CANCEL: "CKR_CANCEL", CKR_HOST_MEMORY: "CKR_HOST_MEMORY",
	CKR_SLOT_ID_INVALID: "CKR_SLOT_ID_INVALID", CKR_GENERAL_ERROR: "CKR_GENERAL_ERROR",
	CKR_FUNCTION_FAILED: "CKR_FUNCTION_FAILED", CKR_ARGUMENTS_BAD: "CKR_ARGUMENTS_BAD",
	CKR_ATTRIBUTE_SENSITIVE: "CKR_ATTRIBUTE_SENSITIVE", CKR_ATTRIBUTE_TYPE_INVALID: "CKR_ATTRIBUTE_TYPE_INVALID",
	CKR_DATA_LEN_RANGE: "CKR_DATA_LEN_RANGE", CKR_DEVICE_ERROR: "CKR_DEVICE_ERROR",
	CKR_DEVICE_REMOVED: "CKR_DEVICE_REMOVED", CKR_FUNCTION_CANCELED: "CKR_FUNCTION_CANCELED",
	CKR_KEY_HANDLE_INVALID: "CKR_KEY_HANDLE_INVALID", CKR_KEY_FUNCTION_NOT_PERMITTED: "CKR_KEY_FUNCTION_NOT_PERMITTED",
	CKR_MECHANISM_INVALID: "CKR_MECHANISM_INVALID", CKR_OBJECT_HANDLE_INVALID: "CKR_OBJECT_HANDLE_INVALID",
	CKR_OPERATION_ACTIVE: "CKR_OPERATION_ACTIVE", CKR_OPERATION_NOT_INITIALIZED: "CKR_OPERATION_NOT_INITIALIZED",
	CKR_PIN_INCORRECT: "CKR_PIN_INCORRECT", CKR_PIN_INVALID: "CKR_PIN_INVALID", CKR_PIN_LEN_RANGE: "CKR_PIN_LEN_RANGE",
	CKR_PIN_EXPIRED: "CKR_PIN_EXPIRED", CKR_PIN_LOCKED: "CKR_PIN_LOCKED",
	CKR_SESSION_HANDLE_INVALID: "CKR_SESSION_HANDLE_INVALID", CKR_TOKEN_NOT_PRESENT: "CKR_TOKEN_NOT_PRESENT",
	CKR_TOKEN_NOT_RECOGNIZED: "CKR_TOKEN_NOT_RECOGNIZED", CKR_USER_ALREADY_LOGGED_IN: "CKR_USER_ALREADY_LOGGED_IN",
	CKR_USER_NOT_LOGGED_IN: "CKR_USER_NOT_LOGGED_IN", CKR_USER_PIN_NOT_INITIALIZED: "CKR_USER_PIN_NOT_INITIALIZED",
	CKR_USER_TYPE_INVALID: "CKR_USER_TYPE_INVALID", CKR_BUFFER_TOO_SMALL: "CKR_BUFFER_TOO_SMALL",
	CKR_CRYPTOKI_NOT_INITIALIZED:     "CKR_CRYPTOKI_NOT_INITIALIZED",
	CKR_CRYPTOKI_ALREADY_INITIALIZED: "CKR_CRYPTOKI_ALREADY_INITIALIZED",
}

// ReturnValueName is a CK_RV's name, or its value in hexadecimal when the signer does not name it.
func ReturnValueName(rv uint64) string {
	if name, ok := returnValueNames[rv]; ok {
		return name
	}
	return fmt.Sprintf("CKR_0x%08X", rv)
}

// Attribute types (CK_ATTRIBUTE_TYPE).
const (
	CKA_CLASS                = 0x000
	CKA_TOKEN                = 0x001
	CKA_PRIVATE              = 0x002
	CKA_LABEL                = 0x003
	CKA_VALUE                = 0x011
	CKA_CERTIFICATE_TYPE     = 0x080
	CKA_ISSUER               = 0x081
	CKA_SERIAL_NUMBER        = 0x082
	CKA_KEY_TYPE             = 0x100
	CKA_SUBJECT              = 0x101
	CKA_ID                   = 0x102
	CKA_SENSITIVE            = 0x103
	CKA_SIGN                 = 0x108
	CKA_MODULUS              = 0x120
	CKA_PUBLIC_EXPONENT      = 0x122
	CKA_PRIVATE_EXPONENT     = 0x123
	CKA_PRIME_1              = 0x124
	CKA_PRIME_2              = 0x125
	CKA_EXPONENT_1           = 0x126
	CKA_EXPONENT_2           = 0x127
	CKA_COEFFICIENT          = 0x128
	CKA_EXTRACTABLE          = 0x162
	CKA_ALWAYS_AUTHENTICATE  = 0x202
	CKO_CERTIFICATE          = 1
	CKO_PUBLIC_KEY           = 2
	CKO_PRIVATE_KEY          = 3
	CKO_SECRET_KEY           = 4
	CKK_RSA                  = 0
	CKK_EC                   = 3
	CKC_X_509                = 0
	CKM_RSA_PKCS             = 1
	CKU_SO                   = 0
	CKU_USER                 = 1
	CKU_CONTEXT_SPECIFIC     = 2
	CKF_TOKEN_PRESENT        = 0x001
	CKF_RW_SESSION           = 0x002
	CKF_SERIAL_SESSION       = 0x004
	CKF_OS_LOCKING_OK        = 0x002
	CKF_LOGIN_REQUIRED       = 0x004
	CKF_USER_PIN_INITIALIZED = 0x008
	CKF_PROTECTED_AUTH_PATH  = 0x100
	CKF_TOKEN_INITIALIZED    = 0x400
)
