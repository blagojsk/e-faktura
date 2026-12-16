package net.simonovski.efaktura.serialization;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import java.io.IOException;
import java.math.BigDecimal;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.LocalDate;
import java.time.LocalDateTime;
import java.util.Currency;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.stream.Stream;
import net.simonovski.efaktura.model.Document;
import net.simonovski.efaktura.model.DocumentKind;
import net.simonovski.efaktura.model.Payment;
import net.simonovski.efaktura.model.PaymentType;
import net.simonovski.efaktura.testsupport.DocumentFixtures;
import net.simonovski.efaktura.testsupport.UjpExamples;
import org.junit.jupiter.api.Test;

/**
 * {@link UjpJsonSerializer#summarize} reads back what {@code serialize} wrote. The summary is
 * compared with the values the model holds for the same document, so the wire names the reader uses
 * cannot drift from the ones the writer uses without a test failing.
 */
class UjpJsonSerializerSummaryTest {

  private static final LocalDateTime AT = LocalDateTime.of(2026, 10, 20, 9, 5, 0);

  private final UjpJsonSerializer serializer = new UjpJsonSerializer();

  /** Every document that has a golden, by its golden's name. */
  private static Map<String, Document> goldenDocuments() {
    Map<String, Document> documents = new LinkedHashMap<>();
    documents.put("advance-invoice.json", UjpExamples.advanceInvoice());
    documents.put("cash-turnover.json", UjpExamples.cashTurnover());
    documents.put("credit-note.json", UjpExamples.creditNote());
    documents.put("debit-note.json", UjpExamples.debitNote());
    documents.put("invoice-correction-original.json", UjpExamples.correctionOriginal());
    documents.put("invoice-correction.json", UjpExamples.invoiceCorrection());
    documents.put("invoice-decrease.json", UjpExamples.invoiceWithDecrease());
    documents.put("invoice-discount.json", UjpExamples.invoiceWithDiscount());
    documents.put("invoice-document-attribute.json", UjpExamples.invoiceWithDocumentAttribute());
    documents.put("invoice-increase.json", UjpExamples.invoiceWithIncrease());
    documents.put("invoice-line-attribute.json", UjpExamples.invoiceWithLineAttribute());
    documents.put("invoice-multi-item.json", UjpExamples.multiItemInvoice());
    documents.put("invoice-ordinary.json", UjpExamples.invoice());
    documents.put("invoice-reference.json", UjpExamples.invoiceWithReference());
    documents.put("invoice-storno-original.json", UjpExamples.stornoOriginal());
    documents.put("invoice-storno.json", UjpExamples.invoiceStorno());
    documents.put("natural-person-invoice.json", UjpExamples.naturalPersonInvoice());
    return documents;
  }

  private DocumentSummary summarized(Document document) {
    return serializer.summarize(serializer.serialize(document, AT));
  }

  private void assertSummaryMatchesModel(String name, Document document) {
    DocumentSummary summary = summarized(document);
    String currency =
        document.kind().allowsPayment() && document.payment() != null
            ? document.payment().currency().getCurrencyCode()
            : null;

    assertThat(summary.docType()).as(name + " docType").isEqualTo(document.kind().code());
    assertThat(summary.docNumber()).as(name + " docNumber").isEqualTo(document.header().number());
    assertThat(summary.docDate()).as(name + " docDate").isEqualTo(document.header().date());
    assertThat(summary.sellerTin()).as(name + " sellerTin").isEqualTo(document.seller().tin());
    assertThat(summary.buyerName()).as(name + " buyerName").isEqualTo(document.buyer().name());
    assertThat(summary.buyerTin()).as(name + " buyerTin").isEqualTo(document.buyer().tin());
    assertThat(summary.grossAmount())
        .as(name + " gross")
        .isEqualByComparingTo(document.totals().gross());
    assertThat(summary.finalAmount())
        .as(name + " final")
        .isEqualByComparingTo(document.totals().finalAmount());
    assertThat(summary.currency()).as(name + " currency").isEqualTo(currency);
    assertThat(summary.requestTimestamp()).as(name + " requestTimestamp").isEqualTo(AT);
  }

  @Test
  void everyGoldenDocumentSummarizesToTheValuesTheModelHolds() throws IOException {
    Map<String, Document> documents = goldenDocuments();
    try (Stream<Path> goldens = Files.list(Path.of("../testdata/golden"))) {
      assertThat(goldens.map(path -> path.getFileName().toString()))
          .as("a golden this test does not cover")
          .containsExactlyInAnyOrderElementsOf(documents.keySet());
    }

    documents.forEach(this::assertSummaryMatchesModel);
  }

  @Test
  void aStornoKeepsTheNegativeSignOfItsTotals() {
    Document storno = UjpExamples.invoiceStorno();
    DocumentSummary summary = summarized(storno);

    assertThat(summary.grossAmount()).isNegative();
    assertThat(summary.finalAmount()).isNegative();
    assertThat(summary.grossAmount()).isEqualByComparingTo(storno.totals().gross());
  }

