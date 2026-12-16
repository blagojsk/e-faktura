package net.simonovski.efaktura.transport;

import java.nio.charset.StandardCharsets;
import java.security.cert.X509Certificate;
import java.time.Duration;
import java.time.Instant;
import java.time.LocalDateTime;
import java.time.format.DateTimeFormatter;
import java.time.temporal.ChronoUnit;
import java.util.Arrays;
import java.util.Base64;
import java.util.List;
import java.util.Objects;
import java.util.Set;
import net.simonovski.efaktura.internal.json.JsonObject;
import net.simonovski.efaktura.internal.json.JsonParser;
import net.simonovski.efaktura.internal.json.JsonString;
import net.simonovski.efaktura.internal.json.JsonValue;
import net.simonovski.efaktura.internal.json.JsonWriter;
import net.simonovski.efaktura.serialization.DocumentSummary;
import net.simonovski.efaktura.serialization.Serializer;
import net.simonovski.efaktura.signing.JwsRs256Verifier;
import net.simonovski.efaktura.signing.SigningException;

/**
 * A call to the gateway that is prepared and not yet signed: the bytes to sign, and what {@link
 * UjpGateway#send} needs to post them once somebody has signed. It is what lets the key stay
 * elsewhere. A server prepares, an agent on the company's machine signs (and on a token, a person
 * types the PIN), and the server sends.
 *
 * <p>{@code T} is what the call answers: {@link SubmissionResult}, {@link SubmissionStatus} or a
 * list of {@link StatusChange}. It exists only so that {@code send} returns the right type; a
 * request restored from {@link #toJson()} has lost it, and {@link #asSubmit()}, {@link #asStatus()}
 * and {@link #asStatusHistory()} put it back after checking the kind.
 *
 * <p><strong>Expiry.</strong> The signed {@code requestTimestamp} must be within five minutes of
 * the gateway's clock (D1 „Валидација на requestTimestamp", {@code E40122}). A request therefore
 * expires four minutes after the clock read, which leaves a minute of the five for the send; {@link
 * UjpGateway#send} refuses an expired one with {@link PreparedRequestExpiredException} before
 * anything leaves. The expiry is measured on the client's own clock, not the gateway's: the
 * gateway's was read once, at preparation.
 *
 * <p><strong>Single use.</strong> A prepared request is meant to be sent once. Nothing here
 * enforces it, since a request is a value that can be stored and restored; the gateway does, for a
 * submission, by refusing the same header id twice ({@code E1023}). A status read is harmless to
 * repeat while it has not expired.
 *
 * <p>Instances are immutable; the payload is copied on the way in and out. Only a {@link
 * UjpGateway} creates one, and {@link #fromJson} restores one a gateway made.
 */
public final class PreparedRequest<T> {

  /** Which call a request is for. */
  public enum Kind {
    /** {@link UjpGateway#prepareSubmit}: answered with a {@link SubmissionResult}. */
    SUBMIT,
    /** {@link UjpGateway#prepareStatus}: answered with a {@link SubmissionStatus}. */
    STATUS,
    /** {@link UjpGateway#prepareStatusHistory}: answered with a list of {@link StatusChange}. */
    STATUS_HISTORY
  }

  private static final Duration VALIDITY = Duration.ofMinutes(4);
  private static final DateTimeFormatter TIMESTAMP = DateTimeFormatter.ISO_LOCAL_DATE_TIME;

  /** The header members the library writes: alg and typ always, x5c when a chain was supplied. */
  private static final Set<String> HEADER_MEMBERS = Set.of("alg", "typ", "x5c");

  private final Kind kind;
  private final byte[] payload;
  private final LocalDateTime requestTimestamp;
  private final String docTypeCode;
  private final Instant preparedAt;
  private final Instant expiresAt;

  /**
   * Package-private: only gateways make one. {@code docTypeCode} is the document kind's code for a
   * submit.
   */
  PreparedRequest(
      final Kind kind,
      final byte[] payload,
      final LocalDateTime requestTimestamp,
      final String docTypeCode,
      final Instant preparedAt) {
    this.kind = Objects.requireNonNull(kind, "kind");
    this.payload = Objects.requireNonNull(payload, "payload").clone();
    this.requestTimestamp =
        Objects.requireNonNull(requestTimestamp, "requestTimestamp")
            .truncatedTo(ChronoUnit.SECONDS);
    if (kind == Kind.SUBMIT && (docTypeCode == null || docTypeCode.isBlank())) {
      throw new IllegalArgumentException("A SUBMIT request needs the document kind's code");
    }
    this.docTypeCode = kind == Kind.SUBMIT ? docTypeCode : null;
    this.preparedAt = Objects.requireNonNull(preparedAt, "preparedAt");
    this.expiresAt = preparedAt.plus(VALIDITY);
  }

  public Kind kind() {
    return kind;
  }

  /**
   * The bytes to sign: exactly what {@link net.simonovski.efaktura.signing.Signer#signCompact}
   * receives.
   */
  public byte[] payload() {
    return payload.clone();
  }

