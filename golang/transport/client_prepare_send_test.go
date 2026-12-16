package transport

import (
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	efaktura "github.com/blagojsk/e-faktura/golang"
	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/internal/testsupport"
	"github.com/blagojsk/e-faktura/golang/model"
	"github.com/blagojsk/e-faktura/golang/serialization"
	"github.com/blagojsk/e-faktura/golang/signing"
)

// Client's prepare and send against an httptest server standing in for the gateway: that the two halves post what
// the one-call forms post, and that Send refuses what it must before anything leaves. Nothing here contacts a UJP
// host, and no test sleeps.

var cNow = time.Date(2026, time.January, 5, 11, 0, 0, 500_000_000, time.UTC)

// cMutableClock is the client's clock, which a test moves.
type cMutableClock struct{ now time.Time }

func (c *cMutableClock) Now() time.Time { return c.now }

func (c *cMutableClock) advance(d time.Duration) { c.now = c.now.Add(d) }

// cPrepareSend is a stand-in gateway answering the server time and the three posts, a clock for the client, and
// the client over both.
type cPrepareSend struct {
	srv    *cServer
	clock  *cMutableClock
	signer *signing.JwsRs256Signer
	cred   signing.SigningCredential
}

func cNewPrepareSend(t *testing.T) *cPrepareSend {
	t.Helper()
	srv := cNewServer(t)
	srv.stubServerTime(cServerTime)
	srv.stubSend(200, testsupport.Submitted)
	srv.stubStatus(200, testsupport.CurrentStatus)
	srv.stubHistory(200, testsupport.StatusHistory)
	return &cPrepareSend{srv: srv, clock: &cMutableClock{now: cNow}, signer: cSigner(t),
		cred: cCredential(t, "test-signing-key.p12")}
}

func (p *cPrepareSend) config(t *testing.T, withSigner bool) ClientConfig {
	t.Helper()
	config := cConfig(t, p.srv, &cFakeClock{})
	config.Clock = p.clock.Now
	if !withSigner {
		config.Signer = nil
	}
	return config
}

func (p *cPrepareSend) client(t *testing.T, withSigner bool) *Client {
	t.Helper()
	return cNewClient(t, p.config(t, withSigner))
}

func (p *cPrepareSend) sign(t *testing.T, payload []byte) string {
	t.Helper()
	return cMust(p.signer.SignCompact(payload))
}

func cText(payload []byte) string { return string(payload) }

// ---- prepare ----

func TestUjpClientPrepareSend_prepareSubmitReadsTheServerTimeAndSignsAndSendsNothing(t *testing.T) {
	p := cNewPrepareSend(t)
	document := testsupport.SimpleInvoice()

	prepared, err := p.client(t, true).PrepareSubmit(cCtx, document)
	if err != nil {
		t.Fatal(err)
	}

	cEqual(t, "Kind", prepared.Kind(), KindSubmit)
	cEqual(t, "RequestTimestamp", prepared.RequestTimestamp(), civil.MustParseDateTime(cServerTime))
	cEqual(t, "DocTypeCode", prepared.DocTypeCode(), "100")
	expected, err := serialization.NewUjpJSONSerializer().Serialize(document, civil.MustParseDateTime(cServerTime))
	if err != nil {
		t.Fatal(err)
	}
	cDeepEqual(t, "Payload", prepared.Payload(), expected)
	if !prepared.PreparedAt().Equal(cNow) {
		t.Errorf("PreparedAt = %v, want %v", prepared.PreparedAt(), cNow)
	}
	if want := cNow.Add(4 * time.Minute); !prepared.ExpiresAt().Equal(want) {
		t.Errorf("ExpiresAt = %v, want %v", prepared.ExpiresAt(), want)
	}
	cEqual(t, "requests", len(p.srv.all()), 1)
	cEqual(t, "server-time reads", len(p.srv.requests(http.MethodGet, ServerTime)), 1)
}

