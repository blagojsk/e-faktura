package transport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	efaktura "github.com/blagojsk/e-faktura/golang"
	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/internal/refusal"
	"github.com/blagojsk/e-faktura/golang/internal/testsupport"
	"github.com/blagojsk/e-faktura/golang/model"
	"github.com/blagojsk/e-faktura/golang/serialization"
)

// RecordingGateway on a fixed clock and the shipped serializer. Nothing here signs, opens a socket or sleeps, and
// nothing contacts a UJP host.

var rSkopje = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Skopje")
	if err != nil {
		panic(err)
	}
	return loc
}()

// rStart is 12:00:00 in Skopje, which is UTC+1 in January.
var rStart = time.Date(2026, 1, 5, 11, 0, 0, 789_000_000, time.UTC)

var rStartLocal = civil.MustParseDateTime("2026-01-05T12:00:00")

const (
	rFirstEuid   = "00000000-0000-7000-8000-000000000001"
	rSecondEuid  = "00000000-0000-7000-8000-000000000002"
	rUnknownEuid = "00000000-0000-7000-8000-0000000000ff"
)

var rCtx = context.Background()

// rClock is a clock a test moves by hand, so the times of successive status changes differ. It reads in Skopje.
type rClock struct {
	mu      sync.Mutex
	instant time.Time
}

func newRClock(instant time.Time) *rClock { return &rClock{instant: instant} }

func (c *rClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.instant = c.instant.Add(d)
}

func (c *rClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.instant.In(rSkopje)
}

// rMust returns v, or panics with err: a fixture that does not build is a broken test.
func rMust[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func rNewGateway(t *testing.T, clock *rClock) *RecordingGateway {
	t.Helper()
	return rMust(NewRecordingGatewayWithClock(serialization.NewUjpJSONSerializer(), clock.now))
}

func rInvoiceWithID(id string) model.Document {
	header := testsupport.Must(model.NewHeader("INV-"+id, id, testsupport.Date)).WithTurnoverDate(testsupport.Date)
	return testsupport.Must(testsupport.Invoice().
		Header(header).
		Payment(model.PaymentOf(model.P12)).
		Line(testsupport.ConsultingHour("2")).
		Build())
}

// rSubmit submits and fails the test on a refusal.
func rSubmit(t *testing.T, g *RecordingGateway, document model.Document) SubmissionResult {
	t.Helper()
	return rMust(g.Submit(rCtx, document))
}

func rSubmitErr(g *RecordingGateway, document model.Document) error {
	_, err := g.Submit(rCtx, document)
	return err
}

func rStatus(t *testing.T, g *RecordingGateway, euid string) SubmissionStatus {
	t.Helper()
	status, err := g.Status(rCtx, euid)
	if err != nil {
		t.Fatal(err)
	}
	return status
}

func rHistory(t *testing.T, g *RecordingGateway, euid string, dateFrom civil.Date) []StatusChange {
	t.Helper()
	history, err := g.StatusHistory(rCtx, euid, dateFrom)
	if err != nil {
		t.Fatal(err)
	}
	return history
}

func rSetStatus(t *testing.T, g *RecordingGateway, euid, code string) {
	t.Helper()
	if err := g.SetStatus(euid, code); err != nil {
		t.Fatal(err)
	}
}

func rLast(t *testing.T, g *RecordingGateway) RecordedSubmission {
	t.Helper()
	last, ok := g.Last()
	if !ok {
		t.Fatal("nothing was recorded")
	}
	return last
}

func rDecimalIs(t *testing.T, name string, got decimal.Decimal, want string) {
	t.Helper()
	if !got.Defined() || got.Cmp(decimal.MustParse(want)) != 0 {
		t.Errorf("%s = %v, want %s", name, got, want)
	}
}

func rUjpError(t *testing.T, err error) *UjpError {
	t.Helper()
	var ujp *UjpError
	if !errors.As(err, &ujp) {
		t.Fatalf("error %v (%T) is not a UjpError", err, err)
	}
	return ujp
}

func rIsInvalidArgument(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, efaktura.ErrInvalidArgument) {
		t.Errorf("error %v is not an invalid-argument refusal", err)
	}
}

func rContains(t *testing.T, err error, part string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want one containing %q", part)
	}
	if !strings.Contains(err.Error(), part) {
		t.Errorf("error %q does not contain %q", err.Error(), part)
	}
}

func rSerialize(t *testing.T, document model.Document, at civil.DateTime) []byte {
	t.Helper()
	return rMust(serialization.NewUjpJSONSerializer().Serialize(document, at))
}

// ---- submit ----

