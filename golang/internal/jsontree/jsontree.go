// Package jsontree is the minimal JSON value tree the library writes and reads its own fixed wire shapes with,
// the counterpart of the Java library's internal.json.
//
// encoding/json is not used for writing because it cannot keep a member order (a map is written sorted, a struct
// in declaration order with no way to leave a member out conditionally without a type per shape), and it escapes
// <, > and & by default; the golden files and every signed payload depend on a fixed order and on RFC 8259's
// escaping alone. Numbers are decimals throughout, so a money value never passes through a float64.
package jsontree

import (
	"fmt"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/blagojsk/e-faktura/golang/decimal"
)

// Value is one of Object, Array, String, Number, Bool and Null.
type Value interface {
	isValue()
}

// String is a JSON string.
type String string

// Number is a JSON number, held as a decimal.
type Number struct {
	Value decimal.Decimal
}

// Bool is a JSON boolean.
type Bool bool

// Null is the JSON null literal.
type Null struct{}

// Array is a JSON array.
type Array []Value

// Object is a JSON object whose members keep the order they were added in. A repeated key keeps its first
// position and its last value, as a LinkedHashMap does.
type Object struct {
	keys    []string
	members map[string]Value
}

func (String) isValue()  {}
func (Number) isValue()  {}
func (Bool) isValue()    {}
func (Null) isValue()    {}
func (Array) isValue()   {}
func (*Object) isValue() {}

// NewObject returns an empty object.
func NewObject() *Object {
	return &Object{members: map[string]Value{}}
}

// Put sets key to value (Null for a nil value) and returns o, for chaining.
func (o *Object) Put(key string, value Value) *Object {
	if value == nil {
		value = Null{}
	}
	if _, exists := o.members[key]; !exists {
		o.keys = append(o.keys, key)
	}
	o.members[key] = value
	return o
}

// Keys returns the member names in order.
func (o *Object) Keys() []string {
	return append([]string(nil), o.keys...)
}

// Len is the number of members.
func (o *Object) Len() int {
	return len(o.keys)
}

// Get returns the member, and whether it is present.
func (o *Object) Get(key string) (Value, bool) {
	v, ok := o.members[key]
	return v, ok
}

// Has reports whether the member is present, whatever its value.
func (o *Object) Has(key string) bool {
	_, ok := o.members[key]
	return ok
}

// GetString returns the member as a string, refusing a missing member or another type.
func (o *Object) GetString(key string) (string, error) {
	v, err := o.required(key)
	if err != nil {
		return "", err
	}
	s, ok := v.(String)
	if !ok {
		return "", syntaxf("Field '%s' is not a JsonString: %s", key, Write(v))
	}
	return string(s), nil
}

// GetOptionalString returns the member as a string, or ok false when it is absent or null; another type is
// refused.
func (o *Object) GetOptionalString(key string) (value string, ok bool, err error) {
	v, present := o.members[key]
	if !present {
		return "", false, nil
	}
	switch v := v.(type) {
	case Null:
		return "", false, nil
	case String:
		return string(v), true, nil
	default:
		return "", false, syntaxf("Field '%s' is not a string: %s", key, Write(v))
	}
}

// GetObject returns the member as an object, refusing a missing member or another type.
func (o *Object) GetObject(key string) (*Object, error) {
	v, err := o.required(key)
	if err != nil {
		return nil, err
	}
	obj, ok := v.(*Object)
	if !ok {
		return nil, syntaxf("Field '%s' is not a JsonObject: %s", key, Write(v))
	}
	return obj, nil
}

func (o *Object) required(key string) (Value, error) {
	v, ok := o.members[key]
	if !ok {
		return nil, syntaxf("Missing required field: '%s'", key)
	}
	return v, nil
}

// Error is malformed JSON text, or a well-formed document without the shape a caller asked for.
type Error struct {
	Message string
	// TooDeep is set when the text nests deeper than the parser reads.
	TooDeep bool
}

func (e *Error) Error() string {
	return e.Message
}

func syntaxf(format string, args ...any) *Error {
	return &Error{Message: fmt.Sprintf(format, args...)}
}

// Write renders v as compact JSON with RFC 8259 section 7's escaping, and numbers without an exponent.
func Write(v Value) string {
	var b strings.Builder
	write(&b, v)
	return b.String()
}

