package transport

import (
	"fmt"
	"slices"
	"time"

	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/internal/jsontree"
	"github.com/blagojsk/e-faktura/golang/model"
)

// SubmissionResult is the gateway's answer to an accepted submission, as D1 „Праќање на документ" shows it:
// {euid, message, qr_link, status, e_invoice_user, timestamp}.
//
//   - Euid: the document's unique identifier, to be printed on it;
//   - QrLink: the verification link the document must show as a QR code (qr_link on the wire);
//   - Status: an integer, 200 in the example, with D1's gloss „Дали барањето било успешно"; it is not a document
//     status, which SubmissionStatus carries;
//   - EInvoiceUser: e_invoice_user, a boolean D1 does not explain;
//   - Timestamp: the time of receipt. D1's example is an ISO-8601 instant (2026-01-05T08:26:07.846Z); the sandbox
//     answered a local time without an offset (2026-10-27T23:49:39, 2026-10-27), which is read as Skopje time.
//
// Every member may be absent ("", nil, the zero time): a document the gateway has accepted must never be reported
// as failed because a member was absent or in a shape this library does not read. ResponseBody is the body
// exactly as received, and holds whatever the typed members did not.
type SubmissionResult struct {
	Euid         string
	Message      string
	QrLink       string
	Status       *int
	EInvoiceUser *bool
	Timestamp    time.Time
	ResponseBody string
}

// StatusReason is a reason the gateway attaches to a document's status: a void, a rejection or a correction.
// Code is from the reason catalogues the gateway serves (for example S-1, C01); Text is the reason's name and
// Comment the free text, which the gateway serves for a void and a correction and not for a rejection. Every
// member may be "".
type StatusReason struct {
	Code, Text, Comment string
}

// The ten codes of UJP's statuses page (efakturawiki.ujp.gov.mk, /status, updated-at 2026-10-15, retrieved
// 2026-10-19), named for convenience.
const (
	// StatusDraft is 00 Нацрт: created, not final, not sent to the recipient.
	StatusDraft = "00"
	// StatusSent is 01 Испратена (Нова): issued, signed, validated and stored.
	StatusSent = "01"
	// StatusAccepted is 03 Прифатена: accepted by the recipient.
	StatusAccepted = "03"
	// StatusAutoAccepted is 04 Автоматски прифатена: accepted automatically when the deadline passed.
	StatusAutoAccepted = "04"
	// StatusRejected is 05 Одбиена: rejected by the recipient, with a reason.
	StatusRejected = "05"
	// StatusVoided is 07 Сторнирана: cancelled by the issuer.
	StatusVoided = "07"
	// StatusCorrected is 09 Корегирана: corrected by the issuer.
	StatusCorrected = "09"
	// StatusRecorded is 10 Евидентирана: recorded; the recipient cannot accept or reject (a foreign company or a
	// natural person).
	StatusRecorded = "10"
	// StatusStorno is 12 Сторно: a storno document, sent to cancel an issued one.
	StatusStorno = "12"
	// StatusCorrective is 13 Корективна: a corrective document, sent to replace a wrong one.
	StatusCorrective = "13"
)

var knownStatuses = []string{StatusDraft, StatusSent, StatusAccepted, StatusAutoAccepted, StatusRejected,
	StatusVoided, StatusCorrected, StatusRecorded, StatusStorno, StatusCorrective}

// SubmissionStatus is a submitted document's current status: the docStatus of the answer to POST
// /documents/sales-invoice/current-status (the API description's InvoiceStatus, and D1 „Тековен статус на
// излезна фактура").
//
// The status is the pair the gateway served, Code and Name, and never a closed enum: the vocabulary is a code
// list the gateway serves and grows (statuses 12 and 13 were added on 11.09.2026), so a code this library has not
// met passes through unchanged. IsKnown says whether a code is one of the ten named constants. Name is the name
// as served, in Macedonian.
//
// The amounts are as the gateway served them: docNetAmount, docVatAmount, docGrossAmountR (rounded gross),
// docAvansAmount (advance) and docFinalAmount. Every member may be absent: a member that is missing, or of
// another type, or a date that does not parse, reads as absent rather than failing the poll. ResponseBody is the
// body exactly as received.
type SubmissionStatus struct {
	Code, Name, Euid, DocNumber, DocType, DocTypeName string
	DocDate, DocDeliveryDate                          civil.Date
	NetAmount, VatAmount, GrossAmountRounded          decimal.Decimal
	AdvanceAmount, FinalAmount                        decimal.Decimal
	SellerTin, BuyerTin, SenderTin, ReceiverTin       string
	Comment, CancelComment                            string
	VoidReason, RejectReason, CorrectionReason        *StatusReason
	ResponseBody                                      string
}

// IsKnown reports whether Code is one of the ten codes of the statuses page.
func (s SubmissionStatus) IsKnown() bool {
	return slices.Contains(knownStatuses, s.Code)
}

