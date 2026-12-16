package transport

import (
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/internal/jsontree"
	"github.com/blagojsk/e-faktura/golang/internal/refusal"
	"github.com/blagojsk/e-faktura/golang/serialization"
	"github.com/blagojsk/e-faktura/golang/signing"
)

// Kind is which call a prepared request is for.
type Kind int

const (
	// KindSubmit is PrepareSubmit: answered with a SubmissionResult.
	KindSubmit Kind = iota + 1
	// KindStatus is PrepareStatus: answered with a SubmissionStatus.
	KindStatus
	// KindStatusHistory is PrepareStatusHistory: answered with a list of StatusChange.
	KindStatusHistory
)

// String is the kind's name as ToJSON writes it: SUBMIT, STATUS or STATUS_HISTORY.
func (k Kind) String() string {
	switch k {
	case KindSubmit:
		return "SUBMIT"
	case KindStatus:
		return "STATUS"
	case KindStatusHistory:
		return "STATUS_HISTORY"
	}
	return "null"
}

func kindOf(name string) (Kind, bool) {
	for k := KindSubmit; k <= KindStatusHistory; k++ {
		if k.String() == name {
			return k, true
		}
	}
	return 0, false
}

// validity is how long a prepared request may be sent: four minutes of the five the gateway allows.
const validity = 4 * time.Minute

// headerMembers are the header members the library writes: alg and typ always, x5c when a chain was supplied.
var headerMembers = []string{"alg", "typ", "x5c"}

// PreparedRequest is a call to the gateway that is prepared and not yet signed: the bytes to sign, and what Send
// needs to post them once somebody has signed. It is what lets the key stay elsewhere. A server prepares, an
// agent on the company's machine signs (and on a token, a person types the PIN), and the server sends.
//
// Expiry. The signed requestTimestamp must be within five minutes of the gateway's clock (D1 „Валидација на
// requestTimestamp", E40122). A request therefore expires four minutes after the clock read, which leaves a minute
// of the five for the send; Send refuses an expired one with *PreparedRequestExpiredError before anything leaves.
// The expiry is measured on the client's own clock, not the gateway's: the gateway's was read once, at
// preparation.
//
// Single use. A prepared request is meant to be sent once. Nothing here enforces it, since a request is a value
// that can be stored and restored; the gateway does, for a submission, by refusing the same header id twice
// (E1023). A status read is harmless to repeat while it has not expired.
//
// Instances are immutable; the payload is copied on the way in and out. Only a Gateway creates one, and
// PreparedRequestFromJSON restores one a gateway made, in either language: ToJSON writes what the Java library's
// toJson writes.
type PreparedRequest struct {
	kind             Kind
	payload          []byte
	requestTimestamp civil.DateTime
	docTypeCode      string
	preparedAt       time.Time
	expiresAt        time.Time
}

func newPreparedRequest(kind Kind, payload []byte, requestTimestamp civil.DateTime, docTypeCode string,
	preparedAt time.Time) (*PreparedRequest, error) {
	if kind == KindSubmit && strings.TrimSpace(docTypeCode) == "" {
		return nil, refusal.Argument("A SUBMIT request needs the document kind's code")
	}
	if kind != KindSubmit {
		docTypeCode = ""
	}
	preparedAt = preparedAt.Round(0).UTC()
	return &PreparedRequest{kind: kind, payload: slices.Clone(payload),
		requestTimestamp: requestTimestamp.TruncateToSeconds(), docTypeCode: docTypeCode, preparedAt: preparedAt,
		expiresAt: preparedAt.Add(validity)}, nil
}

func (p *PreparedRequest) Kind() Kind { return p.kind }

// Payload is the bytes to sign: exactly what signing.Signer.SignCompact receives.
func (p *PreparedRequest) Payload() []byte { return slices.Clone(p.payload) }

// RequestTimestamp is the gateway's clock when the request was prepared, to the second: the timestamp inside the
// payload.
func (p *PreparedRequest) RequestTimestamp() civil.DateTime { return p.requestTimestamp }

// DocTypeCode is the document kind's code, sent as X-DOC-TYPE-CODE, for a KindSubmit; "" otherwise.
func (p *PreparedRequest) DocTypeCode() string { return p.docTypeCode }

// PreparedAt is when the client's own clock was read, just after the gateway's.
func (p *PreparedRequest) PreparedAt() time.Time { return p.preparedAt }

// ExpiresAt is PreparedAt plus four minutes: from then on, Send refuses the request.
func (p *PreparedRequest) ExpiresAt() time.Time { return p.expiresAt }

// IsExpired reports whether now is at or after ExpiresAt.
func (p *PreparedRequest) IsExpired(now time.Time) bool {
	return !now.Before(p.expiresAt)
}