func TestRecordingUjpGateway_theFirstSubmissionIsIssuedTheFirstEuidAndRecorded(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	document := testsupport.SimpleInvoice()

	result := rSubmit(t, g, document)

	if result.Euid != rFirstEuid {
		t.Errorf("euid = %s", result.Euid)
	}
	if result.Status == nil || *result.Status != 200 {
		t.Errorf("status = %v", result.Status)
	}
	if result.QrLink != "https://recording.invalid/qr/"+rFirstEuid {
		t.Errorf("qrLink = %s", result.QrLink)
	}
	if !result.Timestamp.Equal(rStart) {
		t.Errorf("timestamp = %v, want %v", result.Timestamp, rStart)
	}
	if !strings.Contains(result.ResponseBody, "\"euid\":\""+rFirstEuid+"\"") {
		t.Errorf("responseBody = %s", result.ResponseBody)
	}
	if g.Count() != 1 || g.IsEmpty() {
		t.Errorf("count = %d, empty = %v", g.Count(), g.IsEmpty())
	}
	recorded := rLast(t, g)
	if recorded.Euid != rFirstEuid {
		t.Errorf("recorded euid = %s", recorded.Euid)
	}
	if !reflect.DeepEqual(recorded.Document, document) {
		t.Error("the recorded document is not the one submitted")
	}
	if submitted := g.Submitted(); len(submitted) != 1 || !reflect.DeepEqual(submitted[0], recorded) {
		t.Errorf("submitted = %v, want exactly %v", submitted, recorded)
	}
}

func TestRecordingUjpGateway_thePayloadIsWhatTheSerializerMakesOfTheDocumentAtTheClocksSecond(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	document := testsupport.SimpleInvoice()

	rSubmit(t, g, document)

	recorded := rLast(t, g)
	if recorded.RequestTimestamp != rStartLocal {
		t.Errorf("requestTimestamp = %v, want %v", recorded.RequestTimestamp, rStartLocal)
	}
	if want := string(rSerialize(t, document, rStartLocal)); recorded.PayloadText() != want {
		t.Errorf("payload = %s, want %s", recorded.PayloadText(), want)
	}
	if !strings.Contains(recorded.PayloadText(), "2026-01-05T12:00:00") {
		t.Errorf("payload does not carry the timestamp: %s", recorded.PayloadText())
	}
}

func TestRecordingUjpGateway_theDefaultClockIsTheSystemClockInSkopje(t *testing.T) {
	onSystemClock := rMust(NewRecordingGateway(serialization.NewUjpJSONSerializer()))
	before := civil.DateTimeOfTime(time.Now().In(rSkopje)).TruncateToSeconds()

	rSubmit(t, onSystemClock, testsupport.SimpleInvoice())

	after := civil.DateTimeOfTime(time.Now().In(rSkopje))
	got := rLast(t, onSystemClock).RequestTimestamp
	if got.Before(before) || after.Before(got) {
		t.Errorf("requestTimestamp %v is not between %v and %v", got, before, after)
	}
}

func TestRecordingUjpGateway_theIssuedEuidNamesTheDocumentInAStornoReference(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	euid := rSubmit(t, g, testsupport.SimpleInvoice()).Euid

	reference := rMust(model.NewReference(model.RefST, testsupport.Date, euid))
	header := testsupport.Must(model.NewHeader("INV-2026-0002", "2", testsupport.Date)).
		WithTurnoverDate(testsupport.Date)
	storno := rMust(testsupport.Invoice().
		Header(header).
		Mode(rMust(model.NewStorno(model.S1, ""))).
		Reference(reference).
		Payment(model.PaymentOf(model.P12)).
		Line(testsupport.ConsultingHour("2")).
		Build())

	if got := rSubmit(t, g, storno).Euid; got != rSecondEuid {
		t.Errorf("euid = %s, want %s", got, rSecondEuid)
	}
}

func TestRecordingUjpGateway_theSameSellerAndHeaderIdIsRefusedAsADuplicate(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	rSubmit(t, g, testsupport.SimpleInvoice())

	err := rSubmitErr(g, testsupport.SimpleInvoice())

	e := rUjpError(t, err)
	var transport *UjpTransportError
	if errors.As(err, &transport) {
		t.Error("a duplicate is a refusal, not a transport failure")
	}
	if e.Namespace != JSONReceiver {
		t.Errorf("namespace = %v", e.Namespace)
	}
	if e.ErrorCode != "E1023" {
		t.Errorf("errorCode = %s", e.ErrorCode)
	}
	if e.Message != "Invoice already exists for that ID" || e.Error() != e.Message {
		t.Errorf("message = %s", e.Message)
	}
	if e.HTTPStatus != 400 {
		t.Errorf("httpStatus = %d", e.HTTPStatus)
	}
	known, ok := e.Known()
	if !ok {
		t.Fatal("the code is not known")
	}
	if known.Meaning != "Invoice already exists for that ID" {
		t.Errorf("meaning = %s", known.Meaning)
	}
	status, ok := ErrorStatusFromResponseBody(e.ResponseBody)
	if !ok || status.ErrorCode != "E1023" {
		t.Errorf("response body %s does not carry E1023", e.ResponseBody)
	}
	if g.Count() != 1 {
		t.Errorf("count = %d", g.Count())
	}
}

