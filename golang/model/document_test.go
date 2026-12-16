package model_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/internal/testsupport"
	"github.com/blagojsk/e-faktura/golang/model"
)

const euid = "01a00000-0000-7000-8000-000000000020"

var (
	original  = must(model.NewReference(model.RefST, testsupport.Date, euid))
	corrected = must(model.NewReference(model.RefKR, testsupport.Date, euid))
)

func docOf(kind model.DocumentKind) *model.DocumentBuilder {
	builder := model.NewDocumentBuilder(kind).
		Header(must(model.NewHeader("N-1", "1", testsupport.Date)).WithTurnoverDate(testsupport.Date)).
		Seller(testsupport.Seller()).
		Buyer(testsupport.BuyerFor(kind)).
		Line(testsupport.ConsultingHour("2"))
	if kind.RequiresPaymentType() {
		return builder.Payment(model.PaymentOf(model.P12))
	}
	return builder
}

func assertRefused(t *testing.T, builder *model.DocumentBuilder, message string) {
	t.Helper()
	_, err := builder.Build()
	wantMessage(t, err, message)
}

func headerWithoutTurnover() model.Header {
	return must(model.NewHeader("N-1", "1", testsupport.Date))
}

func TestDocument_aDocumentOfAnyKindIsBuiltFromItsMandatoryParts(t *testing.T) {
	for _, kind := range model.DocumentKinds() {
		t.Run(kind.String(), func(t *testing.T) {
			document := must(docOf(kind).Build())

			if document.Kind() != kind {
				t.Errorf("Kind = %v", document.Kind())
			}
			if document.Mode() != (model.Ordinary{}) {
				t.Errorf("Mode = %v", document.Mode())
			}
			if document.Adjustments() != model.AdjustmentsNone {
				t.Errorf("Adjustments = %+v", document.Adjustments())
			}
			wantCmp(t, document.Totals().Gross, "236")
		})
	}
}

func TestDocument_theTotalsAreDerivedFromTheLines(t *testing.T) {
	document := testsupport.SimpleInvoice()

	totals := document.Totals()
	wantCmp(t, totals.Net, "200")
	wantCmp(t, totals.Discount, "0")
	wantCmp(t, totals.NetAfterDiscount, "200")
	wantCmp(t, totals.Vat, "36")
	wantCmp(t, totals.Gross, "236")
	wantCmp(t, totals.GrossRounded, "236")
	wantCmp(t, totals.FinalAmount, "236")
	wantScale(t, totals.Net, 2)
	wantScale(t, totals.GrossRounded, 0)
}

func TestDocument_theDiscountIsSummedAndTheNetIsTakenBeforeIt(t *testing.T) {
	document := must(testsupport.Invoice().
		Line(must(model.NewLineBuilder().Description("x").Quantity("2").UnitPrice("1694.9153").
			UnitDiscount("169.4915").StandardRate(model.DdvA).Build())).
		Build())

	wantCmp(t, document.Totals().Net, "3389.83")
	wantCmp(t, document.Totals().Discount, "338.98")
	wantCmp(t, document.Totals().NetAfterDiscount, "3050.85")
}

func TestDocument_theFinalAmountTakesTheAdvanceTheIncreaseAndTheDecrease(t *testing.T) {
	document := must(testsupport.Invoice().
		Line(must(model.NewLineBuilder().Description("x").Quantity("1").UnitPrice("847.46").StandardRate(model.DdvA).Build())).
		Advance(must(model.NewAdvance(testsupport.Date, "advance", dec("500")))).
		Adjustments(must(model.NewAdjustments(dec("10"), dec("5")))).
		Build())

	totals := document.Totals()
	wantCmp(t, totals.GrossRounded, "1000")
	wantCmp(t, totals.AdvanceAmount, "500")
	wantCmp(t, totals.Increase, "10")
	wantCmp(t, totals.Decrease, "5")
	wantCmp(t, totals.FinalAmount, "505")
}

