package model_test

import (
	"errors"
	"reflect"
	"testing"

	efaktura "github.com/blagojsk/e-faktura/golang"
	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/internal/testsupport"
	"github.com/blagojsk/e-faktura/golang/model"
)

// Tests of what only the Go API has: getters, String methods, the Fields round trips and the refusals of
// NewCurrency, which Java covers through java.util.Currency.

func TestGo_currencyHasTheShapeOfAnIso4217Code(t *testing.T) {
	if got := must(model.NewCurrency("EUR")); got != "EUR" || got.Code() != "EUR" {
		t.Errorf("NewCurrency(EUR) = %q", got)
	}
	for _, bad := range []string{"", "EU", "EURO", "eur", "E1R", "ЕUR"} {
		if _, err := model.NewCurrency(bad); !errors.Is(err, efaktura.ErrInvalidArgument) {
			t.Errorf("NewCurrency(%q) = %v, want ErrInvalidArgument", bad, err)
		}
	}
}

func TestGo_theDocumentRoundTripsThroughItsFields(t *testing.T) {
	document := must(docOf(model.Invoice).
		Reference(must(model.NewReference(model.RefNAR, testsupport.Date, "order-7"))).
		Attribute(must(model.NewAttribute("LOT", "1", model.AttributeStr))).
		Advance(must(model.NewAdvance(testsupport.Date, "advance", dec("100")))).
		Build())

	again := must(model.NewDocument(document.Fields()))
	if !reflect.DeepEqual(again, document) {
		t.Errorf("round trip differs:\n got %+v\nwant %+v", again, document)
	}
	if document.IsZero() || !(model.Document{}).IsZero() {
		t.Error("IsZero")
	}
	if document.Seller() != testsupport.Seller() || document.Buyer() != testsupport.Buyer() {
		t.Error("parties")
	}
	if document.Advance().Description() != "advance" || document.Advance().Date() != testsupport.Date {
		t.Errorf("Advance = %+v", document.Advance())
	}
}

func TestGo_theHeaderPartyAndLineRoundTripThroughTheirFields(t *testing.T) {
	date := civil.DateOf(2026, 1, 1)
	header := must(model.NewHeaderOf(model.HeaderFields{Number: "N", ID: "1", Date: date, PeriodStart: date,
		PeriodEnd: date, Notes: "n", HeaderText: "h", FooterText: "f", Delivery: "d", DeliveryDate: date}))
	if got := must(model.NewHeaderOf(header.Fields())); got != header {
		t.Errorf("header round trip: %+v", got)
	}
	if header.Number() != "N" || header.Date() != date || header.PeriodStart() != date {
		t.Errorf("header getters: %+v", header)
	}
	if header.IsZero() || !(model.Header{}).IsZero() {
		t.Error("Header.IsZero")
	}

	party := must(model.Company("Acme", "1", addressOf(t)))
	if got := must(model.NewParty(party.Fields())); got != party {
		t.Errorf("party round trip: %+v", got)
	}
	if party.IsZero() || !(model.Party{}).IsZero() {
		t.Error("Party.IsZero")
	}
	address := party.Address()
	if address.PostalCode() != "1000" || address.City() != "Skopje" || address.IsZero() {
		t.Errorf("address getters: %+v", address)
	}

	line := must(widget().UnitDiscount("1").Build())
	wantCmp(t, line.UnitDiscount(), "1")
	again := must(model.NewLine(model.LineFields{Description: line.Description(), Quantity: line.Quantity(),
		UnitPrice: line.UnitPrice(), UnitDiscount: line.UnitDiscount(), VatGroup: line.VatGroup(),
		TaxIndicator: line.TaxIndicator()}))
	if !reflect.DeepEqual(again, line) {
		t.Errorf("line round trip: %+v", again)
	}
}

func TestGo_thePaymentGettersAndTheModes(t *testing.T) {
	due := civil.DateOf(2026, 9, 1)
	payment := must(model.NewPayment(model.PaymentFields{Type: model.P12, DueDate: due, Terms: "t", Interest: "i",
		Discount: "d", Note: "n"}))
	if payment.DueDate() != due || payment.Terms() != "t" || payment.Interest() != "i" ||
		payment.Discount() != "d" || payment.Note() != "n" || payment.Type() != model.P12 {
		t.Errorf("payment getters: %+v", payment)
	}
	if _, ok := payment.DueDays(); ok {
		t.Error("no due days were stated")
	}
	if payment.IsZero() || !(model.Payment{}).IsZero() {
		t.Error("Payment.IsZero")
	}

	storno := must(model.NewStorno(model.S5, "because"))
	if storno.Reason() != model.S5 {
		t.Errorf("storno reason = %v", storno.Reason())
	}
	correction := must(model.NewCorrection(model.C08, "because"))
	if correction.Reason() != model.C08 {
		t.Errorf("correction reason = %v", correction.Reason())
	}
	for _, mode := range []model.Mode{model.Ordinary{}, storno, correction} {
		if mode == nil {
			t.Error("mode")
		}
	}
	// A nil Mode is Ordinary.
	builder := docOf(model.Invoice).Mode(nil)
	if got := must(builder.Build()).Mode(); got != (model.Ordinary{}) {
		t.Errorf("Mode = %v", got)
	}
}

