package serialization_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/internal/jsontree"
	"github.com/blagojsk/e-faktura/golang/internal/testsupport"
	"github.com/blagojsk/e-faktura/golang/model"
	"github.com/blagojsk/e-faktura/golang/serialization"
)

// What the worked examples do not exercise: the optional parts of a document and how each is written.
// The examples themselves, with their goldens, are in ujp_examples_test.go.

var at = civil.MustParseDateTime("2026-10-20T09:05:00")

var serializer = serialization.NewUjpJSONSerializer()

// ---- JSON helpers, shared by the three test files ----

func parseObject(t *testing.T, text string) *jsontree.Object {
	t.Helper()
	value, err := jsontree.Parse(text)
	if err != nil {
		t.Fatalf("not JSON: %v: %s", err, text)
	}
	object, ok := value.(*jsontree.Object)
	if !ok {
		t.Fatalf("not a JSON object: %s", text)
	}
	return object
}

func objectOf(t *testing.T, parent *jsontree.Object, key string) *jsontree.Object {
	t.Helper()
	value, ok := parent.Get(key)
	if !ok {
		t.Fatalf("no member %q in %s", key, jsontree.Write(parent))
	}
	object, ok := value.(*jsontree.Object)
	if !ok {
		t.Fatalf("member %q is not an object: %s", key, jsontree.Write(value))
	}
	return object
}

func arrayOf(t *testing.T, parent *jsontree.Object, key string) jsontree.Array {
	t.Helper()
	value, ok := parent.Get(key)
	if !ok {
		t.Fatalf("no member %q in %s", key, jsontree.Write(parent))
	}
	array, ok := value.(jsontree.Array)
	if !ok {
		t.Fatalf("member %q is not an array: %s", key, jsontree.Write(value))
	}
	return array
}

func itemAt(t *testing.T, array jsontree.Array, index int) *jsontree.Object {
	t.Helper()
	if index >= len(array) {
		t.Fatalf("array of %d has no item %d", len(array), index)
	}
	object, ok := array[index].(*jsontree.Object)
	if !ok {
		t.Fatalf("item %d is not an object: %s", index, jsontree.Write(array[index]))
	}
	return object
}

func firstObject(t *testing.T, array jsontree.Array) *jsontree.Object {
	t.Helper()
	return itemAt(t, array, 0)
}

func stringOf(t *testing.T, parent *jsontree.Object, key string) string {
	t.Helper()
	text, err := parent.GetString(key)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func numberOf(t *testing.T, parent *jsontree.Object, key string) decimal.Decimal {
	t.Helper()
	value, ok := parent.Get(key)
	if !ok {
		t.Fatalf("no member %q in %s", key, jsontree.Write(parent))
	}
	number, ok := value.(jsontree.Number)
	if !ok {
		t.Fatalf("member %q is not a number: %s", key, jsontree.Write(value))
	}
	return number.Value
}

// sameNumber is isEqualByComparingTo: the values are equal whatever their scales.
func sameNumber(t *testing.T, label string, got decimal.Decimal, want string) {
	t.Helper()
	if got.Cmp(decimal.MustParse(want)) != 0 {
		t.Errorf("%s: got %v, want %s", label, got, want)
	}
}

func assertString(t *testing.T, parent *jsontree.Object, key, want string) {
	t.Helper()
	if got := stringOf(t, parent, key); got != want {
		t.Errorf("%s: got %q, want %q", key, got, want)
	}
}

func assertNumber(t *testing.T, parent *jsontree.Object, key, want string) {
	t.Helper()
	sameNumber(t, key, numberOf(t, parent, key), want)
}

func assertNull(t *testing.T, parent *jsontree.Object, key string) {
	t.Helper()
	got, ok := parent.Get(key)
	if !ok {
		t.Errorf("%s is absent, want null", key)
		return
	}
	if _, null := got.(jsontree.Null); !null {
		t.Errorf("%s: got %s, want null", key, jsontree.Write(got))
	}
}

func assertAbsent(t *testing.T, parent *jsontree.Object, keys ...string) {
	t.Helper()
	for _, key := range keys {
		if parent.Has(key) {
			t.Errorf("%s is written: %s", key, jsontree.Write(parent))
		}
	}
}

// assertOnlyKeys is containsOnlyKeys: exactly these members, in any order.
func assertOnlyKeys(t *testing.T, parent *jsontree.Object, want ...string) {
	t.Helper()
	got := parent.Keys()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("members %v, want %v", got, want)
	}
}

