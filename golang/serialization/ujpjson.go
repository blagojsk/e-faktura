package serialization

import (
	"unicode/utf8"

	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/internal/jsontree"
	"github.com/blagojsk/e-faktura/golang/internal/refusal"
	"github.com/blagojsk/e-faktura/golang/model"
)

// UjpJSONSerializer renders a Document as the JSON UJP's type pages and worked examples (UJP's primer of
// 21.10.2026) describe: the envelope {requestTimestamp, document} with voidReason or correctionReason beside
// document, and inside it header, docReferences, seller, buyer, docPayment, docItems, docTotals, vatTotals and
// docAttributes. Wire names are the ones in the tables; the model beneath names none of them. Its output is
// byte for byte the Java UjpJsonSerializer's, which the shared golden files pin.
//
// What is written, and what is deliberately not:
//
//   - The envelope is written for every kind. The 21.10 examples show the bare body on 110, 120, 130 and the
//     ordinary 100s, a document with its reason and no timestamp on a storno and a correction, and the full
//     envelope on 310 alone; the signed payload nests under document and carries the timestamp
//     (specification-status).
//   - An absent scalar or object is null and an empty list is [], as every example writes them. This stays
//     provisional: it is the examples' habit, not a published rule, and the gateway's tolerance for omission is
//     unstated.
//   - A group the kind's table does not list is left out whole: docPayment on 110, 120 and 170, vatTotals on
//     170, docAttributes and line attributes on all but 100. A 170's buyer is written with the three members its
//     table lists. An optional member no example carries (subsidiary, base price) is left out when absent rather
//     than written as null, and so is a line's attributes when it has none: the 21.10 examples carry the member
//     on the one line that has attributes and on no other, while docAttributes is [] on every 100. The reason
//     object that does not apply is left out too.
//   - Nothing undocumented is written: not source, not a trailing requestTimestamp, not sellerEinvoiceUser or
//     buyerEinvoiceUser, not sellerEntityType or buyerEntityType, not docGlobalDiscountAmount,
//     docItemUnitItemDiscountAmount or docItemHs. They appear in some examples and in no table.
//   - docCurrencyDate and docCurrencyExchRate follow the kind: removed from 100 on 15.10 (the 21.10 examples of
//     100 no longer print them), absent where there is no payment group, listed on 130 and 310. docCurrencyCode
//     is written beside docCurrency on every kind, as the tables list it, though the 21.10 examples of 100 print
//     docCurrency alone.
//
// Every number is written as a JSON number without trailing zeros: 100, 3417.1, 4.7619, -95.2381. That is how
// every example prints its figures, including the five amounts that became Decimal 15.2 on 19.10.2026: an MKD
// sum prints 668, not 668.00, and the changelog's ",00" is a display convention the examples do not carry.
//
// Member order within each object is fixed. The examples disagree among themselves (the docStorno member comes
// first in some and last in others); this order follows the tables' UJP codes, with the groups in the order of
// the envelope above.
//
// ProvisionalSpec: the schema is unpublished (specification-status). Open: null for an absent scalar and [] for
// an empty list rather than omission; the envelope, which the 21.10 examples write bare or without a timestamp
// on every kind but 310; the single reason object, where the 310 example writes both as null; leaving out every
// member no table documents; and which optional members are written when absent, among them a line's empty
// attributes.
type UjpJSONSerializer struct{}

// NewUjpJSONSerializer returns the serializer; it holds no state.
func NewUjpJSONSerializer() UjpJSONSerializer {
	return UjpJSONSerializer{}
}

// Serialize renders document; it refuses only the zero Document.
func (UjpJSONSerializer) Serialize(document model.Document, requestTimestamp civil.DateTime) ([]byte, error) {
	if document.IsZero() {
		return nil, refusal.Argument("document must not be nil")
	}
	return []byte(jsontree.Write(envelope(document, requestTimestamp))), nil
}