func TestRecordingUjpGateway_aDifferentHeaderIdIsAccepted(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	rSubmit(t, g, testsupport.SimpleInvoice())

	second := rSubmit(t, g, rInvoiceWithID("2"))

	if second.Euid != rSecondEuid {
		t.Errorf("euid = %s", second.Euid)
	}
	if g.Count() != 2 {
		t.Errorf("count = %d", g.Count())
	}
}

func TestRecordingUjpGateway_aDuplicateDoesNotConsumeAnEuid(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	rSubmit(t, g, testsupport.SimpleInvoice())
	rUjpError(t, rSubmitErr(g, testsupport.SimpleInvoice()))

	if got := rSubmit(t, g, rInvoiceWithID("2")).Euid; got != rSecondEuid {
		t.Errorf("euid = %s, want %s", got, rSecondEuid)
	}
}

// rRefusingSerializer refuses every document, as a serializer whose format cannot express it would.
type rRefusingSerializer struct{}

func (rRefusingSerializer) Serialize(model.Document, civil.DateTime) ([]byte, error) {
	return nil, refusal.State("cannot be written")
}

func (rRefusingSerializer) ContentType() string { return "application/json" }

func TestRecordingUjpGateway_aRefusalOfTheSerializerRecordsNothing(t *testing.T) {
	refusing := rMust(NewRecordingGatewayWithClock(rRefusingSerializer{}, newRClock(rStart).now))

	err := rSubmitErr(refusing, testsupport.SimpleInvoice())

	if !errors.Is(err, efaktura.ErrIllegalState) {
		t.Errorf("error = %v, want the serializer's illegal-state refusal", err)
	}
	if !refusing.IsEmpty() {
		t.Error("something was recorded")
	}
}

// ---- accepted but unreadable ----

func TestRecordingUjpGateway_anAcceptedButUnreadableAnswerIsATransportFailureAndTheDocumentIsRecorded(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	g.AcceptNextButFailToRead()

	err := rSubmitErr(g, testsupport.SimpleInvoice())

	var transport *UjpTransportError
	if !errors.As(err, &transport) {
		t.Fatalf("error %v is not a transport failure", err)
	}
	if transport.HTTPStatus != 200 {
		t.Errorf("httpStatus = %d", transport.HTTPStatus)
	}
	if transport.Namespace != JSONReceiver {
		t.Errorf("namespace = %v", transport.Namespace)
	}
	if want := "UJP gateway returned a response that is not a JSON object (HTTP 200)"; transport.Message != want {
		t.Errorf("message = %s", transport.Message)
	}
	if g.Count() != 1 {
		t.Errorf("count = %d", g.Count())
	}
	if got := rStatus(t, g, rFirstEuid).Code; got != StatusSent {
		t.Errorf("status = %s", got)
	}
}

func TestRecordingUjpGateway_afterAnUnreadableAnswerAResubmitIsADuplicate(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	g.AcceptNextButFailToRead()
	var transport *UjpTransportError
	if err := rSubmitErr(g, testsupport.SimpleInvoice()); !errors.As(err, &transport) {
		t.Fatalf("error %v is not a transport failure", err)
	}

	err := rSubmitErr(g, testsupport.SimpleInvoice())

	if e := rUjpError(t, err); e.ErrorCode != "E1023" {
		t.Errorf("errorCode = %s", e.ErrorCode)
	}
	if g.Count() != 1 {
		t.Errorf("count = %d", g.Count())
	}
}

func TestRecordingUjpGateway_theUnreadableModeIsOneShot(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	g.AcceptNextButFailToRead()
	var transport *UjpTransportError
	if err := rSubmitErr(g, testsupport.SimpleInvoice()); !errors.As(err, &transport) {
		t.Fatalf("error %v is not a transport failure", err)
	}

	if got := rSubmit(t, g, rInvoiceWithID("2")).Euid; got != rSecondEuid {
		t.Errorf("euid = %s, want %s", got, rSecondEuid)
	}
}

