package decimal_test

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/blagojsk/e-faktura/golang/decimal"
)

// The expected values are the output of Java's BigDecimal: new BigDecimal(text), then scale(), unscaledValue()
// and toPlainString().

func TestGo_parseGrammarMatchesBigDecimalStringConstructor(t *testing.T) {
	cases := []struct {
		text     string
		unscaled string
		scale    int32
		plain    string
	}{
		{"0", "0", 0, "0"},
		{"1", "1", 0, "1"},
		{"1.50", "150", 2, "1.50"},
		{"236.00", "23600", 2, "236.00"},
		{"0.00000001", "1", 8, "0.00000001"},
		{"+1.5", "15", 1, "1.5"},
		{"-1.5", "-15", 1, "-1.5"},
		{"-0", "0", 0, "0"},
		{"-0.00", "0", 2, "0.00"},
		{".5", "5", 1, "0.5"},
		{"-.5", "-5", 1, "-0.5"},
		{"5.", "5", 0, "5"},
		{"005", "5", 0, "5"},
		{"007.10", "710", 2, "7.10"},
		{"1E+3", "1", -3, "1000"},
		{"1e3", "1", -3, "1000"},
		{"1E3", "1", -3, "1000"},
		{"1E-3", "1", 3, "0.001"},
		{"1.5E+2", "15", -1, "150"},
		{"-3.5e2", "-35", -1, "-350"},
		{"12.5e-2", "125", 3, "0.125"},
		{"0E+2", "0", -2, "0"},
		{"100", "100", 0, "100"},
		{"5.e1", "5", -1, "50"},
		{".5e1", "5", 0, "5"},
		{"12345678901234567890123456789.123456789", "12345678901234567890123456789123456789", 9,
			"12345678901234567890123456789.123456789"},
	}
	for _, c := range cases {
		t.Run(c.text, func(t *testing.T) {
			d, err := decimal.Parse(c.text)
			if err != nil {
				t.Fatalf("Parse(%q): %v", c.text, err)
			}
			if !d.Defined() {
				t.Error("a parsed Decimal must be defined")
			}
			if got := d.Unscaled().String(); got != c.unscaled {
				t.Errorf("unscaled = %s, want %s", got, c.unscaled)
			}
			if got := d.Scale(); got != c.scale {
				t.Errorf("scale = %d, want %d", got, c.scale)
			}
			if got := d.String(); got != c.plain {
				t.Errorf("String = %q, want %q", got, c.plain)
			}
		})
	}
}

func TestGo_parseRefusesWhatBigDecimalRefuses(t *testing.T) {
	bad := []string{
		"", " ", "+", "-", ".", "+.", "-.", "e5", "E5", ".e5", "1e", "1E+", "1E-", "1e+-3", "1e--3", "1e3.5",
		"1e3e3", "1.5.5", "..5", "1..5", "--1", "++1", "+-1", "1+", "1-", "1_000", "1,5", "1 ", " 1", "1 5",
		"0x10", "abc", "NaN", "Infinity", "-Infinity", "1f", "1d", "1E99999999999",
		"1E3000000000", "1E-3000000000",
	}
	for _, text := range bad {
		t.Run(text, func(t *testing.T) {
			d, err := decimal.Parse(text)
			if err == nil {
				t.Fatalf("Parse(%q) = %v, want a refusal", text, d)
			}
			if !errors.Is(err, decimal.ErrSyntax) {
				t.Errorf("error %v does not wrap ErrSyntax", err)
			}
			if !strings.Contains(err.Error(), text) {
				t.Errorf("error %q does not quote the input", err)
			}
			if d.Defined() {
				t.Errorf("a refused Parse returned the defined value %v", d)
			}
		})
	}
}

func TestGo_mustParsePanicsOnAnInvalidLiteralAndParsesAValidOne(t *testing.T) {
	if got := decimal.MustParse("1.50"); got != decimal.New(150, 2) {
		t.Errorf("MustParse(1.50) = %v", got)
	}
	defer func() {
		r := recover()
		err, ok := r.(error)
		if !ok || !errors.Is(err, decimal.ErrSyntax) {
			t.Errorf("recovered %v, want an ErrSyntax error", r)
		}
	}()
	decimal.MustParse("nope")
}

