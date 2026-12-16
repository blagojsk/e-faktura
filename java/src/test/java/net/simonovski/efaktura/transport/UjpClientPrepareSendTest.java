package net.simonovski.efaktura.transport;

import static com.github.tomakehurst.wiremock.client.WireMock.aResponse;
import static com.github.tomakehurst.wiremock.client.WireMock.get;
import static com.github.tomakehurst.wiremock.client.WireMock.post;
import static com.github.tomakehurst.wiremock.client.WireMock.urlPathEqualTo;
import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import com.github.tomakehurst.wiremock.http.RequestMethod;
import com.github.tomakehurst.wiremock.junit5.WireMockExtension;
import com.github.tomakehurst.wiremock.verification.LoggedRequest;
import java.io.IOException;
import java.io.InputStream;
import java.net.URI;
import java.nio.charset.StandardCharsets;
import java.time.Clock;
import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.LocalDateTime;
import java.time.ZoneId;
import java.util.Base64;
import java.util.List;
import net.simonovski.efaktura.internal.json.JsonObject;
import net.simonovski.efaktura.internal.json.JsonParser;
import net.simonovski.efaktura.model.Document;
import net.simonovski.efaktura.serialization.UjpJsonSerializer;
import net.simonovski.efaktura.signing.JwsRs256Signer;
import net.simonovski.efaktura.signing.Pkcs12KeyStores;
import net.simonovski.efaktura.signing.Signer;
import net.simonovski.efaktura.signing.SigningCredential;
import net.simonovski.efaktura.signing.SigningException;
import net.simonovski.efaktura.testsupport.DocumentFixtures;
import net.simonovski.efaktura.testsupport.GatewayBodies;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.extension.RegisterExtension;

/**
 * {@link UjpClient}'s prepare and send against WireMock standing in for the gateway: that the two
 * halves post what the one-call forms post, and that {@code send} refuses what it must before
 * anything leaves. Nothing here contacts a UJP host, and no test sleeps.
 */
class UjpClientPrepareSendTest {

  private static final String SERVER_TIME = "2026-01-05T12:00:00";
  private static final Instant NOW = Instant.parse("2026-01-05T11:00:00.500Z");
  private static final char[] PASSWORD = "changeit".toCharArray();

  @RegisterExtension static WireMockExtension wireMock = WireMockExtension.newInstance().build();

  private final UjpJsonSerializer serializer = new UjpJsonSerializer();
  private final MutableClock clock = new MutableClock(NOW);
  private final SigningCredential credential = credential("/keystores/test-signing-key.p12");
  private final Signer signer = new JwsRs256Signer(credential.privateKey());
  private long throttleNanos;

  @BeforeEach
  void serverTimeAnswers() {
    wireMock.stubFor(
        get(urlPathEqualTo(UjpEndpoints.SERVER_TIME))
            .willReturn(
                aResponse()
                    .withStatus(200)
                    .withHeader("Content-Type", "application/json")
                    .withBody(GatewayBodies.serverTime(SERVER_TIME))));
    stubPost(UjpEndpoints.SALES_INVOICE_SEND, GatewayBodies.SUBMITTED);
    stubPost(UjpEndpoints.SALES_INVOICE_CURRENT_STATUS, GatewayBodies.CURRENT_STATUS);
    stubPost(UjpEndpoints.SALES_INVOICE_STATUS_HISTORY, GatewayBodies.STATUS_HISTORY);
  }

  // ---- prepare ----

