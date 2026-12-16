package net.simonovski.efaktura.transport;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import java.nio.charset.StandardCharsets;
import java.time.Clock;
import java.time.Instant;
import java.time.LocalDate;
import java.time.LocalDateTime;
import java.time.ZoneId;
import java.util.Base64;
import java.util.LinkedHashMap;
import java.util.Map;
import net.simonovski.efaktura.internal.json.JsonObject;
import net.simonovski.efaktura.internal.json.JsonParser;
import net.simonovski.efaktura.internal.json.JsonString;
import net.simonovski.efaktura.internal.json.JsonValue;
import net.simonovski.efaktura.internal.json.JsonWriter;
import net.simonovski.efaktura.model.Document;
import net.simonovski.efaktura.serialization.DocumentSummary;
import net.simonovski.efaktura.serialization.Serializer;
import net.simonovski.efaktura.serialization.UjpJsonSerializer;
import net.simonovski.efaktura.testsupport.DocumentFixtures;
import org.junit.jupiter.api.Test;

/**
 * {@link PreparedRequest#describe}: what a signer shows a person is read from the payload's own
 * bytes, and a request whose fields and payload disagree is refused. Nothing here contacts a host.
 */
class PreparedRequestDescribeTest {

  private static final Instant PREPARED_AT = Instant.parse("2026-01-05T11:00:00.789Z");
  private static final LocalDateTime TIMESTAMP = LocalDateTime.parse("2026-01-05T12:00:00");
  private static final String EUID = "00000000-0000-7000-8000-000000000001";

  private final UjpJsonSerializer serializer = new UjpJsonSerializer();
  private final RecordingUjpGateway gateway =
      new RecordingUjpGateway(serializer, Clock.fixed(PREPARED_AT, ZoneId.of("Europe/Skopje")));

  private static PreparedRequest<?> raw(
      PreparedRequest.Kind kind, String payload, LocalDateTime timestamp, String docTypeCode) {
    return new PreparedRequest<>(
        kind, payload.getBytes(StandardCharsets.UTF_8), timestamp, docTypeCode, PREPARED_AT);
  }

  private static String statusPayload(String members) {
    return "{\"requestTimestamp\":\"2026-01-05T12:00:00\"" + members + "}";
  }

  // ---- submit ----

  @Test
  void aPreparedSubmissionIsDescribedFromItsPayload() {
    Document document = DocumentFixtures.simpleInvoice();
    PreparedRequest<SubmissionResult> prepared = gateway.prepareSubmit(document);

    PreparedSummary summary = prepared.describe(serializer);

    assertThat(summary.kind()).isEqualTo(PreparedRequest.Kind.SUBMIT);
    assertThat(summary.requestTimestamp()).isEqualTo(TIMESTAMP);
    assertThat(summary.euid()).isNull();
    assertThat(summary.dateFrom()).isNull();
    DocumentSummary described = summary.document();
    assertThat(described.docType()).isEqualTo("100");
    assertThat(described.docNumber()).isEqualTo(document.header().number());
    assertThat(described.sellerTin()).isEqualTo(document.seller().tin());
    assertThat(described.buyerName()).isEqualTo(document.buyer().name());
    assertThat(described.buyerTin()).isEqualTo(document.buyer().tin());
    assertThat(described.grossAmount()).isEqualByComparingTo(document.totals().gross());
    assertThat(described.finalAmount()).isEqualByComparingTo(document.totals().finalAmount());
    assertThat(described.currency()).isEqualTo("MKD");
    assertThat(described.requestTimestamp()).isEqualTo(TIMESTAMP);
  }

  @Test
  void theSerializerIsRequiredForASubmissionAndChecked() {
    PreparedRequest<SubmissionResult> prepared =
        gateway.prepareSubmit(DocumentFixtures.simpleInvoice());

    assertThatThrownBy(() -> prepared.describe(null)).isInstanceOf(NullPointerException.class);
    assertThatThrownBy(() -> prepared.describe(writeOnly()))
        .isInstanceOf(UnsupportedOperationException.class);
  }