func write(b *strings.Builder, v Value) {
	switch v := v.(type) {
	case *Object:
		b.WriteByte('{')
		for i, key := range v.keys {
			if i > 0 {
				b.WriteByte(',')
			}
			writeString(b, key)
			b.WriteByte(':')
			write(b, v.members[key])
		}
		b.WriteByte('}')
	case Array:
		b.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				b.WriteByte(',')
			}
			write(b, item)
		}
		b.WriteByte(']')
	case String:
		writeString(b, string(v))
	case Number:
		b.WriteString(v.Value.String())
	case Bool:
		if v {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	default:
		b.WriteString("null")
	}
}

func writeString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}

// MaxDepth is how deeply the parser nests before it refuses; the Java parser has the same bound.
const MaxDepth = 10_000

// Parse reads text; a member name repeated in one object keeps its last value.
func Parse(text string) (Value, error) {
	return parse(text, false)
}

// ParseStrict reads text and refuses a member name repeated in one object: a reader that keeps the last value
// could show a person a different amount than a gateway that keeps the first.
func ParseStrict(text string) (Value, error) {
	return parse(text, true)
}

func parse(text string, strict bool) (Value, error) {
	p := &parser{text: text, strict: strict}
	p.skipWhitespace()
	v, err := p.value(0)
	if err != nil {
		return nil, err
	}
	p.skipWhitespace()
	if p.pos != len(text) {
		return nil, syntaxf("Unexpected trailing content at position %d", p.pos)
	}
	return v, nil
}

type parser struct {
	text   string
	strict bool
	pos    int
}

func (p *parser) value(depth int) (Value, error) {
	if p.pos >= len(p.text) {
		return nil, syntaxf("Unexpected end of input")
	}
	switch p.text[p.pos] {
	case '{':
		return p.object(depth + 1)
	case '[':
		return p.array(depth + 1)
	case '"':
		s, err := p.stringLiteral()
		if err != nil {
			return nil, err
		}
		return String(s), nil
	case 't', 'f':
		return p.boolean()
	case 'n':
		return p.null()
	default:
		return p.number()
	}
}

func (p *parser) tooDeep(depth int) error {
	if depth > MaxDepth {
		return &Error{Message: fmt.Sprintf("Nested deeper than %d levels", MaxDepth), TooDeep: true}
	}
	return nil
}

func (p *parser) object(depth int) (Value, error) {
	if err := p.tooDeep(depth); err != nil {
		return nil, err
	}
	p.pos++ // '{'
	obj := NewObject()
	p.skipWhitespace()
	if c, err := p.peek(); err != nil {
		return nil, err
	} else if c == '}' {
		p.pos++
		return obj, nil
	}
	for {
		p.skipWhitespace()
		key, err := p.stringLiteral()
		if err != nil {
			return nil, err
		}
		p.skipWhitespace()
		if err := p.expect(':'); err != nil {
			return nil, err
		}
		p.skipWhitespace()
		if p.strict && obj.Has(key) {
			return nil, syntaxf("Duplicate member '%s'", key)
		}
		v, err := p.value(depth)
		if err != nil {
			return nil, err
		}
		obj.Put(key, v)
		p.skipWhitespace()
		c, err := p.next()
		if err != nil {
			return nil, err
		}
		if c == ',' {
			continue
		}
		if c == '}' {
			return obj, nil
		}
		return nil, syntaxf("Expected ',' or '}' at position %d", p.pos-1)
	}
}

func (p *parser) array(depth int) (Value, error) {
	if err := p.tooDeep(depth); err != nil {
		return nil, err
	}
	p.pos++ // '['
	items := Array{}
	p.skipWhitespace()
	if c, err := p.peek(); err != nil {
		return nil, err
	} else if c == ']' {
		p.pos++
		return items, nil
	}
	for {
		p.skipWhitespace()
		v, err := p.value(depth)
		if err != nil {
			return nil, err
		}
		items = append(items, v)
		p.skipWhitespace()
		c, err := p.next()
		if err != nil {
			return nil, err
		}
		if c == ',' {
			continue
		}
		if c == ']' {
			return items, nil
		}
		return nil, syntaxf("Expected ',' or ']' at position %d", p.pos-1)
	}
}

