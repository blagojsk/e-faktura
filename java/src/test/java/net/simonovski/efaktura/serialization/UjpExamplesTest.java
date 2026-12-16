package net.simonovski.efaktura.serialization;

import static org.assertj.core.api.Assertions.assertThat;

import java.io.IOException;
import java.io.InputStream;
import java.io.UncheckedIOException;
import java.math.BigDecimal;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.LocalDate;
import java.time.LocalDateTime;
import java.util.List;
import net.simonovski.efaktura.internal.json.JsonBoolean;
import net.simonovski.efaktura.internal.json.JsonNull;
import net.simonovski.efaktura.internal.json.JsonObject;
import net.simonovski.efaktura.internal.json.JsonParser;
import net.simonovski.efaktura.model.Document;
import net.simonovski.efaktura.model.DocumentKind;
import net.simonovski.efaktura.model.DocumentTotals;
import net.simonovski.efaktura.model.Header;
import net.simonovski.efaktura.model.Line;
import net.simonovski.efaktura.model.TaxIndicators;
import net.simonovski.efaktura.model.VatGroup;
import net.simonovski.efaktura.model.VatTotal;
import net.simonovski.efaktura.testsupport.UjpExamples;
import org.junit.jupiter.api.Nested;
import org.junit.jupiter.api.Test;

/**
 * Synthetic worked examples, one per document kind and mode and per feature UJP's primer covers,
 * built through this library's model. Each example has two assertions: every amount the model
 * derives equals the number computed independently under the library's rounding rules, and the
 * serialized document equals a golden file this library produced.
 *
 * <p>The goldens are this library's output, not UJP's JSON: they differ from UJP's examples in the
 * members the library leaves out as undocumented and in the ones the type tables add (see {@link
 * Differences} and docs/specification-status.md). The 0.1.0 byte-for-byte guarantee ended with the
 * model. Regenerate a golden deliberately, after reading the diff: {@code ./mvnw test
 * -Dgolden.regenerate=true}.
 */
class UjpExamplesTest {

  private static final UjpJsonSerializer SERIALIZER = new UjpJsonSerializer();

  /** The expected amounts of one line: unit price after discount, unit VAT, and the four totals. */
  private record ExpectedLine(
      String unitPriceAfterDiscount,
      String unitVat,
      String totalBeforeDiscount,
      String total,
      String totalVat,
      String totalWithVat) {}

  /** The expected docTotals; an increase or decrease the example does not carry is 0. */
  private record ExpectedTotals(
      String net,
      String discount,
      String netAfterDiscount,
      String vat,
      String gross,
      String grossRounded,
      String advance,
      String increase,
      String decrease,
      String finalAmount) {}

  /** The expected amounts of one vatTotals entry. */
  private record ExpectedVat(
      String indicator, String percent, String taxable, String vat, String total) {}

  @Test
  void invoiceOrdinary() {
    // An ordinary invoice: 423.73 plus 76.27 VAT is 500.
    verify(
        UjpExamples.invoice(),
        UjpExamples.UNPRINTED_TIMESTAMP,
        "invoice-ordinary.json",
        List.of(new ExpectedLine("423.73", "76.2714", "423.73", "423.73", "76.2714", "500.0014")),
        new ExpectedTotals("423.73", "0", "423.73", "76.27", "500", "500", "0", "0", "0", "500"),
        List.of(new ExpectedVat("DDV-A", "18", "423.73", "76.27", "500")));
  }

  @Test
  void multiItemInvoice() {
    // Two groups. The gross is 636.5 from an unrounded 636.5014; half-up rounds it to 637,
    // banker's rounding would give 636.
    verify(
        UjpExamples.multiItemInvoice(),
        UjpExamples.UNPRINTED_TIMESTAMP,
        "invoice-multi-item.json",
        List.of(
            new ExpectedLine("423.73", "76.2714", "423.73", "423.73", "76.2714", "500.0014"),
            new ExpectedLine("130", "6.5", "130", "130", "6.5", "136.5")),
        new ExpectedTotals("553.73", "0", "553.73", "82.77", "636.5", "637", "0", "0", "0", "637"),
        List.of(
            new ExpectedVat("DDV-A", "18", "423.73", "76.27", "500"),
            new ExpectedVat("DDV-B", "5", "130", "6.5", "136.5")));
  }

