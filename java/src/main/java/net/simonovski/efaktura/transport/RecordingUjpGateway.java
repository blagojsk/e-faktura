package net.simonovski.efaktura.transport;

import java.math.BigDecimal;
import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.security.cert.X509Certificate;
import java.time.Clock;
import java.time.Instant;
import java.time.LocalDate;
import java.time.LocalDateTime;
import java.time.ZoneId;
import java.time.temporal.ChronoUnit;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.Optional;
import java.util.Set;
import net.simonovski.efaktura.internal.json.JsonObject;
import net.simonovski.efaktura.internal.json.JsonParser;
import net.simonovski.efaktura.internal.json.JsonWriter;
import net.simonovski.efaktura.model.Document;
import net.simonovski.efaktura.model.DocumentTotals;
import net.simonovski.efaktura.serialization.Serializer;

/**
 * A {@link UjpGateway} that keeps every submission in memory instead of sending it. The test
 * double, shipped rather than re-written in each consumer.
 *
 * <p><strong>It serializes.</strong> A double that recorded the {@link Document} alone would be the
 * one place a serializer's refusal could hide: the suite passes and the first document the real
 * path rejects is a real one. {@link #submit} makes the same {@link Serializer#serialize} call
 * {@link UjpClient#submit} makes before signing, so what the real path refuses before sending is
 * refused here too, and {@link RecordedSubmission#payload()} is exactly what the client would have
 * signed. It never signs, never opens a socket and never sleeps, so a test using it takes no time
 * and contacts no host.
 *
 * <p><strong>What it imitates, and what it chooses.</strong> It issues EUIDs, answers {@link
 * #status} and {@link #statusHistory} from what it recorded, and refuses a second document with the
 * same seller and header id the way D5 describes ({@code E1023}, "Invoice already exists for that
 * ID"). Which HTTP status goes with each refusal, and the scope of the duplicate check, are the
 * double's choices, not something UJP publishes; only the codes and messages are D5's. The double
 * is for a consumer's own logic (what it does with a refusal, with an answer it cannot read, with a
 * status), not evidence of how the gateway behaves.
 *
 * <p><strong>Prepare and send.</strong> {@link #prepareSubmit}, {@link #prepareStatus} and {@link
 * #prepareStatusHistory} make the payloads {@link UjpClient} makes, expiring on this double's
 * clock, and {@link #send} makes the checks {@link UjpClient#send} makes (expiry, then the JWS's
 * shape, header and payload) before it records or answers exactly as the one-call form does. The
 * one-call forms do not go through those checks, since there is no JWS; no signature is verified
 * unless {@code send} is given a certificate.
 *
 * <p><strong>Status is scripted.</strong> A recorded document is {@link SubmissionStatus#SENT}
 * until {@link #setStatus} says otherwise, and nothing advances by itself, so a test stays
 * deterministic whatever the time. Timestamps come from the {@link Clock} given at construction.
 *
 * <p>Thread-safe: every method is synchronized on the instance. The state is small, and a lock-free
 * design would buy nothing here but a race to debug.
 */
public final class RecordingUjpGateway implements UjpGateway {

  /** The gateway's requestTimestamp is Skopje-local (D1 „Валидација на requestTimestamp"). */
  private static final ZoneId GATEWAY_ZONE = ZoneId.of("Europe/Skopje");

  private static final String DUPLICATE_ID = "E1023";
  private static final String DUPLICATE_ID_MESSAGE = "Invoice already exists for that ID";
  private static final String STATUS_NOT_FOUND = "E1018";
  private static final String STATUS_NOT_FOUND_MESSAGE = "Document Status not found";
  private static final String HISTORY_NOT_FOUND = "E1019";
  private static final String HISTORY_NOT_FOUND_MESSAGE = "Status History List not found.";

  private static final String SENT_NAME = "Испратена (Нова)";

  /**
   * The names of the ten codes of UJP's statuses page, as the constants of {@link SubmissionStatus}
   * give them.
   */
  private static final Map<String, String> STATUS_NAMES =
      Map.of(
          SubmissionStatus.DRAFT, "Нацрт",
          SubmissionStatus.SENT, SENT_NAME,
          SubmissionStatus.ACCEPTED, "Прифатена",
          SubmissionStatus.AUTO_ACCEPTED, "Автоматски прифатена",
          SubmissionStatus.REJECTED, "Одбиена",
          SubmissionStatus.VOIDED, "Сторнирана",
          SubmissionStatus.CORRECTED, "Корегирана",
          SubmissionStatus.RECORDED, "Евидентирана",
          SubmissionStatus.STORNO, "Сторно",
          SubmissionStatus.CORRECTIVE, "Корективна");

