package net.simonovski.efaktura.transport;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatCode;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import java.net.URI;
import java.nio.charset.StandardCharsets;
import java.time.Clock;
import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.LocalDateTime;
import java.time.ZoneId;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.Callable;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import net.simonovski.efaktura.model.Document;
import net.simonovski.efaktura.model.DocumentKind;
import net.simonovski.efaktura.model.Header;
import net.simonovski.efaktura.model.Mode;
import net.simonovski.efaktura.model.Payment;
import net.simonovski.efaktura.model.PaymentType;
import net.simonovski.efaktura.model.RefDocumentType;
import net.simonovski.efaktura.model.Reference;
import net.simonovski.efaktura.model.VoidReason;
import net.simonovski.efaktura.serialization.Serializer;
import net.simonovski.efaktura.serialization.UjpJsonSerializer;
import net.simonovski.efaktura.testsupport.DocumentFixtures;
import org.junit.jupiter.api.Test;

/**
 * {@link RecordingUjpGateway} on a fixed clock and the shipped serializer. Nothing here signs,
 * opens a socket or sleeps, and nothing contacts a UJP host.
 */
class RecordingUjpGatewayTest {

  private static final ZoneId SKOPJE = ZoneId.of("Europe/Skopje");

  /** 12:00:00 in Skopje, which is UTC+1 in January. */
  private static final Instant START = Instant.parse("2026-01-05T11:00:00.789Z");

  private static final LocalDateTime START_LOCAL = LocalDateTime.parse("2026-01-05T12:00:00");
  private static final String FIRST_EUID = "00000000-0000-7000-8000-000000000001";
  private static final String SECOND_EUID = "00000000-0000-7000-8000-000000000002";
  private static final String UNKNOWN_EUID = "00000000-0000-7000-8000-0000000000ff";

  private final UjpJsonSerializer serializer = new UjpJsonSerializer();
  private final TestClock clock = new TestClock(START);
  private final RecordingUjpGateway gateway = new RecordingUjpGateway(serializer, clock);

  // ---- submit ----

  @Test
  void theFirstSubmissionIsIssuedTheFirstEuidAndRecorded() {
    Document document = DocumentFixtures.simpleInvoice();

    SubmissionResult result = gateway.submit(document);

    assertThat(result.euid()).isEqualTo(FIRST_EUID);
    assertThat(result.status()).isEqualTo(200);
    assertThat(result.qrLink()).isEqualTo("https://recording.invalid/qr/" + FIRST_EUID);
    assertThat(result.timestamp()).isEqualTo(START);
    assertThat(result.responseBody()).contains("\"euid\":\"" + FIRST_EUID + "\"");
    assertThat(gateway.count()).isEqualTo(1);
    assertThat(gateway.isEmpty()).isFalse();
    RecordedSubmission recorded = gateway.last().orElseThrow();
    assertThat(recorded.euid()).isEqualTo(FIRST_EUID);
    assertThat(recorded.document()).isSameAs(document);
    assertThat(gateway.submitted()).containsExactly(recorded);
  }

  @Test
  void thePayloadIsWhatTheSerializerMakesOfTheDocumentAtTheClocksSecond() {
    Document document = DocumentFixtures.simpleInvoice();

    gateway.submit(document);

    RecordedSubmission recorded = gateway.last().orElseThrow();
    assertThat(recorded.requestTimestamp()).isEqualTo(START_LOCAL);
    assertThat(recorded.payloadText())
        .isEqualTo(new String(serializer.serialize(document, START_LOCAL), StandardCharsets.UTF_8));
    assertThat(recorded.payloadText()).contains("2026-01-05T12:00:00");
  }

  @Test
  void theDefaultClockIsTheSystemClockInSkopje() {
    RecordingUjpGateway onSystemClock = new RecordingUjpGateway(serializer);
    LocalDateTime before = LocalDateTime.now(SKOPJE).withNano(0);

    onSystemClock.submit(DocumentFixtures.simpleInvoice());

    LocalDateTime after = LocalDateTime.now(SKOPJE);
    assertThat(onSystemClock.last().orElseThrow().requestTimestamp()).isBetween(before, after);
  }

