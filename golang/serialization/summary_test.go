package serialization_test

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	efaktura "github.com/blagojsk/e-faktura/golang"
	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/internal/jsontree"
	"github.com/blagojsk/e-faktura/golang/internal/testsupport"
	"github.com/blagojsk/e-faktura/golang/model"
	"github.com/blagojsk/e-faktura/golang/serialization"
)

// UjpJSONSerializer.Summarize reads back what Serialize wrote. The summary is compared with the values the model
// holds for the same document, so the wire names the reader uses cannot drift from the ones the writer uses
// without a test failing.

// A serializer is also a summarizer, checked at compile time.
var _ serialization.Summarizer = serialization.UjpJSONSerializer{}

type goldenDocument struct {
	name     string
	document model.Document
}

// goldenDocuments is every document that has a golden, by its golden's name.
func goldenDocuments() []goldenDocument {
	return []goldenDocument{
		{"advance-invoice.json", testsupport.ExampleAdvanceInvoice()},
		{"cash-turnover.json", testsupport.ExampleCashTurnover()},
		{"credit-note.json", testsupport.ExampleCreditNote()},
		{"debit-note.json", testsupport.ExampleDebitNote()},
		{"invoice-correction-original.json", testsupport.ExampleCorrectionOriginal()},
		{"invoice-correction.json", testsupport.ExampleInvoiceCorrection()},
		{"invoice-decrease.json", testsupport.ExampleInvoiceWithDecrease()},
		{"invoice-discount.json", testsupport.ExampleInvoiceWithDiscount()},
		{"invoice-document-attribute.json", testsupport.ExampleInvoiceWithDocumentAttribute()},
		{"invoice-increase.json", testsupport.ExampleInvoiceWithIncrease()},
		{"invoice-line-attribute.json", testsupport.ExampleInvoiceWithLineAttribute()},
		{"invoice-multi-item.json", testsupport.ExampleMultiItemInvoice()},
		{"invoice-ordinary.json", testsupport.ExampleInvoice()},
		{"invoice-reference.json", testsupport.ExampleInvoiceWithReference()},
		{"invoice-storno-original.json", testsupport.ExampleStornoOriginal()},
		{"invoice-storno.json", testsupport.ExampleInvoiceStorno()},
		{"natural-person-invoice.json", testsupport.ExampleNaturalPersonInvoice()},
	}
}

func summarized(t *testing.T, document model.Document) serialization.DocumentSummary {
	t.Helper()
	bytes, err := serializer.Serialize(document, at)
	if err != nil {
		t.Fatal(err)
	}
	summary, err := serializer.Summarize(bytes)
	if err != nil {
		t.Fatal(err)
	}
	return summary
}

func summarize(t *testing.T, json string) serialization.DocumentSummary {
	t.Helper()
	summary, err := serializer.Summarize([]byte(json))
	if err != nil {
		t.Fatal(err)
	}
	return summary
}

func assertSummaryMatchesModel(t *testing.T, name string, document model.Document) {
	t.Helper()
	summary := summarized(t, document)
	currency := ""
	if document.Kind().AllowsPayment() && !document.Payment().IsZero() {
		currency = document.Payment().Currency().Code()
	}

	if summary.DocType != document.Kind().Code() {
		t.Errorf("%s docType: got %q, want %q", name, summary.DocType, document.Kind().Code())
	}
	if summary.DocNumber != document.Header().Number() {
		t.Errorf("%s docNumber: got %q, want %q", name, summary.DocNumber, document.Header().Number())
	}
	if summary.DocDate != document.Header().Date() {
		t.Errorf("%s docDate: got %v, want %v", name, summary.DocDate, document.Header().Date())
	}
	if summary.SellerTin != document.Seller().Tin() {
		t.Errorf("%s sellerTin: got %q, want %q", name, summary.SellerTin, document.Seller().Tin())
	}
	if summary.BuyerName != document.Buyer().Name() {
		t.Errorf("%s buyerName: got %q, want %q", name, summary.BuyerName, document.Buyer().Name())
	}
	if summary.BuyerTin != document.Buyer().Tin() {
		t.Errorf("%s buyerTin: got %q, want %q", name, summary.BuyerTin, document.Buyer().Tin())
	}
	if summary.GrossAmount.Cmp(document.Totals().Gross) != 0 {
		t.Errorf("%s gross: got %v, want %v", name, summary.GrossAmount, document.Totals().Gross)
	}
	if summary.FinalAmount.Cmp(document.Totals().FinalAmount) != 0 {
		t.Errorf("%s final: got %v, want %v", name, summary.FinalAmount, document.Totals().FinalAmount)
	}
	if summary.Currency != currency {
		t.Errorf("%s currency: got %q, want %q", name, summary.Currency, currency)
	}
	if summary.RequestTimestamp != at {
		t.Errorf("%s requestTimestamp: got %v, want %v", name, summary.RequestTimestamp, at)
	}
}

