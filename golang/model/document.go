package model

import (
	"fmt"
	"slices"

	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/internal/money"
)

// Document is a sales document as UJP describes it: a kind, a header, the mode (ordinary, storno or correction),
// references, the two parties, payment, lines, an advance deducted and adjustments. Its totals and its
// per-indicator VAT totals are derived from the lines on every call and never accepted from the caller, so a
// document cannot disagree with its own arithmetic.
//
// NewDocument validates against the kind and refuses a missing mandatory field by name, with the field's UJP
// code in the message, before anything is serialized or signed. The model follows UJP's concepts but names no
// wire field and knows no JSON.
//
// Lines describes the lines as the caller sees them, with positive quantities, also for a storno;
// EffectiveLines is what the document carries, with every quantity negated on a storno. Build a document with
// NewDocumentBuilder.
type Document struct {
	kind        DocumentKind
	header      Header
	mode        Mode
	references  []Reference
	seller      Party
	buyer       Party
	payment     Payment
	lines       []Line
	advance     Advance
	adjustments Adjustments
	attributes  []Attribute
}

// DocumentFields is every field of a Document, for NewDocument. A nil Mode is Ordinary, zero Adjustments are
// none, and a zero Payment or Advance is left out.
type DocumentFields struct {
	Kind        DocumentKind
	Header      Header
	Mode        Mode
	References  []Reference
	Seller      Party
	Buyer       Party
	Payment     Payment
	Lines       []Line
	Advance     Advance
	Adjustments Adjustments
	Attributes  []Attribute
}

// NewDocument checks the document against its kind and returns it.
func NewDocument(f DocumentFields) (Document, error) {
	var c check
	c.present(f.Kind != 0, "UJP01-01", "kind")
	c.present(!f.Header.IsZero(), "UJP01", "header")
	if c.err != nil {
		return Document{}, c.err
	}
	if f.Mode == nil {
		f.Mode = Ordinary{}
	}
	if !f.Adjustments.increase.Defined() && !f.Adjustments.decrease.Defined() {
		f.Adjustments = AdjustmentsNone
	}
	checkHeader(&c, f.Kind, f.Header)
	checkReferences(&c, f.Mode, f.References)
	checkParty(&c, f.Kind, f.Seller, "seller", "UJP03")
	if c.err == nil {
		c.that(f.Seller.Tin() != "", "UJP03-03", "seller.tin", "is required: a seller is always an identified business")
	}
	checkBuyer(&c, f.Kind, f.Buyer)
	checkPayment(&c, f.Kind, f.Payment)
	checkWholeInMkd(&c, f.Payment, f.Advance, f.Adjustments)
	checkLines(&c, f.Kind, f.Lines)
	c.that(f.Advance.IsZero() || f.Kind.AllowsAdvanceDeduction(), "UJP08-06", "advance",
		"is not on the page of a "+f.Kind.Code())
	c.that(len(f.Attributes) == 0 || f.Kind.AllowsAttributes(), "UJP12-01", "attributes",
		"are not on the page of a "+f.Kind.Code())
	if c.err != nil {
		return Document{}, c.err
	}
	return Document{kind: f.Kind, header: f.Header, mode: f.Mode, references: cloneOrNil(f.References),
		seller: f.Seller, buyer: f.Buyer, payment: f.Payment, lines: cloneOrNil(f.Lines), advance: f.Advance,
		adjustments: f.Adjustments, attributes: cloneOrNil(f.Attributes)}, nil
}

func cloneOrNil[T any](items []T) []T {
	if len(items) == 0 {
		return nil
	}
	return slices.Clone(items)
}

// Fields returns every field of d.
func (d Document) Fields() DocumentFields {
	return DocumentFields{Kind: d.kind, Header: d.header, Mode: d.mode, References: d.References(),
		Seller: d.seller, Buyer: d.buyer, Payment: d.payment, Lines: d.Lines(), Advance: d.advance,
		Adjustments: d.adjustments, Attributes: d.Attributes()}
}

func (d Document) Kind() DocumentKind       { return d.kind }
func (d Document) Header() Header           { return d.header }
func (d Document) Mode() Mode               { return d.mode }
func (d Document) References() []Reference  { return slices.Clone(d.references) }
func (d Document) Seller() Party            { return d.seller }
func (d Document) Buyer() Party             { return d.buyer }
func (d Document) Payment() Payment         { return d.payment }
func (d Document) Lines() []Line            { return slices.Clone(d.lines) }
func (d Document) Advance() Advance         { return d.advance }
func (d Document) Adjustments() Adjustments { return d.adjustments }
func (d Document) Attributes() []Attribute  { return slices.Clone(d.attributes) }