// ContentType is application/json.
func (UjpJSONSerializer) ContentType() string {
	return "application/json"
}

// Summarize reads the envelope this serializer writes and nothing else: a top-level object with a
// requestTimestamp string and a document object, whose header.docType is present. Every other member the summary
// wants is optional and reads as absent when it is absent or JSON null; one that is there with the wrong JSON
// type is refused, as is a member name the object repeats, since a reader and a gateway that disagree on which
// of two values wins would be shown one amount and sent another. Every refusal matches
// efaktura.ErrInvalidArgument.
//
// It reads the names this serializer writes, so it inherits their status: nothing here is a claim about UJP's
// schema.
func (UjpJSONSerializer) Summarize(payload []byte) (DocumentSummary, error) {
	if payload == nil {
		return DocumentSummary{}, refusal.Argument("payload must not be nil")
	}
	r := &reader{}
	root, err := parsePayload(payload)
	if err != nil {
		return DocumentSummary{}, err
	}
	envelope, ok := root.(*jsontree.Object)
	if !ok {
		return DocumentSummary{}, refused("the top level is not a JSON object")
	}
	timestampText, hasTimestamp := r.string(envelope, "", "requestTimestamp")
	if r.err != nil {
		return DocumentSummary{}, r.err
	}
	if !hasTimestamp {
		return DocumentSummary{}, refused("'requestTimestamp' is missing")
	}
	requestTimestamp, err := parseTimestamp(timestampText)
	if err != nil {
		return DocumentSummary{}, refused("'requestTimestamp' is not a timestamp of the form yyyy-MM-ddTHH:mm:ss: " +
			timestampText)
	}
	document := r.object(envelope, "", "document")
	if r.err != nil {
		return DocumentSummary{}, r.err
	}
	if document == nil {
		return DocumentSummary{}, refused("'document' is missing")
	}
	header := r.object(document, "document", "header")
	docType, hasDocType := r.string(header, "document.header", "docType")
	if r.err != nil {
		return DocumentSummary{}, r.err
	}
	if !hasDocType {
		return DocumentSummary{}, refused("'document.header.docType' is missing")
	}
	seller := r.object(document, "document", "seller")
	buyer := r.object(document, "document", "buyer")
	totals := r.object(document, "document", "docTotals")
	payment := r.object(document, "document", "docPayment")
	summary := DocumentSummary{DocType: docType, RequestTimestamp: requestTimestamp}
	summary.DocNumber, _ = r.string(header, "document.header", "docNumber")
	if dateText, ok := r.string(header, "document.header", "docDate"); ok && r.err == nil {
		date, err := civil.ParseDate(dateText)
		if err != nil {
			return DocumentSummary{}, refused("'document.header.docDate' is not a date of the form yyyy-MM-dd: " +
				dateText)
		}
		summary.DocDate = date
	}
	summary.SellerTin, _ = r.string(seller, "document.seller", "sellerTin")
	summary.BuyerName, _ = r.string(buyer, "document.buyer", "buyerName")
	summary.BuyerTin, _ = r.string(buyer, "document.buyer", "buyerTin")
	summary.GrossAmount = r.number(totals, "document.docTotals", "docGrossAmount")
	summary.FinalAmount = r.number(totals, "document.docTotals", "docFinalAmount")
	summary.Currency, _ = r.string(payment, "document.docPayment", "docCurrency")
	if r.err != nil {
		return DocumentSummary{}, r.err
	}
	return summary, nil
}

func parsePayload(payload []byte) (jsontree.Value, error) {
	if !utf8.Valid(payload) {
		return nil, refused("the bytes are not UTF-8")
	}
	value, err := jsontree.ParseStrict(string(payload))
	if err != nil {
		if jsonErr, ok := err.(*jsontree.Error); ok && jsonErr.TooDeep {
			// Java's parser refuses at the same depth and says the same.
			return nil, refusal.ArgumentCause(err, "Not a payload this serializer wrote: nested too deeply to read")
		}
		return nil, refusal.ArgumentCause(err, "Not a payload this serializer wrote: not JSON (%s)", err)
	}
	return value, nil
}