  @Test
  void invoiceWithReference() {
    // One reference of type SYS; the amounts are those of the ordinary invoice.
    verify(
        UjpExamples.invoiceWithReference(),
        UjpExamples.UNPRINTED_TIMESTAMP,
        "invoice-reference.json",
        List.of(new ExpectedLine("423.73", "76.2714", "423.73", "423.73", "76.2714", "500.0014")),
        new ExpectedTotals("423.73", "0", "423.73", "76.27", "500", "500", "0", "0", "0", "500"),
        List.of(new ExpectedVat("DDV-A", "18", "423.73", "76.27", "500")));
  }

  @Test
  void invoiceWithDiscount() {
    // 15 off the unit price; the net is taken before it, the VAT after it.
    verify(
        UjpExamples.invoiceWithDiscount(),
        UjpExamples.UNPRINTED_TIMESTAMP,
        "invoice-discount.json",
        List.of(new ExpectedLine("408.73", "73.5714", "423.73", "408.73", "73.5714", "482.3014")),
        new ExpectedTotals("423.73", "15", "408.73", "73.57", "482.3", "482", "0", "0", "0", "482"),
        List.of(new ExpectedVat("DDV-A", "18", "408.73", "73.57", "482.3")));
  }

  @Test
  void invoiceWithIncreaseOfTheAmountToPay() {
    // 500 + 120 = 620, and the VAT base does not move.
    verify(
        UjpExamples.invoiceWithIncrease(),
        UjpExamples.UNPRINTED_TIMESTAMP,
        "invoice-increase.json",
        List.of(new ExpectedLine("423.73", "76.2714", "423.73", "423.73", "76.2714", "500.0014")),
        new ExpectedTotals("423.73", "0", "423.73", "76.27", "500", "500", "0", "120", "0", "620"),
        List.of(new ExpectedVat("DDV-A", "18", "423.73", "76.27", "500")));
  }

  @Test
  void invoiceWithDecreaseOfTheAmountToPay() {
    // 500 - 120 = 380.
    verify(
        UjpExamples.invoiceWithDecrease(),
        UjpExamples.UNPRINTED_TIMESTAMP,
        "invoice-decrease.json",
        List.of(new ExpectedLine("423.73", "76.2714", "423.73", "423.73", "76.2714", "500.0014")),
        new ExpectedTotals("423.73", "0", "423.73", "76.27", "500", "500", "0", "0", "120", "380"),
        List.of(new ExpectedVat("DDV-A", "18", "423.73", "76.27", "500")));
  }

  @Test
  void invoiceWithADocumentAttribute() {
    // One STR attribute; the amounts are those of the ordinary invoice.
    verify(
        UjpExamples.invoiceWithDocumentAttribute(),
        UjpExamples.UNPRINTED_TIMESTAMP,
        "invoice-document-attribute.json",
        List.of(new ExpectedLine("423.73", "76.2714", "423.73", "423.73", "76.2714", "500.0014")),
        new ExpectedTotals("423.73", "0", "423.73", "76.27", "500", "500", "0", "0", "0", "500"),
        List.of(new ExpectedVat("DDV-A", "18", "423.73", "76.27", "500")));
  }

  @Test
  void invoiceWithALineAttribute() {
    // One STR attribute on the line.
    verify(
        UjpExamples.invoiceWithLineAttribute(),
        UjpExamples.UNPRINTED_TIMESTAMP,
        "invoice-line-attribute.json",
        List.of(new ExpectedLine("423.73", "76.2714", "423.73", "423.73", "76.2714", "500.0014")),
        new ExpectedTotals("423.73", "0", "423.73", "76.27", "500", "500", "0", "0", "0", "500"),
        List.of(new ExpectedVat("DDV-A", "18", "423.73", "76.27", "500")));
  }

