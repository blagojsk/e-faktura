// Package testsupport holds the sample documents the model, serializer and transport tests share: the Go port
// of the Java suite's testsupport package. It is test code that tests in several packages import, so it is a
// package of its own; it is excluded from the coverage floor, as the Java test sources are not measured. Every
// fixture panics on a refusal, because a fixture that does not build is a broken test, not a case under test.
package testsupport

import (
	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/model"
)

// Must returns v, or panics with err.
func Must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// Date is the date of the sample documents of invented parties.
var Date = civil.DateOf(2026, 8, 28)

// Seller is the invented seller.
func Seller() model.Party {
	return Must(model.Company("Seller Company DOOEL", "4030012345678",
		Must(model.NewAddress("Bul. Partizanski Odredi", "1", "1000", "Skopje"))))
}

// Buyer is the invented business buyer.
func Buyer() model.Party {
	return Must(model.Company("Buyer Company DOO", "4057098765432",
		Must(model.NewAddress("Ul. Makedonija", "10", "7000", "Bitola"))))
}

// NaturalPersonBuyer is the invented private buyer, with an address.
func NaturalPersonBuyer() model.Party {
	return Must(model.NaturalPerson("Ana Petrovska", Must(model.NewAddress("Ul. Ilindenska", "5", "6000", "Ohrid"))))
}

// BuyerFor is the buyer a document of this kind takes: a natural person on a 170, a business elsewhere.
func BuyerFor(kind model.DocumentKind) model.Party {
	if kind.BillsNaturalPerson() {
		return NaturalPersonBuyer()
	}
	return Buyer()
}

// Header is the sample header, with the turnover date.
func Header() model.Header {
	return Must(model.NewHeader("INV-2026-0001", "1", Date)).WithTurnoverDate(Date)
}

// ConsultingHour is a line of consulting hours at 100 plus 18%.
func ConsultingHour(quantity string) model.Line {
	return Must(model.NewLineBuilder().
		Description("Consulting services").
		Unit("hour").
		Quantity(quantity).
		UnitPrice("100").
		StandardRate(model.DdvA).
		Build())
}

// Invoice is the builder of an ordinary invoice with a seller, a buyer and a header, ready for lines.
func Invoice() *model.DocumentBuilder {
	return model.NewDocumentBuilder(model.Invoice).
		Header(Header()).
		Seller(Seller()).
		Buyer(Buyer())
}

// SimpleInvoice is an ordinary invoice of two consulting hours at 100 plus 18%.
func SimpleInvoice() model.Document {
	return Must(Invoice().
		Payment(model.PaymentOf(model.P12)).
		Line(ConsultingHour("2")).
		Build())
}
