package cryptoki

import (
	"bytes"
	"testing"
)

// The sizes and offsets below are the ones the PKCS#11 headers give each platform: sizeof(CK_ATTRIBUTE) is 24 on
// LP64 and 16 on Windows (a 4-byte CK_ULONG, packed); the first function pointer of CK_FUNCTION_LIST follows the
// 2-byte CK_VERSION at offset 8 on LP64 and at offset 2 on Windows.

func TestAttributeSizeIsTheHeadersOnEachPlatform(t *testing.T) {
	if got := Unix64.AttributeSize(); got != 24 {
		t.Fatalf("Unix64 CK_ATTRIBUTE: %d bytes, want 24", got)
	}
	if got := Windows64.AttributeSize(); got != 16 {
		t.Fatalf("Windows64 CK_ATTRIBUTE: %d bytes, want 16", got)
	}
}

func TestAttributesAreLaidOutPerPlatformAndReadBack(t *testing.T) {
	addresses := map[string]uintptr{"ab": 0x1122334455667788, "xyz": 0x0102030405060708}
	addr := func(b []byte) uintptr { return addresses[string(b)] }
	template := []Attribute{{Type: CKA_LABEL, Value: []byte("ab")}, {Type: CKA_ID}, {Type: CKA_VALUE,
		Value: []byte("xyz")}}

	unix := Unix64.Attributes(template, addr)
	wantUnix := []byte{
		0x03, 0, 0, 0, 0, 0, 0, 0, 0x88, 0x77, 0x66, 0x55, 0x44, 0x33, 0x22, 0x11, 2, 0, 0, 0, 0, 0, 0, 0,
		0x02, 0x01, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		0x11, 0, 0, 0, 0, 0, 0, 0, 0x08, 0x07, 0x06, 0x05, 0x04, 0x03, 0x02, 0x01, 3, 0, 0, 0, 0, 0, 0, 0,
	}
	if !bytes.Equal(unix, wantUnix) {
		t.Fatalf("Unix64 template:\n got %x\nwant %x", unix, wantUnix)
	}
	windows := Windows64.Attributes(template, addr)
	wantWindows := []byte{
		0x03, 0, 0, 0, 0x88, 0x77, 0x66, 0x55, 0x44, 0x33, 0x22, 0x11, 2, 0, 0, 0,
		0x02, 0x01, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		0x11, 0, 0, 0, 0x08, 0x07, 0x06, 0x05, 0x04, 0x03, 0x02, 0x01, 3, 0, 0, 0,
	}
	if !bytes.Equal(windows, wantWindows) {
		t.Fatalf("Windows64 template:\n got %x\nwant %x", windows, wantWindows)
	}

	for _, layout := range []Layout{Unix64, Windows64} {
		raw := layout.Attributes(template, addr)
		layout.PutAttributeLength(raw, 1, 20)
		read := layout.ReadAttributes(raw, 3)
		want := []RawAttribute{{CKA_LABEL, 0x1122334455667788, 2}, {CKA_ID, 0, 20}, {CKA_VALUE,
			0x0102030405060708, 3}}
		for i := range want {
			if read[i] != want[i] {
				t.Fatalf("%+v entry %d: got %+v, want %+v", layout, i, read[i], want[i])
			}
		}
	}
}

func TestMechanismHasNoParameter(t *testing.T) {
	for _, layout := range []Layout{Unix64, Windows64} {
		raw := layout.Mechanism(CKM_RSA_PKCS)
		if len(raw) != layout.AttributeSize() {
			t.Fatalf("%+v: CK_MECHANISM of %d bytes", layout, len(raw))
		}
		if layout.MechanismType(raw) != CKM_RSA_PKCS {
			t.Fatalf("%+v: mechanism read back as %d", layout, layout.MechanismType(raw))
		}
		if !bytes.Equal(raw[layout.ULong:], make([]byte, len(raw)-layout.ULong)) {
			t.Fatalf("%+v: a parameter is set: %x", layout, raw)
		}
	}
}

func TestInitializeArgsCarryOnlyTheFlags(t *testing.T) {
	unix := Unix64.InitializeArgs(CKF_OS_LOCKING_OK)
	if len(unix) != 48 || unix[32] != CKF_OS_LOCKING_OK {
		t.Fatalf("Unix64 CK_C_INITIALIZE_ARGS: %x", unix)
	}
	windows := Windows64.InitializeArgs(CKF_OS_LOCKING_OK)
	if len(windows) != 44 || windows[32] != CKF_OS_LOCKING_OK {
		t.Fatalf("Windows64 CK_C_INITIALIZE_ARGS: %x", windows)
	}
	for _, layout := range []Layout{Unix64, Windows64} {
		if got := layout.InitializeFlags(layout.InitializeArgs(CKF_OS_LOCKING_OK)); got != CKF_OS_LOCKING_OK {
			t.Fatalf("%+v: flags read back as %d", layout, got)
		}
	}
}