  @Test
  void stornoOriginal() {
    // 49.5482 on the line, 49.55 in the gross, 50 rounded.
    verify(
        UjpExamples.stornoOriginal(),
        UjpExamples.UNPRINTED_TIMESTAMP,
        "invoice-storno-original.json",
        List.of(new ExpectedLine("41.99", "7.5582", "41.99", "41.99", "7.5582", "49.5482")),
        new ExpectedTotals("41.99", "0", "41.99", "7.56", "49.55", "50", "0", "0", "0", "50"),
        List.of(new ExpectedVat("DDV-A", "18", "41.99", "7.56", "49.55")));
  }

  @Test
  void invoiceStorno() {
    // The quantity is -1, the unit values stay positive, every total is negative.
    verify(
        UjpExamples.invoiceStorno(),
        UjpExamples.UNPRINTED_TIMESTAMP,
        "invoice-storno.json",
        List.of(new ExpectedLine("41.99", "7.5582", "-41.99", "-41.99", "-7.5582", "-49.5482")),
        new ExpectedTotals("-41.99", "0", "-41.99", "-7.56", "-49.55", "-50", "0", "0", "0", "-50"),
        List.of(new ExpectedVat("DDV-A", "18", "-41.99", "-7.56", "-49.55")));
  }

  @Test
  void correctionOriginal() {
    // The invoice the correction replaces.
    verify(
        UjpExamples.correctionOriginal(),
        UjpExamples.UNPRINTED_TIMESTAMP,
        "invoice-correction-original.json",
        List.of(new ExpectedLine("423.73", "76.2714", "423.73", "423.73", "76.2714", "500.0014")),
        new ExpectedTotals("423.73", "0", "423.73", "76.27", "500", "500", "0", "0", "0", "500"),
        List.of(new ExpectedVat("DDV-A", "18", "423.73", "76.27", "500")));
  }

  @Test
  void invoiceCorrection() {
    // A replacement document, the quantity corrected to 4. 305.0856 on the line is 305.09 in the
    // totals and 1694.92 + 305.09 = 2000.01 in the gross, which is rounded to 2000.
    verify(
        UjpExamples.invoiceCorrection(),
        UjpExamples.UNPRINTED_TIMESTAMP,
        "invoice-correction.json",
        List.of(
            new ExpectedLine("423.73", "76.2714", "1694.92", "1694.92", "305.0856", "2000.0056")),
        new ExpectedTotals(
            "1694.92", "0", "1694.92", "305.09", "2000.01", "2000", "0", "0", "0", "2000"),
        List.of(new ExpectedVat("DDV-A", "18", "1694.92", "305.09", "2000.01")));
  }

  @Test
  void creditNote() {
    // 712 plus 128.16 VAT is 840.16, rounded to 840.
    verify(
        UjpExamples.creditNote(),
        UjpExamples.BODY_ONLY_TIMESTAMP,
        "credit-note.json",
        List.of(new ExpectedLine("712", "128.16", "712", "712", "128.16", "840.16")),
        new ExpectedTotals("712", "0", "712", "128.16", "840.16", "840", "0", "0", "0", "840"),
        List.of(new ExpectedVat("DDV-A", "18", "712", "128.16", "840.16")));
  }

  @Test
  void debitNote() {
    // The same amounts as the credit note.
    verify(
        UjpExamples.debitNote(),
        UjpExamples.BODY_ONLY_TIMESTAMP,
        "debit-note.json",
        List.of(new ExpectedLine("712", "128.16", "712", "712", "128.16", "840.16")),
        new ExpectedTotals("712", "0", "712", "128.16", "840.16", "840", "0", "0", "0", "840"),
        List.of(new ExpectedVat("DDV-A", "18", "712", "128.16", "840.16")));
  }

  @Test
  void advanceInvoice() {
    // The same amounts as the credit note.
    verify(
        UjpExamples.advanceInvoice(),
        UjpExamples.BODY_ONLY_TIMESTAMP,
        "advance-invoice.json",
        List.of(new ExpectedLine("712", "128.16", "712", "712", "128.16", "840.16")),
        new ExpectedTotals("712", "0", "712", "128.16", "840.16", "840", "0", "0", "0", "840"),
        List.of(new ExpectedVat("DDV-A", "18", "712", "128.16", "840.16")));
  }