func written(t *testing.T, document model.Document) *jsontree.Object {
	t.Helper()
	return parseObject(t, serialized(t, document, at))
}

func body(t *testing.T, document model.Document) *jsontree.Object {
	t.Helper()
	return objectOf(t, written(t, document), "document")
}

func euros(t *testing.T) model.Payment {
	t.Helper()
	return testsupport.Must(model.NewPayment(model.PaymentFields{Type: model.P12, Currency: "EUR"}))
}

// ---- tests ----

func TestUjpJsonSerializer_theContentTypeIsJson(t *testing.T) {
	if got := serializer.ContentType(); got != "application/json" {
		t.Errorf("ContentType: %q", got)
	}
}

func TestUjpJsonSerializer_theTimestampKeepsItsSecondsEvenWhenTheyAreZero(t *testing.T) {
	assertString(t, written(t, testsupport.SimpleInvoice()), "requestTimestamp", "2026-10-20T09:05:00")
}

func TestUjpJsonSerializer_anInvoiceWithoutPaymentWritesNullForTheGroup(t *testing.T) {
	document := testsupport.Must(testsupport.Invoice().Line(testsupport.ConsultingHour("1")).Build())

	assertNull(t, body(t, document), "docPayment")
}

func TestUjpJsonSerializer_aPaymentWritesEveryPartItIsGiven(t *testing.T) {
	dueDays := 30
	payment := testsupport.Must(model.NewPayment(model.PaymentFields{Type: model.P12, DueDays: &dueDays,
		DueDate: civil.DateOf(2026, 9, 27), Terms: "terms", Interest: "2% a month", Discount: "1% in 10 days",
		Note: "ref 12/2026", Currency: "EUR"}))
	document := testsupport.Must(testsupport.Invoice().Payment(payment).Line(testsupport.ConsultingHour("1")).Build())
	paid := objectOf(t, body(t, document), "docPayment")

	assertString(t, paid, "docPaymentTypeCode", "P12")
	assertNumber(t, paid, "docPaymentTypeDueDays", "30")
	assertString(t, paid, "docPaymentTypeDueDate", "2026-09-27")
	assertString(t, paid, "docPaymentTerms", "terms")
	assertString(t, paid, "docPaymentInterest", "2% a month")
	assertString(t, paid, "docPaymentDiscount", "1% in 10 days")
	assertString(t, paid, "docPaymentNote", "ref 12/2026")
	assertString(t, paid, "docCurrency", "EUR")
	assertAbsent(t, paid, "docCurrencyDate", "docCurrencyExchRate")
}

func TestUjpJsonSerializer_aForeignCurrencyOnA130WritesNoRateBecauseTheModelHasNone(t *testing.T) {
	document := testsupport.Must(model.NewDocumentBuilder(model.AdvanceInvoice).
		Header(testsupport.Header()).Seller(testsupport.Seller()).Buyer(testsupport.Buyer()).
		Payment(euros(t)).
		Line(testsupport.ConsultingHour("1")).Build())
	payment := objectOf(t, body(t, document), "docPayment")

	assertNull(t, payment, "docCurrencyDate")
	assertNull(t, payment, "docCurrencyExchRate")
}

func TestUjpJsonSerializer_anInvoiceWritesItsAttributesAtDocumentAndLineLevel(t *testing.T) {
	expiry := testsupport.Must(model.NewAttribute("expiry", "2027-01-01", model.AttributeDate))
	line := testsupport.Must(model.NewLineBuilder().Description("x").Quantity("1").UnitPrice("1").
		StandardRate(model.DdvA).Attributes([]model.Attribute{expiry}).Build())
	document := testsupport.Must(testsupport.Invoice().
		Attribute(testsupport.Must(model.NewAttribute("LOT", "3454/44", model.AttributeStr))).
		Line(line).Build())
	json := body(t, document)

	attribute := firstObject(t, arrayOf(t, json, "docAttributes"))
	assertString(t, attribute, "name", "LOT")
	assertString(t, attribute, "type", "STR")
	lineAttribute := firstObject(t, arrayOf(t, firstObject(t, arrayOf(t, json, "docItems")), "attributes"))
	assertString(t, lineAttribute, "type", "DATE")
}