// IsZero reports whether d is the zero Document, which no constructor returns.
func (d Document) IsZero() bool { return d.kind == 0 }

// EffectiveLines are the lines as the document carries them: every quantity negated on a storno, as given
// otherwise.
func (d Document) EffectiveLines() []Line {
	if _, storno := d.mode.(Storno); storno {
		negated := make([]Line, len(d.lines))
		for i, line := range d.lines {
			negated[i] = line.negated()
		}
		return negated
	}
	return d.Lines()
}

// Currency is the currency of the payment, and MKD where there is no payment group (110 and 120) or no
// currency.
func (d Document) Currency() Currency {
	if d.payment.IsZero() {
		return MKD
	}
	return d.payment.currency
}

// Totals are UJP08, derived from EffectiveLines.
func (d Document) Totals() DocumentTotals {
	return computeTotals(d.EffectiveLines(), d.advance, d.adjustments, d.Currency())
}

// VatTotals are UJP09: one entry per tax indicator and rate group, in first-appearance order.
func (d Document) VatTotals() []VatTotal {
	return computeVatTotals(d.EffectiveLines())
}

func checkHeader(c *check, kind DocumentKind, header Header) {
	c.that(length(header.ID()) <= kind.DocIDMaxLength(), "UJP01-11", "id",
		fmt.Sprintf("is at most %d characters on a %s", kind.DocIDMaxLength(), kind.Code()))
	c.that(!header.TurnoverDate().IsZero() || !kind.RequiresTurnoverDate(), "UJP01-06", "turnoverDate",
		"is required on a "+kind.Code())
	c.that(header.Indicator() == 0 || header.Indicator().ValidOn(kind), "UJP01-15", "indicator",
		"is not valid on a "+kind.Code()+": "+header.Indicator().String())
}

func checkReferences(c *check, mode Mode, references []Reference) {
	stornoed, corrected := 0, 0
	for _, reference := range references {
		switch reference.Type().Code() {
		case "ST":
			stornoed++
		case "KR":
			corrected++
		}
	}
	switch mode.(type) {
	case Storno:
		c.that(stornoed == 1, "UJP02-01-01", "references",
			"needs exactly one reference of type ST naming the original, to be stornoed")
		c.that(corrected == 0, "UJP02-01-01", "references",
			"may not contain type KR on a storno: a storno names its original with ST (changelog 22.10.2026)")
	case Correction:
		c.that(corrected == 1, "UJP02-01-01", "references",
			"needs exactly one reference of type KR naming the original, to be corrected")
		c.that(stornoed == 0, "UJP02-01-01", "references",
			"may not contain type ST on a correction: a correction names its original with KR (changelog 22.10.2026)")
	default:
		c.that(stornoed+corrected == 0, "UJP02-01-01", "references",
			"may not contain type ST or KR on an ordinary document: they name the original of a storno or a correction")
	}
}

func checkBuyer(c *check, kind DocumentKind, buyer Party) {
	c.present(!buyer.IsZero(), "UJP05", "buyer")
	if c.err != nil {
		return
	}
	if kind.BillsNaturalPerson() {
		checkNaturalPersonBuyer(c, kind, buyer)
		return
	}
	c.that(!buyer.IsNaturalPerson(), "UJP05-03", "buyer.tin", "is required: a natural-person buyer is billed on a "+
		NaturalPersonInvoice.Code())
	c.that(buyer.Tin() != "" || buyer.Country() != CountryMK, "UJP05-03", "buyer.tin",
		"is required for a buyer in "+CountryMK.Code()+"; foreignTin is for a non-resident")
	checkParty(c, kind, buyer, "buyer", "UJP05")
}

// checkNaturalPersonBuyer checks the 170 buyer group, which holds a name, an address and an email. A tax number
// would make the buyer a business, which is billed on another kind; the other fields have no row to be written
// to, and the missing country row leaves no way to state a buyer outside MK.
func checkNaturalPersonBuyer(c *check, kind DocumentKind, buyer Party) {
	onKind := "is not on the page of a " + kind.Code() + ", whose buyer is a natural person"
	c.that(buyer.IsNaturalPerson(), "UJP05-03", "buyer.tin", onKind)
	c.that(buyer.VatNumber() == "", "UJP05-05", "buyer.vatNumber", onKind)
	c.that(buyer.Subsidiary().IsZero(), "UJP05-08", "buyer.subsidiary", onKind)
	c.that(buyer.Contact() == "", "UJP05-11", "buyer.contact", onKind)
	c.that(buyer.Country() == CountryMK, "UJP05-01", "buyer.country", onKind)
	checkParty(c, kind, buyer, "buyer", "UJP05")
}