  /**
   * The gateway's clock when the request was prepared, to the second: the timestamp inside the
   * payload.
   */
  public LocalDateTime requestTimestamp() {
    return requestTimestamp;
  }

  /**
   * The document kind's code, sent as {@code X-DOC-TYPE-CODE}, for a {@link Kind#SUBMIT}; {@code
   * null} otherwise.
   */
  public String docTypeCode() {
    return docTypeCode;
  }

  /** When the client's own clock was read, just after the gateway's. */
  public Instant preparedAt() {
    return preparedAt;
  }

  /**
   * {@link #preparedAt} plus four minutes: from then on, {@link UjpGateway#send} refuses the
   * request.
   */
  public Instant expiresAt() {
    return expiresAt;
  }

  /** Whether {@code now} is at or after {@link #expiresAt()}. */
  public boolean isExpired(final Instant now) {
    return !Objects.requireNonNull(now, "now").isBefore(expiresAt);
  }

  /**
   * The request as JSON, for a store between the two steps: {@code kind}, the {@code payload} in
   * base64, {@code requestTimestamp}, {@code docTypeCode} ({@code null} unless a submit), and
   * {@code preparedAt} and {@code expiresAt} as ISO-8601. {@link #fromJson} reads it back.
   */
  public String toJson() {
    return JsonWriter.write(
        JsonObject.builder()
            .put("kind", kind.name())
            .put("payload", Base64.getEncoder().encodeToString(payload))
            .put("requestTimestamp", TIMESTAMP.format(requestTimestamp))
            .put("docTypeCode", docTypeCode)
            .put("preparedAt", preparedAt.toString())
            .put("expiresAt", expiresAt.toString())
            .build());
  }

  /**
   * Restores a request written by {@link #toJson()}. The expiry is recomputed from {@code
   * preparedAt}, so a stored {@code expiresAt} cannot lengthen it.
   *
   * @throws IllegalArgumentException when {@code json} is not JSON of that shape
   */
  public static PreparedRequest<?> fromJson(final String json) {
    Objects.requireNonNull(json, "json");
    try {
      if (!(JsonParser.parseStrict(json) instanceof JsonObject object)) {
        throw new IllegalArgumentException("a prepared request is a JSON object");
      }
      return new PreparedRequest<>(
          Kind.valueOf(object.getString("kind")),
          Base64.getDecoder().decode(object.getString("payload")),
          LocalDateTime.parse(object.getString("requestTimestamp")),
          object.getOptionalString("docTypeCode"),
          Instant.parse(object.getString("preparedAt")));
    } catch (RuntimeException e) {
      // A JSON syntax or shape failure, an unknown kind, bad base64 and a bad date all mean "this
      // is not a
      // prepared request"; the cause says which.
      throw new IllegalArgumentException("Not a prepared request: " + e.getMessage(), e);
    }
  }

  /**
   * What the payload says, read from the payload's own bytes and checked against the request around
   * it: the summary a signer shows a person before it signs. The request's fields and the payload
   * travel together in {@link #toJson()}, and a stored request can be edited, so nothing here is
   * taken from a field the payload could disagree with.
   *
   * <p>A {@link Kind#SUBMIT} is read by {@code serializer}, which must be the one that wrote it,
   * and is refused when the payload's {@code docType} differs from {@link #docTypeCode()} (the
   * header the gateway routes on) or its {@code requestTimestamp} from {@link #requestTimestamp()}.
   * A status or status history payload is read here and must be exactly what this library writes: a
   * JSON object of {@code requestTimestamp} and {@code euid}, and for a history an optional {@code
   * dateFrom}, with the same timestamp. {@code serializer} is required for a submission and unused
   * otherwise.
   *
   * @throws IllegalArgumentException when the payload is not what its kind writes, or disagrees
   *     with the request
   * @throws UnsupportedOperationException when {@code serializer} cannot read its own output back
   */
  public PreparedSummary describe(final Serializer serializer) {
    Objects.requireNonNull(serializer, "serializer");
    if (kind == Kind.SUBMIT) {
      DocumentSummary document = serializer.summarize(payload);
      if (!document.docType().equals(docTypeCode)) {
        throw new IllegalArgumentException(
            "The payload is a document of type "
                + document.docType()
                + ", not the "
                + docTypeCode
                + " this request is for");
      }
      requirePayloadTimestamp(document.requestTimestamp());
      return new PreparedSummary(kind, document.requestTimestamp(), document, null, null);
    }
    RequestPayloads.StatusPayload status = RequestPayloads.read(kind, payload);
    requirePayloadTimestamp(status.requestTimestamp());
    return new PreparedSummary(
        kind, status.requestTimestamp(), null, status.euid(), status.dateFrom());
  }

  private void requirePayloadTimestamp(final LocalDateTime inPayload) {
    if (!inPayload.equals(requestTimestamp)) {
      throw new IllegalArgumentException(
          "The payload's requestTimestamp "
              + TIMESTAMP.format(inPayload)
              + " differs from the request's "
              + TIMESTAMP.format(requestTimestamp));
    }
  }