  @Test
  void cashTurnover() {
    // The amounts of the ordinary invoice: 500.0014 on the line and 500 in the totals.
    verify(
        UjpExamples.cashTurnover(),
        UjpExamples.CASH_TIMESTAMP,
        "cash-turnover.json",
        List.of(new ExpectedLine("423.73", "76.2714", "423.73", "423.73", "76.2714", "500.0014")),
        new ExpectedTotals("423.73", "0", "423.73", "76.27", "500", "500", "0", "0", "0", "500"),
        List.of(new ExpectedVat("DDV-A", "18", "423.73", "76.27", "500")));
  }

  @Test
  void naturalPersonInvoice() {
    // UJP's primer has no example of kind 170. The golden is shared with the Go suite.
    assertThat(serialize(UjpExamples.naturalPersonInvoice(), UjpExamples.UNPRINTED_TIMESTAMP))
        .isEqualTo(
            golden(
                "natural-person-invoice.json",
                serialize(UjpExamples.naturalPersonInvoice(), UjpExamples.UNPRINTED_TIMESTAMP)));
  }

  private static void verify(
      Document document,
      LocalDateTime timestamp,
      String golden,
      List<ExpectedLine> lines,
      ExpectedTotals totals,
      List<ExpectedVat> vatTotals) {
    assertDerivedAmounts(document, lines, totals, vatTotals);
    assertThat(serialize(document, timestamp))
        .isEqualTo(golden(golden, serialize(document, timestamp)));
  }

  private static void assertDerivedAmounts(
      Document document,
      List<ExpectedLine> lines,
      ExpectedTotals totals,
      List<ExpectedVat> vatTotals) {
    assertThat(document.effectiveLines()).hasSameSizeAs(lines);
    for (int index = 0; index < lines.size(); index++) {
      Line line = document.effectiveLines().get(index);
      ExpectedLine expected = lines.get(index);
      assertThat(line.unitPriceAfterDiscount())
          .as("unit price after discount")
          .isEqualByComparingTo(expected.unitPriceAfterDiscount());
      assertThat(line.unitVat()).as("unit VAT").isEqualByComparingTo(expected.unitVat());
      assertThat(line.totalBeforeDiscount())
          .as("total before discount")
          .isEqualByComparingTo(expected.totalBeforeDiscount());
      assertThat(line.total()).as("line total").isEqualByComparingTo(expected.total());
      assertThat(line.totalVat()).as("line VAT").isEqualByComparingTo(expected.totalVat());
      assertThat(line.totalWithVat())
          .as("line total with VAT")
          .isEqualByComparingTo(expected.totalWithVat());
    }
    DocumentTotals actual = document.totals();
    assertThat(actual.net()).as("docNetAmount").isEqualByComparingTo(totals.net());
    assertThat(actual.discount()).as("docDiscountAmount").isEqualByComparingTo(totals.discount());
    assertThat(actual.netAfterDiscount())
        .as("docNetAmountDisc")
        .isEqualByComparingTo(totals.netAfterDiscount());
    assertThat(actual.vat()).as("docVatAmount").isEqualByComparingTo(totals.vat());
    assertThat(actual.gross()).as("docGrossAmount").isEqualByComparingTo(totals.gross());
    assertThat(actual.grossRounded())
        .as("docGrossAmountR")
        .isEqualByComparingTo(totals.grossRounded());
    assertThat(actual.advanceAmount()).as("docAvansAmount").isEqualByComparingTo(totals.advance());
    assertThat(actual.increase()).as("docAmountIncrease").isEqualByComparingTo(totals.increase());
    assertThat(actual.decrease()).as("docAmountDecrease").isEqualByComparingTo(totals.decrease());
    assertThat(actual.finalAmount())
        .as("docFinalAmount")
        .isEqualByComparingTo(totals.finalAmount());
    List<VatTotal> actualVat = document.vatTotals();
    assertThat(actualVat).hasSameSizeAs(vatTotals);
    for (int index = 0; index < vatTotals.size(); index++) {
      VatTotal total = actualVat.get(index);
      ExpectedVat expected = vatTotals.get(index);
      assertThat(total.indicator().code()).isEqualTo(expected.indicator());
      assertThat(total.group().percent()).isEqualByComparingTo(expected.percent());
      assertThat(total.taxable()).as("vatTaxableAmount").isEqualByComparingTo(expected.taxable());
      assertThat(total.vat()).as("vatAmount").isEqualByComparingTo(expected.vat());
      assertThat(total.total()).as("vatTotalAmount").isEqualByComparingTo(expected.total());
    }
  }

