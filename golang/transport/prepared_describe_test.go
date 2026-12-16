package transport

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	efaktura "github.com/blagojsk/e-faktura/golang"
	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/internal/jsontree"
	"github.com/blagojsk/e-faktura/golang/internal/testsupport"
	"github.com/blagojsk/e-faktura/golang/model"
	"github.com/blagojsk/e-faktura/golang/serialization"
)

// PreparedRequest.Describe: what a signer shows a person is read from the payload's own bytes, and a request
// whose fields and payload disagree is refused. Nothing here contacts a host.

const rDescribeEuid = "00000000-0000-7000-8000-000000000001"

// rWriteOnly is a Serializer that cannot read back what it wrote: it is not a serialization.Summarizer.
type rWriteOnly struct{}

func (rWriteOnly) Serialize(model.Document, civil.DateTime) ([]byte, error) { return []byte{}, nil }

func (rWriteOnly) ContentType() string { return "text/plain" }

func rDescribeGateway(t *testing.T) *RecordingGateway {
	t.Helper()
	return rNewGateway(t, newRClock(rStart))
}

func rRaw(t *testing.T, kind Kind, payload string, timestamp civil.DateTime, docTypeCode string) *PreparedRequest {
	t.Helper()
	request, err := newPreparedRequest(kind, []byte(payload), timestamp, docTypeCode, rStart)
	if err != nil {
		t.Fatal(err)
	}
	return request
}

func rStatusPayload(members string) string {
	return `{"requestTimestamp":"2026-01-05T12:00:00"` + members + `}`
}

// rRestoredWith is the request through ToJSON and PreparedRequestFromJSON, with its payload replaced by payload
// and, when given, its stored timestamp by storedTimestamp: a stored request edited between the two steps.
func rRestoredWith(t *testing.T, prepared *PreparedRequest, payload, storedTimestamp string) *PreparedRequest {
	t.Helper()
	stored := rParseObject(t, prepared.ToJSON())
	stored.Put("payload", jsontree.String(base64.StdEncoding.EncodeToString([]byte(payload))))
	if storedTimestamp != "" {
		stored.Put("requestTimestamp", jsontree.String(storedTimestamp))
	}
	restored, err := PreparedRequestFromJSON(jsontree.Write(stored))
	if err != nil {
		t.Fatal(err)
	}
	return restored
}

// rDescribeRefused describes request and wants an invalid-argument refusal containing each of parts.
func rDescribeRefused(t *testing.T, request *PreparedRequest, parts ...string) {
	t.Helper()
	_, err := request.Describe(serialization.NewUjpJSONSerializer())
	if err == nil {
		t.Fatalf("no refusal for %s", request.Payload())
	}
	rIsInvalidArgument(t, err)
	for _, part := range parts {
		rContains(t, err, part)
	}
}

func rDescribe(t *testing.T, request *PreparedRequest) PreparedSummary {
	t.Helper()
	summary, err := request.Describe(serialization.NewUjpJSONSerializer())
	if err != nil {
		t.Fatal(err)
	}
	return summary
}

// ---- submit ----

func TestPreparedRequestDescribe_aPreparedSubmissionIsDescribedFromItsPayload(t *testing.T) {
	g := rDescribeGateway(t)
	document := testsupport.SimpleInvoice()
	prepared := rPrepareSubmit(t, g, document)

	summary := rDescribe(t, prepared)

	if summary.Kind != KindSubmit {
		t.Errorf("kind = %v", summary.Kind)
	}
	if summary.RequestTimestamp != rStartLocal {
		t.Errorf("requestTimestamp = %v", summary.RequestTimestamp)
	}
	if summary.Euid != "" {
		t.Errorf("euid = %q", summary.Euid)
	}
	if !summary.DateFrom.IsZero() {
		t.Errorf("dateFrom = %v", summary.DateFrom)
	}
	described := summary.Document
	if described == nil {
		t.Fatal("no document summary")
	}
	if described.DocType != "100" {
		t.Errorf("docType = %s", described.DocType)
	}
	if described.DocNumber != document.Header().Number() {
		t.Errorf("docNumber = %s", described.DocNumber)
	}
	if described.SellerTin != document.Seller().Tin() {
		t.Errorf("sellerTin = %s", described.SellerTin)
	}
	if described.BuyerName != document.Buyer().Name() {
		t.Errorf("buyerName = %s", described.BuyerName)
	}
	if described.BuyerTin != document.Buyer().Tin() {
		t.Errorf("buyerTin = %s", described.BuyerTin)
	}
	if described.GrossAmount.Cmp(document.Totals().Gross) != 0 {
		t.Errorf("grossAmount = %v", described.GrossAmount)
	}
	if described.FinalAmount.Cmp(document.Totals().FinalAmount) != 0 {
		t.Errorf("finalAmount = %v", described.FinalAmount)
	}
	if described.Currency != "MKD" {
		t.Errorf("currency = %s", described.Currency)
	}
	if described.RequestTimestamp != rStartLocal {
		t.Errorf("document requestTimestamp = %v", described.RequestTimestamp)
	}
}