  private final Serializer serializer;
  private final Clock clock;

  private final List<RecordedSubmission> submissions = new ArrayList<>();
  private final Map<String, RecordedSubmission> byEuid = new HashMap<>();
  private final Map<String, CodeAndName> currentStatus = new HashMap<>();
  private final Map<String, List<StatusChange>> histories = new HashMap<>();
  private final Set<UsedId> usedIds = new HashSet<>();
  // What each prepared submission is of, by payload: the payload does not carry the Document, and a
  // request that
  // went through toJson and fromJson is a different object, so the bytes are what finds it again.
  private final Map<ByteBuffer, Document> preparedDocuments = new HashMap<>();
  private long counter;
  private UjpException failure;
  private boolean acceptedButUnreadable;

  /**
   * A double on the system clock in Skopje time, which is the zone the gateway's timestamps are in.
   */
  public RecordingUjpGateway(final Serializer serializer) {
    this(serializer, Clock.system(GATEWAY_ZONE));
  }

  /**
   * A double on {@code clock}, so a test can fix the request timestamp and the time of each status
   * change. The clock's zone is the one the timestamps are read in.
   */
  public RecordingUjpGateway(final Serializer serializer, final Clock clock) {
    this.serializer = Objects.requireNonNull(serializer, "serializer");
    this.clock = Objects.requireNonNull(clock, "clock");
  }

  /**
   * Serializes and records {@code document}, and answers with a receipt for the EUID it issued.
   *
   * <p>Refused, with nothing recorded, when a failure is set ({@link #failWith}), when the
   * serializer refuses the document, and when the seller has already used the header id: {@code
   * E1023} in {@link ErrorNamespace#JSON_RECEIVER}, HTTP 400 here. When {@link
   * #acceptNextButFailToRead} is armed the document is recorded and the answer is a {@link
   * UjpTransportException}.
   */
  @Override
  public synchronized SubmissionResult submit(final Document document) {
    Objects.requireNonNull(document, "document");
    throwIfFailing();
    Instant now = clock.instant();
    LocalDateTime requestTimestamp =
        LocalDateTime.ofInstant(now, clock.getZone()).truncatedTo(ChronoUnit.SECONDS);
    // The call UjpClient.submit makes before signing, so whatever the real path rejects before
    // sending is
    // rejected here too. The document itself was already validated when it was built.
    byte[] payload = serializer.serialize(document, requestTimestamp);
    return accept(document, requestTimestamp, payload, now);
  }

  /**
   * The first half of {@link #submit}, as {@link UjpClient#prepareSubmit} makes it: serializes
   * {@code document} with the clock's {@code requestTimestamp}, and signs and records nothing. The
   * double remembers which document the payload is of, so that {@link #send} can record it; a
   * request restored from {@link PreparedRequest#fromJson} is found again by its payload. Expires
   * four minutes after the clock's time.
   *
   * <p>Refused, as every call is, while a failure is set ({@link #failWith}).
   */
  @Override
  public synchronized PreparedRequest<SubmissionResult> prepareSubmit(final Document document) {
    Objects.requireNonNull(document, "document");
    throwIfFailing();
    Instant now = clock.instant();
    LocalDateTime requestTimestamp = timestampOf(now);
    byte[] payload = serializer.serialize(document, requestTimestamp);
    preparedDocuments.put(ByteBuffer.wrap(payload), document);
    return new PreparedRequest<>(
        PreparedRequest.Kind.SUBMIT, payload, requestTimestamp, document.kind().code(), now);
  }

  /**
   * The first half of {@link #status}: the payload {@link UjpClient#prepareStatus} makes. Signs
   * nothing.
   */
  @Override
  public synchronized PreparedRequest<SubmissionStatus> prepareStatus(final String euid) {
    requireEuid(euid);
    throwIfFailing();
    Instant now = clock.instant();
    LocalDateTime requestTimestamp = timestampOf(now);
    return new PreparedRequest<>(
        PreparedRequest.Kind.STATUS,
        RequestPayloads.status(requestTimestamp, euid),
        requestTimestamp,
        null,
        now);
  }