func TestUjpJsonSerializer_aNoteWritesNeitherDocAttributesNorLineAttributes(t *testing.T) {
	note := testsupport.Must(model.NewDocumentBuilder(model.CreditNote).Header(testsupport.Header()).
		Seller(testsupport.Seller()).Buyer(testsupport.Buyer()).
		Line(testsupport.ConsultingHour("1")).Build())
	json := serialized(t, note, at)

	for _, unwanted := range []string{"docAttributes", "\"attributes\""} {
		if strings.Contains(json, unwanted) {
			t.Errorf("a note writes %s: %s", unwanted, json)
		}
	}
}

func TestUjpJsonSerializer_aBasePriceWritesItsFourMembersAndNothingWhenAbsent(t *testing.T) {
	excise := testsupport.Must(model.NewBasePrice(decimal.MustParse("80"), decimal.MustParse("30"),
		decimal.MustParse("10"), "excise"))
	with := testsupport.Must(testsupport.Invoice().Line(testsupport.Must(model.NewLineBuilder().
		Description("x").Quantity("1").UnitPrice("100").StandardRate(model.DdvA).BasePrice(excise).Build())).Build())
	item := firstObject(t, arrayOf(t, body(t, with), "docItems"))

	assertNumber(t, item, "docItemBasePriceWoVat", "80")
	assertNumber(t, item, "docItemBasePriceWoVatAdd", "30")
	assertNumber(t, item, "docItemBasePriceWoVatDeduct", "10")
	assertString(t, item, "docItemBasePriceType", "excise")
	plain := firstObject(t, arrayOf(t, body(t, testsupport.SimpleInvoice()), "docItems"))
	assertAbsent(t, plain, "docItemBasePriceWoVat")
}

func TestUjpJsonSerializer_aSubsidiaryAndContactsAreWrittenWhenPresentAndAbsentOtherwise(t *testing.T) {
	buyer := testsupport.Buyer()
	buyer = testsupport.Must(buyer.WithSubsidiary(testsupport.Must(model.NewSubsidiary("B1", "Branch", "Ul. Branch 2"))))
	buyer = testsupport.Must(buyer.WithContact("02/1"))
	buyer = testsupport.Must(buyer.WithEmail("a@b.mk"))
	buyer = testsupport.Must(buyer.WithVatNumber("MK1"))
	document := testsupport.Must(testsupport.Invoice().Buyer(buyer).Line(testsupport.ConsultingHour("1")).Build())
	json := body(t, document)
	written := objectOf(t, json, "buyer")

	assertString(t, written, "buyerSubsidiaryCode", "B1")
	assertString(t, written, "buyerSubsidiaryName", "Branch")
	assertString(t, written, "buyerSubsidiaryAddress", "Ul. Branch 2")
	assertString(t, written, "buyerContact", "02/1")
	assertString(t, written, "buyerEmail", "a@b.mk")
	assertString(t, written, "buyerVatNumber", "MK1")
	assertAbsent(t, objectOf(t, json, "seller"), "sellerSubsidiaryCode")
}