func refused(reason string) error {
	return refusal.Argument("Not a payload this serializer wrote: %s", reason)
}

func qualified(parent, name string) string {
	if parent == "" {
		return name
	}
	return parent + "." + name
}

// reader reads optional members and keeps the first refusal.
type reader struct {
	err error
}

// member is the member's value, or nil for an absent member, a JSON null, or a nil parent.
func member(parent *jsontree.Object, name string) jsontree.Value {
	if parent == nil {
		return nil
	}
	value, ok := parent.Get(name)
	if !ok {
		return nil
	}
	if _, null := value.(jsontree.Null); null {
		return nil
	}
	return value
}

func (r *reader) object(parent *jsontree.Object, parentPath, name string) *jsontree.Object {
	value := member(parent, name)
	if value == nil || r.err != nil {
		return nil
	}
	object, ok := value.(*jsontree.Object)
	if !ok {
		r.err = refused("'" + qualified(parentPath, name) + "' is not a JSON object")
		return nil
	}
	return object
}

func (r *reader) string(parent *jsontree.Object, parentPath, name string) (string, bool) {
	value := member(parent, name)
	if value == nil || r.err != nil {
		return "", false
	}
	s, ok := value.(jsontree.String)
	if !ok {
		r.err = refused("'" + qualified(parentPath, name) + "' is not a JSON string")
		return "", false
	}
	return string(s), true
}

func (r *reader) number(parent *jsontree.Object, parentPath, name string) decimal.Decimal {
	value := member(parent, name)
	if value == nil || r.err != nil {
		return decimal.Decimal{}
	}
	n, ok := value.(jsontree.Number)
	if !ok {
		r.err = refused("'" + qualified(parentPath, name) + "' is not a JSON number")
		return decimal.Decimal{}
	}
	return n.Value
}

// parseTimestamp reads yyyy-MM-ddTHH:mm:ss exactly, the pattern the envelope writes.
func parseTimestamp(text string) (civil.DateTime, error) {
	if len(text) != len("2006-01-02T15:04:05") {
		return civil.DateTime{}, civil.ErrSyntax
	}
	return civil.ParseDateTime(text)
}

func envelope(document model.Document, requestTimestamp civil.DateTime) *jsontree.Object {
	e := jsontree.NewObject().
		Put("requestTimestamp", jsontree.String(requestTimestamp.Format())).
		Put("document", body(document))
	switch mode := document.Mode().(type) {
	case model.Storno:
		e.Put("voidReason", jsontree.NewObject().
			Put("voidCode", str(mode.Reason().Code())).
			Put("voidReason", str(mode.Reason().Name())).
			Put("voidComment", str(mode.Comment())))
	case model.Correction:
		e.Put("correctionReason", jsontree.NewObject().
			Put("correctionReasonCode", str(mode.Reason().Code())).
			Put("correctionReason", str(mode.Reason().Name())).
			Put("correctionReasonComment", str(mode.Comment())))
	}
	return e
}

func body(document model.Document) *jsontree.Object {
	b := jsontree.NewObject().
		Put("header", header(document)).
		Put("docReferences", array(document.References(), reference))
	b.Put("seller", party("seller", document.Seller()))
	if document.Kind().BillsNaturalPerson() {
		b.Put("buyer", naturalPersonBuyer(document.Buyer()))
	} else {
		b.Put("buyer", party("buyer", document.Buyer()))
	}
	if document.Kind().AllowsPayment() {
		if document.Payment().IsZero() {
			b.Put("docPayment", nil)
		} else {
			b.Put("docPayment", payment(document, document.Payment()))
		}
	}
	b.Put("docItems", items(document)).
		Put("docTotals", totals(document.Totals(), document.Advance()))
	if document.Kind().ListsVatTotals() {
		b.Put("vatTotals", array(document.VatTotals(), vatTotal))
	}
	if document.Kind().AllowsAttributes() {
		b.Put("docAttributes", array(document.Attributes(), attribute))
	}
	return b
}