// Is reports whether the served code is expected, for example status.Is(transport.StatusAccepted).
func (s SubmissionStatus) Is(expected string) bool {
	return expected != "" && expected == s.Code
}

// StatusChange is one entry of a document's status history: the API description's DocumentStatusChange, of the
// response to POST /documents/sales-invoice/status. The old and new status are the served code and name; the
// reasons are as for SubmissionStatus. Every member may be absent.
type StatusChange struct {
	Euid                         string
	OldStatusCode, OldStatusName string
	NewStatusCode, NewStatusName string
	Timestamp                    civil.DateTime
	Comment, CancelComment       string
	VoidReason, RejectReason     *StatusReason
}

// ErrorStatus is the errorStatus member of an einvoice_api response: ErrorStatusBean in openapi-2026-10-20.md
// (the gateway's published API description, fetched 2026-10-20), carried by every response as
// GenericAPIResponse{success, createdDate, errorStatus}.
//
// All three members are kept as served. ErrorCode is a string, not a UjpErrorCode: the description's enum lists
// 72 codes, 17 of which D5 does not list under eInvoiceApi, and a code the catalogue does not know must survive
// the round trip rather than be refused. Resolve it with LookupErrorCode. ErrorPropertyMap maps a property name to
// its messages, and is never nil; Properties lists its keys in the order served.
//
// The JSON Receiver's own error body is not described by any obtained document; this type makes no claim about
// it.
type ErrorStatus struct {
	ErrorCode        string
	ErrorMessage     string
	ErrorPropertyMap map[string][]string
	Properties       []string
}

// ErrorStatusFromResponseBody reads the error of a response body, and false if the body is not a JSON object or
// carries neither shape. Two shapes are read, because the API description itself declares both: the errorStatus
// member of a GenericAPIResponse (the shape its examples show on every operation), and a bare ErrorStatusBean at
// the top level, which current-status declares for its 400 and 500 responses. A body that is not JSON, or whose
// errorStatus is not the documented shape, reads as false rather than an error: this is for enriching a failure
// that is already being reported.
func ErrorStatusFromResponseBody(body string) (ErrorStatus, bool) {
	value, err := jsontree.Parse(body)
	if err != nil {
		return ErrorStatus{}, false
	}
	response, ok := value.(*jsontree.Object)
	if !ok {
		return ErrorStatus{}, false
	}
	if status, ok := memberOf(response, "errorStatus").(*jsontree.Object); ok {
		return errorStatusFromJSON(status)
	}
	if _, ok := memberOf(response, "errorCode").(jsontree.String); ok {
		return errorStatusFromJSON(response)
	}
	return ErrorStatus{}, false
}

func memberOf(o *jsontree.Object, key string) jsontree.Value {
	v, _ := o.Get(key)
	return v
}

func errorStatusFromJSON(status *jsontree.Object) (ErrorStatus, bool) {
	code, _, err := status.GetOptionalString("errorCode")
	if err != nil {
		return ErrorStatus{}, false
	}
	message, _, err := status.GetOptionalString("errorMessage")
	if err != nil {
		return ErrorStatus{}, false
	}
	result := ErrorStatus{ErrorCode: code, ErrorMessage: message, ErrorPropertyMap: map[string][]string{}}
	if properties, ok := memberOf(status, "errorPropertyMap").(*jsontree.Object); ok {
		for _, property := range properties.Keys() {
			messages := []string{}
			if items, ok := memberOf(properties, property).(jsontree.Array); ok {
				for _, item := range items {
					if s, ok := item.(jsontree.String); ok {
						messages = append(messages, string(s))
					}
				}
			}
			result.ErrorPropertyMap[property] = messages
			result.Properties = append(result.Properties, property)
		}
	}
	return result, true
}

// RecordedSubmission is one document a RecordingGateway accepted: the EUID it issued, the Document as the caller
// built it, the requestTimestamp the double read from its clock, and the payload the Serializer made of the two.
//
// The payload is exactly what Client would have handed to its signer for the same document and timestamp.
// Asserting on it asserts on what would have gone to the gateway, not only on what the caller meant to send. The
// bytes are copied on the way in and on the way out, so a test cannot change what was recorded.
type RecordedSubmission struct {
	Euid             string
	Document         model.Document
	RequestTimestamp civil.DateTime
	payload          []byte
}

// Payload returns a copy of the payload.
func (r RecordedSubmission) Payload() []byte {
	return slices.Clone(r.payload)
}

// PayloadText is the payload decoded as UTF-8: the shipped serializer writes JSON, so this is the document's
// JSON.
func (r RecordedSubmission) PayloadText() string {
	return string(r.payload)
}

func (r RecordedSubmission) String() string {
	return fmt.Sprintf("RecordedSubmission[euid=%s, requestTimestamp=%s, payload=%d bytes]", r.Euid,
		r.RequestTimestamp, len(r.payload))
}
