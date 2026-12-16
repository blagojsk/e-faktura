package net.simonovski.efaktura.model;

import java.time.LocalDate;
import java.util.Currency;
import net.simonovski.efaktura.ProvisionalSpec;

/**
 * How and when a document is paid (UJP10). The type is optional on a 100 and mandatory on 130 and
 * 310; {@link Document} enforces that per kind. The currency defaults to MKD, the currency of every
 * example.
 */
@ProvisionalSpec(
    "An absent currency reads as MKD, the currency of every example; the tables mark the currency "
        + "optional and say nothing about a default")
public record Payment(
    PaymentType type,
    Integer dueDays,
    LocalDate dueDate,
    String terms,
    String interest,
    String discount,
    String note,
    Currency currency) {

  public static final Currency MKD = Currency.getInstance("MKD");

  public Payment {
    Check.that(
        dueDays == null || (dueDays >= 0 && dueDays <= 9999),
        "UJP10-03",
        "dueDays",
        "is a number of days from 0 to 9999");
    terms = Check.optional(terms, "UJP10-05", "terms", 200);
    interest = Check.optional(interest, "UJP10-06", "interest", 100);
    discount = Check.optional(discount, "UJP10-07", "discount", 100);
    note = Check.optional(note, "UJP10-12", "note", 100);
    currency = currency == null ? MKD : currency;
  }

  /** Paid by this type, in MKD, with nothing else stated. */
  public static Payment of(final PaymentType type) {
    return new Payment(type, null, null, null, null, null, null, MKD);
  }

  /**
   * The currency of an assigned ISO 4217 code, as the Go module's {@code NewCurrency} reads it.
   *
   * @throws IllegalArgumentException when {@code code} is not an assigned ISO 4217 code, with Go's
   *     message, the code quoted as Go's {@code %q} quotes it
   */
  public static Currency currency(final String code) {
    try {
      return Currency.getInstance(code);
    } catch (IllegalArgumentException e) {
      throw new IllegalArgumentException("Not an ISO 4217 currency code: " + quoted(code), e);
    }
  }

  private static String quoted(final String text) {
    StringBuilder out = new StringBuilder("\"");
    text.codePoints()
        .forEach(
            point -> {
              switch (point) {
                case '"' -> out.append("\\\"");
                case '\\' -> out.append("\\\\");
                case 0x07 -> out.append("\\a");
                case '\b' -> out.append("\\b");
                case '\f' -> out.append("\\f");
                case '\n' -> out.append("\\n");
                case '\r' -> out.append("\\r");
                case '\t' -> out.append("\\t");
                case 0x0b -> out.append("\\v");
                default ->
                    out.append(printable(point) ? Character.toString(point) : escaped(point));
              }
            });
    return out.append('"').toString();
  }

  private static boolean printable(final int point) {
    if (point == ' ') {
      return true;
    }
    return switch (Character.getType(point)) {
      case Character.CONTROL,
          Character.FORMAT,
          Character.SURROGATE,
          Character.PRIVATE_USE,
          Character.UNASSIGNED,
          Character.LINE_SEPARATOR,
          Character.PARAGRAPH_SEPARATOR,
          Character.SPACE_SEPARATOR ->
          false;
      default -> true;
    };
  }

  private static String escaped(final int point) {
    if (point < 0x80) {
      return String.format("\\x%02x", point);
    }
    return point < 0x10000 ? String.format("\\u%04x", point) : String.format("\\U%08x", point);
  }
}
