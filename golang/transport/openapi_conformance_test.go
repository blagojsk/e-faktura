package transport

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/internal/jsontree"
	"github.com/blagojsk/e-faktura/golang/internal/testsupport"
)

// Checks the client against a synthetic description of einvoice_api written for these tests, committed at
// testdata/ujp/: a self-consistency check against our own reading of the interface, not proof against UJP's
// document. It validates shape, not optionality, and cannot see the JSON Receiver at all: read
// testdata/ujp/README.md before trusting a green run.

const (
	cOpenAPIPath   = "../../testdata/ujp/einvoice-api-test-description.json"
	cOpenAPISha256 = "28c6270793559a33737419dfe49e54b36ce3ba58c1c94a65577f313f1305abd1"
)

var cAPI = testsupport.LoadOpenApiSchema(cOpenAPIPath)

type cEndpoint struct{ method, path string }

var (
	cTimeEndpoint    = cEndpoint{"GET", ServerTime}
	cCurrentEndpoint = cEndpoint{"POST", SalesInvoiceCurrentStatus}
	cHistoryEndpoint = cEndpoint{"POST", SalesInvoiceStatusHistory}
	cCalled          = []cEndpoint{cTimeEndpoint, cCurrentEndpoint, cHistoryEndpoint}
)

type cBodyCase struct {
	endpoint   cEndpoint
	httpStatus int
	schema     string
	body       string
}

var cBodies = []cBodyCase{
	{cTimeEndpoint, 200, "ServerTimeResponse", testsupport.ServerTime("2026-01-05T12:00:00")},
	{cTimeEndpoint, 429, "GenericAPIResponse", testsupport.WrappedError("E4007", "Rate limit exceeded")},
	{cCurrentEndpoint, 200, "DocumentCurrentStatusResponse", testsupport.CurrentStatus},
	{cCurrentEndpoint, 200, "DocumentCurrentStatusResponse", testsupport.UnknownStatus},
	{cCurrentEndpoint, 400, "ErrorStatusBean", testsupport.BareError("E4013", "JSON schema validation failed")},
	{cCurrentEndpoint, 404, "GenericAPIResponse", testsupport.WrappedError("E4008", "Not found")},
	{cCurrentEndpoint, 429, "GenericAPIResponse", testsupport.WrappedError("E4007", "Rate limit exceeded")},
	{cHistoryEndpoint, 200, "DocumentStatusChangesResponse", testsupport.StatusHistory},
	{cHistoryEndpoint, 400, "GenericAPIResponse", testsupport.WrappedError("E4012", "Invalid requestTimestamp")},
}

// cOperation is the operation of the description for a request, below the server's path.
func cOperation(t *testing.T, method, path string) *jsontree.Object {
	t.Helper()
	operation, ok := cAPI.Operation(method, strings.TrimPrefix(path, cAPI.ServerPath()))
	if !ok {
		t.Fatalf("%s %s is not an operation of the description", method, path)
	}
	return operation
}

func TestOpenApiConformance_theCommittedDescriptionIsTheRecordedOne(t *testing.T) {
	data, err := os.ReadFile(cOpenAPIPath)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	cEqual(t, "sha256", hex.EncodeToString(digest[:]), cOpenAPISha256)
}

func TestOpenApiConformance_everyPathAndMethodTheClientCallsIsAnOperationOfTheDescription(t *testing.T) {
	cEqual(t, "server path", cAPI.ServerPath(), "/einvoice_api")
	for _, endpoint := range cCalled {
		if !strings.HasPrefix(endpoint.path, cAPI.ServerPath()+"/") {
			t.Errorf("%s does not start with the server path", endpoint.path)
		}
		if _, ok := cAPI.Operation(endpoint.method, strings.TrimPrefix(endpoint.path, cAPI.ServerPath())); !ok {
			t.Errorf("%s %s is not an operation of the description", endpoint.method, endpoint.path)
		}
	}
}

func TestOpenApiConformance_theReceiverTheClientSendsToIsNotInTheDescription(t *testing.T) {
	if !strings.HasPrefix(SalesInvoiceSend, "/JSONReceiver/") {
		t.Errorf("%s is not below /JSONReceiver/", SalesInvoiceSend)
	}
	if cAPI.HasPath(strings.TrimPrefix(SalesInvoiceSend, "/JSONReceiver")) {
		t.Errorf("the description declares %s", SalesInvoiceSend)
	}
}

