// Package transport is the HTTP client for UJP's e-Faktura gateway, and an in-memory double of it. It depends on
// serialization.Serializer and signing.Signer as interfaces, never on their implementations, and uses
// signing.Verifies only as a function.
package transport

import (
	"context"
	"crypto/x509"

	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	_ "time/tzdata" // Europe/Skopje, wherever the binary runs

	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/internal/jsontree"
	"github.com/blagojsk/e-faktura/golang/internal/refusal"
	"github.com/blagojsk/e-faktura/golang/model"
	"github.com/blagojsk/e-faktura/golang/serialization"
	"github.com/blagojsk/e-faktura/golang/signing"
)

// Gateway is the three calls a consumer makes against UJP's e-Faktura gateway: submit a Document, read its
// current status, read its status history. Client is the real implementation and RecordingGateway the in-memory
// one; a consumer depends on this interface so that a test environment can substitute the double and nothing in
// it reaches a UJP host.
//
// Each call also comes in two halves, for a key that is not in this process: Prepare... returns a
// PreparedRequest, the bytes to sign, and Send posts it with the JWS somebody made of them. The one-call forms
// are that pair with the client's own signer in between.
//
// A refusal is a *UjpError. A request that never completed, or an answer that could not be read, is a
// *UjpTransportError. After an unreadable 2xx answer to Submit the document may have been accepted, so check
// Status (or the gateway) before submitting it again.
type Gateway interface {
	// Submit submits document and returns the gateway's receipt, whose Euid identifies it from then on.
	Submit(ctx context.Context, document model.Document) (SubmissionResult, error)
	// Status reads the current status of the document with euid.
	Status(ctx context.Context, euid string) (SubmissionStatus, error)
	// StatusHistory reads the status history of the document with euid: the changes from dateFrom on, or all of
	// them when dateFrom is zero.
	StatusHistory(ctx context.Context, euid string, dateFrom civil.Date) ([]StatusChange, error)

	// PrepareSubmit is the first half of Submit, for a key that is somewhere else: reads the gateway's clock,
	// serializes document with it, and returns what has to be signed. It signs and sends nothing, so a gateway
	// used only to prepare and send needs no Signer. The request expires four minutes after the clock read.
	PrepareSubmit(ctx context.Context, document model.Document) (*PreparedRequest, error)
	// PrepareStatus is the first half of Status.
	PrepareStatus(ctx context.Context, euid string) (*PreparedRequest, error)
	// PrepareStatusHistory is the first half of StatusHistory.
	PrepareStatusHistory(ctx context.Context, euid string, dateFrom civil.Date) (*PreparedRequest, error)

	// Send is the second half: it posts prepared with compactJws, the JWS somebody made of its payload, and
	// answers as the one-call form of the same call does. Before any request leaves it checks, in this order,
	// that prepared has not expired (*PreparedRequestExpiredError), and that the JWS has three non-empty parts, a
	// header of alg RS256 and typ JWT (and optionally x5c), and a payload that is the prepared payload to the
	// byte (efaktura.ErrInvalidArgument, naming the check), so whoever signed cannot have signed something else.
	// With a signerCertificate, the company's registered certificate, it also checks the signature
	// (signing.Verifies, a *signing.SigningError when it fails), so a JWS made with the wrong key is refused
	// here and not by the gateway (E5012); a nil certificate checks no signature.
	Send(ctx context.Context, prepared *PreparedRequest, compactJws string, signerCertificate *x509.Certificate) (Answer, error)
}

// Answer is what Send answers: the field of the prepared request's Kind is set.
type Answer struct {
	Kind       Kind
	Submission SubmissionResult
	Status     SubmissionStatus
	History    []StatusChange
}

const (
	eujpIDHeader       = "X-EUJP-ID"
	edbHeader          = "X-EDB"
	serialNumberHeader = "X-SERIAL-NUMBER"
	docTypeCodeHeader  = "X-DOC-TYPE-CODE"
	requestTimeout     = 30 * time.Second

	// jsonType is the content type of every request body.
	//
	// ProvisionalSpec: no obtained document states the send request's Content-Type; the body is JSON. The
	// einvoice_api operations declare application/json.
	jsonType = "application/json"
)

// gatewayZone is the zone of the gateway's local times (D1 „Валидација на requestTimestamp").
var gatewayZone = mustLoadLocation("Europe/Skopje")

