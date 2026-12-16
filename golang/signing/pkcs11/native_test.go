package pkcs11

import (
	"errors"
	"testing"

	"github.com/blagojsk/e-faktura/golang/internal/cryptoki"
)

func initialized(t *testing.T, f *fakeModule) *native {
	t.Helper()
	module := f.native()
	if err := module.initialize(); err != nil {
		t.Fatal(err)
	}
	return module
}

func TestASlotThatAppearsBetweenTheTwoCallsIsListed(t *testing.T) {
	f := newFakeModule(cryptoki.Windows64)
	f.addToken(1, "A", 0)
	f.onCall = func(function int) {
		if function == cryptoki.FnGetSlotList && f.counts[function] == 2 {
			f.addToken(2, "B", 0)
		}
	}
	slots, err := initialized(t, f).slotList(true)
	if err != nil || len(slots) != 2 || slots[0] != 1 || slots[1] != 2 {
		t.Fatalf("slots %v, %v", slots, err)
	}
	if f.counts[cryptoki.FnGetSlotList] != 3 {
		t.Fatalf("%d calls", f.counts[cryptoki.FnGetSlotList])
	}
}

func TestASlotListThatKeepsGrowingIsRefused(t *testing.T) {
	f := newFakeModule(cryptoki.Unix64)
	f.addToken(1, "A", 0)
	f.onCall = func(function int) {
		if function == cryptoki.FnGetSlotList {
			f.addToken(uint64(10+f.counts[function]), "more", 0)
		}
	}
	if _, err := initialized(t, f).slotList(true); err == nil ||
		err.Error() != "C_GetSlotList failed: CKR_BUFFER_TOO_SMALL" {
		t.Fatalf("got %v", err)
	}
}

func TestSlotListEdges(t *testing.T) {
	f := newFakeModule(cryptoki.Unix64)
	f.addSlot(1, nil)
	module := initialized(t, f)
	if slots, err := module.slotList(true); err != nil || slots != nil {
		t.Fatalf("no token: %v %v", slots, err)
	}
	if slots, err := module.slotList(false); err != nil || len(slots) != 1 {
		t.Fatalf("every slot: %v %v", slots, err)
	}
	f.fail[cryptoki.FnGetSlotList] = cryptoki.CKR_HOST_MEMORY
	f.failAt[cryptoki.FnGetSlotList] = f.counts[cryptoki.FnGetSlotList] + 2
	if _, err := module.slotList(false); err == nil || err.Error() != "C_GetSlotList failed: CKR_HOST_MEMORY" {
		t.Fatalf("the second call: %v", err)
	}
	f.failAt = map[int]int{}
	f.fail = map[int]uint64{}
	f.onCall = func(function int) {
		if function == cryptoki.FnGetSlotList {
			for i := range maxObjects + 1 {
				f.slots = append(f.slots, uint64(100+i))
			}
			f.onCall = nil
		}
	}
	if _, err := module.slotList(false); err == nil || err.Error() != "C_GetSlotList failed: CKR_GENERAL_ERROR" {
		t.Fatalf("a module that claims too many slots: %v", err)
	}
}

func TestFindObjectsReadsPageAfterPage(t *testing.T) {
	f, _ := standardModule(t, cryptoki.Unix64)
	for range 40 {
		f.addCertificate(3, "many", []byte{0x55}, []byte("x"))
	}
	token := mustOpen(t, f)
	found, err := token.module.findObjects(token.session, []cryptoki.Attribute{{Type: cryptoki.CKA_LABEL,
		Value: []byte("many")}})
	if err != nil || len(found) != 40 {
		t.Fatalf("found %d, %v", len(found), err)
	}
	if f.counts[cryptoki.FnFindObjects] != 3 {
		t.Fatalf("%d pages for 40 objects, want 3", f.counts[cryptoki.FnFindObjects])
	}
	all, err := token.module.findObjects(token.session, nil)
	if err != nil || len(all) != 42 {
		t.Fatalf("an empty template matches everything: %d, %v", len(all), err)
	}
}

func TestFindObjectsEndsTheSearchEvenWhenItFails(t *testing.T) {
	f, _ := standardModule(t, cryptoki.Unix64)
	token := mustOpen(t, f)
	f.fail[cryptoki.FnFindObjects] = cryptoki.CKR_DEVICE_ERROR
	if _, err := token.module.findObjects(token.session, nil); err == nil ||
		err.Error() != "C_FindObjects failed: CKR_DEVICE_ERROR" {
		t.Fatalf("got %v", err)
	}
	if f.counts[cryptoki.FnFindObjectsFinal] != 1 {
		t.Fatal("C_FindObjectsFinal was not called")
	}
	delete(f.fail, cryptoki.FnFindObjects)
	f.fail[cryptoki.FnFindObjectsFinal] = cryptoki.CKR_DEVICE_ERROR
	if _, err := token.module.findObjects(token.session, nil); err == nil ||
		err.Error() != "C_FindObjectsFinal failed: CKR_DEVICE_ERROR" {
		t.Fatalf("got %v", err)
	}
}