func TestUjpClientPrepareSend_prepareStatusAndHistoryBuildThePayloadsTheOneCallFormsSign(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, true)

	status, err := client.PrepareStatus(cCtx, testsupport.EUID)
	if err != nil {
		t.Fatal(err)
	}
	history, err := client.PrepareStatusHistory(cCtx, testsupport.EUID, civil.DateOf(2026, time.January, 1))
	if err != nil {
		t.Fatal(err)
	}
	historyWithoutDate, err := client.PrepareStatusHistory(cCtx, testsupport.EUID, civil.Date{})
	if err != nil {
		t.Fatal(err)
	}

	cEqual(t, "status payload", cText(status.Payload()),
		`{"requestTimestamp":"2026-01-05T12:00:00","euid":"`+testsupport.EUID+`"}`)
	cEqual(t, "history payload", cText(history.Payload()),
		`{"requestTimestamp":"2026-01-05T12:00:00","euid":"`+testsupport.EUID+`","dateFrom":"2026-01-01"}`)
	if strings.Contains(cText(historyWithoutDate.Payload()), "dateFrom") {
		t.Errorf("the payload %s names dateFrom", cText(historyWithoutDate.Payload()))
	}
	cEqual(t, "status kind", status.Kind(), KindStatus)
	cEqual(t, "history kind", history.Kind(), KindStatusHistory)
	cEqual(t, "status DocTypeCode", status.DocTypeCode(), "")
	cEqual(t, "posts", len(p.srv.requests(http.MethodPost, SalesInvoiceCurrentStatus)), 0)
}

// The Java test also passes a null document, a NullPointerException there; the Go counterpart is the zero
// Document, which the client refuses with the same kind of refusal as any other argument it cannot use.
func TestUjpClientPrepareSend_prepareRefusesABlankEuidAndANullDocumentBeforeAnyRequest(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, true)

	_, err := client.PrepareStatus(cCtx, " ")
	cIsArgument(t, err)
	_, err = client.PrepareStatusHistory(cCtx, "", civil.Date{})
	cIsArgument(t, err)
	_, err = client.PrepareSubmit(cCtx, model.Document{})
	cIsArgument(t, err)
	p.srv.requireNoRequests(t)
}

// ---- prepare, sign, send: the same request as the one-call form ----

func TestUjpClientPrepareSend_prepareSignSendOfASubmitPostsWhatSubmitPosts(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, true)
	document := testsupport.SimpleInvoice()
	prepared := cMust(client.PrepareSubmit(cCtx, document))

	twoStep, err := client.Send(cCtx, prepared, p.sign(t, prepared.Payload()), nil)
	if err != nil {
		t.Fatal(err)
	}
	oneCall, err := client.Submit(cCtx, document)
	if err != nil {
		t.Fatal(err)
	}

	posts := p.srv.requests(http.MethodPost, SalesInvoiceSend)
	cEqual(t, "posts", len(posts), 2)
	cEqual(t, "the two bodies", posts[0].Body, posts[1].Body)
	for _, header := range []string{"X-EUJP-ID", "X-EDB", "X-SERIAL-NUMBER", "X-DOC-TYPE-CODE", "Content-Type"} {
		if !posts[0].has(header) {
			t.Errorf("the first post lacks %s", header)
		}
		cEqual(t, header, posts[0].Header.Get(header), posts[1].Header.Get(header))
	}
	cEqual(t, "X-DOC-TYPE-CODE", posts[0].Header.Get("X-DOC-TYPE-CODE"), "100")
	envelope := cParseObject(t, posts[0].Body)
	cDeepEqual(t, "envelope members", envelope.Keys(), []string{"requestTimestamp", "jws"})
	timestamp, _ := envelope.GetString("requestTimestamp")
	cEqual(t, "requestTimestamp", timestamp, cServerTime)
	cEqual(t, "twoStep euid", twoStep.Submission.Euid, oneCall.Euid)
	cEqual(t, "euid", oneCall.Euid, "01a00000-0000-7000-8000-000000000011")
	cEqual(t, "answer kind", twoStep.Kind, KindSubmit)
}

