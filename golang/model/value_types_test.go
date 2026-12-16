package model_test

import (
	"strings"
	"testing"

	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/model"
)

func addressOf(t *testing.T) model.Address {
	t.Helper()
	return must(model.NewAddress("Street", "1", "1000", "Skopje"))
}

func TestValueTypes_anAddressNeedsAllFourPartsAndNamesTheMissingOne(t *testing.T) {
	// The Java null street, postal code and the empty city are all "" here: Go has no null string.
	_, err := model.NewAddress("", "1", "1000", "Skopje")
	wantMessage(t, err, "UJP03-07-01 address.street is required")
	_, err = model.NewAddress("S", " ", "1000", "Skopje")
	wantMessage(t, err, "UJP03-07-02 address.number is required")
	_, err = model.NewAddress("S", "1", "", "Skopje")
	wantMessage(t, err, "UJP03-07-03 address.postalCode is required")
	_, err = model.NewAddress("S", "1", "1000", "")
	wantMessage(t, err, "UJP03-07-04 address.city is required")
}

func TestValueTypes_aTextBeyondItsLengthIsRefused(t *testing.T) {
	_, err := model.NewAddress(strings.Repeat("S", 81), "1", "1000", "Skopje")
	wantMessage(t, err, "UJP03-07-01 address.street is at most 80 characters")
}

func TestValueTypes_aCountryHasACodeAndAName(t *testing.T) {
	if got := model.CountryMK.Code(); got != "MK" {
		t.Errorf("CountryMK code = %q", got)
	}
	_, err := model.NewCountry("", "x")
	wantMessage(t, err, "UJP03-01 country.code is required")
	_, err = model.NewCountry("MK", "")
	wantMessage(t, err, "UJP03-02 country.name is required")
}

func TestValueTypes_aSubsidiaryNeedsSomething(t *testing.T) {
	if got := must(model.NewSubsidiary("S1", "", "")).Code(); got != "S1" {
		t.Errorf("Code = %q", got)
	}
	_, err := model.NewSubsidiary("", "", "")
	wantMessage(t, err, "UJP03-08 subsidiary needs a code, a name or an address")
	_, err = model.NewSubsidiary(" ", "n", "")
	wantContaining(t, err, "must not be blank")
}

func TestValueTypes_aCompanyNeedsATinAndAnAddress(t *testing.T) {
	company := must(model.Company("Acme", "4030012345678", addressOf(t)))

	if company.IsNaturalPerson() {
		t.Error("a company is not a natural person")
	}
	if company.Country() != model.CountryMK {
		t.Errorf("Country = %v", company.Country())
	}
	_, err := model.Company("Acme", "", addressOf(t))
	wantMessage(t, err, "UJP03-03 tin is required")
	_, err = model.Company("Acme", "1", model.Address{})
	wantMessage(t, err, "UJP03-07 address is required")
}

func TestValueTypes_aTinIsNotFormatChecked(t *testing.T) {
	if got := must(model.Company("Acme", "123", addressOf(t))).Tin(); got != "123" {
		t.Errorf("Tin = %q", got)
	}
}

func TestValueTypes_aNaturalPersonHasNoTaxNumberOfEitherKind(t *testing.T) {
	ana := must(model.NaturalPerson("Ana", model.Address{}))
	if !ana.IsNaturalPerson() {
		t.Error("Ana should be a natural person")
	}
	if got := must(model.NaturalPerson("Ana", addressOf(t))).Address(); got != addressOf(t) {
		t.Errorf("Address = %+v", got)
	}
	if must(ana.WithForeignTin("DE123")).IsNaturalPerson() {
		t.Error("a natural person with a foreign tax number is not a natural person")
	}
}