func TestUjpJsonSerializerSummary_everyGoldenDocumentSummarizesToTheValuesTheModelHolds(t *testing.T) {
	documents := goldenDocuments()
	entries, err := os.ReadDir(goldenDir)
	if err != nil {
		t.Fatal(err)
	}
	var onDisk, covered []string
	for _, entry := range entries {
		onDisk = append(onDisk, entry.Name())
	}
	for _, golden := range documents {
		covered = append(covered, golden.name)
	}
	slices.Sort(onDisk)
	slices.Sort(covered)
	if !slices.Equal(onDisk, covered) {
		t.Fatalf("a golden this test does not cover: on disk %v, covered %v", onDisk, covered)
	}

	for _, golden := range documents {
		assertSummaryMatchesModel(t, golden.name, golden.document)
	}
}

func TestUjpJsonSerializerSummary_aStornoKeepsTheNegativeSignOfItsTotals(t *testing.T) {
	storno := testsupport.ExampleInvoiceStorno()
	summary := summarized(t, storno)

	if summary.GrossAmount.Sign() >= 0 {
		t.Errorf("gross is not negative: %v", summary.GrossAmount)
	}
	if summary.FinalAmount.Sign() >= 0 {
		t.Errorf("final is not negative: %v", summary.FinalAmount)
	}
	if summary.GrossAmount.Cmp(storno.Totals().Gross) != 0 {
		t.Errorf("gross: got %v, want %v", summary.GrossAmount, storno.Totals().Gross)
	}
}

func TestUjpJsonSerializerSummary_aCreditNoteHasNoPaymentGroupAndSoNoCurrency(t *testing.T) {
	summary := summarized(t, testsupport.ExampleCreditNote())

	if summary.DocType != "110" {
		t.Errorf("docType: %q", summary.DocType)
	}
	if summary.Currency != "" {
		t.Errorf("currency: %q", summary.Currency)
	}
}

func TestUjpJsonSerializerSummary_anInvoiceWithAPaymentNamesItsCurrency(t *testing.T) {
	if got := summarized(t, testsupport.ExampleInvoice()).Currency; got != "MKD" {
		t.Errorf("currency: %q", got)
	}
	document := testsupport.Must(testsupport.Invoice().Payment(euros(t)).Line(testsupport.ConsultingHour("1")).Build())

	if got := summarized(t, document).Currency; got != "EUR" {
		t.Errorf("currency: %q", got)
	}
}

func TestUjpJsonSerializerSummary_anInvoiceWithoutPaymentHasNoCurrencyEitherSinceThePayloadSaysNone(t *testing.T) {
	document := testsupport.Must(testsupport.Invoice().Line(testsupport.ConsultingHour("1")).Build())

	if got := summarized(t, document).Currency; got != "" {
		t.Errorf("currency: %q", got)
	}
}