// Equal reports whether p and other are the same request.
func (p *PreparedRequest) Equal(other *PreparedRequest) bool {
	if p == nil || other == nil {
		return p == other
	}
	return p.kind == other.kind && slices.Equal(p.payload, other.payload) &&
		p.requestTimestamp == other.requestTimestamp && p.docTypeCode == other.docTypeCode &&
		p.preparedAt.Equal(other.preparedAt) && p.expiresAt.Equal(other.expiresAt)
}

func (p *PreparedRequest) String() string {
	docTypeCode := p.docTypeCode
	if docTypeCode == "" {
		docTypeCode = "null"
	}
	return fmt.Sprintf("PreparedRequest[kind=%s, requestTimestamp=%s, docTypeCode=%s, payload=%d bytes, "+
		"preparedAt=%s, expiresAt=%s]", p.kind, p.requestTimestamp, docTypeCode, len(p.payload),
		civil.FormatInstant(p.preparedAt), civil.FormatInstant(p.expiresAt))
}

// ToJSON writes the request for a store between the two steps: kind, the payload in base64, requestTimestamp,
// docTypeCode (null unless a submit), and preparedAt and expiresAt as ISO-8601. PreparedRequestFromJSON reads it
// back.
func (p *PreparedRequest) ToJSON() string {
	docTypeCode := jsontree.Value(jsontree.Null{})
	if p.docTypeCode != "" {
		docTypeCode = jsontree.String(p.docTypeCode)
	}
	return jsontree.Write(jsontree.NewObject().
		Put("kind", jsontree.String(p.kind.String())).
		Put("payload", jsontree.String(base64.StdEncoding.EncodeToString(p.payload))).
		Put("requestTimestamp", jsontree.String(p.requestTimestamp.ISO())).
		Put("docTypeCode", docTypeCode).
		Put("preparedAt", jsontree.String(civil.FormatInstant(p.preparedAt))).
		Put("expiresAt", jsontree.String(civil.FormatInstant(p.expiresAt))))
}

// PreparedRequestFromJSON restores a request written by ToJSON. The expiry is recomputed from preparedAt, so a
// stored expiresAt cannot lengthen it. It refuses, with efaktura.ErrInvalidArgument, JSON that is not of that
// shape.
func PreparedRequestFromJSON(text string) (*PreparedRequest, error) {
	p, err := preparedFromJSON(text)
	if err != nil {
		return nil, refusal.ArgumentCause(err, "Not a prepared request: %s", err)
	}
	return p, nil
}

func preparedFromJSON(text string) (*PreparedRequest, error) {
	value, err := jsontree.ParseStrict(text)
	if err != nil {
		return nil, err
	}
	object, ok := value.(*jsontree.Object)
	if !ok {
		return nil, fmt.Errorf("a prepared request is a JSON object")
	}
	kindName, err := object.GetString("kind")
	if err != nil {
		return nil, err
	}
	kind, ok := kindOf(kindName)
	if !ok {
		return nil, fmt.Errorf("no enum constant PreparedRequest.Kind.%s", kindName)
	}
	encoded, err := object.GetString("payload")
	if err != nil {
		return nil, err
	}
	payload, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("illegal base64 payload: %w", err)
	}
	timestampText, err := object.GetString("requestTimestamp")
	if err != nil {
		return nil, err
	}
	requestTimestamp, err := civil.ParseDateTime(timestampText)
	if err != nil {
		return nil, err
	}
	docTypeCode, _, err := object.GetOptionalString("docTypeCode")
	if err != nil {
		return nil, err
	}
	preparedText, err := object.GetString("preparedAt")
	if err != nil {
		return nil, err
	}
	preparedAt, err := civil.ParseInstant(preparedText)
	if err != nil {
		return nil, err
	}
	return newPreparedRequest(kind, payload, requestTimestamp, docTypeCode, preparedAt)
}

// PreparedSummary is what a PreparedRequest's payload says, read from its bytes by Describe: the thing a person
// is shown before the payload is signed. Document is set for KindSubmit only; Euid for KindStatus and
// KindStatusHistory only; DateFrom may be set for KindStatusHistory only, and is zero when the read asks for the
// whole history.
type PreparedSummary struct {
	Kind             Kind
	RequestTimestamp civil.DateTime
	Document         *serialization.DocumentSummary
	Euid             string
	DateFrom         civil.Date
}