func TestValueTypes_aForeignCompanyCarriesAForeignTinInPlaceOfATin(t *testing.T) {
	german := must(model.ForeignCompany(must(model.NewCountry("DE", "Germany")), "DE123456789", "GmbH",
		addressOf(t)))

	if german.Tin() != "" {
		t.Errorf("Tin = %q, want none", german.Tin())
	}
	if german.ForeignTin() != "DE123456789" {
		t.Errorf("ForeignTin = %q", german.ForeignTin())
	}
	_, err := model.ForeignCompany(model.CountryMK, "", "x", addressOf(t))
	wantMessage(t, err, "UJP05-04 foreignTin is required")
	_, err = model.ForeignCompany(model.CountryMK, "x", "x", model.Address{})
	wantMessage(t, err, "UJP05-07 address is required")
}

func TestValueTypes_aPartyReplacesOneOfItsOptionalPartsAtATime(t *testing.T) {
	party := must(model.Company("Acme", "1", addressOf(t)))
	party = must(party.WithCountry(must(model.NewCountry("DE", "Germany"))))
	party = must(party.WithVatNumber("DE1"))
	party = must(party.WithContact("02/1"))
	party = must(party.WithEmail("a@b.mk"))
	party = must(party.WithSubsidiary(must(model.NewSubsidiary("S", "", ""))))

	if party.Country().Code() != "DE" {
		t.Errorf("Country = %v", party.Country())
	}
	if party.VatNumber() != "DE1" {
		t.Errorf("VatNumber = %q", party.VatNumber())
	}
	if party.Contact() != "02/1" {
		t.Errorf("Contact = %q", party.Contact())
	}
	if party.Email() != "a@b.mk" {
		t.Errorf("Email = %q", party.Email())
	}
	if party.Subsidiary().Code() != "S" {
		t.Errorf("Subsidiary = %+v", party.Subsidiary())
	}
}

func TestValueTypes_anAbsentCountryReadsAsMacedonia(t *testing.T) {
	party := must(model.NewParty(model.PartyFields{Tin: "1", Name: "n", Address: addressOf(t)}))
	if party.Country() != model.CountryMK {
		t.Errorf("Country = %+v, want MK", party.Country())
	}
}

func TestValueTypes_aHeaderNeedsANumberAnIdAndADate(t *testing.T) {
	date := civil.DateOf(2026, 1, 1)
	_, err := model.NewHeader("", "1", date)
	wantMessage(t, err, "UJP01-09 number is required")
	_, err = model.NewHeader("1", "", date)
	wantMessage(t, err, "UJP01-11 id is required")
	_, err = model.NewHeader("1", "1", civil.Date{})
	wantMessage(t, err, "UJP01-03 date is required")
}

func TestValueTypes_aPeriodMayNotEndBeforeItStarts(t *testing.T) {
	header := must(model.NewHeader("1", "1", civil.DateOf(2026, 1, 1)))

	_, err := header.WithPeriod(civil.DateOf(2026, 2, 1), civil.DateOf(2026, 1, 1))
	wantMessage(t, err, "UJP01-08 periodEnd must not precede periodStart (UJP01-07)")
	got := must(header.WithPeriod(civil.DateOf(2026, 1, 1), civil.DateOf(2026, 2, 1))).PeriodEnd()
	if got != civil.DateOf(2026, 2, 1) {
		t.Errorf("PeriodEnd = %v", got)
	}
}

func TestValueTypes_aHeaderReplacesOneOfItsOptionalPartsAtATime(t *testing.T) {
	date := civil.DateOf(2026, 1, 1)
	header := must(model.NewHeader("1", "1", date))
	header = must(header.WithDelivery(date, "by road"))
	header = must(header.WithNotes("n"))
	header = must(header.WithTexts("memo", "footer"))
	header = header.WithIndicator(model.Konecna).WithAlternativeMode(true).WithTurnoverDate(date)

	if header.DeliveryDate() != date {
		t.Errorf("DeliveryDate = %v", header.DeliveryDate())
	}
	if header.Delivery() != "by road" {
		t.Errorf("Delivery = %q", header.Delivery())
	}
	if header.Notes() != "n" {
		t.Errorf("Notes = %q", header.Notes())
	}
	if header.HeaderText() != "memo" {
		t.Errorf("HeaderText = %q", header.HeaderText())
	}
	if header.FooterText() != "footer" {
		t.Errorf("FooterText = %q", header.FooterText())
	}
	if header.Indicator() != model.Konecna {
		t.Errorf("Indicator = %v", header.Indicator())
	}
	if !header.AlternativeMode() {
		t.Error("AlternativeMode = false")
	}
	if header.TurnoverDate() != date {
		t.Errorf("TurnoverDate = %v", header.TurnoverDate())
	}
}