// header writes UJP01.
//
// ProvisionalSpec: docAlt is Boolean in the changelog of 14.09, Integer(4) in the type pages of 08.10, false in
// every 21.10 example of 100 and absent from the rest; written as a JSON boolean. docIndicator is written for
// every kind though only 100 lists it, as the 110, 120, 130 and 310 examples do.
func header(document model.Document) *jsontree.Object {
	h := document.Header()
	indicator := jsontree.Value(jsontree.Null{})
	if h.Indicator() != 0 {
		indicator = jsontree.String(h.Indicator().String())
	}
	return jsontree.NewObject().
		Put("docStorno", integer(storno(document.Mode()))).
		Put("docType", jsontree.String(document.Kind().Code())).
		Put("docAlt", jsontree.Bool(h.AlternativeMode())).
		Put("docTypeName", jsontree.String(document.Kind().UjpName())).
		Put("docDate", date(h.Date())).
		Put("docDeliveryDate", date(h.DeliveryDate())).
		Put("docDelivery", str(h.Delivery())).
		Put("docTurnoverDate", date(h.TurnoverDate())).
		Put("docPeriodStartDate", date(h.PeriodStart())).
		Put("docPeriodEndDate", date(h.PeriodEnd())).
		Put("docNumber", str(h.Number())).
		Put("docId", str(h.ID())).
		Put("docNotes", str(h.Notes())).
		Put("docIndicator", indicator).
		Put("docHeader", str(h.HeaderText())).
		Put("docFooter", str(h.FooterText()))
}

func reference(r model.Reference) *jsontree.Object {
	return jsontree.NewObject().
		Put("docTypeRef", str(r.Type().Code())).
		Put("docNameRef", str(r.Type().Name())).
		Put("docDateRef", date(r.Date())).
		Put("docNumberRef", str(r.Number()))
}

func party(side string, p model.Party) *jsontree.Object {
	o := jsontree.NewObject().
		Put(side+"CCode", str(p.Country().Code())).
		Put(side+"CName", str(p.Country().Name())).
		Put(side+"Tin", str(p.Tin())).
		Put(side+"ForeignTin", str(p.ForeignTin())).
		Put(side+"VatNumber", str(p.VatNumber())).
		Put(side+"Name", str(p.Name())).
		Put(side+"Address", address(p.Address()))
	if s := p.Subsidiary(); !s.IsZero() {
		o.Put(side+"SubsidiaryCode", str(s.Code())).
			Put(side+"SubsidiaryName", str(s.Name())).
			Put(side+"SubsidiaryAddress", str(s.Address()))
	}
	return o.Put(side+"Contact", str(p.Contact())).
		Put(side+"Email", str(p.Email()))
}

// naturalPersonBuyer writes the 170 buyer group.
//
// ProvisionalSpec: the 170 buyer group is written from its table alone (UJP05-06, UJP05-07, UJP05-12): no 170
// example exists to show whether the business-buyer members are left out or written as null.
func naturalPersonBuyer(buyer model.Party) *jsontree.Object {
	return jsontree.NewObject().
		Put("buyerName", str(buyer.Name())).
		Put("buyerAddress", address(buyer.Address())).
		Put("buyerEmail", str(buyer.Email()))
}

func address(a model.Address) jsontree.Value {
	if a.IsZero() {
		// Unreachable for a document the model accepted, which always has an address; Java would throw here.
		return jsontree.Null{}
	}
	return jsontree.NewObject().
		Put("streetAddress", str(a.Street())).
		Put("streetNumber", str(a.Number())).
		Put("postalCode", str(a.PostalCode())).
		Put("city", str(a.City()))
}

