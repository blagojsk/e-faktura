package serialization_test

import (
	"flag"
	"os"
	"path/filepath"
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

// Synthetic worked examples, one per document kind and mode and per feature UJP's primer covers, built through
// this library's model. Each example has two assertions: every amount the model derives equals the number
// computed independently under the library's rounding rules, and the serialized document equals a golden file
// this library produced.
//
// The goldens are shared with the Java suite (testdata/golden) and are this library's output, not UJP's
// JSON: they differ from UJP's examples in the members the library leaves out as undocumented and in the ones
// the type tables add (see the Differences tests and docs/specification-status.md). The 0.1.0 byte-for-byte
// guarantee ended with the model.
// Regenerate a golden deliberately, after reading the diff: go test ./serialization/ -update (Java:
// -Dgolden.regenerate=true).

var update = flag.Bool("update", false, "rewrite the golden files from the serializer's output")

const goldenDir = "../../testdata/golden"

// expectedLine is the expected amounts of one line: unit price after discount, unit VAT, and the four totals.
type expectedLine struct {
	unitPriceAfterDiscount, unitVat, totalBeforeDiscount, total, totalVat, totalWithVat string
}

// expectedTotals is the expected docTotals; an increase or decrease the example does not carry is 0.
type expectedTotals struct {
	net, discount, netAfterDiscount, vat, gross, grossRounded, advance, increase, decrease, finalAmount string
}

// expectedVat is the expected amounts of one vatTotals entry.
type expectedVat struct {
	indicator, percent, taxable, vat, total string
}

var oneLine = []expectedLine{{"423.73", "76.2714", "423.73", "423.73", "76.2714", "500.0014"}}

var ordinaryTotals = expectedTotals{"423.73", "0", "423.73", "76.27", "500", "500", "0", "0", "0", "500"}

var ordinaryVat = []expectedVat{{"DDV-A", "18", "423.73", "76.27", "500"}}

var noteLine = []expectedLine{{"712", "128.16", "712", "712", "128.16", "840.16"}}

var noteTotals = expectedTotals{"712", "0", "712", "128.16", "840.16", "840", "0", "0", "0", "840"}

var noteVat = []expectedVat{{"DDV-A", "18", "712", "128.16", "840.16"}}

func TestUjpExamples_invoiceOrdinary(t *testing.T) {
	// An ordinary invoice: 423.73 plus 76.27 VAT is 500.
	verify(t, testsupport.ExampleInvoice(), testsupport.UnprintedTimestamp, "invoice-ordinary.json",
		oneLine, ordinaryTotals, ordinaryVat)
}

func TestUjpExamples_multiItemInvoice(t *testing.T) {
	// Two groups. The gross is 636.5 from an unrounded 636.5014; half-up rounds it to 637, banker's rounding
	// would give 636.
	verify(t, testsupport.ExampleMultiItemInvoice(), testsupport.UnprintedTimestamp, "invoice-multi-item.json",
		[]expectedLine{
			{"423.73", "76.2714", "423.73", "423.73", "76.2714", "500.0014"},
			{"130", "6.5", "130", "130", "6.5", "136.5"}},
		expectedTotals{"553.73", "0", "553.73", "82.77", "636.5", "637", "0", "0", "0", "637"},
		[]expectedVat{
			{"DDV-A", "18", "423.73", "76.27", "500"},
			{"DDV-B", "5", "130", "6.5", "136.5"}})
}

func TestUjpExamples_invoiceWithReference(t *testing.T) {
	// One reference of type SYS; the amounts are those of the ordinary invoice.
	verify(t, testsupport.ExampleInvoiceWithReference(), testsupport.UnprintedTimestamp, "invoice-reference.json",
		oneLine, ordinaryTotals, ordinaryVat)
}

func TestUjpExamples_invoiceWithDiscount(t *testing.T) {
	// 15 off the unit price; the net is taken before it, the VAT after it.
	verify(t, testsupport.ExampleInvoiceWithDiscount(), testsupport.UnprintedTimestamp, "invoice-discount.json",
		[]expectedLine{{"408.73", "73.5714", "423.73", "408.73", "73.5714", "482.3014"}},
		expectedTotals{"423.73", "15", "408.73", "73.57", "482.3", "482", "0", "0", "0", "482"},
		[]expectedVat{{"DDV-A", "18", "408.73", "73.57", "482.3"}})
}

func TestUjpExamples_invoiceWithIncreaseOfTheAmountToPay(t *testing.T) {
	// 500 + 120 = 620, and the VAT base does not move.
	verify(t, testsupport.ExampleInvoiceWithIncrease(), testsupport.UnprintedTimestamp, "invoice-increase.json",
		oneLine,
		expectedTotals{"423.73", "0", "423.73", "76.27", "500", "500", "0", "120", "0", "620"},
		ordinaryVat)
}

func TestUjpExamples_invoiceWithDecreaseOfTheAmountToPay(t *testing.T) {
	// 500 - 120 = 380.
	verify(t, testsupport.ExampleInvoiceWithDecrease(), testsupport.UnprintedTimestamp, "invoice-decrease.json",
		oneLine,
		expectedTotals{"423.73", "0", "423.73", "76.27", "500", "500", "0", "0", "120", "380"},
		ordinaryVat)
}

func TestUjpExamples_invoiceWithADocumentAttribute(t *testing.T) {
	// One STR attribute; the amounts are those of the ordinary invoice.
	verify(t, testsupport.ExampleInvoiceWithDocumentAttribute(), testsupport.UnprintedTimestamp,
		"invoice-document-attribute.json", oneLine, ordinaryTotals, ordinaryVat)
}

func TestUjpExamples_invoiceWithALineAttribute(t *testing.T) {
	// One STR attribute on the line.
	verify(t, testsupport.ExampleInvoiceWithLineAttribute(), testsupport.UnprintedTimestamp,
		"invoice-line-attribute.json", oneLine, ordinaryTotals, ordinaryVat)
}

func TestUjpExamples_stornoOriginal(t *testing.T) {
	// 49.5482 on the line, 49.55 in the gross, 50 rounded.
	verify(t, testsupport.ExampleStornoOriginal(), testsupport.UnprintedTimestamp, "invoice-storno-original.json",
		[]expectedLine{{"41.99", "7.5582", "41.99", "41.99", "7.5582", "49.5482"}},
		expectedTotals{"41.99", "0", "41.99", "7.56", "49.55", "50", "0", "0", "0", "50"},
		[]expectedVat{{"DDV-A", "18", "41.99", "7.56", "49.55"}})
}

func TestUjpExamples_invoiceStorno(t *testing.T) {
	// The quantity is -1, the unit values stay positive, every total is negative.
	verify(t, testsupport.ExampleInvoiceStorno(), testsupport.UnprintedTimestamp, "invoice-storno.json",
		[]expectedLine{{"41.99", "7.5582", "-41.99", "-41.99", "-7.5582", "-49.5482"}},
		expectedTotals{"-41.99", "0", "-41.99", "-7.56", "-49.55", "-50", "0", "0", "0", "-50"},
		[]expectedVat{{"DDV-A", "18", "-41.99", "-7.56", "-49.55"}})
}

func TestUjpExamples_correctionOriginal(t *testing.T) {
	// The invoice the correction replaces.
	verify(t, testsupport.ExampleCorrectionOriginal(), testsupport.UnprintedTimestamp,
		"invoice-correction-original.json", oneLine, ordinaryTotals, ordinaryVat)
}

func TestUjpExamples_invoiceCorrection(t *testing.T) {
	// A replacement document, the quantity corrected to 4. 305.0856 on the line is 305.09 in the totals
	// and 1694.92 + 305.09 = 2000.01 in the gross, which is rounded to 2000.
	verify(t, testsupport.ExampleInvoiceCorrection(), testsupport.UnprintedTimestamp, "invoice-correction.json",
		[]expectedLine{{"423.73", "76.2714", "1694.92", "1694.92", "305.0856", "2000.0056"}},
		expectedTotals{"1694.92", "0", "1694.92", "305.09", "2000.01", "2000", "0", "0", "0", "2000"},
		[]expectedVat{{"DDV-A", "18", "1694.92", "305.09", "2000.01"}})
}

func TestUjpExamples_creditNote(t *testing.T) {
	// 712 plus 128.16 VAT is 840.16, rounded to 840.
	verify(t, testsupport.ExampleCreditNote(), testsupport.BodyOnlyTimestamp, "credit-note.json",
		noteLine, noteTotals, noteVat)
}

func TestUjpExamples_debitNote(t *testing.T) {
	// The same amounts as the credit note.
	verify(t, testsupport.ExampleDebitNote(), testsupport.BodyOnlyTimestamp, "debit-note.json",
		noteLine, noteTotals, noteVat)
}

func TestUjpExamples_advanceInvoice(t *testing.T) {
	// The same amounts as the credit note.
	verify(t, testsupport.ExampleAdvanceInvoice(), testsupport.BodyOnlyTimestamp, "advance-invoice.json",
		noteLine, noteTotals, noteVat)
}

func TestUjpExamples_cashTurnover(t *testing.T) {
	// The amounts of the ordinary invoice: 500.0014 on the line and 500 in the totals.
	verify(t, testsupport.ExampleCashTurnover(), testsupport.CashTimestamp, "cash-turnover.json",
		oneLine, ordinaryTotals, ordinaryVat)
}

func TestUjpExamples_naturalPersonInvoice(t *testing.T) {
	// UJP's primer has no example of kind 170. The golden is shared with the Java suite.
	assertGolden(t, "natural-person-invoice.json",
		serialized(t, testsupport.ExampleNaturalPersonInvoice(), testsupport.UnprintedTimestamp))
}

func verify(t *testing.T, document model.Document, timestamp civil.DateTime, golden string, lines []expectedLine,
	totals expectedTotals, vatTotals []expectedVat) {
	t.Helper()
	assertDerivedAmounts(t, document, lines, totals, vatTotals)
	assertGolden(t, golden, serialized(t, document, timestamp))
}

func assertDerivedAmounts(t *testing.T, document model.Document, lines []expectedLine, totals expectedTotals,
	vatTotals []expectedVat) {
	t.Helper()
	effective := document.EffectiveLines()
	if len(effective) != len(lines) {
		t.Fatalf("effective lines: got %d, want %d", len(effective), len(lines))
	}
	for index, expected := range lines {
		line := effective[index]
		sameNumber(t, "unit price after discount", line.UnitPriceAfterDiscount(), expected.unitPriceAfterDiscount)
		sameNumber(t, "unit VAT", line.UnitVat(), expected.unitVat)
		sameNumber(t, "total before discount", line.TotalBeforeDiscount(), expected.totalBeforeDiscount)
		sameNumber(t, "line total", line.Total(), expected.total)
		sameNumber(t, "line VAT", line.TotalVat(), expected.totalVat)
		sameNumber(t, "line total with VAT", line.TotalWithVat(), expected.totalWithVat)
	}
	actual := document.Totals()
	sameNumber(t, "docNetAmount", actual.Net, totals.net)
	sameNumber(t, "docDiscountAmount", actual.Discount, totals.discount)
	sameNumber(t, "docNetAmountDisc", actual.NetAfterDiscount, totals.netAfterDiscount)
	sameNumber(t, "docVatAmount", actual.Vat, totals.vat)
	sameNumber(t, "docGrossAmount", actual.Gross, totals.gross)
	sameNumber(t, "docGrossAmountR", actual.GrossRounded, totals.grossRounded)
	sameNumber(t, "docAvansAmount", actual.AdvanceAmount, totals.advance)
	sameNumber(t, "docAmountIncrease", actual.Increase, totals.increase)
	sameNumber(t, "docAmountDecrease", actual.Decrease, totals.decrease)
	sameNumber(t, "docFinalAmount", actual.FinalAmount, totals.finalAmount)
	actualVat := document.VatTotals()
	if len(actualVat) != len(vatTotals) {
		t.Fatalf("vat totals: got %d, want %d", len(actualVat), len(vatTotals))
	}
	for index, expected := range vatTotals {
		total := actualVat[index]
		if total.Indicator.Code() != expected.indicator {
			t.Errorf("indicator: got %q, want %q", total.Indicator.Code(), expected.indicator)
		}
		sameNumber(t, "group percent", total.Group.Percent(), expected.percent)
		sameNumber(t, "vatTaxableAmount", total.Taxable, expected.taxable)
		sameNumber(t, "vatAmount", total.Vat, expected.vat)
		sameNumber(t, "vatTotalAmount", total.Total, expected.total)
	}
}

func serialized(t *testing.T, document model.Document, timestamp civil.DateTime) string {
	t.Helper()
	bytes, err := serialization.NewUjpJSONSerializer().Serialize(document, timestamp)
	if err != nil {
		t.Fatal(err)
	}
	return string(bytes)
}

// assertGolden compares actual with the golden file, trailing whitespace trimmed; with -update it writes
// actual and a newline instead.
func assertGolden(t *testing.T, name, actual string) {
	t.Helper()
	path := filepath.Join(goldenDir, name)
	if *update {
		if err := os.WriteFile(path, []byte(actual+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Missing golden file: %v", err)
	}
	expected := strings.TrimRight(string(content), " \t\r\n")
	if actual != expected {
		t.Errorf("%s differs from its golden:\n got: %s\nwant: %s", name, actual, expected)
	}
}

func everyExample() []model.Document {
	return []model.Document{testsupport.ExampleInvoice(), testsupport.ExampleMultiItemInvoice(),
		testsupport.ExampleInvoiceWithReference(), testsupport.ExampleInvoiceWithDiscount(),
		testsupport.ExampleInvoiceWithIncrease(), testsupport.ExampleInvoiceWithDecrease(),
		testsupport.ExampleInvoiceWithDocumentAttribute(), testsupport.ExampleInvoiceWithLineAttribute(),
		testsupport.ExampleStornoOriginal(), testsupport.ExampleInvoiceStorno(),
		testsupport.ExampleCorrectionOriginal(), testsupport.ExampleInvoiceCorrection(),
		testsupport.ExampleCreditNote(), testsupport.ExampleDebitNote(), testsupport.ExampleAdvanceInvoice(),
		testsupport.ExampleCashTurnover()}
}

// Where the output deliberately differs from UJP's own examples. Each assertion states what UJP's primer prints,
// so the day a difference stops being deliberate this says which one.

func root(t *testing.T, document model.Document, timestamp civil.DateTime) *jsontree.Object {
	t.Helper()
	return parseObject(t, serialized(t, document, timestamp))
}

func bodyAt(t *testing.T, document model.Document, timestamp civil.DateTime) *jsontree.Object {
	t.Helper()
	return objectOf(t, root(t, document, timestamp), "document")
}

func firstItem(t *testing.T, document model.Document) *jsontree.Object {
	t.Helper()
	return firstObject(t, arrayOf(t, bodyAt(t, document, testsupport.UnprintedTimestamp), "docItems"))
}

func TestUjpExamples_Differences_nothingUndocumentedIsWritten(t *testing.T) {
	// Source, a trailing requestTimestamp, the *EinvoiceUser pair, the *EntityType pair (new
	// in the 21.10 correction), docGlobalDiscountAmount and docItemUnitItemDiscountAmount appear in some
	// examples and in no table; docItemHs appears in most examples and in no table.
	for index, example := range everyExample() {
		json := serialized(t, example, testsupport.UnprintedTimestamp)
		for _, undocumented := range []string{"\"source\"", "EinvoiceUser", "EntityType", "docGlobalDiscountAmount",
			"docItemUnitItemDiscountAmount", "docItemHs"} {
			if strings.Contains(json, undocumented) {
				t.Errorf("example %d writes %s", index, undocumented)
			}
		}
		if strings.Index(json, "requestTimestamp") != strings.LastIndex(json, "requestTimestamp") {
			t.Errorf("example %d writes requestTimestamp twice", index)
		}
	}
}

func TestUjpExamples_Differences_theEnvelopeIsWrittenForEveryKindWhateverTheExampleOmits(t *testing.T) {
	// The 21.10 examples print the bare body on 110, 120, 130 and the ordinary 100s, a document with its
	// reason and no timestamp on the storno and the correction, and the full envelope on 310 alone. The
	// signed payload nests under document and carries the timestamp (D1), so every kind is enveloped.
	for index, example := range everyExample() {
		written := root(t, example, testsupport.UnprintedTimestamp)
		if keys := written.Keys(); len(keys) < 2 || keys[0] != "requestTimestamp" || keys[1] != "document" {
			t.Errorf("example %d: keys %v do not start with requestTimestamp, document", index, keys)
		}
		if got := stringOf(t, written, "requestTimestamp"); got != "2026-10-21T10:00:00" {
			t.Errorf("example %d: requestTimestamp %q", index, got)
		}
	}
}

func TestUjpExamples_Differences_theReasonObjectIsABrotherOfDocumentAndOnlyTheOneThatApplies(t *testing.T) {
	// UJP's storno and correction examples: voidReason on a storno, correctionReason on a correction. The 310
	// example writes both as null on an ordinary document; the 100 examples write neither.
	storno := root(t, testsupport.ExampleInvoiceStorno(), testsupport.UnprintedTimestamp).Keys()
	if want := []string{"requestTimestamp", "document", "voidReason"}; !slices.Equal(storno, want) {
		t.Errorf("storno keys %v, want %v", storno, want)
	}
	correction := root(t, testsupport.ExampleInvoiceCorrection(), testsupport.UnprintedTimestamp).Keys()
	if want := []string{"requestTimestamp", "document", "correctionReason"}; !slices.Equal(correction, want) {
		t.Errorf("correction keys %v, want %v", correction, want)
	}
	cash := root(t, testsupport.ExampleCashTurnover(), testsupport.CashTimestamp).Keys()
	if want := []string{"requestTimestamp", "document"}; !slices.Equal(cash, want) {
		t.Errorf("cash keys %v, want %v", cash, want)
	}
}

func TestUjpExamples_Differences_aStornoReferencesItsOriginalWithSTAndACorrectionWithKRAsThe21_10ExamplesPrintThem(t *testing.T) {
	// UJP's storno and correction examples print docTypeRef ST / docNameRef "Сторно" and KR / "Корекција", each with
	// a UUID-shaped EUID and the date of the document.
	storno := firstObject(t, arrayOf(t,
		bodyAt(t, testsupport.ExampleInvoiceStorno(), testsupport.UnprintedTimestamp), "docReferences"))
	correction := firstObject(t, arrayOf(t,
		bodyAt(t, testsupport.ExampleInvoiceCorrection(), testsupport.UnprintedTimestamp), "docReferences"))

	assertString(t, storno, "docTypeRef", "ST")
	assertString(t, storno, "docNameRef", "Сторно")
	assertString(t, storno, "docNumberRef", "01a00000-0000-7000-8000-000000000001")
	assertString(t, storno, "docDateRef", "2026-10-21")
	assertString(t, correction, "docTypeRef", "KR")
	assertString(t, correction, "docNameRef", "Корекција")
	assertString(t, correction, "docNumberRef", "01a00000-0000-7000-8000-000000000002")
}

func TestUjpExamples_Differences_theReferenceNameIsTheCodeListsNotTheExamplesFreeWording(t *testing.T) {
	// UJP's reference example prints docNameRef "Фактура" beside docTypeRef SYS; the code list names SYS "Од систем"
	// (D1, /reference-types). The table says the name is the type's according to the list, so the
	// library writes the list's, and the conflict stays open in docs/specification-status.md.
	reference := firstObject(t, arrayOf(t,
		bodyAt(t, testsupport.ExampleInvoiceWithReference(), testsupport.UnprintedTimestamp), "docReferences"))

	assertString(t, reference, "docTypeRef", "SYS")
	assertString(t, reference, "docNameRef", "Од систем")
	if stringOf(t, reference, "docNameRef") == "Фактура" {
		t.Error("docNameRef is the example's free wording")
	}
	assertString(t, reference, "docNumberRef", "01a00000-0000-7000-8000-000000000003")
}

func TestUjpExamples_Differences_aDiscountIsWrittenPerLineAndInTheDocumentDiscountNotAsAGlobalDiscount(t *testing.T) {
	// UJP's discount example also prints docGlobalDiscountAmount and docItemUnitItemDiscountAmount 0, which
	// no table documents. The 15.10 changelog spreads an invoice-level discount over the lines and
	// sends it per line, so the 15 is in docItemUnitDiscountAmount and docDiscountAmount.
	discount := testsupport.ExampleInvoiceWithDiscount()

	assertNumber(t, firstItem(t, discount), "docItemUnitDiscountAmount", "15")
	assertNumber(t, objectOf(t, bodyAt(t, discount, testsupport.UnprintedTimestamp), "docTotals"),
		"docDiscountAmount", "15")
	if strings.Contains(serialized(t, discount, testsupport.UnprintedTimestamp), "docGlobalDiscountAmount") {
		t.Error("docGlobalDiscountAmount is written")
	}
}

func TestUjpExamples_Differences_lineAttributesAreWrittenOnlyOnTheLineThatHasThemAsThe21_10ExamplesDo(t *testing.T) {
	// UJP's 100 examples: the attributes member is on the one line of the line-attributes example and on no
	// other line, while docAttributes is [] on every 100.
	if firstItem(t, testsupport.ExampleInvoice()).Has("attributes") {
		t.Error("the ordinary invoice's line writes attributes")
	}
	if firstItem(t, testsupport.ExampleInvoiceWithDocumentAttribute()).Has("attributes") {
		t.Error("the document-attribute invoice's line writes attributes")
	}
	attribute := firstObject(t, arrayOf(t, firstItem(t, testsupport.ExampleInvoiceWithLineAttribute()), "attributes"))
	assertString(t, attribute, "name", "Пример атрибут")
	assertString(t, attribute, "value", "10")
	assertString(t, attribute, "type", "STR")
	if got := arrayOf(t, bodyAt(t, testsupport.ExampleInvoice(), testsupport.UnprintedTimestamp),
		"docAttributes"); len(got) != 0 {
		t.Errorf("docAttributes of the ordinary invoice: %v", got)
	}
	docAttribute := firstObject(t, arrayOf(t,
		bodyAt(t, testsupport.ExampleInvoiceWithDocumentAttribute(), testsupport.UnprintedTimestamp),
		"docAttributes"))
	assertString(t, docAttribute, "value", "123")
}

func TestUjpExamples_Differences_kind100WritesNoCurrencyDateOrRateAndBothCurrencyMembers(t *testing.T) {
	// The 08.10 examples carried the date and the rate, the 15.10 changelog removed them from 100 and the
	// 21.10 examples no longer print them. They also print docCurrency alone, where the table lists
	// docCurrencyCode (UJP10-09) too, which is written.
	payment := objectOf(t, bodyAt(t, testsupport.ExampleInvoice(), testsupport.UnprintedTimestamp), "docPayment")
	assertAbsent(t, payment, "docCurrencyDate", "docCurrencyExchRate")
	assertString(t, payment, "docCurrency", "MKD")
	assertString(t, payment, "docCurrencyCode", "MKD")
}

func TestUjpExamples_Differences_aPaymentWithoutATypeIsWrittenAsNulls(t *testing.T) {
	// UJP's storno and its original print docPaymentTypeCode and docPaymentTypeDesc as null.
	payment := objectOf(t, bodyAt(t, testsupport.ExampleInvoiceStorno(), testsupport.UnprintedTimestamp),
		"docPayment")
	assertNull(t, payment, "docPaymentTypeCode")
	assertNull(t, payment, "docPaymentTypeDesc")
	assertString(t, payment, "docCurrency", "MKD")
}

func TestUjpExamples_Differences_kinds130And310WriteTheDocumentDateAndARateOfOne(t *testing.T) {
	// UJP's 130 and 310 examples print both, and the tables of 130 and 310 list them.
	advance := objectOf(t, bodyAt(t, testsupport.ExampleAdvanceInvoice(), testsupport.BodyOnlyTimestamp),
		"docPayment")
	assertString(t, advance, "docCurrencyDate", "2026-08-12")
	assertNumber(t, advance, "docCurrencyExchRate", "1")
	cash := objectOf(t, bodyAt(t, testsupport.ExampleCashTurnover(), testsupport.CashTimestamp), "docPayment")
	assertString(t, cash, "docCurrencyDate", "2026-09-01")
	assertNumber(t, cash, "docCurrencyExchRate", "1")
}

func TestUjpExamples_Differences_kinds110And120WriteNoPaymentGroup(t *testing.T) {
	// Neither their tables nor their examples have one.
	assertAbsent(t, bodyAt(t, testsupport.ExampleCreditNote(), testsupport.BodyOnlyTimestamp), "docPayment")
	assertAbsent(t, bodyAt(t, testsupport.ExampleDebitNote(), testsupport.BodyOnlyTimestamp), "docPayment")
}

func TestUjpExamples_Differences_docAltIsAlwaysWrittenAsFalseUnlessSet(t *testing.T) {
	// The tables mark it mandatory on all five kinds; the 21.10 examples of 100 all carry it, as false,
	// and the 110, 120, 130 and 310 examples omit it.
	for _, example := range []model.Document{testsupport.ExampleInvoice(), testsupport.ExampleCreditNote(),
		testsupport.ExampleCashTurnover()} {
		header := objectOf(t, bodyAt(t, example, testsupport.UnprintedTimestamp), "header")
		got, ok := header.Get("docAlt")
		if !ok || got != jsontree.Value(jsontree.Bool(false)) {
			t.Errorf("%s docAlt: %v, present %v", example.Kind(), got, ok)
		}
	}
}

func TestUjpExamples_Differences_theNoteOfAStandardIndicatorIsNull(t *testing.T) {
	// The 21.10 examples print null on every kind; the 08.10 examples of 100 printed "".
	vat := firstObject(t, arrayOf(t, bodyAt(t, testsupport.ExampleInvoice(), testsupport.UnprintedTimestamp),
		"vatTotals"))
	assertNull(t, vat, "vatTaxIndicatorNote")
}

func TestUjpExamples_Differences_aNonStandardIndicatorsNoteComesFromTheCatalogueNotFromFreeText(t *testing.T) {
	// UJP's earlier 08.10 multi-item example (superseded: the 21.10 one has no DDV-G line) printed "не е
	// ДДВ обврзник" for its DDV-G line. The note is the snapshot's, and a caller who wants
	// other words constructs the TaxIndicator.
	date := civil.MustParseDate("2026-10-21")
	exempt := testsupport.Must(model.TaxIndicatorsSnapshot20260827.Get("DDV-G"))
	line := testsupport.Must(model.NewLineBuilder().Description("x").Quantity("1").UnitPrice("90").
		Tax(model.DdvG, exempt).Build())
	zeroRated := testsupport.Must(model.NewDocumentBuilder(model.Invoice).
		Header(testsupport.Must(model.NewHeader("100-1/2026", "1", date)).WithTurnoverDate(date)).
		Seller(testsupport.ExampleInvoice().Seller()).
		Buyer(testsupport.ExampleInvoice().Buyer()).
		Line(line).Build())

	vat := firstObject(t, arrayOf(t, bodyAt(t, zeroRated, testsupport.UnprintedTimestamp), "vatTotals"))

	assertString(t, vat, "vatTaxIndicator", "DDV-G")
	assertString(t, vat, "vatTaxIndicatorNote", "ДДВ не е пресметан согласно член 51 став 3 од ЗДДВ")
}

func TestUjpExamples_Differences_numbersCarryNoTrailingZeros(t *testing.T) {
	// UJP's examples print whole numbers and short decimals such as 637, 636.5 and 482.3, never 637.00
	// (changelog 19.10.2026 says ",00" for an MKD sum, which is how it is shown, not how the JSON prints
	// it); the model's scale-4 values would print 130.0000.
	totals := objectOf(t, bodyAt(t, testsupport.ExampleMultiItemInvoice(), testsupport.UnprintedTimestamp),
		"docTotals")
	multi := serialized(t, testsupport.ExampleMultiItemInvoice(), testsupport.UnprintedTimestamp)
	for _, want := range []string{"\"docGrossAmount\":636.5,", "\"docGrossAmountR\":637,", "\"docFinalAmount\":637}",
		"\"docItemQty\":1,"} {
		if !strings.Contains(multi, want) {
			t.Errorf("multi-item invoice lacks %s", want)
		}
	}
	for _, unwanted := range []string{"637.0", "636.50", "130.0000"} {
		if strings.Contains(multi, unwanted) {
			t.Errorf("multi-item invoice contains %s", unwanted)
		}
	}
	discount := serialized(t, testsupport.ExampleInvoiceWithDiscount(), testsupport.UnprintedTimestamp)
	for _, want := range []string{"\"docGrossAmount\":482.3,", "\"docGrossAmountR\":482,"} {
		if !strings.Contains(discount, want) {
			t.Errorf("discounted invoice lacks %s", want)
		}
	}
	if !numberOf(t, totals, "docNetAmount").Equal(decimal.MustParse("553.73")) {
		t.Errorf("docNetAmount: %v", numberOf(t, totals, "docNetAmount"))
	}
}