func TestOpenApiConformance_everyRequestSendsTheHeadersTheDescriptionRequiresAndTheBodyItDeclares(t *testing.T) {
	srv := cNewServer(t)
	cStubAll(srv)
	client := cClient(t, srv, &cFakeClock{})

	if _, err := client.Status(cCtx, testsupport.EUID); err != nil {
		t.Fatal(err)
	}
	if _, err := client.StatusHistory(cCtx, testsupport.EUID, civil.DateOf(2026, time.January, 1)); err != nil {
		t.Fatal(err)
	}

	requests := srv.all()
	cEqual(t, "requests", len(requests), 4)
	for _, request := range requests {
		operation := cOperation(t, request.Method, request.Path)
		required := cAPI.RequiredHeaders(operation)
		for _, header := range required {
			if !request.has(header) {
				t.Errorf("%s %s does not send %s", request.Method, request.URI, header)
			}
		}
		if request.Method != "POST" {
			continue
		}
		slices.Sort(required)
		cDeepEqual(t, "required headers", required, []string{"X-EDB", "X-EUJP-ID", "X-SERIAL-NUMBER"})
		if schema, ok := cAPI.RequestSchemaName(operation); !ok || schema != "InvoiceSignedRequest" {
			t.Errorf("request schema = %q, %v, want InvoiceSignedRequest", schema, ok)
		}
		mediaType, _ := cAPI.RequestMediaType(operation)
		cEqual(t, "Content-Type", request.Header.Get("Content-Type"), mediaType)
		if violations := cAPI.Validate("InvoiceSignedRequest", request.Body); len(violations) != 0 {
			t.Errorf("the body violates InvoiceSignedRequest: %v", violations)
		}
		if jws, _ := cParseObject(t, request.Body).GetString("jws"); strings.TrimSpace(jws) == "" {
			t.Error("the jws is blank")
		}
	}
}

func TestOpenApiConformance_everyBodyTheTestsFeedTheClientConformsToTheSchemaTheDescriptionDeclaresForItsStatus(t *testing.T) {
	for _, c := range cBodies {
		operation := cOperation(t, c.endpoint.method, c.endpoint.path)
		if declared, ok := cAPI.ResponseSchemaName(operation, c.httpStatus); !ok || declared != c.schema {
			t.Errorf("%v declares %d as %q (%v), want %s", c.endpoint, c.httpStatus, declared, ok, c.schema)
		}
		if violations := cAPI.Validate(c.schema, c.body); len(violations) != 0 {
			t.Errorf("%v %d: %v", c.endpoint, c.httpStatus, violations)
		}
	}
}

func TestOpenApiConformance_everyMemberOfInvoiceStatusIsRead(t *testing.T) {
	read := []struct {
		member string
		get    func(SubmissionStatus) string
	}{
		{"euid", func(s SubmissionStatus) string { return s.Euid }},
		{"statusCode", func(s SubmissionStatus) string { return s.Code }},
		{"statusName", func(s SubmissionStatus) string { return s.Name }},
		{"docNumber", func(s SubmissionStatus) string { return s.DocNumber }},
		{"docDate", func(s SubmissionStatus) string { return s.DocDate.String() }},
		{"docDeliveryDate", func(s SubmissionStatus) string { return s.DocDeliveryDate.String() }},
		{"docNetAmount", func(s SubmissionStatus) string { return s.NetAmount.String() }},
		{"docVatAmount", func(s SubmissionStatus) string { return s.VatAmount.String() }},
		{"docGrossAmountR", func(s SubmissionStatus) string { return s.GrossAmountRounded.String() }},
		{"docAvansAmount", func(s SubmissionStatus) string { return s.AdvanceAmount.String() }},
		{"docFinalAmount", func(s SubmissionStatus) string { return s.FinalAmount.String() }},
		{"sellerTin", func(s SubmissionStatus) string { return s.SellerTin }},
		{"buyerTin", func(s SubmissionStatus) string { return s.BuyerTin }},
		{"senderTin", func(s SubmissionStatus) string { return s.SenderTin }},
		{"receiverTin", func(s SubmissionStatus) string { return s.ReceiverTin }},
		{"docType", func(s SubmissionStatus) string { return s.DocType }},
		{"docTypeName", func(s SubmissionStatus) string { return s.DocTypeName }},
		{"comment", func(s SubmissionStatus) string { return s.Comment }},
		{"cancelComment", func(s SubmissionStatus) string { return s.CancelComment }},
		{"voidComment", func(s SubmissionStatus) string { return cReasonOf(s.VoidReason).Comment }},
		{"voidReason", func(s SubmissionStatus) string { return cReasonOf(s.VoidReason).Text }},
		{"voidReasonCode", func(s SubmissionStatus) string { return cReasonOf(s.VoidReason).Code }},
		{"rejectReason", func(s SubmissionStatus) string { return cReasonOf(s.RejectReason).Text }},
		{"rejectReasonCode", func(s SubmissionStatus) string { return cReasonOf(s.RejectReason).Code }},
		{"correctionReasonComment", func(s SubmissionStatus) string { return cReasonOf(s.CorrectionReason).Comment }},
		{"correctionReason", func(s SubmissionStatus) string { return cReasonOf(s.CorrectionReason).Text }},
		{"correctionReasonCode", func(s SubmissionStatus) string { return cReasonOf(s.CorrectionReason).Code }},
	}
	invoiceStatus := cSample("InvoiceStatus", "")
	members := make([]string, len(read))
	for i, r := range read {
		members[i] = r.member
	}
	cSameMembers(t, members, invoiceStatus.Keys())
	srv := cNewServer(t)
	srv.stubServerTime("2026-01-05T12:00:00")
	srv.stubStatus(200, jsontree.Write(jsontree.NewObject().Put("docStatus", invoiceStatus)))

	status, err := cClient(t, srv, &cFakeClock{}).Status(cCtx, testsupport.EUID)
	if err != nil {
		t.Fatal(err)
	}

	for _, r := range read {
		value, _ := invoiceStatus.Get(r.member)
		cEqual(t, r.member, r.get(status), cText2(value))
	}
}

