package net.simonovski.efaktura.testsupport;

import java.math.BigDecimal;
import java.time.LocalDate;
import java.time.LocalDateTime;
import java.util.List;
import net.simonovski.efaktura.model.Address;
import net.simonovski.efaktura.model.Adjustments;
import net.simonovski.efaktura.model.Attribute;
import net.simonovski.efaktura.model.AttributeType;
import net.simonovski.efaktura.model.CorrectionReason;
import net.simonovski.efaktura.model.Document;
import net.simonovski.efaktura.model.DocumentKind;
import net.simonovski.efaktura.model.Header;
import net.simonovski.efaktura.model.Line;
import net.simonovski.efaktura.model.Mode;
import net.simonovski.efaktura.model.Party;
import net.simonovski.efaktura.model.Payment;
import net.simonovski.efaktura.model.PaymentType;
import net.simonovski.efaktura.model.RefDocumentType;
import net.simonovski.efaktura.model.Reference;
import net.simonovski.efaktura.model.VatGroup;
import net.simonovski.efaktura.model.VoidReason;

/**
 * Synthetic worked examples, written for this library: one document per scoped kind and mode and
 * one per feature UJP's primer covers (an ordinary invoice, several VAT groups, a reference, a
 * discount, an increase or decrease of the amount to pay, document and line attributes, a storno, a
 * correction, 110, 120, 130, 310 and 170), built through this library's own model. Only the inputs
 * are here: the amounts the model derives are asserted, in {@code UjpExamplesTest}, against numbers
 * computed independently under the library's rounding rules (HALF_UP; line amounts unrounded to 4
 * decimals, totals to 2, docGrossAmountR whole).
 *
 * <p>The party is invented and is both seller and buyer.
 */
public final class UjpExamples {

  private static final String EUID_OF_THE_STORNOED = "01a00000-0000-7000-8000-000000000001";
  private static final String EUID_OF_THE_CORRECTED = "01a00000-0000-7000-8000-000000000002";
  private static final String EUID_OF_THE_REFERENCED = "01a00000-0000-7000-8000-000000000003";

  private UjpExamples() {}

  private static Party sampleTaxpayer() {
    return Party.company(
            "ПРИМЕР ТРГОВИЈА ДООЕЛ СКОПЈЕ",
            "4030026123456",
            new Address("БУЛЕВАР ПРИМЕР", "12/3", "1000", "СКОПЈЕ-ЦЕНТАР"))
        .withVatNumber("МК4030026123456");
  }

  private static Line.Builder testItemBuilder(String unitPrice) {
    return Line.builder()
        .sku("000000000000000000000000000101")
        .senderCode("ART-001")
        .description("ПРИМЕР АРТИКЛ 1")
        .unit("пар")
        .quantity("1")
        .unitPrice(unitPrice)
        .standardRate(VatGroup.DDV_A)
        .domesticProduct(true);
  }

  private static Line testItem(String unitPrice) {
    return testItemBuilder(unitPrice).build();
  }

  private static Line wirelessMouse() {
    return Line.builder()
        .sku("000000000103")
        .senderCode("ART-003")
        .description("ПРИМЕР АРТИКЛ 3")
        .unit("парче")
        .quantity("1")
        .unitPrice("41.99")
        .standardRate(VatGroup.DDV_A)
        .domesticProduct(true)
        .build();
  }

  private static Header header(String number, String id, String date, String turnoverDate) {
    Header header = Header.of(number, id, LocalDate.parse(date));
    return turnoverDate == null ? header : header.withTurnoverDate(LocalDate.parse(turnoverDate));
  }

  private static Payment cash() {
    return Payment.of(PaymentType.P_10);
  }

  private static Payment card() {
    return Payment.of(PaymentType.P_11);
  }

  private static Payment noTypeStated() {
    return Payment.of(null);
  }

  private static Document.Builder ordinary100(String number, String id, String turnoverDate) {
    return Document.builder(DocumentKind.INVOICE)
        .header(header(number, id, "2026-10-21", turnoverDate))
        .seller(sampleTaxpayer())
        .buyer(sampleTaxpayer())
        .payment(cash());
  }

  // ---- Kind 100, the ordinary document and the features around it ------------------------------