func TestPreparedRequestDescribe_theSerializerIsRequiredForASubmissionAndChecked(t *testing.T) {
	prepared := rPrepareSubmit(t, rDescribeGateway(t), testsupport.SimpleInvoice())

	_, err := prepared.Describe(nil)
	rIsInvalidArgument(t, err)
	_, err = prepared.Describe(rWriteOnly{})
	if !errors.Is(err, efaktura.ErrUnsupported) {
		t.Errorf("error = %v, want an unsupported-operation refusal", err)
	}
}

func TestPreparedRequestDescribe_aSubmissionWhoseDocTypeDiffersFromTheRequestsCodeIsRefused(t *testing.T) {
	prepared := rPrepareSubmit(t, rDescribeGateway(t), testsupport.SimpleInvoice())
	mislabelled := rMust(newPreparedRequest(KindSubmit, prepared.Payload(), rStartLocal, "110", rStart))

	rDescribeRefused(t, mislabelled, "100", "110")
}

func TestPreparedRequestDescribe_aSubmissionWhoseTimestampDiffersFromTheRequestsIsRefused(t *testing.T) {
	prepared := rPrepareSubmit(t, rDescribeGateway(t), testsupport.SimpleInvoice())
	later := rStartLocal
	later.Minute++
	request := rMust(newPreparedRequest(KindSubmit, prepared.Payload(), later, "100", rStart))

	rDescribeRefused(t, request, "requestTimestamp")
}

func TestPreparedRequestDescribe_aSubmissionPayloadThatIsNotADocumentIsRefused(t *testing.T) {
	request := rRaw(t, KindSubmit, rStatusPayload(`,"euid":"`+rDescribeEuid+`"`), rStartLocal, "100")

	rDescribeRefused(t, request)
}

func TestPreparedRequestDescribe_aPayloadTamperedWithAfterRestoringIsDescribedAsItNowReadsOrRefused(t *testing.T) {
	prepared := rPrepareSubmit(t, rDescribeGateway(t), testsupport.SimpleInvoice())
	original := string(prepared.Payload())

	// The amount is changed: describe shows the changed amount, which is the point of reading the bytes.
	if !strings.Contains(original, `"docGrossAmount":236,`) {
		t.Fatalf("the payload carries no docGrossAmount of 236: %s", original)
	}
	dearer := rRestoredWith(t, prepared, strings.Replace(original, `"docGrossAmount":236,`,
		`"docGrossAmount":23600,`, 1), "")
	if got := rDescribe(t, dearer).Document.GrossAmount; got.Cmp(decimal.MustParse("23600")) != 0 {
		t.Errorf("grossAmount = %v", got)
	}

	// The kind of document is changed: the code the gateway routes on no longer matches.
	otherKind := rRestoredWith(t, prepared, strings.Replace(original, `"docType":"100"`, `"docType":"110"`, 1), "")
	rDescribeRefused(t, otherKind)

	// The timestamp in the payload is changed, the stored one is not.
	reTimed := rRestoredWith(t, prepared, strings.ReplaceAll(original, "2026-01-05T12:00:00",
		"2026-01-05T12:03:00"), "")
	rDescribeRefused(t, reTimed, "requestTimestamp")

	// The stored timestamp is changed, the payload's is not.
	reStamped := rRestoredWith(t, prepared, original, "2026-01-05T12:03:00")
	rDescribeRefused(t, reStamped, "requestTimestamp")
}

// ---- status ----

func TestPreparedRequestDescribe_aStatusRequestIsDescribedFromItsPayload(t *testing.T) {
	prepared := rPrepareStatus(t, rDescribeGateway(t), rDescribeEuid)

	summary := rDescribe(t, prepared)

	if want := (PreparedSummary{Kind: KindStatus, RequestTimestamp: rStartLocal, Euid: rDescribeEuid}); summary != want {
		t.Errorf("summary = %+v, want %+v", summary, want)
	}
}