// Describe returns what the payload says, read from the payload's own bytes and checked against the request
// around it: the summary a signer shows a person before it signs. The request's fields and the payload travel
// together in ToJSON, and a stored request can be edited, so nothing here is taken from a field the payload could
// disagree with.
//
// A KindSubmit is read by serializer, which must be the one that wrote it and must be a
// serialization.Summarizer (efaktura.ErrUnsupported otherwise), and is refused when the payload's docType differs
// from DocTypeCode (the header the gateway routes on) or its requestTimestamp from RequestTimestamp. A status or
// status history payload is read here and must be exactly what this library writes: a JSON object of
// requestTimestamp and euid, and for a history an optional dateFrom, with the same timestamp. serializer is
// required for a submission and unused otherwise. A refusal matches efaktura.ErrInvalidArgument.
func (p *PreparedRequest) Describe(serializer serialization.Serializer) (PreparedSummary, error) {
	if serializer == nil {
		return PreparedSummary{}, refusal.Argument("serializer must not be nil")
	}
	if p.kind == KindSubmit {
		summarizer, ok := serializer.(serialization.Summarizer)
		if !ok {
			return PreparedSummary{}, refusal.Unsupported("%T cannot read back what it wrote", serializer)
		}
		document, err := summarizer.Summarize(p.payload)
		if err != nil {
			return PreparedSummary{}, err
		}
		if document.DocType != p.docTypeCode {
			return PreparedSummary{}, refusal.Argument("The payload is a document of type %s, not the %s this "+
				"request is for", document.DocType, p.docTypeCode)
		}
		if err := p.requirePayloadTimestamp(document.RequestTimestamp); err != nil {
			return PreparedSummary{}, err
		}
		return PreparedSummary{Kind: p.kind, RequestTimestamp: document.RequestTimestamp, Document: &document}, nil
	}
	status, err := readStatusPayload(p.kind, p.payload)
	if err != nil {
		return PreparedSummary{}, err
	}
	if err := p.requirePayloadTimestamp(status.requestTimestamp); err != nil {
		return PreparedSummary{}, err
	}
	return PreparedSummary{Kind: p.kind, RequestTimestamp: status.requestTimestamp, Euid: status.euid,
		DateFrom: status.dateFrom}, nil
}

func (p *PreparedRequest) requirePayloadTimestamp(inPayload civil.DateTime) error {
	if inPayload != p.requestTimestamp {
		return refusal.Argument("The payload's requestTimestamp %s differs from the request's %s", inPayload.ISO(),
			p.requestTimestamp.ISO())
	}
	return nil
}

// requireSendable makes the checks every Send makes before a request leaves, in this order: expiry against now;
// the shape of the JWS, its header, and that its payload is this request's payload to the byte; and, when a
// certificate is given, the signature.
func (p *PreparedRequest) requireSendable(now time.Time, compactJws string, certificate *x509.Certificate) error {
	if p.IsExpired(now) {
		return &PreparedRequestExpiredError{Prepared: p, Now: now.Round(0).UTC()}
	}
	parts := strings.Split(compactJws, ".")
	if len(parts) != 3 || slices.Contains(parts, "") {
		return refusal.Argument("The JWS is malformed: a compact JWS has three non-empty dot-separated parts")
	}
	if err := requireHeader(parts[0]); err != nil {
		return err
	}
	signed, err := signing.Payload(compactJws)
	if err != nil {
		return refusal.ArgumentCause(err, "The JWS payload is malformed: it is not base64url")
	}
	if !slices.Equal(signed, p.payload) {
		return refusal.Argument(
			"The JWS payload differs from the prepared payload: what was signed is not what was prepared")
	}
	if certificate != nil && !signing.Verifies(compactJws, certificate) {
		return &signing.SigningError{Message: "The JWS signature does not verify under the certificate with serial " +
			certificate.SerialNumber.Text(16)}
	}
	return nil
}

func requireHeader(encodedHeader string) error {
	decoded, err := signing.DecodeBase64URL(encodedHeader)
	var header jsontree.Value
	if err == nil {
		header, err = jsontree.ParseStrict(strings.ToValidUTF8(string(decoded), "�"))
	}
	if err != nil {
		return refusal.ArgumentCause(err, "The JWS header is malformed: it is not base64url JSON")
	}
	object, ok := header.(*jsontree.Object)
	if !ok {
		return refusal.Argument("The JWS header is malformed: it is not a JSON object")
	}
	if err := requireMember(object, "alg", "RS256"); err != nil {
		return err
	}
	if err := requireMember(object, "typ", "JWT"); err != nil {
		return err
	}
	for _, member := range object.Keys() {
		if !slices.Contains(headerMembers, member) {
			return refusal.Argument("The JWS header has a member this library does not write: '%s'", member)
		}
	}
	return nil
}

func requireMember(header *jsontree.Object, name, expected string) error {
	value, _ := header.Get(name)
	if s, ok := value.(jsontree.String); !ok || string(s) != expected {
		return refusal.Argument("The JWS header is wrong: '%s' must be %s", name, expected)
	}
	return nil
}