  /**
   * The first half of {@link #statusHistory}: the payload {@link UjpClient#prepareStatusHistory}
   * makes.
   */
  @Override
  public synchronized PreparedRequest<List<StatusChange>> prepareStatusHistory(
      final String euid, final LocalDate dateFrom) {
    requireEuid(euid);
    throwIfFailing();
    Instant now = clock.instant();
    LocalDateTime requestTimestamp = timestampOf(now);
    return new PreparedRequest<>(
        PreparedRequest.Kind.STATUS_HISTORY,
        RequestPayloads.statusHistory(requestTimestamp, euid, dateFrom),
        requestTimestamp,
        null,
        now);
  }

  /**
   * The second half: makes the checks {@link UjpClient#send} makes (expiry on this double's clock,
   * then the JWS's shape, header and payload) and then behaves as the one-call method of the same
   * kind does, recording, refusing a repeated header id, failing when {@link #failWith} says so,
   * and so on. It checks no signature: the JWS may have been made by anything, and it is checked
   * against a certificate only through {@link #send(PreparedRequest, String, X509Certificate)}.
   *
   * @throws IllegalArgumentException besides the JWS checks, when a submission's payload was not
   *     prepared by this double (or since {@link #clear()})
   */
  @Override
  public <T> T send(final PreparedRequest<T> prepared, final String compactJws) {
    return deliver(prepared, compactJws, null);
  }

  /**
   * As {@link #send(PreparedRequest, String)}, and also verifies the JWS's signature under the
   * certificate.
   */
  @Override
  public <T> T send(
      final PreparedRequest<T> prepared,
      final String compactJws,
      final X509Certificate signerCertificate) {
    return deliver(
        prepared, compactJws, Objects.requireNonNull(signerCertificate, "signerCertificate"));
  }

  // The kind and T are paired by the prepare methods and checked by the as* methods, so the casts
  // hold.
  @SuppressWarnings("unchecked")
  private synchronized <T> T deliver(
      final PreparedRequest<T> request,
      final String compactJws,
      final X509Certificate certificate) {
    Objects.requireNonNull(request, "prepared");
    Instant now = clock.instant();
    request.requireSendable(now, compactJws, certificate);
    switch (request.kind()) {
      case SUBMIT -> {
        Document document = preparedDocuments.get(ByteBuffer.wrap(request.payload()));
        if (document == null) {
          throw new IllegalArgumentException(
              "This submission was not prepared by this RecordingUjpGateway (or was cleared)");
        }
        throwIfFailing();
        return (T) accept(document, request.requestTimestamp(), request.payload(), now);
      }
      case STATUS -> {
        return (T) status(payloadOf(request).getString("euid"));
      }
      case STATUS_HISTORY -> {
        JsonObject payload = payloadOf(request);
        String dateFrom = payload.getOptionalString("dateFrom");
        return (T)
            statusHistory(
                payload.getString("euid"), dateFrom == null ? null : LocalDate.parse(dateFrom));
      }
    }
    throw new AssertionError(request.kind());
  }

  private static JsonObject payloadOf(final PreparedRequest<?> request) {
    try {
      return (JsonObject) JsonParser.parse(new String(request.payload(), StandardCharsets.UTF_8));
    } catch (RuntimeException e) {
      throw new IllegalArgumentException(
          "The prepared payload is not a status request: " + e.getMessage(), e);
    }
  }

  private LocalDateTime timestampOf(final Instant now) {
    return LocalDateTime.ofInstant(now, clock.getZone()).truncatedTo(ChronoUnit.SECONDS);
  }