// ---- FailWith ----

func TestRecordingUjpGateway_failWithMakesEveryCallThrowItAndRecordsNothing(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	euid := rSubmit(t, g, testsupport.SimpleInvoice()).Euid
	failure := &UjpError{HTTPStatus: 503, Namespace: EinvoiceAPI, ErrorCode: "E5000", ResponseBody: "{}",
		Message: "down"}

	if err := g.FailWith(failure); err != nil {
		t.Fatal(err)
	}

	if err := rSubmitErr(g, rInvoiceWithID("2")); err != error(failure) {
		t.Errorf("submit error = %v, want the failure itself", err)
	}
	if _, err := g.Status(rCtx, euid); err != error(failure) {
		t.Errorf("status error = %v, want the failure itself", err)
	}
	if _, err := g.StatusHistory(rCtx, euid, civil.Date{}); err != error(failure) {
		t.Errorf("statusHistory error = %v, want the failure itself", err)
	}
	if g.Count() != 1 {
		t.Errorf("count = %d", g.Count())
	}
}

func TestRecordingUjpGateway_stopFailingRestoresTheCalls(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	failure := &UjpError{HTTPStatus: 503, ErrorCode: "E5000", Message: "down"}
	if err := g.FailWith(failure); err != nil {
		t.Fatal(err)
	}
	if err := rSubmitErr(g, testsupport.SimpleInvoice()); err != error(failure) {
		t.Fatalf("submit error = %v, want the failure itself", err)
	}

	g.StopFailing()

	if got := rSubmit(t, g, testsupport.SimpleInvoice()).Euid; got != rFirstEuid {
		t.Errorf("euid = %s", got)
	}
	if got := rStatus(t, g, rFirstEuid).Code; got != StatusSent {
		t.Errorf("status = %s", got)
	}
	if got := rHistory(t, g, rFirstEuid, civil.Date{}); len(got) != 1 {
		t.Errorf("history = %v", got)
	}
}

// ---- status ----

func TestRecordingUjpGateway_aFreshSubmissionIsSentAndCarriesTheDocumentsFacts(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	euid := rSubmit(t, g, testsupport.SimpleInvoice()).Euid

	status := rStatus(t, g, euid)

	if status.Code != "01" {
		t.Errorf("code = %s", status.Code)
	}
	if status.Name != "Испратена (Нова)" {
		t.Errorf("name = %s", status.Name)
	}
	if !status.IsKnown() {
		t.Error("the code is not known")
	}
	if status.Euid != euid {
		t.Errorf("euid = %s", status.Euid)
	}
	if status.DocNumber != "INV-2026-0001" {
		t.Errorf("docNumber = %s", status.DocNumber)
	}
	if status.DocType != "100" {
		t.Errorf("docType = %s", status.DocType)
	}
	if status.DocTypeName != model.Invoice.UjpName() {
		t.Errorf("docTypeName = %s", status.DocTypeName)
	}
	if status.DocDate != testsupport.Date {
		t.Errorf("docDate = %v", status.DocDate)
	}
	if !status.DocDeliveryDate.IsZero() {
		t.Errorf("docDeliveryDate = %v", status.DocDeliveryDate)
	}
	for name, got := range map[string]string{
		"sellerTin": status.SellerTin, "senderTin": status.SenderTin,
	} {
		if got != "4030012345678" {
			t.Errorf("%s = %s", name, got)
		}
	}
	for name, got := range map[string]string{
		"buyerTin": status.BuyerTin, "receiverTin": status.ReceiverTin,
	} {
		if got != "4057098765432" {
			t.Errorf("%s = %s", name, got)
		}
	}
	rDecimalIs(t, "netAmount", status.NetAmount, "200")
	rDecimalIs(t, "vatAmount", status.VatAmount, "36")
	rDecimalIs(t, "grossAmountRounded", status.GrossAmountRounded, "236")
	rDecimalIs(t, "advanceAmount", status.AdvanceAmount, "0")
	rDecimalIs(t, "finalAmount", status.FinalAmount, "236")
	if status.Comment != "" || status.CancelComment != "" {
		t.Errorf("comment = %q, cancelComment = %q", status.Comment, status.CancelComment)
	}
	if status.VoidReason != nil || status.RejectReason != nil || status.CorrectionReason != nil {
		t.Errorf("reasons = %v %v %v", status.VoidReason, status.RejectReason, status.CorrectionReason)
	}
	if status.ResponseBody != "" {
		t.Errorf("responseBody = %q", status.ResponseBody)
	}
}

