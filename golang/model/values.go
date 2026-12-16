package model

import (
	"math/big"
	"regexp"

	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/decimal"
)

// Address is a complete address (UJP03-07, UJP05-07): street, number, postal code and city. All four parts are
// mandatory on every scoped kind, so a missing part is refused here by name. The lengths differ by kind (310 is
// shorter) and are checked when the address joins a document. The zero Address is no address.
type Address struct {
	street, number, postalCode, city string
}

// NewAddress checks and returns the address.
func NewAddress(street, number, postalCode, city string) (Address, error) {
	var c check
	c.required(street, "UJP03-07-01", "address.street", 80)
	c.required(number, "UJP03-07-02", "address.number", 20)
	c.required(postalCode, "UJP03-07-03", "address.postalCode", 10)
	c.required(city, "UJP03-07-04", "address.city", 60)
	if c.err != nil {
		return Address{}, c.err
	}
	return Address{street: street, number: number, postalCode: postalCode, city: city}, nil
}

func (a Address) Street() string     { return a.street }
func (a Address) Number() string     { return a.number }
func (a Address) PostalCode() string { return a.postalCode }
func (a Address) City() string       { return a.city }

// IsZero reports whether a is the zero Address, which stands for no address.
func (a Address) IsZero() bool { return a == Address{} }

// Country is a party's country as the code list gives it (UJP03-01/-02, UJP05-01/-02): an ISO code and the
// country's name. The code list is named by the gateway, not closed here.
type Country struct {
	code, name string
}

// CountryMK is the default for a party: the examples all use the Latin letters MK.
var CountryMK = Country{code: "MK", name: "Северна Македонија"}

// NewCountry checks and returns the country.
func NewCountry(code, name string) (Country, error) {
	var c check
	c.required(code, "UJP03-01", "country.code", 3)
	c.required(name, "UJP03-02", "country.name", 50)
	if c.err != nil {
		return Country{}, c.err
	}
	return Country{code: code, name: name}, nil
}

func (c Country) Code() string { return c.code }
func (c Country) Name() string { return c.name }

// IsZero reports whether c is the zero Country, which stands for none given.
func (c Country) IsZero() bool { return c == Country{} }

// Subsidiary is a branch of a party (UJP03-08 to UJP03-10, UJP05-08 to UJP05-10), for a buyer the place of
// delivery. Every part is optional, but a subsidiary with none is refused: it would say nothing. The address is
// one string of up to 100 characters, as the page types it. The zero Subsidiary is no subsidiary.
type Subsidiary struct {
	code, name, address string
}

// NewSubsidiary checks and returns the subsidiary; "" leaves a part out.
func NewSubsidiary(code, name, address string) (Subsidiary, error) {
	var c check
	c.optional(code, "UJP03-08", "subsidiary.code", 20)
	c.optional(name, "UJP03-09", "subsidiary.name", 150)
	c.optional(address, "UJP03-10", "subsidiary.address", 100)
	c.that(code != "" || name != "" || address != "", "UJP03-08", "subsidiary", "needs a code, a name or an address")
	if c.err != nil {
		return Subsidiary{}, c.err
	}
	return Subsidiary{code: code, name: name, address: address}, nil
}

func (s Subsidiary) Code() string    { return s.code }
func (s Subsidiary) Name() string    { return s.name }
func (s Subsidiary) Address() string { return s.address }

// IsZero reports whether s is the zero Subsidiary, which stands for none.
func (s Subsidiary) IsZero() bool { return s == Subsidiary{} }

// AttributeType is the format of an attribute's value (UJP07-26-03, UJP12-01-03). The zero AttributeType is
// none.
type AttributeType int

const (
	// AttributeStr is text.
	AttributeStr AttributeType = iota + 1
	// AttributeDec is a decimal number.
	AttributeDec
	// AttributeInt is a whole number.
	AttributeInt
	// AttributeDate is a date, YYYY-MM-DD.
	AttributeDate
)