  @Test
  void theIssuedEuidNamesTheDocumentInAStornoReference() {
    String euid = gateway.submit(DocumentFixtures.simpleInvoice()).euid();

    Reference reference = new Reference(RefDocumentType.ST, DocumentFixtures.DATE, euid);
    Document storno =
        DocumentFixtures.invoice()
            .header(
                Header.of("INV-2026-0002", "2", DocumentFixtures.DATE)
                    .withTurnoverDate(DocumentFixtures.DATE))
            .mode(new Mode.Storno(VoidReason.S_1, null))
            .reference(reference)
            .payment(Payment.of(PaymentType.P_12))
            .line(DocumentFixtures.consultingHour("2"))
            .build();

    assertThat(gateway.submit(storno).euid()).isEqualTo(SECOND_EUID);
  }

  @Test
  void theSameSellerAndHeaderIdIsRefusedAsADuplicate() {
    gateway.submit(DocumentFixtures.simpleInvoice());

    assertThatThrownBy(() -> gateway.submit(DocumentFixtures.simpleInvoice()))
        .isInstanceOfSatisfying(
            UjpException.class,
            e -> {
              assertThat(e).isNotInstanceOf(UjpTransportException.class);
              assertThat(e.namespace()).isEqualTo(ErrorNamespace.JSON_RECEIVER);
              assertThat(e.errorCode()).isEqualTo("E1023");
              assertThat(e.getMessage()).isEqualTo("Invoice already exists for that ID");
              assertThat(e.httpStatus()).isEqualTo(400);
              assertThat(e.known()).isPresent();
              assertThat(e.known().orElseThrow().meaning())
                  .isEqualTo("Invoice already exists for that ID");
              assertThat(ErrorStatus.fromResponseBody(e.responseBody()).orElseThrow().errorCode())
                  .isEqualTo("E1023");
            });
    assertThat(gateway.count()).isEqualTo(1);
  }

  @Test
  void aDifferentHeaderIdIsAccepted() {
    gateway.submit(DocumentFixtures.simpleInvoice());

    SubmissionResult second = gateway.submit(invoiceWithId("2"));

    assertThat(second.euid()).isEqualTo(SECOND_EUID);
    assertThat(gateway.count()).isEqualTo(2);
  }

  @Test
  void aDuplicateDoesNotConsumeAnEuid() {
    gateway.submit(DocumentFixtures.simpleInvoice());
    assertThatThrownBy(() -> gateway.submit(DocumentFixtures.simpleInvoice()))
        .isInstanceOf(UjpException.class);

    assertThat(gateway.submit(invoiceWithId("2")).euid()).isEqualTo(SECOND_EUID);
  }

  @Test
  void aRefusalOfTheSerializerRecordsNothing() {
    Serializer refusing =
        new Serializer() {
          @Override
          public byte[] serialize(Document document, LocalDateTime requestTimestamp) {
            throw new IllegalStateException("cannot be written");
          }

          @Override
          public String contentType() {
            return "application/json";
          }
        };
    RecordingUjpGateway refusingGateway = new RecordingUjpGateway(refusing, clock);

    assertThatThrownBy(() -> refusingGateway.submit(DocumentFixtures.simpleInvoice()))
        .isInstanceOf(IllegalStateException.class);
    assertThat(refusingGateway.isEmpty()).isTrue();
  }

  // ---- accepted but unreadable ----

  @Test
  void anAcceptedButUnreadableAnswerIsATransportFailureAndTheDocumentIsRecorded() {
    gateway.acceptNextButFailToRead();

    assertThatThrownBy(() -> gateway.submit(DocumentFixtures.simpleInvoice()))
        .isInstanceOfSatisfying(
            UjpTransportException.class,
            e -> {
              assertThat(e.httpStatus()).isEqualTo(200);
              assertThat(e.namespace()).isEqualTo(ErrorNamespace.JSON_RECEIVER);
              assertThat(e.getMessage())
                  .isEqualTo(
                      "UJP gateway returned a response that is not a JSON object (HTTP 200)");
            });

    assertThat(gateway.count()).isEqualTo(1);
    assertThat(gateway.status(FIRST_EUID).code()).isEqualTo(SubmissionStatus.SENT);
  }

  @Test
  void afterAnUnreadableAnswerAResubmitIsADuplicate() {
    gateway.acceptNextButFailToRead();
    assertThatThrownBy(() -> gateway.submit(DocumentFixtures.simpleInvoice()))
        .isInstanceOf(UjpTransportException.class);

    assertThatThrownBy(() -> gateway.submit(DocumentFixtures.simpleInvoice()))
        .isInstanceOfSatisfying(
            UjpException.class, e -> assertThat(e.errorCode()).isEqualTo("E1023"));
    assertThat(gateway.count()).isEqualTo(1);
  }

