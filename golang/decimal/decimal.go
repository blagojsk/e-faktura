// Package decimal is the arbitrary-precision decimal number the library carries money in, with the semantics of
// Java's BigDecimal that the Java library relies on: a value is an unscaled integer and a scale, the scale of a
// sum is the larger of the two and the scale of a product their sum, and the one rounding mode is half-up.
//
// The standard library has no decimal type, and a float64 would put every amount through a binary
// representation on its way to the wire. A third-party decimal was not taken because none keeps BigDecimal's
// scale arithmetic, which the line values (carried to four decimals) and the totals (rounded to two) depend on.
//
// A Decimal is a comparable value: == holds exactly when BigDecimal.equals would, the same value at the same
// scale, so a struct of decimals compares as a Java record does. Compare amounts with [Decimal.Cmp].
//
// The zero Decimal is no value at all, as a Java null BigDecimal is: [Decimal.Defined] reports false for it, and
// arithmetic on it panics, as a dereference of null would. The number zero is [Zero].
package decimal

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
)

// Decimal is an immutable decimal number: unscaled × 10^-scale. The zero value is undefined; see the package
// documentation.
type Decimal struct {
	// unscaled is the canonical base-10 text of the unscaled integer ("-12", "0"), so == compares values; ""
	// is the undefined Decimal.
	unscaled string
	scale    int32
}

// Zero is the number 0, with scale 0.
var Zero = Decimal{unscaled: "0"}

// ErrSyntax is wrapped by every error [Parse] returns.
var ErrSyntax = errors.New("not a decimal number")

// New returns unscaled × 10^-scale.
func New(unscaled int64, scale int32) Decimal {
	return of(big.NewInt(unscaled), scale)
}

// FromInt returns value with scale 0, as BigDecimal.valueOf(long) does.
func FromInt(value int64) Decimal {
	return New(value, 0)
}

func of(unscaled *big.Int, scale int32) Decimal {
	return Decimal{unscaled: unscaled.String(), scale: scale}
}

func (d Decimal) big() *big.Int {
	d.must()
	value, _ := new(big.Int).SetString(d.unscaled, 10)
	return value
}

// Parse reads the grammar of Java's BigDecimal(String): an optional sign, digits with an optional decimal point
// (at least one digit in all), and an optional exponent. "1.50" has scale 2, "1E+3" scale -3.
func Parse(text string) (Decimal, error) {
	fail := func(why string) (Decimal, error) {
		return Decimal{}, fmt.Errorf("%w: %q%s", ErrSyntax, text, why)
	}
	s := text
	negative := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		negative = s[0] == '-'
		s = s[1:]
	}
	mantissa, exponent, hasExponent := s, "", false
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		mantissa, exponent, hasExponent = s[:i], s[i+1:], true
	}
	intPart, fracPart := mantissa, ""
	if i := strings.IndexByte(mantissa, '.'); i >= 0 {
		intPart, fracPart = mantissa[:i], mantissa[i+1:]
	}
	digits := intPart + fracPart
	if digits == "" || !allDigits(digits) {
		return fail("")
	}
	scale := int64(len(fracPart))
	if hasExponent {
		exp, ok := parseExponent(exponent)
		if !ok {
			return fail("")
		}
		scale -= exp
	}
	if scale > maxScale || scale < -maxScale {
		return fail(" has an exponent out of range")
	}
	unscaled, _ := new(big.Int).SetString(digits, 10)
	if negative {
		unscaled.Neg(unscaled)
	}
	return of(unscaled, int32(scale)), nil
}

const maxScale = 1<<31 - 1