  private static String serialize(Document document, LocalDateTime timestamp) {
    return new String(SERIALIZER.serialize(document, timestamp), StandardCharsets.UTF_8);
  }

  private static String golden(String name, String actual) {
    if (Boolean.getBoolean("golden.regenerate")) {
      try {
        Files.writeString(
            Path.of("../testdata/golden", name), actual + "\n", StandardCharsets.UTF_8);
      } catch (IOException e) {
        throw new UncheckedIOException(e);
      }
      return actual;
    }
    try (InputStream in = UjpExamplesTest.class.getResourceAsStream("/golden/" + name)) {
      if (in == null) {
        throw new IllegalStateException("Missing golden file: golden/" + name);
      }
      return new String(in.readAllBytes(), StandardCharsets.UTF_8).stripTrailing();
    } catch (IOException e) {
      throw new UncheckedIOException(e);
    }
  }

  /**
   * Where the output deliberately differs from UJP's own examples. Each assertion states what UJP's
   * primer prints, so the day a difference stops being deliberate this class says which one.
   */
  @Nested
  class Differences {

    private final List<Document> everyExample =
        List.of(
            UjpExamples.invoice(),
            UjpExamples.multiItemInvoice(),
            UjpExamples.invoiceWithReference(),
            UjpExamples.invoiceWithDiscount(),
            UjpExamples.invoiceWithIncrease(),
            UjpExamples.invoiceWithDecrease(),
            UjpExamples.invoiceWithDocumentAttribute(),
            UjpExamples.invoiceWithLineAttribute(),
            UjpExamples.stornoOriginal(),
            UjpExamples.invoiceStorno(),
            UjpExamples.correctionOriginal(),
            UjpExamples.invoiceCorrection(),
            UjpExamples.creditNote(),
            UjpExamples.debitNote(),
            UjpExamples.advanceInvoice(),
            UjpExamples.cashTurnover());

    private JsonObject root(Document document, LocalDateTime timestamp) {
      return (JsonObject) JsonParser.parse(serialize(document, timestamp));
    }

    private JsonObject document(Document document, LocalDateTime timestamp) {
      return root(document, timestamp).getObject("document");
    }

    private JsonObject firstItem(Document document) {
      return (JsonObject)
          document(document, UjpExamples.UNPRINTED_TIMESTAMP)
              .getArray("docItems")
              .items()
              .getFirst();
    }

    @Test
    void nothingUndocumentedIsWritten() {
      // Source, a trailing requestTimestamp, the *EinvoiceUser pair, the *EntityType pair (new in
      // the 21.10 correction), docGlobalDiscountAmount and docItemUnitItemDiscountAmount appear in
      // some examples and in no table; docItemHs appears in most examples and in no table.
      for (Document example : everyExample) {
        String json = serialize(example, UjpExamples.UNPRINTED_TIMESTAMP);
        assertThat(json)
            .doesNotContain(
                "\"source\"",
                "EinvoiceUser",
                "EntityType",
                "docGlobalDiscountAmount",
                "docItemUnitItemDiscountAmount",
                "docItemHs");
        assertThat(json.indexOf("requestTimestamp"))
            .isEqualTo(json.lastIndexOf("requestTimestamp"));
      }
    }

    @Test
    void theEnvelopeIsWrittenForEveryKindWhateverTheExampleOmits() {
      // The 21.10 examples print the bare body on 110, 120, 130 and the ordinary 100s, a document
      // with its
      // reason and no timestamp on the storno and the correction, and the full envelope on 310
      // alone. The
      // signed payload nests under document and carries the timestamp (D1), so every kind is
      // enveloped.
      for (Document example : everyExample) {
        LocalDateTime at = UjpExamples.UNPRINTED_TIMESTAMP;
        assertThat(root(example, at).members().keySet()).startsWith("requestTimestamp", "document");
        assertThat(root(example, at).getString("requestTimestamp"))
            .isEqualTo("2026-10-21T10:00:00");
      }
    }