  @Test
  void theUnreadableModeIsOneShot() {
    gateway.acceptNextButFailToRead();
    assertThatThrownBy(() -> gateway.submit(DocumentFixtures.simpleInvoice()))
        .isInstanceOf(UjpTransportException.class);

    assertThat(gateway.submit(invoiceWithId("2")).euid()).isEqualTo(SECOND_EUID);
  }

  // ---- failWith ----

  @Test
  void failWithMakesEveryCallThrowItAndRecordsNothing() {
    String euid = gateway.submit(DocumentFixtures.simpleInvoice()).euid();
    UjpException failure =
        new UjpException(503, ErrorNamespace.EINVOICE_API, "E5000", "{}", "down", null);

    gateway.failWith(failure);

    assertThatThrownBy(() -> gateway.submit(invoiceWithId("2"))).isSameAs(failure);
    assertThatThrownBy(() -> gateway.status(euid)).isSameAs(failure);
    assertThatThrownBy(() -> gateway.statusHistory(euid, null)).isSameAs(failure);
    assertThat(gateway.count()).isEqualTo(1);
  }

  @Test
  void stopFailingRestoresTheCalls() {
    UjpException failure = new UjpException(503, "E5000", "down");
    gateway.failWith(failure);
    assertThatThrownBy(() -> gateway.submit(DocumentFixtures.simpleInvoice())).isSameAs(failure);

    gateway.stopFailing();

    assertThat(gateway.submit(DocumentFixtures.simpleInvoice()).euid()).isEqualTo(FIRST_EUID);
    assertThat(gateway.status(FIRST_EUID).code()).isEqualTo(SubmissionStatus.SENT);
    assertThat(gateway.statusHistory(FIRST_EUID, null)).hasSize(1);
  }

  // ---- status ----

  @Test
  void aFreshSubmissionIsSentAndCarriesTheDocumentsFacts() {
    Document document = DocumentFixtures.simpleInvoice();
    String euid = gateway.submit(document).euid();

    SubmissionStatus status = gateway.status(euid);

    assertThat(status.code()).isEqualTo("01");
    assertThat(status.name()).isEqualTo("Испратена (Нова)");
    assertThat(status.isKnown()).isTrue();
    assertThat(status.euid()).isEqualTo(euid);
    assertThat(status.docNumber()).isEqualTo("INV-2026-0001");
    assertThat(status.docType()).isEqualTo("100");
    assertThat(status.docTypeName()).isEqualTo(DocumentKind.INVOICE.ujpName());
    assertThat(status.docDate()).isEqualTo(DocumentFixtures.DATE);
    assertThat(status.docDeliveryDate()).isNull();
    assertThat(status.sellerTin()).isEqualTo("4030012345678");
    assertThat(status.senderTin()).isEqualTo("4030012345678");
    assertThat(status.buyerTin()).isEqualTo("4057098765432");
    assertThat(status.receiverTin()).isEqualTo("4057098765432");
    assertThat(status.netAmount()).isEqualByComparingTo("200");
    assertThat(status.vatAmount()).isEqualByComparingTo("36");
    assertThat(status.grossAmountRounded()).isEqualByComparingTo("236");
    assertThat(status.advanceAmount()).isEqualByComparingTo("0");
    assertThat(status.finalAmount()).isEqualByComparingTo("236");
    assertThat(status.comment()).isNull();
    assertThat(status.cancelComment()).isNull();
    assertThat(status.voidReason()).isNull();
    assertThat(status.rejectReason()).isNull();
    assertThat(status.correctionReason()).isNull();
    assertThat(status.responseBody()).isNull();
  }

  @Test
  void theDeliveryDateAndANaturalPersonBuyerAreCarried() {
    LocalDate delivery = LocalDate.of(2026, 9, 1);
    Document document =
        Document.builder(DocumentKind.NATURAL_PERSON_INVOICE)
            .header(DocumentFixtures.header().withDelivery(delivery, null))
            .seller(DocumentFixtures.seller())
            .buyer(DocumentFixtures.naturalPersonBuyer())
            .line(DocumentFixtures.consultingHour("1"))
            .build();
    String euid = gateway.submit(document).euid();

    SubmissionStatus status = gateway.status(euid);

    assertThat(status.docType()).isEqualTo("170");
    assertThat(status.docDeliveryDate()).isEqualTo(delivery);
    assertThat(status.buyerTin()).isNull();
    assertThat(status.receiverTin()).isNull();
    assertThat(status.sellerTin()).isEqualTo("4030012345678");
  }