func TestUjpJsonSerializerSummary_aNaturalPersonInvoiceHasNoBuyerTinAndNoCurrency(t *testing.T) {
	document := testsupport.Must(model.NewDocumentBuilder(model.NaturalPersonInvoice).
		Header(testsupport.Header()).Seller(testsupport.Seller()).
		Buyer(testsupport.NaturalPersonBuyer()).
		Line(testsupport.ConsultingHour("2")).Build())

	summary := summarized(t, document)

	if summary.DocType != "170" {
		t.Errorf("docType: %q", summary.DocType)
	}
	if summary.BuyerName != "Ana Petrovska" {
		t.Errorf("buyerName: %q", summary.BuyerName)
	}
	if summary.BuyerTin != "" {
		t.Errorf("buyerTin: %q", summary.BuyerTin)
	}
	if summary.Currency != "" {
		t.Errorf("currency: %q", summary.Currency)
	}
	if summary.SellerTin != testsupport.Seller().Tin() {
		t.Errorf("sellerTin: %q", summary.SellerTin)
	}
	if summary.DocDate != testsupport.Date {
		t.Errorf("docDate: %v", summary.DocDate)
	}
	if summary.GrossAmount.Cmp(document.Totals().Gross) != 0 {
		t.Errorf("gross: got %v, want %v", summary.GrossAmount, document.Totals().Gross)
	}
}

func TestUjpJsonSerializerSummary_theSummaryReadsTheBytesAndNotAnyDocument(t *testing.T) {
	bytes, err := serializer.Serialize(testsupport.ExampleInvoice(), at)
	if err != nil {
		t.Fatal(err)
	}
	original := string(bytes)
	edited := strings.Replace(original, "\"docGrossAmount\":500,", "\"docGrossAmount\":3000,", 1)

	if edited == original {
		t.Fatal("the edit changed nothing")
	}
	sameNumber(t, "gross", summarize(t, edited).GrossAmount, "3000")
}

func TestUjpJsonSerializerSummary_aMemberTheMinimalEnvelopeLacksReadsAsAbsent(t *testing.T) {
	summary := summarize(t,
		"{\"requestTimestamp\":\"2026-01-05T12:00:00\",\"document\":{\"header\":{\"docType\":\"100\"}}}")

	want := serialization.DocumentSummary{DocType: "100", RequestTimestamp: civil.MustParseDateTime("2026-01-05T12:00:00")}
	if summary != want {
		t.Errorf("got %+v, want %+v", summary, want)
	}
}

func TestUjpJsonSerializerSummary_aJsonNullReadsAsAnAbsentMember(t *testing.T) {
	summary := summarize(t, documentWith("\"header\":{\"docType\":\"100\",\"docDate\":null},"+
		"\"seller\":null,\"docPayment\":null,\"docTotals\":{\"docGrossAmount\":null}"))

	if !summary.DocDate.IsZero() {
		t.Errorf("docDate: %v", summary.DocDate)
	}
	if summary.SellerTin != "" {
		t.Errorf("sellerTin: %q", summary.SellerTin)
	}
	if summary.Currency != "" {
		t.Errorf("currency: %q", summary.Currency)
	}
	if summary.GrossAmount.Defined() {
		t.Errorf("gross: %v", summary.GrossAmount)
	}
}

// ---- refusals ----

// assertRefused checks that Summarize refuses payload with an error that matches ErrInvalidArgument and names
// the part.
func assertRefused(t *testing.T, payload []byte, part string) {
	t.Helper()
	_, err := serializer.Summarize(payload)
	if err == nil {
		t.Errorf("%q was not refused", payload)
		return
	}
	if !errors.Is(err, efaktura.ErrInvalidArgument) {
		t.Errorf("%q: %v is not ErrInvalidArgument", payload, err)
	}
	if !strings.Contains(err.Error(), part) {
		t.Errorf("%q: %q does not name %q", payload, err.Error(), part)
	}
}

func assertRefusedJSON(t *testing.T, json, part string) {
	t.Helper()
	assertRefused(t, []byte(json), part)
}

func TestUjpJsonSerializerSummary_bytesThatAreNotJsonAreRefused(t *testing.T) {
	assertRefusedJSON(t, "this is not json", "not JSON")
	assertRefusedJSON(t, "{\"requestTimestamp\":", "not JSON")
	assertRefusedJSON(t, "", "not JSON")
}