func TestRecordingUjpGateway_theDeliveryDateAndANaturalPersonBuyerAreCarried(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	delivery := civil.DateOf(2026, time.September, 1)
	header := rMust(testsupport.Header().WithDelivery(delivery, ""))
	document := rMust(model.NewDocumentBuilder(model.NaturalPersonInvoice).
		Header(header).
		Seller(testsupport.Seller()).
		Buyer(testsupport.NaturalPersonBuyer()).
		Line(testsupport.ConsultingHour("1")).
		Build())
	euid := rSubmit(t, g, document).Euid

	status := rStatus(t, g, euid)

	if status.DocType != "170" {
		t.Errorf("docType = %s", status.DocType)
	}
	if status.DocDeliveryDate != delivery {
		t.Errorf("docDeliveryDate = %v", status.DocDeliveryDate)
	}
	if status.BuyerTin != "" || status.ReceiverTin != "" {
		t.Errorf("buyerTin = %q, receiverTin = %q", status.BuyerTin, status.ReceiverTin)
	}
	if status.SellerTin != "4030012345678" {
		t.Errorf("sellerTin = %s", status.SellerTin)
	}
}

func TestRecordingUjpGateway_setStatusChangesTheCurrentStatusAndAppendsToTheHistoryAtTheClocksTime(t *testing.T) {
	clock := newRClock(rStart)
	g := rNewGateway(t, clock)
	euid := rSubmit(t, g, testsupport.SimpleInvoice()).Euid
	clock.advance(48*time.Hour + 5*time.Second)

	rSetStatus(t, g, euid, "04")

	status := rStatus(t, g, euid)
	if status.Code != "04" {
		t.Errorf("code = %s", status.Code)
	}
	if status.Name != "Автоматски прифатена" {
		t.Errorf("name = %s", status.Name)
	}
	want := []StatusChange{
		{Euid: euid, NewStatusCode: "01", NewStatusName: "Испратена (Нова)", Timestamp: rStartLocal},
		{Euid: euid, OldStatusCode: "01", OldStatusName: "Испратена (Нова)", NewStatusCode: "04",
			NewStatusName: "Автоматски прифатена", Timestamp: civil.MustParseDateTime("2026-01-07T12:00:05")},
	}
	if got := rHistory(t, g, euid, civil.Date{}); !reflect.DeepEqual(got, want) {
		t.Errorf("history = %+v\nwant      %+v", got, want)
	}
}

func TestRecordingUjpGateway_everyOneOfTheTenCodesHasItsMacedonianName(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	euid := rSubmit(t, g, testsupport.SimpleInvoice()).Euid
	var names []string

	for _, code := range []string{"00", "01", "03", "04", "05", "07", "09", "10", "12", "13"} {
		rSetStatus(t, g, euid, code)
		names = append(names, rStatus(t, g, euid).Name)
	}

	want := []string{"Нацрт", "Испратена (Нова)", "Прифатена", "Автоматски прифатена", "Одбиена", "Сторнирана",
		"Корегирана", "Евидентирана", "Сторно", "Корективна"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("names = %v, want %v", names, want)
	}
}

func TestRecordingUjpGateway_aCodeOutsideTheTenHasNoNameUnlessOneIsStated(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	euid := rSubmit(t, g, testsupport.SimpleInvoice()).Euid

	rSetStatus(t, g, euid, "99")
	if got := rStatus(t, g, euid).Name; got != "" {
		t.Errorf("name = %q", got)
	}
	if rStatus(t, g, euid).IsKnown() {
		t.Error("99 is not one of the ten")
	}

	if err := g.SetStatusNamed(euid, "98", "Нов статус"); err != nil {
		t.Fatal(err)
	}
	if got := rStatus(t, g, euid).Code; got != "98" {
		t.Errorf("code = %s", got)
	}
	if got := rStatus(t, g, euid).Name; got != "Нов статус" {
		t.Errorf("name = %s", got)
	}
}

func TestRecordingUjpGateway_nothingAdvancesByItselfWhateverTheTime(t *testing.T) {
	clock := newRClock(rStart)
	g := rNewGateway(t, clock)
	euid := rSubmit(t, g, testsupport.SimpleInvoice()).Euid

	clock.advance(365 * 24 * time.Hour)

	if got := rStatus(t, g, euid).Code; got != "01" {
		t.Errorf("code = %s", got)
	}
	if got := rHistory(t, g, euid, civil.Date{}); len(got) != 1 {
		t.Errorf("history = %v", got)
	}
}

// ---- statusHistory ----

