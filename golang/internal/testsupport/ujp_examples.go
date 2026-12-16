package testsupport

import (
	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/model"
)

// Synthetic worked examples, written for this library: one document per scoped kind and mode and one per feature
// UJP's primer covers (an ordinary invoice, several VAT groups, a reference, a discount, an increase or decrease
// of the amount to pay, document and line attributes, a storno, a correction, 110, 120, 130, 310 and 170), built
// through this library's own model. Only the inputs are here: the amounts the model derives are asserted against
// numbers computed independently under the library's rounding rules (HALF_UP; line amounts unrounded to 4
// decimals, totals to 2, docGrossAmountR whole). The party is invented and is both seller and buyer.

const (
	euidOfTheStornoed   = "01a00000-0000-7000-8000-000000000001"
	euidOfTheCorrected  = "01a00000-0000-7000-8000-000000000002"
	euidOfTheReferenced = "01a00000-0000-7000-8000-000000000003"
)

var (
	// UnprintedTimestamp is the timestamp of the kind-100 goldens: UJP's examples of kind 100 print none
	// (the bare body, or a document with a reason beside it), so it is this library's own choice.
	UnprintedTimestamp = civil.MustParseDateTime("2026-10-21T10:00:00")
	// BodyOnlyTimestamp is the timestamp of the 110, 120 and 130 goldens, whose examples in UJP's
	// primer are the bare body.
	BodyOnlyTimestamp = civil.MustParseDateTime("2026-08-12T10:00:00")
	// CashTimestamp is the timestamp UJP's 310 example prints, kept for the 310 golden.
	CashTimestamp = civil.MustParseDateTime("2026-09-01T12:07:55")
)

func sampleTaxpayer() model.Party {
	company := Must(model.Company("ПРИМЕР ТРГОВИЈА ДООЕЛ СКОПЈЕ", "4030026123456",
		Must(model.NewAddress("БУЛЕВАР ПРИМЕР", "12/3", "1000", "СКОПЈЕ-ЦЕНТАР"))))
	return Must(company.WithVatNumber("МК4030026123456"))
}

func testItemBuilder(unitPrice string) *model.LineBuilder {
	return model.NewLineBuilder().
		Sku("000000000000000000000000000101").
		SenderCode("ART-001").
		Description("ПРИМЕР АРТИКЛ 1").
		Unit("пар").
		Quantity("1").
		UnitPrice(unitPrice).
		StandardRate(model.DdvA).
		DomesticProduct(true)
}

func testItem(unitPrice string) model.Line {
	return Must(testItemBuilder(unitPrice).Build())
}

func wirelessMouse() model.Line {
	return Must(model.NewLineBuilder().
		Sku("000000000103").
		SenderCode("ART-003").
		Description("ПРИМЕР АРТИКЛ 3").
		Unit("парче").
		Quantity("1").
		UnitPrice("41.99").
		StandardRate(model.DdvA).
		DomesticProduct(true).
		Build())
}

func header(number, id, date, turnoverDate string) model.Header {
	h := Must(model.NewHeader(number, id, civil.MustParseDate(date)))
	if turnoverDate == "" {
		return h
	}
	return h.WithTurnoverDate(civil.MustParseDate(turnoverDate))
}

func cash() model.Payment         { return model.PaymentOf(model.P10) }
func card() model.Payment         { return model.PaymentOf(model.P11) }
func noTypeStated() model.Payment { return model.PaymentOf(model.PaymentType{}) }

func ordinary100(number, id, turnoverDate string) *model.DocumentBuilder {
	return model.NewDocumentBuilder(model.Invoice).
		Header(header(number, id, "2026-10-21", turnoverDate)).
		Seller(sampleTaxpayer()).
		Buyer(sampleTaxpayer()).
		Payment(cash())
}

// ExampleInvoice is an ordinary invoice: one DDV-A line of 423.73.
func ExampleInvoice() model.Document {
	return Must(ordinary100("100-1001/2026", "1001", "2026-10-06").Line(testItem("423.73")).Build())
}