func TestGo_constructorsFixTheScale(t *testing.T) {
	if d := decimal.New(-12345, 2); d.String() != "-123.45" || d.Scale() != 2 {
		t.Errorf("New(-12345, 2) = %v scale %d", d, d.Scale())
	}
	if d := decimal.New(5, -2); d.String() != "500" || d.Scale() != -2 {
		t.Errorf("New(5, -2) = %v scale %d", d, d.Scale())
	}
	if d := decimal.FromInt(42); d != decimal.MustParse("42") || d.Scale() != 0 {
		t.Errorf("FromInt(42) = %v scale %d", d, d.Scale())
	}
	if d := decimal.FromInt(math.MinInt64); d.String() != "-9223372036854775808" {
		t.Errorf("FromInt(MinInt64) = %v", d)
	}
	if decimal.Zero != decimal.FromInt(0) || decimal.Zero.Scale() != 0 || !decimal.Zero.Defined() {
		t.Errorf("Zero = %v scale %d", decimal.Zero, decimal.Zero.Scale())
	}
}

func TestGo_signIsMinusOneZeroOrOne(t *testing.T) {
	cases := map[string]int{"-0.01": -1, "0": 0, "0.000": 0, "0E+5": 0, "0.01": 1, "1E+9": 1, "-1E+9": -1}
	for text, want := range cases {
		if got := decimal.MustParse(text).Sign(); got != want {
			t.Errorf("Sign(%s) = %d, want %d", text, got, want)
		}
	}
}

func TestGo_unscaledReturnsACopy(t *testing.T) {
	d := decimal.MustParse("12.5")
	d.Unscaled().SetInt64(999)
	if d.String() != "12.5" || d.Unscaled().Int64() != 125 {
		t.Errorf("mutating Unscaled() changed the Decimal: %v", d)
	}
}

// BigDecimal.add: the scale of the sum is the larger of the two scales; subtract the same.
func TestGo_addAndSubKeepTheLargerScale(t *testing.T) {
	cases := []struct {
		a, b     string
		sum, dif string
	}{
		{"1.5", "2.25", "3.75", "-0.75"},
		{"1.50", "2", "3.50", "-0.50"},
		{"2", "1.50", "3.50", "0.50"},
		{"1", "1", "2", "0"},
		{"0.10", "0.20", "0.30", "-0.10"},
		{"-1.5", "1.5", "0.0", "-3.0"},
		{"1E+3", "1", "1001", "999"},
		{"1E+3", "1E+3", "2E+3", "0E+3"},
		{"0.001", "1E+3", "1000.001", "-999.999"},
		{"99.99", "0.01", "100.00", "99.98"},
	}
	for _, c := range cases {
		a, b := decimal.MustParse(c.a), decimal.MustParse(c.b)
		if got, want := a.Add(b), decimal.MustParse(c.sum); got != want {
			t.Errorf("%s + %s = %s (scale %d), want %s (scale %d)", c.a, c.b, got, got.Scale(), want, want.Scale())
		}
		if got, want := a.Sub(b), decimal.MustParse(c.dif); got != want {
			t.Errorf("%s - %s = %s (scale %d), want %s (scale %d)", c.a, c.b, got, got.Scale(), want, want.Scale())
		}
	}
}

// BigDecimal.multiply: the scale of the product is the sum of the two scales, and nothing is stripped.
func TestGo_mulAddsTheScales(t *testing.T) {
	cases := []struct{ a, b, want string }{
		{"1.5", "2.25", "3.375"},
		{"1.50", "2.0", "3.000"},
		{"2", "3", "6"},
		{"-1.5", "2", "-3.0"},
		{"-1.5", "-2", "3.0"},
		{"0.0100", "100", "1.0000"},
		{"0.5", "0", "0.0"},
		{"1E+3", "1E+3", "1E+6"},
		{"1E+3", "0.01", "1E+1"},
		{"4.7619", "21.0000", "99.99990000"},
	}
	for _, c := range cases {
		a, b := decimal.MustParse(c.a), decimal.MustParse(c.b)
		want := decimal.MustParse(c.want)
		if got := a.Mul(b); got != want {
			t.Errorf("%s * %s = %s (scale %d), want %s (scale %d)", c.a, c.b, got, got.Scale(), want, want.Scale())
		}
		if got := b.Mul(a); got != want {
			t.Errorf("%s * %s = %s, want %s (multiplication is commutative)", c.b, c.a, got, want)
		}
	}
}

func TestGo_arithmeticDoesNotMutateItsOperands(t *testing.T) {
	a, b := decimal.MustParse("1.5"), decimal.MustParse("2.25")
	_ = a.Add(b)
	_ = a.Sub(b)
	_ = a.Mul(b)
	_ = a.Neg()
	_ = a.RoundHalfUp(0)
	_ = a.MovePointLeft(3)
	_ = a.StripTrailingZeros()
	if a.String() != "1.5" || b.String() != "2.25" {
		t.Errorf("operands changed: %v, %v", a, b)
	}
}

