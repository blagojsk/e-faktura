package transport

import (
	"context"
	"crypto/x509"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/internal/jsontree"
	"github.com/blagojsk/e-faktura/golang/internal/refusal"
	"github.com/blagojsk/e-faktura/golang/model"
	"github.com/blagojsk/e-faktura/golang/serialization"
)

const (
	duplicateID             = "E1023"
	duplicateIDMessage      = "Invoice already exists for that ID"
	statusNotFound          = "E1018"
	statusNotFoundMessage   = "Document Status not found"
	historyNotFound         = "E1019"
	historyNotFoundMessage  = "Status History List not found."
	sentName                = "Испратена (Нова)"
	recordedMessage         = "Recorded by RecordingUjpGateway"
	unreadableMessageFormat = "UJP gateway returned a response that is not a JSON object (HTTP %d)"
)

// statusNames are the names of the ten codes of UJP's statuses page.
var statusNames = map[string]string{
	StatusDraft:        "Нацрт",
	StatusSent:         sentName,
	StatusAccepted:     "Прифатена",
	StatusAutoAccepted: "Автоматски прифатена",
	StatusRejected:     "Одбиена",
	StatusVoided:       "Сторнирана",
	StatusCorrected:    "Корегирана",
	StatusRecorded:     "Евидентирана",
	StatusStorno:       "Сторно",
	StatusCorrective:   "Корективна",
}

type codeAndName struct{ code, name string }

type usedID struct{ sellerTin, headerID string }

// RecordingGateway is a Gateway that keeps every submission in memory instead of sending it: the test double,
// shipped rather than re-written in each consumer.
//
// It serializes. A double that recorded the Document alone would be the one place a serializer's refusal could
// hide. Submit makes the same Serializer.Serialize call Client.Submit makes before signing, so what the real path
// refuses before sending is refused here too, and RecordedSubmission.Payload is exactly what the client would
// have signed. It never signs, never opens a socket and never sleeps, so a test using it takes no time and
// contacts no host.
//
// What it imitates, and what it chooses. It issues EUIDs, answers Status and StatusHistory from what it recorded,
// and refuses a second document with the same seller and header id the way D5 describes (E1023, "Invoice already
// exists for that ID"). Which HTTP status goes with each refusal, and the scope of the duplicate check, are the
// double's choices, not something UJP publishes; only the codes and messages are D5's.
//
// Prepare and send. PrepareSubmit, PrepareStatus and PrepareStatusHistory make the payloads Client makes,
// expiring on this double's clock, and Send makes the checks Client.Send makes (expiry, then the JWS's shape,
// header and payload) before it records or answers exactly as the one-call form does. No signature is verified
// unless Send is given a certificate.
//
// Status is scripted. A recorded document is StatusSent until SetStatus says otherwise, and nothing advances by
// itself. Timestamps come from the clock given at construction, in the clock's location.
//
// It is safe for concurrent use.
type RecordingGateway struct {
	serializer serialization.Serializer
	clock      func() time.Time

	mu                    sync.Mutex
	submissions           []RecordedSubmission
	byEuid                map[string]RecordedSubmission
	currentStatus         map[string]codeAndName
	histories             map[string][]StatusChange
	usedIDs               map[usedID]bool
	preparedDocuments     map[string]model.Document
	counter               int64
	failure               error
	acceptedButUnreadable bool
}

var _ Gateway = (*RecordingGateway)(nil)

// NewRecordingGateway is a double on the system clock in Skopje time, which is the zone the gateway's timestamps
// are in.
func NewRecordingGateway(serializer serialization.Serializer) (*RecordingGateway, error) {
	return NewRecordingGatewayWithClock(serializer, func() time.Time { return time.Now().In(gatewayZone) })
}

// NewRecordingGatewayWithClock is a double on clock, so a test can fix the request timestamp and the time of each
// status change. The location of the times clock returns is the one the timestamps are read in.
func NewRecordingGatewayWithClock(serializer serialization.Serializer, clock func() time.Time) (*RecordingGateway, error) {
	if serializer == nil {
		return nil, refusal.Argument("serializer must not be nil")
	}
	if clock == nil {
		return nil, refusal.Argument("clock must not be nil")
	}
	g := &RecordingGateway{serializer: serializer, clock: clock}
	g.reset()
	return g, nil
}

func (g *RecordingGateway) reset() {
	g.submissions = nil
	g.byEuid = map[string]RecordedSubmission{}
	g.currentStatus = map[string]codeAndName{}
	g.histories = map[string][]StatusChange{}
	g.usedIDs = map[usedID]bool{}
	g.preparedDocuments = map[string]model.Document{}
	g.counter = 0
	g.failure = nil
	g.acceptedButUnreadable = false
}