  @Test
  void prepareSubmitReadsTheServerTimeAndSignsAndSendsNothing() {
    Document document = DocumentFixtures.simpleInvoice();

    PreparedRequest<SubmissionResult> prepared = client(true).prepareSubmit(document);

    assertThat(prepared.kind()).isEqualTo(PreparedRequest.Kind.SUBMIT);
    assertThat(prepared.requestTimestamp()).isEqualTo(LocalDateTime.parse(SERVER_TIME));
    assertThat(prepared.docTypeCode()).isEqualTo("100");
    assertThat(prepared.payload())
        .isEqualTo(serializer.serialize(document, LocalDateTime.parse(SERVER_TIME)));
    assertThat(prepared.preparedAt()).isEqualTo(NOW);
    assertThat(prepared.expiresAt()).isEqualTo(NOW.plus(Duration.ofMinutes(4)));
    assertThat(wireMock.getAllServeEvents()).hasSize(1);
    assertThat(requests(RequestMethod.GET, UjpEndpoints.SERVER_TIME)).hasSize(1);
  }

  @Test
  void prepareStatusAndHistoryBuildThePayloadsTheOneCallFormsSign() {
    UjpClient client = client(true);

    PreparedRequest<SubmissionStatus> status = client.prepareStatus(GatewayBodies.EUID);
    PreparedRequest<List<StatusChange>> history =
        client.prepareStatusHistory(GatewayBodies.EUID, LocalDate.of(2026, 1, 1));
    PreparedRequest<List<StatusChange>> historyWithoutDate =
        client.prepareStatusHistory(GatewayBodies.EUID, null);

    assertThat(text(status.payload()))
        .isEqualTo(
            "{\"requestTimestamp\":\"2026-01-05T12:00:00\",\"euid\":\""
                + GatewayBodies.EUID
                + "\"}");
    assertThat(text(history.payload()))
        .isEqualTo(
            "{\"requestTimestamp\":\"2026-01-05T12:00:00\",\"euid\":\""
                + GatewayBodies.EUID
                + "\",\"dateFrom\":\"2026-01-01\"}");
    assertThat(text(historyWithoutDate.payload())).doesNotContain("dateFrom");
    assertThat(status.kind()).isEqualTo(PreparedRequest.Kind.STATUS);
    assertThat(history.kind()).isEqualTo(PreparedRequest.Kind.STATUS_HISTORY);
    assertThat(status.docTypeCode()).isNull();
    assertThat(requests(RequestMethod.POST, UjpEndpoints.SALES_INVOICE_CURRENT_STATUS)).isEmpty();
  }

  @Test
  void prepareRefusesABlankEuidAndANullDocumentBeforeAnyRequest() {
    UjpClient client = client(true);

    assertThatThrownBy(() -> client.prepareStatus(" "))
        .isInstanceOf(IllegalArgumentException.class);
    assertThatThrownBy(() -> client.prepareStatusHistory(null, null))
        .isInstanceOf(IllegalArgumentException.class);
    assertThatThrownBy(() -> client.prepareSubmit(null)).isInstanceOf(NullPointerException.class);
    assertThat(wireMock.getAllServeEvents()).isEmpty();
  }

  // ---- prepare, sign, send: the same request as the one-call form ----

  @Test
  void prepareSignSendOfASubmitPostsWhatSubmitPosts() {
    UjpClient client = client(true);
    Document document = DocumentFixtures.simpleInvoice();
    PreparedRequest<SubmissionResult> prepared = client.prepareSubmit(document);

    SubmissionResult twoStep = client.send(prepared, signer.signCompact(prepared.payload()));
    SubmissionResult oneCall = client.submit(document);

    List<LoggedRequest> posts = requests(RequestMethod.POST, UjpEndpoints.SALES_INVOICE_SEND);
    assertThat(posts).hasSize(2);
    assertThat(posts.get(0).getBodyAsString()).isEqualTo(posts.get(1).getBodyAsString());
    for (String header :
        List.of("X-EUJP-ID", "X-EDB", "X-SERIAL-NUMBER", "X-DOC-TYPE-CODE", "Content-Type")) {
      assertThat(posts.get(0).getHeader(header))
          .describedAs(header)
          .isNotNull()
          .isEqualTo(posts.get(1).getHeader(header));
    }
    assertThat(posts.get(0).getHeader("X-DOC-TYPE-CODE")).isEqualTo("100");
    JsonObject envelope = (JsonObject) JsonParser.parse(posts.get(0).getBodyAsString());
    assertThat(envelope.members().keySet()).containsExactly("requestTimestamp", "jws");
    assertThat(envelope.getString("requestTimestamp")).isEqualTo(SERVER_TIME);
    assertThat(twoStep.euid())
        .isEqualTo(oneCall.euid())
        .isEqualTo("01a00000-0000-7000-8000-000000000011");
  }