func TestUjpJsonSerializerSummary_bytesThatAreNotUtf8AreRefused(t *testing.T) {
	assertRefused(t, []byte{'{', 0xff, '}'}, "UTF-8")
}

func TestUjpJsonSerializerSummary_aTopLevelThatIsNotAnObjectIsRefused(t *testing.T) {
	assertRefusedJSON(t, "[]", "not a JSON object")
	assertRefusedJSON(t, "\"text\"", "not a JSON object")
}

func TestUjpJsonSerializerSummary_aMissingOrMalformedRequestTimestampIsRefused(t *testing.T) {
	assertRefusedJSON(t, "{\"document\":{\"header\":{\"docType\":\"100\"}}}", "requestTimestamp")
	assertRefusedJSON(t, "{\"requestTimestamp\":5,\"document\":{\"header\":{\"docType\":\"100\"}}}", "requestTimestamp")
	assertRefusedJSON(t, "{\"requestTimestamp\":\"yesterday\",\"document\":{\"header\":{\"docType\":\"100\"}}}",
		"requestTimestamp")
}

func TestUjpJsonSerializerSummary_aMissingDocumentIsRefused(t *testing.T) {
	assertRefusedJSON(t, "{\"requestTimestamp\":\"2026-01-05T12:00:00\"}", "'document'")
	assertRefusedJSON(t, "{\"requestTimestamp\":\"2026-01-05T12:00:00\",\"document\":[]}", "'document'")
}

func TestUjpJsonSerializerSummary_aMissingDocTypeIsRefused(t *testing.T) {
	assertRefusedJSON(t, documentWith(""), "document.header.docType")
	assertRefusedJSON(t, documentWith("\"header\":{\"docNumber\":\"1\"}"), "document.header.docType")
	assertRefusedJSON(t, documentWith("\"header\":{\"docType\":null}"), "document.header.docType")
}

func TestUjpJsonSerializerSummary_aMemberOfTheWrongTypeIsRefusedByName(t *testing.T) {
	assertRefusedJSON(t, documentWith("\"header\":{\"docType\":100}"), "document.header.docType")
	assertRefusedJSON(t, documentWith("\"header\":[]"), "document.header")
	assertRefusedJSON(t, documentWith("\"header\":{\"docType\":\"100\",\"docDate\":\"soon\"}"),
		"document.header.docDate")
	assertRefusedJSON(t, documentWith("\"header\":{\"docType\":\"100\"},\"docTotals\":{\"docFinalAmount\":\"12\"}"),
		"document.docTotals.docFinalAmount")
	assertRefusedJSON(t, documentWith("\"header\":{\"docType\":\"100\"},\"buyer\":{\"buyerTin\":4057098765432}"),
		"document.buyer.buyerTin")
}

func TestUjpJsonSerializerSummary_aRepeatedMemberNameIsRefusedSoThatNoAmountIsShownThatTheGatewayReadsDifferently(t *testing.T) {
	bytes, err := serializer.Serialize(testsupport.ExampleInvoice(), at)
	if err != nil {
		t.Fatal(err)
	}
	once := string(bytes)
	twice := strings.Replace(once, "\"docGrossAmount\":500,", "\"docGrossAmount\":500,\"docGrossAmount\":1,", 1)

	if twice == once {
		t.Fatal("the edit changed nothing")
	}
	assertRefusedJSON(t, twice, "docGrossAmount")
}

func TestUjpJsonSerializerSummary_aPayloadNestedBeyondTheStackIsRefusedAndDoesNotCrash(t *testing.T) {
	// Both parsers refuse beyond jsontree.MaxDepth and say the same.
	deep := strings.Repeat("[", 2*jsontree.MaxDepth)

	assertRefusedJSON(t, deep, "nested too deeply")
}

func TestUjpJsonSerializerSummary_aNilPayloadIsRefused(t *testing.T) {
	// Java: NullPointerException.
	_, err := serializer.Summarize(nil)
	if !errors.Is(err, efaktura.ErrInvalidArgument) {
		t.Errorf("Summarize(nil): %v", err)
	}
}