  /**
   * UJP's examples of kind 100 print no request timestamp (the bare body, or a document with a
   * reason beside it), so the timestamp of their goldens is this library's own choice.
   */
  public static final LocalDateTime UNPRINTED_TIMESTAMP =
      LocalDateTime.parse("2026-10-21T10:00:00");

  /** An ordinary invoice: one DDV-A line of 423.73. */
  public static Document invoice() {
    return ordinary100("100-1001/2026", "1001", "2026-10-06").line(testItem("423.73")).build();
  }

  /**
   * Two VAT groups: a DDV-A line of 423.73 and a DDV-B line of 130, whose gross of 636.5 rounds
   * half-up to 637 (banker's rounding would give 636).
   */
  public static Document multiItemInvoice() {
    return ordinary100("100-1001/2026", "1001", "2026-10-06")
        .line(testItem("423.73"))
        .line(
            Line.builder()
                .sku("000000000000000000000000000102")
                .senderCode("ART-002")
                .description("ПРИМЕР АРТИКЛ 2")
                .unit("литар")
                .quantity("1")
                .unitPrice("130")
                .standardRate(VatGroup.DDV_B)
                .build())
        .build();
  }

  /**
   * A reference of type SYS to an e-invoice. UJP's primer prints the name "Фактура" for the type;
   * the code list's name is "Од систем", which is what this library writes.
   */
  public static Document invoiceWithReference() {
    return ordinary100("100-1001/2026", "1001", "2026-10-06")
        .reference(
            new Reference(
                RefDocumentType.SYS, LocalDate.parse("2026-10-21"), EUID_OF_THE_REFERENCED))
        .line(testItem("423.73"))
        .build();
  }

  /**
   * 15 off the unit price. UJP's primer also prints docGlobalDiscountAmount, which no table
   * documents and the library does not write.
   */
  public static Document invoiceWithDiscount() {
    return ordinary100("100-1001/2026", "1001", "2026-10-06")
        .line(testItemBuilder("423.73").unitDiscount("15").build())
        .build();
  }

  /** A docAmountIncrease of 120 on the amount to pay. */
  public static Document invoiceWithIncrease() {
    return ordinary100("100-1001/2026", "1001", "2026-10-06")
        .adjustments(new Adjustments(new BigDecimal("120"), null))
        .line(testItem("423.73"))
        .build();
  }

  /** A docAmountDecrease of 120 off the amount to pay. */
  public static Document invoiceWithDecrease() {
    return ordinary100("100-1001/2026", "1001", "2026-10-06")
        .adjustments(new Adjustments(null, new BigDecimal("120")))
        .line(testItem("423.73"))
        .build();
  }

  /** One document attribute. */
  public static Document invoiceWithDocumentAttribute() {
    return ordinary100("100-1001/2026", "1001", "2026-10-06")
        .attribute(new Attribute("Пример атрибут", "123", AttributeType.STR))
        .line(testItem("423.73"))
        .build();
  }

  /** One attribute on the line. */
  public static Document invoiceWithLineAttribute() {
    return ordinary100("100-1001/2026", "1001", "2026-10-06")
        .line(
            testItemBuilder("423.73")
                .attributes(List.of(new Attribute("Пример атрибут", "10", AttributeType.STR)))
                .build())
        .build();
  }

  // ---- Kind 100, storno and correction --------------------------------------------------------

  /** The invoice the storno voids. */
  public static Document stornoOriginal() {
    return Document.builder(DocumentKind.INVOICE)
        .header(header("100-1002/2026", "1002", "2026-10-21", "2026-10-21"))
        .seller(sampleTaxpayer())
        .buyer(sampleTaxpayer())
        .payment(noTypeStated())
        .line(wirelessMouse())
        .build();
  }

  /** The storno of {@link #stornoOriginal()}: the quantity is -1 and every total is negative. */
  public static Document invoiceStorno() {
    return Document.builder(DocumentKind.INVOICE)
        .header(header("100-1003/2026", "1003", "2026-10-21", "2026-10-21"))
        .mode(new Mode.Storno(VoidReason.S_1, "test"))
        .reference(
            new Reference(RefDocumentType.ST, LocalDate.parse("2026-10-21"), EUID_OF_THE_STORNOED))
        .seller(sampleTaxpayer())
        .buyer(sampleTaxpayer())
        .payment(noTypeStated())
        .line(wirelessMouse())
        .build();
  }