// ExampleMultiItemInvoice has two VAT groups: a DDV-A line of 423.73 and a DDV-B line of 130, whose gross of
// 636.5 rounds half-up to 637 (banker's rounding would give 636).
func ExampleMultiItemInvoice() model.Document {
	return Must(ordinary100("100-1001/2026", "1001", "2026-10-06").
		Line(testItem("423.73")).
		Line(Must(model.NewLineBuilder().Sku("000000000000000000000000000102").SenderCode("ART-002").
			Description("ПРИМЕР АРТИКЛ 2").Unit("литар").Quantity("1").UnitPrice("130").
			StandardRate(model.DdvB).Build())).
		Build())
}

// ExampleInvoiceWithReference carries a reference of type SYS to an e-invoice. UJP's primer prints the name
// "Фактура" for the type; the code list's name is "Од систем", which is what this library writes.
func ExampleInvoiceWithReference() model.Document {
	return Must(ordinary100("100-1001/2026", "1001", "2026-10-06").
		Reference(Must(model.NewReference(model.RefSYS, civil.MustParseDate("2026-10-21"), euidOfTheReferenced))).
		Line(testItem("423.73")).
		Build())
}

// ExampleInvoiceWithDiscount takes 15 off the unit price. UJP's primer also prints docGlobalDiscountAmount, which
// no table documents and the library does not write.
func ExampleInvoiceWithDiscount() model.Document {
	return Must(ordinary100("100-1001/2026", "1001", "2026-10-06").
		Line(Must(testItemBuilder("423.73").UnitDiscount("15").Build())).
		Build())
}

// ExampleInvoiceWithIncrease adds a docAmountIncrease of 120 to the amount to pay.
func ExampleInvoiceWithIncrease() model.Document {
	return Must(ordinary100("100-1001/2026", "1001", "2026-10-06").
		Adjustments(Must(model.NewAdjustments(decimal.MustParse("120"), decimal.Decimal{}))).
		Line(testItem("423.73")).
		Build())
}

// ExampleInvoiceWithDecrease takes a docAmountDecrease of 120 off the amount to pay.
func ExampleInvoiceWithDecrease() model.Document {
	return Must(ordinary100("100-1001/2026", "1001", "2026-10-06").
		Adjustments(Must(model.NewAdjustments(decimal.Decimal{}, decimal.MustParse("120")))).
		Line(testItem("423.73")).
		Build())
}

// ExampleInvoiceWithDocumentAttribute carries one document attribute.
func ExampleInvoiceWithDocumentAttribute() model.Document {
	return Must(ordinary100("100-1001/2026", "1001", "2026-10-06").
		Attribute(Must(model.NewAttribute("Пример атрибут", "123", model.AttributeStr))).
		Line(testItem("423.73")).
		Build())
}

// ExampleInvoiceWithLineAttribute carries one attribute on its line.
func ExampleInvoiceWithLineAttribute() model.Document {
	return Must(ordinary100("100-1001/2026", "1001", "2026-10-06").
		Line(Must(testItemBuilder("423.73").
			Attributes([]model.Attribute{Must(model.NewAttribute("Пример атрибут", "10", model.AttributeStr))}).
			Build())).
		Build())
}

// ExampleStornoOriginal is the invoice the storno voids.
func ExampleStornoOriginal() model.Document {
	return Must(model.NewDocumentBuilder(model.Invoice).
		Header(header("100-1002/2026", "1002", "2026-10-21", "2026-10-21")).
		Seller(sampleTaxpayer()).
		Buyer(sampleTaxpayer()).
		Payment(noTypeStated()).
		Line(wirelessMouse()).
		Build())
}