func parseExponent(text string) (int64, bool) {
	negative := false
	if text != "" && (text[0] == '+' || text[0] == '-') {
		negative = text[0] == '-'
		text = text[1:]
	}
	if text == "" || !allDigits(text) || len(text) > 10 {
		return 0, false
	}
	var value int64
	for _, c := range text {
		value = value*10 + int64(c-'0')
	}
	if negative {
		value = -value
	}
	return value, true
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// MustParse is [Parse] for a literal known to be valid; it panics otherwise.
func MustParse(text string) Decimal {
	d, err := Parse(text)
	if err != nil {
		panic(err)
	}
	return d
}

// Defined reports whether d holds a value; the zero Decimal does not.
func (d Decimal) Defined() bool {
	return d.unscaled != ""
}

func (d Decimal) must() {
	if d.unscaled == "" {
		panic("decimal: operation on an undefined Decimal")
	}
}

// Scale is the number of digits after the decimal point; negative for a value such as 1E+3.
func (d Decimal) Scale() int32 {
	d.must()
	return d.scale
}

// Unscaled returns the unscaled integer.
func (d Decimal) Unscaled() *big.Int {
	return d.big()
}

// Sign is -1, 0 or 1.
func (d Decimal) Sign() int {
	return d.big().Sign()
}

// Add returns d + other, at the larger of the two scales.
func (d Decimal) Add(other Decimal) Decimal {
	a, b, scale := align(d, other)
	return of(a.Add(a, b), scale)
}

// Sub returns d - other, at the larger of the two scales.
func (d Decimal) Sub(other Decimal) Decimal {
	a, b, scale := align(d, other)
	return of(a.Sub(a, b), scale)
}

// Mul returns d × other, at the sum of the two scales.
func (d Decimal) Mul(other Decimal) Decimal {
	a, b := d.big(), other.big()
	return of(a.Mul(a, b), d.scale+other.scale)
}

// Neg returns -d at the same scale.
func (d Decimal) Neg() Decimal {
	a := d.big()
	return of(a.Neg(a), d.scale)
}

// MovePointLeft returns d × 10^-n with the scale raised by n, and never below 0, as BigDecimal's does.
func (d Decimal) MovePointLeft(n int32) Decimal {
	moved := Decimal{unscaled: d.big().String(), scale: d.scale + n}
	if moved.scale < 0 {
		return moved.RoundHalfUp(0)
	}
	return moved
}

// RoundHalfUp returns d at scale, rounding half away from zero: BigDecimal.setScale(scale, HALF_UP).
func (d Decimal) RoundHalfUp(scale int32) Decimal {
	value := d.big()
	if scale >= d.scale {
		return of(value.Mul(value, pow10(int64(scale)-int64(d.scale))), scale)
	}
	divisor := pow10(int64(d.scale) - int64(scale))
	quotient, remainder := new(big.Int).QuoRem(value, divisor, new(big.Int))
	// Half away from zero: round when twice the remainder reaches the divisor.
	twice := remainder.Abs(remainder)
	twice.Lsh(twice, 1)
	if twice.Cmp(divisor) >= 0 {
		if value.Sign() < 0 {
			quotient.Sub(quotient, big.NewInt(1))
		} else {
			quotient.Add(quotient, big.NewInt(1))
		}
	}
	return of(quotient, scale)
}

// StripTrailingZeros returns the numerically equal value with the fewest digits: 100.00 becomes 1E+2 and 0.00
// becomes 0, as BigDecimal's does.
func (d Decimal) StripTrailingZeros() Decimal {
	d.must()
	if d.unscaled == "0" {
		return Zero
	}
	trimmed := strings.TrimRight(d.unscaled, "0")
	return Decimal{unscaled: trimmed, scale: d.scale - int32(len(d.unscaled)-len(trimmed))}
}

// Cmp compares numerically, ignoring scale: 2.0 and 2.00 are equal. It returns -1, 0 or 1.
func (d Decimal) Cmp(other Decimal) int {
	a, b, _ := align(d, other)
	return a.Cmp(b)
}

// Equal reports d == other: the same value at the same scale, as BigDecimal.equals. Compare amounts with
// [Decimal.Cmp].
func (d Decimal) Equal(other Decimal) bool {
	return d == other
}

// Int64Exact returns d as an int64 when it is a whole number in range, as BigDecimal.longValueExact does.
func (d Decimal) Int64Exact() (int64, bool) {
	stripped := d.StripTrailingZeros()
	if stripped.scale > 0 {
		return 0, false
	}
	value := stripped.big()
	value.Mul(value, pow10(-int64(stripped.scale)))
	if !value.IsInt64() {
		return 0, false
	}
	return value.Int64(), true
}

// String writes d without an exponent, as BigDecimal.toPlainString does: 1E+3 is "1000", 1.50 is "1.50". An
// undefined Decimal is "<nil>".
func (d Decimal) String() string {
	if d.unscaled == "" {
		return "<nil>"
	}
	if d.scale <= 0 {
		if d.unscaled == "0" {
			return "0"
		}
		return d.unscaled + strings.Repeat("0", int(-d.scale))
	}
	digits, sign := d.unscaled, ""
	if digits[0] == '-' {
		digits, sign = digits[1:], "-"
	}
	scale := int(d.scale)
	if len(digits) <= scale {
		return sign + "0." + strings.Repeat("0", scale-len(digits)) + digits
	}
	return sign + digits[:len(digits)-scale] + "." + digits[len(digits)-scale:]
}

func align(a, b Decimal) (*big.Int, *big.Int, int32) {
	x, y := a.big(), b.big()
	switch {
	case a.scale > b.scale:
		return x, y.Mul(y, pow10(int64(a.scale)-int64(b.scale))), a.scale
	case a.scale < b.scale:
		return x.Mul(x, pow10(int64(b.scale)-int64(a.scale))), y, b.scale
	default:
		return x, y, a.scale
	}
}

func pow10(n int64) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(n), nil)
}