// writeOnly is a Serializer that writes and cannot read its output back.
type writeOnly struct{}

func (writeOnly) Serialize(model.Document, civil.DateTime) ([]byte, error) { return []byte{}, nil }

func (writeOnly) ContentType() string { return "text/plain" }

func TestUjpJsonSerializerSummary_theDefaultOfTheInterfaceCannotReadItsOutputBack(t *testing.T) {
	// Java's default Serializer.summarize throws UnsupportedOperationException; in Go a serializer that cannot
	// read its output back does not implement serialization.Summarizer (transport refuses it with
	// efaktura.ErrUnsupported).
	var plain serialization.Serializer = writeOnly{}
	if _, summarizer := plain.(serialization.Summarizer); summarizer {
		t.Error("a write-only serializer satisfies Summarizer")
	}
	var ujp serialization.Serializer = serializer
	if _, summarizer := ujp.(serialization.Summarizer); !summarizer {
		t.Error("UjpJSONSerializer does not satisfy Summarizer")
	}
}

// ---- Go-specific ----

func TestGo_aSummaryFieldIsAbsentAsTheZeroValue(t *testing.T) {
	summary := summarize(t, documentWith("\"header\":{\"docType\":\"100\"}"))

	if summary.DocNumber != "" || !summary.DocDate.IsZero() || summary.SellerTin != "" || summary.BuyerName != "" ||
		summary.BuyerTin != "" || summary.GrossAmount.Defined() || summary.FinalAmount.Defined() ||
		summary.Currency != "" {
		t.Errorf("absent members read as %+v", summary)
	}
	if summary.GrossAmount != (decimal.Decimal{}) {
		t.Errorf("gross: %v", summary.GrossAmount)
	}
}

func TestGo_aFullEnvelopeReadsEveryMember(t *testing.T) {
	summary := summarize(t, documentWith("\"header\":{\"docType\":\"110\",\"docNumber\":\"N-1\",\"docDate\":\"2026-01-04\"},"+
		"\"seller\":{\"sellerTin\":\"S\"},\"buyer\":{\"buyerName\":\"B\",\"buyerTin\":\"T\"},"+
		"\"docPayment\":{\"docCurrency\":\"EUR\"},"+
		"\"docTotals\":{\"docGrossAmount\":1.50,\"docFinalAmount\":-2}"))

	want := serialization.DocumentSummary{DocType: "110", DocNumber: "N-1", DocDate: civil.DateOf(2026, 1, 4),
		SellerTin: "S", BuyerName: "B", BuyerTin: "T", GrossAmount: decimal.MustParse("1.50"),
		FinalAmount: decimal.MustParse("-2"), Currency: "EUR",
		RequestTimestamp: civil.MustParseDateTime("2026-01-05T12:00:00")}
	if summary != want {
		t.Errorf("got %+v, want %+v", summary, want)
	}
}

func TestGo_aTimestampWithFractionOrWithoutSecondsIsRefused(t *testing.T) {
	// The envelope is read in exactly the pattern it is written in.
	for _, timestamp := range []string{"2026-01-05T12:00", "2026-01-05T12:00:00.5", "2026-01-05 12:00:00"} {
		assertRefusedJSON(t, "{\"requestTimestamp\":\""+timestamp+"\",\"document\":{\"header\":{\"docType\":\"100\"}}}",
			"requestTimestamp")
	}
}

func TestGo_aMalformedErrorPathKeepsTheFirstRefusal(t *testing.T) {
	// Two wrong members: the first one read is the one named.
	assertRefusedJSON(t, documentWith("\"header\":{\"docType\":\"100\"},\"seller\":{\"sellerTin\":1},"+
		"\"buyer\":{\"buyerName\":2}"), "document.seller.sellerTin")
}

func documentWith(members string) string {
	return "{\"requestTimestamp\":\"2026-01-05T12:00:00\",\"document\":{" + members + "}}"
}