func TestDocument_aFractionInMkdIsRefusedByNameAndCitesTheChangelog(t *testing.T) {
	note := " must be a whole number in MKD: decimal values are used only for foreign currencies (changelog 19.10.2026)"
	oneHour := func() *model.DocumentBuilder { return testsupport.Invoice().Line(testsupport.ConsultingHour("1")) }
	assertRefused(t, oneHour().Advance(must(model.NewAdvance(testsupport.Date, "", dec("10.50")))),
		"UJP08-08 advance.amount"+note)
	assertRefused(t, oneHour().Adjustments(must(model.NewAdjustments(dec("0.10"), decimal.Decimal{}))),
		"UJP08-11 adjustments.increase"+note)
	assertRefused(t, oneHour().Adjustments(must(model.NewAdjustments(decimal.Decimal{}, dec("2.5")))),
		"UJP08-12 adjustments.decrease"+note)
	assertRefused(t, oneHour().Payment(model.PaymentOf(model.P12)).
		Adjustments(must(model.NewAdjustments(dec("0.10"), decimal.Decimal{}))), "UJP08-11 adjustments.increase"+note)
}

func TestDocument_aWholeAmountWrittenWithTwoDecimalsIsStillWholeInMkd(t *testing.T) {
	document := must(testsupport.Invoice().Line(testsupport.ConsultingHour("1")).
		Adjustments(must(model.NewAdjustments(dec("102.00"), decimal.Decimal{}))).Build())

	wantCmp(t, document.Totals().Increase, "102")
	wantCmp(t, document.Totals().FinalAmount, "220")
}

func TestDocument_aForeignCurrencyCarriesTwoDecimalsInTheAmountsOfTheFinalFormula(t *testing.T) {
	euro := must(model.NewPayment(model.PaymentFields{Type: model.P12, Currency: must(model.NewCurrency("EUR"))}))
	document := must(testsupport.Invoice().Payment(euro).
		Line(must(model.NewLineBuilder().Description("x").Quantity("1").UnitPrice("100.40").StandardRate(model.DdvA).Build())).
		Advance(must(model.NewAdvance(testsupport.Date, "advance", dec("10.25")))).
		Adjustments(must(model.NewAdjustments(dec("1.10"), dec("0.35")))).
		Build())

	totals := document.Totals()
	if document.Currency() != must(model.NewCurrency("EUR")) {
		t.Errorf("Currency = %v", document.Currency())
	}
	wantCmp(t, totals.Gross, "118.47")
	wantCmp(t, totals.GrossRounded, "118.47")
	wantCmp(t, totals.AdvanceAmount, "10.25")
	wantCmp(t, totals.FinalAmount, "108.97")
}

func TestDocument_theCurrencyIsMkdWhereThereIsNoPaymentGroup(t *testing.T) {
	if got := must(docOf(model.CreditNote).Build()).Currency(); got != model.MKD {
		t.Errorf("credit note currency = %v", got)
	}
	if got := must(docOf(model.Invoice).Build()).Currency(); got != model.MKD {
		t.Errorf("invoice currency = %v", got)
	}
}

func TestDocument_aStornoNegatesEveryQuantityAndTheTotalsFollow(t *testing.T) {
	storno := must(docOf(model.Invoice).
		Line(must(model.NewLineBuilder().Description("y").Quantity("1").UnitPrice("50").StandardRate(model.DdvV).Build())).
		Mode(must(model.NewStorno(model.S1, ""))).
		Reference(original).
		Build())

	for _, line := range storno.Lines() {
		if line.Quantity().Sign() <= 0 {
			t.Errorf("line %q has quantity %s, want positive", line.Description(), line.Quantity())
		}
	}
	effective := storno.EffectiveLines()
	for _, line := range effective {
		if line.Quantity().Sign() >= 0 {
			t.Errorf("effective line %q has quantity %s, want negative", line.Description(), line.Quantity())
		}
	}
	wantCmp(t, effective[0].UnitPrice(), "100")
	wantCmp(t, effective[0].UnitVat(), "18")
	wantCmp(t, storno.Totals().Gross, "-291")
	wantCmp(t, storno.Totals().FinalAmount, "-291")
	vatTotals := storno.VatTotals()
	if len(vatTotals) != 2 {
		t.Fatalf("got %d VAT totals, want 2", len(vatTotals))
	}
	wantCmp(t, vatTotals[0].Total, "-236")
	wantCmp(t, vatTotals[1].Total, "-55")
}

