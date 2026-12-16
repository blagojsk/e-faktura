package transport

import (
	"reflect"
	"testing"
)

func rErrorStatus(t *testing.T, body string) ErrorStatus {
	t.Helper()
	status, ok := ErrorStatusFromResponseBody(body)
	if !ok {
		t.Fatalf("%s is not an error status", body)
	}
	return status
}

// Java's record compares its components; Go's struct is compared whole, with its Properties (the keys in the
// order served), which Java's Map does not carry.
func TestErrorStatus_equalComponentsAreEqual(t *testing.T) {
	a := ErrorStatus{ErrorCode: "E4015", ErrorMessage: "Invalid signature",
		ErrorPropertyMap: map[string][]string{"jws": {"bad"}}, Properties: []string{"jws"}}
	b := ErrorStatus{ErrorCode: "E4015", ErrorMessage: "Invalid signature",
		ErrorPropertyMap: map[string][]string{"jws": {"bad"}}, Properties: []string{"jws"}}
	c := b
	c.ErrorCode = "E4016"

	if !reflect.DeepEqual(a, b) {
		t.Error("equal components are not equal")
	}
	if reflect.DeepEqual(a, c) {
		t.Error("a different code is equal")
	}
}

// The Java record copies the map it is given and returns an unmodifiable one. Go's ErrorStatus is a plain struct
// with no constructor to copy in, so what is checked is the part the library does own: each parse makes a map of
// its own, and Properties keeps the order served.
func TestErrorStatus_theMapIsCopiedAndImmutable(t *testing.T) {
	body := `{"errorStatus":{"errorCode":"E1","errorMessage":"m","errorPropertyMap":{"p":["a"],"b":["x","y"]}}}`

	first := rErrorStatus(t, body)
	first.ErrorPropertyMap["p"][0] = "changed"
	first.ErrorPropertyMap["q"] = nil
	second := rErrorStatus(t, body)

	if !reflect.DeepEqual(second.Properties, []string{"p", "b"}) {
		t.Errorf("properties = %v", second.Properties)
	}
	if !reflect.DeepEqual(second.ErrorPropertyMap, map[string][]string{"p": {"a"}, "b": {"x", "y"}}) {
		t.Errorf("map = %v", second.ErrorPropertyMap)
	}
}

func TestErrorStatus_anAbsentMapIsEmptyNotNull(t *testing.T) {
	status := rErrorStatus(t, `{"errorStatus":{"errorCode":"E1","errorMessage":"m"}}`)

	if status.ErrorPropertyMap == nil || len(status.ErrorPropertyMap) != 0 {
		t.Errorf("map = %#v, want empty and not nil", status.ErrorPropertyMap)
	}
}

func TestErrorStatus_anUnlistedCodeSurvivesAsAString(t *testing.T) {
	status := rErrorStatus(t, `{"errorStatus":{"errorCode":"E9999"}}`)

	if status.ErrorCode != "E9999" {
		t.Errorf("errorCode = %q", status.ErrorCode)
	}
	if _, ok := LookupErrorCode(EinvoiceAPI, status.ErrorCode); ok {
		t.Error("E9999 is in the catalogue")
	}
}

func TestErrorStatus_parsesTheErrorStatusOfAGenericApiResponse(t *testing.T) {
	body := `{"success":false,"createdDate":"2026-10-20T07:00:00","errorStatus":{
  "errorCode":"E4013","errorMessage":"JSON schema validation failed",
  "errorPropertyMap":{"docDate":["must not be null","bad format",null],"x":null}}}`

	got, ok := ErrorStatusFromResponseBody(body)

	want := ErrorStatus{ErrorCode: "E4013", ErrorMessage: "JSON schema validation failed",
		ErrorPropertyMap: map[string][]string{"docDate": {"must not be null", "bad format"}, "x": {}},
		Properties:       []string{"docDate", "x"}}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (%v), want %+v", got, ok, want)
	}
}

func TestErrorStatus_aSparseErrorStatusParsesWithNulls(t *testing.T) {
	got, ok := ErrorStatusFromResponseBody(`{"errorStatus":{"errorCode":"E5000"}}`)
	want := ErrorStatus{ErrorCode: "E5000", ErrorPropertyMap: map[string][]string{}}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (%v), want %+v", got, ok, want)
	}

	got, ok = ErrorStatusFromResponseBody(`{"errorStatus":{"errorCode":null,"errorPropertyMap":[]}}`)
	want = ErrorStatus{ErrorPropertyMap: map[string][]string{}}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (%v), want %+v", got, ok, want)
	}
}

func TestErrorStatus_parsesABareErrorStatusBeanToo(t *testing.T) {
	got, ok := ErrorStatusFromResponseBody(`{"errorCode":"E5000","errorMessage":"Internal server error",` +
		`"errorPropertyMap":{"euid":["must not be blank"]}}`)

	want := ErrorStatus{ErrorCode: "E5000", ErrorMessage: "Internal server error",
		ErrorPropertyMap: map[string][]string{"euid": {"must not be blank"}}, Properties: []string{"euid"}}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v (%v), want %+v", got, ok, want)
	}
}

// Java's first case is a null body; Go has no null string, and "" (an absent body) is read as not JSON.
func TestErrorStatus_whatIsNotAnErrorStatusIsEmptyRatherThanAnError(t *testing.T) {
	for _, body := range []string{
		"",
		"not json",
		"[]",
		`{"success":true}`,
		`{"errorStatus":null}`,
		`{"errorStatus":{"errorCode":5}}`,
	} {
		if status, ok := ErrorStatusFromResponseBody(body); ok {
			t.Errorf("%q read as %+v", body, status)
		}
	}
}

// ---- Go-specific ----

func TestGo_errorStatusRefusesAnErrorMessageThatIsNotAString(t *testing.T) {
	if status, ok := ErrorStatusFromResponseBody(`{"errorStatus":{"errorCode":"E1","errorMessage":7}}`); ok {
		t.Errorf("read as %+v", status)
	}
}