// The two payloads the library signs besides a document, written in one place because Client and
// RecordingGateway must prepare byte-identical ones: the double is only worth having if what it asks a signer to
// sign is what the real client asks for.

// statusPayload is {"requestTimestamp", "euid"}, the payload of a status read.
func statusPayload(requestTimestamp civil.DateTime, euid string) []byte {
	return []byte(jsontree.Write(jsontree.NewObject().
		Put("requestTimestamp", jsontree.String(requestTimestamp.Format())).
		Put("euid", jsontree.String(euid))))
}

// statusHistoryPayload is {"requestTimestamp", "euid", "dateFrom"}, the payload of a status history read.
// dateFrom is written as a date and omitted when zero; its format is open, see Client.PrepareStatusHistory.
func statusHistoryPayload(requestTimestamp civil.DateTime, euid string, dateFrom civil.Date) []byte {
	payload := jsontree.NewObject().
		Put("requestTimestamp", jsontree.String(requestTimestamp.Format())).
		Put("euid", jsontree.String(euid))
	if !dateFrom.IsZero() {
		payload.Put("dateFrom", jsontree.String(dateFrom.String()))
	}
	return []byte(jsontree.Write(payload))
}

type readStatus struct {
	requestTimestamp civil.DateTime
	euid             string
	dateFrom         civil.Date
}

// readStatusPayload reads back a payload statusPayload or statusHistoryPayload wrote, and refuses anything else:
// not UTF-8 JSON, not an object, a member other than requestTimestamp, euid and (for a history) dateFrom, a
// missing requestTimestamp or euid, or a value of the wrong type or format. The strictness is the point: a signer
// shows a person what this says, so a payload carrying anything it did not show is refused.
func readStatusPayload(kind Kind, payload []byte) (readStatus, error) {
	if kind == KindSubmit {
		return readStatus{}, refusal.Argument("A SUBMIT payload is a document, not a status payload")
	}
	if !utf8.Valid(payload) {
		return readStatus{}, refusal.Argument("The status payload is not UTF-8")
	}
	value, err := jsontree.ParseStrict(string(payload))
	if err != nil {
		if jsonErr, ok := err.(*jsontree.Error); ok && jsonErr.TooDeep {
			return readStatus{}, refusal.ArgumentCause(err, "The status payload is nested too deeply to read")
		}
		return readStatus{}, refusal.ArgumentCause(err, "The status payload is not JSON: %s", err)
	}
	object, ok := value.(*jsontree.Object)
	if !ok {
		return readStatus{}, refusal.Argument("The status payload is not a JSON object")
	}
	allowed := []string{"requestTimestamp", "euid"}
	if kind == KindStatusHistory {
		allowed = append(allowed, "dateFrom")
	}
	for _, member := range object.Keys() {
		if !slices.Contains(allowed, member) {
			return readStatus{}, refusal.Argument("The %s payload has a member this library does not write for "+
				"it: '%s'", kind, member)
		}
	}
	stringOf := func(name string) (string, error) {
		value, ok := object.Get(name)
		if !ok {
			return "", refusal.Argument("The %s payload has no '%s'", kind, name)
		}
		s, ok := value.(jsontree.String)
		if !ok {
			return "", refusal.Argument("The %s payload's '%s' is not a JSON string", kind, name)
		}
		return string(s), nil
	}
	timestampText, err := stringOf("requestTimestamp")
	if err != nil {
		return readStatus{}, err
	}
	euid, err := stringOf("euid")
	if err != nil {
		return readStatus{}, err
	}
	if isBlank(euid) {
		return readStatus{}, refusal.Argument("The %s payload's 'euid' is blank", kind)
	}
	result := readStatus{euid: euid}
	var dateText string
	if object.Has("dateFrom") {
		if dateText, err = stringOf("dateFrom"); err != nil {
			return readStatus{}, err
		}
	}
	notOurs := func(text string) error {
		return refusal.Argument("The %s payload has a date that is not of the form this library writes: %s", kind,
			text)
	}
	if len(timestampText) != len("2006-01-02T15:04:05") {
		return readStatus{}, notOurs(timestampText)
	}
	if result.requestTimestamp, err = civil.ParseDateTime(timestampText); err != nil {
		return readStatus{}, notOurs(timestampText)
	}
	if object.Has("dateFrom") {
		if result.dateFrom, err = civil.ParseDate(dateText); err != nil {
			return readStatus{}, notOurs(dateText)
		}
	}
	return result, nil
}

func isBlank(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return !jsontree.IsJavaWhitespace(r) }) < 0
}
