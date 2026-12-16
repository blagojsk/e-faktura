package transport

import (
	"errors"
	"testing"
	"time"
)

func TestUjpException_aKnownCodeInItsNamespaceResolvesToTheCatalogueEntry(t *testing.T) {
	e := &UjpError{HTTPStatus: 400, Namespace: JSONReceiver, ErrorCode: "E1020", ResponseBody: `{"raw":true}`,
		Message: "msg"}

	known, ok := e.Known()

	want := UjpErrorCode{Namespace: JSONReceiver, Code: "E1020", Meaning: "Invalid calculated totals"}
	if !ok || known != want {
		t.Errorf("known = %+v (%v), want %+v", known, ok, want)
	}
	if e.Namespace != JSONReceiver || e.ErrorCode != "E1020" || e.HTTPStatus != 400 {
		t.Errorf("e = %+v", e)
	}
	if e.ResponseBody != `{"raw":true}` {
		t.Errorf("responseBody = %s", e.ResponseBody)
	}
	if e.Error() != "msg" {
		t.Errorf("message = %s", e.Error())
	}
}

func TestUjpException_theSameCodeResolvesToADifferentMeaningInAnotherNamespace(t *testing.T) {
	e := &UjpError{HTTPStatus: 400, Namespace: EinvoiceAPI, ErrorCode: "E1020", Message: "msg"}

	known, ok := e.Known()

	if !ok || known.Meaning != "This certificate for this company already exists!" {
		t.Errorf("known = %+v (%v)", known, ok)
	}
}

func TestUjpException_anUnlistedCodeIsNotMappedToAGuess(t *testing.T) {
	e := &UjpError{HTTPStatus: 400, Namespace: JSONReceiver, ErrorCode: "E9999", ResponseBody: "body",
		Message: "msg"}

	if known, ok := e.Known(); ok {
		t.Errorf("known = %+v", known)
	}
	if e.ErrorCode != "E9999" || e.ResponseBody != "body" {
		t.Errorf("e = %+v", e)
	}
}

func TestUjpException_aCodeWithoutANamespaceIsNotResolved(t *testing.T) {
	e := &UjpError{HTTPStatus: 400, ErrorCode: "E1012", Message: "msg"}

	if e.ErrorCode != "E1012" {
		t.Errorf("errorCode = %s", e.ErrorCode)
	}
	if e.Namespace != 0 {
		t.Errorf("namespace = %v", e.Namespace)
	}
	if e.ResponseBody != "" {
		t.Errorf("responseBody = %q", e.ResponseBody)
	}
	if known, ok := e.Known(); ok {
		t.Errorf("known = %+v", known)
	}
}

func TestUjpException_aFailureBeforeAnyResponseCarriesNoCode(t *testing.T) {
	cause := errors.New("cause")
	failure := NewUjpTransportError("down", cause)

	if failure.HTTPStatus != -1 {
		t.Errorf("httpStatus = %d", failure.HTTPStatus)
	}
	if failure.ErrorCode != "" || failure.Namespace != 0 {
		t.Errorf("errorCode = %q, namespace = %v", failure.ErrorCode, failure.Namespace)
	}
	if known, ok := failure.Known(); ok {
		t.Errorf("known = %+v", known)
	}
	if failure.Cause == nil || failure.Cause.Error() != "cause" {
		t.Errorf("cause = %v", failure.Cause)
	}
	if !errors.Is(failure, cause) {
		t.Error("the cause is not found by errors.Is")
	}
	// A catch of UjpException catches a UjpTransportException, so errors.As finds the UjpError within.
	var ujp *UjpError
	if !errors.As(failure, &ujp) || ujp.Message != "down" {
		t.Errorf("errors.As found %+v", ujp)
	}
	if failure.Error() != "down" {
		t.Errorf("message = %s", failure.Error())
	}
}

func TestUjpException_theCauseIsKeptOnTheFourArgumentConstructor(t *testing.T) {
	cause := errors.New("cause")

	e := &UjpError{HTTPStatus: 500, ErrorCode: "E5001", Message: "msg", Cause: cause}

	if e.Cause != cause || errors.Unwrap(e) != cause {
		t.Errorf("cause = %v, unwrapped = %v", e.Cause, errors.Unwrap(e))
	}
}

// ---- Go-specific ----

func TestGo_aTransportErrorWithoutACauseUnwrapsToItsUjpErrorAlone(t *testing.T) {
	failure := NewUjpTransportError("down", nil)

	unwrapped := failure.Unwrap()

	if len(unwrapped) != 1 || unwrapped[0] != error(&failure.UjpError) {
		t.Errorf("unwrapped = %v", unwrapped)
	}
}

func TestGo_anUnreadableResponseCarriesWhatArrived(t *testing.T) {
	cause := errors.New("eof")

	failure := NewUnreadableResponseError(200, JSONReceiver, "not json", "unreadable", cause)

	if failure.HTTPStatus != 200 || failure.Namespace != JSONReceiver || failure.ResponseBody != "not json" {
		t.Errorf("failure = %+v", failure)
	}
	if failure.Error() != "unreadable" || !errors.Is(failure, cause) {
		t.Errorf("message = %s, cause found = %v", failure.Error(), errors.Is(failure, cause))
	}
}

func TestGo_preparedRequestExpiredErrorNamesWhenItExpired(t *testing.T) {
	request := rMust(newPreparedRequest(KindStatus, rPayload, rStartLocal, "", rPreparedAt))
	now := rPreparedAt.Add(5 * time.Minute)

	err := &PreparedRequestExpiredError{Prepared: request, Now: now}

	want := "The prepared STATUS request expired at 2026-01-05T11:04:00.250Z (now 2026-01-05T11:05:00.250Z); " +
		"nothing was sent, prepare it again"
	if err.Error() != want {
		t.Errorf("message = %s, want %s", err.Error(), want)
	}
	if !err.ExpiresAt().Equal(request.ExpiresAt()) {
		t.Errorf("expiresAt = %v", err.ExpiresAt())
	}
}

func TestGo_submissionStatusIsAndIsKnownTellTheTenCodesApart(t *testing.T) {
	if (SubmissionStatus{Code: StatusAccepted}).Is("") || !(SubmissionStatus{Code: StatusAccepted}).Is(StatusAccepted) {
		t.Error("Is does not match the served code alone")
	}
	if (SubmissionStatus{Code: "99"}).IsKnown() || !(SubmissionStatus{Code: StatusCorrective}).IsKnown() {
		t.Error("IsKnown does not tell the ten codes from others")
	}
}
