package transport

import (
	"bytes"
	"encoding/base64"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/internal/testsupport"
	"github.com/blagojsk/e-faktura/golang/model"
	"github.com/blagojsk/e-faktura/golang/serialization"
	"github.com/blagojsk/e-faktura/golang/signing"
)

// RecordingGateway's prepare and send: the same payloads as Client, the same checks before anything is
// recorded, and the same behavior after them as the one-call forms. Nothing here contacts a host.

func rCredential(t *testing.T, file string) signing.SigningCredential {
	t.Helper()
	credential, err := signing.LoadPkcs12File("../../testdata/keystores/"+file, []byte("changeit"))
	if err != nil {
		t.Fatal(err)
	}
	return credential
}

func rSignerOf(t *testing.T, credential signing.SigningCredential) *signing.JwsRs256Signer {
	t.Helper()
	signer, err := signing.NewJwsRs256Signer(credential.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

func rSign(t *testing.T, signer *signing.JwsRs256Signer, payload []byte) string {
	t.Helper()
	jws, err := signer.SignCompact(payload)
	if err != nil {
		t.Fatal(err)
	}
	return jws
}

func rPrepareSubmit(t *testing.T, g *RecordingGateway, document model.Document) *PreparedRequest {
	t.Helper()
	prepared, err := g.PrepareSubmit(rCtx, document)
	if err != nil {
		t.Fatal(err)
	}
	return prepared
}

func rPrepareStatus(t *testing.T, g *RecordingGateway, euid string) *PreparedRequest {
	t.Helper()
	prepared, err := g.PrepareStatus(rCtx, euid)
	if err != nil {
		t.Fatal(err)
	}
	return prepared
}

func rPrepareHistory(t *testing.T, g *RecordingGateway, euid string, dateFrom civil.Date) *PreparedRequest {
	t.Helper()
	prepared, err := g.PrepareStatusHistory(rCtx, euid, dateFrom)
	if err != nil {
		t.Fatal(err)
	}
	return prepared
}

// rSend sends prepared signed by signer with no certificate to check the signature against.
func rSend(t *testing.T, g *RecordingGateway, signer *signing.JwsRs256Signer, prepared *PreparedRequest) Answer {
	t.Helper()
	answer, err := g.Send(rCtx, prepared, rSign(t, signer, prepared.Payload()), nil)
	if err != nil {
		t.Fatal(err)
	}
	return answer
}

func rSendErr(t *testing.T, g *RecordingGateway, signer *signing.JwsRs256Signer, prepared *PreparedRequest) error {
	t.Helper()
	_, err := g.Send(rCtx, prepared, rSign(t, signer, prepared.Payload()), nil)
	return err
}

// ---- submit ----

func TestRecordingUjpGatewayPrepareSend_aPreparedSubmissionIsRecordedWhenItIsSent(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	signer := rSignerOf(t, rCredential(t, "test-signing-key.p12"))
	document := testsupport.SimpleInvoice()

	prepared := rPrepareSubmit(t, g, document)
	if !g.IsEmpty() {
		t.Error("preparing recorded something")
	}
	answer := rSend(t, g, signer, prepared)

	if want := rSerialize(t, document, rStartLocal); !bytes.Equal(prepared.Payload(), want) {
		t.Errorf("payload = %s, want %s", prepared.Payload(), want)
	}
	if prepared.DocTypeCode() != "100" {
		t.Errorf("docTypeCode = %s", prepared.DocTypeCode())
	}
	if prepared.RequestTimestamp() != rStartLocal {
		t.Errorf("requestTimestamp = %v", prepared.RequestTimestamp())
	}
	if !prepared.PreparedAt().Equal(rStart) {
		t.Errorf("preparedAt = %v, want %v", prepared.PreparedAt(), rStart)
	}
	if answer.Kind != KindSubmit || answer.Submission.Euid != rFirstEuid {
		t.Errorf("answer = %+v", answer)
	}
	recorded := rLast(t, g)
	if !reflect.DeepEqual(recorded.Document, document) {
		t.Error("the recorded document is not the one prepared")
	}
	if !bytes.Equal(recorded.Payload(), prepared.Payload()) {
		t.Error("the recorded payload is not the prepared one")
	}
	if recorded.RequestTimestamp != rStartLocal {
		t.Errorf("recorded requestTimestamp = %v", recorded.RequestTimestamp)
	}
	if g.Count() != 1 {
		t.Errorf("count = %d", g.Count())
	}
}

func TestRecordingUjpGatewayPrepareSend_theTwoStepFormRecordsWhatTheOneCallFormRecords(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	oneCall := rNewGateway(t, newRClock(rStart))
	signer := rSignerOf(t, rCredential(t, "test-signing-key.p12"))
	document := testsupport.SimpleInvoice()

	rSubmit(t, oneCall, document)
	prepared := rPrepareSubmit(t, g, document)
	rSend(t, g, signer, prepared)

	if got, want := rLast(t, g), rLast(t, oneCall); !reflect.DeepEqual(got, want) {
		t.Errorf("two-step recorded %v, one-call recorded %v", got, want)
	}
}

func TestRecordingUjpGatewayPrepareSend_aRequestRestoredFromJsonIsFoundAgainByItsPayload(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	signer := rSignerOf(t, rCredential(t, "test-signing-key.p12"))
	prepared := rPrepareSubmit(t, g, testsupport.SimpleInvoice())
	restored, err := PreparedRequestFromJSON(prepared.ToJSON())
	if err != nil {
		t.Fatal(err)
	}

	rSend(t, g, signer, restored)

	if g.Count() != 1 {
		t.Errorf("count = %d", g.Count())
	}
}

func TestRecordingUjpGatewayPrepareSend_aRepeatedHeaderIdIsRefusedAsE1023AtSend(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	signer := rSignerOf(t, rCredential(t, "test-signing-key.p12"))
	document := testsupport.SimpleInvoice()
	first := rPrepareSubmit(t, g, document)
	second := rPrepareSubmit(t, g, document)
	rSend(t, g, signer, first)

	err := rSendErr(t, g, signer, second)

	e := rUjpError(t, err)
	if e.ErrorCode != "E1023" || e.Namespace != JSONReceiver {
		t.Errorf("errorCode = %s, namespace = %v", e.ErrorCode, e.Namespace)
	}
	if g.Count() != 1 {
		t.Errorf("count = %d", g.Count())
	}
}

func TestRecordingUjpGatewayPrepareSend_acceptedButUnreadableAppliesToASend(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	signer := rSignerOf(t, rCredential(t, "test-signing-key.p12"))
	prepared := rPrepareSubmit(t, g, testsupport.SimpleInvoice())
	g.AcceptNextButFailToRead()

	err := rSendErr(t, g, signer, prepared)

	var transport *UjpTransportError
	if !errors.As(err, &transport) {
		t.Fatalf("error %v is not a transport failure", err)
	}
	if g.Count() != 1 {
		t.Errorf("count = %d", g.Count())
	}
}

func TestRecordingUjpGatewayPrepareSend_aFailureSetAfterPreparingRefusesTheSendAndRecordsNothing(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	signer := rSignerOf(t, rCredential(t, "test-signing-key.p12"))
	prepared := rPrepareSubmit(t, g, testsupport.SimpleInvoice())
	failure := &UjpError{HTTPStatus: 503, Namespace: JSONReceiver, ResponseBody: "down", Message: "down"}
	if err := g.FailWith(failure); err != nil {
		t.Fatal(err)
	}

	if err := rSendErr(t, g, signer, prepared); err != error(failure) {
		t.Errorf("send error = %v, want the failure itself", err)
	}
	if _, err := g.PrepareSubmit(rCtx, testsupport.SimpleInvoice()); err != error(failure) {
		t.Errorf("prepareSubmit error = %v, want the failure itself", err)
	}
	if _, err := g.PrepareStatus(rCtx, rFirstEuid); err != error(failure) {
		t.Errorf("prepareStatus error = %v, want the failure itself", err)
	}
	if !g.IsEmpty() {
		t.Error("something was recorded")
	}

	g.StopFailing()
	rSend(t, g, signer, prepared)
	if g.Count() != 1 {
		t.Errorf("count = %d", g.Count())
	}
}

func TestRecordingUjpGatewayPrepareSend_aSubmissionThisDoubleDidNotPrepareIsRefused(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	other := rNewGateway(t, newRClock(rStart))
	signer := rSignerOf(t, rCredential(t, "test-signing-key.p12"))
	foreign := rPrepareSubmit(t, other, testsupport.SimpleInvoice())
	own := rPrepareSubmit(t, g, testsupport.SimpleInvoice())
	g.Clear()

	err := rSendErr(t, g, signer, foreign)
	rIsInvalidArgument(t, err)
	rContains(t, err, "not prepared by this")
	rIsInvalidArgument(t, rSendErr(t, g, signer, own))
	if !g.IsEmpty() {
		t.Error("something was recorded")
	}
}

// ---- expiry and the JWS checks ----

func TestRecordingUjpGatewayPrepareSend_anExpiredRequestIsRefusedOnTheDoublesClockAndNothingIsRecorded(t *testing.T) {
	clock := newRClock(rStart)
	g := rNewGateway(t, clock)
	signer := rSignerOf(t, rCredential(t, "test-signing-key.p12"))
	prepared := rPrepareSubmit(t, g, testsupport.SimpleInvoice())
	jws := rSign(t, signer, prepared.Payload())

	clock.advance(4*time.Minute - time.Millisecond)
	if prepared.IsExpired(clock.now()) {
		t.Error("expired a millisecond early")
	}
	clock.advance(time.Millisecond)

	_, err := g.Send(rCtx, prepared, jws, nil)

	var expired *PreparedRequestExpiredError
	if !errors.As(err, &expired) {
		t.Fatalf("error %v is not an expiry", err)
	}
	if expired.Prepared != prepared {
		t.Error("the expiry does not carry the request")
	}
	if !g.IsEmpty() {
		t.Error("something was recorded")
	}
}

func TestRecordingUjpGatewayPrepareSend_aPayloadThatDiffersAHeaderThatIsWrongAndAMalformedTokenAreRefused(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	signer := rSignerOf(t, rCredential(t, "test-signing-key.p12"))
	prepared := rPrepareSubmit(t, g, testsupport.SimpleInvoice())
	other := rSign(t, signer, []byte("something else"))
	parts := strings.Split(rSign(t, signer, prepared.Payload()), ".")
	wrongHeader := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`)) + "." +
		parts[1] + "." + parts[2]

	_, err := g.Send(rCtx, prepared, other, nil)
	rIsInvalidArgument(t, err)
	rContains(t, err, "payload differs")
	_, err = g.Send(rCtx, prepared, wrongHeader, nil)
	rIsInvalidArgument(t, err)
	rContains(t, err, "header")
	_, err = g.Send(rCtx, prepared, "a.b", nil)
	rIsInvalidArgument(t, err)
	rContains(t, err, "malformed")
	if !g.IsEmpty() {
		t.Error("something was recorded")
	}
}

// The Java case send(checked, "a.b.c", null) expects a NullPointerException for the null certificate; in Go a nil
// certificate is "check no signature", so that final case has no equivalent and is dropped.
func TestRecordingUjpGatewayPrepareSend_noSignatureIsVerifiedUnlessACertificateIsGiven(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	credential := rCredential(t, "test-signing-key.p12")
	signer := rSignerOf(t, credential)
	otherSigner := rSignerOf(t, rCredential(t, "test-signing-key-2.p12"))
	unchecked := rPrepareSubmit(t, g, testsupport.SimpleInvoice())
	second := rInvoiceWithID("2")

	rSend(t, g, otherSigner, unchecked)
	checked := rPrepareSubmit(t, g, second)

	if g.Count() != 1 {
		t.Errorf("count = %d", g.Count())
	}
	_, err := g.Send(rCtx, checked, rSign(t, otherSigner, checked.Payload()), credential.CertificateChain[0])
	var signingErr *signing.SigningError
	if !errors.As(err, &signingErr) {
		t.Fatalf("error %v is not a signing error", err)
	}
	if g.Count() != 1 {
		t.Errorf("count = %d", g.Count())
	}
	if _, err := g.Send(rCtx, checked, rSign(t, signer, checked.Payload()), credential.CertificateChain[0]); err != nil {
		t.Fatal(err)
	}
	if g.Count() != 2 {
		t.Errorf("count = %d", g.Count())
	}
}

// ---- status and history ----

func TestRecordingUjpGatewayPrepareSend_aPreparedStatusIsAnsweredFromWhatWasRecorded(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	signer := rSignerOf(t, rCredential(t, "test-signing-key.p12"))
	receipt := rSubmit(t, g, testsupport.SimpleInvoice())
	rSetStatus(t, g, receipt.Euid, StatusAccepted)

	prepared := rPrepareStatus(t, g, receipt.Euid)
	answer := rSend(t, g, signer, prepared)

	want := `{"requestTimestamp":"2026-01-05T12:00:00","euid":"` + rFirstEuid + `"}`
	if string(prepared.Payload()) != want {
		t.Errorf("payload = %s, want %s", prepared.Payload(), want)
	}
	if answer.Kind != KindStatus {
		t.Errorf("kind = %v", answer.Kind)
	}
	if answer.Status.Code != StatusAccepted {
		t.Errorf("code = %s", answer.Status.Code)
	}
	if !reflect.DeepEqual(answer.Status, rStatus(t, g, receipt.Euid)) {
		t.Errorf("status = %+v, want %+v", answer.Status, rStatus(t, g, receipt.Euid))
	}
}

func TestRecordingUjpGatewayPrepareSend_aPreparedHistoryIsFilteredByItsDateFrom(t *testing.T) {
	clock := newRClock(rStart)
	g := rNewGateway(t, clock)
	signer := rSignerOf(t, rCredential(t, "test-signing-key.p12"))
	receipt := rSubmit(t, g, testsupport.SimpleInvoice())
	clock.advance(48 * time.Hour)
	rSetStatus(t, g, receipt.Euid, StatusAccepted)
	laterDay := civil.DateOf(2026, time.January, 6)

	all := rPrepareHistory(t, g, receipt.Euid, civil.Date{})
	since := rPrepareHistory(t, g, receipt.Euid, laterDay)
	everything := rSend(t, g, signer, all)
	filtered := rSend(t, g, signer, since)

	if !strings.Contains(string(since.Payload()), `"dateFrom":"2026-01-06"`) {
		t.Errorf("payload = %s", since.Payload())
	}
	if strings.Contains(string(all.Payload()), "dateFrom") {
		t.Errorf("payload = %s", all.Payload())
	}
	if everything.Kind != KindStatusHistory || filtered.Kind != KindStatusHistory {
		t.Errorf("kinds = %v, %v", everything.Kind, filtered.Kind)
	}
	if len(everything.History) != 2 ||
		!reflect.DeepEqual(everything.History, rHistory(t, g, receipt.Euid, civil.Date{})) {
		t.Errorf("everything = %+v", everything.History)
	}
	if len(filtered.History) != 1 || !reflect.DeepEqual(filtered.History, rHistory(t, g, receipt.Euid, laterDay)) {
		t.Errorf("filtered = %+v", filtered.History)
	}
}

func TestRecordingUjpGatewayPrepareSend_anUnknownEuidIsRefusedWithTheCataloguesCodesAtSend(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	signer := rSignerOf(t, rCredential(t, "test-signing-key.p12"))
	status := rPrepareStatus(t, g, rUnknownEuid)
	history := rPrepareHistory(t, g, rUnknownEuid, civil.Date{})

	if e := rUjpError(t, rSendErr(t, g, signer, status)); e.ErrorCode != "E1018" {
		t.Errorf("status errorCode = %s", e.ErrorCode)
	}
	if e := rUjpError(t, rSendErr(t, g, signer, history)); e.ErrorCode != "E1019" {
		t.Errorf("history errorCode = %s", e.ErrorCode)
	}
}

func TestRecordingUjpGatewayPrepareSend_aBlankEuidIsRefusedAtPrepare(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))

	_, err := g.PrepareStatus(rCtx, " ")
	rIsInvalidArgument(t, err)
	_, err = g.PrepareStatusHistory(rCtx, "", civil.Date{})
	rIsInvalidArgument(t, err)
	_, err = g.PrepareSubmit(rCtx, model.Document{})
	rIsInvalidArgument(t, err)
	_, err = g.Send(rCtx, nil, "a.b.c", nil)
	rIsInvalidArgument(t, err)
}

func TestRecordingUjpGatewayPrepareSend_aStatusPayloadThatIsNotJsonIsRefusedAtSend(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	signer := rSignerOf(t, rCredential(t, "test-signing-key.p12"))
	bogus := rMust(newPreparedRequest(KindStatus, []byte("not json"), rStartLocal, "", rStart))

	err := rSendErr(t, g, signer, bogus)

	rIsInvalidArgument(t, err)
	rContains(t, err, "not a status request")
}

// ---- Go-specific ----

func TestGo_recordingGatewaySendRefusesAStatusHistoryPayloadThatIsNotJson(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	signer := rSignerOf(t, rCredential(t, "test-signing-key.p12"))
	bogus := rMust(newPreparedRequest(KindStatusHistory, []byte("not json"), rStartLocal, "", rStart))

	err := rSendErr(t, g, signer, bogus)

	rIsInvalidArgument(t, err)
	rContains(t, err, "not a status request")
}

func TestGo_recordingGatewayPrepareSubmitRefusalOfTheSerializerRecordsNothing(t *testing.T) {
	g := rMust(NewRecordingGatewayWithClock(rRefusingSerializer{}, newRClock(rStart).now))

	if _, err := g.PrepareSubmit(rCtx, testsupport.SimpleInvoice()); err == nil {
		t.Fatal("no refusal")
	}
	if !g.IsEmpty() {
		t.Error("something was recorded")
	}
}

func TestGo_recordingGatewayDefaultClockPrepares(t *testing.T) {
	g := rMust(NewRecordingGateway(serialization.NewUjpJSONSerializer()))

	prepared := rPrepareStatus(t, g, rFirstEuid)

	if prepared.Kind() != KindStatus || prepared.IsExpired(time.Now()) {
		t.Errorf("prepared = %v", prepared)
	}
}

func TestGo_recordingGatewaySendRefusesAJwsWhoseHeaderOrPayloadCannotBeRead(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	prepared := rPrepareStatus(t, g, rFirstEuid)
	encode := func(text string) string { return base64.RawURLEncoding.EncodeToString([]byte(text)) }
	payload := encode(string(prepared.Payload()))

	for name, tc := range map[string]struct {
		jws  string
		part string
	}{
		"a header that is not base64url": {"!!!." + payload + ".c2ln", "not base64url JSON"},
		"a header that is not JSON":      {encode("nonsense") + "." + payload + ".c2ln", "not base64url JSON"},
		"a header that is not an object": {encode("[]") + "." + payload + ".c2ln", "not a JSON object"},
		"a typ that is not JWT":          {encode(`{"alg":"RS256","typ":"JWS"}`) + "." + payload + ".c2ln", "'typ'"},
		"an alg that is missing":         {encode(`{"typ":"JWT"}`) + "." + payload + ".c2ln", "'alg'"},
		"a member the library does not write": {encode(`{"alg":"RS256","typ":"JWT","kid":"k"}`) + "." + payload +
			".c2ln", "'kid'"},
		"a payload that is not base64url": {encode(`{"alg":"RS256","typ":"JWT"}`) + ".!!!.c2ln", "not base64url"},
		"a token with an empty part":      {encode(`{"alg":"RS256","typ":"JWT"}`) + "." + payload + ".", "malformed"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := g.Send(rCtx, prepared, tc.jws, nil)

			rIsInvalidArgument(t, err)
			rContains(t, err, tc.part)
		})
	}
}

func TestGo_recordingGatewaySendAcceptsAHeaderWithTheChainMember(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	credential := rCredential(t, "test-signing-key.p12")
	signer, err := signing.NewJwsRs256SignerWithChain(credential.PrivateKey, credential.CertificateChain)
	if err != nil {
		t.Fatal(err)
	}
	prepared := rPrepareStatus(t, g, rFirstEuid)

	_, err = g.Send(rCtx, prepared, rSign(t, signer, prepared.Payload()), credential.CertificateChain[0])

	// The header is accepted (x5c is a member the library writes); the answer is the double's refusal of an
	// euid it did not record.
	if e := rUjpError(t, err); e.ErrorCode != "E1018" {
		t.Errorf("error = %v", err)
	}
}

func TestGo_recordingGatewayPrepareStatusHistoryFailsWhileAFailureIsSet(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	failure := &UjpError{HTTPStatus: 503, Message: "down"}
	if err := g.FailWith(failure); err != nil {
		t.Fatal(err)
	}

	if _, err := g.PrepareStatusHistory(rCtx, rFirstEuid, civil.Date{}); err != error(failure) {
		t.Errorf("error = %v, want the failure itself", err)
	}
}