    @Test
    void theReasonObjectIsABrotherOfDocumentAndOnlyTheOneThatApplies() {
      // UJP's storno and correction examples: voidReason on a storno, correctionReason on a
      // correction. The 310
      // example writes both as null on an ordinary document; the 100 examples write neither.
      assertThat(
              root(UjpExamples.invoiceStorno(), UjpExamples.UNPRINTED_TIMESTAMP).members().keySet())
          .containsExactly("requestTimestamp", "document", "voidReason");
      assertThat(
              root(UjpExamples.invoiceCorrection(), UjpExamples.UNPRINTED_TIMESTAMP)
                  .members()
                  .keySet())
          .containsExactly("requestTimestamp", "document", "correctionReason");
      assertThat(root(UjpExamples.cashTurnover(), UjpExamples.CASH_TIMESTAMP).members().keySet())
          .containsExactly("requestTimestamp", "document");
    }

    @Test
    void aStornoReferencesItsOriginalWithSTAndACorrectionWithKRAsThe21_10ExamplesPrintThem() {
      // UJP's storno and correction examples print docTypeRef ST / docNameRef "Сторно" and KR /
      // "Корекција", each with a UUID-shaped EUID and the date of the document.
      JsonObject storno =
          (JsonObject)
              document(UjpExamples.invoiceStorno(), UjpExamples.UNPRINTED_TIMESTAMP)
                  .getArray("docReferences")
                  .items()
                  .getFirst();
      JsonObject correction =
          (JsonObject)
              document(UjpExamples.invoiceCorrection(), UjpExamples.UNPRINTED_TIMESTAMP)
                  .getArray("docReferences")
                  .items()
                  .getFirst();

      assertThat(storno.getString("docTypeRef")).isEqualTo("ST");
      assertThat(storno.getString("docNameRef")).isEqualTo("Сторно");
      assertThat(storno.getString("docNumberRef"))
          .isEqualTo("01a00000-0000-7000-8000-000000000001");
      assertThat(storno.getString("docDateRef")).isEqualTo("2026-10-21");
      assertThat(correction.getString("docTypeRef")).isEqualTo("KR");
      assertThat(correction.getString("docNameRef")).isEqualTo("Корекција");
      assertThat(correction.getString("docNumberRef"))
          .isEqualTo("01a00000-0000-7000-8000-000000000002");
    }

    @Test
    void theReferenceNameIsTheCodeListsNotTheExamplesFreeWording() {
      // UJP's reference example prints docNameRef "Фактура" beside docTypeRef SYS; the code list
      // names SYS "Од систем" (D1, /reference-types). The table says the name is the type's
      // according to the list, so the library writes the list's, and the conflict stays open in
      // docs/specification-status.md.
      JsonObject reference =
          (JsonObject)
              document(UjpExamples.invoiceWithReference(), UjpExamples.UNPRINTED_TIMESTAMP)
                  .getArray("docReferences")
                  .items()
                  .getFirst();

      assertThat(reference.getString("docTypeRef")).isEqualTo("SYS");
      assertThat(reference.getString("docNameRef")).isEqualTo("Од систем").isNotEqualTo("Фактура");
      assertThat(reference.getString("docNumberRef"))
          .isEqualTo("01a00000-0000-7000-8000-000000000003");
    }

    @Test
    void aDiscountIsWrittenPerLineAndInTheDocumentDiscountNotAsAGlobalDiscount() {
      // UJP's discount example also prints docGlobalDiscountAmount and
      // docItemUnitItemDiscountAmount
      // 0, which no table documents. The 15.10 changelog spreads an invoice-level discount over the
      // lines and sends it per line, so the 15 is in docItemUnitDiscountAmount and
      // docDiscountAmount.
      Document discount = UjpExamples.invoiceWithDiscount();

      assertThat(firstItem(discount).getNumber("docItemUnitDiscountAmount"))
          .isEqualByComparingTo("15");
      assertThat(
              document(discount, UjpExamples.UNPRINTED_TIMESTAMP)
                  .getObject("docTotals")
                  .getNumber("docDiscountAmount"))
          .isEqualByComparingTo("15");
      assertThat(serialize(discount, UjpExamples.UNPRINTED_TIMESTAMP))
          .doesNotContain("docGlobalDiscountAmount");
    }