func TestUjpJsonSerializer_a170WritesTheBuyerMembersItsTableListsAndNoPaymentOrVatTotals(t *testing.T) {
	buyer := testsupport.Must(testsupport.NaturalPersonBuyer().WithEmail("ana@example.mk"))
	document := testsupport.Must(model.NewDocumentBuilder(model.NaturalPersonInvoice).
		Header(testsupport.Header()).Seller(testsupport.Seller()).Buyer(buyer).
		Line(testsupport.ConsultingHour("1")).Build())
	json := body(t, document)
	writtenBuyer := objectOf(t, json, "buyer")

	assertString(t, objectOf(t, json, "header"), "docType", "170")
	assertString(t, objectOf(t, json, "header"), "docTypeName", "Фактура кон физичко лице")
	assertOnlyKeys(t, writtenBuyer, "buyerName", "buyerAddress", "buyerEmail")
	assertString(t, writtenBuyer, "buyerName", "Ana Petrovska")
	assertString(t, objectOf(t, writtenBuyer, "buyerAddress"), "postalCode", "6000")
	assertString(t, writtenBuyer, "buyerEmail", "ana@example.mk")
	assertAbsent(t, json, "docPayment", "vatTotals", "docAttributes")
	assertNumber(t, objectOf(t, json, "docTotals"), "docVatAmount", "18")
	assertString(t, firstObject(t, arrayOf(t, json, "docItems")), "docItemTaxIndicator", "DDV-A")
}

func TestUjpJsonSerializer_a170WritesNullForAnAbsentEmail(t *testing.T) {
	document := testsupport.Must(model.NewDocumentBuilder(model.NaturalPersonInvoice).
		Header(testsupport.Header()).Seller(testsupport.Seller()).Buyer(testsupport.NaturalPersonBuyer()).
		Line(testsupport.ConsultingHour("1")).Build())

	assertNull(t, objectOf(t, body(t, document), "buyer"), "buyerEmail")
}

func TestUjpJsonSerializer_theHeaderWritesDeliveryPeriodIndicatorAndTheAlternativeMode(t *testing.T) {
	header := testsupport.Header()
	header = testsupport.Must(header.WithDelivery(civil.DateOf(2026, 8, 20), "by road"))
	header = testsupport.Must(header.WithPeriod(civil.DateOf(2026, 8, 1), civil.DateOf(2026, 8, 31)))
	header = testsupport.Must(header.WithNotes("n"))
	header = testsupport.Must(header.WithTexts("memo", "footer"))
	header = header.WithIndicator(model.Konecna).WithAlternativeMode(true)
	document := testsupport.Must(testsupport.Invoice().Header(header).Line(testsupport.ConsultingHour("1")).Build())
	written := objectOf(t, body(t, document), "header")

	assertString(t, written, "docDeliveryDate", "2026-08-20")
	assertString(t, written, "docDelivery", "by road")
	assertString(t, written, "docPeriodStartDate", "2026-08-01")
	assertString(t, written, "docPeriodEndDate", "2026-08-31")
	assertString(t, written, "docNotes", "n")
	assertString(t, written, "docHeader", "memo")
	assertString(t, written, "docFooter", "footer")
	assertString(t, written, "docIndicator", "KONECNA")
	if got, ok := written.Get("docAlt"); !ok || got != jsontree.Value(jsontree.Bool(true)) {
		t.Errorf("docAlt: %v, present %v", got, ok)
	}
}

func TestUjpJsonSerializer_anAdvanceIsWrittenInTheTotals(t *testing.T) {
	advance := testsupport.Must(model.NewAdvance(testsupport.Date, "advance for goods", decimal.MustParse("100")))
	document := testsupport.Must(testsupport.Invoice().Advance(advance).Line(testsupport.ConsultingHour("2")).Build())
	totals := objectOf(t, body(t, document), "docTotals")

	assertString(t, totals, "docAvansDate", "2026-08-28")
	assertString(t, totals, "docAvansDesc", "advance for goods")
	assertNumber(t, totals, "docAvansAmount", "100")
	assertNumber(t, totals, "docFinalAmount", "136")
}