func TestRecordingUjpGateway_theHistoryStartsWithTheNullToSentEntryOfTheSubmission(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	euid := rSubmit(t, g, testsupport.SimpleInvoice()).Euid

	want := []StatusChange{
		{Euid: euid, NewStatusCode: "01", NewStatusName: "Испратена (Нова)", Timestamp: rStartLocal},
	}
	if got := rHistory(t, g, euid, civil.Date{}); !reflect.DeepEqual(got, want) {
		t.Errorf("history = %+v, want %+v", got, want)
	}
}

func TestRecordingUjpGateway_theHistoryIsFilteredToTheDatesOnOrAfterDateFrom(t *testing.T) {
	clock := newRClock(rStart)
	g := rNewGateway(t, clock)
	euid := rSubmit(t, g, testsupport.SimpleInvoice()).Euid
	clock.advance(48 * time.Hour)
	rSetStatus(t, g, euid, "04")

	codes := func(from civil.Date) []string {
		var result []string
		for _, change := range rHistory(t, g, euid, from) {
			result = append(result, change.NewStatusCode)
		}
		return result
	}

	if got := codes(civil.Date{}); len(got) != 2 {
		t.Errorf("without dateFrom: %v", got)
	}
	if got := codes(civil.DateOf(2026, time.January, 5)); len(got) != 2 {
		t.Errorf("from 5 January: %v", got)
	}
	if got := codes(civil.DateOf(2026, time.January, 6)); !reflect.DeepEqual(got, []string{"04"}) {
		t.Errorf("from 6 January: %v", got)
	}
	if got := codes(civil.DateOf(2026, time.January, 7)); !reflect.DeepEqual(got, []string{"04"}) {
		t.Errorf("from 7 January: %v", got)
	}
	if got := codes(civil.DateOf(2026, time.January, 8)); len(got) != 0 {
		t.Errorf("from 8 January: %v", got)
	}
}

func TestRecordingUjpGateway_theHistoriesOfTwoDocumentsAreKeptApart(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	first := rSubmit(t, g, testsupport.SimpleInvoice()).Euid
	second := rSubmit(t, g, rInvoiceWithID("2")).Euid

	rSetStatus(t, g, second, "05")

	if got := rHistory(t, g, first, civil.Date{}); len(got) != 1 {
		t.Errorf("first history = %v", got)
	}
	if got := rHistory(t, g, second, civil.Date{}); len(got) != 2 {
		t.Errorf("second history = %v", got)
	}
	if got := rStatus(t, g, first).Code; got != "01" {
		t.Errorf("first status = %s", got)
	}
}

// ---- unknown EUIDs ----

func TestRecordingUjpGateway_anUnknownEuidIsRefusedByStatusAsE1018(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))

	_, err := g.Status(rCtx, rUnknownEuid)

	e := rUjpError(t, err)
	if e.Namespace != EinvoiceAPI || e.ErrorCode != "E1018" || e.HTTPStatus != 404 {
		t.Errorf("namespace = %v, errorCode = %s, httpStatus = %d", e.Namespace, e.ErrorCode, e.HTTPStatus)
	}
	if _, ok := e.Known(); !ok {
		t.Error("the code is not known")
	}
	status, ok := ErrorStatusFromResponseBody(e.ResponseBody)
	if !ok || status.ErrorMessage != "Document Status not found" {
		t.Errorf("response body = %s", e.ResponseBody)
	}
}

func TestRecordingUjpGateway_anUnknownEuidIsRefusedByStatusHistoryAsE1019(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))

	_, err := g.StatusHistory(rCtx, rUnknownEuid, civil.Date{})

	e := rUjpError(t, err)
	if e.Namespace != EinvoiceAPI || e.ErrorCode != "E1019" || e.HTTPStatus != 404 {
		t.Errorf("namespace = %v, errorCode = %s, httpStatus = %d", e.Namespace, e.ErrorCode, e.HTTPStatus)
	}
	if _, ok := e.Known(); !ok {
		t.Error("the code is not known")
	}
	if e.Message != "Status History List not found." {
		t.Errorf("message = %s", e.Message)
	}
}

func TestRecordingUjpGateway_scriptingAnUnknownEuidIsAnIllegalArgument(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))

	err := g.SetStatus(rUnknownEuid, "04")
	rIsInvalidArgument(t, err)
	rContains(t, err, rUnknownEuid)
	rIsInvalidArgument(t, g.SetStatusNamed(rUnknownEuid, "98", "x"))
}