func payment(document model.Document, p model.Payment) *jsontree.Object {
	typeCode, typeDesc := jsontree.Value(jsontree.Null{}), jsontree.Value(jsontree.Null{})
	if !p.Type().IsZero() {
		typeCode, typeDesc = jsontree.String(p.Type().Code()), jsontree.String(p.Type().Description())
	}
	dueDays := jsontree.Value(jsontree.Null{})
	if days, ok := p.DueDays(); ok {
		dueDays = integer(days)
	}
	o := jsontree.NewObject().
		Put("docPaymentTypeCode", typeCode).
		Put("docPaymentTypeDesc", typeDesc).
		Put("docPaymentTypeDueDays", dueDays).
		Put("docPaymentTypeDueDate", date(p.DueDate())).
		Put("docPaymentTerms", str(p.Terms())).
		Put("docPaymentNote", str(p.Note())).
		Put("docPaymentInterest", str(p.Interest())).
		Put("docPaymentDiscount", str(p.Discount())).
		Put("docCurrency", jsontree.String(p.Currency().Code())).
		Put("docCurrencyCode", jsontree.String(p.Currency().Code()))
	if document.Kind().ListsCurrencyRate() {
		appendCurrencyRate(o, document, p)
	}
	return o
}

// appendCurrencyRate writes the document's own date and a rate of 1 beside MKD, as every 130 and 310 example
// does. The model holds no exchange rate, so a payment in another currency writes null for both, which the
// tables mark optional (UJP10-10 is О on 310 and ОП on 130, UJP10-11 is О on both).
//
// ProvisionalSpec: the date and rate beside MKD are what the 130 and 310 examples print; no table says how they
// are filled, and the model has no exchange rate for another currency.
func appendCurrencyRate(o *jsontree.Object, document model.Document, p model.Payment) {
	if p.Currency() == model.MKD {
		o.Put("docCurrencyDate", date(document.Header().Date())).
			Put("docCurrencyExchRate", integer(1))
		return
	}
	o.Put("docCurrencyDate", nil).Put("docCurrencyExchRate", nil)
}

func items(document model.Document) jsontree.Array {
	lines := document.EffectiveLines()
	out := make(jsontree.Array, len(lines))
	for i, line := range lines {
		out[i] = item(document, i+1, line)
	}
	return out
}

// item writes one UJP07 line.
//
// ProvisionalSpec: docItemTotalOriginalPriceWoVat is in every example and in the 310 table (UJP07-15), but not
// in the 100, 110, 120 or 130 tables.
func item(document model.Document, lineNumber int, line model.Line) *jsontree.Object {
	domestic := jsontree.Value(jsontree.Null{})
	if line.DomesticProduct() {
		domestic = jsontree.String("MP")
	}
	o := jsontree.NewObject().
		Put("docItemLineNo", integer(lineNumber)).
		Put("docItemSku", str(line.Sku())).
		Put("docItemSenderCode", str(line.SenderCode())).
		Put("docItemReceiverCode", str(line.ReceiverCode())).
		Put("docItemDesc", str(line.Description())).
		Put("docItemMUnit", str(line.Unit())).
		Put("docItemQty", number(line.Quantity())).
		Put("docItemUnitOriginalPriceWoVat", number(line.UnitPrice())).
		Put("docItemUnitDiscountAmount", number(line.UnitDiscount())).
		Put("docItemUnitPriceWoVat", number(line.UnitPriceAfterDiscount())).
		Put("docItemUnitVat", number(line.UnitVat())).
		Put("docItemVat", number(line.VatGroup().Percent())).
		Put("docItemVatGroup", jsontree.String(line.VatGroup().Code())).
		Put("docItemTotalOriginalPriceWoVat", number(line.TotalBeforeDiscount())).
		Put("docItemTotalPriceWoVat", number(line.Total())).
		Put("docItemTotalVat", number(line.TotalVat())).
		Put("docItemTotalPriceWVat", number(line.TotalWithVat())).
		Put("docItemTaxIndicator", jsontree.String(line.TaxIndicator().Code())).
		Put("docItemDomesticProduct", domestic)
	if bp := line.BasePrice(); !bp.IsZero() {
		o.Put("docItemBasePriceWoVat", number(bp.Base())).
			Put("docItemBasePriceWoVatAdd", number(bp.Add())).
			Put("docItemBasePriceWoVatDeduct", number(bp.Deduct())).
			Put("docItemBasePriceType", str(bp.Type()))
	}
	if attributes := line.Attributes(); document.Kind().AllowsAttributes() && len(attributes) > 0 {
		o.Put("attributes", array(attributes, attribute))
	}
	return o
}

