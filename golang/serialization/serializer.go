// Package serialization turns a model.Document into the bytes a gateway expects on the wire. It depends on model
// alone.
package serialization

import (
	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/model"
)

// Serializer renders a Document as wire bytes.
//
// One implementation ships with this library: UjpJSONSerializer, the shape UJP's type pages and worked examples
// describe. An entirely different wire format, such as UBL 2.1, would be a new implementation of this
// interface, which signing and transport depend on without knowing the JSON underneath.
type Serializer interface {
	// Serialize renders document in this serializer's format. requestTimestamp is the request's timestamp,
	// Skopje local time; the gateway refuses one more than five minutes from its own clock, so the transport
	// sources it from the gateway's server-time service.
	Serialize(document model.Document, requestTimestamp civil.DateTime) ([]byte, error)

	// ContentType is the MIME content type of Serialize's output.
	ContentType() string
}

// Summarizer is a Serializer that can read back what it wrote: the facts about the document that a person
// checks before signing the bytes, taken from the bytes themselves. A signer on another machine uses it to show
// what it is about to sign without knowing this serializer's wire names.
//
// It is a separate interface where Java has a default method that refuses: a serializer that cannot read its
// own output back simply does not implement it, and transport refuses with efaktura.ErrUnsupported.
type Summarizer interface {
	// Summarize reads payload, refusing with efaktura.ErrInvalidArgument when it is not something this
	// serializer writes.
	Summarize(payload []byte) (DocumentSummary, error)
}

// DocumentSummary is what a payload written by Serialize says about its document, read back from the bytes and
// not from the Document that produced them: the few facts a person checks before signing. For UjpJSONSerializer
// each member is read from the wire name it writes:
//
//   - DocType: header.docType, the document kind's code ("100", "170", ...);
//   - DocNumber: header.docNumber;
//   - DocDate: header.docDate;
//   - SellerTin: seller.sellerTin;
//   - BuyerName: buyer.buyerName;
//   - BuyerTin: buyer.buyerTin, absent for a natural-person buyer (a 170 writes no TIN), and for a foreign buyer,
//     who has a foreign TIN and no TIN;
//   - GrossAmount: docTotals.docGrossAmount;
//   - FinalAmount: docTotals.docFinalAmount;
//   - Currency: docPayment.docCurrency, an ISO 4217 code;
//   - RequestTimestamp: the envelope's requestTimestamp, Skopje local time.
//
// A member the payload does not carry is absent ("", a zero date, an undefined decimal), except DocType and
// RequestTimestamp, which every payload this library writes carries and which a payload without them is refused
// for. In particular Currency is "" when the document has no payment group (110, 120, 170, or a payment left
// out): the model reads that as MKD, but the payload does not say so, and a reader is not to invent it.
//
// The amounts keep the payload's sign: a storno's totals are negative because its quantities are.
type DocumentSummary struct {
	DocType          string
	DocNumber        string
	DocDate          civil.Date
	SellerTin        string
	BuyerName        string
	BuyerTin         string
	GrossAmount      decimal.Decimal
	FinalAmount      decimal.Decimal
	Currency         string
	RequestTimestamp civil.DateTime
}