    @Test
    void lineAttributesAreWrittenOnlyOnTheLineThatHasThemAsThe21_10ExamplesDo() {
      // UJP's 100 examples: the attributes member is on the one line of the line-attributes example
      // and on no other line, while docAttributes is [] on every 100.
      assertThat(firstItem(UjpExamples.invoice()).members()).doesNotContainKey("attributes");
      assertThat(firstItem(UjpExamples.invoiceWithDocumentAttribute()).members())
          .doesNotContainKey("attributes");
      JsonObject attribute =
          (JsonObject)
              firstItem(UjpExamples.invoiceWithLineAttribute())
                  .getArray("attributes")
                  .items()
                  .getFirst();
      assertThat(attribute.getString("name")).isEqualTo("Пример атрибут");
      assertThat(attribute.getString("value")).isEqualTo("10");
      assertThat(attribute.getString("type")).isEqualTo("STR");
      assertThat(
              document(UjpExamples.invoice(), UjpExamples.UNPRINTED_TIMESTAMP)
                  .getArray("docAttributes")
                  .items())
          .isEmpty();
      JsonObject docAttribute =
          (JsonObject)
              document(UjpExamples.invoiceWithDocumentAttribute(), UjpExamples.UNPRINTED_TIMESTAMP)
                  .getArray("docAttributes")
                  .items()
                  .getFirst();
      assertThat(docAttribute.getString("value")).isEqualTo("123");
    }

    @Test
    void kind100WritesNoCurrencyDateOrRateAndBothCurrencyMembers() {
      // The 08.10 examples carried the date and the rate, the 15.10 changelog removed them from 100
      // and the
      // 21.10 examples no longer print them. They also print docCurrency alone, where the table
      // lists
      // docCurrencyCode (UJP10-09) too, which is written.
      JsonObject payment =
          document(UjpExamples.invoice(), UjpExamples.UNPRINTED_TIMESTAMP).getObject("docPayment");
      assertThat(payment.members()).doesNotContainKeys("docCurrencyDate", "docCurrencyExchRate");
      assertThat(payment.getString("docCurrency")).isEqualTo("MKD");
      assertThat(payment.getString("docCurrencyCode")).isEqualTo("MKD");
    }

    @Test
    void aPaymentWithoutATypeIsWrittenAsNulls() {
      // UJP's storno and its original print docPaymentTypeCode and docPaymentTypeDesc
      // as null.
      JsonObject payment =
          document(UjpExamples.invoiceStorno(), UjpExamples.UNPRINTED_TIMESTAMP)
              .getObject("docPayment");
      assertThat(payment.get("docPaymentTypeCode")).contains(JsonNull.INSTANCE);
      assertThat(payment.get("docPaymentTypeDesc")).contains(JsonNull.INSTANCE);
      assertThat(payment.getString("docCurrency")).isEqualTo("MKD");
    }

    @Test
    void kinds130And310WriteTheDocumentDateAndARateOfOne() {
      // UJP's 130 and 310 examples print both, and the tables of 130 and 310 list them.
      JsonObject advance =
          document(UjpExamples.advanceInvoice(), UjpExamples.BODY_ONLY_TIMESTAMP)
              .getObject("docPayment");
      assertThat(advance.getString("docCurrencyDate")).isEqualTo("2026-08-12");
      assertThat(advance.getNumber("docCurrencyExchRate")).isEqualByComparingTo("1");
      JsonObject cash =
          document(UjpExamples.cashTurnover(), UjpExamples.CASH_TIMESTAMP).getObject("docPayment");
      assertThat(cash.getString("docCurrencyDate")).isEqualTo("2026-09-01");
      assertThat(cash.getNumber("docCurrencyExchRate")).isEqualByComparingTo("1");
    }