func TestDocument_aCorrectionKeepsItsAmountsPositive(t *testing.T) {
	correction := must(docOf(model.Invoice).
		Mode(must(model.NewCorrection(model.C01, ""))).
		Reference(corrected).
		Build())

	if !reflect.DeepEqual(correction.EffectiveLines(), correction.Lines()) {
		t.Errorf("effective lines %v differ from lines %v", correction.EffectiveLines(), correction.Lines())
	}
	wantCmp(t, correction.Totals().Gross, "236")
}

func TestDocument_vatTotalsAreOnePerIndicatorAndGroupInFirstAppearanceOrder(t *testing.T) {
	document := must(testsupport.Invoice().
		Line(must(model.NewLineBuilder().Description("b").Quantity("1").UnitPrice("100").StandardRate(model.DdvB).Build())).
		Line(must(model.NewLineBuilder().Description("a").Quantity("1").UnitPrice("200").StandardRate(model.DdvA).Build())).
		Line(must(model.NewLineBuilder().Description("b2").Quantity("2").UnitPrice("10").StandardRate(model.DdvB).Build())).
		Build())

	totals := document.VatTotals()
	if len(totals) != 2 || totals[0].Indicator.Code() != "DDV-B" || totals[1].Indicator.Code() != "DDV-A" {
		t.Fatalf("VatTotals = %+v, want DDV-B then DDV-A", totals)
	}
	wantCmp(t, totals[0].Taxable, "120")
	wantCmp(t, totals[0].Vat, "6")
	wantCmp(t, totals[0].Total, "126")
	wantCmp(t, totals[1].Taxable, "200")
	wantCmp(t, totals[1].Vat, "36")
}

func TestDocument_oneIndicatorInTwoGroupsGivesTwoEntries(t *testing.T) {
	several := snapshotGet(t, "DDV-14-4")
	document := must(testsupport.Invoice().
		Line(must(model.NewLineBuilder().Description("v").Quantity("1").UnitPrice("100").Tax(model.DdvV, several).Build())).
		Line(must(model.NewLineBuilder().Description("b").Quantity("1").UnitPrice("100").Tax(model.DdvB, several).Build())).
		Build())

	totals := document.VatTotals()
	if len(totals) != 2 || totals[0].Group != model.DdvV || totals[1].Group != model.DdvB {
		t.Errorf("VatTotals groups = %+v, want DDV-V then DDV-B", totals)
	}
}

func TestDocument_aTransferredTaxIsInThePerIndicatorTotalsAndNotInTheDocumentTotals(t *testing.T) {
	transferred := snapshotGet(t, "DDV-11-A-G")
	document := must(testsupport.Invoice().
		Line(must(model.NewLineBuilder().Description("works").Quantity("1").UnitPrice("1000").
			Tax(model.DdvA, transferred).Build())).
		Build())

	wantCmp(t, document.Totals().Vat, "0")
	wantCmp(t, document.Totals().Gross, "1000")
	total := document.VatTotals()[0]
	wantCmp(t, total.Taxable, "1000")
	wantCmp(t, total.Vat, "180")
	wantCmp(t, total.Total, "1180")
	if strings.TrimSpace(total.Indicator.Note()) == "" {
		t.Error("the indicator carries no note")
	}
}