  @Test
  void aCreditNoteHasNoPaymentGroupAndSoNoCurrency() {
    DocumentSummary summary = summarized(UjpExamples.creditNote());

    assertThat(summary.docType()).isEqualTo("110");
    assertThat(summary.currency()).isNull();
  }

  @Test
  void anInvoiceWithAPaymentNamesItsCurrency() {
    assertThat(summarized(UjpExamples.invoice()).currency()).isEqualTo("MKD");
    Payment euros =
        new Payment(
            PaymentType.P_12, null, null, null, null, null, null, Currency.getInstance("EUR"));
    Document document =
        DocumentFixtures.invoice()
            .payment(euros)
            .line(DocumentFixtures.consultingHour("1"))
            .build();

    assertThat(summarized(document).currency()).isEqualTo("EUR");
  }

  @Test
  void anInvoiceWithoutPaymentHasNoCurrencyEitherSinceThePayloadSaysNone() {
    Document document =
        DocumentFixtures.invoice().line(DocumentFixtures.consultingHour("1")).build();

    assertThat(summarized(document).currency()).isNull();
  }

  @Test
  void aNaturalPersonInvoiceHasNoBuyerTinAndNoCurrency() {
    Document document =
        Document.builder(DocumentKind.NATURAL_PERSON_INVOICE)
            .header(DocumentFixtures.header())
            .seller(DocumentFixtures.seller())
            .buyer(DocumentFixtures.naturalPersonBuyer())
            .line(DocumentFixtures.consultingHour("2"))
            .build();

    DocumentSummary summary = summarized(document);

    assertThat(summary.docType()).isEqualTo("170");
    assertThat(summary.buyerName()).isEqualTo("Ana Petrovska");
    assertThat(summary.buyerTin()).isNull();
    assertThat(summary.currency()).isNull();
    assertThat(summary.sellerTin()).isEqualTo(DocumentFixtures.seller().tin());
    assertThat(summary.docDate()).isEqualTo(DocumentFixtures.DATE);
    assertThat(summary.grossAmount()).isEqualByComparingTo(document.totals().gross());
  }

  @Test
  void theSummaryReadsTheBytesAndNotAnyDocument() {
    byte[] bytes = serializer.serialize(UjpExamples.invoice(), AT);
    String original = new String(bytes, StandardCharsets.UTF_8);
    String edited = original.replace("\"docGrossAmount\":500,", "\"docGrossAmount\":3000,");

    assertThat(edited).isNotEqualTo(original);
    assertThat(serializer.summarize(edited.getBytes(StandardCharsets.UTF_8)).grossAmount())
        .isEqualByComparingTo("3000");
  }

  @Test
  void aMemberTheMinimalEnvelopeLacksReadsAsNull() {
    DocumentSummary summary =
        summarize(
            "{\"requestTimestamp\":\"2026-01-05T12:00:00\",\"document\":{\"header\":{\"docType\":\"100\"}}}");

    assertThat(summary)
        .isEqualTo(
            new DocumentSummary(
                "100",
                null,
                null,
                null,
                null,
                null,
                null,
                null,
                null,
                LocalDateTime.parse("2026-01-05T12:00:00")));
  }

  @Test
  void aJsonNullReadsAsAnAbsentMember() {
    DocumentSummary summary =
        summarize(
            document(
                "\"header\":{\"docType\":\"100\",\"docDate\":null},"
                    + "\"seller\":null,\"docPayment\":null,\"docTotals\":{\"docGrossAmount\":null}"));

    assertThat(summary.docDate()).isNull();
    assertThat(summary.sellerTin()).isNull();
    assertThat(summary.currency()).isNull();
    assertThat(summary.grossAmount()).isNull();
  }

  @Test
  void aSummaryNeedsADocTypeAndATimestamp() {
    assertThatThrownBy(
            () -> new DocumentSummary(null, null, null, null, null, null, null, null, null, AT))
        .isInstanceOf(NullPointerException.class);
    assertThatThrownBy(
            () -> new DocumentSummary("100", null, null, null, null, null, null, null, null, null))
        .isInstanceOf(NullPointerException.class);
    assertThat(
            new DocumentSummary(
                    "100",
                    "1",
                    LocalDate.EPOCH,
                    "t",
                    "b",
                    null,
                    BigDecimal.ONE,
                    BigDecimal.TEN,
                    "MKD",
                    AT)
                .docType())
        .isEqualTo("100");
  }

  // ---- refusals ----

  @Test
  void bytesThatAreNotJsonAreRefused() {
    assertThatThrownBy(() -> summarize("this is not json"))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("not JSON");
    assertThatThrownBy(() -> summarize("{\"requestTimestamp\":"))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("not JSON");
    assertThatThrownBy(() -> summarize(""))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("not JSON");
  }

