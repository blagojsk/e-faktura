package transport

import (
	"encoding/base64"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/internal/jsontree"
)

// PreparedRequest as a value: its accessors, its expiry, and its round trip through JSON.

var rPreparedAt = time.Date(2026, 1, 5, 11, 0, 0, 250_000_000, time.UTC)

var rPayload = []byte(`{"requestTimestamp":"2026-01-05T12:00:00"}`)

func rPreparedSubmit(t *testing.T) *PreparedRequest {
	t.Helper()
	p, err := newPreparedRequest(KindSubmit, rPayload, rStartLocal, "100", rPreparedAt)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func rPreparedStatus(t *testing.T) *PreparedRequest {
	t.Helper()
	p, err := newPreparedRequest(KindStatus, rPayload, rStartLocal, "", rPreparedAt)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func rPreparedHistory(t *testing.T) *PreparedRequest {
	t.Helper()
	p, err := newPreparedRequest(KindStatusHistory, rPayload, rStartLocal, "", rPreparedAt)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func rParseObject(t *testing.T, text string) *jsontree.Object {
	t.Helper()
	value, err := jsontree.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	object, ok := value.(*jsontree.Object)
	if !ok {
		t.Fatalf("%s is not a JSON object", text)
	}
	return object
}

func rString(t *testing.T, object *jsontree.Object, key string) string {
	t.Helper()
	s, err := object.GetString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPreparedRequest_itCarriesWhatWasPrepared(t *testing.T) {
	request := rPreparedSubmit(t)

	if request.Kind() != KindSubmit {
		t.Errorf("kind = %v", request.Kind())
	}
	if string(request.Payload()) != string(rPayload) {
		t.Errorf("payload = %s", request.Payload())
	}
	if request.RequestTimestamp() != rStartLocal {
		t.Errorf("requestTimestamp = %v", request.RequestTimestamp())
	}
	if request.DocTypeCode() != "100" {
		t.Errorf("docTypeCode = %q", request.DocTypeCode())
	}
	if !request.PreparedAt().Equal(rPreparedAt) {
		t.Errorf("preparedAt = %v", request.PreparedAt())
	}
	if rPreparedStatus(t).DocTypeCode() != "" || rPreparedHistory(t).DocTypeCode() != "" {
		t.Error("a status request carries a docTypeCode")
	}
}

func TestPreparedRequest_aDocTypeCodeGivenToAStatusRequestIsDropped(t *testing.T) {
	request, err := newPreparedRequest(KindStatus, rPayload, rStartLocal, "100", rPreparedAt)
	if err != nil {
		t.Fatal(err)
	}

	if request.DocTypeCode() != "" {
		t.Errorf("docTypeCode = %q", request.DocTypeCode())
	}
}

// Java's two cases are null and ""; "" is Go's absent, so the second is a whitespace-only code (the Java case
// passes " " as well).
func TestPreparedRequest_aSubmissionNeedsTheDocumentKindsCode(t *testing.T) {
	for _, code := range []string{"", " "} {
		_, err := newPreparedRequest(KindSubmit, rPayload, rStartLocal, code, rPreparedAt)
		rIsInvalidArgument(t, err)
	}
}

func TestPreparedRequest_thePayloadIsCopiedOnTheWayInAndOut(t *testing.T) {
	bytes := append([]byte(nil), rPayload...)
	request, err := newPreparedRequest(KindSubmit, bytes, rStartLocal, "100", rPreparedAt)
	if err != nil {
		t.Fatal(err)
	}

	bytes[0] = 'X'
	request.Payload()[1] = 'X'

	if string(request.Payload()) != string(rPayload) {
		t.Errorf("payload = %s", request.Payload())
	}
}

func TestPreparedRequest_theTimestampKeepsWholeSeconds(t *testing.T) {
	withFraction := rStartLocal
	withFraction.Nanosecond = 789_000_000
	request, err := newPreparedRequest(KindStatus, rPayload, withFraction, "", rPreparedAt)
	if err != nil {
		t.Fatal(err)
	}

	if request.RequestTimestamp() != rStartLocal {
		t.Errorf("requestTimestamp = %v", request.RequestTimestamp())
	}
}

func TestPreparedRequest_itExpiresFourMinutesAfterItWasPrepared(t *testing.T) {
	request := rPreparedSubmit(t)

	if want := rPreparedAt.Add(4 * time.Minute); !request.ExpiresAt().Equal(want) {
		t.Errorf("expiresAt = %v, want %v", request.ExpiresAt(), want)
	}
	if request.IsExpired(rPreparedAt) {
		t.Error("expired when prepared")
	}
	if request.IsExpired(request.ExpiresAt().Add(-time.Nanosecond)) {
		t.Error("expired a nanosecond early")
	}
	if !request.IsExpired(request.ExpiresAt()) {
		t.Error("not expired at expiresAt")
	}
	if !request.IsExpired(request.ExpiresAt().Add(time.Second)) {
		t.Error("not expired a second after expiresAt")
	}
}

func TestPreparedRequest_itRoundTripsThroughJsonForEveryKind(t *testing.T) {
	for _, request := range []*PreparedRequest{rPreparedSubmit(t), rPreparedStatus(t), rPreparedHistory(t)} {
		restored, err := PreparedRequestFromJSON(request.ToJSON())
		if err != nil {
			t.Fatal(err)
		}

		if !restored.Equal(request) {
			t.Errorf("%v is not equal to %v", restored, request)
		}
		if string(restored.Payload()) != string(rPayload) {
			t.Errorf("payload = %s", restored.Payload())
		}
		if !restored.ExpiresAt().Equal(request.ExpiresAt()) {
			t.Errorf("expiresAt = %v", restored.ExpiresAt())
		}
	}
}

func TestPreparedRequest_theJsonIsReadable(t *testing.T) {
	json := rParseObject(t, rPreparedSubmit(t).ToJSON())

	wantKeys := []string{"kind", "payload", "requestTimestamp", "docTypeCode", "preparedAt", "expiresAt"}
	if !reflect.DeepEqual(json.Keys(), wantKeys) {
		t.Errorf("keys = %v, want %v", json.Keys(), wantKeys)
	}
	if got := rString(t, json, "kind"); got != "SUBMIT" {
		t.Errorf("kind = %s", got)
	}
	decoded, err := base64.StdEncoding.DecodeString(rString(t, json, "payload"))
	if err != nil || string(decoded) != string(rPayload) {
		t.Errorf("payload = %s (%v)", decoded, err)
	}
	for key, want := range map[string]string{
		"requestTimestamp": "2026-01-05T12:00:00",
		"docTypeCode":      "100",
		"preparedAt":       "2026-01-05T11:00:00.250Z",
		"expiresAt":        "2026-01-05T11:04:00.250Z",
	} {
		if got := rString(t, json, key); got != want {
			t.Errorf("%s = %s, want %s", key, got, want)
		}
	}
	docTypeCode, _ := rParseObject(t, rPreparedStatus(t).ToJSON()).Get("docTypeCode")
	if docTypeCode != (jsontree.Null{}) {
		t.Errorf("docTypeCode of a status request = %v, want null", docTypeCode)
	}
}

func TestPreparedRequest_aStoredExpiryCannotLengthenTheLife(t *testing.T) {
	stored := rParseObject(t, rPreparedStatus(t).ToJSON())
	extended := jsontree.Write(jsontree.NewObject().
		Put("kind", jsontree.String(rString(t, stored, "kind"))).
		Put("payload", jsontree.String(rString(t, stored, "payload"))).
		Put("requestTimestamp", jsontree.String(rString(t, stored, "requestTimestamp"))).
		Put("docTypeCode", jsontree.Null{}).
		Put("preparedAt", jsontree.String(rString(t, stored, "preparedAt"))).
		Put("expiresAt", jsontree.String("2099-01-01T00:00:00Z")))

	restored, err := PreparedRequestFromJSON(extended)
	if err != nil {
		t.Fatal(err)
	}

	if !restored.ExpiresAt().Equal(rPreparedStatus(t).ExpiresAt()) {
		t.Errorf("expiresAt = %v", restored.ExpiresAt())
	}
}

// Java's asSubmit, asStatus and asStatusHistory check the kind of a PreparedRequest<?> that fromJson restored.
// Go's PreparedRequest is not generic: Kind says which call it is, so the equivalent is that the kind survives
// the round trip and names itself as the JSON does.
func TestPreparedRequest_theTypedViewsCheckTheKind(t *testing.T) {
	for _, tc := range []struct {
		request *PreparedRequest
		kind    Kind
		name    string
	}{
		{rPreparedSubmit(t), KindSubmit, "SUBMIT"},
		{rPreparedStatus(t), KindStatus, "STATUS"},
		{rPreparedHistory(t), KindStatusHistory, "STATUS_HISTORY"},
	} {
		restored, err := PreparedRequestFromJSON(tc.request.ToJSON())
		if err != nil {
			t.Fatal(err)
		}
		if restored.Kind() != tc.kind || restored.Kind().String() != tc.name {
			t.Errorf("kind = %v (%s), want %s", restored.Kind(), restored.Kind().String(), tc.name)
		}
	}
	if Kind(0).String() != "null" {
		t.Errorf("the zero kind is %s", Kind(0).String())
	}
}

func TestPreparedRequest_jsonThatIsNotAPreparedRequestIsRefused(t *testing.T) {
	valid := rPreparedSubmit(t).ToJSON()
	malformed := []string{
		"",
		"not json",
		"[]",
		"{}",
		strings.Replace(valid, `"SUBMIT"`, `"SEND"`, 1),
		strings.Replace(valid, `"kind":"SUBMIT",`, "", 1),
		regexp.MustCompile(`"payload":"[^"]*"`).ReplaceAllString(valid, `"payload":"***"`),
		strings.Replace(valid, `"requestTimestamp":"2026-01-05T12:00:00"`, `"requestTimestamp":"yesterday"`, 1),
		strings.Replace(valid, `"preparedAt":"2026-01-05T11:00:00.250Z"`, `"preparedAt":"2026-01-05"`, 1),
		strings.Replace(valid, `"docTypeCode":"100"`, `"docTypeCode":null`, 1),
	}

	for _, json := range malformed {
		t.Run(fmt.Sprintf("%.40s", json), func(t *testing.T) {
			_, err := PreparedRequestFromJSON(json)

			rIsInvalidArgument(t, err)
			if err == nil || !strings.HasPrefix(err.Error(), "Not a prepared request") {
				t.Errorf("json %s: error = %v", json, err)
			}
		})
	}
	// Java also refuses a null string with a NullPointerException; Go has no null string.
}

func TestPreparedRequest_equalityIsByContentAndTheStringHasNoPayloadBytes(t *testing.T) {
	same, err := newPreparedRequest(KindSubmit, append([]byte(nil), rPayload...), rStartLocal, "100", rPreparedAt)
	if err != nil {
		t.Fatal(err)
	}
	otherPayload, err := newPreparedRequest(KindSubmit, []byte("{}"), rStartLocal, "100", rPreparedAt)
	if err != nil {
		t.Fatal(err)
	}
	submit := rPreparedSubmit(t)

	if !submit.Equal(same) {
		t.Error("equal content is not equal")
	}
	if submit.Equal(otherPayload) || submit.Equal(rPreparedStatus(t)) || submit.Equal(nil) {
		t.Error("different content is equal")
	}
	text := submit.String()
	for _, part := range []string{"SUBMIT", "100", "2026-01-05T12:00", fmt.Sprintf("%d bytes", len(rPayload))} {
		if !strings.Contains(text, part) {
			t.Errorf("String() = %s does not contain %s", text, part)
		}
	}
	for _, part := range []string{`requestTimestamp":`, base64.StdEncoding.EncodeToString(rPayload)} {
		if strings.Contains(text, part) {
			t.Errorf("String() = %s contains %s", text, part)
		}
	}
}

// ---- Go-specific ----

func TestGo_preparedRequestStringOfAStatusRequestNamesNoDocType(t *testing.T) {
	if text := rPreparedStatus(t).String(); !strings.Contains(text, "docTypeCode=null") {
		t.Errorf("String() = %s", text)
	}
}

func TestGo_preparedRequestEqualWithNil(t *testing.T) {
	var none *PreparedRequest
	if !none.Equal(nil) || none.Equal(rPreparedStatus(t)) {
		t.Error("a nil request is equal only to nil")
	}
}

func TestGo_preparedRequestEqualDiffersInEachField(t *testing.T) {
	base := rPreparedSubmit(t)
	later := civil.DateTimeOf(civil.DateOf(2026, time.January, 5), 12, 0, 1, 0)
	for name, other := range map[string]func() (*PreparedRequest, error){
		"timestamp": func() (*PreparedRequest, error) {
			return newPreparedRequest(KindSubmit, rPayload, later, "100", rPreparedAt)
		},
		"docType": func() (*PreparedRequest, error) {
			return newPreparedRequest(KindSubmit, rPayload, rStartLocal, "110", rPreparedAt)
		},
		"preparedAt": func() (*PreparedRequest, error) {
			return newPreparedRequest(KindSubmit, rPayload, rStartLocal, "100", rPreparedAt.Add(time.Second))
		},
	} {
		request, err := other()
		if err != nil {
			t.Fatal(err)
		}
		if base.Equal(request) {
			t.Errorf("requests differing in %s are equal", name)
		}
	}
}

func TestGo_preparedRequestFromJsonRefusesEachMemberMissingOrOfTheWrongType(t *testing.T) {
	valid := rParseObject(t, rPreparedSubmit(t).ToJSON())
	without := func(key string) string {
		object := jsontree.NewObject()
		for _, k := range valid.Keys() {
			if k != key {
				v, _ := valid.Get(k)
				object.Put(k, v)
			}
		}
		return jsontree.Write(object)
	}
	for _, key := range []string{"payload", "requestTimestamp", "preparedAt", "kind"} {
		_, err := PreparedRequestFromJSON(without(key))
		rIsInvalidArgument(t, err)
	}
	object := rParseObject(t, rPreparedSubmit(t).ToJSON())
	object.Put("docTypeCode", jsontree.Number{})
	_, err := PreparedRequestFromJSON(jsontree.Write(object))
	rIsInvalidArgument(t, err)
}
