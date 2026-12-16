package net.simonovski.efaktura.transport;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.time.Clock;
import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.LocalDateTime;
import java.time.ZoneId;
import java.util.List;
import net.simonovski.efaktura.model.Document;
import net.simonovski.efaktura.model.Header;
import net.simonovski.efaktura.model.Payment;
import net.simonovski.efaktura.model.PaymentType;
import net.simonovski.efaktura.serialization.UjpJsonSerializer;
import net.simonovski.efaktura.signing.JwsRs256Signer;
import net.simonovski.efaktura.signing.Pkcs12KeyStores;
import net.simonovski.efaktura.signing.Signer;
import net.simonovski.efaktura.signing.SigningCredential;
import net.simonovski.efaktura.signing.SigningException;
import net.simonovski.efaktura.testsupport.DocumentFixtures;
import org.junit.jupiter.api.Test;

/**
 * {@link RecordingUjpGateway}'s prepare and send: the same payloads as {@link UjpClient}, the same
 * checks before anything is recorded, and the same behavior after them as the one-call forms.
 * Nothing here contacts a host.
 */
class RecordingUjpGatewayPrepareSendTest {

  private static final ZoneId SKOPJE = ZoneId.of("Europe/Skopje");
  private static final Instant START = Instant.parse("2026-01-05T11:00:00.789Z");
  private static final LocalDateTime START_LOCAL = LocalDateTime.parse("2026-01-05T12:00:00");
  private static final String FIRST_EUID = "00000000-0000-7000-8000-000000000001";
  private static final String UNKNOWN_EUID = "00000000-0000-7000-8000-0000000000ff";

  private final UjpJsonSerializer serializer = new UjpJsonSerializer();
  private final TestClock clock = new TestClock(START);
  private final RecordingUjpGateway gateway = new RecordingUjpGateway(serializer, clock);
  private final SigningCredential credential = credential("/keystores/test-signing-key.p12");
  private final Signer signer = new JwsRs256Signer(credential.privateKey());

  // ---- submit ----

  @Test
  void aPreparedSubmissionIsRecordedWhenItIsSent() {
    Document document = DocumentFixtures.simpleInvoice();

    PreparedRequest<SubmissionResult> prepared = gateway.prepareSubmit(document);
    assertThat(gateway.isEmpty()).isTrue();
    SubmissionResult result = gateway.send(prepared, signer.signCompact(prepared.payload()));

    assertThat(prepared.payload()).isEqualTo(serializer.serialize(document, START_LOCAL));
    assertThat(prepared.docTypeCode()).isEqualTo("100");
    assertThat(prepared.requestTimestamp()).isEqualTo(START_LOCAL);
    assertThat(prepared.preparedAt()).isEqualTo(START);
    assertThat(result.euid()).isEqualTo(FIRST_EUID);
    RecordedSubmission recorded = gateway.last().orElseThrow();
    assertThat(recorded.document()).isSameAs(document);
    assertThat(recorded.payload()).isEqualTo(prepared.payload());
    assertThat(recorded.requestTimestamp()).isEqualTo(START_LOCAL);
    assertThat(gateway.count()).isEqualTo(1);
  }

  @Test
  void theTwoStepFormRecordsWhatTheOneCallFormRecords() {
    RecordingUjpGateway oneCall = new RecordingUjpGateway(serializer, new TestClock(START));
    Document document = DocumentFixtures.simpleInvoice();

    oneCall.submit(document);
    PreparedRequest<SubmissionResult> prepared = gateway.prepareSubmit(document);
    gateway.send(prepared, signer.signCompact(prepared.payload()));

    assertThat(gateway.last().orElseThrow()).isEqualTo(oneCall.last().orElseThrow());
  }