    @Test
    void kinds110And120WriteNoPaymentGroup() {
      // Neither their tables nor their examples have one.
      assertThat(document(UjpExamples.creditNote(), UjpExamples.BODY_ONLY_TIMESTAMP).members())
          .doesNotContainKey("docPayment");
      assertThat(document(UjpExamples.debitNote(), UjpExamples.BODY_ONLY_TIMESTAMP).members())
          .doesNotContainKey("docPayment");
    }

    @Test
    void docAltIsAlwaysWrittenAsFalseUnlessSet() {
      // The tables mark it mandatory on all five kinds; the 21.10 examples of 100 all carry it, as
      // false,
      // and the 110, 120, 130 and 310 examples omit it.
      for (Document example :
          List.of(UjpExamples.invoice(), UjpExamples.creditNote(), UjpExamples.cashTurnover())) {
        JsonObject header = document(example, UjpExamples.UNPRINTED_TIMESTAMP).getObject("header");
        assertThat(header.get("docAlt")).contains(JsonBoolean.of(false));
      }
    }

    @Test
    void theNoteOfAStandardIndicatorIsNull() {
      // The 21.10 examples print null on every kind; the 08.10 examples of 100 expected "".
      JsonObject vat =
          (JsonObject)
              document(UjpExamples.invoice(), UjpExamples.UNPRINTED_TIMESTAMP)
                  .getArray("vatTotals")
                  .items()
                  .getFirst();
      assertThat(vat.get("vatTaxIndicatorNote")).contains(JsonNull.INSTANCE);
    }

    @Test
    void aNonStandardIndicatorsNoteComesFromTheCatalogueNotFromFreeText() {
      // UJP's earlier 08.10 multi-item example (superseded: the 21.10 one has no DDV-G line)
      // printed
      // "не е ДДВ обврзник" for its DDV-G line. The note is the snapshot's, and a caller who wants
      // other words constructs the TaxIndicator.
      Document zeroRated =
          Document.builder(DocumentKind.INVOICE)
              .header(
                  Header.of("100-1/2026", "1", LocalDate.parse("2026-10-21"))
                      .withTurnoverDate(LocalDate.parse("2026-10-21")))
              .seller(UjpExamples.invoice().seller())
              .buyer(UjpExamples.invoice().buyer())
              .line(
                  Line.builder()
                      .description("x")
                      .quantity("1")
                      .unitPrice("90")
                      .tax(VatGroup.DDV_G, TaxIndicators.SNAPSHOT_2026_08_27.get("DDV-G"))
                      .build())
              .build();
      JsonObject exempt =
          (JsonObject)
              document(zeroRated, UjpExamples.UNPRINTED_TIMESTAMP)
                  .getArray("vatTotals")
                  .items()
                  .getFirst();

      assertThat(exempt.getString("vatTaxIndicator")).isEqualTo("DDV-G");
      assertThat(exempt.getString("vatTaxIndicatorNote"))
          .isEqualTo("ДДВ не е пресметан согласно член 51 став 3 од ЗДДВ");
    }

    @Test
    void numbersCarryNoTrailingZeros() {
      // UJP's examples print whole numbers and short decimals such as 637, 636.5 and 482.3, never
      // 637.00 (changelog 19.10.2026 says ",00" for an MKD sum, which is how it is shown, not how
      // the JSON prints it); the model's scale-4 values would print 130.0000.
      JsonObject totals =
          document(UjpExamples.multiItemInvoice(), UjpExamples.UNPRINTED_TIMESTAMP)
              .getObject("docTotals");
      assertThat(serialize(UjpExamples.multiItemInvoice(), UjpExamples.UNPRINTED_TIMESTAMP))
          .contains(
              "\"docGrossAmount\":636.5,",
              "\"docGrossAmountR\":637,",
              "\"docFinalAmount\":637}",
              "\"docItemQty\":1,")
          .doesNotContain("637.0", "636.50", "130.0000");
      assertThat(serialize(UjpExamples.invoiceWithDiscount(), UjpExamples.UNPRINTED_TIMESTAMP))
          .contains("\"docGrossAmount\":482.3,", "\"docGrossAmountR\":482,");
      assertThat(totals.getNumber("docNetAmount")).isEqualByComparingTo(new BigDecimal("553.73"));
    }
  }
}