  @Test
  void prepareSignSendOfAStatusPostsWhatStatusPosts() {
    UjpClient client = client(true);
    PreparedRequest<SubmissionStatus> prepared = client.prepareStatus(GatewayBodies.EUID);

    SubmissionStatus twoStep = client.send(prepared, signer.signCompact(prepared.payload()));
    SubmissionStatus oneCall = client.status(GatewayBodies.EUID);

    List<LoggedRequest> posts =
        requests(RequestMethod.POST, UjpEndpoints.SALES_INVOICE_CURRENT_STATUS);
    assertThat(posts).hasSize(2);
    assertThat(posts.get(0).getBodyAsString()).isEqualTo(posts.get(1).getBodyAsString());
    assertThat(((JsonObject) JsonParser.parse(posts.get(0).getBodyAsString())).members().keySet())
        .containsExactly("jws");
    for (String header : List.of("X-EUJP-ID", "X-EDB", "X-SERIAL-NUMBER")) {
      assertThat(posts.get(0).getHeader(header))
          .isEqualTo(posts.get(1).getHeader(header))
          .isNotNull();
    }
    assertThat(posts.get(0).containsHeader("X-DOC-TYPE-CODE")).isFalse();
    assertThat(twoStep.code()).isEqualTo("03").isEqualTo(oneCall.code());
  }

  @Test
  void prepareSignSendOfAHistoryPostsWhatStatusHistoryPosts() {
    UjpClient client = client(true);
    PreparedRequest<List<StatusChange>> prepared =
        client.prepareStatusHistory(GatewayBodies.EUID, LocalDate.of(2026, 1, 1));

    List<StatusChange> twoStep = client.send(prepared, signer.signCompact(prepared.payload()));
    List<StatusChange> oneCall = client.statusHistory(GatewayBodies.EUID, LocalDate.of(2026, 1, 1));

    List<LoggedRequest> posts =
        requests(RequestMethod.POST, UjpEndpoints.SALES_INVOICE_STATUS_HISTORY);
    assertThat(posts).hasSize(2);
    assertThat(posts.get(0).getBodyAsString()).isEqualTo(posts.get(1).getBodyAsString());
    assertThat(posts.get(0).getHeader("X-SERIAL-NUMBER")).isEqualTo("5A:3C:0F");
    assertThat(twoStep).isNotEmpty().isEqualTo(oneCall);
  }

  @Test
  void aRequestStoredAsJsonAndRestoredIsSentAsWellAndSendIsTheOnlyPost() {
    UjpClient client = client(false);
    String stored = client.prepareStatus(GatewayBodies.EUID).toJson();
    assertThat(requests(RequestMethod.POST, UjpEndpoints.SALES_INVOICE_CURRENT_STATUS)).isEmpty();

    PreparedRequest<SubmissionStatus> restored = PreparedRequest.fromJson(stored).asStatus();
    clock.advance(Duration.ofMinutes(3));
    SubmissionStatus status = client.send(restored, signer.signCompact(restored.payload()));

    assertThat(status.euid()).isEqualTo(GatewayBodies.EUID);
    assertThat(requests(RequestMethod.POST, UjpEndpoints.SALES_INVOICE_CURRENT_STATUS)).hasSize(1);
  }

  // ---- expiry ----

