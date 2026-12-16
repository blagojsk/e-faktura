package net.simonovski.efaktura.serialization;

import java.math.BigDecimal;
import java.time.LocalDate;
import java.time.LocalDateTime;
import java.util.Objects;

/**
 * What a payload written by {@link Serializer#serialize} says about its document, read back from
 * the bytes and not from the {@code Document} that produced them: the few facts a person checks
 * before signing. For {@link UjpJsonSerializer} each member is read from the wire name it writes:
 *
 * <ul>
 *   <li>{@code docType}: {@code header.docType}, the document kind's code ({@code "100"}, {@code
 *       "170"}, ...);
 *   <li>{@code docNumber}: {@code header.docNumber};
 *   <li>{@code docDate}: {@code header.docDate};
 *   <li>{@code sellerTin}: {@code seller.sellerTin};
 *   <li>{@code buyerName}: {@code buyer.buyerName};
 *   <li>{@code buyerTin}: {@code buyer.buyerTin}, {@code null} for a natural-person buyer (a 170
 *       writes no TIN), and for a foreign buyer, who has a foreign TIN and no TIN;
 *   <li>{@code grossAmount}: {@code docTotals.docGrossAmount};
 *   <li>{@code finalAmount}: {@code docTotals.docFinalAmount};
 *   <li>{@code currency}: {@code docPayment.docCurrency}, an ISO 4217 code;
 *   <li>{@code requestTimestamp}: the envelope's {@code requestTimestamp}, Skopje local time.
 * </ul>
 *
 * <p>A member the payload does not carry is {@code null}, except {@code docType} and {@code
 * requestTimestamp}, which every payload this library writes carries and which a payload without
 * them is refused for. In particular {@code currency} is {@code null} when the document has no
 * payment group (110, 120, 170, or a payment left out): the model reads that as MKD, but the
 * payload does not say so, and a reader is not to invent it.
 *
 * <p>The amounts keep the payload's sign: a storno's totals are negative because its quantities
 * are.
 *
 * @param docType the document kind's code
 * @param docNumber the seller's own number for the document
 * @param docDate the date of the document
 * @param sellerTin the seller's TIN
 * @param buyerName the buyer's name
 * @param buyerTin the buyer's TIN, or {@code null}
 * @param grossAmount the document's gross amount, before rounding and the advance
 * @param finalAmount the document's final amount, the sum to pay
 * @param currency the payment currency's ISO 4217 code, or {@code null} when the payload names none
 * @param requestTimestamp the payload's timestamp, which the gateway refuses beyond five minutes
 *     from its own clock
 */
public record DocumentSummary(
    String docType,
    String docNumber,
    LocalDate docDate,
    String sellerTin,
    String buyerName,
    String buyerTin,
    BigDecimal grossAmount,
    BigDecimal finalAmount,
    String currency,
    LocalDateTime requestTimestamp) {

  public DocumentSummary {
    Objects.requireNonNull(docType, "docType");
    Objects.requireNonNull(requestTimestamp, "requestTimestamp");
  }
}
