package net.simonovski.efaktura.transport;

import java.nio.ByteBuffer;
import java.nio.charset.CharacterCodingException;
import java.nio.charset.StandardCharsets;
import java.time.LocalDate;
import java.time.LocalDateTime;
import java.time.format.DateTimeFormatter;
import java.time.format.DateTimeParseException;
import java.util.Set;
import net.simonovski.efaktura.internal.json.JsonException;
import net.simonovski.efaktura.internal.json.JsonObject;
import net.simonovski.efaktura.internal.json.JsonParser;
import net.simonovski.efaktura.internal.json.JsonString;
import net.simonovski.efaktura.internal.json.JsonValue;
import net.simonovski.efaktura.internal.json.JsonWriter;

/**
 * The two payloads the library signs besides a document, written in one place because {@link
 * UjpClient} and {@link RecordingUjpGateway} must prepare byte-identical ones: the double is only
 * worth having if what it asks a signer to sign is what the real client asks for. The reader beside
 * the writers is what lets {@link PreparedRequest#describe} tell a person what a status payload
 * says without trusting the request around it.
 */
final class RequestPayloads {

  /** The format D1 gives for {@code requestTimestamp}: {@code 2026-01-05T12:00:00}, Skopje time. */
  static final DateTimeFormatter TIMESTAMP = DateTimeFormatter.ofPattern("yyyy-MM-dd'T'HH:mm:ss");

  private RequestPayloads() {}

  /** {@code {"requestTimestamp", "euid"}}, the payload of a status read. */
  static byte[] status(final LocalDateTime requestTimestamp, final String euid) {
    return bytes(
        JsonObject.builder()
            .put("requestTimestamp", TIMESTAMP.format(requestTimestamp))
            .put("euid", euid));
  }

  /**
   * {@code {"requestTimestamp", "euid", "dateFrom"}}, the payload of a status history read. {@code
   * dateFrom} is written as a date and omitted when {@code null}; its format is open, see {@link
   * UjpClient#prepareStatusHistory}.
   */
  static byte[] statusHistory(
      final LocalDateTime requestTimestamp, final String euid, final LocalDate dateFrom) {
    JsonObject.Builder payload =
        JsonObject.builder()
            .put("requestTimestamp", TIMESTAMP.format(requestTimestamp))
            .put("euid", euid);
    if (dateFrom != null) {
      payload.put("dateFrom", dateFrom.toString());
    }
    return bytes(payload);
  }

  /**
   * What a status or status history payload says, as {@link #read} found it.
   *
   * @param dateFrom {@code null} unless a status history payload wrote one
   */
  record StatusPayload(LocalDateTime requestTimestamp, String euid, LocalDate dateFrom) {}

  /**
   * Reads back a payload {@link #status} or {@link #statusHistory} wrote, and refuses anything
   * else: not UTF-8 JSON, not an object, a member other than {@code requestTimestamp}, {@code euid}
   * and (for a history) {@code dateFrom}, a missing {@code requestTimestamp} or {@code euid}, or a
   * value of the wrong type or format. The strictness is the point: a signer shows a person what
   * this says, so a payload carrying anything it did not show is refused.
   *
   * @param kind {@code STATUS} or {@code STATUS_HISTORY}
   * @throws IllegalArgumentException naming what is wrong
   */
  static StatusPayload read(final PreparedRequest.Kind kind, final byte[] payload) {
    if (kind == PreparedRequest.Kind.SUBMIT) {
      throw new IllegalArgumentException("A SUBMIT payload is a document, not a status payload");
    }
    JsonObject object = parse(payload);
    Set<String> allowed =
        kind == PreparedRequest.Kind.STATUS_HISTORY
            ? Set.of("requestTimestamp", "euid", "dateFrom")
            : Set.of("requestTimestamp", "euid");
    for (String member : object.members().keySet()) {
      if (!allowed.contains(member)) {
        throw new IllegalArgumentException(
            "The "
                + kind
                + " payload has a member this library does not "
                + "write for it: '"
                + member
                + "'");
      }
    }
    String requestTimestamp = string(object, "requestTimestamp", kind);
    String euid = string(object, "euid", kind);
    if (euid.isBlank()) {
      throw new IllegalArgumentException("The " + kind + " payload's 'euid' is blank");
    }
    String dateFrom =
        object.members().containsKey("dateFrom") ? string(object, "dateFrom", kind) : null;
    try {
      return new StatusPayload(
          LocalDateTime.parse(requestTimestamp, TIMESTAMP),
          euid,
          dateFrom == null ? null : LocalDate.parse(dateFrom));
    } catch (DateTimeParseException e) {
      throw new IllegalArgumentException(
          "The "
              + kind
              + " payload has a date that is not of the form this "
              + "library writes: "
              + e.getParsedString(),
          e);
    }
  }

  private static JsonObject parse(final byte[] payload) {
    String text;
    try {
      text = StandardCharsets.UTF_8.newDecoder().decode(ByteBuffer.wrap(payload)).toString();
    } catch (CharacterCodingException e) {
      throw new IllegalArgumentException("The status payload is not UTF-8", e);
    }
    JsonValue value;
    try {
      value = JsonParser.parseStrict(text);
    } catch (JsonException e) {
      if (e.tooDeep()) {
        throw new IllegalArgumentException("The status payload is nested too deeply to read", e);
      }
      throw new IllegalArgumentException("The status payload is not JSON: " + e.getMessage(), e);
    }
    if (!(value instanceof JsonObject object)) {
      throw new IllegalArgumentException("The status payload is not a JSON object");
    }
    return object;
  }

  private static String string(
      final JsonObject object, final String name, final PreparedRequest.Kind kind) {
    JsonValue value = object.members().get(name);
    if (value == null) {
      throw new IllegalArgumentException("The " + kind + " payload has no '" + name + "'");
    }
    if (!(value instanceof JsonString string)) {
      throw new IllegalArgumentException(
          "The " + kind + " payload's '" + name + "' is not a JSON string");
    }
    return string.value();
  }

  private static byte[] bytes(final JsonObject.Builder payload) {
    return JsonWriter.write(payload.build()).getBytes(StandardCharsets.UTF_8);
  }
}