func TestPreparedRequestDescribe_aStatusRequestIsDescribedWithoutAUsableSerializer(t *testing.T) {
	prepared := rPrepareStatus(t, rDescribeGateway(t), rDescribeEuid)

	summary, err := prepared.Describe(rWriteOnly{})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Euid != rDescribeEuid {
		t.Errorf("euid = %s", summary.Euid)
	}
	_, err = prepared.Describe(nil)
	rIsInvalidArgument(t, err)
}

func TestPreparedRequestDescribe_aStatusHistoryIsDescribedWithAndWithoutADateFrom(t *testing.T) {
	g := rDescribeGateway(t)
	january1 := civil.DateOf(2026, time.January, 1)

	from := rDescribe(t, rPrepareHistory(t, g, rDescribeEuid, january1))
	whole := rDescribe(t, rPrepareHistory(t, g, rDescribeEuid, civil.Date{}))

	if want := (PreparedSummary{Kind: KindStatusHistory, RequestTimestamp: rStartLocal, Euid: rDescribeEuid,
		DateFrom: january1}); from != want {
		t.Errorf("from = %+v, want %+v", from, want)
	}
	if want := (PreparedSummary{Kind: KindStatusHistory, RequestTimestamp: rStartLocal,
		Euid: rDescribeEuid}); whole != want {
		t.Errorf("whole = %+v, want %+v", whole, want)
	}
}

func TestPreparedRequestDescribe_aStatusPayloadWithAMemberItDoesNotWriteIsRefused(t *testing.T) {
	extra := rRaw(t, KindStatus, rStatusPayload(`,"euid":"`+rDescribeEuid+`","document":{}`), rStartLocal, "")

	rDescribeRefused(t, extra, "'document'")
}

func TestPreparedRequestDescribe_aStatusHistoryPayloadWithAnExtraMemberIsRefused(t *testing.T) {
	extra := rRaw(t, KindStatusHistory, rStatusPayload(`,"euid":"`+rDescribeEuid+`","dateTo":"2026-02-01"`),
		rStartLocal, "")

	rDescribeRefused(t, extra, "'dateTo'")
}

func TestPreparedRequestDescribe_aDateFromOnAPlainStatusIsRefused(t *testing.T) {
	request := rRaw(t, KindStatus, rStatusPayload(`,"euid":"`+rDescribeEuid+`","dateFrom":"2026-01-01"`),
		rStartLocal, "")

	rDescribeRefused(t, request, "'dateFrom'")
}

func TestPreparedRequestDescribe_aStatusPayloadWithoutAnEuidIsRefused(t *testing.T) {
	request := rRaw(t, KindStatus, rStatusPayload(""), rStartLocal, "")

	rDescribeRefused(t, request, "'euid'")
}

func TestPreparedRequestDescribe_aBlankOrNonStringEuidIsRefused(t *testing.T) {
	for _, members := range []string{`,"euid":" "`, `,"euid":5`, `,"euid":null`} {
		t.Run(members, func(t *testing.T) {
			rDescribeRefused(t, rRaw(t, KindStatus, rStatusPayload(members), rStartLocal, ""), "'euid'")
		})
	}
}

func TestPreparedRequestDescribe_aStatusPayloadWithABadOrMissingTimestampIsRefused(t *testing.T) {
	rDescribeRefused(t, rRaw(t, KindStatus, `{"euid":"`+rDescribeEuid+`"}`, rStartLocal, ""), "'requestTimestamp'")
	rDescribeRefused(t, rRaw(t, KindStatus, `{"requestTimestamp":"noon","euid":"`+rDescribeEuid+`"}`, rStartLocal,
		""), "noon")
}

func TestPreparedRequestDescribe_aBadDateFromIsRefused(t *testing.T) {
	request := rRaw(t, KindStatusHistory, rStatusPayload(`,"euid":"`+rDescribeEuid+`","dateFrom":"01.01.2026"`),
		rStartLocal, "")

	rDescribeRefused(t, request, "01.01.2026")
}

func TestPreparedRequestDescribe_aStatusPayloadWhoseTimestampDiffersFromTheRequestsIsRefused(t *testing.T) {
	later := rStartLocal
	later.Second = 30
	request := rRaw(t, KindStatus, rStatusPayload(`,"euid":"`+rDescribeEuid+`"`), later, "")

	rDescribeRefused(t, request, "requestTimestamp")
}