func TestGo_negKeepsTheScale(t *testing.T) {
	cases := map[string]string{"1.50": "-1.50", "-1.50": "1.50", "0.00": "0.00", "5E+2": "-5E+2", "0": "0"}
	for in, want := range cases {
		if got := decimal.MustParse(in).Neg(); got != decimal.MustParse(want) {
			t.Errorf("-(%s) = %s (scale %d), want %s", in, got, got.Scale(), want)
		}
	}
}

// BigDecimal.setScale(scale, RoundingMode.HALF_UP).
func TestGo_roundHalfUp(t *testing.T) {
	cases := []struct {
		in    string
		scale int32
		want  string
	}{
		// ties go away from zero, in both directions
		{"2.5", 0, "3"},
		{"-2.5", 0, "-3"},
		{"3.5", 0, "4"},
		{"-3.5", 0, "-4"},
		{"0.5", 0, "1"},
		{"-0.5", 0, "-1"},
		{"694.5", 0, "695"},
		{"-694.5", 0, "-695"},
		{"0.125", 2, "0.13"},
		{"-0.125", 2, "-0.13"},
		{"0.005", 2, "0.01"},
		{"-0.005", 2, "-0.01"},
		{"1.005", 2, "1.01"},
		{"0.00005", 4, "0.0001"},
		// below and above a tie
		{"2.4", 0, "2"},
		{"-2.4", 0, "-2"},
		{"2.6", 0, "3"},
		{"-2.6", 0, "-3"},
		{"0.124", 2, "0.12"},
		{"0.1249999", 2, "0.12"},
		{"0.1250001", 2, "0.13"},
		{"3417.1001", 0, "3417"},
		{"4.761905", 4, "4.7619"},
		{"305.084754", 4, "305.0848"},
		// a carry through nines
		{"0.999", 2, "1.00"},
		{"-0.999", 2, "-1.00"},
		{"99.995", 2, "100.00"},
		// a value that rounds to zero keeps the target scale
		{"0.004", 2, "0.00"},
		{"-0.004", 2, "0.00"},
		{"0.4", 0, "0"},
		// the same or a coarser scale is padded with zeros, never rounded
		{"1.5", 4, "1.5000"},
		{"5", 2, "5.00"},
		{"1.50", 2, "1.50"},
		{"-1.5", 3, "-1.500"},
		{"1E+3", 0, "1000"},
		{"1E+3", 2, "1000.00"},
		// a negative target scale
		{"15", -1, "2E+1"},
		{"14", -1, "1E+1"},
		{"-15", -1, "-2E+1"},
		{"1250", -2, "13E+2"},
		{"1249", -2, "12E+2"},
		{"0", 3, "0.000"},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			got := decimal.MustParse(c.in).RoundHalfUp(c.scale)
			if want := decimal.MustParse(c.want); got != want {
				t.Errorf("%s.RoundHalfUp(%d) = %s (scale %d), want %s (scale %d)",
					c.in, c.scale, got, got.Scale(), want, want.Scale())
			}
			if got.Scale() != c.scale {
				t.Errorf("scale = %d, want %d", got.Scale(), c.scale)
			}
		})
	}
}

// BigDecimal.movePointLeft: the scale grows by n, and a scale that would go negative becomes 0 instead.
func TestGo_movePointLeft(t *testing.T) {
	cases := []struct {
		in   string
		n    int32
		want string
	}{
		{"123.45", 2, "1.2345"},
		{"5", 2, "0.05"},
		{"-5", 2, "-0.05"},
		{"100", 2, "1.00"},
		{"1.5", 0, "1.5"},
		{"0", 3, "0.000"},
		// a negative n moves the point right; a scale below zero is raised to 0
		{"1.5", -1, "15"},
		{"1.5", -3, "1500"},
		{"123.45", -2, "12345"},
		{"1E+3", 1, "100"},
		{"1E+3", 3, "1"},
		{"1E+3", 5, "0.01"},
		{"1E+3", -1, "10000"},
		{"-1E+3", 1, "-100"},
	}
	for _, c := range cases {
		got := decimal.MustParse(c.in).MovePointLeft(c.n)
		if want := decimal.MustParse(c.want); got != want {
			t.Errorf("%s.MovePointLeft(%d) = %s (scale %d), want %s (scale %d)",
				c.in, c.n, got, got.Scale(), want, want.Scale())
		}
		if got.Scale() < 0 {
			t.Errorf("%s.MovePointLeft(%d) has the negative scale %d", c.in, c.n, got.Scale())
		}
	}
}

