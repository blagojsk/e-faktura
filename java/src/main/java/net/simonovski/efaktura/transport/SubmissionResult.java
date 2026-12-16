package net.simonovski.efaktura.transport;

import java.time.Instant;

/**
 * The gateway's answer to an accepted submission, as D1 „Праќање на документ" shows it: {@code
 * {euid, message, qr_link, status, e_invoice_user, timestamp}}.
 *
 * <ul>
 *   <li>{@code euid}: the document's unique identifier, to be printed on it;
 *   <li>{@code qrLink}: the verification link the document must show as a QR code ({@code qr_link}
 *       on the wire);
 *   <li>{@code status}: an integer, {@code 200} in the example, with D1's gloss „Дали барањето било
 *       успешно"; it is <em>not</em> a document status, which {@link SubmissionStatus} carries;
 *   <li>{@code eInvoiceUser}: {@code e_invoice_user}, a boolean D1 does not explain;
 *   <li>{@code timestamp}: the time of receipt. D1's example is an ISO-8601 instant ({@code
 *       2026-01-05T08:26:07.846Z}); the sandbox answered a local time without an offset ({@code
 *       2026-10-27T23:49:39}, 2026-10-27), which is read as Skopje time.
 * </ul>
 *
 * <p>Every member may be {@code null}: a document the gateway has accepted must never be reported
 * as failed because a member was absent or in a shape this library does not read, so a member that
 * is missing, of another type, or (for {@code timestamp}) neither an instant nor a local date-time
 * reads as {@code null}. {@code responseBody} is the body exactly as received, and holds whatever
 * the typed members did not.
 */
public record SubmissionResult(
    String euid,
    String message,
    String qrLink,
    Integer status,
    Boolean eInvoiceUser,
    Instant timestamp,
    String responseBody) {}