func TestValueTypes_anIndicatorIsValidOnlyOnTheKindsTheChangelogNames(t *testing.T) {
	if !model.Konecna.ValidOn(model.Invoice) {
		t.Error("KONECNA should be valid on an invoice")
	}
	if !model.Komisiona.ValidOn(model.Invoice) {
		t.Error("KOMISIONA should be valid on an invoice")
	}
	if model.Konecna.ValidOn(model.CreditNote) {
		t.Error("KONECNA should not be valid on a credit note")
	}
	if model.PN.ValidOn(model.Invoice) {
		t.Error("PN should not be valid on an invoice")
	}
}

func TestValueTypes_anAttributeValueMustFitItsType(t *testing.T) {
	if got := must(model.NewAttribute("LOT", "3454/44", model.AttributeStr)).Type(); got != model.AttributeStr {
		t.Errorf("Type = %v", got)
	}
	must(model.NewAttribute("n", "12.5", model.AttributeDec))
	must(model.NewAttribute("n", "12", model.AttributeInt))
	must(model.NewAttribute("n", "2026-10-20", model.AttributeDate))
	_, err := model.NewAttribute("n", "abc", model.AttributeDec)
	wantMessage(t, err, "UJP12-01-02 attribute.value is not a valid DEC: abc")
	_, err = model.NewAttribute("n", "1.5", model.AttributeInt)
	wantContaining(t, err, "INT")
	_, err = model.NewAttribute("n", "20.10.2026", model.AttributeDate)
	wantContaining(t, err, "DATE")
	_, err = model.NewAttribute("n", "v", 0)
	wantMessage(t, err, "UJP12-01-03 attribute.type is required")
	_, err = model.NewAttribute("", "v", model.AttributeStr)
	wantMessage(t, err, "UJP12-01-01 attribute.name is required")
}

func TestValueTypes_aBasePriceAddsUpAndNeverGoesNegative(t *testing.T) {
	basePrice := must(model.NewBasePrice(dec("80"), decimal.Decimal{}, decimal.Decimal{}, ""))

	wantCmp(t, basePrice.Add(), "0")
	wantCmp(t, basePrice.Deduct(), "0")
	_, err := model.NewBasePrice(decimal.Decimal{}, decimal.Decimal{}, decimal.Decimal{}, "")
	wantMessage(t, err, "UJP07-22 basePrice.base is required")
	_, err = model.NewBasePrice(dec("-1"), decimal.Decimal{}, decimal.Decimal{}, "")
	wantContaining(t, err, "must not be negative")
	_, err = model.NewBasePrice(dec("1"), dec("-1"), decimal.Decimal{}, "")
	wantPrefix(t, err, "UJP07-23")
	_, err = model.NewBasePrice(dec("1"), decimal.Decimal{}, dec("-1"), "")
	wantPrefix(t, err, "UJP07-24")
	_, err = model.NewBasePrice(dec("1.00001"), decimal.Decimal{}, decimal.Decimal{}, "")
	wantContaining(t, err, "4 decimals")
}

