package jsontree_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/internal/jsontree"
)

func num(s string) jsontree.Number { return jsontree.Number{Value: decimal.MustParse(s)} }

func parse(t *testing.T, text string) jsontree.Value {
	t.Helper()
	v, err := jsontree.Parse(text)
	if err != nil {
		t.Fatalf("Parse(%q): %v", text, err)
	}
	return v
}

func asObject(t *testing.T, v jsontree.Value) *jsontree.Object {
	t.Helper()
	o, ok := v.(*jsontree.Object)
	if !ok {
		t.Fatalf("%T is not an object", v)
	}
	return o
}

// wantJSONError asserts err is a *jsontree.Error, the counterpart of JsonException.
func wantJSONError(t *testing.T, err error) *jsontree.Error {
	t.Helper()
	var je *jsontree.Error
	if !errors.As(err, &je) {
		t.Fatalf("error = %v (%T), want a *jsontree.Error", err, err)
	}
	return je
}

func TestJsonRoundTrip_writesAndReparsesAnObject(t *testing.T) {
	original := jsontree.NewObject().
		Put("name", jsontree.String("Skopje \"Center\"")).
		Put("amount", num("236.00")).
		Put("active", jsontree.Bool(true)).
		Put("nested", jsontree.NewObject().Put("inner", jsontree.String("value"))).
		Put("tags", jsontree.Array{jsontree.String("a"), jsontree.String("b")}).
		Put("missing", nil)

	written := jsontree.Write(original)
	// The members keep the order they were added in, and a nil value is written as null.
	const want = `{"name":"Skopje \"Center\"","amount":236.00,"active":true,"nested":{"inner":"value"},` +
		`"tags":["a","b"],"missing":null}`
	if written != want {
		t.Errorf("Write = %s, want %s", written, want)
	}

	object := asObject(t, parse(t, written))
	if got, err := object.GetString("name"); err != nil || got != "Skopje \"Center\"" {
		t.Errorf("name = %q, %v", got, err)
	}
	amount, _ := object.Get("amount")
	if n, ok := amount.(jsontree.Number); !ok || n.Value.Cmp(decimal.MustParse("236.00")) != 0 {
		t.Errorf("amount = %v", amount)
	}
	nested, err := object.GetObject("nested")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := nested.GetString("inner"); err != nil || got != "value" {
		t.Errorf("inner = %q, %v", got, err)
	}
	tags, _ := object.Get("tags")
	if items, ok := tags.(jsontree.Array); !ok || len(items) != 2 {
		t.Errorf("tags = %v, want an array of 2", tags)
	}
	if missing, ok := object.Get("missing"); !ok || missing != (jsontree.Null{}) {
		t.Errorf("missing = %v, %v; want the JSON null", missing, ok)
	}
}

func TestJsonRoundTrip_escapesControlCharactersAndBackslashes(t *testing.T) {
	in := "line1\nline2\ttab\\backslash"
	written := jsontree.Write(jsontree.String(in))
	if written != `"line1\nline2\ttab\\backslash"` {
		t.Errorf("Write = %s", written)
	}
	if got := parse(t, written); got != jsontree.String(in) {
		t.Errorf("reparsed %q, want %q", got, in)
	}
}

func TestJsonRoundTrip_writesNumbersInPlainNotationNeverScientific(t *testing.T) {
	written := jsontree.Write(num("0.00000001"))
	if strings.ContainsAny(written, "Ee") {
		t.Errorf("Write = %s, must not use an exponent", written)
	}
	if written != "0.00000001" {
		t.Errorf("Write = %s", written)
	}
	if got := jsontree.Write(num("1E+3")); got != "1000" {
		t.Errorf("Write(1E+3) = %s, want 1000", got)
	}
}

func TestJsonRoundTrip_parsesAllPrimitiveLiterals(t *testing.T) {
	cases := []struct {
		text string
		want jsontree.Value
	}{
		{"true", jsontree.Bool(true)},
		{"false", jsontree.Bool(false)},
		{"null", jsontree.Null{}},
		{"42", num("42")},
		{"-3.5e2", num("-3.5e2")},
		{"[]", jsontree.Array{}},
		{"{}", jsontree.NewObject()},
	}
	for _, c := range cases {
		t.Run(c.text, func(t *testing.T) {
			if got := parse(t, c.text); !reflect.DeepEqual(got, c.want) {
				t.Errorf("Parse(%q) = %#v, want %#v", c.text, got, c.want)
			}
		})
	}
}

func TestJsonRoundTrip_rejectsTrailingContent(t *testing.T) {
	_, err := jsontree.Parse("{}garbage")
	wantJSONError(t, err)
}

