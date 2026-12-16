package testsupport

import (
	"strings"
	"testing"
)

// The conformance helper must reject what it claims to reject, or a green conformance run proves nothing.

var testAPI = OpenApiSchemaOf(`{
  "servers": [{"url": "https://host.test/root"}],
  "paths": {"/p": {"post": {
    "parameters": [{"name":"X-A","in":"header","required":true},
                   {"name":"X-B","in":"header"}, {"name":"q","in":"query","required":true}],
    "requestBody": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/Thing"}}}},
    "responses": {"200": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/Thing"}}}},
                  "204": {"description": "none"}}}}},
  "components": {"schemas": {
    "Color": {"type": "string", "enum": ["red", "green"]},
    "Thing": {"type": "object", "required": ["id"], "properties": {
      "id": {"type": "integer"}, "name": {"type": "string"}, "on": {"type": "boolean"},
      "price": {"type": "number"}, "day": {"type": "string", "format": "date"},
      "at": {"type": "string", "format": "date-time"}, "color": {"$ref": "#/components/schemas/Color"},
      "tags": {"type": "array", "items": {"type": "string"}},
      "labels": {"type": "object", "additionalProperties": {"type": "array", "items": {"type": "string"}}},
      "child": {"$ref": "#/components/schemas/Thing"}}}}}
}`)

func TestOpenApiSchema_readsTheServerAndTheOperations(t *testing.T) {
	if got := testAPI.ServerPath(); got != "/root" {
		t.Errorf("ServerPath() = %q", got)
	}
	if !testAPI.HasPath("/p") {
		t.Error("HasPath(/p) is false")
	}
	if testAPI.HasPath("/q") {
		t.Error("HasPath(/q) is true")
	}
	if _, ok := testAPI.Operation("POST", "/p"); !ok {
		t.Error("POST /p is not an operation")
	}
	if _, ok := testAPI.Operation("GET", "/p"); ok {
		t.Error("GET /p is an operation")
	}
	if _, ok := testAPI.Operation("POST", "/missing"); ok {
		t.Error("POST /missing is an operation")
	}
}

func TestOpenApiSchema_readsHeadersBodiesAndResponses(t *testing.T) {
	operation, ok := testAPI.Operation("POST", "/p")
	if !ok {
		t.Fatal("POST /p is not an operation")
	}

	if got := testAPI.RequiredHeaders(operation); len(got) != 1 || got[0] != "X-A" {
		t.Errorf("RequiredHeaders = %v, want [X-A]", got)
	}
	if got, ok := testAPI.RequestSchemaName(operation); !ok || got != "Thing" {
		t.Errorf("RequestSchemaName = %q, %v", got, ok)
	}
	if got, ok := testAPI.RequestMediaType(operation); !ok || got != "application/json" {
		t.Errorf("RequestMediaType = %q, %v", got, ok)
	}
	if got, ok := testAPI.ResponseSchemaName(operation, 200); !ok || got != "Thing" {
		t.Errorf("ResponseSchemaName(200) = %q, %v", got, ok)
	}
	if got, ok := testAPI.ResponseSchemaName(operation, 204); ok {
		t.Errorf("ResponseSchemaName(204) = %q, want none", got)
	}
	if got, ok := testAPI.ResponseSchemaName(operation, 500); ok {
		t.Errorf("ResponseSchemaName(500) = %q, want none", got)
	}
}

func TestOpenApiSchema_anOperationWithoutParametersOrABodyDeclaresNone(t *testing.T) {
	bare := OpenApiSchemaOf(`{"servers":[{"url":"https://h.test/x"}],"paths":{"/g":{"get":{"responses":{}}}},
 "components":{"schemas":{}}}`)
	operation, ok := bare.Operation("GET", "/g")
	if !ok {
		t.Fatal("GET /g is not an operation")
	}

	if got := bare.RequiredHeaders(operation); len(got) != 0 {
		t.Errorf("RequiredHeaders = %v, want none", got)
	}
	if got, ok := bare.RequestSchemaName(operation); ok {
		t.Errorf("RequestSchemaName = %q, want none", got)
	}
	if got, ok := bare.RequestMediaType(operation); ok {
		t.Errorf("RequestMediaType = %q, want none", got)
	}
}