func TestRecordingUjpGateway_aBlankEuidIsRefusedAsUjpClientRefusesIt(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))

	_, err := g.Status(rCtx, " ")
	rIsInvalidArgument(t, err)
	// Java passes "" here; in Go "" is the absent euid and is refused alike.
	_, err = g.StatusHistory(rCtx, "", civil.Date{})
	rIsInvalidArgument(t, err)
}

// ---- inspection ----

func TestRecordingUjpGateway_clearResetsEverythingIncludingTheCounterTheUsedIdsAndTheFailure(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	rSubmit(t, g, testsupport.SimpleInvoice())
	if err := g.FailWith(&UjpError{HTTPStatus: 503, ErrorCode: "E5000", Message: "down"}); err != nil {
		t.Fatal(err)
	}
	g.AcceptNextButFailToRead()

	g.Clear()

	if !g.IsEmpty() {
		t.Error("not empty")
	}
	if _, ok := g.Last(); ok {
		t.Error("there is a last recording")
	}
	if got := rSubmit(t, g, testsupport.SimpleInvoice()).Euid; got != rFirstEuid {
		t.Errorf("euid = %s, want %s", got, rFirstEuid)
	}
	if g.Count() != 1 {
		t.Errorf("count = %d", g.Count())
	}
}

func TestRecordingUjpGateway_clearForgetsTheStatusesToo(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	euid := rSubmit(t, g, testsupport.SimpleInvoice()).Euid
	g.Clear()

	_, err := g.Status(rCtx, euid)

	rUjpError(t, err)
}

// The Java test asserts the list refuses add; a Go slice has no such refusal, so the copy is checked instead: a
// change to the returned slice reaches nothing the gateway keeps.
func TestRecordingUjpGateway_theSubmittedListIsAnImmutableCopy(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	rSubmit(t, g, testsupport.SimpleInvoice())
	submitted := g.Submitted()

	rSubmit(t, g, rInvoiceWithID("2"))

	if len(submitted) != 1 {
		t.Errorf("the earlier list grew to %d", len(submitted))
	}
	submitted[0] = RecordedSubmission{Euid: "changed"}
	if got := g.Submitted()[0].Euid; got != rFirstEuid {
		t.Errorf("a change to the copy reached the gateway: %s", got)
	}
}

// As above: the returned history is a copy, and a later change of status does not reach it.
func TestRecordingUjpGateway_theHistoryListIsImmutable(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	euid := rSubmit(t, g, testsupport.SimpleInvoice()).Euid
	history := rHistory(t, g, euid, civil.Date{})

	rSetStatus(t, g, euid, "04")

	if len(history) != 1 {
		t.Errorf("the earlier history grew to %d", len(history))
	}
	history[0].NewStatusCode = "changed"
	if got := rHistory(t, g, euid, civil.Date{})[0].NewStatusCode; got != "01" {
		t.Errorf("a change to the copy reached the gateway: %s", got)
	}
}

func TestRecordingUjpGateway_aRecordedPayloadCannotBeChangedThroughItsAccessor(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	rSubmit(t, g, testsupport.SimpleInvoice())
	recorded := rLast(t, g)
	before := recorded.PayloadText()

	recorded.Payload()[0] = 0

	if recorded.PayloadText() != before {
		t.Error("the payload was changed through its accessor")
	}
	a, b := recorded.Payload(), recorded.Payload()
	if &a[0] == &b[0] {
		t.Error("the accessor returns the same array twice")
	}
	if rLast(t, g).PayloadText() != before {
		t.Error("the gateway's recording was changed")
	}
}

func TestRecordingUjpGateway_aRecordedSubmissionComparesItsPayloadByContent(t *testing.T) {
	document := testsupport.SimpleInvoice()
	payload := []byte("{}")

	a := RecordedSubmission{Euid: rFirstEuid, Document: document, RequestTimestamp: rStartLocal, payload: payload}
	b := RecordedSubmission{Euid: rFirstEuid, Document: document, RequestTimestamp: rStartLocal,
		payload: bytes.Clone(payload)}
	c := RecordedSubmission{Euid: rFirstEuid, Document: document, RequestTimestamp: rStartLocal,
		payload: []byte("[]")}

	if !reflect.DeepEqual(a, b) {
		t.Error("equal content is not equal")
	}
	if reflect.DeepEqual(a, c) {
		t.Error("different content is equal")
	}
	if s := a.String(); !strings.Contains(s, rFirstEuid) || !strings.Contains(s, "2 bytes") {
		t.Errorf("String() = %s", s)
	}
	// Java's record also clones the array it is handed, so a later change to it never reaches the record; a Go
	// struct literal has no constructor to do that, and the gateway's own copy is covered by
	// aRecordedPayloadCannotBeChangedThroughItsAccessor.
}