  @Test
  void aRequestRestoredFromJsonIsFoundAgainByItsPayload() {
    PreparedRequest<SubmissionResult> prepared =
        gateway.prepareSubmit(DocumentFixtures.simpleInvoice());
    PreparedRequest<SubmissionResult> restored =
        PreparedRequest.fromJson(prepared.toJson()).asSubmit();

    gateway.send(restored, signer.signCompact(restored.payload()));

    assertThat(gateway.count()).isEqualTo(1);
  }

  @Test
  void aRepeatedHeaderIdIsRefusedAsE1023AtSend() {
    Document document = DocumentFixtures.simpleInvoice();
    PreparedRequest<SubmissionResult> first = gateway.prepareSubmit(document);
    PreparedRequest<SubmissionResult> second = gateway.prepareSubmit(document);
    gateway.send(first, signer.signCompact(first.payload()));

    assertThatThrownBy(() -> gateway.send(second, signer.signCompact(second.payload())))
        .isInstanceOfSatisfying(
            UjpException.class,
            e -> {
              assertThat(e.errorCode()).isEqualTo("E1023");
              assertThat(e.namespace()).isEqualTo(ErrorNamespace.JSON_RECEIVER);
            });
    assertThat(gateway.count()).isEqualTo(1);
  }

  @Test
  void acceptedButUnreadableAppliesToASend() {
    PreparedRequest<SubmissionResult> prepared =
        gateway.prepareSubmit(DocumentFixtures.simpleInvoice());
    gateway.acceptNextButFailToRead();

    assertThatThrownBy(() -> gateway.send(prepared, signer.signCompact(prepared.payload())))
        .isInstanceOf(UjpTransportException.class);
    assertThat(gateway.count()).isEqualTo(1);
  }

  @Test
  void aFailureSetAfterPreparingRefusesTheSendAndRecordsNothing() {
    PreparedRequest<SubmissionResult> prepared =
        gateway.prepareSubmit(DocumentFixtures.simpleInvoice());
    UjpException failure =
        new UjpException(503, ErrorNamespace.JSON_RECEIVER, null, "down", "down", null);
    gateway.failWith(failure);

    assertThatThrownBy(() -> gateway.send(prepared, signer.signCompact(prepared.payload())))
        .isSameAs(failure);
    assertThatThrownBy(() -> gateway.prepareSubmit(DocumentFixtures.simpleInvoice()))
        .isSameAs(failure);
    assertThatThrownBy(() -> gateway.prepareStatus(FIRST_EUID)).isSameAs(failure);
    assertThat(gateway.isEmpty()).isTrue();

    gateway.stopFailing();
    gateway.send(prepared, signer.signCompact(prepared.payload()));
    assertThat(gateway.count()).isEqualTo(1);
  }

  @Test
  void aSubmissionThisDoubleDidNotPrepareIsRefused() {
    RecordingUjpGateway other = new RecordingUjpGateway(serializer, new TestClock(START));
    PreparedRequest<SubmissionResult> foreign =
        other.prepareSubmit(DocumentFixtures.simpleInvoice());
    PreparedRequest<SubmissionResult> own = gateway.prepareSubmit(DocumentFixtures.simpleInvoice());
    gateway.clear();

    assertThatThrownBy(() -> gateway.send(foreign, signer.signCompact(foreign.payload())))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("not prepared by this");
    assertThatThrownBy(() -> gateway.send(own, signer.signCompact(own.payload())))
        .isInstanceOf(IllegalArgumentException.class);
    assertThat(gateway.isEmpty()).isTrue();
  }

  // ---- expiry and the JWS checks ----

  @Test
  void anExpiredRequestIsRefusedOnTheDoublesClockAndNothingIsRecorded() {
    PreparedRequest<SubmissionResult> prepared =
        gateway.prepareSubmit(DocumentFixtures.simpleInvoice());
    String jws = signer.signCompact(prepared.payload());

    clock.advance(Duration.ofMinutes(4).minusMillis(1));
    assertThat(prepared.isExpired(clock.instant())).isFalse();
    clock.advance(Duration.ofMillis(1));

    assertThatThrownBy(() -> gateway.send(prepared, jws))
        .isInstanceOfSatisfying(
            PreparedRequestExpiredException.class,
            e -> assertThat(e.prepared()).isSameAs(prepared));
    assertThat(gateway.isEmpty()).isTrue();
  }