  /** This request as a submission. @throws IllegalStateException when it is another kind */
  @SuppressWarnings("unchecked")
  public PreparedRequest<SubmissionResult> asSubmit() {
    requireKind(Kind.SUBMIT);
    return (PreparedRequest<SubmissionResult>) this;
  }

  /** This request as a status read. @throws IllegalStateException when it is another kind */
  @SuppressWarnings("unchecked")
  public PreparedRequest<SubmissionStatus> asStatus() {
    requireKind(Kind.STATUS);
    return (PreparedRequest<SubmissionStatus>) this;
  }

  /**
   * This request as a status history read. @throws IllegalStateException when it is another kind
   */
  @SuppressWarnings("unchecked")
  public PreparedRequest<List<StatusChange>> asStatusHistory() {
    requireKind(Kind.STATUS_HISTORY);
    return (PreparedRequest<List<StatusChange>>) this;
  }

  private void requireKind(final Kind expected) {
    if (kind != expected) {
      throw new IllegalStateException(
          "This is a " + kind + " request, not a " + expected + " request");
    }
  }

  /**
   * The checks every {@code send} makes before a request leaves, in this order: expiry against
   * {@code now}; the shape of the JWS, its header, and that its payload is this request's payload
   * to the byte; and, when a {@code certificate} is given, the signature.
   *
   * @throws PreparedRequestExpiredException when the request is expired
   * @throws IllegalArgumentException naming the JWS check that failed
   * @throws SigningException when the signature does not verify under {@code certificate}
   */
  void requireSendable(
      final Instant now, final String compactJws, final X509Certificate certificate) {
    if (isExpired(now)) {
      throw new PreparedRequestExpiredException(this, now);
    }
    Objects.requireNonNull(compactJws, "compactJws");
    String[] parts = compactJws.split("\\.", -1);
    if (parts.length != 3 || Arrays.stream(parts).anyMatch(String::isEmpty)) {
      throw new IllegalArgumentException(
          "The JWS is malformed: a compact JWS has three non-empty dot-separated parts");
    }
    requireHeader(parts[0]);
    byte[] signed;
    try {
      signed = JwsRs256Verifier.payload(compactJws);
    } catch (IllegalArgumentException e) {
      throw new IllegalArgumentException("The JWS payload is malformed: it is not base64url", e);
    }
    if (!Arrays.equals(signed, payload)) {
      throw new IllegalArgumentException(
          "The JWS payload differs from the prepared payload: what was signed is not what was prepared");
    }
    if (certificate != null && !JwsRs256Verifier.verifies(compactJws, certificate)) {
      throw new SigningException(
          "The JWS signature does not verify under the certificate with serial "
              + certificate.getSerialNumber().toString(16));
    }
  }

  private static void requireHeader(final String encodedHeader) {
    JsonValue header;
    try {
      header =
          JsonParser.parseStrict(
              new String(Base64.getUrlDecoder().decode(encodedHeader), StandardCharsets.UTF_8));
    } catch (RuntimeException e) {
      throw new IllegalArgumentException(
          "The JWS header is malformed: it is not base64url JSON", e);
    }
    if (!(header instanceof JsonObject object)) {
      throw new IllegalArgumentException("The JWS header is malformed: it is not a JSON object");
    }
    requireMember(object, "alg", "RS256");
    requireMember(object, "typ", "JWT");
    for (String member : object.members().keySet()) {
      if (!HEADER_MEMBERS.contains(member)) {
        throw new IllegalArgumentException(
            "The JWS header has a member this library does not write: '" + member + "'");
      }
    }
  }

  private static void requireMember(
      final JsonObject header, final String name, final String expected) {
    if (!(header.get(name).orElse(null) instanceof JsonString value)
        || !value.value().equals(expected)) {
      throw new IllegalArgumentException(
          "The JWS header is wrong: '" + name + "' must be " + expected);
    }
  }

  @Override
  public boolean equals(final Object other) {
    return other instanceof PreparedRequest<?> that
        && kind == that.kind
        && Arrays.equals(payload, that.payload)
        && requestTimestamp.equals(that.requestTimestamp)
        && Objects.equals(docTypeCode, that.docTypeCode)
        && preparedAt.equals(that.preparedAt)
        && expiresAt.equals(that.expiresAt);
  }

  @Override
  public int hashCode() {
    return Objects.hash(
        kind, Arrays.hashCode(payload), requestTimestamp, docTypeCode, preparedAt, expiresAt);
  }

  @Override
  public String toString() {
    return "PreparedRequest[kind="
        + kind
        + ", requestTimestamp="
        + requestTimestamp
        + ", docTypeCode="
        + docTypeCode
        + ", payload="
        + payload.length
        + " bytes, preparedAt="
        + preparedAt
        + ", expiresAt="
        + expiresAt
        + "]";
  }
}