func TestUjpClientPrepareSend_prepareSignSendOfAStatusPostsWhatStatusPosts(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, true)
	prepared := cMust(client.PrepareStatus(cCtx, testsupport.EUID))

	twoStep, err := client.Send(cCtx, prepared, p.sign(t, prepared.Payload()), nil)
	if err != nil {
		t.Fatal(err)
	}
	oneCall, err := client.Status(cCtx, testsupport.EUID)
	if err != nil {
		t.Fatal(err)
	}

	posts := p.srv.requests(http.MethodPost, SalesInvoiceCurrentStatus)
	cEqual(t, "posts", len(posts), 2)
	cEqual(t, "the two bodies", posts[0].Body, posts[1].Body)
	cDeepEqual(t, "envelope members", cParseObject(t, posts[0].Body).Keys(), []string{"jws"})
	for _, header := range []string{"X-EUJP-ID", "X-EDB", "X-SERIAL-NUMBER"} {
		if !posts[0].has(header) {
			t.Errorf("the first post lacks %s", header)
		}
		cEqual(t, header, posts[0].Header.Get(header), posts[1].Header.Get(header))
	}
	if posts[0].has("X-DOC-TYPE-CODE") {
		t.Error("a status read carries X-DOC-TYPE-CODE")
	}
	cEqual(t, "twoStep code", twoStep.Status.Code, "03")
	cEqual(t, "oneCall code", oneCall.Code, "03")
	cEqual(t, "answer kind", twoStep.Kind, KindStatus)
}

func TestUjpClientPrepareSend_prepareSignSendOfAHistoryPostsWhatStatusHistoryPosts(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, true)
	from := civil.DateOf(2026, time.January, 1)
	prepared := cMust(client.PrepareStatusHistory(cCtx, testsupport.EUID, from))

	twoStep, err := client.Send(cCtx, prepared, p.sign(t, prepared.Payload()), nil)
	if err != nil {
		t.Fatal(err)
	}
	oneCall, err := client.StatusHistory(cCtx, testsupport.EUID, from)
	if err != nil {
		t.Fatal(err)
	}

	posts := p.srv.requests(http.MethodPost, SalesInvoiceStatusHistory)
	cEqual(t, "posts", len(posts), 2)
	cEqual(t, "the two bodies", posts[0].Body, posts[1].Body)
	cEqual(t, "X-SERIAL-NUMBER", posts[0].Header.Get("X-SERIAL-NUMBER"), "5A:3C:0F")
	if len(twoStep.History) == 0 {
		t.Error("the two-step history is empty")
	}
	cDeepEqual(t, "history", twoStep.History, oneCall)
	cEqual(t, "answer kind", twoStep.Kind, KindStatusHistory)
}

// The Java test restores a typed request with asStatus(); Go has one PreparedRequest type, so the restored
// request's Kind is checked instead.
func TestUjpClientPrepareSend_aRequestStoredAsJsonAndRestoredIsSentAsWellAndSendIsTheOnlyPost(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, false)
	stored := cMust(client.PrepareStatus(cCtx, testsupport.EUID)).ToJSON()
	cEqual(t, "posts", len(p.srv.requests(http.MethodPost, SalesInvoiceCurrentStatus)), 0)

	restored, err := PreparedRequestFromJSON(stored)
	if err != nil {
		t.Fatal(err)
	}
	cEqual(t, "restored kind", restored.Kind(), KindStatus)
	p.clock.advance(3 * time.Minute)
	answer, err := client.Send(cCtx, restored, p.sign(t, restored.Payload()), nil)
	if err != nil {
		t.Fatal(err)
	}

	cEqual(t, "Euid", answer.Status.Euid, testsupport.EUID)
	cEqual(t, "posts", len(p.srv.requests(http.MethodPost, SalesInvoiceCurrentStatus)), 1)
}

// ---- expiry ----

