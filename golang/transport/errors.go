package transport

import (
	"fmt"
	"time"

	"github.com/blagojsk/e-faktura/golang/civil"
)

// ErrorNamespace is one of the three error catalogues D5 publishes, one per interface. D5 is the official error
// catalogue, https://efakturawiki.ujp.gov.mk/error-codes, page updated-at 2026-10-05 and retrieved 2026-10-19. A
// code's identity is the pair (namespace, code): the same string means different things in different
// catalogues, so a code is never matched on its text alone. The zero ErrorNamespace is not known.
type ErrorNamespace int

const (
	// JSONReceiver is D5's section "Error Codes - JSON Receiver": the interface that takes the signed document.
	JSONReceiver ErrorNamespace = iota + 1
	// EinvoiceAPI is D5's section "Error Codes - eInvoiceApi": the /einvoice_api services. Its error body is
	// ErrorStatus, per openapi-2026-10-20.md.
	EinvoiceAPI
	// WebApp is D5's section "Error Codes - Web App": the browser application's own interface.
	WebApp
)

// ErrorNamespaces lists the three catalogues.
func ErrorNamespaces() []ErrorNamespace {
	return []ErrorNamespace{JSONReceiver, EinvoiceAPI, WebApp}
}

// CatalogueName is the name D5 gives this catalogue in its section heading, e.g. "JSON Receiver".
func (n ErrorNamespace) CatalogueName() string {
	switch n {
	case JSONReceiver:
		return "JSON Receiver"
	case EinvoiceAPI:
		return "eInvoiceApi"
	case WebApp:
		return "Web App"
	}
	return ""
}

// String is the namespace's Java name, e.g. JSON_RECEIVER.
func (n ErrorNamespace) String() string {
	switch n {
	case JSONReceiver:
		return "JSON_RECEIVER"
	case EinvoiceAPI:
		return "EINVOICE_API"
	case WebApp:
		return "WEB_APP"
	}
	return "null"
}

// UjpErrorCode is one entry of D5, the official error catalogue (efakturawiki.ujp.gov.mk, /error-codes, page
// updated 2026-10-05, retrieved 2026-10-19). Meaning is the page's own text, verbatim and untranslated,
// including its spelling, because it is a quotation of what UJP published, not this library's description of it.
type UjpErrorCode struct {
	Namespace ErrorNamespace
	Code      string
	Meaning   string
}

var errorCodeIndex = func() map[ErrorNamespace]map[string]UjpErrorCode {
	index := map[ErrorNamespace]map[string]UjpErrorCode{}
	for _, ns := range ErrorNamespaces() {
		byCode := map[string]UjpErrorCode{}
		for _, entry := range catalogue(ns) {
			byCode[entry.Code] = entry
		}
		index[ns] = byCode
	}
	return index
}()

func catalogue(ns ErrorNamespace) []UjpErrorCode {
	switch ns {
	case EinvoiceAPI:
		return einvoiceAPICodes
	case JSONReceiver:
		return jsonReceiverCodes
	case WebApp:
		return webAppCodes
	}
	return nil
}

// LookupErrorCode returns the entry D5 lists under namespace for code, and whether it lists one. It never
// searches across namespaces: E1020 is "This certificate for this company already exists!" in eInvoiceApi and
// "Invalid calculated totals" in the JSON Receiver.
//
// A code the page does not list is not in the catalogue, whatever else is known about it: the OpenAPI
// description's ErrorStatusBean enum names 17 eInvoiceApi codes that D5 does not (E1003, E1005, E1007, E1008,
// E4006, E4017, E4018, E4019, E4020, E4021, E4022, E4024, E4027, E5009, E5010, E5012 and E5013), and no meaning is
// invented for them. This is a snapshot: UJP adds codes without notice, so a miss means "not in the 2026-10-05
// catalogue", not "not an error code". The page's sha256 as retrieved is
// 246fda344dd256e511337b88956839cc8cc1ba378db872032ddc2f7e2a769d50.
func LookupErrorCode(namespace ErrorNamespace, code string) (UjpErrorCode, bool) {
	entry, ok := errorCodeIndex[namespace][code]
	return entry, ok
}