func TestDocument_anExemptSaleHasNoVatAnywhere(t *testing.T) {
	exempt := snapshotGet(t, "DDV-9-1")
	document := must(testsupport.Invoice().
		Line(must(model.NewLineBuilder().Description("service").Quantity("1").UnitPrice("1111").
			Tax(model.DdvG, exempt).Build())).
		Build())

	wantCmp(t, document.Totals().Vat, "0")
	wantCmp(t, document.VatTotals()[0].Vat, "0")
	wantCmp(t, document.VatTotals()[0].Total, "1111")
}

// ---- refusals, by name ----------------------------------------------------------------------

func TestDocument_aTurnoverDateIsRequiredWhereThePageSaysSo(t *testing.T) {
	for _, kind := range []model.DocumentKind{model.Invoice, model.NaturalPersonInvoice, model.CashTurnover} {
		t.Run(kind.String(), func(t *testing.T) {
			assertRefused(t, docOf(kind).Header(headerWithoutTurnover()),
				"UJP01-06 turnoverDate is required on a "+kind.Code())
		})
	}
}

func TestDocument_aTurnoverDateIsNotRequiredElsewhere(t *testing.T) {
	for _, kind := range []model.DocumentKind{model.CreditNote, model.DebitNote, model.AdvanceInvoice} {
		t.Run(kind.String(), func(t *testing.T) {
			document := must(docOf(kind).Header(headerWithoutTurnover()).Build())
			if !document.Header().TurnoverDate().IsZero() {
				t.Errorf("TurnoverDate = %v, want none", document.Header().TurnoverDate())
			}
		})
	}
}

func TestDocument_theIdOfACashTurnoverIsAtMostTwelveCharacters(t *testing.T) {
	assertRefused(t, docOf(model.CashTurnover).Header(
		must(model.NewHeader("N-1", "1234567890123", testsupport.Date)).WithTurnoverDate(testsupport.Date)),
		"UJP01-11 id is at most 12 characters on a 310")
	must(docOf(model.CashTurnover).Header(
		must(model.NewHeader("N-1", "123456789012", testsupport.Date)).WithTurnoverDate(testsupport.Date)).Build())
}

func TestDocument_anIndicatorIsRefusedOnAKindThatDoesNotListIt(t *testing.T) {
	assertRefused(t, docOf(model.CreditNote).Header(headerWithoutTurnover().WithIndicator(model.Konecna)),
		"UJP01-15 indicator is not valid on a 110: KONECNA")
	must(docOf(model.Invoice).Header(testsupport.Header().WithIndicator(model.Konecna)).Build())
}

func TestDocument_aMissingKindOrHeaderIsRefused(t *testing.T) {
	_, err := model.NewDocumentBuilder(0).Build()
	wantMessage(t, err, "UJP01-01 kind is required")
	_, err = model.NewDocumentBuilder(model.Invoice).Build()
	wantMessage(t, err, "UJP01 header is required")
}

func TestDocument_aNoteAndA170HaveNoPaymentGroup(t *testing.T) {
	for _, kind := range []model.DocumentKind{model.CreditNote, model.DebitNote, model.NaturalPersonInvoice} {
		t.Run(kind.String(), func(t *testing.T) {
			assertRefused(t, docOf(kind).Payment(model.PaymentOf(model.P11)),
				"UJP10 payment is not on the page of a "+kind.Code())
		})
	}
}

func TestDocument_aPaymentTypeIsRequiredOn130And310(t *testing.T) {
	thirty := 30
	for _, kind := range []model.DocumentKind{model.AdvanceInvoice, model.CashTurnover} {
		t.Run(kind.String(), func(t *testing.T) {
			assertRefused(t, docOf(kind).Payment(model.Payment{}), "UJP10-01 payment.type is required on a "+kind.Code())
			assertRefused(t, docOf(kind).Payment(must(model.NewPayment(model.PaymentFields{DueDays: &thirty}))),
				"UJP10-01 payment.type is required on a "+kind.Code())
		})
	}
}