// ExampleInvoiceStorno voids ExampleStornoOriginal: the quantity is -1 and every total is negative.
func ExampleInvoiceStorno() model.Document {
	return Must(model.NewDocumentBuilder(model.Invoice).
		Header(header("100-1003/2026", "1003", "2026-10-21", "2026-10-21")).
		Mode(Must(model.NewStorno(model.S1, "test"))).
		Reference(Must(model.NewReference(model.RefST, civil.MustParseDate("2026-10-21"), euidOfTheStornoed))).
		Seller(sampleTaxpayer()).
		Buyer(sampleTaxpayer()).
		Payment(noTypeStated()).
		Line(wirelessMouse()).
		Build())
}

// ExampleCorrectionOriginal is the invoice the correction replaces.
func ExampleCorrectionOriginal() model.Document {
	return Must(model.NewDocumentBuilder(model.Invoice).
		Header(header("100-1004/2026", "1004", "2026-10-21", "2026-10-21")).
		Seller(sampleTaxpayer()).
		Buyer(sampleTaxpayer()).
		Payment(cash()).
		Line(testItem("423.73")).
		Build())
}

// ExampleInvoiceCorrection replaces ExampleCorrectionOriginal with the quantity corrected to 4.
func ExampleInvoiceCorrection() model.Document {
	return Must(model.NewDocumentBuilder(model.Invoice).
		Header(header("100-1005/2026", "1005", "2026-10-21", "2026-10-21")).
		Mode(Must(model.NewCorrection(model.C02, "test"))).
		Reference(Must(model.NewReference(model.RefKR, civil.MustParseDate("2026-10-21"), euidOfTheCorrected))).
		Seller(sampleTaxpayer()).
		Buyer(sampleTaxpayer()).
		Payment(cash()).
		Line(Must(testItemBuilder("423.73").Quantity("4").Build())).
		Build())
}

// ExampleCreditNote is a credit note, kind 110.
func ExampleCreditNote() model.Document {
	return Must(model.NewDocumentBuilder(model.CreditNote).
		Header(header("110-2001/2026", "2001", "2026-08-12", "")).
		Seller(sampleTaxpayer()).
		Buyer(sampleTaxpayer()).
		Line(testItem("712")).
		Build())
}

// ExampleDebitNote is a debit note, kind 120.
func ExampleDebitNote() model.Document {
	return Must(model.NewDocumentBuilder(model.DebitNote).
		Header(header("120-2002/2026", "2002", "2026-08-12", "")).
		Seller(sampleTaxpayer()).
		Buyer(sampleTaxpayer()).
		Line(testItem("712")).
		Build())
}

// ExampleAdvanceInvoice is an advance invoice, kind 130.
func ExampleAdvanceInvoice() model.Document {
	return Must(model.NewDocumentBuilder(model.AdvanceInvoice).
		Header(header("130-2003/2026", "2003", "2026-08-12", "")).
		Seller(sampleTaxpayer()).
		Buyer(sampleTaxpayer()).
		Payment(card()).
		Line(testItem("712")).
		Build())
}

// ExampleCashTurnover is an invoice for registered cash turnover, kind 310.
func ExampleCashTurnover() model.Document {
	return Must(model.NewDocumentBuilder(model.CashTurnover).
		Header(header("310-3001/2026", "3001", "2026-09-01", "2026-09-01")).
		Seller(sampleTaxpayer()).
		Buyer(sampleTaxpayer()).
		Payment(card()).
		Line(testItem("423.73")).
		Build())
}

// ExampleNaturalPersonInvoice is the kind-170 document, which UJP's primer has no example of: the taxpayer sells
// one test item to a private buyer known by name, address and email. Both suites pin its output in
// natural-person-invoice.json.
func ExampleNaturalPersonInvoice() model.Document {
	buyer := Must(Must(model.NaturalPerson("Ана Петровска",
		Must(model.NewAddress("ИЛИНДЕНСКА", "5", "6000", "ОХРИД")))).WithEmail("ana.petrovska@example.mk"))
	return Must(model.NewDocumentBuilder(model.NaturalPersonInvoice).
		Header(header("170-1006/2026", "1006", "2026-10-21", "2026-10-06")).
		Seller(sampleTaxpayer()).
		Buyer(buyer).
		Line(testItem("423.73")).
		Build())
}
