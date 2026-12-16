package transport

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	efaktura "github.com/blagojsk/e-faktura/golang"
	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/internal/jsontree"
	"github.com/blagojsk/e-faktura/golang/internal/testsupport"
	"github.com/blagojsk/e-faktura/golang/model"
	"github.com/blagojsk/e-faktura/golang/serialization"
	"github.com/blagojsk/e-faktura/golang/signing"
)

// Round-trips Client against an httptest server standing in for the gateway, on localhost. These prove the client
// sends what D1 and the API description say and reads what they show; they cannot prove the gateway accepts it.
// Nothing here contacts a UJP host, and no test sleeps: the throttle runs on a fake clock.

const (
	cEujpID     = "eujp-test-1"
	cEdb        = "4030012345678"
	cSerial     = "5A:3C:0F"
	cServerTime = "2026-01-05T12:00:00"
)

// ---- the stand-in gateway ----

// cRecorded is one request the stand-in gateway received.
type cRecorded struct {
	Method, Path, URI string
	Header            http.Header
	Body              string
}

func (r cRecorded) has(header string) bool { return len(r.Header.Values(header)) > 0 }

// cReply is one scripted answer.
type cReply struct {
	status int
	body   string
	header map[string]string
}

// cServer is an httptest server that records every request (method, path, headers, body) and answers the
// scripted replies of the route in sequence, the last one repeating. A route is a method and a path; a route with
// no script answers 404.
type cServer struct {
	*httptest.Server
	mu     sync.Mutex
	log    []cRecorded
	stubs  map[string][]cReply
	served map[string]int
}

func cNewServer(t *testing.T) *cServer {
	t.Helper()
	s := &cServer{stubs: map[string][]cReply{}, served: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.handle))
	t.Cleanup(s.Close)
	return s
}

func (s *cServer) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	key := r.Method + " " + r.URL.Path
	s.mu.Lock()
	s.log = append(s.log, cRecorded{Method: r.Method, Path: r.URL.Path, URI: r.RequestURI, Header: r.Header.Clone(),
		Body: string(body)})
	replies := s.stubs[key]
	reply := cReply{status: http.StatusNotFound, body: "no stub for " + key}
	if len(replies) > 0 {
		reply = replies[min(s.served[key], len(replies)-1)]
		s.served[key]++
	}
	s.mu.Unlock()
	for name, value := range reply.header {
		w.Header().Set(name, value)
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(reply.status)
	_, _ = io.WriteString(w, reply.body)
}

// stub scripts the answers of a route, replacing any earlier script.
func (s *cServer) stub(method, path string, replies ...cReply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := method + " " + path
	s.stubs[key] = replies
	s.served[key] = 0
}

func (s *cServer) stubServerTime(timestamp string) {
	s.stub(http.MethodGet, ServerTime, cReply{status: 200, body: testsupport.ServerTime(timestamp)})
}

func (s *cServer) stubPost(path string, status int, body string) {
	s.stub(http.MethodPost, path, cReply{status: status, body: body})
}

func (s *cServer) stubSend(status int, body string) { s.stubPost(SalesInvoiceSend, status, body) }
func (s *cServer) stubStatus(status int, body string) {
	s.stubPost(SalesInvoiceCurrentStatus, status, body)
}
func (s *cServer) stubHistory(status int, body string) {
	s.stubPost(SalesInvoiceStatusHistory, status, body)
}

// all is every request received so far, in order.
func (s *cServer) all() []cRecorded {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]cRecorded(nil), s.log...)
}

func (s *cServer) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.log = nil
}

func (s *cServer) requests(method, path string) []cRecorded {
	var found []cRecorded
	for _, r := range s.all() {
		if r.Method == method && r.URI == path {
			found = append(found, r)
		}
	}
	return found
}

func (s *cServer) only(t *testing.T, method, path string) cRecorded {
	t.Helper()
	found := s.requests(method, path)
	if len(found) != 1 {
		t.Fatalf("%s %s: %d requests, want 1", method, path, len(found))
	}
	return found[0]
}

func (s *cServer) requireNoRequests(t *testing.T) {
	t.Helper()
	if got := s.all(); len(got) != 0 {
		t.Errorf("the gateway received %d requests, want none: %v", len(got), got)
	}
}

// ---- the fake throttle clock ----

// cFakeClock is a throttle's clock and sleeper that never sleep: the wait is recorded and the clock moves by it.
type cFakeClock struct {
	nanos  time.Duration
	sleeps []time.Duration
}

func (c *cFakeClock) throttle() *throttle {
	return newThrottle(time.Second, func() time.Duration { return c.nanos },
		func(_ context.Context, wait time.Duration) error {
			c.sleeps = append(c.sleeps, wait)
			c.nanos += wait
			return nil
		})
}

// ---- credentials and clients ----

var cCredentials sync.Map

func cCredential(t *testing.T, file string) signing.SigningCredential {
	t.Helper()
	if cached, ok := cCredentials.Load(file); ok {
		return cached.(signing.SigningCredential)
	}
	credential, err := signing.LoadPkcs12File(filepath.Join("..", "..", "testdata", "keystores", file), []byte("changeit"))
	if err != nil {
		t.Fatal(err)
	}
	cCredentials.Store(file, credential)
	return credential
}