// totals writes UJP08.
//
// ProvisionalSpec: the advance block is in every example and the increase and decrease in every 100 example, but
// only some tables list them (UJP08-06 to UJP08-09 are on the 100 and 170 tables alone); written for every kind.
func totals(t model.DocumentTotals, advance model.Advance) *jsontree.Object {
	advanceDate, advanceDesc := jsontree.Value(jsontree.Null{}), jsontree.Value(jsontree.Null{})
	if !advance.IsZero() {
		advanceDate, advanceDesc = date(advance.Date()), str(advance.Description())
	}
	return jsontree.NewObject().
		Put("docNetAmount", number(t.Net)).
		Put("docDiscountAmount", number(t.Discount)).
		Put("docNetAmountDisc", number(t.NetAfterDiscount)).
		Put("docVatAmount", number(t.Vat)).
		Put("docGrossAmount", number(t.Gross)).
		Put("docGrossAmountR", number(t.GrossRounded)).
		Put("docAvansDate", advanceDate).
		Put("docAvansDesc", advanceDesc).
		Put("docAvansAmount", number(t.AdvanceAmount)).
		Put("docAmountIncrease", number(t.Increase)).
		Put("docAmountDecrease", number(t.Decrease)).
		Put("docFinalAmount", number(t.FinalAmount))
}

// vatTotal writes one UJP09-01 entry.
//
// ProvisionalSpec: an absent note is null, as the 110, 130 and 310 examples write it; the 100 examples write an
// empty string.
func vatTotal(t model.VatTotal) *jsontree.Object {
	return jsontree.NewObject().
		Put("vatTaxIndicator", jsontree.String(t.Indicator.Code())).
		Put("vatTaxIndicatorNote", str(t.Indicator.Note())).
		Put("vatCode", jsontree.String(t.Group.Code())).
		Put("vatPercent", number(t.Group.Percent())).
		Put("vatTaxableAmount", number(t.Taxable)).
		Put("vatAmount", number(t.Vat)).
		Put("vatTotalAmount", number(t.Total))
}

func attribute(a model.Attribute) *jsontree.Object {
	return jsontree.NewObject().
		Put("name", str(a.Name())).
		Put("value", str(a.Value())).
		Put("type", jsontree.String(a.Type().String()))
}

func storno(mode model.Mode) int {
	switch mode.(type) {
	case model.Storno:
		return 1
	case model.Correction:
		return 2
	}
	return 0
}

func array[T any](items []T, element func(T) *jsontree.Object) jsontree.Array {
	out := make(jsontree.Array, len(items))
	for i, item := range items {
		out[i] = element(item)
	}
	return out
}

// str is a string, or null for the absent "".
func str(value string) jsontree.Value {
	if value == "" {
		return jsontree.Null{}
	}
	return jsontree.String(value)
}

func date(d civil.Date) jsontree.Value {
	if d.IsZero() {
		return jsontree.Null{}
	}
	return jsontree.String(d.String())
}

func integer(value int) jsontree.Value {
	return jsontree.Number{Value: decimal.FromInt(int64(value))}
}

// number is a number without trailing zeros, so 100.0000 is written 100 and 4.7619 stays 4.7619.
func number(value decimal.Decimal) jsontree.Value {
	if !value.Defined() {
		return jsontree.Null{}
	}
	return jsontree.Number{Value: value.StripTrailingZeros()}
}
