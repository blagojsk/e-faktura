package net.simonovski.efaktura.testsupport;

import java.time.LocalDate;
import net.simonovski.efaktura.model.Address;
import net.simonovski.efaktura.model.Document;
import net.simonovski.efaktura.model.DocumentKind;
import net.simonovski.efaktura.model.Header;
import net.simonovski.efaktura.model.Line;
import net.simonovski.efaktura.model.Party;
import net.simonovski.efaktura.model.Payment;
import net.simonovski.efaktura.model.PaymentType;
import net.simonovski.efaktura.model.VatGroup;

/** Sample documents of invented parties, shared by the model, serializer and client tests. */
public final class DocumentFixtures {

  public static final LocalDate DATE = LocalDate.of(2026, 8, 28);

  private DocumentFixtures() {}

  public static Party seller() {
    return Party.company(
        "Seller Company DOOEL",
        "4030012345678",
        new Address("Bul. Partizanski Odredi", "1", "1000", "Skopje"));
  }

  public static Party buyer() {
    return Party.company(
        "Buyer Company DOO",
        "4057098765432",
        new Address("Ul. Makedonija", "10", "7000", "Bitola"));
  }

  public static Party naturalPersonBuyer() {
    return Party.naturalPerson(
        "Ana Petrovska", new Address("Ul. Ilindenska", "5", "6000", "Ohrid"));
  }

  /** The buyer a document of this kind takes: a natural person on a 170, a business elsewhere. */
  public static Party buyerFor(DocumentKind kind) {
    return kind.billsNaturalPerson() ? naturalPersonBuyer() : buyer();
  }

  public static Header header() {
    return Header.of("INV-2026-0001", "1", DATE).withTurnoverDate(DATE);
  }

  public static Line consultingHour(String quantity) {
    return Line.builder()
        .description("Consulting services")
        .unit("hour")
        .quantity(quantity)
        .unitPrice("100")
        .standardRate(VatGroup.DDV_A)
        .build();
  }

  /** The builder of an ordinary invoice with a seller, a buyer and a header, ready for lines. */
  public static Document.Builder invoice() {
    return Document.builder(DocumentKind.INVOICE).header(header()).seller(seller()).buyer(buyer());
  }

  /** An ordinary invoice of two consulting hours at 100 plus 18%. */
  public static Document simpleInvoice() {
    return invoice().payment(Payment.of(PaymentType.P_12)).line(consultingHour("2")).build();
  }
}
