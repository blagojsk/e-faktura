package model_test

import (
	"testing"

	"github.com/blagojsk/e-faktura/golang/model"
)

func TestDocumentKind_eachKindCarriesItsCodeAndTheNameOfTheCodeList(t *testing.T) {
	rows := []struct {
		kind                model.DocumentKind
		constant, code, ujp string
	}{
		{model.Invoice, "INVOICE", "100", "Фактура"},
		{model.CreditNote, "CREDIT_NOTE", "110", "Книжно одобрение"},
		{model.DebitNote, "DEBIT_NOTE", "120", "Книжно задолжение"},
		{model.AdvanceInvoice, "ADVANCE_INVOICE", "130", "Авансна фактура"},
		{model.NaturalPersonInvoice, "NATURAL_PERSON_INVOICE", "170", "Фактура кон физичко лице"},
		{model.CashTurnover, "CASH_TURNOVER", "310", "Фактура за регистриран готовински промет"},
	}
	for _, row := range rows {
		t.Run(row.constant, func(t *testing.T) {
			if got := row.kind.String(); got != row.constant {
				t.Errorf("String() = %q, want %q", got, row.constant)
			}
			if got := row.kind.Code(); got != row.code {
				t.Errorf("Code() = %q, want %q", got, row.code)
			}
			if got := row.kind.UjpName(); got != row.ujp {
				t.Errorf("UjpName() = %q, want %q", got, row.ujp)
			}
		})
	}
}

func TestDocumentKind_theRulesAreTheOnesTheTypePagesState(t *testing.T) {
	rows := []struct {
		kind                                                                                    model.DocumentKind
		turnoverDate, references, payment, paymentType, advance, attributes, currencyRate, unit bool
	}{
		{model.Invoice, true, false, true, false, true, true, false, false},
		{model.CreditNote, false, true, false, false, false, false, false, false},
		{model.DebitNote, false, true, false, false, false, false, false, false},
		{model.AdvanceInvoice, false, false, true, true, false, false, true, true},
		{model.NaturalPersonInvoice, true, false, false, false, true, false, false, false},
		{model.CashTurnover, true, false, true, true, false, false, true, true},
	}
	for _, row := range rows {
		t.Run(row.kind.String(), func(t *testing.T) {
			check := func(name string, got, want bool) {
				t.Helper()
				if got != want {
					t.Errorf("%s = %v, want %v", name, got, want)
				}
			}
			check("RequiresTurnoverDate", row.kind.RequiresTurnoverDate(), row.turnoverDate)
			check("RequiresReferences", row.kind.RequiresReferences(), row.references)
			check("AllowsPayment", row.kind.AllowsPayment(), row.payment)
			check("RequiresPaymentType", row.kind.RequiresPaymentType(), row.paymentType)
			check("AllowsAdvanceDeduction", row.kind.AllowsAdvanceDeduction(), row.advance)
			check("AllowsAttributes", row.kind.AllowsAttributes(), row.attributes)
			check("ListsCurrencyRate", row.kind.ListsCurrencyRate(), row.currencyRate)
			check("RequiresUnit", row.kind.RequiresUnit(), row.unit)
		})
	}
}

func TestDocumentKind_only310IsShorterThanTheOthers(t *testing.T) {
	for _, kind := range model.DocumentKinds() {
		t.Run(kind.String(), func(t *testing.T) {
			pick := func(cash, other int) int {
				if kind == model.CashTurnover {
					return cash
				}
				return other
			}
			check := func(name string, got, want int) {
				t.Helper()
				if got != want {
					t.Errorf("%s = %d, want %d", name, got, want)
				}
			}
			check("DocIDMaxLength", kind.DocIDMaxLength(), pick(12, 30))
			check("PartyNameMaxLength", kind.PartyNameMaxLength(), pick(80, 150))
			check("StreetMaxLength", kind.StreetMaxLength(), pick(60, 80))
			check("StreetNumberMaxLength", kind.StreetNumberMaxLength(), pick(10, 20))
			check("SubsidiaryNameMaxLength", kind.SubsidiaryNameMaxLength(), pick(100, 150))
		})
	}
}

func TestDocumentKind_only170BillsANaturalPersonAndListsNoVatTotals(t *testing.T) {
	for _, kind := range model.DocumentKinds() {
		t.Run(kind.String(), func(t *testing.T) {
			naturalPerson := kind == model.NaturalPersonInvoice
			if got := kind.BillsNaturalPerson(); got != naturalPerson {
				t.Errorf("BillsNaturalPerson = %v, want %v", got, naturalPerson)
			}
			if got := kind.ListsVatTotals(); got != !naturalPerson {
				t.Errorf("ListsVatTotals = %v, want %v", got, !naturalPerson)
			}
		})
	}
}

func TestDocumentKind_thereAreSixKinds(t *testing.T) {
	if got := len(model.DocumentKinds()); got != 6 {
		t.Errorf("DocumentKinds() has %d kinds, want 6", got)
	}
}

// TestGo_documentKindZeroValueIsNone: the zero DocumentKind stands for none and names nothing.
func TestGo_documentKindZeroValueIsNone(t *testing.T) {
	var none model.DocumentKind
	if none.Code() != "null" || none.String() != "null" || none.UjpName() != "" {
		t.Errorf("zero kind = %q, %q, %q", none.Code(), none.String(), none.UjpName())
	}
}