  @Test
  void setStatusChangesTheCurrentStatusAndAppendsToTheHistoryAtTheClocksTime() {
    String euid = gateway.submit(DocumentFixtures.simpleInvoice()).euid();
    clock.advance(Duration.ofDays(2).plusSeconds(5));

    gateway.setStatus(euid, "04");

    SubmissionStatus status = gateway.status(euid);
    assertThat(status.code()).isEqualTo("04");
    assertThat(status.name()).isEqualTo("Автоматски прифатена");
    assertThat(gateway.statusHistory(euid, null))
        .containsExactly(
            new StatusChange(
                euid, null, null, "01", "Испратена (Нова)", START_LOCAL, null, null, null, null),
            new StatusChange(
                euid,
                "01",
                "Испратена (Нова)",
                "04",
                "Автоматски прифатена",
                LocalDateTime.parse("2026-01-07T12:00:05"),
                null,
                null,
                null,
                null));
  }

  @Test
  void everyOneOfTheTenCodesHasItsMacedonianName() {
    String euid = gateway.submit(DocumentFixtures.simpleInvoice()).euid();
    List<String> names = new ArrayList<>();

    for (String code : List.of("00", "01", "03", "04", "05", "07", "09", "10", "12", "13")) {
      gateway.setStatus(euid, code);
      names.add(gateway.status(euid).name());
    }

    assertThat(names)
        .containsExactly(
            "Нацрт",
            "Испратена (Нова)",
            "Прифатена",
            "Автоматски прифатена",
            "Одбиена",
            "Сторнирана",
            "Корегирана",
            "Евидентирана",
            "Сторно",
            "Корективна");
  }

  @Test
  void aCodeOutsideTheTenHasNoNameUnlessOneIsStated() {
    String euid = gateway.submit(DocumentFixtures.simpleInvoice()).euid();

    gateway.setStatus(euid, "99");
    assertThat(gateway.status(euid).name()).isNull();
    assertThat(gateway.status(euid).isKnown()).isFalse();

    gateway.setStatus(euid, "98", "Нов статус");
    assertThat(gateway.status(euid).code()).isEqualTo("98");
    assertThat(gateway.status(euid).name()).isEqualTo("Нов статус");
  }

  @Test
  void nothingAdvancesByItselfWhateverTheTime() {
    String euid = gateway.submit(DocumentFixtures.simpleInvoice()).euid();

    clock.advance(Duration.ofDays(365));

    assertThat(gateway.status(euid).code()).isEqualTo("01");
    assertThat(gateway.statusHistory(euid, null)).hasSize(1);
  }

  // ---- statusHistory ----

  @Test
  void theHistoryStartsWithTheNullToSentEntryOfTheSubmission() {
    String euid = gateway.submit(DocumentFixtures.simpleInvoice()).euid();

    assertThat(gateway.statusHistory(euid, null))
        .containsExactly(
            new StatusChange(
                euid, null, null, "01", "Испратена (Нова)", START_LOCAL, null, null, null, null));
  }

  @Test
  void theHistoryIsFilteredToTheDatesOnOrAfterDateFrom() {
    String euid = gateway.submit(DocumentFixtures.simpleInvoice()).euid();
    clock.advance(Duration.ofDays(2));
    gateway.setStatus(euid, "04");

    assertThat(gateway.statusHistory(euid, null)).hasSize(2);
    assertThat(gateway.statusHistory(euid, LocalDate.of(2026, 1, 5))).hasSize(2);
    assertThat(gateway.statusHistory(euid, LocalDate.of(2026, 1, 6)))
        .extracting(StatusChange::newStatusCode)
        .containsExactly("04");
    assertThat(gateway.statusHistory(euid, LocalDate.of(2026, 1, 7)))
        .extracting(StatusChange::newStatusCode)
        .containsExactly("04");
    assertThat(gateway.statusHistory(euid, LocalDate.of(2026, 1, 8))).isEmpty();
  }

  @Test
  void theHistoriesOfTwoDocumentsAreKeptApart() {
    String first = gateway.submit(DocumentFixtures.simpleInvoice()).euid();
    String second = gateway.submit(invoiceWithId("2")).euid();

    gateway.setStatus(second, "05");

    assertThat(gateway.statusHistory(first, null)).hasSize(1);
    assertThat(gateway.statusHistory(second, null)).hasSize(2);
    assertThat(gateway.status(first).code()).isEqualTo("01");
  }