  @Test
  void aPayloadThatDiffersAHeaderThatIsWrongAndAMalformedTokenAreRefused() {
    PreparedRequest<SubmissionResult> prepared =
        gateway.prepareSubmit(DocumentFixtures.simpleInvoice());
    String other = signer.signCompact("something else".getBytes(StandardCharsets.UTF_8));
    String valid = signer.signCompact(prepared.payload());
    String[] parts = valid.split("\\.");
    String wrongHeader =
        java.util.Base64.getUrlEncoder()
                .withoutPadding()
                .encodeToString(
                    "{\"alg\":\"HS256\",\"typ\":\"JWT\"}".getBytes(StandardCharsets.UTF_8))
            + "."
            + parts[1]
            + "."
            + parts[2];

    assertThatThrownBy(() -> gateway.send(prepared, other))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("payload differs");
    assertThatThrownBy(() -> gateway.send(prepared, wrongHeader))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("header");
    assertThatThrownBy(() -> gateway.send(prepared, "a.b"))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("malformed");
    assertThat(gateway.isEmpty()).isTrue();
  }

  @Test
  void noSignatureIsVerifiedUnlessACertificateIsGiven() {
    SigningCredential other = credential("/keystores/test-signing-key-2.p12");
    PreparedRequest<SubmissionResult> unchecked =
        gateway.prepareSubmit(DocumentFixtures.simpleInvoice());
    Document second =
        DocumentFixtures.invoice()
            .header(
                Header.of("INV-2", "2", DocumentFixtures.DATE)
                    .withTurnoverDate(DocumentFixtures.DATE))
            .payment(Payment.of(PaymentType.P_12))
            .line(DocumentFixtures.consultingHour("2"))
            .build();

    gateway.send(
        unchecked, new JwsRs256Signer(other.privateKey()).signCompact(unchecked.payload()));
    PreparedRequest<SubmissionResult> checked = gateway.prepareSubmit(second);

    assertThat(gateway.count()).isEqualTo(1);
    assertThatThrownBy(
            () ->
                gateway.send(
                    checked,
                    new JwsRs256Signer(other.privateKey()).signCompact(checked.payload()),
                    credential.certificateChain().getFirst()))
        .isInstanceOf(SigningException.class);
    assertThat(gateway.count()).isEqualTo(1);
    gateway.send(
        checked, signer.signCompact(checked.payload()), credential.certificateChain().getFirst());
    assertThat(gateway.count()).isEqualTo(2);
    assertThatThrownBy(() -> gateway.send(checked, "a.b.c", null))
        .isInstanceOf(NullPointerException.class);
  }

  // ---- status and history ----

  @Test
  void aPreparedStatusIsAnsweredFromWhatWasRecorded() {
    SubmissionResult receipt = gateway.submit(DocumentFixtures.simpleInvoice());
    gateway.setStatus(receipt.euid(), SubmissionStatus.ACCEPTED);

    PreparedRequest<SubmissionStatus> prepared = gateway.prepareStatus(receipt.euid());
    SubmissionStatus status = gateway.send(prepared, signer.signCompact(prepared.payload()));

    assertThat(new String(prepared.payload(), StandardCharsets.UTF_8))
        .isEqualTo(
            "{\"requestTimestamp\":\"2026-01-05T12:00:00\",\"euid\":\"" + FIRST_EUID + "\"}");
    assertThat(status.code()).isEqualTo(SubmissionStatus.ACCEPTED);
    assertThat(status).isEqualTo(gateway.status(receipt.euid()));
  }