func TestJsonRoundTrip_rejectsUnterminatedString(t *testing.T) {
	_, err := jsontree.Parse("\"unterminated")
	wantJSONError(t, err)
}

func TestJsonRoundTrip_rejectsMalformedObject(t *testing.T) {
	_, err := jsontree.Parse("{\"a\":1,}")
	wantJSONError(t, err)
}

// Java's getNumber has no Go counterpart: a wrong-typed member is shown with GetObject and GetString here.
func TestJsonRoundTrip_objectAccessorsThrowOnMissingOrWrongType(t *testing.T) {
	object := jsontree.NewObject().Put("a", jsontree.String("text"))

	_, err := object.GetObject("a")
	wantJSONError(t, err)
	_, err = object.GetString("missing")
	wantJSONError(t, err)
	_, err = object.GetObject("missing")
	wantJSONError(t, err)
	_, err = jsontree.NewObject().Put("a", num("1")).GetString("a")
	wantJSONError(t, err)
}

func TestJsonRoundTrip_getOptionalStringReturnsNullForAbsentOrJsonNull(t *testing.T) {
	object := jsontree.NewObject().Put("present", jsontree.String("value")).Put("explicitNull", nil)

	if got, ok, err := object.GetOptionalString("present"); err != nil || !ok || got != "value" {
		t.Errorf("present = %q, %v, %v", got, ok, err)
	}
	if got, ok, err := object.GetOptionalString("explicitNull"); err != nil || ok || got != "" {
		t.Errorf("explicitNull = %q, %v, %v; want absent", got, ok, err)
	}
	if got, ok, err := object.GetOptionalString("absent"); err != nil || ok || got != "" {
		t.Errorf("absent = %q, %v, %v; want absent", got, ok, err)
	}
}

func TestJsonRoundTrip_parseStrictRefusesARepeatedMemberNameAtAnyDepth(t *testing.T) {
	_, err := jsontree.ParseStrict(`{"a":1,"a":2}`)
	if je := wantJSONError(t, err); !strings.Contains(je.Message, "'a'") {
		t.Errorf("message = %q, want it to name 'a'", je.Message)
	}
	_, err = jsontree.ParseStrict(`{"o":{"b":1,"b":null}}`)
	if je := wantJSONError(t, err); !strings.Contains(je.Message, "'b'") {
		t.Errorf("message = %q, want it to name 'b'", je.Message)
	}
	// A repeated name in an object inside an array is found too.
	_, err = jsontree.ParseStrict(`[{"c":1,"c":2}]`)
	wantJSONError(t, err)
}

func TestJsonRoundTrip_parseKeepsTheLastOfARepeatedMemberSoAGatewayAnswerStaysReadable(t *testing.T) {
	object := asObject(t, parse(t, `{"a":1,"a":2}`))
	a, _ := object.Get("a")
	if n, ok := a.(jsontree.Number); !ok || n.Value.Cmp(decimal.MustParse("2")) != 0 {
		t.Errorf("a = %v, want 2", a)
	}
	if object.Len() != 1 {
		t.Errorf("Len = %d, want 1", object.Len())
	}
}

// The parser has an explicit depth limit, as Java's does, and says so with Error.TooDeep.
func TestGo_aDocumentNestedBeyondTheLimitIsRefusedNotOverflowed(t *testing.T) {
	for _, open := range []string{"[", `{"a":`} {
		over := strings.Repeat(open, jsontree.MaxDepth+1)
		_, err := jsontree.Parse(over)
		if je := wantJSONError(t, err); !je.TooDeep {
			t.Errorf("%q nested %d deep: error %q is not TooDeep", open, jsontree.MaxDepth+1, je.Message)
		}
	}
	// Exactly at the limit the nesting is still read.
	atLimit := strings.Repeat("[", jsontree.MaxDepth) + strings.Repeat("]", jsontree.MaxDepth)
	if _, err := jsontree.Parse(atLimit); err != nil {
		t.Errorf("nesting of %d levels: %v", jsontree.MaxDepth, err)
	}
}

func TestGo_syntaxErrorsAreNotTooDeep(t *testing.T) {
	_, err := jsontree.Parse("[")
	if je := wantJSONError(t, err); je.TooDeep {
		t.Error("an unterminated array is not TooDeep")
	}
}