// String is the type's name as UJP writes it: STR, DEC, INT or DATE.
func (t AttributeType) String() string {
	switch t {
	case AttributeStr:
		return "STR"
	case AttributeDec:
		return "DEC"
	case AttributeInt:
		return "INT"
	case AttributeDate:
		return "DATE"
	}
	return "null"
}

// Attribute is an additional field on a line or on the document (UJP07-26, UJP12-01), for data the structured
// fields have no place for. The value is checked against the declared type: the gateway could only discover a
// mismatch after the signature was made.
type Attribute struct {
	name, value string
	typ         AttributeType
}

// NewAttribute checks and returns the attribute.
func NewAttribute(name, value string, typ AttributeType) (Attribute, error) {
	var c check
	c.required(name, "UJP12-01-01", "attribute.name", 100)
	c.required(value, "UJP12-01-02", "attribute.value", 100)
	c.present(typ != 0, "UJP12-01-03", "attribute.type")
	if c.err == nil {
		c.that(fits(value, typ), "UJP12-01-02", "attribute.value", "is not a valid "+typ.String()+": "+value)
	}
	if c.err != nil {
		return Attribute{}, c.err
	}
	return Attribute{name: name, value: value, typ: typ}, nil
}

func fits(value string, typ AttributeType) bool {
	switch typ {
	case AttributeDec:
		_, err := decimal.Parse(value)
		return err == nil
	case AttributeInt:
		_, ok := new(big.Int).SetString(value, 10)
		return ok
	case AttributeDate:
		_, err := civil.ParseDate(value)
		return err == nil
	}
	return true
}

func (a Attribute) Name() string        { return a.name }
func (a Attribute) Value() string       { return a.value }
func (a Attribute) Type() AttributeType { return a.typ }

// Advance is an advance already paid, deducted on a final invoice (UJP08-06 to UJP08-08). UJP08-08 is Decimal
// 15.2 since 19.10.2026, refused beyond two decimals rather than rounded: the caller states the money. Document
// refuses a fraction in MKD, where the changelog says the sum is a whole number. The zero Advance is none.
type Advance struct {
	date        civil.Date
	description string
	amount      decimal.Decimal
}

// NewAdvance checks and returns the advance; a zero date and "" leave them out.
func NewAdvance(date civil.Date, description string, amount decimal.Decimal) (Advance, error) {
	var c check
	c.optional(description, "UJP08-07", "advance.description", 50)
	c.amount(amount, "UJP08-08", "advance.amount")
	if c.err != nil {
		return Advance{}, c.err
	}
	return Advance{date: date, description: description, amount: amount}, nil
}

func (a Advance) Date() civil.Date        { return a.date }
func (a Advance) Description() string     { return a.description }
func (a Advance) Amount() decimal.Decimal { return a.amount }

// IsZero reports whether a is the zero Advance, which stands for none.
func (a Advance) IsZero() bool { return a == Advance{} }

// Adjustments are amounts that change what is payable without entering the tax base (UJP08-11, UJP08-12):
// default interest added, a financial discount taken off. Decimal 15.2 since 19.10.2026, refused beyond two
// decimals rather than rounded; Document refuses a fraction in MKD. An undefined amount counts as 0.
type Adjustments struct {
	increase, decrease decimal.Decimal
}

// AdjustmentsNone is no increase and no decrease.
var AdjustmentsNone = Adjustments{increase: decimal.Zero, decrease: decimal.Zero}

// NewAdjustments checks and returns the adjustments.
func NewAdjustments(increase, decrease decimal.Decimal) (Adjustments, error) {
	if !increase.Defined() {
		increase = decimal.Zero
	}
	if !decrease.Defined() {
		decrease = decimal.Zero
	}
	var c check
	c.amount(increase, "UJP08-11", "adjustments.increase")
	c.amount(decrease, "UJP08-12", "adjustments.decrease")
	if c.err != nil {
		return Adjustments{}, c.err
	}
	return Adjustments{increase: increase, decrease: decrease}, nil
}