func cSigner(t *testing.T) *signing.JwsRs256Signer {
	t.Helper()
	credential := cCredential(t, "test-signing-key.p12")
	signer, err := signing.NewJwsRs256Signer(credential.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

// cConfig is the configuration every test starts from: the stand-in gateway, the test identity, the shipped
// serializer, a signer, and the fake throttle.
func cConfig(t *testing.T, srv *cServer, fake *cFakeClock) ClientConfig {
	t.Helper()
	return ClientConfig{BaseURL: srv.URL, EujpID: cEujpID, Edb: cEdb, CertificateSerialNumber: cSerial,
		Serializer: serialization.NewUjpJSONSerializer(), Signer: cSigner(t), throttle: fake.throttle()}
}

func cNewClient(t *testing.T, config ClientConfig) *Client {
	t.Helper()
	client, err := NewClient(config)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// cClient is a client of srv on a fake clock.
func cClient(t *testing.T, srv *cServer, fake *cFakeClock) *Client {
	t.Helper()
	return cNewClient(t, cConfig(t, srv, fake))
}

// ---- assertions and decoding ----

func cMust[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func cEqual[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func cDeepEqual(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %#v, want %#v", what, got, want)
	}
}

func cContains(t *testing.T, what, got, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Errorf("%s = %q, want it to contain %q", what, got, want)
	}
}

func cParseObject(t *testing.T, text string) *jsontree.Object {
	t.Helper()
	value, err := jsontree.Parse(text)
	if err != nil {
		t.Fatalf("%q: %v", text, err)
	}
	object, ok := value.(*jsontree.Object)
	if !ok {
		t.Fatalf("%q is not a JSON object", text)
	}
	return object
}

func cDecode(t *testing.T, segment string) string {
	t.Helper()
	return string(cDecodeBytes(t, segment))
}

func cDecodeBytes(t *testing.T, segment string) []byte {
	t.Helper()
	decoded, err := base64.RawURLEncoding.DecodeString(segment)
	if err != nil {
		t.Fatalf("%q: %v", segment, err)
	}
	return decoded
}

func cB64(data []byte) string { return base64.RawURLEncoding.EncodeToString(data) }

// cEnvelopeJws is the jws member of a request body, split in its three parts.
func cEnvelopeJws(t *testing.T, body string) []string {
	t.Helper()
	jws, err := cParseObject(t, body).GetString("jws")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(jws, ".")
	if len(parts) != 3 {
		t.Fatalf("jws %q has %d parts", jws, len(parts))
	}
	return parts
}

// cVerifies checks the signature of a split JWS independently of signing.Verifies: RSASSA-PKCS1-v1_5 with SHA-256.
func cVerifies(t *testing.T, parts []string, credential signing.SigningCredential) bool {
	t.Helper()
	key, ok := credential.CertificateChain[0].PublicKey.(*rsa.PublicKey)
	if !ok {
		t.Fatal("the test certificate is not an RSA one")
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	return rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], cDecodeBytes(t, parts[2])) == nil
}

// cUjp is the UjpError in err, which a refusal is and so is a transport failure.
func cUjp(t *testing.T, err error) *UjpError {
	t.Helper()
	var e *UjpError
	if !errors.As(err, &e) {
		t.Fatalf("error %v (%T) is not a *UjpError", err, err)
	}
	return e
}

func cRefusal(t *testing.T, err error) *UjpError {
	t.Helper()
	var transport *UjpTransportError
	if errors.As(err, &transport) {
		t.Fatalf("error %v is a transport failure, want a refusal", err)
	}
	return cUjp(t, err)
}

func cTransport(t *testing.T, err error) *UjpTransportError {
	t.Helper()
	var e *UjpTransportError
	if !errors.As(err, &e) {
		t.Fatalf("error %v (%T) is not a *UjpTransportError", err, err)
	}
	return e
}

func cIsArgument(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, efaktura.ErrInvalidArgument) {
		t.Errorf("error %v is not efaktura.ErrInvalidArgument", err)
	}
}

func cIsState(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, efaktura.ErrIllegalState) {
		t.Errorf("error %v is not efaktura.ErrIllegalState", err)
	}
}

func cErrorContains(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want one containing %q", want)
	}
	cContains(t, "error", err.Error(), want)
}

var cCtx = context.Background()

func cInstant(value string) time.Time {
	instant, err := civil.ParseInstant(value)
	if err != nil {
		panic(err)
	}
	return instant
}

// ---- send ----

func TestUjpClient_submitPostsTheEnvelopeWithTheHeadersToTheReceiver(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, testsupport.Submitted)

	if _, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, testsupport.SimpleInvoice()); err != nil {
		t.Fatal(err)
	}

	request := srv.only(t, http.MethodPost, SalesInvoiceSend)
	cEqual(t, "url", request.URI, "/JSONReceiver/api/v1/sales-invoices/send")
	cEqual(t, "X-EUJP-ID", request.Header.Get("X-EUJP-ID"), cEujpID)
	cEqual(t, "X-EDB", request.Header.Get("X-EDB"), cEdb)
	cEqual(t, "X-SERIAL-NUMBER", request.Header.Get("X-SERIAL-NUMBER"), cSerial)
	cEqual(t, "X-DOC-TYPE-CODE", request.Header.Get("X-DOC-TYPE-CODE"), "100")
	cEqual(t, "Content-Type", request.Header.Get("Content-Type"), "application/json")
	envelope := cParseObject(t, request.Body)
	cDeepEqual(t, "envelope members", envelope.Keys(), []string{"requestTimestamp", "jws"})
	timestamp, _ := envelope.GetString("requestTimestamp")
	cEqual(t, "requestTimestamp", timestamp, cServerTime)
}

func TestUjpClient_theJwsIsTheSerializedDocumentSignedWithTheServerTimeInsideItToo(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, testsupport.Submitted)
	document := testsupport.SimpleInvoice()

	if _, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, document); err != nil {
		t.Fatal(err)
	}

	parts := cEnvelopeJws(t, srv.only(t, http.MethodPost, SalesInvoiceSend).Body)
	cEqual(t, "header", cDecode(t, parts[0]), `{"alg":"RS256","typ":"JWT"}`)
	expected, err := serialization.NewUjpJSONSerializer().Serialize(document, civil.MustParseDateTime(cServerTime))
	if err != nil {
		t.Fatal(err)
	}
	cDeepEqual(t, "payload", cDecodeBytes(t, parts[1]), expected)
	inner, _ := cParseObject(t, cDecode(t, parts[1])).GetString("requestTimestamp")
	cEqual(t, "inner requestTimestamp", inner, cServerTime)
	if !cVerifies(t, parts, cCredential(t, "test-signing-key.p12")) {
		t.Error("the signature does not verify")
	}
}

func TestUjpClient_theTimestampIsTheServersNotTheLocalClocksAndKeepsWholeSeconds(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime("2031-03-04T05:06:07.891")
	srv.stubSend(200, testsupport.Submitted)

	if _, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, testsupport.SimpleInvoice()); err != nil {
		t.Fatal(err)
	}

	envelope := cParseObject(t, srv.only(t, http.MethodPost, SalesInvoiceSend).Body)
	timestamp, _ := envelope.GetString("requestTimestamp")
	cEqual(t, "requestTimestamp", timestamp, "2031-03-04T05:06:07")
}