func TestDocument_aPaymentWithoutATypeIsAcceptedOnAnInvoice(t *testing.T) {
	thirty := 30
	document := must(docOf(model.Invoice).Payment(must(model.NewPayment(model.PaymentFields{DueDays: &thirty}))).Build())
	if document.Payment().IsZero() {
		t.Error("the payment was dropped")
	}
}

func TestDocument_anAdvanceDeductionIsOnThe100And170PagesOnly(t *testing.T) {
	for _, kind := range []model.DocumentKind{model.CreditNote, model.DebitNote, model.AdvanceInvoice, model.CashTurnover} {
		t.Run(kind.String(), func(t *testing.T) {
			assertRefused(t, docOf(kind).Advance(must(model.NewAdvance(testsupport.Date, "", decimal.FromInt(10)))),
				"UJP08-06 advance is not on the page of a "+kind.Code())
		})
	}
}

func TestDocument_attributesAreOnTheInvoicePageOnly(t *testing.T) {
	kinds := []model.DocumentKind{model.CreditNote, model.DebitNote, model.AdvanceInvoice, model.NaturalPersonInvoice,
		model.CashTurnover}
	for _, kind := range kinds {
		t.Run(kind.String(), func(t *testing.T) {
			attribute := must(model.NewAttribute("LOT", "1", model.AttributeStr))

			assertRefused(t, docOf(kind).Attribute(attribute),
				"UJP12-01 attributes are not on the page of a "+kind.Code())
			assertRefused(t, docOf(kind).Line(must(model.NewLineBuilder().Description("x").Unit("kg").Quantity("1").
				UnitPrice("1").StandardRate(model.DdvA).Attributes([]model.Attribute{attribute}).Build())),
				"UJP07-26 lines[2].attributes are not on the page of a "+kind.Code())
		})
	}
}

func TestDocument_anInvoiceTakesDocumentAndLineAttributes(t *testing.T) {
	document := must(docOf(model.Invoice).
		Attribute(must(model.NewAttribute("LOT", "3454/44", model.AttributeStr))).
		Line(must(model.NewLineBuilder().Description("x").Quantity("1").UnitPrice("1").StandardRate(model.DdvA).
			Attributes([]model.Attribute{must(model.NewAttribute("expiry", "2027-01-01", model.AttributeDate))}).Build())).
		Build())

	if got := len(document.Attributes()); got != 1 {
		t.Errorf("got %d document attributes, want 1", got)
	}
	if got := len(document.Lines()[1].Attributes()); got != 1 {
		t.Errorf("got %d line attributes, want 1", got)
	}
}

func TestDocument_aUnitIsRequiredOn130And310(t *testing.T) {
	for _, kind := range []model.DocumentKind{model.AdvanceInvoice, model.CashTurnover} {
		t.Run(kind.String(), func(t *testing.T) {
			assertRefused(t, docOf(kind).Line(must(model.NewLineBuilder().Description("x").Quantity("1").UnitPrice("1").
				StandardRate(model.DdvA).Build())), "UJP07-07 lines[2].unit is required on a "+kind.Code())
		})
	}
}

func TestDocument_aNaturalPersonBuyerIsRefusedOnEveryKindBut170(t *testing.T) {
	for _, kind := range model.DocumentKinds() {
		if kind == model.NaturalPersonInvoice {
			continue
		}
		t.Run(kind.String(), func(t *testing.T) {
			assertRefused(t, docOf(kind).Buyer(testsupport.NaturalPersonBuyer()),
				"UJP05-03 buyer.tin is required: a natural-person buyer is billed on a 170")
		})
	}
}

// ---- 170, the invoice to a natural person ----------------------------------------------------

func TestDocument_a170BillsANaturalPersonAndTakesAnAdvance(t *testing.T) {
	document := must(docOf(model.NaturalPersonInvoice).
		Advance(must(model.NewAdvance(testsupport.Date, "advance", dec("100")))).
		Build())

	if !document.Buyer().IsNaturalPerson() {
		t.Error("the buyer should be a natural person")
	}
	if document.Buyer().Email() != "" {
		t.Errorf("Email = %q, want none", document.Buyer().Email())
	}
	wantCmp(t, document.Totals().FinalAmount, "136")
	withEmail := must(testsupport.NaturalPersonBuyer().WithEmail("ana@example.mk"))
	if got := must(docOf(model.NaturalPersonInvoice).Buyer(withEmail).Build()).Buyer().Email(); got != "ana@example.mk" {
		t.Errorf("Email = %q", got)
	}
}