func (p *parser) stringLiteral() (string, error) {
	if err := p.expect('"'); err != nil {
		return "", err
	}
	var b strings.Builder
	var units []uint16 // \u escapes are UTF-16 code units; a surrogate pair is combined when it is complete
	flush := func() {
		if len(units) > 0 {
			b.WriteString(string(utf16.Decode(units)))
			units = units[:0]
		}
	}
	for {
		if p.pos >= len(p.text) {
			return "", syntaxf("Unterminated string literal")
		}
		c := p.text[p.pos]
		if c == '"' {
			p.pos++
			flush()
			return b.String(), nil
		}
		if c != '\\' {
			flush()
			r, size := utf8.DecodeRuneInString(p.text[p.pos:])
			b.WriteRune(r)
			p.pos += size
			continue
		}
		p.pos++
		if p.pos >= len(p.text) {
			return "", syntaxf("Unterminated escape sequence")
		}
		escaped := p.text[p.pos]
		p.pos++
		if escaped == 'u' {
			if p.pos+4 > len(p.text) {
				return "", syntaxf("Truncated \\u escape")
			}
			var unit uint16
			for _, h := range []byte(p.text[p.pos : p.pos+4]) {
				d, ok := hexDigit(h)
				if !ok {
					return "", syntaxf("Invalid \\u escape: %s", p.text[p.pos:p.pos+4])
				}
				unit = unit<<4 | uint16(d)
			}
			p.pos += 4
			units = append(units, unit)
			continue
		}
		flush()
		switch escaped {
		case '"':
			b.WriteByte('"')
		case '\\':
			b.WriteByte('\\')
		case '/':
			b.WriteByte('/')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		default:
			r, _ := utf8.DecodeRuneInString(p.text[p.pos-1:])
			return "", syntaxf("Invalid escape sequence: \\%c", r)
		}
	}
}

func hexDigit(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

func (p *parser) number() (Value, error) {
	start := p.pos
	if p.pos < len(p.text) && p.text[p.pos] == '-' {
		p.pos++
	}
	p.skipDigits()
	if p.pos < len(p.text) && p.text[p.pos] == '.' {
		p.pos++
		p.skipDigits()
	}
	if p.pos < len(p.text) && (p.text[p.pos] == 'e' || p.text[p.pos] == 'E') {
		p.pos++
		if p.pos < len(p.text) && (p.text[p.pos] == '+' || p.text[p.pos] == '-') {
			p.pos++
		}
		p.skipDigits()
	}
	if p.pos == start {
		return nil, syntaxf("Expected a value at position %d", p.pos)
	}
	literal := p.text[start:p.pos]
	d, err := decimal.Parse(literal)
	if err != nil {
		return nil, syntaxf("Invalid number literal: %s", literal)
	}
	return Number{Value: d}, nil
}

func (p *parser) skipDigits() {
	for p.pos < len(p.text) && p.text[p.pos] >= '0' && p.text[p.pos] <= '9' {
		p.pos++
	}
}

func (p *parser) boolean() (Value, error) {
	if strings.HasPrefix(p.text[p.pos:], "true") {
		p.pos += 4
		return Bool(true), nil
	}
	if strings.HasPrefix(p.text[p.pos:], "false") {
		p.pos += 5
		return Bool(false), nil
	}
	return nil, syntaxf("Expected 'true' or 'false' at position %d", p.pos)
}

func (p *parser) null() (Value, error) {
	if strings.HasPrefix(p.text[p.pos:], "null") {
		p.pos += 4
		return Null{}, nil
	}
	return nil, syntaxf("Expected 'null' at position %d", p.pos)
}

func (p *parser) skipWhitespace() {
	for p.pos < len(p.text) {
		r, size := utf8.DecodeRuneInString(p.text[p.pos:])
		if !IsJavaWhitespace(r) {
			return
		}
		p.pos += size
	}
}

func (p *parser) peek() (byte, error) {
	if p.pos >= len(p.text) {
		return 0, syntaxf("Unexpected end of input")
	}
	return p.text[p.pos], nil
}

func (p *parser) next() (byte, error) {
	c, err := p.peek()
	if err == nil {
		p.pos++
	}
	return c, err
}

func (p *parser) expect(want byte) error {
	c, err := p.next()
	if err != nil {
		return err
	}
	if c != want {
		return syntaxf("Expected '%c' but found '%c' at position %d", want, c, p.pos-1)
	}
	return nil
}

// IsJavaWhitespace is Java's Character.isWhitespace: the Unicode space, line and paragraph separators other than
// the non-breaking spaces, and the controls \t \n \u000B \f \r and \u001C to \u001F. The parser skips what the
// Java one skips, and String.isBlank tests the same set.
func IsJavaWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\u000B', '\f', '\r', '\u001C', '\u001D', '\u001E', '\u001F':
		return true
	case ' ', ' ', ' ':
		return false
	case ' ', ' ', ' ', ' ', ' ', '　':
		return true
	}
	return r >= ' ' && r <= ' '
}