func TestValueTypes_aPaymentDefaultsToMkdAndBoundsItsDueDays(t *testing.T) {
	if got := model.PaymentOf(model.P12).Currency(); got != model.MKD {
		t.Errorf("Currency = %v, want MKD", got)
	}
	euro := must(model.NewPayment(model.PaymentFields{Currency: must(model.NewCurrency("EUR"))}))
	if got := euro.Currency().Code(); got != "EUR" {
		t.Errorf("Currency = %q, want EUR", got)
	}
	thirty, tenThousand, minusOne := 30, 10000, -1
	payment := must(model.NewPayment(model.PaymentFields{DueDays: &thirty, Terms: "terms", Interest: "interest",
		Discount: "discount", Note: "note"}))
	if days, ok := payment.DueDays(); !ok || days != 30 {
		t.Errorf("DueDays = %d, %v", days, ok)
	}
	_, err := model.NewPayment(model.PaymentFields{DueDays: &tenThousand})
	wantPrefix(t, err, "UJP10-03 dueDays")
	_, err = model.NewPayment(model.PaymentFields{DueDays: &minusOne})
	wantPrefix(t, err, "UJP10-03 dueDays")
}

func TestValueTypes_anAdvanceAndAnAdjustmentAreDecimal152AndNeverRounded(t *testing.T) {
	wantCmp(t, must(model.NewAdvance(civil.DateOf(2026, 1, 1), "advance", dec("100"))).Amount(), "100")
	wantCmp(t, must(model.NewAdvance(civil.Date{}, "", dec("100.50"))).Amount(), "100.5")
	_, err := model.NewAdvance(civil.Date{}, "", dec("100.505"))
	wantMessage(t, err, "UJP08-08 advance.amount has at most 2 decimals; the model refuses rather than rounds")
	_, err = model.NewAdvance(civil.Date{}, "", decimal.Decimal{})
	wantMessage(t, err, "UJP08-08 advance.amount must be an amount of zero or more")
	_, err = model.NewAdvance(civil.Date{}, "", dec("-1"))
	wantContaining(t, err, "zero or more")
	if got := must(model.NewAdjustments(decimal.Decimal{}, decimal.Decimal{})); got != model.AdjustmentsNone {
		t.Errorf("Adjustments = %+v, want none", got)
	}
	wantCmp(t, must(model.NewAdjustments(dec("5"), dec("2"))).Increase(), "5")
	wantCmp(t, must(model.NewAdjustments(dec("1.5"), dec("0.25"))).Decrease(), "0.25")
	_, err = model.NewAdjustments(dec("1.005"), decimal.Decimal{})
	wantPrefix(t, err, "UJP08-11")
	_, err = model.NewAdjustments(decimal.Decimal{}, dec("1.005"))
	wantPrefix(t, err, "UJP08-12")
}

func TestValueTypes_theNumberOfAnSTOrKRReferenceMustBeShapedLikeAnEuid(t *testing.T) {
	date := civil.DateOf(2026, 1, 1)
	message := "UJP02-01-04 reference.number must be the EUID of the original (8-4-4-4-12 hexadecimal digits) on type "

	for _, bad := range []string{"100-1002/2026", "01a00000000070008000000000000001",
		"01a00000-0000-7000-8000-00000000000", "01a00000-0000-7000-8000-00000000000g", "01a00000-0000-7000-8"} {
		_, err := model.NewReference(model.RefST, date, bad)
		wantMessage(t, err, message+"ST (changelog 22.10.2026)")
		_, err = model.NewReference(model.RefKR, date, bad)
		wantMessage(t, err, message+"KR (changelog 22.10.2026)")
	}
	// Any other type may carry a number that is not an EUID (UJP02-01-04).
	if got := must(model.NewReference(model.RefNAR, date, "100-1002/2026")).Number(); got != "100-1002/2026" {
		t.Errorf("Number = %q", got)
	}
}