  @Test
  void sendRefusesAnExpiredRequestAndNothingReachesTheGateway() {
    UjpClient client = client(false);
    PreparedRequest<SubmissionStatus> prepared = client.prepareStatus(GatewayBodies.EUID);
    String jws = signer.signCompact(prepared.payload());
    wireMock.resetRequests();

    clock.advance(Duration.ofMinutes(4));

    assertThatThrownBy(() -> client.send(prepared, jws))
        .isInstanceOfSatisfying(
            PreparedRequestExpiredException.class,
            e -> {
              assertThat(e.prepared()).isSameAs(prepared);
              assertThat(e.expiresAt()).isEqualTo(prepared.expiresAt());
              assertThat(e)
                  .hasMessageContaining(prepared.expiresAt().toString())
                  .hasMessageContaining("nothing was sent");
            });
    assertThat(wireMock.getAllServeEvents()).isEmpty();
  }

  @Test
  void sendStillWorksAtTheLastMomentBeforeTheExpiry() {
    UjpClient client = client(false);
    PreparedRequest<SubmissionStatus> prepared = client.prepareStatus(GatewayBodies.EUID);
    clock.advance(Duration.ofMinutes(4).minusMillis(1));

    assertThat(client.send(prepared, signer.signCompact(prepared.payload())).code())
        .isEqualTo("03");
  }

  @Test
  void theExpiryIsCheckedBeforeTheJwsIsLookedAt() {
    UjpClient client = client(false);
    PreparedRequest<SubmissionStatus> prepared = client.prepareStatus(GatewayBodies.EUID);
    clock.advance(Duration.ofMinutes(5));

    assertThatThrownBy(() -> client.send(prepared, "not a jws"))
        .isInstanceOf(PreparedRequestExpiredException.class);
  }

  // ---- the JWS checks ----

  @Test
  void sendRefusesAJwsWhosePayloadDiffersAndNothingIsSent() {
    UjpClient client = client(false);
    PreparedRequest<SubmissionStatus> prepared = client.prepareStatus(GatewayBodies.EUID);
    wireMock.resetRequests();
    String jws =
        signer.signCompact(
            "{\"requestTimestamp\":\"2026-01-05T12:00:00\",\"euid\":\"other\"}"
                .getBytes(StandardCharsets.UTF_8));

    assertThatThrownBy(() -> client.send(prepared, jws))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("payload differs");
    assertThat(wireMock.getAllServeEvents()).isEmpty();
  }

  @Test
  void sendRefusesAJwsWithAHeaderTheLibraryDoesNotWrite() {
    UjpClient client = client(false);
    PreparedRequest<SubmissionStatus> prepared = client.prepareStatus(GatewayBodies.EUID);
    wireMock.resetRequests();
    String payload = base64Url(prepared.payload());
    String signature = base64Url(new byte[] {1, 2, 3});

    for (String header :
        List.of(
            "{\"alg\":\"none\",\"typ\":\"JWT\"}",
            "{\"alg\":\"RS256\",\"typ\":\"JWS\"}",
            "{\"alg\":\"RS256\"}",
            "{\"typ\":\"JWT\"}",
            "{\"alg\":\"RS256\",\"typ\":\"JWT\",\"kid\":\"1\"}",
            "{\"alg\":\"RS256\",\"typ\":\"JWT\",\"jku\":\"https://elsewhere.invalid/keys\"}",
            "{\"alg\":256,\"typ\":\"JWT\"}",
            "[\"RS256\"]",
            "not json")) {
      String jws =
          base64Url(header.getBytes(StandardCharsets.UTF_8)) + "." + payload + "." + signature;
      assertThatThrownBy(() -> client.send(prepared, jws))
          .describedAs(header)
          .isInstanceOf(IllegalArgumentException.class)
          .hasMessageContaining("header");
    }
    assertThatThrownBy(() -> client.send(prepared, "!!!." + payload + "." + signature))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("header");
    assertThat(wireMock.getAllServeEvents()).isEmpty();
  }

  @Test
  void sendAcceptsTheX5cHeaderTheLibraryCanWrite() {
    UjpClient client = client(false);
    PreparedRequest<SubmissionStatus> prepared = client.prepareStatus(GatewayBodies.EUID);
    String jws =
        new JwsRs256Signer(credential.privateKey(), credential.certificateChain())
            .signCompact(prepared.payload());

    assertThat(client.send(prepared, jws).code()).isEqualTo("03");
  }

