package model

import (
	"fmt"
	"strings"
	"unicode/utf16"

	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/internal/jsontree"
)

// DocumentValidationError is a document that failed a rule UJP states for its kind: a mandatory field is
// missing, a value is longer than the page allows, or an amount the model derives would disagree with what was
// given. The message names the field and cites its UJP code (for example "UJP01-06 turnoverDate is required on a
// 100"), so a caller can find the rule on the type page. It is returned by the constructor that would otherwise
// let the invalid value exist, before anything is serialized or signed.
type DocumentValidationError struct {
	Message string
}

func (e *DocumentValidationError) Error() string {
	return e.Message
}

// check is the one place a refusal is worded, so every message reads "UJPnn-nn field problem" and cites the
// field's UJP code. The first failed check wins and the rest are skipped, as the first throw does in Java.
type check struct {
	err error
}

func (c *check) that(holds bool, ujp, field, problem string) {
	if c.err == nil && !holds {
		c.err = &DocumentValidationError{Message: ujp + " " + field + " " + problem}
	}
}

// thatf is that with a problem computed only when the check fails.
func (c *check) thatf(holds bool, ujp, field string, problem func() string) {
	if c.err == nil && !holds {
		c.that(false, ujp, field, problem())
	}
}

func (c *check) present(present bool, ujp, field string) {
	c.that(present, ujp, field, "is required")
}

func (c *check) required(value, ujp, field string, maxLength int) {
	c.that(!isBlank(value), ujp, field, "is required")
	c.that(length(value) <= maxLength, ujp, field, fmt.Sprintf("is at most %d characters", maxLength))
}

// optional checks a value that may be left out. Go has no null string, so "" is the absent value, and a value
// of whitespace alone is a missing value pretending to be present.
func (c *check) optional(value, ujp, field string, maxLength int) {
	if value == "" {
		return
	}
	c.that(!isBlank(value), ujp, field, "must not be blank; omit it instead")
	c.that(length(value) <= maxLength, ujp, field, fmt.Sprintf("is at most %d characters", maxLength))
}

func (c *check) decimals(value decimal.Decimal, maxScale int32, ujp, field string) {
	if c.err != nil {
		return
	}
	c.that(value.StripTrailingZeros().Scale() <= maxScale, ujp, field,
		fmt.Sprintf("has at most %d decimals; the model refuses rather than rounds", maxScale))
}

// amount checks a Decimal 15.2 amount that may not be negative: UJP08-08, UJP08-11 and UJP08-12 since the
// 19.10.2026 changelog.
func (c *check) amount(value decimal.Decimal, ujp, field string) {
	c.that(value.Defined() && value.Sign() >= 0, ujp, field, "must be an amount of zero or more")
	c.decimals(value, 2, ujp, field)
}

// wholeInMkd is the 19.10.2026 note: a fraction is for a foreign currency, and an MKD sum is a whole number.
func (c *check) wholeInMkd(value decimal.Decimal, ujp, field string) {
	if c.err != nil {
		return
	}
	c.that(value.StripTrailingZeros().Scale() <= 0, ujp, field,
		"must be a whole number in MKD: decimal values are used only for foreign currencies (changelog 19.10.2026)")
}

// isBlank is Java's String.isBlank: empty, or whitespace alone by Character.isWhitespace.
func isBlank(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return !jsontree.IsJavaWhitespace(r) }) < 0
}

// length is Java's String.length: UTF-16 code units, which is what UJP's page lengths were checked against in
// the Java library. Every Cyrillic letter is one unit, as it is one rune.
func length(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}