  // The part of a submission after serialization, shared by submit and send.
  private SubmissionResult accept(
      final Document document,
      final LocalDateTime requestTimestamp,
      final byte[] payload,
      final Instant now) {
    UsedId used = new UsedId(document.seller().tin(), document.header().id());
    if (usedIds.contains(used)) {
      throw refusal(400, ErrorNamespace.JSON_RECEIVER, DUPLICATE_ID, DUPLICATE_ID_MESSAGE);
    }

    // Shaped as a version 7 UUID so it passes Reference's check of the EUID on type ST and KR: a
    // consumer can
    // build a storno or a correction of a document this double accepted.
    String euid = String.format("00000000-0000-7000-8000-%012d", ++counter);
    RecordedSubmission recorded = new RecordedSubmission(euid, document, requestTimestamp, payload);
    submissions.add(recorded);
    byEuid.put(euid, recorded);
    usedIds.add(used);
    currentStatus.put(euid, new CodeAndName(SubmissionStatus.SENT, SENT_NAME));
    List<StatusChange> history = new ArrayList<>();
    history.add(
        new StatusChange(
            euid,
            null,
            null,
            SubmissionStatus.SENT,
            SENT_NAME,
            requestTimestamp,
            null,
            null,
            null,
            null));
    histories.put(euid, history);

    if (acceptedButUnreadable) {
      acceptedButUnreadable = false;
      // The wording of UjpClient's answer for a 2xx that is not a JSON object. The document stays
      // recorded:
      // the retry logic of a consumer has to find out that a second attempt would be a duplicate.
      throw new UjpTransportException(
          200,
          ErrorNamespace.JSON_RECEIVER,
          "not json",
          "UJP gateway returned a response that is not a JSON object (HTTP 200)",
          null);
    }
    String message = "Recorded by RecordingUjpGateway";
    // .invalid is reserved (RFC 2606): a QR code printed in a test never resolves to anything real.
    String qrLink = "https://recording.invalid/qr/" + euid;
    String json =
        JsonWriter.write(
            JsonObject.builder()
                .put("euid", euid)
                .put("message", message)
                .put("qr_link", qrLink)
                .put("status", BigDecimal.valueOf(200))
                .put("timestamp", now.toString())
                .build());
    return new SubmissionResult(euid, message, qrLink, 200, null, now, json);
  }

  /**
   * The current status of a recorded document. Filled: the code and name, {@code euid}, the
   * header's number and dates, the kind's code and Macedonian name, the five amounts the serializer
   * writes as {@code docNetAmount}, {@code docVatAmount}, {@code docGrossAmountR}, {@code
   * docAvansAmount} and {@code docFinalAmount}, and the TINs (the sender is the seller and the
   * receiver the buyer; the buyer's is {@code null} for a natural person). Everything else, the
   * reasons, comments and {@code responseBody}, is {@code null}.
   *
   * @throws UjpException {@code E1018} in {@link ErrorNamespace#EINVOICE_API}, HTTP 404 here, for
   *     an EUID this double did not issue
   */
  @Override
  public synchronized SubmissionStatus status(final String euid) {
    requireEuid(euid);
    throwIfFailing();
    RecordedSubmission recorded = byEuid.get(euid);
    if (recorded == null) {
      throw refusal(404, ErrorNamespace.EINVOICE_API, STATUS_NOT_FOUND, STATUS_NOT_FOUND_MESSAGE);
    }
    CodeAndName current = currentStatus.get(euid);
    Document document = recorded.document();
    DocumentTotals totals = document.totals();
    return new SubmissionStatus(
        current.code(),
        current.name(),
        euid,
        document.header().number(),
        document.kind().code(),
        document.kind().ujpName(),
        document.header().date(),
        document.header().deliveryDate(),
        totals.net(),
        totals.vat(),
        totals.grossRounded(),
        totals.advanceAmount(),
        totals.finalAmount(),
        document.seller().tin(),
        document.buyer().tin(),
        document.seller().tin(),
        document.buyer().tin(),
        null,
        null,
        null,
        null,
        null,
        null);
  }

  /**
   * The status changes of a recorded document, oldest first: from the {@code null} to {@code 01}
   * entry of its submission on, with whatever {@link #setStatus} added. With a {@code dateFrom},
   * only the changes made on or after that date, which is the reading of the API description's "on
   * or after this date".
   *
   * @throws UjpException {@code E1019} in {@link ErrorNamespace#EINVOICE_API}, HTTP 404 here, for
   *     an EUID this double did not issue
   */
  @Override
  public synchronized List<StatusChange> statusHistory(
      final String euid, final LocalDate dateFrom) {
    requireEuid(euid);
    throwIfFailing();
    List<StatusChange> history = histories.get(euid);
    if (history == null) {
      throw refusal(404, ErrorNamespace.EINVOICE_API, HISTORY_NOT_FOUND, HISTORY_NOT_FOUND_MESSAGE);
    }
    return history.stream()
        .filter(change -> dateFrom == null || !change.timestamp().toLocalDate().isBefore(dateFrom))
        .toList();
  }