  @Test
  void bytesThatAreNotUtf8AreRefused() {
    assertThatThrownBy(() -> serializer.summarize(new byte[] {'{', (byte) 0xff, '}'}))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("UTF-8");
  }

  @Test
  void aTopLevelThatIsNotAnObjectIsRefused() {
    assertThatThrownBy(() -> summarize("[]"))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("not a JSON object");
    assertThatThrownBy(() -> summarize("\"text\""))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("not a JSON object");
  }

  @Test
  void aMissingOrMalformedRequestTimestampIsRefused() {
    assertThatThrownBy(() -> summarize("{\"document\":{\"header\":{\"docType\":\"100\"}}}"))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("requestTimestamp");
    assertThatThrownBy(
            () ->
                summarize(
                    "{\"requestTimestamp\":5,\"document\":{\"header\":{\"docType\":\"100\"}}}"))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("requestTimestamp");
    assertThatThrownBy(
            () ->
                summarize(
                    "{\"requestTimestamp\":\"yesterday\",\"document\":{\"header\":{\"docType\":\"100\"}}}"))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("requestTimestamp");
  }

  @Test
  void aMissingDocumentIsRefused() {
    assertThatThrownBy(() -> summarize("{\"requestTimestamp\":\"2026-01-05T12:00:00\"}"))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("'document'");
    assertThatThrownBy(
            () -> summarize("{\"requestTimestamp\":\"2026-01-05T12:00:00\",\"document\":[]}"))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("'document'");
  }

  @Test
  void aMissingDocTypeIsRefused() {
    assertThatThrownBy(() -> summarize(document("")))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("document.header.docType");
    assertThatThrownBy(() -> summarize(document("\"header\":{\"docNumber\":\"1\"}")))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("document.header.docType");
    assertThatThrownBy(() -> summarize(document("\"header\":{\"docType\":null}")))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("document.header.docType");
  }

  @Test
  void aMemberOfTheWrongTypeIsRefusedByName() {
    assertThatThrownBy(() -> summarize(document("\"header\":{\"docType\":100}")))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("document.header.docType");
    assertThatThrownBy(() -> summarize(document("\"header\":[]")))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("document.header");
    assertThatThrownBy(
            () -> summarize(document("\"header\":{\"docType\":\"100\",\"docDate\":\"soon\"}")))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("document.header.docDate");
    assertThatThrownBy(
            () ->
                summarize(
                    document(
                        "\"header\":{\"docType\":\"100\"},\"docTotals\":{\"docFinalAmount\":\"12\"}")))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("document.docTotals.docFinalAmount");
    assertThatThrownBy(
            () ->
                summarize(
                    document(
                        "\"header\":{\"docType\":\"100\"},\"buyer\":{\"buyerTin\":4057098765432}")))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("document.buyer.buyerTin");
  }

  @Test
  void aRepeatedMemberNameIsRefusedSoThatNoAmountIsShownThatTheGatewayReadsDifferently() {
    String once =
        new String(serializer.serialize(UjpExamples.invoice(), AT), StandardCharsets.UTF_8);
    String twice =
        once.replace("\"docGrossAmount\":500,", "\"docGrossAmount\":500,\"docGrossAmount\":1,");

    assertThat(twice).isNotEqualTo(once);
    assertThatThrownBy(() -> serializer.summarize(twice.getBytes(StandardCharsets.UTF_8)))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessageContaining("docGrossAmount");
  }

  @Test
  void aPayloadNestedBeyondTheStackIsRefusedAndDoesNotCrash() {
    String deep = "[".repeat(200_000);

    assertThatThrownBy(() -> serializer.summarize(deep.getBytes(StandardCharsets.UTF_8)))
        .isInstanceOf(IllegalArgumentException.class)
        .hasMessage("Not a payload this serializer wrote: nested too deeply to read");
  }

  @Test
  void aNullPayloadIsRefused() {
    assertThatThrownBy(() -> serializer.summarize(null)).isInstanceOf(NullPointerException.class);
  }

  @Test
  void theDefaultOfTheInterfaceCannotReadItsOutputBack() {
    Serializer writeOnly =
        new Serializer() {
          @Override
          public byte[] serialize(Document document, LocalDateTime requestTimestamp) {
            return new byte[0];
          }

          @Override
          public String contentType() {
            return "text/plain";
          }
        };

    assertThatThrownBy(() -> writeOnly.summarize(new byte[0]))
        .isInstanceOf(UnsupportedOperationException.class);
  }

  private DocumentSummary summarize(String json) {
    return serializer.summarize(json.getBytes(StandardCharsets.UTF_8));
  }

  private static String document(String members) {
    return "{\"requestTimestamp\":\"2026-01-05T12:00:00\",\"document\":{" + members + "}}";
  }
}