func mustLoadLocation(name string) *time.Location {
	location, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return location
}

// ClientConfig is what a Client is built from. Everything but HTTPClient, Signer and Clock is required, and
// nothing defaults to a host: the base URL is the caller's decision, never this library's.
type ClientConfig struct {
	// BaseURL is the gateway's host, without a path: the endpoints carry their own /einvoice_api or
	// /JSONReceiver root. TestBaseURL is the sandbox. There is no default.
	BaseURL string
	// EujpID is the signer's e-УЈП identifier, sent as X-EUJP-ID (D1 „API Documentation").
	EujpID string
	// Edb is the ЕДБ of the company the documents are issued for, sent as X-EDB.
	Edb string
	// CertificateSerialNumber is the serial number of the signing certificate, sent as X-SERIAL-NUMBER on every
	// signed call. No obtained document states its format; it is sent as given.
	CertificateSerialNumber string
	Serializer              serialization.Serializer
	// Signer signs for the one-call Submit, Status and StatusHistory. Optional: a client that only prepares and
	// sends, because the key is held elsewhere (an agent on the company's machine), needs none, and its one-call
	// methods then refuse with efaktura.ErrIllegalState.
	Signer signing.Signer
	// HTTPClient overrides the default client (10s connect timeout); each request also has a 30s timeout.
	HTTPClient *http.Client
	// Clock is the clock for a PreparedRequest's PreparedAt and ExpiresAt, and for the expiry check in Send.
	// Default: time.Now. Not the gateway's time, which is always read from the gateway.
	Clock func() time.Time

	// throttle replaces the one-per-second throttle, for tests.
	throttle *throttle
}

// Client is a client for the UJP e-Faktura gateway: it serializes a Document, signs it, and posts it; it polls a
// document's status. It is composed from a Serializer and a Signer as interfaces, so a different format or a
// hardware-backed signer is a configuration value, not a change here. It is safe for concurrent use.
//
// Do not use this to file. The rule that this client is never called for a real submission until the
// specification is verified, a qualified certificate is registered and its privileges are granted is unchanged by
// this wire layer; nothing in this library or its tests contacts a UJP host.
//
// Every call first reads the gateway's clock and puts it in the requestTimestamp of what it signs, and caches
// nothing across calls (D1 „Валидација на requestTimestamp" allows ±5 minutes, E40122 refuses more; D1 „Време на
// сервер", GET /api/v1/server-time). It is therefore two requests, and with the one-per-second limit at least a
// second long.
//
//   - Submit: POST /JSONReceiver/api/v1/sales-invoices/send, headers X-EUJP-ID, X-EDB, X-SERIAL-NUMBER and
//     X-DOC-TYPE-CODE (the document kind's code), body {"requestTimestamp": ..., "jws": ...} (D1 „Праќање на
//     документ"). The timestamp is in both places, with one value: D1 shows it in the outer body, and says it
//     belongs inside the signed payload, where it is part of the signature and defeats replay; the Serializer
//     writes the inner one. The request's content type is JSON whatever the Serializer's ContentType says of the
//     payload it signed.
//   - Status and StatusHistory: POST /einvoice_api/api/v1/documents/sales-invoice/..., headers X-EUJP-ID, X-EDB
//     and X-SERIAL-NUMBER, and a body of the JWS alone, {"jws": ...} (the API description's
//     InvoiceSignedRequest; the 27.05 changelog entry). The timestamp is inside the signed payload only, with the
//     EUID.
//
// The server-time read carries X-EUJP-ID and X-EDB: D1 requires them on all services, though the API description
// declares no parameters on that operation. It carries no X-SERIAL-NUMBER, since nothing is signed.
//
// Requests are spaced at least one second apart per client, counting the server-time reads. D1 states the limit
// per user, so two clients of one EUJP id are not throttled together; use one client per user.
//
// A refusal is a *UjpError with the HTTP status, the code, the namespace of the interface that raised it
// (JSONReceiver for a send, EinvoiceAPI for the rest) and the raw body. A request that never completed, or an
// answer that cannot be read, is a *UjpTransportError.
type Client struct {
	httpClient              *http.Client
	baseURL                 *url.URL
	eujpID, edb             string
	certificateSerialNumber string
	serializer              serialization.Serializer
	signer                  signing.Signer
	throttle                *throttle
	clock                   func() time.Time
}