// ErrorCodes returns every entry D5 lists under namespace, in the page's order.
func ErrorCodes(namespace ErrorNamespace) []UjpErrorCode {
	return append([]UjpErrorCode(nil), catalogue(namespace)...)
}

// UjpError is a refusal by the UJP gateway, and the base of UjpTransportError, a request that could not be
// completed against it at all. ErrorCode is "" when the gateway did not return one recognizable, or the failure
// predates a response.
//
// A code means something only within the interface that raised it, so Namespace travels with ErrorCode and Known
// resolves the pair against D5. Where the interface is not known the code is not resolved at all: matching on
// the string alone would pick a meaning for it.
//
// ResponseBody is the raw response body, when there was one, so that nothing the gateway said is lost to what
// this library knows how to read.
type UjpError struct {
	// HTTPStatus is the HTTP status code, or -1 if the failure occurred before a response was received.
	HTTPStatus   int
	Namespace    ErrorNamespace
	ErrorCode    string
	ResponseBody string
	Message      string
	Cause        error
}

func (e *UjpError) Error() string { return e.Message }

// Unwrap returns the cause, when there is one.
func (e *UjpError) Unwrap() error { return e.Cause }

// Known is the catalogue entry for ErrorCode in Namespace, and false when either is absent or D5 lists no such
// code.
func (e *UjpError) Known() (UjpErrorCode, bool) {
	if e.Namespace == 0 || e.ErrorCode == "" {
		return UjpErrorCode{}, false
	}
	return LookupErrorCode(e.Namespace, e.ErrorCode)
}

// UjpTransportError is a gateway that could not be reached, or a response that could not be understood at all
// (network failure, timeout, non-JSON body, unexpected shape): everything short of a well-formed rejection.
// errors.As finds its UjpError too, as a Java catch of UjpException catches it.
//
// When a response did arrive but could not be read, HTTPStatus and ResponseBody carry it. For a send that is the
// dangerous case: an unreadable 2xx may mean the document was accepted, so the status of the document must be
// checked before it is submitted again.
type UjpTransportError struct {
	UjpError
}

// NewUjpTransportError is a failure before any response: HTTPStatus -1.
func NewUjpTransportError(message string, cause error) *UjpTransportError {
	return &UjpTransportError{UjpError{HTTPStatus: -1, Message: message, Cause: cause}}
}

// NewUnreadableResponseError is a response that arrived and could not be read.
func NewUnreadableResponseError(httpStatus int, namespace ErrorNamespace, responseBody, message string,
	cause error) *UjpTransportError {
	return &UjpTransportError{UjpError{HTTPStatus: httpStatus, Namespace: namespace, ResponseBody: responseBody,
		Message: message, Cause: cause}}
}

func (e *UjpTransportError) Error() string { return e.Message }

// Unwrap yields the UjpError within and the cause.
func (e *UjpTransportError) Unwrap() []error {
	if e.Cause == nil {
		return []error{&e.UjpError}
	}
	return []error{&e.UjpError, e.Cause}
}

// PreparedRequestExpiredError is a PreparedRequest whose time was up, refused by Send. Nothing was sent: prepare
// the request again, which reads the gateway's clock afresh, and have the new payload signed.
//
// The request is refused here rather than left to the gateway, which would answer E40122 for a requestTimestamp
// more than five minutes from its clock (D1 „Валидација на requestTimestamp"); an expired request has not been
// spent, so preparing again costs a signature and no more.
type PreparedRequestExpiredError struct {
	// Prepared is the request that expired, so a caller can prepare the same call again.
	Prepared *PreparedRequest
	Now      time.Time
}

func (e *PreparedRequestExpiredError) Error() string {
	return fmt.Sprintf("The prepared %s request expired at %s (now %s); nothing was sent, prepare it again",
		e.Prepared.Kind(), civil.FormatInstant(e.Prepared.ExpiresAt()), civil.FormatInstant(e.Now))
}

// ExpiresAt is when the request expired.
func (e *PreparedRequestExpiredError) ExpiresAt() time.Time {
	return e.Prepared.ExpiresAt()
}
