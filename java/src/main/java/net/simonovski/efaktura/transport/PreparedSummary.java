package net.simonovski.efaktura.transport;

import java.time.LocalDate;
import java.time.LocalDateTime;
import java.util.Objects;
import net.simonovski.efaktura.serialization.DocumentSummary;

/**
 * What a {@link PreparedRequest}'s payload says, read from its bytes by {@link
 * PreparedRequest#describe}: the thing a person is shown before the payload is signed.
 *
 * @param kind which call the payload is for
 * @param requestTimestamp the timestamp inside the payload, which {@code describe} has checked
 *     equals the request's
 * @param document what a submission's document says; non-null for {@link
 *     PreparedRequest.Kind#SUBMIT} only
 * @param euid the EUID a status read asks about; non-null for {@code STATUS} and {@code
 *     STATUS_HISTORY} only
 * @param dateFrom the date a status history read starts from; may be non-null for {@code
 *     STATUS_HISTORY} only, and is {@code null} when the read asks for the whole history
 */
public record PreparedSummary(
    PreparedRequest.Kind kind,
    LocalDateTime requestTimestamp,
    DocumentSummary document,
    String euid,
    LocalDate dateFrom) {

  public PreparedSummary {
    Objects.requireNonNull(kind, "kind");
    Objects.requireNonNull(requestTimestamp, "requestTimestamp");
    boolean submit = kind == PreparedRequest.Kind.SUBMIT;
    if (submit != (document != null)) {
      throw new IllegalArgumentException(
          "A document is carried by a SUBMIT summary and by no other");
    }
    if (submit == (euid != null)) {
      throw new IllegalArgumentException(
          "An EUID is carried by a STATUS or STATUS_HISTORY summary and by no " + "other");
    }
    if (dateFrom != null && kind != PreparedRequest.Kind.STATUS_HISTORY) {
      throw new IllegalArgumentException(
          "A dateFrom is carried by a STATUS_HISTORY summary and by no other");
    }
  }
}