func TestGo_theValueTypeGetters(t *testing.T) {
	if name := model.S1.Name(); name != "Погрешен купувач" {
		t.Errorf("S1 name = %q", name)
	}
	if name := model.C01.Name(); name != "Грешка во цена" {
		t.Errorf("C01 name = %q", name)
	}
	if model.S1.IsZero() || !(model.VoidReason{}).IsZero() || model.C01.IsZero() || !(model.CorrectionReason{}).IsZero() {
		t.Error("IsZero of a reason")
	}
	if model.P11.IsZero() || !(model.PaymentType{}).IsZero() || model.P11.Code() != "P11" {
		t.Error("PaymentType")
	}
	if got := must(model.NewPaymentType("P99", "Other")); got.Code() != "P99" || got.Description() != "Other" {
		t.Errorf("PaymentType = %+v", got)
	}
	if got := must(model.NewVoidReason("S-9", "n")); got.Name() != "n" {
		t.Errorf("VoidReason = %+v", got)
	}
	if got := must(model.NewCorrectionReason("C99", "n")); got.Name() != "n" {
		t.Errorf("CorrectionReason = %+v", got)
	}
	if model.RefST.IsZero() || !(model.RefDocumentType{}).IsZero() {
		t.Error("RefDocumentType.IsZero")
	}

	subsidiary := must(model.NewSubsidiary("1", "name", "address"))
	if subsidiary.Name() != "name" || subsidiary.Address() != "address" || subsidiary.IsZero() {
		t.Errorf("subsidiary = %+v", subsidiary)
	}
	attribute := must(model.NewAttribute("LOT", "1", model.AttributeInt))
	if attribute.Name() != "LOT" || attribute.Value() != "1" {
		t.Errorf("attribute = %+v", attribute)
	}
	base := must(model.NewBasePrice(dec("80"), dec("30"), dec("10"), "excise"))
	wantCmp(t, base.Base(), "80")
	if base.Type() != "excise" || base.IsZero() {
		t.Errorf("base price = %+v", base)
	}
	reference := must(model.NewReference(model.RefNAR, testsupport.Date, "n"))
	if reference.Date() != testsupport.Date || reference.Type() != model.RefNAR {
		t.Errorf("reference = %+v", reference)
	}
	if model.CountryMK.Name() != "Северна Македонија" || model.CountryMK.IsZero() || !(model.Country{}).IsZero() {
		t.Error("Country")
	}
	if !(model.Advance{}).IsZero() || !(model.BasePrice{}).IsZero() || !(model.Subsidiary{}).IsZero() {
		t.Error("IsZero of a zero value")
	}
}

func TestGo_theStringsAndCodesOfTheEnumerations(t *testing.T) {
	attributeTypes := map[model.AttributeType]string{model.AttributeStr: "STR", model.AttributeDec: "DEC",
		model.AttributeInt: "INT", model.AttributeDate: "DATE", 0: "null"}
	for typ, want := range attributeTypes {
		if typ.String() != want {
			t.Errorf("AttributeType %d = %q, want %q", typ, typ.String(), want)
		}
	}
	indicators := map[model.DocIndicator]string{model.Konecna: "KONECNA", model.Komisiona: "KOMISIONA", model.PN: "PN",
		model.PI: "PI", model.TUR: "TUR", model.DOBRA: "DOBRA", 0: "null"}
	for indicator, want := range indicators {
		if indicator.String() != want {
			t.Errorf("DocIndicator %d = %q, want %q", indicator, indicator.String(), want)
		}
	}
	impacts := map[model.VatImpact]string{model.Standard: "STANDARD", model.Nula: "NULA", model.Osloboden: "OSLOBODEN",
		model.Prenesen: "PRENESEN", model.Marginalna: "MARGINALNA", 0: "null"}
	for impact, want := range impacts {
		if impact.String() != want {
			t.Errorf("VatImpact %d = %q, want %q", impact, impact.String(), want)
		}
	}
	codes := map[model.VatGroup]string{model.DdvA: "DDV-A", model.DdvV: "DDV-V", model.DdvB: "DDV-B",
		model.DdvG: "DDV-G", 0: "null"}
	for group, want := range codes {
		if group.Code() != want || group.String() != want {
			t.Errorf("VatGroup %d = %q, want %q", group, group.Code(), want)
		}
	}
	if model.VatGroup(0).Percent().Defined() {
		t.Error("the zero VatGroup has no rate")
	}
	if got := len(model.VatGroups()); got != 4 {
		t.Errorf("VatGroups has %d groups", got)
	}
}

func TestGo_theSnapshotListsItsCodesInThePagesOrder(t *testing.T) {
	codes := snapshot.Codes()
	if len(codes) != 90 || codes[0] != "DDV-G" || codes[1] != "DDV-A" {
		t.Errorf("Codes = %v...", codes[:3])
	}
	for i, indicator := range snapshot.All() {
		if indicator.Code() != codes[i] {
			t.Fatalf("All()[%d] = %s, want %s", i, indicator.Code(), codes[i])
		}
	}
	if (model.TaxIndicator{}).IsZero() != true || snapshotGet(t, "DDV-A").IsZero() {
		t.Error("TaxIndicator.IsZero")
	}
}

func TestGo_aPartyWithABlankOptionalTextIsRefusedRatherThanKeptAsBlank(t *testing.T) {
	// Java's null leaves a field out; Go's "" does, and whitespace alone is refused with the same message.
	_, err := model.NewParty(model.PartyFields{Tin: " ", Name: "n"})
	wantMessage(t, err, "UJP03-03 tin must not be blank; omit it instead")
	_, err = model.NewHeaderOf(model.HeaderFields{Number: "N", ID: "1", Date: civil.DateOf(2026, 1, 1), Notes: " "})
	wantMessage(t, err, "UJP01-10 notes must not be blank; omit it instead")
}