// BigDecimal.stripTrailingZeros: 100.00 becomes 1E+2, whose toPlainString is "100"; zero becomes 0 at scale 0.
func TestGo_stripTrailingZeros(t *testing.T) {
	cases := []struct {
		in    string
		want  string
		scale int32
		plain string
	}{
		{"100.00", "1E+2", -2, "100"},
		{"100", "1E+2", -2, "100"},
		{"-100", "-1E+2", -2, "-100"},
		{"10", "1E+1", -1, "10"},
		{"1.50", "1.5", 1, "1.5"},
		{"1.500", "1.5", 1, "1.5"},
		{"1.5", "1.5", 1, "1.5"},
		{"0.0100", "0.01", 2, "0.01"},
		{"0.00", "0", 0, "0"},
		{"0", "0", 0, "0"},
		{"0E+5", "0", 0, "0"},
		{"0.0", "0", 0, "0"},
		{"1E+3", "1E+3", -3, "1000"},
		{"1230", "123E+1", -1, "1230"},
		{"12.30", "12.3", 1, "12.3"},
		{"1", "1", 0, "1"},
		{"-0.50", "-0.5", 1, "-0.5"},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			got := decimal.MustParse(c.in).StripTrailingZeros()
			if want := decimal.MustParse(c.want); got != want {
				t.Errorf("got %s (scale %d), want %s (scale %d)", got, got.Scale(), want, want.Scale())
			}
			if got.Scale() != c.scale {
				t.Errorf("scale = %d, want %d", got.Scale(), c.scale)
			}
			if got.String() != c.plain {
				t.Errorf("String = %q, want %q", got.String(), c.plain)
			}
		})
	}
}

// BigDecimal.compareTo ignores the scale and equals does not; Go's == is equals.
func TestGo_cmpIgnoresTheScaleAndEqualDoesNot(t *testing.T) {
	cases := []struct {
		a, b     string
		cmp      int
		sameBits bool // == (BigDecimal.equals)
	}{
		{"2.0", "2.00", 0, false},
		{"2", "2", 0, true},
		{"2.50", "2.50", 0, true},
		{"100", "1E+2", 0, false},
		{"1E+2", "1E+2", 0, true},
		{"0", "0.00", 0, false},
		{"0.00", "-0.00", 0, true},
		{"1", "2", -1, false},
		{"2", "1", 1, false},
		{"-1", "1", -1, false},
		{"-1.5", "-1.50", 0, false},
		{"-2", "-1.5", -1, false},
		{"0.1", "0.09999", 1, false},
		{"1E+3", "999.99", 1, false},
		{"123456789012345678901234567890", "123456789012345678901234567891", -1, false},
	}
	for _, c := range cases {
		a, b := decimal.MustParse(c.a), decimal.MustParse(c.b)
		if got := a.Cmp(b); got != c.cmp {
			t.Errorf("%s.Cmp(%s) = %d, want %d", c.a, c.b, got, c.cmp)
		}
		if got := b.Cmp(a); got != -c.cmp {
			t.Errorf("%s.Cmp(%s) = %d, want %d", c.b, c.a, got, -c.cmp)
		}
		if got := a == b; got != c.sameBits {
			t.Errorf("%s == %s is %v, want %v", c.a, c.b, got, c.sameBits)
		}
		if got := a.Equal(b); got != c.sameBits {
			t.Errorf("%s.Equal(%s) = %v, want %v", c.a, c.b, got, c.sameBits)
		}
	}
}

func TestGo_aDecimalIsAMapKeyByValueAndScale(t *testing.T) {
	m := map[decimal.Decimal]string{decimal.MustParse("1.50"): "a"}
	if m[decimal.MustParse("1.50")] != "a" {
		t.Error("the same value at the same scale must be the same key")
	}
	if _, ok := m[decimal.MustParse("1.5")]; ok {
		t.Error("another scale must be another key, as BigDecimal.hashCode/equals")
	}
}