  /**
   * Moves the document with {@code euid} to {@code code}, the way the gateway would on a
   * recipient's decision, and adds the change to its history at the clock's time. The name is the
   * Macedonian one of the ten codes of {@link SubmissionStatus}; any other code gets none, and
   * {@link #setStatus(String, String, String)} states it.
   *
   * <p>This is the only way a status changes: nothing here advances by itself.
   *
   * @throws IllegalArgumentException when no document with {@code euid} was recorded
   */
  public synchronized void setStatus(final String euid, final String code) {
    Objects.requireNonNull(code, "code");
    setStatus(euid, code, STATUS_NAMES.get(code));
  }

  /** As {@link #setStatus(String, String)}, with the name stated, for a code outside the ten. */
  public synchronized void setStatus(final String euid, final String code, final String name) {
    Objects.requireNonNull(euid, "euid");
    Objects.requireNonNull(code, "code");
    CodeAndName old = currentStatus.get(euid);
    if (old == null) {
      throw new IllegalArgumentException("No document with EUID " + euid + " was recorded");
    }
    LocalDateTime at = LocalDateTime.now(clock).truncatedTo(ChronoUnit.SECONDS);
    histories
        .get(euid)
        .add(
            new StatusChange(euid, old.code(), old.name(), code, name, at, null, null, null, null));
    currentStatus.put(euid, new CodeAndName(code, name));
  }

  /**
   * Makes every call, {@link #submit}, {@link #status} and {@link #statusHistory}, throw {@code
   * failure} until {@link #stopFailing}, and records nothing meanwhile. {@link UjpGateway} throws
   * and leaves the catching to the consumer, whose decision on which refusal to swallow and which
   * to let travel is real logic that deserves a test.
   */
  public synchronized void failWith(final UjpException failure) {
    this.failure = Objects.requireNonNull(failure, "failure");
  }

  /** Undoes {@link #failWith}. */
  public synchronized void stopFailing() {
    failure = null;
  }

  /**
   * Arms, for the next {@link #submit} alone, the case in which the gateway accepts the document
   * and the answer cannot be read: the document is recorded and issued an EUID, and the call throws
   * {@link UjpTransportException}. Submitting it again is then refused as a duplicate, which is the
   * case a consumer's retry logic has to handle (check the status before submitting again).
   */
  public synchronized void acceptNextButFailToRead() {
    acceptedButUnreadable = true;
  }

  /** Everything recorded, oldest first, as an immutable copy. */
  public synchronized List<RecordedSubmission> submitted() {
    return List.copyOf(submissions);
  }

  public synchronized Optional<RecordedSubmission> last() {
    return submissions.isEmpty() ? Optional.empty() : Optional.of(submissions.getLast());
  }

  public synchronized int count() {
    return submissions.size();
  }

  public synchronized boolean isEmpty() {
    return submissions.isEmpty();
  }

  /**
   * Between tests sharing one instance. Clears everything: the recordings and their statuses, the
   * used ids, the EUID counter (the next EUID is the first again), a {@link #failWith} setting and
   * an armed {@link #acceptNextButFailToRead}.
   */
  public synchronized void clear() {
    submissions.clear();
    byEuid.clear();
    currentStatus.clear();
    histories.clear();
    usedIds.clear();
    preparedDocuments.clear();
    counter = 0;
    failure = null;
    acceptedButUnreadable = false;
  }

  private void throwIfFailing() {
    if (failure != null) {
      throw failure;
    }
  }

  // The same refusal UjpClient makes of a blank EUID before it calls anything.
  private static void requireEuid(final String euid) {
    Objects.requireNonNull(euid, "euid");
    if (euid.isBlank()) {
      throw new IllegalArgumentException("euid must not be blank");
    }
  }

  /**
   * A refusal whose body is the {@code errorStatus} shape, so {@link ErrorStatus#fromResponseBody}
   * reads it.
   */
  private static UjpException refusal(
      final int httpStatus,
      final ErrorNamespace namespace,
      final String code,
      final String message) {
    String body =
        JsonWriter.write(
            JsonObject.builder()
                .put(
                    "errorStatus",
                    JsonObject.builder()
                        .put("errorCode", code)
                        .put("errorMessage", message)
                        .build())
                .build());
    return new UjpException(httpStatus, namespace, code, body, message, null);
  }

  private record CodeAndName(String code, String name) {}

  private record UsedId(String sellerTin, String headerId) {}
}