var _ Gateway = (*Client)(nil)

// NewClient checks config and returns the client. A required value that is missing is refused with
// efaktura.ErrIllegalState ("baseUrl is required"), one that is blank or malformed with
// efaktura.ErrInvalidArgument.
func NewClient(config ClientConfig) (*Client, error) {
	required := []struct {
		name  string
		value string
	}{{"baseUrl", config.BaseURL}, {"eujpId", config.EujpID}, {"edb", config.Edb},
		{"certificateSerialNumber", config.CertificateSerialNumber}}
	for _, r := range required {
		if r.value == "" {
			return nil, refusal.State("%s is required", r.name)
		}
		if r.name != "baseUrl" && isBlank(r.value) {
			return nil, refusal.Argument("%s must not be blank", r.name)
		}
	}
	if config.Serializer == nil {
		return nil, refusal.State("serializer is required")
	}
	base, err := url.Parse(config.BaseURL)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, refusal.ArgumentCause(err, "baseUrl is not an absolute URL: %s", config.BaseURL)
	}
	c := &Client{httpClient: config.HTTPClient, baseURL: base, eujpID: config.EujpID, edb: config.Edb,
		certificateSerialNumber: config.CertificateSerialNumber, serializer: config.Serializer,
		signer: config.Signer, throttle: config.throttle, clock: config.Clock}
	if c.httpClient == nil {
		c.httpClient = &http.Client{Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			TLSHandshakeTimeout: 10 * time.Second,
		}}
	}
	if c.throttle == nil {
		c.throttle = oncePerSecond()
	}
	if c.clock == nil {
		c.clock = time.Now
	}
	return c, nil
}

func (c *Client) requireSigner() (signing.Signer, error) {
	if c.signer == nil {
		return nil, refusal.State("no Signer configured: use PrepareSubmit/PrepareStatus/PrepareStatusHistory and Send")
	}
	return c.signer, nil
}

func (c *Client) signAndSend(ctx context.Context, prepare func() (*PreparedRequest, error)) (Answer, error) {
	signer, err := c.requireSigner()
	if err != nil {
		return Answer{}, err
	}
	prepared, err := prepare()
	if err != nil {
		return Answer{}, err
	}
	jws, err := signer.SignCompact(prepared.payload)
	if err != nil {
		return Answer{}, err
	}
	return c.Send(ctx, prepared, jws, nil)
}

// Submit serializes, signs and submits document, and returns the gateway's receipt. It needs a Signer; it is
// PrepareSubmit and Send with this client's signer in between.
func (c *Client) Submit(ctx context.Context, document model.Document) (SubmissionResult, error) {
	answer, err := c.signAndSend(ctx, func() (*PreparedRequest, error) { return c.PrepareSubmit(ctx, document) })
	return answer.Submission, err
}

// Status reads the current status of the document with euid. It needs a Signer.
func (c *Client) Status(ctx context.Context, euid string) (SubmissionStatus, error) {
	answer, err := c.signAndSend(ctx, func() (*PreparedRequest, error) { return c.PrepareStatus(ctx, euid) })
	return answer.Status, err
}

// StatusHistory reads the status history of the document with euid. It needs a Signer; see PrepareStatusHistory
// for what is open about dateFrom.
func (c *Client) StatusHistory(ctx context.Context, euid string, dateFrom civil.Date) ([]StatusChange, error) {
	answer, err := c.signAndSend(ctx, func() (*PreparedRequest, error) {
		return c.PrepareStatusHistory(ctx, euid, dateFrom)
	})
	return answer.History, err
}

// PrepareSubmit reads the gateway's clock and serializes document with it. It signs nothing and needs no signer.
func (c *Client) PrepareSubmit(ctx context.Context, document model.Document) (*PreparedRequest, error) {
	if document.IsZero() {
		return nil, refusal.Argument("document must not be nil")
	}
	requestTimestamp, err := c.serverTime(ctx)
	if err != nil {
		return nil, err
	}
	preparedAt := c.clock()
	payload, err := c.serializer.Serialize(document, requestTimestamp)
	if err != nil {
		return nil, err
	}
	return newPreparedRequest(KindSubmit, payload, requestTimestamp, document.Kind().Code(), preparedAt)
}