  @Test
  void aSubmissionWhoseDocTypeDiffersFromTheRequestsCodeIsRefused() {
    PreparedRequest<SubmissionResult> prepared =
        gateway.prepareSubmit(DocumentFixtures.simpleInvoice());
    PreparedRequest<?> mislabelled =
        new PreparedRequest<>(
            PreparedRequest.Kind.SUBMIT, prepared.payload(), TIMESTAMP, "110", PREPARED_AT);

    assertThatThrownBy(() -> mislabelled.describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("100")
        .hasMessageContaining("110");
  }

  @Test
  void aSubmissionWhoseTimestampDiffersFromTheRequestsIsRefused() {
    PreparedRequest<SubmissionResult> prepared =
        gateway.prepareSubmit(DocumentFixtures.simpleInvoice());
    PreparedRequest<?> later =
        new PreparedRequest<>(
            PreparedRequest.Kind.SUBMIT,
            prepared.payload(),
            TIMESTAMP.plusMinutes(1),
            "100",
            PREPARED_AT);

    assertThatThrownBy(() -> later.describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("requestTimestamp");
  }

  @Test
  void aSubmissionPayloadThatIsNotADocumentIsRefused() {
    PreparedRequest<?> request =
        raw(
            PreparedRequest.Kind.SUBMIT,
            statusPayload(",\"euid\":\"" + EUID + "\""),
            TIMESTAMP,
            "100");

    assertThatThrownBy(() -> request.describe(serializer))
        .isInstanceOf(IllegalArgumentException.class);
  }

  @Test
  void aPayloadTamperedWithAfterRestoringIsDescribedAsItNowReadsOrRefused() {
    PreparedRequest<SubmissionResult> prepared =
        gateway.prepareSubmit(DocumentFixtures.simpleInvoice());
    String original = new String(prepared.payload(), StandardCharsets.UTF_8);

    // The amount is changed: describe shows the changed amount, which is the point of reading the
    // bytes.
    PreparedRequest<?> dearer =
        restoredWith(
            prepared,
            original.replace("\"docGrossAmount\":236,", "\"docGrossAmount\":23600,"),
            null);
    assertThat(original).contains("\"docGrossAmount\":236,");
    assertThat(dearer.describe(serializer).document().grossAmount()).isEqualByComparingTo("23600");

    // The kind of document is changed: the code the gateway routes on no longer matches.
    PreparedRequest<?> otherKind =
        restoredWith(
            prepared, original.replace("\"docType\":\"100\"", "\"docType\":\"110\""), null);
    assertThatThrownBy(() -> otherKind.describe(serializer))
        .isInstanceOf(IllegalArgumentException.class);

    // The timestamp in the payload is changed, the stored one is not.
    PreparedRequest<?> reTimed =
        restoredWith(
            prepared, original.replace("2026-01-05T12:00:00", "2026-01-05T12:03:00"), null);
    assertThatThrownBy(() -> reTimed.describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("requestTimestamp");

    // The stored timestamp is changed, the payload's is not.
    PreparedRequest<?> reStamped = restoredWith(prepared, original, "2026-01-05T12:03:00");
    assertThatThrownBy(() -> reStamped.describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("requestTimestamp");
  }

  // ---- status ----

  @Test
  void aStatusRequestIsDescribedFromItsPayload() {
    PreparedRequest<SubmissionStatus> prepared = gateway.prepareStatus(EUID);

    PreparedSummary summary = prepared.describe(serializer);

    assertThat(summary)
        .isEqualTo(new PreparedSummary(PreparedRequest.Kind.STATUS, TIMESTAMP, null, EUID, null));
  }

  @Test
  void aStatusRequestIsDescribedWithoutAUsableSerializer() {
    PreparedRequest<SubmissionStatus> prepared = gateway.prepareStatus(EUID);

    assertThat(prepared.describe(writeOnly()).euid()).isEqualTo(EUID);
    assertThatThrownBy(() -> prepared.describe(null)).isInstanceOf(NullPointerException.class);
  }

  @Test
  void aStatusHistoryIsDescribedWithAndWithoutADateFrom() {
    PreparedSummary from =
        gateway.prepareStatusHistory(EUID, LocalDate.of(2026, 1, 1)).describe(serializer);
    PreparedSummary whole = gateway.prepareStatusHistory(EUID, null).describe(serializer);

    assertThat(from)
        .isEqualTo(
            new PreparedSummary(
                PreparedRequest.Kind.STATUS_HISTORY,
                TIMESTAMP,
                null,
                EUID,
                LocalDate.of(2026, 1, 1)));
    assertThat(whole)
        .isEqualTo(
            new PreparedSummary(PreparedRequest.Kind.STATUS_HISTORY, TIMESTAMP, null, EUID, null));
  }

  @Test
  void aStatusPayloadWithAMemberItDoesNotWriteIsRefused() {
    PreparedRequest<?> extra =
        raw(
            PreparedRequest.Kind.STATUS,
            statusPayload(",\"euid\":\"" + EUID + "\",\"document\":{}"),
            TIMESTAMP,
            null);

    assertThatThrownBy(() -> extra.describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("'document'");
  }

  @Test
  void aStatusHistoryPayloadWithAnExtraMemberIsRefused() {
    PreparedRequest<?> extra =
        raw(
            PreparedRequest.Kind.STATUS_HISTORY,
            statusPayload(",\"euid\":\"" + EUID + "\",\"dateTo\":\"2026-02-01\""),
            TIMESTAMP,
            null);

    assertThatThrownBy(() -> extra.describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("'dateTo'");
  }

  @Test
  void aDateFromOnAPlainStatusIsRefused() {
    PreparedRequest<?> request =
        raw(
            PreparedRequest.Kind.STATUS,
            statusPayload(",\"euid\":\"" + EUID + "\",\"dateFrom\":\"2026-01-01\""),
            TIMESTAMP,
            null);

    assertThatThrownBy(() -> request.describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("'dateFrom'");
  }

  @Test
  void aStatusPayloadWithoutAnEuidIsRefused() {
    PreparedRequest<?> request =
        raw(PreparedRequest.Kind.STATUS, statusPayload(""), TIMESTAMP, null);

    assertThatThrownBy(() -> request.describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("'euid'");
  }

  @Test
  void aBlankOrNonStringEuidIsRefused() {
    assertThatThrownBy(
            () ->
                raw(PreparedRequest.Kind.STATUS, statusPayload(",\"euid\":\" \""), TIMESTAMP, null)
                    .describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("'euid'");
    assertThatThrownBy(
            () ->
                raw(PreparedRequest.Kind.STATUS, statusPayload(",\"euid\":5"), TIMESTAMP, null)
                    .describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("'euid'");
    assertThatThrownBy(
            () ->
                raw(PreparedRequest.Kind.STATUS, statusPayload(",\"euid\":null"), TIMESTAMP, null)
                    .describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("'euid'");
  }

  @Test
  void aStatusPayloadWithABadOrMissingTimestampIsRefused() {
    assertThatThrownBy(
            () ->
                raw(PreparedRequest.Kind.STATUS, "{\"euid\":\"" + EUID + "\"}", TIMESTAMP, null)
                    .describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("'requestTimestamp'");
    assertThatThrownBy(
            () ->
                raw(
                        PreparedRequest.Kind.STATUS,
                        "{\"requestTimestamp\":\"noon\",\"euid\":\"" + EUID + "\"}",
                        TIMESTAMP,
                        null)
                    .describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("noon");
  }

  @Test
  void aBadDateFromIsRefused() {
    PreparedRequest<?> request =
        raw(
            PreparedRequest.Kind.STATUS_HISTORY,
            statusPayload(",\"euid\":\"" + EUID + "\",\"dateFrom\":\"01.01.2026\""),
            TIMESTAMP,
            null);

    assertThatThrownBy(() -> request.describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("01.01.2026");
  }

  @Test
  void aStatusPayloadWhoseTimestampDiffersFromTheRequestsIsRefused() {
    PreparedRequest<?> request =
        raw(
            PreparedRequest.Kind.STATUS,
            statusPayload(",\"euid\":\"" + EUID + "\""),
            TIMESTAMP.plusSeconds(30),
            null);

    assertThatThrownBy(() -> request.describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("requestTimestamp");
  }

  @Test
  void aStatusPayloadThatIsNotAJsonObjectIsRefused() {
    assertThatThrownBy(
            () -> raw(PreparedRequest.Kind.STATUS, "[]", TIMESTAMP, null).describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("not a JSON object");
    assertThatThrownBy(
            () ->
                raw(PreparedRequest.Kind.STATUS, "nonsense", TIMESTAMP, null).describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("not JSON");
    assertThatThrownBy(
            () ->
                new PreparedRequest<>(
                        PreparedRequest.Kind.STATUS,
                        new byte[] {(byte) 0xff},
                        TIMESTAMP,
                        null,
                        PREPARED_AT)
                    .describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("UTF-8");
    assertThatThrownBy(
            () ->
                new PreparedRequest<>(
                        PreparedRequest.Kind.STATUS,
                        "[".repeat(200_000).getBytes(StandardCharsets.UTF_8),
                        TIMESTAMP,
                        null,
                        PREPARED_AT)
                    .describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessage("The status payload is nested too deeply to read");
  }

  @Test
  void aRepeatedMemberInAStatusPayloadIsRefused() {
    PreparedRequest<?> request =
        raw(
            PreparedRequest.Kind.STATUS,
            statusPayload(",\"euid\":\"" + EUID + "\",\"euid\":\"other\""),
            TIMESTAMP,
            null);

    assertThatThrownBy(() -> request.describe(serializer))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("euid");
  }

  @Test
  void aStatusPayloadTamperedWithAfterRestoringIsRefused() {
    PreparedRequest<SubmissionStatus> prepared = gateway.prepareStatus(EUID);
    String original = new String(prepared.payload(), StandardCharsets.UTF_8);

    PreparedRequest<?> extra =
        restoredWith(prepared, original.replace("}", ",\"dateFrom\":\"2026-01-01\"}"), null);
    assertThatThrownBy(() -> extra.describe(serializer))
        .isInstanceOf(IllegalArgumentException.class);

    PreparedRequest<?> other =
        restoredWith(
            prepared, original.replace(EUID, "00000000-0000-7000-8000-0000000000ff"), null);
    assertThat(other.describe(serializer).euid()).isEqualTo("00000000-0000-7000-8000-0000000000ff");
  }

  @Test
  void aPreparedSummaryHoldsTogetherOnlyForItsKind() {
    DocumentSummary document =
        new DocumentSummary("100", null, null, null, null, null, null, null, null, TIMESTAMP);

    assertThatThrownBy(
            () -> new PreparedSummary(PreparedRequest.Kind.SUBMIT, TIMESTAMP, null, null, null))
        .isInstanceOf(IllegalArgumentException.class);
    assertThatThrownBy(
            () -> new PreparedSummary(PreparedRequest.Kind.SUBMIT, TIMESTAMP, document, EUID, null))
        .isInstanceOf(IllegalArgumentException.class);
    assertThatThrownBy(
            () -> new PreparedSummary(PreparedRequest.Kind.STATUS, TIMESTAMP, document, EUID, null))
        .isInstanceOf(IllegalArgumentException.class);
    assertThatThrownBy(
            () -> new PreparedSummary(PreparedRequest.Kind.STATUS, TIMESTAMP, null, null, null))
        .isInstanceOf(IllegalArgumentException.class);
    assertThatThrownBy(
            () ->
                new PreparedSummary(
                    PreparedRequest.Kind.STATUS, TIMESTAMP, null, EUID, LocalDate.EPOCH))
        .isInstanceOf(IllegalArgumentException.class);
    assertThatThrownBy(() -> new PreparedSummary(null, TIMESTAMP, null, EUID, null))
        .isInstanceOf(NullPointerException.class);
    assertThatThrownBy(
            () -> new PreparedSummary(PreparedRequest.Kind.STATUS, null, null, EUID, null))
        .isInstanceOf(NullPointerException.class);
  }

  /**
   * The request through {@code toJson} and {@code fromJson}, with its payload replaced by {@code
   * payload} and, when given, its stored timestamp by {@code storedTimestamp}: a stored request
   * edited between the two steps.
   */
  private static PreparedRequest<?> restoredWith(
      PreparedRequest<?> prepared, String payload, String storedTimestamp) {
    JsonObject stored = (JsonObject) JsonParser.parse(prepared.toJson());
    Map<String, JsonValue> members = new LinkedHashMap<>(stored.members());
    members.put(
        "payload",
        new JsonString(
            Base64.getEncoder().encodeToString(payload.getBytes(StandardCharsets.UTF_8))));
    if (storedTimestamp != null) {
      members.put("requestTimestamp", new JsonString(storedTimestamp));
    }
    return PreparedRequest.fromJson(JsonWriter.write(new JsonObject(members)));
  }

  private static Serializer writeOnly() {
    return new Serializer() {
      @Override
      public byte[] serialize(Document document, LocalDateTime requestTimestamp) {
        return new byte[0];
      }

      @Override
      public String contentType() {
        return "text/plain";
      }
    };
  }
}
