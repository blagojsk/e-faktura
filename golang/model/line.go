package model

import (
	"slices"

	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/internal/money"
)

// Line is one line of a document (UJP07). The caller gives the quantity, the price before discount, the discount
// per unit and the tax; every other figure on the line is derived here and never accepted, so a line cannot
// disagree with its own arithmetic. Derived values are carried to four decimals and are not rounded further:
// they are summed unrounded into the totals.
//
// The formulas are those of the gateway's API description ("Валидација на износи и тотали"): the unit VAT is the
// unit price after discount times the group's rate, and a total is the quantity times its unit value. The unit
// VAT is zero unless the tax indicator's impact is Standard.
//
// The quantity is positive wherever a caller states it. Only a storno writes a negative one, and Document does
// that for every line at once.
type Line struct {
	sku, senderCode, receiverCode string
	description, unit             string
	quantity, unitPrice           decimal.Decimal
	unitDiscount                  decimal.Decimal
	vatGroup                      VatGroup
	taxIndicator                  TaxIndicator
	domesticProduct               bool
	basePrice                     BasePrice
	attributes                    []Attribute
}

// LineFields is every field of a Line, for NewLine. "" and a zero value leave a field out; an undefined unit
// discount is 0.
type LineFields struct {
	Sku, SenderCode, ReceiverCode string
	Description, Unit             string
	Quantity, UnitPrice           decimal.Decimal
	UnitDiscount                  decimal.Decimal
	VatGroup                      VatGroup
	TaxIndicator                  TaxIndicator
	DomesticProduct               bool
	BasePrice                     BasePrice
	Attributes                    []Attribute
}

// NewLine checks and returns a line of every field.
func NewLine(f LineFields) (Line, error) {
	var c check
	c.optional(f.Sku, "UJP07-02", "sku", 30)
	c.optional(f.SenderCode, "UJP07-03", "senderCode", 30)
	c.optional(f.ReceiverCode, "UJP07-04", "receiverCode", 30)
	c.required(f.Description, "UJP07-06", "description", 300)
	c.optional(f.Unit, "UJP07-07", "unit", 10)
	c.present(f.Quantity.Defined(), "UJP07-08", "quantity")
	if c.err == nil {
		c.that(f.Quantity.Sign() != 0, "UJP07-08", "quantity", "must not be zero")
		c.decimals(f.Quantity, money.LineScale, "UJP07-08", "quantity")
	}
	c.present(f.UnitPrice.Defined(), "UJP07-09", "unitPrice")
	if c.err == nil {
		c.that(f.UnitPrice.Sign() >= 0, "UJP07-09", "unitPrice", "must not be negative; a storno negates the quantity")
		c.decimals(f.UnitPrice, money.LineScale, "UJP07-09", "unitPrice")
	}
	if !f.UnitDiscount.Defined() {
		f.UnitDiscount = decimal.Zero
	}
	if c.err == nil {
		c.that(f.UnitDiscount.Sign() >= 0, "UJP07-10", "unitDiscount", "must not be negative")
		c.that(f.UnitDiscount.Cmp(f.UnitPrice) <= 0, "UJP07-10", "unitDiscount", "must not exceed the unit price")
		c.decimals(f.UnitDiscount, money.LineScale, "UJP07-10", "unitDiscount")
	}
	c.present(f.VatGroup != 0, "UJP07-14", "vatGroup")
	c.present(!f.TaxIndicator.IsZero(), "UJP07-19", "taxIndicator")
	if c.err == nil {
		indicator := f.TaxIndicator
		c.thatf(indicator.Group() == 0 || indicator.Group() == f.VatGroup, "UJP07-14", "vatGroup", func() string {
			return "is " + f.VatGroup.Code() + " but the tax indicator " + indicator.Code() + " belongs to " +
				indicator.Group().Code()
		})
		c.that(indicator.VatImpact() != Marginalna, "UJP07-19", "taxIndicator", indicator.Code()+
			" is a margin-scheme indicator; no obtained document says how the gateway computes it, so the model "+
			"refuses it")
		c.thatf(f.BasePrice.IsZero() || f.BasePrice.unitPrice().Cmp(f.UnitPrice) == 0, "UJP07-22", "basePrice",
			func() string { return "base + add - deduct must equal the unit price " + f.UnitPrice.String() })
	}
	if c.err != nil {
		return Line{}, c.err
	}
	var attributes []Attribute
	if len(f.Attributes) > 0 {
		attributes = slices.Clone(f.Attributes)
	}
	return Line{sku: f.Sku, senderCode: f.SenderCode, receiverCode: f.ReceiverCode, description: f.Description,
		unit: f.Unit, quantity: f.Quantity, unitPrice: f.UnitPrice, unitDiscount: f.UnitDiscount,
		vatGroup: f.VatGroup, taxIndicator: f.TaxIndicator, domesticProduct: f.DomesticProduct,
		basePrice: f.BasePrice, attributes: attributes}, nil
}

func (l Line) Sku() string                   { return l.sku }
func (l Line) SenderCode() string            { return l.senderCode }
func (l Line) ReceiverCode() string          { return l.receiverCode }
func (l Line) Description() string           { return l.description }
func (l Line) Unit() string                  { return l.unit }
func (l Line) Quantity() decimal.Decimal     { return l.quantity }
func (l Line) UnitPrice() decimal.Decimal    { return l.unitPrice }
func (l Line) UnitDiscount() decimal.Decimal { return l.unitDiscount }
func (l Line) VatGroup() VatGroup            { return l.vatGroup }
func (l Line) TaxIndicator() TaxIndicator    { return l.taxIndicator }
func (l Line) DomesticProduct() bool         { return l.domesticProduct }
func (l Line) BasePrice() BasePrice          { return l.basePrice }