func (a Adjustments) Increase() decimal.Decimal { return a.increase }
func (a Adjustments) Decrease() decimal.Decimal { return a.decrease }

// BasePrice is the price before the amounts article 17 of the VAT law adds to the tax base, such as an excise
// duty (UJP07-22 to UJP07-25). base + add - deduct must equal the line's unit price; a line that does not add up
// is refused. An undefined add or deduct counts as 0. The zero BasePrice is none.
type BasePrice struct {
	base, add, deduct decimal.Decimal
	typ               string
}

// NewBasePrice checks and returns the base price; typ "" leaves the type out.
func NewBasePrice(base, add, deduct decimal.Decimal, typ string) (BasePrice, error) {
	var c check
	c.present(base.Defined(), "UJP07-22", "basePrice.base")
	if !add.Defined() {
		add = decimal.Zero
	}
	if !deduct.Defined() {
		deduct = decimal.Zero
	}
	if c.err == nil {
		c.that(base.Sign() >= 0, "UJP07-22", "basePrice.base", "must not be negative")
		c.that(add.Sign() >= 0, "UJP07-23", "basePrice.add", "is a positive number")
		c.that(deduct.Sign() >= 0, "UJP07-24", "basePrice.deduct", "is a positive number")
		c.decimals(base, 4, "UJP07-22", "basePrice.base")
		c.decimals(add, 4, "UJP07-23", "basePrice.add")
		c.decimals(deduct, 4, "UJP07-24", "basePrice.deduct")
	}
	c.optional(typ, "UJP07-25", "basePrice.type", 30)
	if c.err != nil {
		return BasePrice{}, c.err
	}
	return BasePrice{base: base, add: add, deduct: deduct, typ: typ}, nil
}

func (b BasePrice) Base() decimal.Decimal   { return b.base }
func (b BasePrice) Add() decimal.Decimal    { return b.add }
func (b BasePrice) Deduct() decimal.Decimal { return b.deduct }
func (b BasePrice) Type() string            { return b.typ }

// IsZero reports whether b is the zero BasePrice, which stands for none.
func (b BasePrice) IsZero() bool { return b == BasePrice{} }

func (b BasePrice) unitPrice() decimal.Decimal {
	return b.base.Add(b.add).Sub(b.deduct)
}

// euid is the shape of the textual UUID, 8-4-4-4-12 hexadecimal digits.
var euid = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Reference is a document this one refers to (UJP02-01): a delivery note, an order, or, for a storno or a
// correction, the original. Once a reference is used all four parts are mandatory, which the number of a
// reference to an e-invoice (its EUID, 36 characters) fits.
//
// On type ST or KR the number must be a valid EUID (changelog 22.10.2026). The check is the shape of the textual
// UUID, 8-4-4-4-12 hexadecimal digits: the published EUIDs are version 7, but no document says the gateway pins
// the version, and only the gateway knows whether the document exists. Any other type may carry a number that is
// not an EUID (UJP02-01-04).
type Reference struct {
	typ    RefDocumentType
	date   civil.Date
	number string
}

// NewReference checks and returns the reference.
func NewReference(typ RefDocumentType, date civil.Date, number string) (Reference, error) {
	var c check
	c.present(!typ.IsZero(), "UJP02-01-01", "reference.type")
	c.present(!date.IsZero(), "UJP02-01-03", "reference.date")
	c.required(number, "UJP02-01-04", "reference.number", 36)
	c.thatf(!typ.NamesAnOriginal() || euid.MatchString(number), "UJP02-01-04", "reference.number", func() string {
		return "must be the EUID of the original (8-4-4-4-12 hexadecimal digits) on type " + typ.Code() +
			" (changelog 22.10.2026)"
	})
	if c.err != nil {
		return Reference{}, c.err
	}
	return Reference{typ: typ, date: date, number: number}, nil
}

func (r Reference) Type() RefDocumentType { return r.typ }
func (r Reference) Date() civil.Date      { return r.date }
func (r Reference) Number() string        { return r.number }