func TestUjpClientPrepareSend_sendRefusesAnExpiredRequestAndNothingReachesTheGateway(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, false)
	prepared := cMust(client.PrepareStatus(cCtx, testsupport.EUID))
	jws := p.sign(t, prepared.Payload())
	p.srv.reset()

	p.clock.advance(4 * time.Minute)

	_, err := client.Send(cCtx, prepared, jws, nil)
	var expired *PreparedRequestExpiredError
	if !errors.As(err, &expired) {
		t.Fatalf("error %v (%T) is not a *PreparedRequestExpiredError", err, err)
	}
	if expired.Prepared != prepared {
		t.Error("the error does not carry the prepared request itself")
	}
	if !expired.ExpiresAt().Equal(prepared.ExpiresAt()) {
		t.Errorf("ExpiresAt = %v, want %v", expired.ExpiresAt(), prepared.ExpiresAt())
	}
	cContains(t, "message", err.Error(), civil.FormatInstant(prepared.ExpiresAt()))
	cContains(t, "message", err.Error(), "nothing was sent")
	p.srv.requireNoRequests(t)
}

func TestUjpClientPrepareSend_sendStillWorksAtTheLastMomentBeforeTheExpiry(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, false)
	prepared := cMust(client.PrepareStatus(cCtx, testsupport.EUID))
	p.clock.advance(4*time.Minute - time.Millisecond)

	answer, err := client.Send(cCtx, prepared, p.sign(t, prepared.Payload()), nil)
	if err != nil {
		t.Fatal(err)
	}

	cEqual(t, "Code", answer.Status.Code, "03")
}

func TestUjpClientPrepareSend_theExpiryIsCheckedBeforeTheJwsIsLookedAt(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, false)
	prepared := cMust(client.PrepareStatus(cCtx, testsupport.EUID))
	p.clock.advance(5 * time.Minute)

	_, err := client.Send(cCtx, prepared, "not a jws", nil)

	var expired *PreparedRequestExpiredError
	if !errors.As(err, &expired) {
		t.Errorf("error %v (%T) is not a *PreparedRequestExpiredError", err, err)
	}
}

// ---- the JWS checks ----

func TestUjpClientPrepareSend_sendRefusesAJwsWhosePayloadDiffersAndNothingIsSent(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, false)
	prepared := cMust(client.PrepareStatus(cCtx, testsupport.EUID))
	p.srv.reset()
	jws := p.sign(t, []byte(`{"requestTimestamp":"2026-01-05T12:00:00","euid":"other"}`))

	_, err := client.Send(cCtx, prepared, jws, nil)

	cIsArgument(t, err)
	cErrorContains(t, err, "payload differs")
	p.srv.requireNoRequests(t)
}

func TestUjpClientPrepareSend_sendRefusesAJwsWithAHeaderTheLibraryDoesNotWrite(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, false)
	prepared := cMust(client.PrepareStatus(cCtx, testsupport.EUID))
	p.srv.reset()
	payload := cB64(prepared.Payload())
	signature := cB64([]byte{1, 2, 3})

	for _, header := range []string{
		`{"alg":"none","typ":"JWT"}`,
		`{"alg":"RS256","typ":"JWS"}`,
		`{"alg":"RS256"}`,
		`{"typ":"JWT"}`,
		`{"alg":"RS256","typ":"JWT","kid":"1"}`,
		`{"alg":"RS256","typ":"JWT","jku":"https://elsewhere.invalid/keys"}`,
		`{"alg":256,"typ":"JWT"}`,
		`["RS256"]`,
		`not json`,
	} {
		jws := cB64([]byte(header)) + "." + payload + "." + signature
		_, err := client.Send(cCtx, prepared, jws, nil)
		if !errors.Is(err, efaktura.ErrInvalidArgument) {
			t.Errorf("header %s: error %v is not an invalid argument", header, err)
			continue
		}
		cContains(t, "message for "+header, err.Error(), "header")
	}
	_, err := client.Send(cCtx, prepared, "!!!."+payload+"."+signature, nil)
	cIsArgument(t, err)
	cErrorContains(t, err, "header")
	p.srv.requireNoRequests(t)
}