  @Test
  void aPreparedHistoryIsFilteredByItsDateFrom() {
    SubmissionResult receipt = gateway.submit(DocumentFixtures.simpleInvoice());
    clock.advance(Duration.ofDays(2));
    gateway.setStatus(receipt.euid(), SubmissionStatus.ACCEPTED);
    LocalDate laterDay = LocalDate.of(2026, 1, 6);

    PreparedRequest<List<StatusChange>> all = gateway.prepareStatusHistory(receipt.euid(), null);
    PreparedRequest<List<StatusChange>> since =
        gateway.prepareStatusHistory(receipt.euid(), laterDay);
    List<StatusChange> everything = gateway.send(all, signer.signCompact(all.payload()));
    List<StatusChange> filtered = gateway.send(since, signer.signCompact(since.payload()));

    assertThat(new String(since.payload(), StandardCharsets.UTF_8))
        .contains("\"dateFrom\":\"2026-01-06\"");
    assertThat(new String(all.payload(), StandardCharsets.UTF_8)).doesNotContain("dateFrom");
    assertThat(everything).hasSize(2).isEqualTo(gateway.statusHistory(receipt.euid(), null));
    assertThat(filtered).hasSize(1).isEqualTo(gateway.statusHistory(receipt.euid(), laterDay));
  }

  @Test
  void anUnknownEuidIsRefusedWithTheCataloguesCodesAtSend() {
    PreparedRequest<SubmissionStatus> status = gateway.prepareStatus(UNKNOWN_EUID);
    PreparedRequest<List<StatusChange>> history = gateway.prepareStatusHistory(UNKNOWN_EUID, null);

    assertThatThrownBy(() -> gateway.send(status, signer.signCompact(status.payload())))
        .isInstanceOfSatisfying(
            UjpException.class, e -> assertThat(e.errorCode()).isEqualTo("E1018"));
    assertThatThrownBy(() -> gateway.send(history, signer.signCompact(history.payload())))
        .isInstanceOfSatisfying(
            UjpException.class, e -> assertThat(e.errorCode()).isEqualTo("E1019"));
  }

  @Test
  void aBlankEuidIsRefusedAtPrepare() {
    assertThatThrownBy(() -> gateway.prepareStatus(" "))
        .isInstanceOf(IllegalArgumentException.class);
    assertThatThrownBy(() -> gateway.prepareStatusHistory(null, null))
        .isInstanceOf(NullPointerException.class);
    assertThatThrownBy(() -> gateway.prepareSubmit(null)).isInstanceOf(NullPointerException.class);
    assertThatThrownBy(() -> gateway.send(null, "a.b.c")).isInstanceOf(NullPointerException.class);
  }

  @Test
  void aStatusPayloadThatIsNotJsonIsRefusedAtSend() {
    PreparedRequest<SubmissionStatus> bogus =
        new PreparedRequest<>(
            PreparedRequest.Kind.STATUS,
            "not json".getBytes(StandardCharsets.UTF_8),
            START_LOCAL,
            null,
            START);

    assertThatThrownBy(() -> gateway.send(bogus, signer.signCompact(bogus.payload())))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("not a status request");
  }

  // ---- support ----

  private static SigningCredential credential(String resource) {
    try (InputStream in = RecordingUjpGatewayPrepareSendTest.class.getResourceAsStream(resource)) {
      return Pkcs12KeyStores.load(in, "changeit".toCharArray());
    } catch (IOException e) {
      throw new IllegalStateException(e);
    }
  }

  private static final class TestClock extends Clock {
    private Instant instant;

    TestClock(Instant instant) {
      this.instant = instant;
    }

    void advance(Duration duration) {
      instant = instant.plus(duration);
    }

    @Override
    public ZoneId getZone() {
      return SKOPJE;
    }

    @Override
    public Clock withZone(ZoneId zone) {
      return Clock.fixed(instant, zone);
    }

    @Override
    public Instant instant() {
      return instant;
    }
  }
}