func TestPreparedRequestDescribe_aStatusPayloadThatIsNotAJsonObjectIsRefused(t *testing.T) {
	rDescribeRefused(t, rRaw(t, KindStatus, "[]", rStartLocal, ""), "not a JSON object")
	rDescribeRefused(t, rRaw(t, KindStatus, "nonsense", rStartLocal, ""), "not JSON")
	invalidUtf8 := rMust(newPreparedRequest(KindStatus, []byte{0xff}, rStartLocal, "", rStart))
	rDescribeRefused(t, invalidUtf8, "UTF-8")
	deep := rMust(newPreparedRequest(KindStatus, []byte(strings.Repeat("[", 200_000)), rStartLocal, "", rStart))
	rDescribeRefused(t, deep)
}

func TestPreparedRequestDescribe_aRepeatedMemberInAStatusPayloadIsRefused(t *testing.T) {
	request := rRaw(t, KindStatus, rStatusPayload(`,"euid":"`+rDescribeEuid+`","euid":"other"`), rStartLocal, "")

	rDescribeRefused(t, request, "euid")
}

func TestPreparedRequestDescribe_aStatusPayloadTamperedWithAfterRestoringIsRefused(t *testing.T) {
	prepared := rPrepareStatus(t, rDescribeGateway(t), rDescribeEuid)
	original := string(prepared.Payload())

	extra := rRestoredWith(t, prepared, strings.Replace(original, "}", `,"dateFrom":"2026-01-01"}`, 1), "")
	rDescribeRefused(t, extra)

	const otherEuid = "00000000-0000-7000-8000-0000000000ff"
	other := rRestoredWith(t, prepared, strings.Replace(original, rDescribeEuid, otherEuid, 1), "")
	if got := rDescribe(t, other).Euid; got != otherEuid {
		t.Errorf("euid = %s", got)
	}
}

// Java's PreparedSummary record refuses a combination of members that does not fit its kind (a submission
// without a document, a status with one, a null kind or timestamp). Go's PreparedSummary is a plain struct that
// only Describe creates, so those refusals have nowhere to live and aPreparedSummaryHoldsTogetherOnlyForItsKind
// is dropped: what Describe makes always fits its kind, as the tests above show.

// ---- Go-specific ----

func TestGo_describeFillsOnlyTheMembersOfItsKind(t *testing.T) {
	g := rDescribeGateway(t)

	submit := rDescribe(t, rPrepareSubmit(t, g, testsupport.SimpleInvoice()))
	status := rDescribe(t, rPrepareStatus(t, g, rDescribeEuid))
	history := rDescribe(t, rPrepareHistory(t, g, rDescribeEuid, civil.DateOf(2026, time.January, 1)))

	if submit.Document == nil || submit.Euid != "" || !submit.DateFrom.IsZero() {
		t.Errorf("submit = %+v", submit)
	}
	if status.Document != nil || status.Euid == "" || !status.DateFrom.IsZero() {
		t.Errorf("status = %+v", status)
	}
	if history.Document != nil || history.Euid == "" || history.DateFrom.IsZero() {
		t.Errorf("history = %+v", history)
	}
}

func TestGo_describeRefusesASubmitPayloadTheSerializerCannotRead(t *testing.T) {
	request := rRaw(t, KindSubmit, "not json", rStartLocal, "100")

	rDescribeRefused(t, request)
}

func TestGo_readStatusPayloadRefusesASubmitKind(t *testing.T) {
	_, err := readStatusPayload(KindSubmit, rPayload)

	rIsInvalidArgument(t, err)
	rContains(t, err, "not a status payload")
}

func TestGo_describeRefusesAStatusPayloadWhoseValuesAreOfTheWrongKind(t *testing.T) {
	euid := `"euid":"` + rDescribeEuid + `"`
	for name, tc := range map[string]struct {
		kind    Kind
		payload string
		part    string
	}{
		"a dateFrom that is not a string": {KindStatusHistory, rStatusPayload("," + euid + `,"dateFrom":20260101`),
			"'dateFrom'"},
		"a timestamp of the right length that is not a time": {KindStatus,
			`{"requestTimestamp":"2026-13-45T12:00:00",` + euid + `}`, "2026-13-45T12:00:00"},
		"a timestamp that is not a string": {KindStatus, `{"requestTimestamp":7,` + euid + `}`,
			"'requestTimestamp'"},
	} {
		t.Run(name, func(t *testing.T) {
			rDescribeRefused(t, rRaw(t, tc.kind, tc.payload, rStartLocal, ""), tc.part)
		})
	}
}