func TestUjpClientPrepareSend_sendAcceptsTheX5cHeaderTheLibraryCanWrite(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, false)
	prepared := cMust(client.PrepareStatus(cCtx, testsupport.EUID))
	withChain := cMust(signing.NewJwsRs256SignerWithChain(p.cred.PrivateKey, p.cred.CertificateChain))
	jws := cMust(withChain.SignCompact(prepared.Payload()))

	answer, err := client.Send(cCtx, prepared, jws, nil)
	if err != nil {
		t.Fatal(err)
	}

	cEqual(t, "Code", answer.Status.Code, "03")
}

// The Java test also sends a null JWS and a null request, each a NullPointerException; the Go counterpart of the
// null JWS is the "" row, and the null request is refused as an invalid argument.
func TestUjpClientPrepareSend_sendRefusesAMalformedTokenAndNothingIsSent(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, false)
	prepared := cMust(client.PrepareStatus(cCtx, testsupport.EUID))
	p.srv.reset()
	valid := p.sign(t, prepared.Payload())
	parts := strings.Split(valid, ".")

	for _, jws := range []string{"", "abc", "a.b", "a.b.c.d", "..", parts[0] + "." + parts[1] + ".",
		"." + parts[1] + "." + parts[2], parts[0] + "." + "!!!" + "." + parts[2]} {
		_, err := client.Send(cCtx, prepared, jws, nil)
		if !errors.Is(err, efaktura.ErrInvalidArgument) {
			t.Errorf("'%s': error %v is not an invalid argument", jws, err)
			continue
		}
		cContains(t, "message for '"+jws+"'", err.Error(), "JWS")
	}
	_, err := client.Send(cCtx, nil, valid, nil)
	cIsArgument(t, err)
	p.srv.requireNoRequests(t)
}

// ---- the certificate overload ----

func TestUjpClientPrepareSend_sendWithACertificateRefusesAJwsSignedByAnotherKeyAndNothingIsSent(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, false)
	prepared := cMust(client.PrepareStatus(cCtx, testsupport.EUID))
	p.srv.reset()
	other := cCredential(t, "test-signing-key-2.p12")
	anotherSigner := cMust(signing.NewJwsRs256Signer(other.PrivateKey))
	signedByAnother := cMust(anotherSigner.SignCompact(prepared.Payload()))

	_, err := client.Send(cCtx, prepared, signedByAnother, p.cred.CertificateChain[0])

	var signingError *signing.SigningError
	if !errors.As(err, &signingError) {
		t.Fatalf("error %v (%T) is not a *signing.SigningError", err, err)
	}
	cContains(t, "message", err.Error(), "does not verify")
	p.srv.requireNoRequests(t)
}

// The Java test then sends with a null certificate and expects a NullPointerException, because the overload
// requires one. In Go a nil certificate is how the one without a certificate is called: it checks no signature,
// so a JWS made with another key is sent. That is the documented difference, asserted here.
func TestUjpClientPrepareSend_sendWithACertificateAcceptsTheRightKey(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, false)
	prepared := cMust(client.PrepareStatus(cCtx, testsupport.EUID))

	answer, err := client.Send(cCtx, prepared, p.sign(t, prepared.Payload()), p.cred.CertificateChain[0])
	if err != nil {
		t.Fatal(err)
	}

	cEqual(t, "Code", answer.Status.Code, "03")
	other := cCredential(t, "test-signing-key-2.p12")
	anotherSigner := cMust(signing.NewJwsRs256Signer(other.PrivateKey))
	unchecked, err := client.Send(cCtx, prepared, cMust(anotherSigner.SignCompact(prepared.Payload())), nil)
	if err != nil {
		t.Fatalf("a nil certificate checks no signature, but: %v", err)
	}
	cEqual(t, "unchecked Code", unchecked.Status.Code, "03")
}

func TestUjpClientPrepareSend_thePayloadIsCheckedBeforeTheSignature(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, false)
	prepared := cMust(client.PrepareStatus(cCtx, testsupport.EUID))
	jws := p.sign(t, []byte("other"))

	_, err := client.Send(cCtx, prepared, jws, cCredential(t, "test-signing-key-2.p12").CertificateChain[0])

	cIsArgument(t, err)
}

// ---- a client without a Signer ----

