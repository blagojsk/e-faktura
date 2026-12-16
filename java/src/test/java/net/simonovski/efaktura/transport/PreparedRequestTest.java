package net.simonovski.efaktura.transport;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.time.Instant;
import java.time.LocalDateTime;
import java.util.Base64;
import net.simonovski.efaktura.internal.json.JsonObject;
import net.simonovski.efaktura.internal.json.JsonParser;
import net.simonovski.efaktura.internal.json.JsonWriter;
import org.junit.jupiter.api.Test;

/**
 * {@link PreparedRequest} as a value: its accessors, its expiry, and its round trip through JSON.
 */
class PreparedRequestTest {

  private static final Instant PREPARED_AT = Instant.parse("2026-01-05T11:00:00.250Z");
  private static final LocalDateTime TIMESTAMP = LocalDateTime.parse("2026-01-05T12:00:00");
  private static final byte[] PAYLOAD =
      "{\"requestTimestamp\":\"2026-01-05T12:00:00\"}".getBytes(StandardCharsets.UTF_8);

  private static PreparedRequest<SubmissionResult> submit() {
    return new PreparedRequest<>(
        PreparedRequest.Kind.SUBMIT, PAYLOAD, TIMESTAMP, "100", PREPARED_AT);
  }

  private static PreparedRequest<SubmissionStatus> status() {
    return new PreparedRequest<>(
        PreparedRequest.Kind.STATUS, PAYLOAD, TIMESTAMP, null, PREPARED_AT);
  }

  private static PreparedRequest<java.util.List<StatusChange>> history() {
    return new PreparedRequest<>(
        PreparedRequest.Kind.STATUS_HISTORY, PAYLOAD, TIMESTAMP, null, PREPARED_AT);
  }

  @Test
  void itCarriesWhatWasPrepared() {
    PreparedRequest<SubmissionResult> request = submit();

    assertThat(request.kind()).isEqualTo(PreparedRequest.Kind.SUBMIT);
    assertThat(request.payload()).isEqualTo(PAYLOAD);
    assertThat(request.requestTimestamp()).isEqualTo(TIMESTAMP);
    assertThat(request.docTypeCode()).isEqualTo("100");
    assertThat(request.preparedAt()).isEqualTo(PREPARED_AT);
    assertThat(status().docTypeCode()).isNull();
    assertThat(history().docTypeCode()).isNull();
  }

  @Test
  void aDocTypeCodeGivenToAStatusRequestIsDropped() {
    PreparedRequest<SubmissionStatus> request =
        new PreparedRequest<>(PreparedRequest.Kind.STATUS, PAYLOAD, TIMESTAMP, "100", PREPARED_AT);

    assertThat(request.docTypeCode()).isNull();
  }

  @Test
  void aSubmissionNeedsTheDocumentKindsCode() {
    assertThatThrownBy(
            () ->
                new PreparedRequest<>(
                    PreparedRequest.Kind.SUBMIT, PAYLOAD, TIMESTAMP, null, PREPARED_AT))
        .isInstanceOf(IllegalArgumentException.class);
    assertThatThrownBy(
            () ->
                new PreparedRequest<>(
                    PreparedRequest.Kind.SUBMIT, PAYLOAD, TIMESTAMP, " ", PREPARED_AT))
        .isInstanceOf(IllegalArgumentException.class);
  }

  @Test
  void thePayloadIsCopiedOnTheWayInAndOut() {
    byte[] bytes = PAYLOAD.clone();
    PreparedRequest<SubmissionResult> request =
        new PreparedRequest<>(PreparedRequest.Kind.SUBMIT, bytes, TIMESTAMP, "100", PREPARED_AT);

    bytes[0] = 'X';
    request.payload()[1] = 'X';

    assertThat(request.payload()).isEqualTo(PAYLOAD);
  }

  @Test
  void theTimestampKeepsWholeSeconds() {
    PreparedRequest<SubmissionStatus> request =
        new PreparedRequest<>(
            PreparedRequest.Kind.STATUS,
            PAYLOAD,
            TIMESTAMP.plusNanos(789_000_000),
            null,
            PREPARED_AT);

    assertThat(request.requestTimestamp()).isEqualTo(TIMESTAMP);
  }

  @Test
  void itExpiresFourMinutesAfterItWasPrepared() {
    PreparedRequest<SubmissionResult> request = submit();

    assertThat(request.expiresAt()).isEqualTo(PREPARED_AT.plus(Duration.ofMinutes(4)));
    assertThat(request.isExpired(PREPARED_AT)).isFalse();
    assertThat(request.isExpired(request.expiresAt().minusNanos(1))).isFalse();
    assertThat(request.isExpired(request.expiresAt())).isTrue();
    assertThat(request.isExpired(request.expiresAt().plusSeconds(1))).isTrue();
  }

  @Test
  void itRoundTripsThroughJsonForEveryKind() {
    for (PreparedRequest<?> request : java.util.List.of(submit(), status(), history())) {
      PreparedRequest<?> restored = PreparedRequest.fromJson(request.toJson());

      assertThat(restored).isEqualTo(request);
      assertThat(restored.hashCode()).isEqualTo(request.hashCode());
      assertThat(restored.payload()).isEqualTo(PAYLOAD);
      assertThat(restored.expiresAt()).isEqualTo(request.expiresAt());
    }
  }