// Attributes returns a copy of the line's attributes.
func (l Line) Attributes() []Attribute { return slices.Clone(l.attributes) }

// UnitPriceAfterDiscount is UJP07-11: the unit price after the unit discount.
func (l Line) UnitPriceAfterDiscount() decimal.Decimal {
	return money.Line(l.unitPrice.Sub(l.unitDiscount))
}

// UnitVat is UJP07-12: the VAT on one unit; zero unless the indicator's impact is Standard.
func (l Line) UnitVat() decimal.Decimal {
	if l.taxIndicator.VatImpact() != Standard {
		return money.Line(decimal.Zero)
	}
	return money.Line(l.UnitPriceAfterDiscount().Mul(l.vatGroup.Percent()).MovePointLeft(2))
}

// TotalBeforeDiscount is UJP07-15: quantity times the unit price before discount.
func (l Line) TotalBeforeDiscount() decimal.Decimal {
	return money.Line(l.quantity.Mul(l.unitPrice))
}

// TotalDiscount is the discount on the whole line (quantity times the unit discount), summed into UJP08-02.
func (l Line) TotalDiscount() decimal.Decimal {
	return l.quantity.Mul(l.unitDiscount)
}

// Total is UJP07-16: the tax base of the line, quantity times the unit price after discount.
func (l Line) Total() decimal.Decimal {
	return money.Line(l.quantity.Mul(l.UnitPriceAfterDiscount()))
}

// TotalVat is UJP07-17: quantity times the unit VAT.
func (l Line) TotalVat() decimal.Decimal {
	return money.Line(l.quantity.Mul(l.UnitVat()))
}

// TotalWithVat is UJP07-18: the tax base plus the VAT.
func (l Line) TotalWithVat() decimal.Decimal {
	return l.Total().Add(l.TotalVat())
}

// notionalVat is the VAT the group's rate would put on this line, whatever the impact. Under Prenesen the line
// carries none, but the per-indicator totals show this figure.
func (l Line) notionalVat() decimal.Decimal {
	return money.Line(l.Total().Mul(l.vatGroup.Percent()).MovePointLeft(2))
}

func (l Line) negated() Line {
	l.quantity = l.quantity.Neg()
	return l
}

// LineBuilder builds a Line; the description, quantity, unit price, group and indicator are required. A decimal
// given as text that does not parse is reported by Build.
type LineBuilder struct {
	f        LineFields
	parseErr error
}

// NewLineBuilder starts a line.
func NewLineBuilder() *LineBuilder {
	return &LineBuilder{}
}

func (b *LineBuilder) Sku(value string) *LineBuilder          { b.f.Sku = value; return b }
func (b *LineBuilder) SenderCode(value string) *LineBuilder   { b.f.SenderCode = value; return b }
func (b *LineBuilder) ReceiverCode(value string) *LineBuilder { b.f.ReceiverCode = value; return b }
func (b *LineBuilder) Description(value string) *LineBuilder  { b.f.Description = value; return b }
func (b *LineBuilder) Unit(value string) *LineBuilder         { b.f.Unit = value; return b }

func (b *LineBuilder) parse(text string) decimal.Decimal {
	d, err := decimal.Parse(text)
	if err != nil && b.parseErr == nil {
		b.parseErr = err
	}
	return d
}

// Quantity sets the quantity from its text, e.g. "2.5".
func (b *LineBuilder) Quantity(text string) *LineBuilder { b.f.Quantity = b.parse(text); return b }

// QuantityOf sets the quantity.
func (b *LineBuilder) QuantityOf(value decimal.Decimal) *LineBuilder { b.f.Quantity = value; return b }

// UnitPrice sets the unit price from its text, e.g. "254.24".
func (b *LineBuilder) UnitPrice(text string) *LineBuilder { b.f.UnitPrice = b.parse(text); return b }

// UnitPriceOf sets the unit price.
func (b *LineBuilder) UnitPriceOf(value decimal.Decimal) *LineBuilder {
	b.f.UnitPrice = value
	return b
}

// UnitDiscount sets the discount per unit from its text.
func (b *LineBuilder) UnitDiscount(text string) *LineBuilder {
	b.f.UnitDiscount = b.parse(text)
	return b
}

// UnitDiscountOf sets the discount per unit.
func (b *LineBuilder) UnitDiscountOf(value decimal.Decimal) *LineBuilder {
	b.f.UnitDiscount = value
	return b
}

// StandardRate sets a plain rate group and its own indicator (DDV-A, DDV-V, DDV-B).
func (b *LineBuilder) StandardRate(group VatGroup) *LineBuilder {
	b.f.VatGroup, b.f.TaxIndicator = group, StandardIndicator(group)
	return b
}

// Tax sets a group with an explicit indicator, such as an exemption in group DDV-G.
func (b *LineBuilder) Tax(group VatGroup, indicator TaxIndicator) *LineBuilder {
	b.f.VatGroup, b.f.TaxIndicator = group, indicator
	return b
}

func (b *LineBuilder) DomesticProduct(value bool) *LineBuilder   { b.f.DomesticProduct = value; return b }
func (b *LineBuilder) BasePrice(value BasePrice) *LineBuilder    { b.f.BasePrice = value; return b }
func (b *LineBuilder) Attributes(value []Attribute) *LineBuilder { b.f.Attributes = value; return b }

// Build checks and returns the line.
func (b *LineBuilder) Build() (Line, error) {
	if b.parseErr != nil {
		return Line{}, b.parseErr
	}
	return NewLine(b.f)
}