func (g *RecordingGateway) timestampOf(now time.Time) civil.DateTime {
	return civil.DateTimeOfTime(now).TruncateToSeconds()
}

// Submit serializes and records document, and answers with a receipt for the EUID it issued.
//
// Refused, with nothing recorded, when a failure is set (FailWith), when the serializer refuses the document, and
// when the seller has already used the header id: E1023 in JSONReceiver, HTTP 400 here. When
// AcceptNextButFailToRead is armed the document is recorded and the answer is a *UjpTransportError.
func (g *RecordingGateway) Submit(_ context.Context, document model.Document) (SubmissionResult, error) {
	if document.IsZero() {
		return SubmissionResult{}, refusal.Argument("document must not be nil")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.failure != nil {
		return SubmissionResult{}, g.failure
	}
	now := g.clock()
	requestTimestamp := g.timestampOf(now)
	// The call Client.Submit makes before signing, so whatever the real path rejects before sending is rejected
	// here too. The document itself was already validated when it was built.
	payload, err := g.serializer.Serialize(document, requestTimestamp)
	if err != nil {
		return SubmissionResult{}, err
	}
	return g.accept(document, requestTimestamp, payload, now)
}

// PrepareSubmit is the first half of Submit, as Client.PrepareSubmit makes it: it serializes document with the
// clock's requestTimestamp, and signs and records nothing. The double remembers which document the payload is of,
// so that Send can record it; a request restored from PreparedRequestFromJSON is found again by its payload.
// Refused, as every call is, while a failure is set.
func (g *RecordingGateway) PrepareSubmit(_ context.Context, document model.Document) (*PreparedRequest, error) {
	if document.IsZero() {
		return nil, refusal.Argument("document must not be nil")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.failure != nil {
		return nil, g.failure
	}
	now := g.clock()
	requestTimestamp := g.timestampOf(now)
	payload, err := g.serializer.Serialize(document, requestTimestamp)
	if err != nil {
		return nil, err
	}
	g.preparedDocuments[string(payload)] = document
	return newPreparedRequest(KindSubmit, payload, requestTimestamp, document.Kind().Code(), now)
}

// PrepareStatus is the first half of Status: the payload Client.PrepareStatus makes. It signs nothing.
func (g *RecordingGateway) PrepareStatus(_ context.Context, euid string) (*PreparedRequest, error) {
	if err := requireEuid(euid); err != nil {
		return nil, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.failure != nil {
		return nil, g.failure
	}
	now := g.clock()
	requestTimestamp := g.timestampOf(now)
	return newPreparedRequest(KindStatus, statusPayload(requestTimestamp, euid), requestTimestamp, "", now)
}

// PrepareStatusHistory is the first half of StatusHistory: the payload Client.PrepareStatusHistory makes.
func (g *RecordingGateway) PrepareStatusHistory(_ context.Context, euid string, dateFrom civil.Date) (*PreparedRequest, error) {
	if err := requireEuid(euid); err != nil {
		return nil, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.failure != nil {
		return nil, g.failure
	}
	now := g.clock()
	requestTimestamp := g.timestampOf(now)
	return newPreparedRequest(KindStatusHistory, statusHistoryPayload(requestTimestamp, euid, dateFrom),
		requestTimestamp, "", now)
}

// Send makes the checks Client.Send makes (expiry on this double's clock, then the JWS's shape, header and
// payload, and with a certificate the signature) and then behaves as the one-call method of the same kind does,
// recording, refusing a repeated header id, failing when FailWith says so, and so on. Besides the JWS checks, it
// refuses with efaktura.ErrInvalidArgument a submission whose payload this double did not prepare (or prepared
// before Clear).
func (g *RecordingGateway) Send(ctx context.Context, prepared *PreparedRequest, compactJws string,
	signerCertificate *x509.Certificate) (Answer, error) {
	if prepared == nil {
		return Answer{}, refusal.Argument("prepared must not be nil")
	}
	g.mu.Lock()
	now := g.clock()
	if err := prepared.requireSendable(now, compactJws, signerCertificate); err != nil {
		g.mu.Unlock()
		return Answer{}, err
	}
	switch prepared.kind {
	case KindSubmit:
		defer g.mu.Unlock()
		document, ok := g.preparedDocuments[string(prepared.payload)]
		if !ok {
			return Answer{}, refusal.Argument(
				"This submission was not prepared by this RecordingUjpGateway (or was cleared)")
		}
		if g.failure != nil {
			return Answer{}, g.failure
		}
		result, err := g.accept(document, prepared.requestTimestamp, prepared.payload, now)
		return Answer{Kind: KindSubmit, Submission: result}, err
	case KindStatus:
		g.mu.Unlock()
		status, err := readStatusPayload(KindStatus, prepared.payload)
		if err != nil {
			return Answer{}, refusal.ArgumentCause(err, "The prepared payload is not a status request: %s", err)
		}
		answer, err := g.Status(ctx, status.euid)
		return Answer{Kind: KindStatus, Status: answer}, err
	default:
		g.mu.Unlock()
		status, err := readStatusPayload(KindStatusHistory, prepared.payload)
		if err != nil {
			return Answer{}, refusal.ArgumentCause(err, "The prepared payload is not a status request: %s", err)
		}
		history, err := g.StatusHistory(ctx, status.euid, status.dateFrom)
		return Answer{Kind: KindStatusHistory, History: history}, err
	}
}

// accept is the part of a submission after serialization, shared by Submit and Send; g.mu is held.
func (g *RecordingGateway) accept(document model.Document, requestTimestamp civil.DateTime, payload []byte,
	now time.Time) (SubmissionResult, error) {
	used := usedID{document.Seller().Tin(), document.Header().ID()}
	if g.usedIDs[used] {
		return SubmissionResult{}, recordingRefusal(400, JSONReceiver, duplicateID, duplicateIDMessage)
	}
	g.counter++
	// Shaped as a version 7 UUID so it passes Reference's check of the EUID on type ST and KR: a consumer can
	// build a storno or a correction of a document this double accepted.
	euid := fmt.Sprintf("00000000-0000-7000-8000-%012d", g.counter)
	recorded := RecordedSubmission{Euid: euid, Document: document, RequestTimestamp: requestTimestamp,
		payload: slices.Clone(payload)}
	g.submissions = append(g.submissions, recorded)
	g.byEuid[euid] = recorded
	g.usedIDs[used] = true
	g.currentStatus[euid] = codeAndName{StatusSent, sentName}
	g.histories[euid] = []StatusChange{{Euid: euid, NewStatusCode: StatusSent, NewStatusName: sentName,
		Timestamp: requestTimestamp}}

	if g.acceptedButUnreadable {
		g.acceptedButUnreadable = false
		// The wording of Client's answer for a 2xx that is not a JSON object. The document stays recorded: the
		// retry logic of a consumer has to find out that a second attempt would be a duplicate.
		return SubmissionResult{}, NewUnreadableResponseError(200, JSONReceiver, "not json",
			fmt.Sprintf(unreadableMessageFormat, 200), nil)
	}
	// .invalid is reserved (RFC 2606): a QR code printed in a test never resolves to anything real.
	qrLink := "https://recording.invalid/qr/" + euid
	nowUTC := now.Round(0).UTC()
	body := jsontree.Write(jsontree.NewObject().
		Put("euid", jsontree.String(euid)).
		Put("message", jsontree.String(recordedMessage)).
		Put("qr_link", jsontree.String(qrLink)).
		Put("status", jsontree.Number{Value: decimal.FromInt(200)}).
		Put("timestamp", jsontree.String(civil.FormatInstant(nowUTC))))
	status := 200
	return SubmissionResult{Euid: euid, Message: recordedMessage, QrLink: qrLink, Status: &status, Timestamp: nowUTC,
		ResponseBody: body}, nil
}

// Status is the current status of a recorded document. Filled: the code and name, Euid, the header's number and
// dates, the kind's code and Macedonian name, the five amounts the serializer writes as docNetAmount,
// docVatAmount, docGrossAmountR, docAvansAmount and docFinalAmount, and the TINs (the sender is the seller and the
// receiver the buyer; the buyer's is "" for a natural person). Everything else is absent. An EUID this double did
// not issue is E1018 in EinvoiceAPI, HTTP 404 here.
func (g *RecordingGateway) Status(_ context.Context, euid string) (SubmissionStatus, error) {
	if err := requireEuid(euid); err != nil {
		return SubmissionStatus{}, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.failure != nil {
		return SubmissionStatus{}, g.failure
	}
	recorded, ok := g.byEuid[euid]
	if !ok {
		return SubmissionStatus{}, recordingRefusal(404, EinvoiceAPI, statusNotFound, statusNotFoundMessage)
	}
	current := g.currentStatus[euid]
	document := recorded.Document
	totals := document.Totals()
	return SubmissionStatus{Code: current.code, Name: current.name, Euid: euid, DocNumber: document.Header().Number(),
		DocType: document.Kind().Code(), DocTypeName: document.Kind().UjpName(), DocDate: document.Header().Date(),
		DocDeliveryDate: document.Header().DeliveryDate(), NetAmount: totals.Net, VatAmount: totals.Vat,
		GrossAmountRounded: totals.GrossRounded, AdvanceAmount: totals.AdvanceAmount, FinalAmount: totals.FinalAmount,
		SellerTin: document.Seller().Tin(), BuyerTin: document.Buyer().Tin(), SenderTin: document.Seller().Tin(),
		ReceiverTin: document.Buyer().Tin()}, nil
}

// StatusHistory is the status changes of a recorded document, oldest first: from the absent to 01 entry of its
// submission on, with whatever SetStatus added. With a dateFrom, only the changes made on or after that date,
// which is the reading of the API description's "on or after this date". An EUID this double did not issue is
// E1019 in EinvoiceAPI, HTTP 404 here.
func (g *RecordingGateway) StatusHistory(_ context.Context, euid string, dateFrom civil.Date) ([]StatusChange, error) {
	if err := requireEuid(euid); err != nil {
		return nil, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.failure != nil {
		return nil, g.failure
	}
	history, ok := g.histories[euid]
	if !ok {
		return nil, recordingRefusal(404, EinvoiceAPI, historyNotFound, historyNotFoundMessage)
	}
	changes := []StatusChange{}
	for _, change := range history {
		if dateFrom.IsZero() || !change.Timestamp.Date.Before(dateFrom) {
			changes = append(changes, change)
		}
	}
	return changes, nil
}

// SetStatus moves the document with euid to code, the way the gateway would on a recipient's decision, and adds
// the change to its history at the clock's time. The name is the Macedonian one of the ten codes; any other code
// gets none, and SetStatusNamed states it. This is the only way a status changes: nothing here advances by
// itself. It refuses with efaktura.ErrInvalidArgument an EUID it did not record.
func (g *RecordingGateway) SetStatus(euid, code string) error {
	return g.SetStatusNamed(euid, code, statusNames[code])
}

// SetStatusNamed is SetStatus with the name stated, for a code outside the ten.
func (g *RecordingGateway) SetStatusNamed(euid, code, name string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	old, ok := g.currentStatus[euid]
	if !ok {
		return refusal.Argument("No document with EUID %s was recorded", euid)
	}
	at := civil.DateTimeOfTime(g.clock()).TruncateToSeconds()
	g.histories[euid] = append(g.histories[euid], StatusChange{Euid: euid, OldStatusCode: old.code,
		OldStatusName: old.name, NewStatusCode: code, NewStatusName: name, Timestamp: at})
	g.currentStatus[euid] = codeAndName{code, name}
	return nil
}

// FailWith makes every call, Submit, Status, StatusHistory and the Prepare and Send halves, return failure (a
// *UjpError or a *UjpTransportError) until StopFailing, and records nothing meanwhile. A consumer's decision on
// which refusal to swallow and which to let travel is real logic that deserves a test.
func (g *RecordingGateway) FailWith(failure error) error {
	if failure == nil {
		return refusal.Argument("failure must not be nil")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.failure = failure
	return nil
}

// StopFailing undoes FailWith.
func (g *RecordingGateway) StopFailing() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.failure = nil
}

// AcceptNextButFailToRead arms, for the next submission alone, the case in which the gateway accepts the document
// and the answer cannot be read: the document is recorded and issued an EUID, and the call returns a
// *UjpTransportError. Submitting it again is then refused as a duplicate, which is the case a consumer's retry
// logic has to handle (check the status before submitting again).
func (g *RecordingGateway) AcceptNextButFailToRead() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.acceptedButUnreadable = true
}

// Submitted is everything recorded, oldest first, as a copy.
func (g *RecordingGateway) Submitted() []RecordedSubmission {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.submissions)
}

// Last is the latest recording, and false when there is none.
func (g *RecordingGateway) Last() (RecordedSubmission, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.submissions) == 0 {
		return RecordedSubmission{}, false
	}
	return g.submissions[len(g.submissions)-1], true
}

// Count is how many documents were recorded.
func (g *RecordingGateway) Count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.submissions)
}

// IsEmpty reports whether nothing was recorded.
func (g *RecordingGateway) IsEmpty() bool {
	return g.Count() == 0
}

// Clear is for tests sharing one instance. It clears everything: the recordings and their statuses, the used
// ids, the EUID counter (the next EUID is the first again), a FailWith setting and an armed
// AcceptNextButFailToRead.
func (g *RecordingGateway) Clear() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.reset()
}

// recordingRefusal is a refusal whose body is the errorStatus shape, so ErrorStatusFromResponseBody reads it.
func recordingRefusal(httpStatus int, namespace ErrorNamespace, code, message string) *UjpError {
	body := jsontree.Write(jsontree.NewObject().Put("errorStatus", jsontree.NewObject().
		Put("errorCode", jsontree.String(code)).
		Put("errorMessage", jsontree.String(message))))
	return &UjpError{HTTPStatus: httpStatus, Namespace: namespace, ErrorCode: code, ResponseBody: body,
		Message: message}
}