func TestGo_malformedTextIsRefused(t *testing.T) {
	cases := []struct{ text, why string }{
		{"", "empty input"},
		{"   ", "only whitespace"},
		{"[1,", "array cut after a comma"},
		{"[1", "array cut after an item"},
		{"[1 2]", "items without a comma"},
		{"[1,]", "trailing comma in an array"},
		{"{", "object cut after the brace"},
		{`{"a"`, "object cut after a name"},
		{`{"a":`, "object cut after a colon"},
		{`{"a" 1}`, "no colon"},
		{`{"a":1`, "object cut after a member"},
		{`{"a":1 "b":2}`, "members without a comma"},
		{`{a:1}`, "an unquoted name"},
		{`{1:1}`, "a numeric name"},
		{`"\q"`, "an unknown escape"},
		{`"\`, "an escape cut off"},
		{`"\u12"`, "a truncated unicode escape"},
		{`"\u12g4"`, "a non-hex unicode escape"},
		{"tru", "a cut literal"},
		{"truex", "a literal with trailing content"},
		{"fals", "a cut false"},
		{"nul", "a cut null"},
		{"nulL", "a miscased null"},
		{"x", "a stray letter"},
		{"-", "a bare minus"},
		{"-x", "a minus without digits"},
		{"1e", "an exponent without digits"},
		{"1e+", "a signed exponent without digits"},
		{".", "a bare point"},
		{"@", "a symbol"},
	}
	for _, c := range cases {
		t.Run(c.why, func(t *testing.T) {
			for name, parse := range map[string]func(string) (jsontree.Value, error){
				"Parse": jsontree.Parse, "ParseStrict": jsontree.ParseStrict,
			} {
				v, err := parse(c.text)
				if err == nil {
					t.Fatalf("%s(%q) = %#v, want a refusal", name, c.text, v)
				}
				wantJSONError(t, err)
			}
		})
	}
}

func TestGo_theParserReadsWhatTheJavaOneReads(t *testing.T) {
	cases := []struct {
		text string
		want jsontree.Value
	}{
		{" \t\r\n [ 1 , 2 ] \n", jsontree.Array{num("1"), num("2")}},
		{`"a\"b\\c\/d\b\f\n\r\t"`, jsontree.String("a\"b\\c/d\b\f\n\r\t")},
		{"\"\x5Cu0041\x5Cu00e9\x5Cu00E9\"", jsontree.String("A\xc3\xa9\xc3\xa9")},
		// A surrogate pair is combined into one code point.
		{"\"\x5Cud83d\x5Cude00\"", jsontree.String("\xf0\x9f\x98\x80")},
		{"\"\xe2\x82\xac and \xe6\x97\xa5\xe6\x9c\xac\"", jsontree.String("\xe2\x82\xac and \xe6\x97\xa5\xe6\x9c\xac")},
		{"0", num("0")},
		{"-0.50", num("-0.50")},
		{"1E+3", num("1E+3")},
		{"12.5e-2", num("12.5e-2")},
		{`""`, jsontree.String("")},
		{`[[],{}]`, jsontree.Array{jsontree.Array{}, jsontree.NewObject()}},
		{`[true,false,null]`, jsontree.Array{jsontree.Bool(true), jsontree.Bool(false), jsontree.Null{}}},
	}
	for _, c := range cases {
		t.Run(c.text, func(t *testing.T) {
			if got := parse(t, c.text); !reflect.DeepEqual(got, c.want) {
				t.Errorf("Parse(%q) = %#v, want %#v", c.text, got, c.want)
			}
		})
	}
}

func TestGo_aLoneSurrogateEscapeIsReplacedNotRefused(t *testing.T) {
	// Java's parser appends a lone UTF-16 surrogate; a Go string cannot hold one, so it becomes U+FFFD.
	if got := parse(t, `"a\ud83dz"`); got != jsontree.String("a\xef\xbf\xbdz") {
		t.Errorf("got %q", got)
	}
}

func TestGo_writeEscapesLowControlsAndLeavesTheRestAlone(t *testing.T) {
	in := "\x00\x01\b\f\r\x1f <>&'/\xc3\xa9\xe2\x82\xac\xf0\x9f\x98\x80\xe2\x80\xa8"
	got := jsontree.Write(jsontree.String(in))
	const want = `"\u0000\u0001\b\f\r\u001f <>&'/` + "\xc3\xa9\xe2\x82\xac\xf0\x9f\x98\x80\xe2\x80\xa8" + `"`
	if got != want {
		t.Errorf("Write = %s, want %s", got, want)
	}
	if back := parse(t, got); back != jsontree.String(in) {
		t.Errorf("round trip lost the text: %q", back)
	}
}

func TestGo_writeRendersEveryValueKind(t *testing.T) {
	cases := []struct {
		v    jsontree.Value
		want string
	}{
		{jsontree.Bool(true), "true"},
		{jsontree.Bool(false), "false"},
		{jsontree.Null{}, "null"},
		{jsontree.Array{}, "[]"},
		{jsontree.NewObject(), "{}"},
		{jsontree.Array{num("1.0"), jsontree.Null{}, jsontree.Array{jsontree.Bool(false)}}, "[1.0,null,[false]]"},
		{num("-0.05"), "-0.05"},
		{jsontree.NewObject().Put(`k"ey`, jsontree.String("v")), `{"k\"ey":"v"}`},
	}
	for _, c := range cases {
		if got := jsontree.Write(c.v); got != c.want {
			t.Errorf("Write(%#v) = %s, want %s", c.v, got, c.want)
		}
	}
}

func TestGo_aNumberKeepsItsScaleThroughAParseAndAWrite(t *testing.T) {
	for _, text := range []string{"236.00", "0.0001", "-5", "100"} {
		if got := jsontree.Write(parse(t, text)); got != text {
			t.Errorf("Write(Parse(%q)) = %s", text, got)
		}
	}
	if got := jsontree.Write(parse(t, "1.5E+2")); got != "150" {
		t.Errorf("Write(Parse(1.5E+2)) = %s, want 150", got)
	}
}

func TestGo_anObjectKeepsTheOrderOfItsMembers(t *testing.T) {
	o := jsontree.NewObject().Put("b", jsontree.Null{}).Put("a", jsontree.Null{}).Put("c", nil)
	if !reflect.DeepEqual(o.Keys(), []string{"b", "a", "c"}) {
		t.Errorf("Keys = %v", o.Keys())
	}
	if o.Len() != 3 || !o.Has("a") || o.Has("z") {
		t.Errorf("Len/Has wrong: %d, %v, %v", o.Len(), o.Has("a"), o.Has("z"))
	}
	if _, ok := o.Get("z"); ok {
		t.Error("Get of an absent member reported present")
	}
	// A repeated key keeps its first position and its last value; the returned keys are a copy.
	o.Put("b", jsontree.String("last"))
	keys := o.Keys()
	keys[0] = "mutated"
	if got := jsontree.Write(o); got != `{"b":"last","a":null,"c":null}` {
		t.Errorf("Write = %s", got)
	}
	if o.Keys()[0] != "b" {
		t.Error("Keys must return a copy")
	}
	parsed := asObject(t, parse(t, `{"z":1,"a":2,"z":3}`))
	if !reflect.DeepEqual(parsed.Keys(), []string{"z", "a"}) {
		t.Errorf("parsed Keys = %v", parsed.Keys())
	}
}

func TestGo_getOptionalStringRefusesAnotherType(t *testing.T) {
	object := jsontree.NewObject().Put("n", num("1"))
	_, _, err := object.GetOptionalString("n")
	wantJSONError(t, err)
}

func TestGo_accessorErrorsNameTheField(t *testing.T) {
	object := jsontree.NewObject().Put("a", num("1"))
	cases := []struct {
		err  error
		part string
	}{
		{func() error { _, err := object.GetString("missing"); return err }(), "Missing required field: 'missing'"},
		{func() error { _, err := object.GetString("a"); return err }(), "Field 'a' is not a JsonString: 1"},
		{func() error { _, err := object.GetObject("a"); return err }(), "Field 'a' is not a JsonObject: 1"},
		{func() error { _, _, err := object.GetOptionalString("a"); return err }(), "Field 'a' is not a string: 1"},
	}
	for _, c := range cases {
		if c.err == nil || !strings.Contains(c.err.Error(), c.part) {
			t.Errorf("error = %v, want it to contain %q", c.err, c.part)
		}
	}
}

func TestGo_isJavaWhitespaceFollowsCharacterIsWhitespace(t *testing.T) {
	yes := []rune{'\t', '\n', '\u000B', '\f', '\r', '\u001C', '\u001D', '\u001E', '\u001F', ' ', 0x1680,
		0x2000, 0x2001, 0x2005, 0x2006, 0x2008, 0x200A, 0x2028, 0x2029, 0x205F, 0x3000}
	no := []rune{'a', '0', 0, '\b', 0x1B, 0x85, 0xA0, 0x2007, 0x202F, 0x180E, 0x200B,
		0x2060, 0xFEFF, 0x3001, 0x20AC}
	for _, r := range yes {
		if !jsontree.IsJavaWhitespace(r) {
			t.Errorf("U+%04X must be whitespace", r)
		}
	}
	for _, r := range no {
		if jsontree.IsJavaWhitespace(r) {
			t.Errorf("U+%04X must not be whitespace", r)
		}
	}
}

func TestGo_theParserSkipsJavaWhitespaceButNotTheNonBreakingSpace(t *testing.T) {
	if got := parse(t, "\xe3\x80\x80[\xe2\x80\x83]\xe2\x80\xa8"); !reflect.DeepEqual(got, jsontree.Array{}) {
		t.Errorf("got %#v", got)
	}
	if _, err := jsontree.Parse("\xc2\xa0[]"); err == nil {
		t.Error("a non-breaking space is not JSON whitespace")
	}
}