// ---- the interface ----

func TestRecordingUjpGateway_ujpClientIsAUjpGatewayAndSoIsTheDouble(t *testing.T) {
	// The compiler checks that *Client is a Gateway; the double is used through the interface.
	var _ Gateway = (*Client)(nil)
	var recording Gateway = rNewGateway(t, newRClock(rStart))

	result, err := recording.Submit(rCtx, testsupport.SimpleInvoice())
	if err != nil {
		t.Fatal(err)
	}
	if result.Euid != rFirstEuid {
		t.Errorf("euid = %s", result.Euid)
	}
}

// ---- null arguments ----

// Java's null is Go's zero value: a nil serializer or clock, the zero Document, the "" euid. The Java case
// gateway.setStatus(FIRST_EUID, null) has no Go form (a nil code is ""), and is covered by the euid it names not
// having been recorded, as in Java.
func TestRecordingUjpGateway_nullArgumentsAreRefused(t *testing.T) {
	serializer := serialization.NewUjpJSONSerializer()
	clock := newRClock(rStart)
	g := rNewGateway(t, clock)

	_, err := NewRecordingGateway(nil)
	rIsInvalidArgument(t, err)
	rContains(t, err, "serializer")
	_, err = NewRecordingGatewayWithClock(nil, clock.now)
	rIsInvalidArgument(t, err)
	_, err = NewRecordingGatewayWithClock(serializer, nil)
	rIsInvalidArgument(t, err)
	rContains(t, err, "clock")
	err = rSubmitErr(g, model.Document{})
	rIsInvalidArgument(t, err)
	rContains(t, err, "document")
	_, err = g.Status(rCtx, "")
	rIsInvalidArgument(t, err)
	_, err = g.StatusHistory(rCtx, "", civil.Date{})
	rIsInvalidArgument(t, err)
	err = g.FailWith(nil)
	rIsInvalidArgument(t, err)
	rIsInvalidArgument(t, g.SetStatus("", "04"))
	rIsInvalidArgument(t, g.SetStatus(rFirstEuid, ""))
}

// ---- concurrency ----

func TestRecordingUjpGateway_concurrentSubmissionsAreAllRecordedWithDistinctEuids(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))
	const threads, perThread = 8, 25
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		all  []string
		errs []error
	)

	for thread := range threads {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range perThread {
				result, err := g.Submit(rCtx, rInvoiceWithID(fmt.Sprintf("%d-%d", thread, i)))
				mu.Lock()
				if err != nil {
					errs = append(errs, err)
				} else {
					all = append(all, result.Euid)
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if len(errs) > 0 {
		t.Fatalf("submissions failed: %v", errs)
	}
	seen := map[string]bool{}
	for _, euid := range all {
		if seen[euid] {
			t.Errorf("duplicate euid %s", euid)
		}
		seen[euid] = true
	}
	if len(all) != threads*perThread || g.Count() != threads*perThread {
		t.Errorf("recorded %d euids and %d submissions, want %d", len(all), g.Count(), threads*perThread)
	}
	if _, err := g.Status(rCtx, rFirstEuid); err != nil {
		t.Errorf("status of the first euid: %v", err)
	}
}

// ---- Go-specific ----

func TestGo_recordingGatewayPrepareRefusalsAndStatusNames(t *testing.T) {
	g := rNewGateway(t, newRClock(rStart))

	if _, err := g.PrepareSubmit(rCtx, model.Document{}); !errors.Is(err, efaktura.ErrInvalidArgument) {
		t.Errorf("PrepareSubmit(zero document) = %v", err)
	}
	if _, err := g.PrepareStatus(rCtx, " "); !errors.Is(err, efaktura.ErrInvalidArgument) {
		t.Errorf("PrepareStatus(blank) = %v", err)
	}
	if _, err := g.PrepareStatusHistory(rCtx, "", civil.Date{}); !errors.Is(err, efaktura.ErrInvalidArgument) {
		t.Errorf("PrepareStatusHistory(blank) = %v", err)
	}
	if _, err := g.Send(rCtx, nil, "a.b.c", nil); !errors.Is(err, efaktura.ErrInvalidArgument) {
		t.Errorf("Send(nil) = %v", err)
	}
	refusing := rMust(NewRecordingGatewayWithClock(rRefusingSerializer{}, newRClock(rStart).now))
	if _, err := refusing.PrepareSubmit(rCtx, testsupport.SimpleInvoice()); !errors.Is(err, efaktura.ErrIllegalState) {
		t.Errorf("PrepareSubmit on a refusing serializer = %v", err)
	}
}
