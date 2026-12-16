package net.simonovski.efaktura.transport;

import java.security.cert.X509Certificate;
import java.time.LocalDate;
import java.util.List;
import net.simonovski.efaktura.model.Document;

/**
 * The three calls a consumer makes against UJP's e-Faktura gateway: submit a {@link Document}, read
 * its current status, read its status history. {@link UjpClient} is the real implementation and
 * {@link RecordingUjpGateway} the in-memory one; a consumer depends on this interface so that a
 * test environment can substitute the double and nothing in it reaches a UJP host.
 *
 * <p>Each call also comes in two halves, for a key that is not in this process: {@code prepare...}
 * returns a {@link PreparedRequest}, the bytes to sign, and {@link #send} posts it with the JWS
 * somebody made of them. The one-call forms above are that pair with the client's own signer in
 * between.
 *
 * <h2>Failures</h2>
 *
 * A refusal is a {@link UjpException}. A request that never completed, or an answer that could not
 * be read, is a {@link UjpTransportException}. After an unreadable 2xx answer to {@link #submit}
 * the document may have been accepted, so check {@link #status} (or the gateway) before submitting
 * it again.
 */
public interface UjpGateway {

  /**
   * Submits {@code document} and returns the gateway's receipt, whose {@code euid} identifies it
   * from then on.
   *
   * @throws UjpException on a refusal, and {@link UjpTransportException} when the request failed or
   *     the answer could not be read
   */
  SubmissionResult submit(Document document);

  /** Reads the current status of the document with {@code euid}. */
  SubmissionStatus status(String euid);

  /**
   * Reads the status history of the document with {@code euid}: the changes from {@code dateFrom}
   * on, or all of them when {@code dateFrom} is {@code null}.
   */
  List<StatusChange> statusHistory(String euid, LocalDate dateFrom);

  /**
   * The first half of {@link #submit}, for a key that is somewhere else: reads the gateway's clock,
   * serializes {@code document} with it, and returns what has to be signed. Signs and sends
   * nothing, so a gateway used only to prepare and send needs no {@code Signer}. Have {@link
   * PreparedRequest#payload()} signed as a compact RS256 JWS, then pass the JWS to {@link #send}.
   *
   * <p>The request expires four minutes after the clock read; see {@link PreparedRequest}.
   */
  PreparedRequest<SubmissionResult> prepareSubmit(Document document);

  /** The first half of {@link #status}: see {@link #prepareSubmit}. */
  PreparedRequest<SubmissionStatus> prepareStatus(String euid);

  /** The first half of {@link #statusHistory}: see {@link #prepareSubmit}. */
  PreparedRequest<List<StatusChange>> prepareStatusHistory(String euid, LocalDate dateFrom);

  /**
   * The second half: posts {@code prepared} with {@code compactJws}, the JWS somebody made of its
   * payload, and answers as the one-call form of the same call does. Before any request leaves it
   * checks, in this order, that {@code prepared} has not expired, and that the JWS has three
   * non-empty parts, a header of {@code alg} {@code RS256} and {@code typ} {@code JWT} (and
   * optionally {@code x5c}), and a payload that is {@link PreparedRequest#payload()} to the byte,
   * so whoever signed cannot have signed something else.
   *
   * @throws PreparedRequestExpiredException when {@code prepared} has expired; nothing was sent,
   *     prepare again
   * @throws IllegalArgumentException naming the check the JWS failed
   * @throws UjpException on a refusal, and {@link UjpTransportException} when the request failed or
   *     the answer could not be read; after an unreadable 2xx answer to a submission the document
   *     may have been accepted, see {@link #submit}
   */
  <T> T send(PreparedRequest<T> prepared, String compactJws);

  /**
   * As {@link #send(PreparedRequest, String)}, and also checks the signature against {@code
   * signerCertificate}, the company's registered certificate, so that a JWS made with the wrong key
   * is refused here and not by the gateway ({@code E5012}). The check is {@link
   * net.simonovski.efaktura.signing.JwsRs256Verifier#verifies}.
   *
   * @throws net.simonovski.efaktura.signing.SigningException when the signature does not verify
   */
  <T> T send(PreparedRequest<T> prepared, String compactJws, X509Certificate signerCertificate);
}