func TestUjpClient_theServerTimeIsReadWithTheIdentifyingHeadersButNoSerialNumber(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, testsupport.Submitted)

	if _, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, testsupport.SimpleInvoice()); err != nil {
		t.Fatal(err)
	}

	request := srv.only(t, http.MethodGet, ServerTime)
	cEqual(t, "url", request.URI, "/einvoice_api/api/v1/server-time")
	cEqual(t, "X-EUJP-ID", request.Header.Get("X-EUJP-ID"), cEujpID)
	cEqual(t, "X-EDB", request.Header.Get("X-EDB"), cEdb)
	if request.has("X-SERIAL-NUMBER") {
		t.Error("the server-time read carries X-SERIAL-NUMBER")
	}
}

func TestUjpClient_theServerTimeIsReadAgainOnEveryCall(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, testsupport.Submitted)
	client := cClient(t, srv, &cFakeClock{})

	for range 2 {
		if _, err := client.Submit(cCtx, testsupport.SimpleInvoice()); err != nil {
			t.Fatal(err)
		}
	}

	cEqual(t, "server-time reads", len(srv.requests(http.MethodGet, ServerTime)), 2)
}

func TestUjpClient_theDocTypeHeaderIsTheKindsCode(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, testsupport.Submitted)
	client := cClient(t, srv, &cFakeClock{})

	for _, document := range []model.Document{testsupport.ExampleCreditNote(), testsupport.ExampleCashTurnover()} {
		if _, err := client.Submit(cCtx, document); err != nil {
			t.Fatal(err)
		}
	}

	var codes []string
	for _, request := range srv.requests(http.MethodPost, SalesInvoiceSend) {
		codes = append(codes, request.Header.Get("X-DOC-TYPE-CODE"))
	}
	cDeepEqual(t, "X-DOC-TYPE-CODE", codes, []string{"110", "310"})
}

func TestUjpClient_submitReadsTheReceiptAsD1ShowsIt(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, testsupport.Submitted)

	result, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, testsupport.SimpleInvoice())
	if err != nil {
		t.Fatal(err)
	}

	cEqual(t, "Euid", result.Euid, "01a00000-0000-7000-8000-000000000011")
	cEqual(t, "Message", result.Message, "Фактура успешно зачувана")
	cEqual(t, "QrLink", result.QrLink, "https://gateway.test/euid/01a00000-0000-7000-8000-000000000011")
	if result.Status == nil || *result.Status != 200 {
		t.Errorf("Status = %v, want 200", result.Status)
	}
	if result.EInvoiceUser == nil || *result.EInvoiceUser {
		t.Errorf("EInvoiceUser = %v, want false", result.EInvoiceUser)
	}
	if want := cInstant("2026-01-05T08:26:07.846Z"); !result.Timestamp.Equal(want) {
		t.Errorf("Timestamp = %v, want %v", result.Timestamp, want)
	}
	cEqual(t, "ResponseBody", result.ResponseBody, testsupport.Submitted)
}

func TestUjpClient_aReceiptTimeWithoutAnOffsetIsReadAsSkopjeTime(t *testing.T) {
	// The sandbox's answer of 2026-10-27, verbatim but for the EUID and link: a local time, no offset. Skopje is
	// UTC+1 on that date (summer time ended on 2026-10-25), so 23:49:39 there is 22:49:39 UTC.
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, `{"success":true,"createdDate":"2026-10-27T23:49:39","message":"Invoice saved successfully",`+
		`"euid":"E1","qr_link":"https://gateway.test/euid/E1","timestamp":"2026-10-27T23:49:39",`+
		`"e_invoice_user":true,"status":200}`)

	result, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, testsupport.SimpleInvoice())
	if err != nil {
		t.Fatal(err)
	}

	if want := cInstant("2026-10-27T22:49:39Z"); !result.Timestamp.Equal(want) {
		t.Errorf("Timestamp = %v, want %v", result.Timestamp, want)
	}
	if result.EInvoiceUser == nil || !*result.EInvoiceUser {
		t.Errorf("EInvoiceUser = %v, want true", result.EInvoiceUser)
	}
	if result.Status == nil || *result.Status != 200 {
		t.Errorf("Status = %v, want 200", result.Status)
	}
}

func TestUjpClient_anAcceptedReceiptWithMissingOrUnreadableMembersStillReturns(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, `{"euid":"E1","status":"fine","e_invoice_user":"no","timestamp":"yesterday"}`)

	result, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, testsupport.SimpleInvoice())
	if err != nil {
		t.Fatal(err)
	}

	cEqual(t, "Euid", result.Euid, "E1")
	cEqual(t, "Message", result.Message, "")
	cEqual(t, "QrLink", result.QrLink, "")
	if result.Status != nil {
		t.Errorf("Status = %v, want absent", *result.Status)
	}
	if result.EInvoiceUser != nil {
		t.Errorf("EInvoiceUser = %v, want absent", *result.EInvoiceUser)
	}
	if !result.Timestamp.IsZero() {
		t.Errorf("Timestamp = %v, want absent", result.Timestamp)
	}
	cContains(t, "ResponseBody", result.ResponseBody, "yesterday")
}

func TestUjpClient_aFractionalStatusReadsAsAbsent(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, `{"euid":"E1","status":200.5}`)

	result, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, testsupport.SimpleInvoice())
	if err != nil {
		t.Fatal(err)
	}

	if result.Status != nil {
		t.Errorf("Status = %v, want absent", *result.Status)
	}
}

// ---- the throttle ----

func TestUjpClient_aSubmitSpacesTheSendOneSecondAfterTheServerTimeRead(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, testsupport.Submitted)
	fake := &cFakeClock{}

	if _, err := cClient(t, srv, fake).Submit(cCtx, testsupport.SimpleInvoice()); err != nil {
		t.Fatal(err)
	}

	cDeepEqual(t, "sleeps", fake.sleeps, []time.Duration{time.Second})
}

func TestUjpClient_everyRequestOfEveryCallIsSpaced(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, testsupport.Submitted)
	srv.stubStatus(200, testsupport.CurrentStatus)
	fake := &cFakeClock{}
	client := cClient(t, srv, fake)

	if _, err := client.Submit(cCtx, testsupport.SimpleInvoice()); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Status(cCtx, testsupport.EUID); err != nil {
		t.Fatal(err)
	}

	cDeepEqual(t, "sleeps", fake.sleeps, []time.Duration{time.Second, time.Second, time.Second})
}