func TestDocument_a170RefusesABusinessBuyer(t *testing.T) {
	message := "UJP05-03 buyer.tin is not on the page of a 170, whose buyer is a natural person"
	assertRefused(t, docOf(model.NaturalPersonInvoice).Buyer(testsupport.Buyer()), message)
	assertRefused(t, docOf(model.NaturalPersonInvoice).Buyer(must(testsupport.NaturalPersonBuyer().WithForeignTin("DE123"))),
		message)
}

func TestDocument_a170RefusesTheBuyerFieldsItsPageDoesNotList(t *testing.T) {
	ana := testsupport.NaturalPersonBuyer()
	onKind := " is not on the page of a 170, whose buyer is a natural person"

	assertRefused(t, docOf(model.NaturalPersonInvoice).Buyer(must(ana.WithVatNumber("MK4030012345678"))),
		"UJP05-05 buyer.vatNumber"+onKind)
	assertRefused(t, docOf(model.NaturalPersonInvoice).Buyer(must(ana.WithSubsidiary(must(model.NewSubsidiary("1", "s", "a"))))),
		"UJP05-08 buyer.subsidiary"+onKind)
	assertRefused(t, docOf(model.NaturalPersonInvoice).Buyer(must(ana.WithContact("070 123 456"))),
		"UJP05-11 buyer.contact"+onKind)
	assertRefused(t, docOf(model.NaturalPersonInvoice).Buyer(must(ana.WithCountry(must(model.NewCountry("DE", "Германија"))))),
		"UJP05-01 buyer.country"+onKind)
}

func TestDocument_a170NeedsTheBuyersAddress(t *testing.T) {
	assertRefused(t, docOf(model.NaturalPersonInvoice).Buyer(must(model.NaturalPerson("Ana Petrovska", model.Address{}))),
		"UJP05-07 buyer.address is required")
}

func TestDocument_aBuyerInMacedoniaNeedsAnEdbAndAForeignBuyerNeedsAForeignTin(t *testing.T) {
	macedonianWithForeignTin := must(model.NewParty(model.PartyFields{Country: model.CountryMK, ForeignTin: "DE123",
		Name: "n", Address: testsupport.Buyer().Address()}))

	assertRefused(t, docOf(model.Invoice).Buyer(macedonianWithForeignTin),
		"UJP05-03 buyer.tin is required for a buyer in MK; foreignTin is for a non-resident")
	german := must(model.ForeignCompany(must(model.NewCountry("DE", "Germany")), "DE123", "GmbH",
		testsupport.Buyer().Address()))
	if got := must(docOf(model.Invoice).Buyer(german).Build()).Buyer().ForeignTin(); got != "DE123" {
		t.Errorf("ForeignTin = %q", got)
	}
}

func TestDocument_theSellerIsAnIdentifiedBusiness(t *testing.T) {
	withoutTin := must(model.NewParty(model.PartyFields{Country: model.CountryMK, ForeignTin: "DE123", Name: "n",
		Address: testsupport.Seller().Address()}))

	assertRefused(t, docOf(model.Invoice).Seller(withoutTin),
		"UJP03-03 seller.tin is required: a seller is always an identified business")
	assertRefused(t, docOf(model.Invoice).Seller(model.Party{}), "UJP03 seller is required")
	assertRefused(t, docOf(model.Invoice).Buyer(model.Party{}), "UJP05 buyer is required")
}