  @Test
  void theJsonIsReadable() {
    JsonObject json = (JsonObject) JsonParser.parse(submit().toJson());

    assertThat(json.members().keySet())
        .containsExactly(
            "kind", "payload", "requestTimestamp", "docTypeCode", "preparedAt", "expiresAt");
    assertThat(json.getString("kind")).isEqualTo("SUBMIT");
    assertThat(Base64.getDecoder().decode(json.getString("payload"))).isEqualTo(PAYLOAD);
    assertThat(json.getString("requestTimestamp")).isEqualTo("2026-01-05T12:00:00");
    assertThat(json.getString("docTypeCode")).isEqualTo("100");
    assertThat(json.getString("preparedAt")).isEqualTo("2026-01-05T11:00:00.250Z");
    assertThat(json.getString("expiresAt")).isEqualTo("2026-01-05T11:04:00.250Z");
    assertThat(((JsonObject) JsonParser.parse(status().toJson())).get("docTypeCode").orElseThrow())
        .isEqualTo(net.simonovski.efaktura.internal.json.JsonNull.INSTANCE);
  }

  @Test
  void aStoredExpiryCannotLengthenTheLife() {
    JsonObject stored = (JsonObject) JsonParser.parse(status().toJson());
    String extended =
        JsonWriter.write(
            JsonObject.builder()
                .put("kind", stored.getString("kind"))
                .put("payload", stored.getString("payload"))
                .put("requestTimestamp", stored.getString("requestTimestamp"))
                .put("docTypeCode", (String) null)
                .put("preparedAt", stored.getString("preparedAt"))
                .put("expiresAt", "2099-01-01T00:00:00Z")
                .build());

    assertThat(PreparedRequest.fromJson(extended).expiresAt()).isEqualTo(status().expiresAt());
  }

  @Test
  void theTypedViewsCheckTheKind() {
    PreparedRequest<?> submit = PreparedRequest.fromJson(submit().toJson());
    PreparedRequest<?> status = PreparedRequest.fromJson(status().toJson());
    PreparedRequest<?> history = PreparedRequest.fromJson(history().toJson());

    assertThat(submit.asSubmit()).isSameAs(submit);
    assertThat(status.asStatus()).isSameAs(status);
    assertThat(history.asStatusHistory()).isSameAs(history);
    assertThatThrownBy(status::asSubmit)
        .isInstanceOf(IllegalStateException.class)
        .hasMessageContaining("STATUS")
        .hasMessageContaining("SUBMIT");
    assertThatThrownBy(submit::asStatus).isInstanceOf(IllegalStateException.class);
    assertThatThrownBy(history::asStatus).isInstanceOf(IllegalStateException.class);
    assertThatThrownBy(status::asStatusHistory).isInstanceOf(IllegalStateException.class);
  }

  @Test
  void jsonThatIsNotAPreparedRequestIsRefused() {
    String valid = submit().toJson();
    String[] malformed = {
      "",
      "not json",
      "[]",
      "{}",
      valid.replace("\"SUBMIT\"", "\"SEND\""),
      valid.replace("\"kind\":\"SUBMIT\",", ""),
      valid.replaceAll("\"payload\":\"[^\"]*\"", "\"payload\":\"***\""),
      valid.replace(
          "\"requestTimestamp\":\"2026-01-05T12:00:00\"", "\"requestTimestamp\":\"yesterday\""),
      valid.replace("\"preparedAt\":\"2026-01-05T11:00:00.250Z\"", "\"preparedAt\":\"2026-01-05\""),
      valid.replace("\"docTypeCode\":\"100\"", "\"docTypeCode\":null"),
    };

    for (String json : malformed) {
      assertThatThrownBy(() -> PreparedRequest.fromJson(json))
          .describedAs("json: %s", json)
          .isInstanceOf(IllegalArgumentException.class)
          .hasMessageStartingWith("Not a prepared request");
    }
    assertThatThrownBy(() -> PreparedRequest.fromJson(null))
        .isInstanceOf(NullPointerException.class);
  }

  @Test
  void equalityIsByContentAndTheStringHasNoPayloadBytes() {
    PreparedRequest<SubmissionResult> same =
        new PreparedRequest<>(
            PreparedRequest.Kind.SUBMIT, PAYLOAD.clone(), TIMESTAMP, "100", PREPARED_AT);
    PreparedRequest<SubmissionResult> otherPayload =
        new PreparedRequest<>(
            PreparedRequest.Kind.SUBMIT,
            "{}".getBytes(StandardCharsets.UTF_8),
            TIMESTAMP,
            "100",
            PREPARED_AT);

    assertThat(submit()).isEqualTo(same).hasSameHashCodeAs(same);
    assertThat(submit()).isNotEqualTo(otherPayload).isNotEqualTo(status()).isNotEqualTo("x");
    assertThat(submit().toString())
        .contains("SUBMIT", "100", "2026-01-05T12:00", "" + PAYLOAD.length + " bytes")
        .doesNotContain("requestTimestamp\":")
        .doesNotContain(Base64.getEncoder().encodeToString(PAYLOAD));
  }
}