func TestUjpClient_noWaitIsOwedOnceASecondHasPassed(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, testsupport.Submitted)
	fake := &cFakeClock{}
	client := cClient(t, srv, fake)

	if _, err := client.Submit(cCtx, testsupport.SimpleInvoice()); err != nil {
		t.Fatal(err)
	}
	fake.nanos += 5 * time.Second
	if _, err := client.Submit(cCtx, testsupport.SimpleInvoice()); err != nil {
		t.Fatal(err)
	}

	cDeepEqual(t, "sleeps", fake.sleeps, []time.Duration{time.Second, time.Second})
}

// The Java test interrupts the thread; the Go counterpart is a context cancelled while the throttle waits. Either
// way the wait ends the call, as a transport failure that keeps what interrupted it.
func TestUjpClient_anInterruptedWaitIsATransportFailureAndKeepsTheInterrupt(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, testsupport.Submitted)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	config := cConfig(t, srv, &cFakeClock{})
	config.throttle = newThrottle(time.Second, func() time.Duration { return 0 },
		func(ctx context.Context, _ time.Duration) error {
			cancel()
			return ctx.Err()
		})
	client := cNewClient(t, config)

	_, err := client.Submit(ctx, testsupport.SimpleInvoice())

	e := cTransport(t, err)
	cEqual(t, "HTTPStatus", e.HTTPStatus, -1)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error %v does not keep context.Canceled", err)
	}
	cContains(t, "message", e.Message, "Interrupted")
	if ctx.Err() == nil {
		t.Error("the context is not cancelled")
	}
	cEqual(t, "sends", len(srv.requests(http.MethodPost, SalesInvoiceSend)), 0)
}

// ---- status ----

func TestUjpClient_statusPostsTheSignedEuidInAnEnvelopeOfTheJwsAlone(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubStatus(200, testsupport.CurrentStatus)

	if _, err := cClient(t, srv, &cFakeClock{}).Status(cCtx, testsupport.EUID); err != nil {
		t.Fatal(err)
	}

	request := srv.only(t, http.MethodPost, SalesInvoiceCurrentStatus)
	cEqual(t, "url", request.URI, "/einvoice_api/api/v1/documents/sales-invoice/current-status")
	cEqual(t, "X-EUJP-ID", request.Header.Get("X-EUJP-ID"), cEujpID)
	cEqual(t, "X-EDB", request.Header.Get("X-EDB"), cEdb)
	cEqual(t, "X-SERIAL-NUMBER", request.Header.Get("X-SERIAL-NUMBER"), cSerial)
	if request.has("X-DOC-TYPE-CODE") {
		t.Error("a status read carries X-DOC-TYPE-CODE")
	}
	cDeepEqual(t, "envelope members", cParseObject(t, request.Body).Keys(), []string{"jws"})
	parts := cEnvelopeJws(t, request.Body)
	cEqual(t, "header", cDecode(t, parts[0]), `{"alg":"RS256","typ":"JWT"}`)
	cEqual(t, "payload", cDecode(t, parts[1]),
		`{"requestTimestamp":"2026-01-05T12:00:00","euid":"`+testsupport.EUID+`"}`)
	if !cVerifies(t, parts, cCredential(t, "test-signing-key.p12")) {
		t.Error("the signature does not verify")
	}
}

func TestUjpClient_statusReadsEveryMemberOfTheCurrentStatus(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubStatus(200, testsupport.CurrentStatus)

	status, err := cClient(t, srv, &cFakeClock{}).Status(cCtx, testsupport.EUID)
	if err != nil {
		t.Fatal(err)
	}

	cEqual(t, "Code", status.Code, "03")
	cEqual(t, "Name", status.Name, "Прифатена")
	cEqual(t, "IsKnown", status.IsKnown(), true)
	cEqual(t, "Is(Accepted)", status.Is(StatusAccepted), true)
	cEqual(t, "Is(Rejected)", status.Is(StatusRejected), false)
	cEqual(t, "Euid", status.Euid, testsupport.EUID)
	cEqual(t, "DocNumber", status.DocNumber, "100-1007/2026")
	cEqual(t, "DocType", status.DocType, "100")
	cEqual(t, "DocTypeName", status.DocTypeName, "Фактура")
	cEqual(t, "DocDate", status.DocDate, civil.DateOf(2026, time.May, 20))
	cEqual(t, "DocDeliveryDate", status.DocDeliveryDate, civil.DateOf(2026, time.May, 20))
	for _, amount := range []struct {
		name      string
		got, want decimal.Decimal
	}{
		{"NetAmount", status.NetAmount, decimal.MustParse("1500.5")},
		{"VatAmount", status.VatAmount, decimal.MustParse("270")},
		{"GrossAmountRounded", status.GrossAmountRounded, decimal.MustParse("1771")},
		{"AdvanceAmount", status.AdvanceAmount, decimal.MustParse("100")},
		{"FinalAmount", status.FinalAmount, decimal.MustParse("1671")},
	} {
		if !amount.got.Defined() || amount.got.Cmp(amount.want) != 0 {
			t.Errorf("%s = %v, want %v", amount.name, amount.got, amount.want)
		}
	}
	cEqual(t, "SellerTin", status.SellerTin, "4030026123456")
	cEqual(t, "BuyerTin", status.BuyerTin, "4030026123457")
	cEqual(t, "SenderTin", status.SenderTin, "")
	cEqual(t, "ReceiverTin", status.ReceiverTin, "")
	cEqual(t, "Comment", status.Comment, "Пример коментар")
	cEqual(t, "CancelComment", status.CancelComment, "Пример: погрешен износ")
	cDeepEqual(t, "VoidReason", status.VoidReason, &StatusReason{"S-1", "Рекламација", "Пример: погрешен износ"})
	cDeepEqual(t, "RejectReason", status.RejectReason, &StatusReason{"O-2", "Invalid date", ""})
	cDeepEqual(t, "CorrectionReason", status.CorrectionReason, &StatusReason{"C01", "Грешка во цена", "Пример: погрешна цена"})
	cEqual(t, "ResponseBody", status.ResponseBody, testsupport.CurrentStatus)
}

func TestUjpClient_aStatusCodeTheStatusesPageDoesNotListPassesThrough(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubStatus(200, testsupport.UnknownStatus)

	status, err := cClient(t, srv, &cFakeClock{}).Status(cCtx, testsupport.EUID)
	if err != nil {
		t.Fatal(err)
	}

	cEqual(t, "Code", status.Code, "99")
	cEqual(t, "Name", status.Name, "Нов статус")
	cEqual(t, "IsKnown", status.IsKnown(), false)
	if status.VoidReason != nil {
		t.Errorf("VoidReason = %v, want absent", status.VoidReason)
	}
	if status.NetAmount.Defined() {
		t.Errorf("NetAmount = %v, want absent", status.NetAmount)
	}
}