func TestFunctionListPointersFollowTheVersionAtThePlatformsOffset(t *testing.T) {
	functions := make([]uintptr, Functions)
	for i := range functions {
		functions[i] = uintptr(0x1000 + i)
	}
	for _, c := range []struct {
		layout Layout
		first  int
		size   int
	}{{Unix64, 8, 8 + Functions*8}, {Windows64, 2, 2 + Functions*8}} {
		raw := c.layout.EncodeFunctionList(2, 40, functions)
		if raw[0] != 2 || raw[1] != 40 {
			t.Fatalf("%+v: version %d.%d", c.layout, raw[0], raw[1])
		}
		if c.layout.PointerAt(raw[c.first:]) != 0x1000 {
			t.Fatalf("%+v: the first pointer is not at offset %d: %x", c.layout, c.first, raw[:16])
		}
		if got := c.layout.FunctionListSize(Functions); got != c.size {
			t.Fatalf("%+v: FunctionListSize %d, want %d", c.layout, got, c.size)
		}
		major, minor, read := c.layout.FunctionList(raw, Functions)
		if major != 2 || minor != 40 || read[FnSign] != uintptr(0x1000+FnSign) || len(read) != Functions {
			t.Fatalf("%+v: read back %d.%d %x", c.layout, major, minor, read)
		}
	}
}

func TestTokenInfoSizeAndRoundTrip(t *testing.T) {
	if got := Unix64.TokenInfoSize(); got != 208 {
		t.Fatalf("Unix64 CK_TOKEN_INFO: %d bytes, want 208", got)
	}
	if got := Windows64.TokenInfoSize(); got != 160 {
		t.Fatalf("Windows64 CK_TOKEN_INFO: %d bytes, want 160", got)
	}
	info := TokenInfo{Label: "UJP токен", Manufacturer: "Vendor", Model: "M1", SerialNumber: "0042",
		Flags: CKF_LOGIN_REQUIRED | CKF_TOKEN_INITIALIZED}
	for _, layout := range []Layout{Unix64, Windows64} {
		raw := layout.EncodeTokenInfo(info)
		if raw[len("UJP токен")] != ' ' || raw[31] != ' ' {
			t.Fatalf("%+v: the label is not blank padded: %q", layout, raw[:32])
		}
		if got := layout.ReadTokenInfo(raw); got != info {
			t.Fatalf("%+v: read back %+v", layout, got)
		}
	}
}

func TestATerminatedCharacterArrayIsReadUpToItsNul(t *testing.T) {
	raw := Unix64.EncodeTokenInfo(TokenInfo{})
	copy(raw, "label\x00garbage")
	if got := Unix64.ReadTokenInfo(raw).Label; got != "label" {
		t.Fatalf("label %q", got)
	}
}

func TestULongIsFourBytesOnWindowsAndEightOnUnix(t *testing.T) {
	if got := Windows64.ULongValue(0x0102030405); !bytes.Equal(got, []byte{5, 4, 3, 2}) {
		t.Fatalf("Windows64: %x", got)
	}
	if got := Unix64.ULongValue(0x0102030405); !bytes.Equal(got, []byte{5, 4, 3, 2, 1, 0, 0, 0}) {
		t.Fatalf("Unix64: %x", got)
	}
	if Windows64.Unavailable() != 0xFFFFFFFF || Unix64.Unavailable() != ^uint64(0) {
		t.Fatal("CK_UNAVAILABLE_INFORMATION is the all-ones CK_ULONG")
	}
	if Windows64.Result(^uintptr(0)) != 0xFFFFFFFF || Unix64.Result(0x191) != CKR_CRYPTOKI_ALREADY_INITIALIZED {
		t.Fatal("a return register is masked to a CK_ULONG")
	}
}

func TestPointersOfFourBytes(t *testing.T) {
	small := Layout{ULong: 4, Pointer: 4, Packed: false}
	b := make([]byte, 4)
	small.PutPointer(b, 0x01020304)
	if small.PointerAt(b) != 0x01020304 || !bytes.Equal(b, []byte{4, 3, 2, 1}) {
		t.Fatalf("4-byte pointer: %x", b)
	}
	if small.AttributeSize() != 12 {
		t.Fatalf("CK_ATTRIBUTE of a 32-bit platform: %d", small.AttributeSize())
	}
}

func TestBool(t *testing.T) {
	if !bytes.Equal(Bool(true), []byte{1}) || !bytes.Equal(Bool(false), []byte{0}) {
		t.Fatal("CK_BBOOL is one byte, 1 or 0")
	}
}

func TestReturnValueNames(t *testing.T) {
	if got := ReturnValueName(CKR_PIN_INCORRECT); got != "CKR_PIN_INCORRECT" {
		t.Fatal(got)
	}
	if got := ReturnValueName(0x80000001); got != "CKR_0x80000001" {
		t.Fatal(got)
	}
}
