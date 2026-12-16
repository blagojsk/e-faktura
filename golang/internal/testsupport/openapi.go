package testsupport

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/internal/jsontree"
)

const schemaPrefix = "#/components/schemas/"

// OpenApiSchema is a small OpenAPI 3.1 reader and JSON Schema checker for tests, so the committed test description
// needs no test dependency: the Go port of the Java suite's OpenApiSchema. It reads $ref, type, properties,
// required, items, additionalProperties, enum and the date and date-time formats, and nothing else.
//
// Two leniencies, both because the shapes D1 shows need them (see testdata/ujp/README.md): a JSON null is
// accepted for any member that is not required, and a member the schema does not declare is accepted. What it
// checks is therefore a member's type, format and enum, and the presence of a required member, which this
// description rarely declares.
//
// Like every fixture here it panics on what it cannot read (the Java class throws IllegalStateException): a
// description it cannot read is a broken test, not a case under test.
type OpenApiSchema struct {
	root *jsontree.Object
}

// LoadOpenApiSchema reads the description at path.
func LoadOpenApiSchema(path string) *OpenApiSchema {
	data, err := os.ReadFile(path)
	if err != nil {
		panic(fmt.Sprintf("No resource %s: %v", path, err))
	}
	return OpenApiSchemaOf(string(data))
}

// OpenApiSchemaOf reads the description in json.
func OpenApiSchemaOf(json string) *OpenApiSchema {
	value, err := jsontree.Parse(json)
	if err != nil {
		panic(err)
	}
	root, ok := value.(*jsontree.Object)
	if !ok {
		panic("an OpenAPI description is a JSON object")
	}
	return &OpenApiSchema{root: root}
}

// ServerPath is the path of the first server, for example /einvoice_api: the root every path is relative to.
func (s *OpenApiSchema) ServerPath() string {
	servers, _ := member(s.root, "servers").(jsontree.Array)
	if len(servers) == 0 {
		panic("the description declares no server")
	}
	server, ok := servers[0].(*jsontree.Object)
	if !ok {
		panic("a server is a JSON object")
	}
	rest := mustString(server, "url")
	if i := strings.Index(rest, "://"); i >= 0 {
		rest = rest[i+3:]
		if slash := strings.Index(rest, "/"); slash >= 0 {
			rest = rest[slash:]
		} else {
			rest = ""
		}
	}
	return rest
}

// HasPath reports whether the description declares pathBelowServer.
func (s *OpenApiSchema) HasPath(pathBelowServer string) bool {
	return mustObject(s.root, "paths").Has(pathBelowServer)
}

// Operation is the operation for method at pathBelowServer, and false when there is none.
func (s *OpenApiSchema) Operation(method, pathBelowServer string) (*jsontree.Object, bool) {
	path, ok := member(mustObject(s.root, "paths"), pathBelowServer).(*jsontree.Object)
	if !ok {
		return nil, false
	}
	operation, ok := member(path, strings.ToLower(method)).(*jsontree.Object)
	return operation, ok
}

// RequiredHeaders are the names of the header parameters the operation declares required.
func (s *OpenApiSchema) RequiredHeaders(operation *jsontree.Object) []string {
	headers := []string{}
	parameters, _ := member(operation, "parameters").(jsontree.Array)
	for _, item := range parameters {
		parameter, ok := item.(*jsontree.Object)
		if !ok {
			panic("a parameter is a JSON object")
		}
		required, _ := member(parameter, "required").(jsontree.Bool)
		if mustString(parameter, "in") == "header" && bool(required) {
			headers = append(headers, mustString(parameter, "name"))
		}
	}
	return headers
}

// ResponseSchemaName is the name of the component schema the operation declares for httpStatus, and false when it
// declares none.
func (s *OpenApiSchema) ResponseSchemaName(operation *jsontree.Object, httpStatus int) (string, bool) {
	response, ok := member(mustObject(operation, "responses"), strconv.Itoa(httpStatus)).(*jsontree.Object)
	if !ok {
		return "", false
	}
	return mediaSchemaName(response)
}

// RequestSchemaName is the name of the component schema the operation declares for its request body, and false
// when it declares none.
func (s *OpenApiSchema) RequestSchemaName(operation *jsontree.Object) (string, bool) {
	body, ok := member(operation, "requestBody").(*jsontree.Object)
	if !ok {
		return "", false
	}
	return mediaSchemaName(body)
}

// RequestMediaType is the first media type the operation's request body declares, and false when it has no body.
func (s *OpenApiSchema) RequestMediaType(operation *jsontree.Object) (string, bool) {
	body, ok := member(operation, "requestBody").(*jsontree.Object)
	if !ok {
		return "", false
	}
	return mustObject(body, "content").Keys()[0], true
}

// Schema is the component schema called name.
func (s *OpenApiSchema) Schema(name string) *jsontree.Object {
	return mustObject(mustObject(mustObject(s.root, "components"), "schemas"), name)
}

// Validate lists every violation of the named component schema by the JSON in json; empty when it conforms.
func (s *OpenApiSchema) Validate(schemaName, json string) []string {
	instance, err := jsontree.Parse(json)
	if err != nil {
		panic(err)
	}
	return s.ValidateValue(schemaName, instance)
}