func TestUjpClient_theTenKnownCodesAreNamed(t *testing.T) {
	cDeepEqual(t, "codes", []string{StatusDraft, StatusSent, StatusAccepted, StatusAutoAccepted, StatusRejected,
		StatusVoided, StatusCorrected, StatusRecorded, StatusStorno, StatusCorrective},
		[]string{"00", "01", "03", "04", "05", "07", "09", "10", "12", "13"})
	cEqual(t, "an empty status is(absent)", SubmissionStatus{}.Is(""), false)
}

func TestUjpClient_aStatusAnswerWithoutADocStatusIsUnreadableAndKeepsItsBody(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubStatus(200, `{"success":true}`)

	_, err := cClient(t, srv, &cFakeClock{}).Status(cCtx, testsupport.EUID)

	e := cTransport(t, err)
	cEqual(t, "HTTPStatus", e.HTTPStatus, 200)
	cEqual(t, "Namespace", e.Namespace, EinvoiceAPI)
	cEqual(t, "ResponseBody", e.ResponseBody, `{"success":true}`)
}

func TestUjpClient_aDateThatDoesNotParseReadsAsAbsentRatherThanFailingThePoll(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubStatus(200, `{"docStatus":{"statusCode":"03","statusName":"Прифатена","docDate":"soon","docNetAmount":"12"}}`)
	srv.stubHistory(200, `{"statusHistory":[{"euid":"E","timestamp":"later"}]}`)
	client := cClient(t, srv, &cFakeClock{})

	status, err := client.Status(cCtx, testsupport.EUID)
	if err != nil {
		t.Fatal(err)
	}
	history, err := client.StatusHistory(cCtx, testsupport.EUID, civil.Date{})
	if err != nil {
		t.Fatal(err)
	}

	cEqual(t, "Code", status.Code, "03")
	cEqual(t, "DocDate is zero", status.DocDate.IsZero(), true)
	cEqual(t, "NetAmount defined", status.NetAmount.Defined(), false)
	cEqual(t, "history timestamp is zero", history[0].Timestamp.IsZero(), true)
}

// The Java test also passes null; in Go an absent euid is "", which is blank.
func TestUjpClient_statusRejectsABlankEuid(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	client := cClient(t, srv, &cFakeClock{})

	for _, euid := range []string{"  ", ""} {
		_, err := client.Status(cCtx, euid)
		cIsArgument(t, err)
		_, err = client.StatusHistory(cCtx, euid, civil.Date{})
		cIsArgument(t, err)
	}
	srv.requireNoRequests(t)
}

// ---- history ----

func TestUjpClient_statusHistoryPostsTheSignedEuidAndDateFrom(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubHistory(200, testsupport.StatusHistory)

	if _, err := cClient(t, srv, &cFakeClock{}).StatusHistory(cCtx, testsupport.EUID, civil.DateOf(2026, time.January, 1)); err != nil {
		t.Fatal(err)
	}

	request := srv.only(t, http.MethodPost, SalesInvoiceStatusHistory)
	cEqual(t, "url", request.URI, "/einvoice_api/api/v1/documents/sales-invoice/status")
	cEqual(t, "X-SERIAL-NUMBER", request.Header.Get("X-SERIAL-NUMBER"), cSerial)
	parts := cEnvelopeJws(t, request.Body)
	cEqual(t, "payload", cDecode(t, parts[1]), `{"requestTimestamp":"2026-01-05T12:00:00","euid":"`+
		testsupport.EUID+`","dateFrom":"2026-01-01"}`)
}

func TestUjpClient_statusHistoryWithoutADateFromOmitsIt(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubHistory(200, testsupport.StatusHistory)

	if _, err := cClient(t, srv, &cFakeClock{}).StatusHistory(cCtx, testsupport.EUID, civil.Date{}); err != nil {
		t.Fatal(err)
	}

	parts := cEnvelopeJws(t, srv.only(t, http.MethodPost, SalesInvoiceStatusHistory).Body)
	if strings.Contains(cDecode(t, parts[1]), "dateFrom") {
		t.Errorf("the payload %s names dateFrom", cDecode(t, parts[1]))
	}
}

func TestUjpClient_statusHistoryReadsTheChanges(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubHistory(200, testsupport.StatusHistory)

	history, err := cClient(t, srv, &cFakeClock{}).StatusHistory(cCtx, testsupport.EUID, civil.Date{})
	if err != nil {
		t.Fatal(err)
	}

	cDeepEqual(t, "history", history, []StatusChange{{Euid: testsupport.EUID, OldStatusCode: "01",
		OldStatusName: "Испратена (Нова)", NewStatusCode: "07", NewStatusName: "Сторнирана",
		Timestamp: civil.MustParseDateTime("2024-07-20T16:25:39"), Comment: "коментар",
		CancelComment: "Пример: погрешен износ", VoidReason: &StatusReason{"S-1", "Рекламација", "Пример: погрешен износ"},
		RejectReason: &StatusReason{"O-2", "Invalid date", ""}}})
}

func TestUjpClient_statusHistoryToleratesAnEmptyOrSparseAnswer(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	client := cClient(t, srv, &cFakeClock{})

	srv.stubHistory(200, `{"success":true,"statusHistory":[{"euid":"E"},"junk"]}`)
	history, err := client.StatusHistory(cCtx, testsupport.EUID, civil.Date{})
	if err != nil {
		t.Fatal(err)
	}
	cDeepEqual(t, "sparse history", history, []StatusChange{{Euid: "E"}})

	srv.stubHistory(200, `{"success":true}`)
	history, err = client.StatusHistory(cCtx, testsupport.EUID, civil.Date{})
	if err != nil {
		t.Fatal(err)
	}
	cEqual(t, "empty history length", len(history), 0)
}

// ---- failures ----