func TestUjpClientPrepareSend_aClientWithoutASignerPreparesAndSends(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, false)

	prepared := cMust(client.PrepareSubmit(cCtx, testsupport.SimpleInvoice()))
	answer, err := client.Send(cCtx, prepared, p.sign(t, prepared.Payload()), nil)
	if err != nil {
		t.Fatal(err)
	}

	if answer.Submission.Euid == "" {
		t.Error("no euid")
	}
}

func TestUjpClientPrepareSend_theOneCallFormsOfAClientWithoutASignerSayWhatToUseAndSendNothing(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, false)

	_, err := client.Submit(cCtx, testsupport.SimpleInvoice())
	cIsState(t, err)
	if err == nil || err.Error() != "no Signer configured: use PrepareSubmit/PrepareStatus/PrepareStatusHistory and Send" {
		t.Errorf("submit: error %v", err)
	}
	_, err = client.Status(cCtx, testsupport.EUID)
	cIsState(t, err)
	if err == nil || !strings.HasPrefix(err.Error(), "no Signer configured") {
		t.Errorf("status: error %v", err)
	}
	_, err = client.StatusHistory(cCtx, testsupport.EUID, civil.Date{})
	cIsState(t, err)
	if err == nil || !strings.HasPrefix(err.Error(), "no Signer configured") {
		t.Errorf("history: error %v", err)
	}
	p.srv.requireNoRequests(t)
}

// The Java test also passes a null clock to the builder, a NullPointerException; a nil Clock selects time.Now in
// Go, so there is no refusal to test.
func TestUjpClientPrepareSend_theBuilderStillRequiresTheSerializer(t *testing.T) {
	p := cNewPrepareSend(t)
	config := p.config(t, false)
	config.Serializer = nil

	_, err := NewClient(config)

	cIsState(t, err)
	cErrorContains(t, err, "serializer")
}

// ---- the one-call forms go through send ----

func TestUjpClientPrepareSend_aSignerThatSignsSomethingElseIsCaughtByTheOneCallFormToo(t *testing.T) {
	p := cNewPrepareSend(t)
	config := p.config(t, true)
	config.Signer = cSignerFunc(func([]byte) (string, error) {
		return p.signer.SignCompact([]byte("something else"))
	})
	client := cNewClient(t, config)

	_, err := client.Status(cCtx, testsupport.EUID)

	cIsArgument(t, err)
	cErrorContains(t, err, "payload differs")
	cEqual(t, "posts", len(p.srv.requests(http.MethodPost, SalesInvoiceCurrentStatus)), 0)
}

// ---- Go-specific ----

func TestGo_theAnswerOfASendCarriesOnlyTheFieldOfItsKind(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, true)
	status := cMust(client.PrepareStatus(cCtx, testsupport.EUID))

	answer, err := client.Send(cCtx, status, p.sign(t, status.Payload()), nil)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(answer.Submission, SubmissionResult{}) || answer.History != nil {
		t.Errorf("a status answer carries more than its status: %+v", answer)
	}
}

func TestGo_aSendRefusalOfTheGatewayIsAUjpErrorForEachKind(t *testing.T) {
	p := cNewPrepareSend(t)
	client := p.client(t, true)
	refusal := testsupport.WrappedError("E4012", "Invalid requestTimestamp")
	p.srv.stubSend(400, refusal)
	p.srv.stubStatus(400, refusal)
	p.srv.stubHistory(400, refusal)
	submit := cMust(client.PrepareSubmit(cCtx, testsupport.SimpleInvoice()))
	status := cMust(client.PrepareStatus(cCtx, testsupport.EUID))
	history := cMust(client.PrepareStatusHistory(cCtx, testsupport.EUID, civil.Date{}))

	for _, prepared := range []*PreparedRequest{submit, status, history} {
		answer, err := client.Send(cCtx, prepared, p.sign(t, prepared.Payload()), nil)

		cEqual(t, prepared.Kind().String()+" error code", cRefusal(t, err).ErrorCode, "E4012")
		if !reflect.DeepEqual(answer, Answer{}) {
			t.Errorf("%s: a refused send answered %+v", prepared.Kind(), answer)
		}
	}
}