func TestUjpJsonSerializer_theAmountsOfTheFinalFormulaPrintLikeTheExamplesDoAndNeverWithTrailingZeros(t *testing.T) {
	// Changelog 19.10.2026: MKD sums are whole numbers "with decimals ,00 (e.g. 102,00)". The 21.10
	// examples print them as 102, never 102.00, and a foreign amount as 118.47, never 118.470.
	mkd := testsupport.Must(testsupport.Invoice().Line(testsupport.ConsultingHour("1")).
		Adjustments(testsupport.Must(model.NewAdjustments(decimal.MustParse("102.00"), decimal.Decimal{}))).Build())
	foreign := testsupport.Must(testsupport.Invoice().Payment(euros(t)).
		Line(testsupport.Must(model.NewLineBuilder().Description("x").Quantity("1").UnitPrice("100.40").
			StandardRate(model.DdvA).Build())).
		Advance(testsupport.Must(model.NewAdvance(testsupport.Date, "", decimal.MustParse("10.50")))).
		Adjustments(testsupport.Must(model.NewAdjustments(decimal.MustParse("1.10"), decimal.MustParse("0.35")))).
		Build())

	mkdJSON := serialized(t, mkd, at)
	for _, want := range []string{"\"docGrossAmountR\":118,", "\"docAmountIncrease\":102,", "\"docFinalAmount\":220}"} {
		if !strings.Contains(mkdJSON, want) {
			t.Errorf("MKD invoice lacks %s: %s", want, mkdJSON)
		}
	}
	for _, unwanted := range []string{"102.0", "118.0"} {
		if strings.Contains(mkdJSON, unwanted) {
			t.Errorf("MKD invoice contains %s: %s", unwanted, mkdJSON)
		}
	}
	foreignJSON := serialized(t, foreign, at)
	for _, want := range []string{"\"docGrossAmount\":118.47,", "\"docGrossAmountR\":118.47,",
		"\"docAvansAmount\":10.5,", "\"docAmountIncrease\":1.1,", "\"docAmountDecrease\":0.35,",
		"\"docFinalAmount\":108.72}"} {
		if !strings.Contains(foreignJSON, want) {
			t.Errorf("foreign invoice lacks %s: %s", want, foreignJSON)
		}
	}
}

func TestUjpJsonSerializer_aTransferredIndicatorIsWrittenWithItsNoteAndTheVatOnlyInThePerIndicatorTotals(t *testing.T) {
	transferred := testsupport.Must(model.TaxIndicatorsSnapshot20260827.Get("DDV-11-A-G"))
	document := testsupport.Must(testsupport.Invoice().
		Line(testsupport.Must(model.NewLineBuilder().Description("works").Quantity("1").UnitPrice("1000").
			Tax(model.DdvA, transferred).Build())).
		Build())
	json := body(t, document)
	vat := firstObject(t, arrayOf(t, json, "vatTotals"))

	assertNumber(t, firstObject(t, arrayOf(t, json, "docItems")), "docItemTotalVat", "0")
	assertNumber(t, objectOf(t, json, "docTotals"), "docVatAmount", "0")
	assertNumber(t, vat, "vatAmount", "180")
	assertNumber(t, vat, "vatTotalAmount", "1180")
	if note := stringOf(t, vat, "vatTaxIndicatorNote"); !strings.HasPrefix(note, "Пренесување на даночна обврска") {
		t.Errorf("vatTaxIndicatorNote: %q", note)
	}
}

func TestUjpJsonSerializer_theLineNumberIsThePositionFromOne(t *testing.T) {
	document := testsupport.Must(testsupport.Invoice().Line(testsupport.ConsultingHour("1")).
		Line(testsupport.ConsultingHour("2")).Build())
	items := arrayOf(t, body(t, document), "docItems")

	assertNumber(t, itemAt(t, items, 0), "docItemLineNo", "1")
	assertNumber(t, itemAt(t, items, 1), "docItemLineNo", "2")
}

func TestUjpJsonSerializer_theSameDocumentSerializesToTheSameBytes(t *testing.T) {
	document := testsupport.SimpleInvoice()

	first, err := serializer.Serialize(document, at)
	if err != nil {
		t.Fatal(err)
	}
	second, err := serializer.Serialize(document, at)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Errorf("two serializations differ:\n%s\n%s", first, second)
	}
}

// ---- Go-specific ----

func TestGo_theZeroDocumentIsRefused(t *testing.T) {
	// Java refuses a null document with a NullPointerException; the zero Document is Go's nothing.
	_, err := serializer.Serialize(model.Document{}, at)
	if err == nil || !strings.Contains(err.Error(), "document must not be nil") {
		t.Errorf("Serialize(zero): %v", err)
	}
}