func TestOpenApiConformance_everyMemberOfDocumentStatusChangeIsRead(t *testing.T) {
	read := []struct {
		member string
		get    func(StatusChange) string
	}{
		{"euid", func(c StatusChange) string { return c.Euid }},
		{"oldStatus", func(c StatusChange) string { return c.OldStatusCode + "|" + c.OldStatusName }},
		{"newStatus", func(c StatusChange) string { return c.NewStatusCode + "|" + c.NewStatusName }},
		{"timestamp", func(c StatusChange) string { return c.Timestamp.String() }},
		{"comment", func(c StatusChange) string { return c.Comment }},
		{"cancelComment", func(c StatusChange) string { return c.CancelComment }},
		{"voidComment", func(c StatusChange) string { return cReasonOf(c.VoidReason).Comment }},
		{"voidReason", func(c StatusChange) string { return cReasonOf(c.VoidReason).Text }},
		{"voidReasonCode", func(c StatusChange) string { return cReasonOf(c.VoidReason).Code }},
		{"rejectReason", func(c StatusChange) string { return cReasonOf(c.RejectReason).Text }},
		{"rejectReasonCode", func(c StatusChange) string { return cReasonOf(c.RejectReason).Code }},
	}
	change := cSample("DocumentStatusChange", "")
	members := make([]string, len(read))
	for i, r := range read {
		members[i] = r.member
	}
	cSameMembers(t, members, change.Keys())
	srv := cNewServer(t)
	srv.stubServerTime("2026-01-05T12:00:00")
	srv.stubHistory(200, jsontree.Write(jsontree.NewObject().Put("statusHistory", jsontree.Array{change})))

	history, err := cClient(t, srv, &cFakeClock{}).StatusHistory(cCtx, testsupport.EUID, civil.Date{})
	if err != nil {
		t.Fatal(err)
	}

	if len(history) != 1 {
		t.Fatalf("%d changes, want 1", len(history))
	}
	for _, r := range read {
		value, _ := change.Get(r.member)
		expected := cText2(value)
		if status, ok := value.(*jsontree.Object); ok {
			code, _ := status.Get("code")
			name, _ := status.Get("name")
			expected = cText2(code) + "|" + cText2(name)
		}
		cEqual(t, r.member, r.get(history[0]), expected)
	}
}

func TestOpenApiConformance_everyCodeTheLibraryListsForTheEinvoiceApiIsInTheDescriptionsEnum(t *testing.T) {
	properties, err := cAPI.Schema("ErrorStatusBean").GetObject("properties")
	if err != nil {
		t.Fatal(err)
	}
	errorCode, err := properties.GetObject("errorCode")
	if err != nil {
		t.Fatal(err)
	}
	enumeration, _ := errorCode.Get("enum")
	var described []string
	for _, item := range enumeration.(jsontree.Array) {
		described = append(described, string(item.(jsontree.String)))
	}

	codes := ErrorCodes(EinvoiceAPI)

	if len(codes) == 0 {
		t.Error("the library lists no eInvoiceApi codes")
	}
	for _, code := range codes {
		if !slices.Contains(described, code.Code) {
			t.Errorf("%s is not in the description's enum", code.Code)
		}
	}
}

// cSample is a body for the component schema with every declared member set: its example when it has one, a
// marker otherwise, and for a nested status object a marker of its own so old and new cannot be confused.
func cSample(schemaName, salt string) *jsontree.Object {
	body := jsontree.NewObject()
	properties, err := cAPI.Schema(schemaName).GetObject("properties")
	if err != nil {
		panic(err)
	}
	for _, member := range properties.Keys() {
		value, _ := properties.Get(member)
		property := value.(*jsontree.Object)
		example, hasExample := property.Get("example")
		switch {
		case property.Has("$ref"):
			nestedSalt := ""
			if member == "newStatus" {
				nestedSalt = "new-"
			}
			body.Put(member, cSample("DocumentStatus", nestedSalt))
		case salt == "" && hasExample:
			body.Put(member, example)
		default:
			body.Put(member, jsontree.String(salt+member))
		}
	}
	return body
}

func cText2(value jsontree.Value) string {
	switch v := value.(type) {
	case jsontree.String:
		return string(v)
	case jsontree.Number:
		return v.Value.String()
	}
	return jsontree.Write(value)
}

func cReasonOf(reason *StatusReason) StatusReason {
	if reason == nil {
		return StatusReason{Code: "<absent>", Text: "<absent>", Comment: "<absent>"}
	}
	return *reason
}

func cSameMembers(t *testing.T, got, want []string) {
	t.Helper()
	got, want = slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))
	cDeepEqual(t, "members", got, want)
}

func cStubAll(srv *cServer) {
	srv.stubServerTime("2026-01-05T12:00:00")
	srv.stubStatus(200, testsupport.CurrentStatus)
	srv.stubHistory(200, testsupport.StatusHistory)
}