  @Test
  void sendRefusesAMalformedTokenAndNothingIsSent() {
    UjpClient client = client(false);
    PreparedRequest<SubmissionStatus> prepared = client.prepareStatus(GatewayBodies.EUID);
    wireMock.resetRequests();
    String valid = signer.signCompact(prepared.payload());
    String[] parts = valid.split("\\.");

    for (String jws :
        List.of(
            "",
            "abc",
            "a.b",
            "a.b.c.d",
            "..",
            parts[0] + "." + parts[1] + ".",
            "." + parts[1] + "." + parts[2],
            parts[0] + "." + "!!!" + "." + parts[2])) {
      assertThatThrownBy(() -> client.send(prepared, jws))
          .describedAs("'%s'", jws)
          .isInstanceOf(IllegalArgumentException.class)
          .hasMessageContaining("JWS");
    }
    assertThatThrownBy(() -> client.send(prepared, null)).isInstanceOf(NullPointerException.class);
    assertThatThrownBy(() -> client.send(null, valid)).isInstanceOf(NullPointerException.class);
    assertThat(wireMock.getAllServeEvents()).isEmpty();
  }

  // ---- the certificate overload ----

  @Test
  void sendWithACertificateRefusesAJwsSignedByAnotherKeyAndNothingIsSent() {
    UjpClient client = client(false);
    PreparedRequest<SubmissionStatus> prepared = client.prepareStatus(GatewayBodies.EUID);
    wireMock.resetRequests();
    String signedByAnother =
        new JwsRs256Signer(credential("/keystores/test-signing-key-2.p12").privateKey())
            .signCompact(prepared.payload());

    assertThatThrownBy(
            () -> client.send(prepared, signedByAnother, credential.certificateChain().getFirst()))
        .isInstanceOf(SigningException.class)
        .hasMessageContaining("does not verify");
    assertThat(wireMock.getAllServeEvents()).isEmpty();
  }

  @Test
  void sendWithACertificateAcceptsTheRightKey() {
    UjpClient client = client(false);
    PreparedRequest<SubmissionStatus> prepared = client.prepareStatus(GatewayBodies.EUID);

    SubmissionStatus status =
        client.send(
            prepared,
            signer.signCompact(prepared.payload()),
            credential.certificateChain().getFirst());

    assertThat(status.code()).isEqualTo("03");
    assertThatThrownBy(() -> client.send(prepared, "a.b.c", null))
        .isInstanceOf(NullPointerException.class);
  }

  @Test
  void thePayloadIsCheckedBeforeTheSignature() {
    UjpClient client = client(false);
    PreparedRequest<SubmissionStatus> prepared = client.prepareStatus(GatewayBodies.EUID);
    String jws = signer.signCompact("other".getBytes(StandardCharsets.UTF_8));

    assertThatThrownBy(
            () ->
                client.send(
                    prepared,
                    jws,
                    credential("/keystores/test-signing-key-2.p12").certificateChain().getFirst()))
        .isInstanceOf(IllegalArgumentException.class);
  }

  // ---- a client without a Signer ----

  @Test
  void aClientWithoutASignerPreparesAndSends() {
    UjpClient client = client(false);

    PreparedRequest<SubmissionResult> prepared =
        client.prepareSubmit(DocumentFixtures.simpleInvoice());
    SubmissionResult result = client.send(prepared, signer.signCompact(prepared.payload()));

    assertThat(result.euid()).isNotNull();
  }