  // ---- unknown EUIDs ----

  @Test
  void anUnknownEuidIsRefusedByStatusAsE1018() {
    assertThatThrownBy(() -> gateway.status(UNKNOWN_EUID))
        .isInstanceOfSatisfying(
            UjpException.class,
            e -> {
              assertThat(e.namespace()).isEqualTo(ErrorNamespace.EINVOICE_API);
              assertThat(e.errorCode()).isEqualTo("E1018");
              assertThat(e.httpStatus()).isEqualTo(404);
              assertThat(e.known()).isPresent();
              assertThat(
                      ErrorStatus.fromResponseBody(e.responseBody()).orElseThrow().errorMessage())
                  .isEqualTo("Document Status not found");
            });
  }

  @Test
  void anUnknownEuidIsRefusedByStatusHistoryAsE1019() {
    assertThatThrownBy(() -> gateway.statusHistory(UNKNOWN_EUID, null))
        .isInstanceOfSatisfying(
            UjpException.class,
            e -> {
              assertThat(e.namespace()).isEqualTo(ErrorNamespace.EINVOICE_API);
              assertThat(e.errorCode()).isEqualTo("E1019");
              assertThat(e.httpStatus()).isEqualTo(404);
              assertThat(e.known()).isPresent();
              assertThat(e.getMessage()).isEqualTo("Status History List not found.");
            });
  }

  @Test
  void scriptingAnUnknownEuidIsAnIllegalArgument() {
    assertThatThrownBy(() -> gateway.setStatus(UNKNOWN_EUID, "04"))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining(UNKNOWN_EUID);
    assertThatThrownBy(() -> gateway.setStatus(UNKNOWN_EUID, "98", "x"))
        .isInstanceOf(IllegalArgumentException.class);
  }

  @Test
  void aBlankEuidIsRefusedAsUjpClientRefusesIt() {
    assertThatThrownBy(() -> gateway.status(" ")).isInstanceOf(IllegalArgumentException.class);
    assertThatThrownBy(() -> gateway.statusHistory("", null))
        .isInstanceOf(IllegalArgumentException.class);
  }

  // ---- inspection ----

  @Test
  void clearResetsEverythingIncludingTheCounterTheUsedIdsAndTheFailure() {
    gateway.submit(DocumentFixtures.simpleInvoice());
    gateway.failWith(new UjpException(503, "E5000", "down"));
    gateway.acceptNextButFailToRead();

    gateway.clear();

    assertThat(gateway.isEmpty()).isTrue();
    assertThat(gateway.last()).isEmpty();
    assertThat(gateway.submit(DocumentFixtures.simpleInvoice()).euid()).isEqualTo(FIRST_EUID);
    assertThat(gateway.count()).isEqualTo(1);
  }

  @Test
  void clearForgetsTheStatusesToo() {
    String euid = gateway.submit(DocumentFixtures.simpleInvoice()).euid();
    gateway.clear();

    assertThatThrownBy(() -> gateway.status(euid)).isInstanceOf(UjpException.class);
  }

  @Test
  void theSubmittedListIsAnImmutableCopy() {
    gateway.submit(DocumentFixtures.simpleInvoice());
    List<RecordedSubmission> submitted = gateway.submitted();

    gateway.submit(invoiceWithId("2"));

    assertThat(submitted).hasSize(1);
    assertThatThrownBy(() -> submitted.add(submitted.getFirst()))
        .isInstanceOf(UnsupportedOperationException.class);
  }

  @Test
  void theHistoryListIsImmutable() {
    String euid = gateway.submit(DocumentFixtures.simpleInvoice()).euid();
    List<StatusChange> history = gateway.statusHistory(euid, null);

    gateway.setStatus(euid, "04");

    assertThat(history).hasSize(1);
    assertThatThrownBy(() -> history.add(history.getFirst()))
        .isInstanceOf(UnsupportedOperationException.class);
  }

  @Test
  void aRecordedPayloadCannotBeChangedThroughItsAccessor() {
    gateway.submit(DocumentFixtures.simpleInvoice());
    RecordedSubmission recorded = gateway.last().orElseThrow();
    String before = recorded.payloadText();

    recorded.payload()[0] = 0;

    assertThat(recorded.payloadText()).isEqualTo(before);
    assertThat(recorded.payload()).isNotSameAs(recorded.payload());
  }