func TestUjpClient_anEinvoiceApiRefusalCarriesItsNamespaceCodeAndRawBody(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	body := testsupport.WrappedError("E4012", "Invalid requestTimestamp")
	srv.stubStatus(400, body)

	_, err := cClient(t, srv, &cFakeClock{}).Status(cCtx, testsupport.EUID)

	e := cRefusal(t, err)
	cEqual(t, "HTTPStatus", e.HTTPStatus, 400)
	cEqual(t, "Namespace", e.Namespace, EinvoiceAPI)
	cEqual(t, "ErrorCode", e.ErrorCode, "E4012")
	cEqual(t, "Message", e.Message, "Invalid requestTimestamp")
	cEqual(t, "ResponseBody", e.ResponseBody, body)
	if _, known := e.Known(); !known {
		t.Error("E4012 is not known")
	}
}

func TestUjpClient_aBareErrorStatusBeanIsReadToo(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubStatus(500, testsupport.BareError("E5000", "Internal server error"))

	_, err := cClient(t, srv, &cFakeClock{}).Status(cCtx, testsupport.EUID)

	e := cRefusal(t, err)
	cEqual(t, "HTTPStatus", e.HTTPStatus, 500)
	cEqual(t, "ErrorCode", e.ErrorCode, "E5000")
	cEqual(t, "Namespace", e.Namespace, EinvoiceAPI)
}

func TestUjpClient_anUnlistedCodeSurvivesAndResolvesToNothing(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubStatus(400, testsupport.WrappedError("E9999", "Brand new refusal"))

	_, err := cClient(t, srv, &cFakeClock{}).Status(cCtx, testsupport.EUID)

	e := cRefusal(t, err)
	cEqual(t, "ErrorCode", e.ErrorCode, "E9999")
	cEqual(t, "Namespace", e.Namespace, EinvoiceAPI)
	if _, known := e.Known(); known {
		t.Error("E9999 is known")
	}
}

func TestUjpClient_theRateLimitRefusalIsReadFromTheServerTimeRead(t *testing.T) {
	srv := cNewServer(t)
	srv.stub(http.MethodGet, ServerTime, cReply{status: 429, header: map[string]string{"Retry-After": "1"},
		body: testsupport.WrappedError("E4007", "Rate limit exceeded")})
	srv.stubSend(200, testsupport.Submitted)

	_, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, testsupport.SimpleInvoice())

	e := cRefusal(t, err)
	cEqual(t, "HTTPStatus", e.HTTPStatus, 429)
	cEqual(t, "ErrorCode", e.ErrorCode, "E4007")
	known, ok := e.Known()
	if !ok {
		t.Fatal("E4007 is not known")
	}
	cEqual(t, "meaning", known.Meaning, "Rate limit exceeded")
	cEqual(t, "sends", len(srv.requests(http.MethodPost, SalesInvoiceSend)), 0)
}

func TestUjpClient_aReceiverRefusalIsReadInTheReceiversNamespace(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	body := testsupport.WrappedError("E1020", "Invalid calculated totals")
	srv.stubSend(400, body)

	_, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, testsupport.SimpleInvoice())

	e := cRefusal(t, err)
	cEqual(t, "HTTPStatus", e.HTTPStatus, 400)
	cEqual(t, "Namespace", e.Namespace, JSONReceiver)
	cEqual(t, "ErrorCode", e.ErrorCode, "E1020")
	known, ok := e.Known()
	if !ok {
		t.Fatal("E1020 is not known")
	}
	cEqual(t, "meaning", known.Meaning, "Invalid calculated totals")
	cEqual(t, "ResponseBody", e.ResponseBody, body)
}

func TestUjpClient_aReceiverBodyOfAnotherShapeIsKeptRaw(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(502, "<html>Bad gateway</html>")

	_, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, testsupport.SimpleInvoice())

	e := cRefusal(t, err)
	cEqual(t, "HTTPStatus", e.HTTPStatus, 502)
	cEqual(t, "Namespace", e.Namespace, JSONReceiver)
	cEqual(t, "ErrorCode", e.ErrorCode, "")
	if _, known := e.Known(); known {
		t.Error("an empty code is known")
	}
	cEqual(t, "Message", e.Message, "UJP gateway returned HTTP 502")
	cEqual(t, "ResponseBody", e.ResponseBody, "<html>Bad gateway</html>")
}

func TestUjpClient_anErrorStatusInsideASuccessfulAnswerIsARefusal(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubStatus(200, testsupport.WrappedError("E4008", "The requested resource could not be found"))

	_, err := cClient(t, srv, &cFakeClock{}).Status(cCtx, testsupport.EUID)

	e := cRefusal(t, err)
	cEqual(t, "HTTPStatus", e.HTTPStatus, 200)
	cEqual(t, "ErrorCode", e.ErrorCode, "E4008")
}

func TestUjpClient_aNonJsonSuccessIsUnreadableAndMayHaveBeenAccepted(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, "not json at all")

	_, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, testsupport.SimpleInvoice())

	e := cTransport(t, err)
	cEqual(t, "HTTPStatus", e.HTTPStatus, 200)
	cEqual(t, "Namespace", e.Namespace, JSONReceiver)
	cEqual(t, "ResponseBody", e.ResponseBody, "not json at all")
}

func TestUjpClient_aJsonArraySuccessIsUnreadable(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, "[]")

	_, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, testsupport.SimpleInvoice())

	cTransport(t, err)
}

func TestUjpClient_aServerTimeThatIsNotATimestampStopsTheCallBeforeAnythingIsSent(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime("yesterday")
	srv.stubSend(200, testsupport.Submitted)

	_, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, testsupport.SimpleInvoice())

	cTransport(t, err)
	cEqual(t, "sends", len(srv.requests(http.MethodPost, SalesInvoiceSend)), 0)
}

func TestUjpClient_aServerTimeAnswerWithoutATimestampStopsTheCall(t *testing.T) {
	srv := cNewServer(t)
	srv.stub(http.MethodGet, ServerTime, cReply{status: 200, body: "{}"})

	_, err := cClient(t, srv, &cFakeClock{}).Status(cCtx, testsupport.EUID)

	cTransport(t, err)
}

// The Java test dials 127.0.0.1:1; a server that was closed is a port nobody listens on, on any machine.
func TestUjpClient_aConnectionFailureIsATransportFailure(t *testing.T) {
	srv := cNewServer(t)
	srv.Close()

	_, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, testsupport.SimpleInvoice())

	e := cTransport(t, err)
	cEqual(t, "HTTPStatus", e.HTTPStatus, -1)
}

// ---- the configuration ----