func checkParty(c *check, kind DocumentKind, party Party, side, ujp string) {
	c.present(!party.IsZero(), ujp, side)
	if c.err != nil {
		return
	}
	c.that(length(party.Name()) <= kind.PartyNameMaxLength(), ujp+"-06", side+".name",
		fmt.Sprintf("is at most %d characters on a %s", kind.PartyNameMaxLength(), kind.Code()))
	c.present(!party.Address().IsZero(), ujp+"-07", side+".address")
	if c.err != nil {
		return
	}
	address := party.Address()
	c.that(length(address.Street()) <= kind.StreetMaxLength(), ujp+"-07-01", side+".address.street",
		fmt.Sprintf("is at most %d characters on a %s", kind.StreetMaxLength(), kind.Code()))
	c.that(length(address.Number()) <= kind.StreetNumberMaxLength(), ujp+"-07-02", side+".address.number",
		fmt.Sprintf("is at most %d characters on a %s", kind.StreetNumberMaxLength(), kind.Code()))
	subsidiary := party.Subsidiary()
	c.that(subsidiary.IsZero() || subsidiary.Name() == "" || length(subsidiary.Name()) <= kind.SubsidiaryNameMaxLength(),
		ujp+"-09", side+".subsidiary.name",
		fmt.Sprintf("is at most %d characters on a %s", kind.SubsidiaryNameMaxLength(), kind.Code()))
}

func checkPayment(c *check, kind DocumentKind, payment Payment) {
	c.that(payment.IsZero() || kind.AllowsPayment(), "UJP10", "payment", "is not on the page of a "+kind.Code())
	c.that(!kind.RequiresPaymentType() || (!payment.IsZero() && !payment.Type().IsZero()), "UJP10-01",
		"payment.type", "is required on a "+kind.Code())
}

func checkWholeInMkd(c *check, payment Payment, advance Advance, adjustments Adjustments) {
	if !payment.IsZero() && payment.Currency() != MKD {
		return
	}
	if !advance.IsZero() {
		c.wholeInMkd(advance.Amount(), "UJP08-08", "advance.amount")
	}
	c.wholeInMkd(adjustments.Increase(), "UJP08-11", "adjustments.increase")
	c.wholeInMkd(adjustments.Decrease(), "UJP08-12", "adjustments.decrease")
}

func checkLines(c *check, kind DocumentKind, lines []Line) {
	c.that(len(lines) > 0, "UJP07-01", "lines", "needs at least one line")
	for index, line := range lines {
		if c.err != nil {
			return
		}
		position := fmt.Sprintf("lines[%d]", index+1)
		c.that(line.Quantity().Defined() && line.Quantity().Sign() > 0, "UJP07-08", position+".quantity",
			"must be positive: describe the original's lines, a storno negates them itself")
		c.that(line.Unit() != "" || !kind.RequiresUnit(), "UJP07-07", position+".unit",
			"is required on a "+kind.Code())
		c.that(len(line.attributes) == 0 || kind.AllowsAttributes(), "UJP07-26", position+".attributes",
			"are not on the page of a "+kind.Code())
	}
}

// DocumentTotals are the totals of a document (UJP08), derived from its lines and never accepted from a caller.
// They follow the published rule: the lines' unrounded values are summed, then rounded once, to two decimals.
// The rounded gross, the advance, the increase and the decrease are whole numbers in MKD and carry two decimals
// in a foreign currency (changelog 19.10.2026).
//
// Gross is the sum of the lines' unrounded gross, rounded, and not the rounded net plus the rounded VAT; the two
// can differ by a cent, well inside the gateway's tolerance of 0.1.
type DocumentTotals struct {
	Net, Discount, NetAfterDiscount, Vat decimal.Decimal
	Gross, GrossRounded, AdvanceAmount   decimal.Decimal
	Increase, Decrease, FinalAmount      decimal.Decimal
}

