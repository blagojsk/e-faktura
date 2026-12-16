package net.simonovski.efaktura.transport;

import java.time.Instant;

/**
 * {@link UjpGateway#send} refused a {@link PreparedRequest} whose time was up. <strong>Nothing was
 * sent</strong>: prepare the request again, which reads the gateway's clock afresh, and have the
 * new payload signed.
 *
 * <p>The request is refused here rather than left to the gateway, which would answer {@code E40122}
 * for a {@code requestTimestamp} more than five minutes from its clock (D1 „Валидација на
 * requestTimestamp"); an expired request has not been spent, so preparing again costs a signature
 * and no more.
 */
public final class PreparedRequestExpiredException extends RuntimeException {

  private final transient PreparedRequest<?> prepared;

  PreparedRequestExpiredException(final PreparedRequest<?> prepared, final Instant now) {
    super(
        "The prepared "
            + prepared.kind()
            + " request expired at "
            + prepared.expiresAt()
            + " (now "
            + now
            + "); nothing was sent, prepare it again");
    this.prepared = prepared;
  }

  /** The request that expired, so a caller can prepare the same call again. */
  public PreparedRequest<?> prepared() {
    return prepared;
  }

  /** When the request expired. */
  public Instant expiresAt() {
    return prepared.expiresAt();
  }
}