// PrepareStatus reads the gateway's clock and builds the {requestTimestamp, euid} to sign. It needs no signer.
func (c *Client) PrepareStatus(ctx context.Context, euid string) (*PreparedRequest, error) {
	if err := requireEuid(euid); err != nil {
		return nil, err
	}
	requestTimestamp, err := c.serverTime(ctx)
	if err != nil {
		return nil, err
	}
	return newPreparedRequest(KindStatus, statusPayload(requestTimestamp, euid), requestTimestamp, "", c.clock())
}

// PrepareStatusHistory reads the gateway's clock and builds the {requestTimestamp, euid, dateFrom} to sign, with
// dateFrom left out when it is zero. It needs no signer.
//
// ProvisionalSpec: dateFrom is a date-time in D1 ('dateFrom': '2025-12-25T13:07:30') but a date in the API
// description's example ('2026-01-01', 'on or after this date, field lastModified'). Written as a date, the
// machine-readable source; omitted when absent, which no document says is allowed.
func (c *Client) PrepareStatusHistory(ctx context.Context, euid string, dateFrom civil.Date) (*PreparedRequest, error) {
	if err := requireEuid(euid); err != nil {
		return nil, err
	}
	requestTimestamp, err := c.serverTime(ctx)
	if err != nil {
		return nil, err
	}
	return newPreparedRequest(KindStatusHistory, statusHistoryPayload(requestTimestamp, euid, dateFrom),
		requestTimestamp, "", c.clock())
}

// Send posts prepared with compactJws; see Gateway.Send.
func (c *Client) Send(ctx context.Context, prepared *PreparedRequest, compactJws string,
	signerCertificate *x509.Certificate) (Answer, error) {
	if prepared == nil {
		return Answer{}, refusal.Argument("prepared must not be nil")
	}
	if err := prepared.requireSendable(c.clock(), compactJws, signerCertificate); err != nil {
		return Answer{}, err
	}
	switch prepared.kind {
	case KindSubmit:
		body := jsontree.Write(jsontree.NewObject().
			Put("requestTimestamp", jsontree.String(prepared.requestTimestamp.Format())).
			Put("jws", jsontree.String(compactJws)))
		r, err := c.call(ctx, http.MethodPost, SalesInvoiceSend, body, true, prepared.docTypeCode, JSONReceiver)
		if err != nil {
			return Answer{}, err
		}
		return Answer{Kind: KindSubmit, Submission: submissionResult(r)}, nil
	case KindStatus:
		r, err := c.call(ctx, http.MethodPost, SalesInvoiceCurrentStatus, jwsBody(compactJws), true, "", EinvoiceAPI)
		if err != nil {
			return Answer{}, err
		}
		status, err := read(r, submissionStatus)
		return Answer{Kind: KindStatus, Status: status}, err
	default:
		r, err := c.call(ctx, http.MethodPost, SalesInvoiceStatusHistory, jwsBody(compactJws), true, "", EinvoiceAPI)
		if err != nil {
			return Answer{}, err
		}
		return Answer{Kind: KindStatusHistory, History: statusChanges(r)}, nil
	}
}

func (c *Client) serverTime(ctx context.Context) (civil.DateTime, error) {
	r, err := c.call(ctx, http.MethodGet, ServerTime, "", false, "", EinvoiceAPI)
	if err != nil {
		return civil.DateTime{}, err
	}
	return read(r, func(r reply) (civil.DateTime, error) {
		text, err := r.json.GetString("timestamp")
		if err != nil {
			return civil.DateTime{}, err
		}
		timestamp, err := civil.ParseDateTime(text)
		return timestamp.TruncateToSeconds(), err
	})
}

func jwsBody(compactJws string) string {
	return jsontree.Write(jsontree.NewObject().Put("jws", jsontree.String(compactJws)))
}

type reply struct {
	httpStatus int
	namespace  ErrorNamespace
	body       string
	json       *jsontree.Object
}