  @Test
  void theOneCallFormsOfAClientWithoutASignerSayWhatToUseAndSendNothing() {
    UjpClient client = client(false);

    assertThatThrownBy(() -> client.submit(DocumentFixtures.simpleInvoice()))
        .isInstanceOf(IllegalStateException.class)
        .hasMessage(
            "no Signer configured: use prepareSubmit/prepareStatus/prepareStatusHistory and send");
    assertThatThrownBy(() -> client.status(GatewayBodies.EUID))
        .isInstanceOf(IllegalStateException.class)
        .hasMessageStartingWith("no Signer configured");
    assertThatThrownBy(() -> client.statusHistory(GatewayBodies.EUID, null))
        .isInstanceOf(IllegalStateException.class)
        .hasMessageStartingWith("no Signer configured");
    assertThat(wireMock.getAllServeEvents()).isEmpty();
  }

  @Test
  void theBuilderStillRequiresTheSerializer() {
    UjpClient.Builder builder =
        UjpClient.builder()
            .baseUrl(URI.create(wireMock.baseUrl()))
            .eujpId("e")
            .edb("d")
            .certificateSerialNumber("5A:3C:0F");

    assertThatThrownBy(builder::build)
        .isInstanceOf(IllegalStateException.class)
        .hasMessageContaining("serializer");
    assertThatThrownBy(() -> builder.clock(null)).isInstanceOf(NullPointerException.class);
  }

  // ---- the one-call forms go through send ----

  @Test
  void aSignerThatSignsSomethingElseIsCaughtByTheOneCallFormToo() {
    UjpClient client =
        builder()
            .signer(
                payload -> signer.signCompact("something else".getBytes(StandardCharsets.UTF_8)))
            .build();

    assertThatThrownBy(() -> client.status(GatewayBodies.EUID))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("payload differs");
    assertThat(requests(RequestMethod.POST, UjpEndpoints.SALES_INVOICE_CURRENT_STATUS)).isEmpty();
  }

  // ---- support ----

  private UjpClient client(boolean withSigner) {
    UjpClient.Builder builder = builder();
    if (withSigner) {
      builder.signer(signer);
    }
    return builder.build();
  }

  private UjpClient.Builder builder() {
    return UjpClient.builder()
        .baseUrl(URI.create(wireMock.baseUrl()))
        .eujpId("eujp-test-1")
        .edb("4030012345678")
        .certificateSerialNumber("5A:3C:0F")
        .serializer(serializer)
        .clock(clock)
        .throttle(
            new Throttle(
                Duration.ofSeconds(1),
                () -> throttleNanos,
                wait -> throttleNanos += wait.toNanos()));
  }

  private static void stubPost(String path, String body) {
    wireMock.stubFor(
        post(urlPathEqualTo(path))
            .willReturn(
                aResponse()
                    .withStatus(200)
                    .withHeader("Content-Type", "application/json")
                    .withBody(body)));
  }

  private static List<LoggedRequest> requests(RequestMethod method, String path) {
    return wireMock.getAllServeEvents().stream()
        .map(event -> event.getRequest())
        .filter(request -> request.getMethod().equals(method) && request.getUrl().equals(path))
        .sorted((a, b) -> a.getLoggedDate().compareTo(b.getLoggedDate()))
        .toList();
  }

  private static String text(byte[] bytes) {
    return new String(bytes, StandardCharsets.UTF_8);
  }

  private static String base64Url(byte[] bytes) {
    return Base64.getUrlEncoder().withoutPadding().encodeToString(bytes);
  }

  private static SigningCredential credential(String resource) {
    try (InputStream in = UjpClientPrepareSendTest.class.getResourceAsStream(resource)) {
      return Pkcs12KeyStores.load(in, PASSWORD);
    } catch (IOException e) {
      throw new IllegalStateException(e);
    }
  }

  private static final class MutableClock extends Clock {
    private Instant instant;

    MutableClock(Instant instant) {
      this.instant = instant;
    }

    void advance(Duration duration) {
      instant = instant.plus(duration);
    }

    @Override
    public ZoneId getZone() {
      return ZoneId.of("UTC");
    }

    @Override
    public Clock withZone(ZoneId zone) {
      return this;
    }

    @Override
    public Instant instant() {
      return instant;
    }
  }
}