func TestUjpClient_theBuilderHasNoDefaultHostOrIdentity(t *testing.T) {
	srv := cNewServer(t)
	for _, c := range []struct {
		missing string
		clear   func(*ClientConfig)
	}{
		{"baseUrl", func(c *ClientConfig) { c.BaseURL = "" }},
		{"eujpId", func(c *ClientConfig) { c.EujpID = "" }},
		{"edb", func(c *ClientConfig) { c.Edb = "" }},
		{"certificateSerialNumber", func(c *ClientConfig) { c.CertificateSerialNumber = "" }},
	} {
		config := cConfig(t, srv, &cFakeClock{})
		c.clear(&config)

		_, err := NewClient(config)

		cIsState(t, err)
		if err == nil || err.Error() != c.missing+" is required" {
			t.Errorf("without %s: error %v, want %q", c.missing, err, c.missing+" is required")
		}
	}
}

func TestUjpClient_theBuilderRequiresASerializerButNotASigner(t *testing.T) {
	srv := cNewServer(t)
	config := cConfig(t, srv, &cFakeClock{})
	config.Serializer = nil
	_, err := NewClient(config)
	cIsState(t, err)
	if err == nil || err.Error() != "serializer is required" {
		t.Errorf("error %v, want %q", err, "serializer is required")
	}

	config = cConfig(t, srv, &cFakeClock{})
	config.Signer = nil
	if _, err := NewClient(config); err != nil {
		t.Errorf("a client without a signer: %v", err)
	}
}

// The Java test also passes "" for the certificate serial number and null for the host, the HTTP client and the
// throttle. In Go "" is absent, which is refused as missing (ErrIllegalState), so whitespace stands for it here;
// a nil HTTPClient or throttle selects the default and has no refusal to test.
func TestUjpClient_theBuilderRefusesBlankIdentifiersAndNulls(t *testing.T) {
	srv := cNewServer(t)
	for _, c := range []struct {
		name  string
		blank func(*ClientConfig)
	}{
		{"edb", func(c *ClientConfig) { c.Edb = " " }},
		{"certificateSerialNumber", func(c *ClientConfig) { c.CertificateSerialNumber = " " }},
		{"eujpId", func(c *ClientConfig) { c.EujpID = "\t" }},
	} {
		config := cConfig(t, srv, &cFakeClock{})
		c.blank(&config)

		_, err := NewClient(config)

		cIsArgument(t, err)
		if err == nil || err.Error() != c.name+" must not be blank" {
			t.Errorf("blank %s: error %v, want %q", c.name, err, c.name+" must not be blank")
		}
	}
}

func TestUjpClient_aCallerSuppliedHttpClientIsUsed(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, testsupport.Submitted)
	counting := &cCountingTransport{inner: http.DefaultTransport}
	config := cConfig(t, srv, &cFakeClock{})
	config.HTTPClient = &http.Client{Transport: counting}

	result, err := cNewClient(t, config).Submit(cCtx, testsupport.SimpleInvoice())
	if err != nil {
		t.Fatal(err)
	}

	if result.Euid == "" {
		t.Error("no euid")
	}
	cEqual(t, "requests through the caller's client", counting.count, 2)
}

type cCountingTransport struct {
	inner http.RoundTripper
	count int
}

func (c *cCountingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c.count++
	return c.inner.RoundTrip(r)
}

// ---- Go-specific ----

func TestGo_aClientWithOnlyTheRequiredConfigurationUsesTheDefaults(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	client := cNewClient(t, ClientConfig{BaseURL: srv.URL, EujpID: cEujpID, Edb: cEdb, CertificateSerialNumber: cSerial,
		Serializer: serialization.NewUjpJSONSerializer()})
	before := time.Now()

	prepared, err := client.PrepareStatus(cCtx, testsupport.EUID)
	if err != nil {
		t.Fatal(err)
	}

	if prepared.PreparedAt().Before(before.Add(-time.Second)) || prepared.PreparedAt().After(time.Now().Add(time.Second)) {
		t.Errorf("PreparedAt = %v, want now", prepared.PreparedAt())
	}
}

func TestGo_aBaseUrlThatIsNotAbsoluteIsRefused(t *testing.T) {
	srv := cNewServer(t)
	for _, base := range []string{"gateway.test", "/einvoice_api", "http://", "http://[::1"} {
		config := cConfig(t, srv, &cFakeClock{})
		config.BaseURL = base

		_, err := NewClient(config)

		cIsArgument(t, err)
		cErrorContains(t, err, "baseUrl is not an absolute URL")
	}
}

func TestGo_theFailureOfAPrepareStepBeforeTheSendComesBack(t *testing.T) {
	srv := cNewServer(t)
	srv.stub(http.MethodGet, ServerTime, cReply{status: 500, body: testsupport.BareError("E5000", "down")})
	client := cClient(t, srv, &cFakeClock{})

	_, err := client.PrepareSubmit(cCtx, testsupport.SimpleInvoice())
	cEqual(t, "submit", cRefusal(t, err).ErrorCode, "E5000")
	_, err = client.PrepareStatus(cCtx, testsupport.EUID)
	cEqual(t, "status", cRefusal(t, err).ErrorCode, "E5000")
	_, err = client.PrepareStatusHistory(cCtx, testsupport.EUID, civil.Date{})
	cEqual(t, "history", cRefusal(t, err).ErrorCode, "E5000")
	_, err = client.Submit(cCtx, testsupport.SimpleInvoice())
	cEqual(t, "one-call submit", cRefusal(t, err).ErrorCode, "E5000")
}

func TestGo_aSerializerThatRefusesStopsTheSubmitBeforeAnythingIsSigned(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	config := cConfig(t, srv, &cFakeClock{})
	refused := errors.New("cannot serialize")
	config.Serializer = cFailingSerializer{refused}

	_, err := cNewClient(t, config).Submit(cCtx, testsupport.SimpleInvoice())

	if !errors.Is(err, refused) {
		t.Errorf("error %v, want %v", err, refused)
	}
	cEqual(t, "sends", len(srv.requests(http.MethodPost, SalesInvoiceSend)), 0)
}

type cFailingSerializer struct{ err error }

func (f cFailingSerializer) Serialize(model.Document, civil.DateTime) ([]byte, error) {
	return nil, f.err
}
func (f cFailingSerializer) ContentType() string { return "application/json" }