// ValidateValue lists every violation of the named component schema by instance; empty when it conforms.
func (s *OpenApiSchema) ValidateValue(schemaName string, instance jsontree.Value) []string {
	violations := []string{}
	s.check(s.Schema(schemaName), instance, "$", false, &violations)
	return violations
}

func (s *OpenApiSchema) check(schema *jsontree.Object, instance jsontree.Value, at string, required bool,
	violations *[]string) {
	resolved := s.resolve(schema)
	if _, isNull := instance.(jsontree.Null); isNull {
		if required {
			*violations = append(*violations, at+": null where the schema requires a value")
		}
		return
	}
	if typ, ok := resolved.Get("type"); ok {
		checkType(string(typ.(jsontree.String)), instance, at, violations)
	}
	if values, ok := resolved.Get("enum"); ok {
		if !slices.ContainsFunc(values.(jsontree.Array), func(v jsontree.Value) bool {
			return jsontree.Write(v) == jsontree.Write(instance)
		}) {
			*violations = append(*violations, at+": "+jsontree.Write(instance)+" is not in the enum")
		}
	}
	if format, ok := resolved.Get("format"); ok {
		checkFormat(string(format.(jsontree.String)), instance, at, violations)
	}
	switch instance := instance.(type) {
	case *jsontree.Object:
		s.checkObject(resolved, instance, at, violations)
	case jsontree.Array:
		if items, ok := member(resolved, "items").(*jsontree.Object); ok {
			for i, item := range instance {
				s.check(items, item, at+"["+strconv.Itoa(i)+"]", false, violations)
			}
		}
	}
}

func (s *OpenApiSchema) checkObject(schema, object *jsontree.Object, at string, violations *[]string) {
	var required []string
	if names, ok := member(schema, "required").(jsontree.Array); ok {
		for _, name := range names {
			required = append(required, string(name.(jsontree.String)))
		}
	}
	for _, name := range required {
		if !object.Has(name) {
			*violations = append(*violations, at+"."+name+": required member is missing")
		}
	}
	properties, _ := member(schema, "properties").(*jsontree.Object)
	additional, _ := member(schema, "additionalProperties").(*jsontree.Object)
	for _, name := range object.Keys() {
		value, _ := object.Get(name)
		if property, ok := member(properties, name).(*jsontree.Object); ok {
			s.check(property, value, at+"."+name, slices.Contains(required, name), violations)
		} else if additional != nil {
			s.check(additional, value, at+"."+name, false, violations)
		}
	}
}

func checkType(typ string, instance jsontree.Value, at string, violations *[]string) {
	var ok bool
	switch typ {
	case "object":
		_, ok = instance.(*jsontree.Object)
	case "array":
		_, ok = instance.(jsontree.Array)
	case "string":
		_, ok = instance.(jsontree.String)
	case "number":
		_, ok = instance.(jsontree.Number)
	case "integer":
		n, isNumber := instance.(jsontree.Number)
		ok = isNumber && n.Value.StripTrailingZeros().Scale() <= 0
	case "boolean":
		_, ok = instance.(jsontree.Bool)
	default:
		panic("Unsupported schema type " + typ)
	}
	if !ok {
		*violations = append(*violations, at+": "+jsontree.Write(instance)+" is not a "+typ)
	}
}

func checkFormat(format string, instance jsontree.Value, at string, violations *[]string) {
	text, isString := instance.(jsontree.String)
	if !isString {
		return
	}
	var err error
	switch format {
	case "date":
		_, err = civil.ParseDate(string(text))
	case "date-time":
		if _, err = civil.ParseDateTime(string(text)); err != nil {
			_, err = civil.ParseInstant(string(text))
		}
	}
	if err != nil {
		*violations = append(*violations, at+": "+jsontree.Write(instance)+" is not a "+format)
	}
}

func (s *OpenApiSchema) resolve(schema *jsontree.Object) *jsontree.Object {
	if schema.Has("$ref") {
		return s.Schema(schemaNameOf(schema))
	}
	return schema
}

// mediaSchemaName is the name of the component schema of the first media type holder declares.
func mediaSchemaName(holder *jsontree.Object) (string, bool) {
	content, ok := member(holder, "content").(*jsontree.Object)
	if !ok || content.Len() == 0 {
		return "", false
	}
	media, ok := member(content, content.Keys()[0]).(*jsontree.Object)
	if !ok {
		panic("a media type is a JSON object")
	}
	schema, ok := member(media, "schema").(*jsontree.Object)
	if !ok {
		return "", false
	}
	return schemaNameOf(schema), true
}

func schemaNameOf(referencing *jsontree.Object) string {
	ref := mustString(referencing, "$ref")
	if !strings.HasPrefix(ref, schemaPrefix) {
		panic("Unsupported $ref " + ref)
	}
	return strings.TrimPrefix(ref, schemaPrefix)
}

// member is the member of o called key, or nil when o is nil or has none.
func member(o *jsontree.Object, key string) jsontree.Value {
	if o == nil {
		return nil
	}
	v, _ := o.Get(key)
	return v
}

func mustObject(o *jsontree.Object, key string) *jsontree.Object {
	object, err := o.GetObject(key)
	if err != nil {
		panic(err)
	}
	return object
}

func mustString(o *jsontree.Object, key string) string {
	s, err := o.GetString(key)
	if err != nil {
		panic(err)
	}
	return s
}