func TestDocument_aPartyNeedsAnAddress(t *testing.T) {
	withoutAddress := must(model.NewParty(model.PartyFields{Country: model.CountryMK, Tin: "1", Name: "n"}))

	assertRefused(t, docOf(model.Invoice).Seller(withoutAddress), "UJP03-07 seller.address is required")
}

func TestDocument_thePartyLengthsAreShorterOnACashTurnover(t *testing.T) {
	longStreet := must(model.NewAddress(strings.Repeat("S", 61), "1", "1000", "Skopje"))
	longNumber := must(model.NewAddress("S", strings.Repeat("1", 11), "1000", "Skopje"))
	longName := must(model.Company(strings.Repeat("N", 81), "1", testsupport.Seller().Address()))
	longSubsidiary := must(model.NewSubsidiary("", strings.Repeat("S", 101), ""))

	assertRefused(t, docOf(model.CashTurnover).Seller(must(model.Company("Acme", "1", longStreet))),
		"UJP03-07-01 seller.address.street is at most 60 characters on a 310")
	assertRefused(t, docOf(model.CashTurnover).Seller(must(model.Company("Acme", "1", longNumber))),
		"UJP03-07-02 seller.address.number is at most 10 characters on a 310")
	assertRefused(t, docOf(model.CashTurnover).Buyer(longName),
		"UJP05-06 buyer.name is at most 80 characters on a 310")
	assertRefused(t, docOf(model.CashTurnover).Buyer(must(testsupport.Buyer().WithSubsidiary(longSubsidiary))),
		"UJP05-09 buyer.subsidiary.name is at most 100 characters on a 310")
	must(docOf(model.Invoice).Seller(must(model.Company(strings.Repeat("N", 150), "1", testsupport.Seller().Address()))).Build())
}

func TestDocument_aDocumentNeedsALineAndEveryDescribedQuantityIsPositive(t *testing.T) {
	assertRefused(t, model.NewDocumentBuilder(model.Invoice).Header(testsupport.Header()).
		Seller(testsupport.Seller()).Buyer(testsupport.Buyer()), "UJP07-01 lines needs at least one line")
	// NewLine does not refuse a negative quantity: only a document does, so a line is built with one here.
	negated := must(model.NewLine(model.LineFields{Description: "Consulting services", Unit: "hour",
		Quantity: dec("-1"), UnitPrice: dec("100"), VatGroup: model.DdvA,
		TaxIndicator: model.StandardIndicator(model.DdvA)}))

	assertRefused(t, docOf(model.Invoice).Line(negated),
		"UJP07-08 lines[2].quantity must be positive: describe the original's lines, a storno negates them itself")
}

func TestDocument_aStornoNeedsExactlyOneSTAndACorrectionExactlyOneKR(t *testing.T) {
	storno := func() *model.DocumentBuilder {
		return docOf(model.Invoice).Mode(must(model.NewStorno(model.S1, "")))
	}
	correction := func() *model.DocumentBuilder {
		return docOf(model.Invoice).Mode(must(model.NewCorrection(model.C01, "")))
	}
	needsST := "UJP02-01-01 references needs exactly one reference of type ST naming the original, to be stornoed"
	needsKR := "UJP02-01-01 references needs exactly one reference of type KR naming the original, to be corrected"

	assertRefused(t, storno(), needsST)
	assertRefused(t, correction(), needsKR)
	assertRefused(t, storno().Reference(original).Reference(original), needsST)
	assertRefused(t, correction().Reference(corrected).Reference(corrected), needsKR)
	if got := must(storno().Reference(original).Build()).References(); !reflect.DeepEqual(got, []model.Reference{original}) {
		t.Errorf("References = %v", got)
	}
	if got := must(correction().Reference(corrected).Build()).References(); !reflect.DeepEqual(got, []model.Reference{corrected}) {
		t.Errorf("References = %v", got)
	}
}