func computeTotals(lines []Line, advance Advance, adjustments Adjustments, currency Currency) DocumentTotals {
	sum := func(value func(Line) decimal.Decimal) decimal.Decimal {
		total := decimal.Zero
		for _, line := range lines {
			total = total.Add(value(line))
		}
		return total
	}
	net := sum(Line.TotalBeforeDiscount)
	discount := sum(Line.TotalDiscount)
	netAfterDiscount := sum(Line.Total)
	vat := sum(Line.TotalVat)
	unroundedGross := sum(Line.TotalWithVat)
	grossRounded := money.GrossRounded(unroundedGross, currency == MKD)
	advanceAmount := decimal.Zero
	if !advance.IsZero() {
		advanceAmount = advance.Amount()
	}
	finalAmount := grossRounded.Sub(advanceAmount).Add(adjustments.Increase()).Sub(adjustments.Decrease())
	return DocumentTotals{Net: money.Total(net), Discount: money.Total(discount),
		NetAfterDiscount: money.Total(netAfterDiscount), Vat: money.Total(vat), Gross: money.Total(unroundedGross),
		GrossRounded: grossRounded, AdvanceAmount: advanceAmount, Increase: adjustments.Increase(),
		Decrease: adjustments.Decrease(), FinalAmount: finalAmount}
}

// VatTotal is the tax base, VAT and total of the lines that share a tax indicator and a rate group (UJP09-01),
// summed from the lines' unrounded values and rounded once to two decimals. Derived, never accepted.
//
// Under a Prenesen indicator the lines carry no VAT and the document totals exclude it, but this entry shows the
// VAT the group's rate would put on the base, with the indicator's note: the description of PRENESEN says it
// appears "кај тоталите по даночен индикатор".
type VatTotal struct {
	Indicator           TaxIndicator
	Group               VatGroup
	Taxable, Vat, Total decimal.Decimal
}

func computeVatTotals(lines []Line) []VatTotal {
	type key struct {
		code  string
		group VatGroup
	}
	var order []key
	grouped := map[key][]Line{}
	for _, line := range lines {
		k := key{line.TaxIndicator().Code(), line.VatGroup()}
		if _, seen := grouped[k]; !seen {
			order = append(order, k)
		}
		grouped[k] = append(grouped[k], line)
	}
	totals := make([]VatTotal, 0, len(order))
	for _, k := range order {
		totals = append(totals, vatTotalOf(grouped[k]))
	}
	return totals
}

// vatTotalOf sums one group.
//
// ProvisionalSpec: the API description says a PRENESEN indicator shows its VAT in the per-indicator totals with
// a note; that the amount is the base times the group's rate comes from the art. 32 example, which is not
// internally consistent.
func vatTotalOf(group []Line) VatTotal {
	first := group[0]
	transferred := first.TaxIndicator().VatImpact() == Prenesen
	taxable, vat := decimal.Zero, decimal.Zero
	for _, line := range group {
		taxable = taxable.Add(line.Total())
		if transferred {
			vat = vat.Add(line.notionalVat())
		} else {
			vat = vat.Add(line.TotalVat())
		}
	}
	return VatTotal{Indicator: first.TaxIndicator(), Group: first.VatGroup(), Taxable: money.Total(taxable),
		Vat: money.Total(vat), Total: money.Total(taxable.Add(vat))}
}

// DocumentBuilder builds a Document of one kind; the header, the parties and at least one line are required.
type DocumentBuilder struct {
	f DocumentFields
}

// NewDocumentBuilder starts a document of kind.
func NewDocumentBuilder(kind DocumentKind) *DocumentBuilder {
	return &DocumentBuilder{f: DocumentFields{Kind: kind, Mode: Ordinary{}, Adjustments: AdjustmentsNone}}
}

func (b *DocumentBuilder) Header(value Header) *DocumentBuilder { b.f.Header = value; return b }
func (b *DocumentBuilder) Mode(value Mode) *DocumentBuilder     { b.f.Mode = value; return b }
func (b *DocumentBuilder) Reference(value Reference) *DocumentBuilder {
	b.f.References = append(b.f.References, value)
	return b
}
func (b *DocumentBuilder) Seller(value Party) *DocumentBuilder    { b.f.Seller = value; return b }
func (b *DocumentBuilder) Buyer(value Party) *DocumentBuilder     { b.f.Buyer = value; return b }
func (b *DocumentBuilder) Payment(value Payment) *DocumentBuilder { b.f.Payment = value; return b }
func (b *DocumentBuilder) Line(value Line) *DocumentBuilder {
	b.f.Lines = append(b.f.Lines, value)
	return b
}
func (b *DocumentBuilder) Advance(value Advance) *DocumentBuilder { b.f.Advance = value; return b }
func (b *DocumentBuilder) Adjustments(value Adjustments) *DocumentBuilder {
	b.f.Adjustments = value
	return b
}
func (b *DocumentBuilder) Attribute(value Attribute) *DocumentBuilder {
	b.f.Attributes = append(b.f.Attributes, value)
	return b
}

// Build checks and returns the document.
func (b *DocumentBuilder) Build() (Document, error) {
	return NewDocument(b.f)
}