func (c *Client) call(ctx context.Context, method, path, body string, signed bool, docTypeCode string,
	namespace ErrorNamespace) (reply, error) {
	target := c.baseURL.ResolveReference(&url.URL{Path: path})
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	var bodyReader io.Reader
	if signed {
		bodyReader = strings.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, target.String(), bodyReader)
	if err != nil {
		return reply{}, NewUjpTransportError("Could not build the request to the UJP gateway at "+target.String(), err)
	}
	request.Header.Set("Accept", jsonType)
	request.Header.Set(eujpIDHeader, c.eujpID)
	request.Header.Set(edbHeader, c.edb)
	if signed {
		request.Header.Set(serialNumberHeader, c.certificateSerialNumber)
		request.Header.Set("Content-Type", jsonType)
	}
	if docTypeCode != "" {
		request.Header.Set(docTypeCodeHeader, docTypeCode)
	}
	if err := c.throttle.acquire(ctx); err != nil {
		return reply{}, NewUjpTransportError("Interrupted while calling the UJP gateway at "+target.String(), err)
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		return reply{}, NewUjpTransportError("I/O failure calling the UJP gateway at "+target.String(), err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return reply{}, NewUjpTransportError("I/O failure calling the UJP gateway at "+target.String(), err)
	}
	text := strings.ToValidUTF8(string(raw), "�")
	if response.StatusCode >= 400 {
		return reply{}, refusalOf(response.StatusCode, namespace, text)
	}
	value, err := jsontree.Parse(text)
	json, isObject := value.(*jsontree.Object)
	if err != nil || !isObject {
		return reply{}, NewUnreadableResponseError(response.StatusCode, namespace, text,
			fmt.Sprintf("UJP gateway returned a response that is not a JSON object (HTTP %d)", response.StatusCode), nil)
	}
	if _, ok := memberOf(json, "errorStatus").(*jsontree.Object); ok {
		return reply{}, refusalOf(response.StatusCode, namespace, text)
	}
	return reply{httpStatus: response.StatusCode, namespace: namespace, body: text, json: json}, nil
}

// refusalOf reads a refusal's body.
//
// ProvisionalSpec: the JSON Receiver's error body is unpublished. The two shapes einvoice_api declares (a
// GenericAPIResponse carrying errorStatus, or a bare ErrorStatusBean) are tried for it too, and anything else is
// kept raw. The HTTP status is authoritative.
func refusalOf(httpStatus int, namespace ErrorNamespace, body string) *UjpError {
	status, ok := ErrorStatusFromResponseBody(body)
	message := fmt.Sprintf("UJP gateway returned HTTP %d", httpStatus)
	if ok && status.ErrorMessage != "" {
		message = status.ErrorMessage
	}
	return &UjpError{HTTPStatus: httpStatus, Namespace: namespace, ErrorCode: status.ErrorCode, ResponseBody: body,
		Message: message}
}

func read[T any](r reply, reader func(reply) (T, error)) (T, error) {
	value, err := reader(r)
	if err != nil {
		var zero T
		return zero, NewUnreadableResponseError(r.httpStatus, r.namespace, r.body,
			fmt.Sprintf("UJP gateway returned a response this library cannot read (HTTP %d)", r.httpStatus), err)
	}
	return value, nil
}

func submissionResult(r reply) SubmissionResult {
	json := r.json
	result := SubmissionResult{Euid: text(json, "euid"), Message: text(json, "message"), QrLink: text(json, "qr_link"),
		Timestamp: instant(json, "timestamp"), ResponseBody: r.body}
	if value, ok := integer(json, "status"); ok {
		result.Status = &value
	}
	if value, ok := memberOf(json, "e_invoice_user").(jsontree.Bool); ok {
		b := bool(value)
		result.EInvoiceUser = &b
	}
	return result
}

func submissionStatus(r reply) (SubmissionStatus, error) {
	json, err := r.json.GetObject("docStatus")
	if err != nil {
		return SubmissionStatus{}, err
	}
	return SubmissionStatus{Code: text(json, "statusCode"), Name: text(json, "statusName"), Euid: text(json, "euid"),
		DocNumber: text(json, "docNumber"), DocType: text(json, "docType"), DocTypeName: text(json, "docTypeName"),
		DocDate: date(json, "docDate"), DocDeliveryDate: date(json, "docDeliveryDate"),
		NetAmount: number(json, "docNetAmount"), VatAmount: number(json, "docVatAmount"),
		GrossAmountRounded: number(json, "docGrossAmountR"), AdvanceAmount: number(json, "docAvansAmount"),
		FinalAmount: number(json, "docFinalAmount"), SellerTin: text(json, "sellerTin"),
		BuyerTin: text(json, "buyerTin"), SenderTin: text(json, "senderTin"), ReceiverTin: text(json, "receiverTin"),
		Comment: text(json, "comment"), CancelComment: text(json, "cancelComment"),
		VoidReason:       reason(text(json, "voidReasonCode"), text(json, "voidReason"), text(json, "voidComment")),
		RejectReason:     reason(text(json, "rejectReasonCode"), text(json, "rejectReason"), ""),
		CorrectionReason: reason(text(json, "correctionReasonCode"), text(json, "correctionReason"), text(json, "correctionReasonComment")),
		ResponseBody:     r.body}, nil
}

func statusChanges(r reply) []StatusChange {
	history, ok := memberOf(r.json, "statusHistory").(jsontree.Array)
	if !ok {
		return []StatusChange{}
	}
	changes := []StatusChange{}
	for _, item := range history {
		json, ok := item.(*jsontree.Object)
		if !ok {
			continue
		}
		oldStatus, newStatus := objectOrEmpty(json, "oldStatus"), objectOrEmpty(json, "newStatus")
		changes = append(changes, StatusChange{Euid: text(json, "euid"), OldStatusCode: text(oldStatus, "code"),
			OldStatusName: text(oldStatus, "name"), NewStatusCode: text(newStatus, "code"),
			NewStatusName: text(newStatus, "name"), Timestamp: dateTime(json, "timestamp"),
			Comment: text(json, "comment"), CancelComment: text(json, "cancelComment"),
			VoidReason:   reason(text(json, "voidReasonCode"), text(json, "voidReason"), text(json, "voidComment")),
			RejectReason: reason(text(json, "rejectReasonCode"), text(json, "rejectReason"), "")})
	}
	return changes
}

func objectOrEmpty(json *jsontree.Object, key string) *jsontree.Object {
	if object, ok := memberOf(json, key).(*jsontree.Object); ok {
		return object
	}
	return jsontree.NewObject()
}

func reason(code, text, comment string) *StatusReason {
	if code == "" && text == "" && comment == "" {
		return nil
	}
	return &StatusReason{Code: code, Text: text, Comment: comment}
}

// text is a string member, or a number member as written without an exponent; "" otherwise.
func text(json *jsontree.Object, key string) string {
	switch v := memberOf(json, key).(type) {
	case jsontree.String:
		return string(v)
	case jsontree.Number:
		return v.Value.String()
	}
	return ""
}

func number(json *jsontree.Object, key string) decimal.Decimal {
	if n, ok := memberOf(json, key).(jsontree.Number); ok {
		return n.Value
	}
	return decimal.Decimal{}
}

// integer is a number member that is a whole number in Java's int range.
func integer(json *jsontree.Object, key string) (int, bool) {
	n := number(json, key)
	if !n.Defined() {
		return 0, false
	}
	value, ok := n.Int64Exact()
	if !ok || value < -1<<31 || value > 1<<31-1 {
		return 0, false
	}
	return int(value), true
}

// instant reads the receipt time.
//
// ProvisionalSpec: a receipt time without an offset is read as Skopje time: D1's example is an instant
// (2026-01-05T08:26:07.846Z), the sandbox answered 2026-10-27T23:49:39, and no document states its zone. Skopje is
// the zone D1 states for requestTimestamp.
func instant(json *jsontree.Object, key string) time.Time {
	value := text(json, key)
	if value == "" {
		return time.Time{}
	}
	if t, err := civil.ParseInstant(value); err == nil {
		return t
	}
	if local, err := civil.ParseDateTime(value); err == nil {
		return local.In(gatewayZone)
	}
	return time.Time{}
}

func date(json *jsontree.Object, key string) civil.Date {
	d, err := civil.ParseDate(text(json, key))
	if err != nil {
		return civil.Date{}
	}
	return d
}

func dateTime(json *jsontree.Object, key string) civil.DateTime {
	dt, err := civil.ParseDateTime(text(json, key))
	if err != nil {
		return civil.DateTime{}
	}
	return dt
}

func requireEuid(euid string) error {
	if isBlank(euid) {
		return refusal.Argument("euid must not be blank")
	}
	return nil
}