func TestDocument_aStornoMayNotNameItsOriginalWithKRNorACorrectionWithST(t *testing.T) {
	storno := func() *model.DocumentBuilder {
		return docOf(model.Invoice).Mode(must(model.NewStorno(model.S1, "")))
	}
	correction := func() *model.DocumentBuilder {
		return docOf(model.Invoice).Mode(must(model.NewCorrection(model.C01, "")))
	}

	assertRefused(t, storno().Reference(corrected),
		"UJP02-01-01 references needs exactly one reference of type ST naming the original, to be stornoed")
	assertRefused(t, storno().Reference(original).Reference(corrected),
		"UJP02-01-01 references may not contain type KR on a storno: a storno names its original with ST (changelog 22.10.2026)")
	assertRefused(t, correction().Reference(original),
		"UJP02-01-01 references needs exactly one reference of type KR naming the original, to be corrected")
	assertRefused(t, correction().Reference(corrected).Reference(original),
		"UJP02-01-01 references may not contain type ST on a correction: a correction names its original with KR (changelog 22.10.2026)")
}

func TestDocument_aReferenceIsRecognisedByItsCodeNotByTheNameTheListGaveIt(t *testing.T) {
	// Until 22.10.2026 the list named ST "Сторно/Корекција"; a caller holding that pair still names the original.
	oldName := must(model.NewReference(must(model.NewRefDocumentType("ST", "Сторно/Корекција")), testsupport.Date, euid))

	got := must(docOf(model.Invoice).Mode(must(model.NewStorno(model.S1, ""))).Reference(oldName).Build()).References()
	if !reflect.DeepEqual(got, []model.Reference{oldName}) {
		t.Errorf("References = %v", got)
	}
}

func TestDocument_anOrdinaryDocumentMayNotNameAnOriginal(t *testing.T) {
	message := "UJP02-01-01 references may not contain type ST or KR on an ordinary document: " +
		"they name the original of a storno or a correction"
	assertRefused(t, docOf(model.Invoice).Reference(original), message)
	assertRefused(t, docOf(model.Invoice).Reference(corrected), message)
	order := must(model.NewReference(model.RefNAR, testsupport.Date, "order-7"))
	if got := must(docOf(model.Invoice).Reference(order).Build()).References(); len(got) != 1 {
		t.Errorf("got %d references, want 1", len(got))
	}
}

func TestDocument_aNoteMayHaveNoReferencesAlthoughThePageMarksTheGroupMandatory(t *testing.T) {
	if !model.CreditNote.RequiresReferences() {
		t.Error("a credit note's page marks the references mandatory")
	}
	if got := must(docOf(model.CreditNote).Build()).References(); len(got) != 0 {
		t.Errorf("References = %v, want none", got)
	}
}

// TestDocument_aDocumentIsImmutableAfterItIsBuilt: Java returns an unmodifiable list and throws
// UnsupportedOperationException on add; Go returns a copy, so the equivalent is that neither a later builder call
// nor a write into the returned slice reaches the document.
func TestDocument_aDocumentIsImmutableAfterItIsBuilt(t *testing.T) {
	builder := docOf(model.Invoice)
	document := must(builder.Build())
	builder.Line(testsupport.ConsultingHour("5"))

	if got := len(document.Lines()); got != 1 {
		t.Fatalf("got %d lines, want 1", got)
	}
	lines := document.Lines()
	lines[0] = testsupport.ConsultingHour("9")
	_ = append(lines, testsupport.ConsultingHour("1"))
	wantCmp(t, document.Lines()[0].Quantity(), "2")
	if got := len(document.Lines()); got != 1 {
		t.Errorf("got %d lines after writing into a copy, want 1", got)
	}
}

func TestDocument_aPeriodAndDeliveryAreCarriedThrough(t *testing.T) {
	header := must(testsupport.Header().WithDelivery(civil.DateOf(2026, 8, 20), "by road"))
	header = must(header.WithPeriod(civil.DateOf(2026, 8, 1), civil.DateOf(2026, 8, 31)))

	if got := must(docOf(model.Invoice).Header(header).Build()).Header().Delivery(); got != "by road" {
		t.Errorf("Delivery = %q", got)
	}
}