// BigDecimal.longValueExact: a whole number in range, whatever its scale.
func TestGo_int64Exact(t *testing.T) {
	cases := []struct {
		in   string
		want int64
		ok   bool
	}{
		{"0", 0, true},
		{"0.00", 0, true},
		{"5", 5, true},
		{"5.00", 5, true},
		{"-5.000", -5, true},
		{"1E+3", 1000, true},
		{"1.5E+3", 1500, true},
		{"100.00", 100, true},
		{"1.5", 0, false},
		{"0.01", 0, false},
		{"-2.0001", 0, false},
		{"9223372036854775807", math.MaxInt64, true},
		{"9223372036854775807.0", math.MaxInt64, true},
		{"9223372036854775808", 0, false},
		{"-9223372036854775808", math.MinInt64, true},
		{"-9223372036854775809", 0, false},
		{"1E+19", 0, false},
		{"1E+18", 1_000_000_000_000_000_000, true},
	}
	for _, c := range cases {
		got, ok := decimal.MustParse(c.in).Int64Exact()
		if ok != c.ok || got != c.want {
			t.Errorf("%s.Int64Exact() = %d, %v; want %d, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

// BigDecimal.toPlainString.
func TestGo_stringIsPlainNotationForPositiveAndNegativeScales(t *testing.T) {
	cases := []struct {
		d    decimal.Decimal
		want string
	}{
		{decimal.New(150, 2), "1.50"},
		{decimal.New(-150, 2), "-1.50"},
		{decimal.New(5, 3), "0.005"},
		{decimal.New(-5, 3), "-0.005"},
		{decimal.New(12345, 2), "123.45"},
		{decimal.New(-12345, 2), "-123.45"},
		{decimal.New(123, 3), "0.123"},
		{decimal.New(-123, 3), "-0.123"},
		{decimal.New(1, 8), "0.00000001"},
		{decimal.New(0, 2), "0.00"},
		{decimal.New(0, 0), "0"},
		{decimal.New(0, -3), "0"},
		{decimal.New(1, -3), "1000"},
		{decimal.New(-12, -2), "-1200"},
		{decimal.New(15, -1), "150"},
		{decimal.New(7, 0), "7"},
		{decimal.New(-7, 0), "-7"},
		{decimal.MustParse("1E+10"), "10000000000"},
		{decimal.MustParse("1E-10"), "0.0000000001"},
	}
	for _, c := range cases {
		if got := c.d.String(); got != c.want {
			t.Errorf("String(%v unscaled, scale %d) = %q, want %q", c.d.Unscaled(), c.d.Scale(), got, c.want)
		}
	}
	if got := (decimal.Decimal{}).String(); got != "<nil>" {
		t.Errorf("the undefined Decimal's String = %q, want <nil>", got)
	}
}

func TestGo_theZeroDecimalIsNoValueAndComparesEqualToItself(t *testing.T) {
	var undefined decimal.Decimal
	if undefined.Defined() {
		t.Error("the zero Decimal must not be Defined")
	}
	if undefined == decimal.Zero {
		t.Error("the undefined Decimal must differ from the number 0")
	}
	if !undefined.Equal(decimal.Decimal{}) {
		t.Error("the undefined Decimal equals itself")
	}
}

// A dereference of a null BigDecimal throws; here the undefined Decimal panics.
func TestGo_operationsOnTheUndefinedDecimalPanic(t *testing.T) {
	var u decimal.Decimal
	one := decimal.MustParse("1")
	ops := map[string]func(){
		"Scale":              func() { u.Scale() },
		"Unscaled":           func() { u.Unscaled() },
		"Sign":               func() { u.Sign() },
		"Add receiver":       func() { u.Add(one) },
		"Add operand":        func() { one.Add(u) },
		"Sub receiver":       func() { u.Sub(one) },
		"Sub operand":        func() { one.Sub(u) },
		"Mul receiver":       func() { u.Mul(one) },
		"Mul operand":        func() { one.Mul(u) },
		"Neg":                func() { u.Neg() },
		"MovePointLeft":      func() { u.MovePointLeft(1) },
		"RoundHalfUp":        func() { u.RoundHalfUp(2) },
		"StripTrailingZeros": func() { u.StripTrailingZeros() },
		"Cmp receiver":       func() { u.Cmp(one) },
		"Cmp operand":        func() { one.Cmp(u) },
		"Int64Exact":         func() { u.Int64Exact() },
	}
	for name, op := range ops {
		t.Run(name, func(t *testing.T) {
			defer func() {
				r := recover()
				if r == nil {
					t.Fatal("did not panic")
				}
				if msg, ok := r.(string); !ok || !strings.Contains(msg, "undefined Decimal") {
					t.Errorf("panic value = %v, want a message about the undefined Decimal", r)
				}
			}()
			op()
		})
	}
}