func TestValueTypes_aReferenceNeedsAllFourPartsAndAnEuidFitsItsNumber(t *testing.T) {
	date := civil.DateOf(2026, 1, 1)
	euid := "01a00000-0000-7000-8000-000000000020"

	if got := must(model.NewReference(model.RefST, date, euid)).Number(); got != euid {
		t.Errorf("Number = %q", got)
	}
	upper := strings.ToUpper(euid)
	if got := must(model.NewReference(model.RefKR, date, upper)).Number(); got != upper {
		t.Errorf("Number = %q", got)
	}
	_, err := model.NewReference(model.RefDocumentType{}, date, euid)
	wantMessage(t, err, "UJP02-01-01 reference.type is required")
	_, err = model.NewReference(model.RefNAR, civil.Date{}, euid)
	wantMessage(t, err, "UJP02-01-03 reference.date is required")
	_, err = model.NewReference(model.RefNAR, date, strings.Repeat("x", 37))
	wantMessage(t, err, "UJP02-01-04 reference.number is at most 36 characters")
	_, err = model.NewRefDocumentType("", "n")
	wantPrefix(t, err, "UJP02-01-01")
	if model.RefST.Name() != "Сторно" {
		t.Errorf("ST name = %q", model.RefST.Name())
	}
	if model.RefKR.Name() != "Корекција" {
		t.Errorf("KR name = %q", model.RefKR.Name())
	}
	if !model.RefST.NamesAnOriginal() || !model.RefKR.NamesAnOriginal() {
		t.Error("ST and KR name an original")
	}
	if model.RefSYS.NamesAnOriginal() {
		t.Error("SYS does not name an original")
	}
	_, err = model.NewRefDocumentType("X", "")
	wantPrefix(t, err, "UJP02-01-02")
	if model.RefPIP.Code() != "PIP" {
		t.Errorf("PIP code = %q", model.RefPIP.Code())
	}
}

func TestValueTypes_thePaymentTypesAndReasonsCarryTheirCodeListNames(t *testing.T) {
	if got := model.P11.Description(); got != "Плаќање со картичка" {
		t.Errorf("P11 description = %q", got)
	}
	_, err := model.NewPaymentType("", "d")
	wantPrefix(t, err, "UJP10-01")
	_, err = model.NewPaymentType("P1", "")
	wantPrefix(t, err, "UJP10-02")
	if model.S1.Code() != "S-1" {
		t.Errorf("S1 code = %q", model.S1.Code())
	}
	if model.C01.Code() != "C01" {
		t.Errorf("C01 code = %q", model.C01.Code())
	}
	_, err = model.NewVoidReason("", "n")
	wantPrefix(t, err, "voidReason code")
	_, err = model.NewCorrectionReason("C", "")
	wantPrefix(t, err, "correctionReason name")
}

func TestValueTypes_theVatGroupsAreDdvAVBAndGAtTheirRates(t *testing.T) {
	wantCmp(t, model.DdvV.Percent(), "10")
	wantCmp(t, model.DdvB.Percent(), "5")
	wantCmp(t, model.DdvG.Percent(), "0")
	if got := model.VatGroupFromCode("DDV-A"); got != model.DdvA {
		t.Errorf("VatGroupFromCode(DDV-A) = %v", got)
	}
	if got := model.VatGroupFromCode("DDV-X"); got != 0 {
		t.Errorf("VatGroupFromCode(DDV-X) = %v, want none", got)
	}
}

func TestValueTypes_aStornoAndACorrectionNeedAReasonAndOtherAskForFreeText(t *testing.T) {
	_, err := model.NewStorno(model.VoidReason{}, "")
	wantMessage(t, err, "UJP01-14 storno.reason is required")
	_, err = model.NewStorno(model.S5, "")
	wantPrefix(t, err, "UJP01-14 storno.comment is required")
	if got := must(model.NewStorno(model.S5, "because")).Comment(); got != "because" {
		t.Errorf("Comment = %q", got)
	}
	_, err = model.NewCorrection(model.CorrectionReason{}, "")
	wantMessage(t, err, "UJP01-14 correction.reason is required")
	_, err = model.NewCorrection(model.C08, "")
	wantPrefix(t, err, "UJP01-14 correction.comment is required")
	if got := must(model.NewCorrection(model.C01, "")).Comment(); got != "" {
		t.Errorf("Comment = %q, want none", got)
	}
}