  /** The invoice the correction replaces. */
  public static Document correctionOriginal() {
    return Document.builder(DocumentKind.INVOICE)
        .header(header("100-1004/2026", "1004", "2026-10-21", "2026-10-21"))
        .seller(sampleTaxpayer())
        .buyer(sampleTaxpayer())
        .payment(cash())
        .line(testItem("423.73"))
        .build();
  }

  /** The replacement of {@link #correctionOriginal()} with the quantity corrected to 4. */
  public static Document invoiceCorrection() {
    return Document.builder(DocumentKind.INVOICE)
        .header(header("100-1005/2026", "1005", "2026-10-21", "2026-10-21"))
        .mode(new Mode.Correction(CorrectionReason.C02, "test"))
        .reference(
            new Reference(RefDocumentType.KR, LocalDate.parse("2026-10-21"), EUID_OF_THE_CORRECTED))
        .seller(sampleTaxpayer())
        .buyer(sampleTaxpayer())
        .payment(cash())
        .line(testItemBuilder("423.73").quantity("4").build())
        .build();
  }

  // ---- 110, 120, 130, 310 ---------------------------------------------------------------------

  /**
   * UJP's 110, 120 and 130 examples are the bare body with no requestTimestamp, so the timestamp of
   * their goldens is this library's own choice.
   */
  public static final LocalDateTime BODY_ONLY_TIMESTAMP =
      LocalDateTime.parse("2026-08-12T10:00:00");

  /** A credit note, kind 110. */
  public static Document creditNote() {
    return Document.builder(DocumentKind.CREDIT_NOTE)
        .header(header("110-2001/2026", "2001", "2026-08-12", null))
        .seller(sampleTaxpayer())
        .buyer(sampleTaxpayer())
        .line(testItem("712"))
        .build();
  }

  /** A debit note, kind 120. */
  public static Document debitNote() {
    return Document.builder(DocumentKind.DEBIT_NOTE)
        .header(header("120-2002/2026", "2002", "2026-08-12", null))
        .seller(sampleTaxpayer())
        .buyer(sampleTaxpayer())
        .line(testItem("712"))
        .build();
  }

  /** An advance invoice, kind 130. */
  public static Document advanceInvoice() {
    return Document.builder(DocumentKind.ADVANCE_INVOICE)
        .header(header("130-2003/2026", "2003", "2026-08-12", null))
        .seller(sampleTaxpayer())
        .buyer(sampleTaxpayer())
        .payment(card())
        .line(testItem("712"))
        .build();
  }

  /** The timestamp UJP's 310 example prints, kept for the 310 golden. */
  public static final LocalDateTime CASH_TIMESTAMP = LocalDateTime.parse("2026-09-01T12:07:55");

  /** An invoice for registered cash turnover, kind 310. */
  public static Document cashTurnover() {
    return Document.builder(DocumentKind.CASH_TURNOVER)
        .header(header("310-3001/2026", "3001", "2026-09-01", "2026-09-01"))
        .seller(sampleTaxpayer())
        .buyer(sampleTaxpayer())
        .payment(card())
        .line(testItem("423.73"))
        .build();
  }

  /**
   * The kind-170 document, which UJP's primer has no example of ({@code DocumentKind} records why):
   * the taxpayer sells one test item to a private buyer known by name, address and email. Both
   * suites pin its output in {@code natural-person-invoice.json}.
   */
  public static Document naturalPersonInvoice() {
    return Document.builder(DocumentKind.NATURAL_PERSON_INVOICE)
        .header(header("170-1006/2026", "1006", "2026-10-21", "2026-10-06"))
        .seller(sampleTaxpayer())
        .buyer(
            Party.naturalPerson("Ана Петровска", new Address("ИЛИНДЕНСКА", "5", "6000", "ОХРИД"))
                .withEmail("ana.petrovska@example.mk"))
        .line(testItem("423.73"))
        .build();
  }
}