func TestOpenApiSchema_aConformingBodyHasNoViolationsAndNullIsAcceptedWhereNotRequired(t *testing.T) {
	if got := testAPI.Validate("Thing", `{"id": 3, "name": "n", "on": true, "price": 1.5, "day": "2026-05-20",
 "at": "2026-05-20T01:02:03", "color": "red", "tags": ["a"], "labels": {"k": ["v"]}, "child": {"id": 4},
 "extra": 1, "name2": null}`); len(got) != 0 {
		t.Errorf("violations = %v", got)
	}
	if got := testAPI.Validate("Thing",
		`{"id": 1, "name": null, "child": null, "at": "2026-05-20T01:02:03Z"}`); len(got) != 0 {
		t.Errorf("violations = %v", got)
	}
}

func TestOpenApiSchema_aWrongTypeIsAViolation(t *testing.T) {
	for _, body := range []string{`{"id": 1.5}`, `{"id": 1, "name": 4}`, `{"id": 1, "on": "yes"}`,
		`{"id": 1, "price": "1"}`, `{"id": 1, "tags": "a"}`, `{"id": 1, "child": []}`, `[]`} {
		if got := testAPI.Validate("Thing", body); len(got) != 1 {
			t.Errorf("%s: violations = %v, want exactly one", body, got)
		}
	}
}

func TestOpenApiSchema_aNestedViolationIsFoundAndLocated(t *testing.T) {
	got := testAPI.Validate("Thing", `{"id": 1, "tags": ["a", 2], "child": {"id": "x"}}`)
	if !anyStartsWith(got, "$.tags[1]") || !anyStartsWith(got, "$.child.id") {
		t.Errorf("violations = %v, want one at $.tags[1] and one at $.child.id", got)
	}
	got = testAPI.Validate("Thing", `{"id": 1, "labels": {"k": [1]}}`)
	if !anyStartsWith(got, "$.labels.k[0]") {
		t.Errorf("violations = %v, want one at $.labels.k[0]", got)
	}
}

func TestOpenApiSchema_anEnumFormatAndRequiredMemberAreChecked(t *testing.T) {
	for _, body := range []string{`{"id": 1, "color": "blue"}`, `{"id": 1, "day": "20/05/2026"}`,
		`{"id": 1, "at": "later"}`, `{}`, `{"id": null}`} {
		if got := testAPI.Validate("Thing", body); len(got) != 1 {
			t.Errorf("%s: violations = %v, want exactly one", body, got)
		}
	}
}

func TestOpenApiSchema_anUnsupportedTypeOrReferenceIsRefusedLoudly(t *testing.T) {
	odd := OpenApiSchemaOf(`{"servers":[{"url":"https://h.test"}],"paths":{},
 "components":{"schemas":{"A":{"type":"null"},"B":{"$ref":"#/definitions/X"}}}}`)

	requirePanic(t, func() { odd.Validate("A", "1") }, "Unsupported schema type")
	requirePanic(t, func() { odd.Validate("B", "1") }, "Unsupported $ref")
}

func TestOpenApiSchema_aMissingResourceIsRefused(t *testing.T) {
	requirePanic(t, func() { LoadOpenApiSchema("../../../testdata/ujp/none.json") }, "No resource")
}

func TestGo_theBundledDescriptionLoads(t *testing.T) {
	api := LoadOpenApiSchema("../../../testdata/ujp/einvoice-api-test-description.json")
	if got := api.ServerPath(); got != "/einvoice_api" {
		t.Errorf("ServerPath() = %q", got)
	}
}

func TestGo_aServerlessOrUnreadableDescriptionIsRefused(t *testing.T) {
	requirePanic(t, func() { OpenApiSchemaOf(`[]`) }, "JSON object")
	requirePanic(t, func() { OpenApiSchemaOf(`{`) }, "")
	requirePanic(t, func() { OpenApiSchemaOf(`{"servers":[]}`).ServerPath() }, "no server")
	if got := OpenApiSchemaOf(`{"servers":[{"url":"/relative"}]}`).ServerPath(); got != "/relative" {
		t.Errorf("ServerPath() = %q", got)
	}
}

func anyStartsWith(violations []string, prefix string) bool {
	for _, v := range violations {
		if strings.HasPrefix(v, prefix) {
			return true
		}
	}
	return false
}

func requirePanic(t *testing.T, f func(), contains string) {
	t.Helper()
	defer func() {
		t.Helper()
		r := recover()
		if r == nil {
			t.Fatal("expected a panic")
		}
		if message := panicText(r); !strings.Contains(message, contains) {
			t.Errorf("panic %q does not contain %q", message, contains)
		}
	}()
	f()
}

func panicText(r any) string {
	switch v := r.(type) {
	case string:
		return v
	case error:
		return v.Error()
	}
	return "unprintable panic"
}