  @Test
  void aRecordedSubmissionComparesItsPayloadByContent() {
    Document document = DocumentFixtures.simpleInvoice();
    byte[] payload = "{}".getBytes(StandardCharsets.UTF_8);

    RecordedSubmission a = new RecordedSubmission(FIRST_EUID, document, START_LOCAL, payload);
    RecordedSubmission b =
        new RecordedSubmission(FIRST_EUID, document, START_LOCAL, payload.clone());
    RecordedSubmission c =
        new RecordedSubmission(
            FIRST_EUID, document, START_LOCAL, "[]".getBytes(StandardCharsets.UTF_8));

    assertThat(a).isEqualTo(b).hasSameHashCodeAs(b).isNotEqualTo(c);
    assertThat(a.toString()).contains(FIRST_EUID).contains("2 bytes");
    payload[0] = 'x';
    assertThat(a.payloadText()).isEqualTo("{}");
  }

  // ---- the interface ----

  @Test
  void ujpClientIsAUjpGatewayAndSoIsTheDouble() {
    UjpGateway real =
        UjpClient.builder()
            .baseUrl(URI.create("http://localhost:9"))
            .eujpId("eujp-test-1")
            .edb("4030012345678")
            .certificateSerialNumber("5A:3C:0F")
            .serializer(serializer)
            .signer(payload -> "signed")
            .build();
    UjpGateway recording = gateway;

    assertThat(real).isInstanceOf(UjpClient.class);
    assertThat(recording.submit(DocumentFixtures.simpleInvoice()).euid()).isEqualTo(FIRST_EUID);
  }

  // ---- null arguments ----

  @Test
  void nullArgumentsAreRefused() {
    assertThatThrownBy(() -> new RecordingUjpGateway(null))
        .isInstanceOf(NullPointerException.class)
        .hasMessageContaining("serializer");
    assertThatThrownBy(() -> new RecordingUjpGateway(null, clock))
        .isInstanceOf(NullPointerException.class);
    assertThatThrownBy(() -> new RecordingUjpGateway(serializer, null))
        .isInstanceOf(NullPointerException.class)
        .hasMessageContaining("clock");
    assertThatThrownBy(() -> gateway.submit(null))
        .isInstanceOf(NullPointerException.class)
        .hasMessageContaining("document");
    assertThatThrownBy(() -> gateway.status(null)).isInstanceOf(NullPointerException.class);
    assertThatThrownBy(() -> gateway.statusHistory(null, null))
        .isInstanceOf(NullPointerException.class);
    assertThatThrownBy(() -> gateway.failWith(null)).isInstanceOf(NullPointerException.class);
    assertThatThrownBy(() -> gateway.setStatus(null, "04"))
        .isInstanceOf(NullPointerException.class);
    assertThatThrownBy(() -> gateway.setStatus(FIRST_EUID, null))
        .isInstanceOf(NullPointerException.class);
  }

  // ---- concurrency ----

  @Test
  void concurrentSubmissionsAreAllRecordedWithDistinctEuids() throws Exception {
    int threads = 8;
    int perThread = 25;
    ExecutorService pool = Executors.newFixedThreadPool(threads);
    try {
      List<Future<List<String>>> futures = new ArrayList<>();
      for (int t = 0; t < threads; t++) {
        int thread = t;
        Callable<List<String>> work =
            () -> {
              List<String> euids = new ArrayList<>();
              for (int i = 0; i < perThread; i++) {
                euids.add(gateway.submit(invoiceWithId(thread + "-" + i)).euid());
              }
              return euids;
            };
        futures.add(pool.submit(work));
      }
      List<String> all = new ArrayList<>();
      for (Future<List<String>> future : futures) {
        all.addAll(future.get());
      }
      assertThat(all).doesNotHaveDuplicates().hasSize(threads * perThread);
      assertThat(gateway.count()).isEqualTo(threads * perThread);
    } finally {
      pool.shutdownNow();
    }
    assertThatCode(() -> gateway.status(FIRST_EUID)).doesNotThrowAnyException();
  }

  // ---- support ----

  private static Document invoiceWithId(String id) {
    return DocumentFixtures.invoice()
        .header(
            Header.of("INV-" + id, id, DocumentFixtures.DATE)
                .withTurnoverDate(DocumentFixtures.DATE))
        .payment(Payment.of(PaymentType.P_12))
        .line(DocumentFixtures.consultingHour("2"))
        .build();
  }

  /** A clock a test moves by hand, so the times of successive status changes differ. */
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