func TestGo_aSignerThatFailsStopsTheCallBeforeAnythingIsSent(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	failure := &signing.SigningError{Message: "the token was removed"}
	config := cConfig(t, srv, &cFakeClock{})
	config.Signer = cSignerFunc(func([]byte) (string, error) { return "", failure })
	client := cNewClient(t, config)

	_, err := client.Submit(cCtx, testsupport.SimpleInvoice())
	if !errors.Is(err, failure) {
		t.Errorf("submit: error %v, want %v", err, failure)
	}
	_, err = client.Status(cCtx, testsupport.EUID)
	if !errors.Is(err, failure) {
		t.Errorf("status: error %v, want %v", err, failure)
	}
	_, err = client.StatusHistory(cCtx, testsupport.EUID, civil.Date{})
	if !errors.Is(err, failure) {
		t.Errorf("history: error %v, want %v", err, failure)
	}
	for _, path := range []string{SalesInvoiceSend, SalesInvoiceCurrentStatus, SalesInvoiceStatusHistory} {
		cEqual(t, path, len(srv.requests(http.MethodPost, path)), 0)
	}
}

// cSignerFunc is a signing.Signer made of a function.
type cSignerFunc func(payload []byte) (string, error)

func (f cSignerFunc) SignCompact(payload []byte) (string, error) { return f(payload) }

func TestGo_aStatusOutsideTheIntRangeOrNotANumberReadsAsAbsent(t *testing.T) {
	for _, status := range []string{"3000000000", "-3000000000", `"200"`, "null", "true"} {
		srv := cNewServer(t)
		srv.stubServerTime(cServerTime)
		srv.stubSend(200, `{"euid":"E1","status":`+status+`}`)

		result, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, testsupport.SimpleInvoice())
		if err != nil {
			t.Fatal(err)
		}

		if result.Status != nil {
			t.Errorf("status %s: Status = %d, want absent", status, *result.Status)
		}
	}
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, `{"euid":"E1","status":2147483647,"e_invoice_user":true}`)
	result, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, testsupport.SimpleInvoice())
	if err != nil {
		t.Fatal(err)
	}
	if result.Status == nil || *result.Status != 2147483647 {
		t.Errorf("Status = %v, want the largest int", result.Status)
	}
}

func TestGo_aNumberServedForATextMemberIsReadAsWritten(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubStatus(200, `{"docStatus":{"statusCode":3,"docNumber":12.50,"docType":100,"euid":true}}`)

	status, err := cClient(t, srv, &cFakeClock{}).Status(cCtx, testsupport.EUID)
	if err != nil {
		t.Fatal(err)
	}

	cEqual(t, "Code", status.Code, "3")
	cEqual(t, "DocNumber", status.DocNumber, "12.50")
	cEqual(t, "DocType", status.DocType, "100")
	cEqual(t, "Euid", status.Euid, "")
}

func TestGo_aReceiptTimeInAnotherOffsetIsTheSameInstant(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, `{"euid":"E1","timestamp":"2026-01-05T09:26:07.5+01:00"}`)

	result, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, testsupport.SimpleInvoice())
	if err != nil {
		t.Fatal(err)
	}

	if want := cInstant("2026-01-05T08:26:07.5Z"); !result.Timestamp.Equal(want) {
		t.Errorf("Timestamp = %v, want %v", result.Timestamp, want)
	}
}

func TestGo_aStatusReasonIsAbsentWhenNoMemberOfItIsServed(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubStatus(200, `{"docStatus":{"statusCode":"05","rejectReasonCode":"O-2","voidComment":"only a comment"}}`)

	status, err := cClient(t, srv, &cFakeClock{}).Status(cCtx, testsupport.EUID)
	if err != nil {
		t.Fatal(err)
	}

	cDeepEqual(t, "RejectReason", status.RejectReason, &StatusReason{Code: "O-2"})
	cDeepEqual(t, "VoidReason", status.VoidReason, &StatusReason{Comment: "only a comment"})
	if status.CorrectionReason != nil {
		t.Errorf("CorrectionReason = %v, want absent", status.CorrectionReason)
	}
}

func TestGo_aBodyCutShortIsATransportFailure(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	truncating := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == ServerTime {
			_, _ = io.WriteString(w, testsupport.ServerTime(cServerTime))
			return
		}
		w.Header().Set("Content-Length", "100")
		_, _ = io.WriteString(w, `{"euid":"E1"`)
	}))
	defer truncating.Close()
	config := cConfig(t, srv, &cFakeClock{})
	config.BaseURL = truncating.URL

	_, err := cNewClient(t, config).Submit(cCtx, testsupport.SimpleInvoice())

	e := cTransport(t, err)
	cEqual(t, "HTTPStatus", e.HTTPStatus, -1)
	cContains(t, "message", e.Message, "I/O failure")
}

func TestGo_aBodyThatIsNotUtf8IsKeptWithTheReplacementCharacter(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(502, "bad \xff\xfe gateway")

	_, err := cClient(t, srv, &cFakeClock{}).Submit(cCtx, testsupport.SimpleInvoice())

	cEqual(t, "ResponseBody", cRefusal(t, err).ResponseBody, "bad � gateway")
}

func TestGo_anEmptyAnswerIsUnreadable(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubHistory(200, "")

	_, err := cClient(t, srv, &cFakeClock{}).StatusHistory(cCtx, testsupport.EUID, civil.Date{})

	e := cTransport(t, err)
	cEqual(t, "HTTPStatus", e.HTTPStatus, 200)
	cEqual(t, "ResponseBody", e.ResponseBody, "")
	cContains(t, "message", e.Message, "not a JSON object")
}

func TestGo_aPathInTheBaseUrlIsReplacedByTheEndpointsOwnRoot(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	config := cConfig(t, srv, &cFakeClock{})
	config.BaseURL = srv.URL + "/ignored/"

	if _, err := cNewClient(t, config).PrepareStatus(cCtx, testsupport.EUID); err != nil {
		t.Fatal(err)
	}

	cEqual(t, "url", srv.only(t, http.MethodGet, ServerTime).URI, "/einvoice_api/api/v1/server-time")
}

func TestGo_aCancelledContextFailsTheCallBeforeAnythingIsSent(t *testing.T) {
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := cClient(t, srv, &cFakeClock{}).PrepareStatus(ctx, testsupport.EUID)

	e := cTransport(t, err)
	cEqual(t, "HTTPStatus", e.HTTPStatus, -1)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error %v does not keep context.Canceled", err)
	}
	srv.requireNoRequests(t)
}