func TestAttributes(t *testing.T) {
	f, _ := standardModule(t, cryptoki.Windows64)
	token := mustOpen(t, f)
	f.objects[101].attrs[cryptoki.CKA_SUBJECT] = []byte{}
	values, err := token.module.attributes(token.session, 101, cryptoki.CKA_LABEL, cryptoki.CKA_PRIVATE_EXPONENT,
		cryptoki.CKA_VALUE, cryptoki.CKA_SUBJECT)
	if err != nil {
		t.Fatal(err)
	}
	if string(values[cryptoki.CKA_LABEL]) != "ujp-test" {
		t.Fatalf("label %q", values[cryptoki.CKA_LABEL])
	}
	if _, ok := values[cryptoki.CKA_PRIVATE_EXPONENT]; ok {
		t.Fatal("a sensitive attribute is answered")
	}
	if _, ok := values[cryptoki.CKA_VALUE]; ok {
		t.Fatal("an attribute the key does not have is answered")
	}
	if v, ok := values[cryptoki.CKA_SUBJECT]; !ok || len(v) != 0 {
		t.Fatal("an empty value is answered as empty")
	}
	only, err := token.module.attributes(token.session, 101, cryptoki.CKA_VALUE)
	if err != nil || len(only) != 0 {
		t.Fatalf("nothing to fetch: %v %v", only, err)
	}
	f.objects[101].attrs[cryptoki.CKA_VALUE] = make([]byte, maxAttribute+1)
	if _, err := token.module.attributes(token.session, 101, cryptoki.CKA_VALUE); err == nil {
		t.Fatal("a value longer than the bound is fetched")
	}
	if _, err := token.module.attributes(token.session, 9999, cryptoki.CKA_LABEL); err == nil ||
		err.Error() != "C_GetAttributeValue failed: CKR_OBJECT_HANDLE_INVALID" {
		t.Fatalf("got %v", err)
	}
	f.objects[101].attrs[cryptoki.CKA_VALUE] = []byte("abc")
	f.fail[cryptoki.FnGetAttributeValue] = cryptoki.CKR_DEVICE_ERROR
	f.failAt[cryptoki.FnGetAttributeValue] = f.counts[cryptoki.FnGetAttributeValue] + 2
	if _, err := token.module.attributes(token.session, 101, cryptoki.CKA_VALUE); err == nil {
		t.Fatal("a failure of the second pass")
	}
}

func TestAValueThatGrewBetweenThePassesIsLeftOut(t *testing.T) {
	f, _ := standardModule(t, cryptoki.Unix64)
	token := mustOpen(t, f)
	f.onCall = func(function int) {
		if function == cryptoki.FnGetAttributeValue && f.counts[function]%2 == 0 {
			f.objects[101].attrs[cryptoki.CKA_LABEL] = []byte("a much longer label")
		}
	}
	values, err := token.module.attributes(token.session, 101, cryptoki.CKA_LABEL)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := values[cryptoki.CKA_LABEL]; ok {
		t.Fatal("a value the module could not write is answered")
	}
}

func TestSignReturnsWhatTheModuleWroteAndNoMore(t *testing.T) {
	f, _ := standardModule(t, cryptoki.Unix64)
	token := mustOpen(t, f)
	if err := token.module.signInit(token.session, 101); err != nil {
		t.Fatal(err)
	}
	signature, err := token.module.sign(token.session, []byte(sha256DigestInfoPrefix+string(make([]byte, 32))), 512)
	if err != nil || len(signature) != 256 {
		t.Fatalf("a 2048-bit signature in a 512-byte buffer: %d bytes, %v", len(signature), err)
	}
}

func TestCheckAndReturnValue(t *testing.T) {
	if check("C_Login", cryptoki.CKR_OK) != nil {
		t.Fatal("CKR_OK is not an error")
	}
	err := check("C_Login", cryptoki.CKR_PIN_INCORRECT)
	if rv, ok := returnValue(err); !ok || rv != cryptoki.CKR_PIN_INCORRECT {
		t.Fatal("the return value is kept")
	}
	if _, ok := returnValue(errors.New("other")); ok {
		t.Fatal("another error has no return value")
	}
}

func TestThePinnedArenaGivesRealAddressesAndNullForNothing(t *testing.T) {
	a := newPinnedArena()
	defer a.free()
	if a.ptr(nil) != 0 || a.ptr([]byte{}) != 0 {
		t.Fatal("an empty buffer is a null pointer")
	}
	b := make([]byte, 8)
	if a.ptr(b) == 0 {
		t.Fatal("a buffer has an address")
	}
}

func TestTheLoginBufferIsCleared(t *testing.T) {
	f, _ := standardModule(t, cryptoki.Unix64)
	var seen []byte
	module := initialized(t, f)
	session, _ := module.openSession(3)
	module.call = func(fn uintptr, args ...uintptr) uintptr {
		if int(fn-fakeFunctionBase) == cryptoki.FnLogin {
			seen = f.memory.at(args[2])
		}
		return f.call(fn, args...)
	}
	if err := module.login(session, cryptoki.CKU_USER, []byte(testPIN)); err != nil {
		t.Fatal(err)
	}
	if string(seen) != string(make([]byte, len(testPIN))) {
		t.Fatal("the PIN is left in the buffer handed to the module")
	}
}
