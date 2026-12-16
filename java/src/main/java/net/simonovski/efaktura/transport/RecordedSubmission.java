package net.simonovski.efaktura.transport;

import java.nio.charset.StandardCharsets;
import java.time.LocalDateTime;
import java.util.Arrays;
import java.util.Objects;
import net.simonovski.efaktura.model.Document;

/**
 * One document a {@link RecordingUjpGateway} accepted: the EUID it issued, the {@link Document} as
 * the caller built it, the {@code requestTimestamp} the double read from its clock, and the {@code
 * payload} the {@link net.simonovski.efaktura.serialization.Serializer} made of the two.
 *
 * <p>The payload is exactly what {@link UjpClient} would have handed to its signer for the same
 * document and timestamp. Asserting on it asserts on what would have gone to the gateway, not only
 * on what the caller meant to send. The array is copied on the way in and on the way out, so a test
 * cannot change what was recorded.
 */
public record RecordedSubmission(
    String euid, Document document, LocalDateTime requestTimestamp, byte[] payload) {

  public RecordedSubmission {
    Objects.requireNonNull(euid, "euid");
    Objects.requireNonNull(document, "document");
    Objects.requireNonNull(requestTimestamp, "requestTimestamp");
    payload = Objects.requireNonNull(payload, "payload").clone();
  }

  @Override
  public byte[] payload() {
    return payload.clone();
  }

  /**
   * The payload decoded as UTF-8: the shipped serializer writes JSON, so this is the document's
   * JSON.
   */
  public String payloadText() {
    return new String(payload, StandardCharsets.UTF_8);
  }

  // A record compares an array by reference, which would make two recordings of the same bytes
  // unequal.
  @Override
  public boolean equals(final Object other) {
    return other instanceof RecordedSubmission that
        && euid.equals(that.euid)
        && document.equals(that.document)
        && requestTimestamp.equals(that.requestTimestamp)
        && Arrays.equals(payload, that.payload);
  }

  @Override
  public int hashCode() {
    return Objects.hash(euid, document, requestTimestamp, Arrays.hashCode(payload));
  }

  @Override
  public String toString() {
    return "RecordedSubmission[euid="
        + euid
        + ", document="
        + document
        + ", requestTimestamp="
        + requestTimestamp
        + ", payload="
        + payload.length
        + " bytes]";
  }
}
