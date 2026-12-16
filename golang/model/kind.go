package model

// DocumentKind is a document kind this library ships rules for, each with the code UJP gives it and the rules its
// type page states. The pages are near copies with silent drift, so a rule is stated per kind rather than
// assumed to carry across. Kinds beyond this set (200, 220, ...) are a new constant when one is needed, not a new
// type. The zero DocumentKind is none.
//
// Rules are read from the pages as of 2026-10-14 (110, 120, 130, 170, 310) and 2026-10-16 (100), the 170 page
// read again unchanged on 2026-10-25. The UJP code of each field is cited in DocumentValidationError messages,
// and the conflicts between a page and its own example are listed in specification-status.
type DocumentKind int

const (
	Invoice DocumentKind = iota + 1
	CreditNote
	DebitNote
	AdvanceInvoice
	// NaturalPersonInvoice is the invoice to a natural person. Its own page prints the code as "????"; 170 is
	// the code /json-struktura's list of document types gives it, as the page's own address does.
	//
	// ProvisionalSpec: the 170 page prints its docType code as "????"; 170 is taken from /json-struktura's
	// document-type list. No 170 example exists in any obtained document.
	NaturalPersonInvoice
	CashTurnover
)

// DocumentKinds lists every kind, in the order of their codes.
func DocumentKinds() []DocumentKind {
	return []DocumentKind{Invoice, CreditNote, DebitNote, AdvanceInvoice, NaturalPersonInvoice, CashTurnover}
}

// Code is UJP01-01, e.g. 100.
func (k DocumentKind) Code() string {
	switch k {
	case Invoice:
		return "100"
	case CreditNote:
		return "110"
	case DebitNote:
		return "120"
	case AdvanceInvoice:
		return "130"
	case NaturalPersonInvoice:
		return "170"
	case CashTurnover:
		return "310"
	}
	return "null"
}

// UjpName is UJP01-02, the name the code list gives the kind, e.g. Фактура.
func (k DocumentKind) UjpName() string {
	switch k {
	case Invoice:
		return "Фактура"
	case CreditNote:
		return "Книжно одобрение"
	case DebitNote:
		return "Книжно задолжение"
	case AdvanceInvoice:
		return "Авансна фактура"
	case NaturalPersonInvoice:
		return "Фактура кон физичко лице"
	case CashTurnover:
		return "Фактура за регистриран готовински промет"
	}
	return ""
}

// String is the kind's Java constant name, e.g. INVOICE.
func (k DocumentKind) String() string {
	switch k {
	case Invoice:
		return "INVOICE"
	case CreditNote:
		return "CREDIT_NOTE"
	case DebitNote:
		return "DEBIT_NOTE"
	case AdvanceInvoice:
		return "ADVANCE_INVOICE"
	case NaturalPersonInvoice:
		return "NATURAL_PERSON_INVOICE"
	case CashTurnover:
		return "CASH_TURNOVER"
	}
	return "null"
}

// RequiresTurnoverDate is true where UJP01-06 is mandatory: 100, 170 and 310. It has no row on 110, 120 and 130.
func (k DocumentKind) RequiresTurnoverDate() bool {
	return k == Invoice || k == NaturalPersonInvoice || k == CashTurnover
}

// BillsNaturalPerson is true for 170 alone. Its page's buyer group has a name, an address and an email and
// nothing else: no country, tax number, VAT number, subsidiary or contact (UJP05-06, UJP05-07, UJP05-12). It is
// the one kind whose buyer is a natural person, and the only one a natural person may be the buyer of.
func (k DocumentKind) BillsNaturalPerson() bool {
	return k == NaturalPersonInvoice
}

// RequiresReferences reports the marker of UJP02-01, mandatory on 110 and 120 and optional on the others. The
// model does not refuse an empty list on 110 or 120: the 110 and 120 examples send [], and the page's own note
// makes the four sub-fields conditional on a reference being used at all.
//
// ProvisionalSpec: UJP02-01 is З on 110 and 120 but their examples (unchanged from 08.10 to 21.10) send an empty
// docReferences; the model reports the marker and does not enforce it.
func (k DocumentKind) RequiresReferences() bool {
	return k == CreditNote || k == DebitNote
}

// AllowsPayment is false for 110 and 120, which have no payment group (UJP10) in their table or example, and for
// 170, which has none in its table.
//
// ProvisionalSpec: 170 has no example, so its missing payment group rests on its table alone.
func (k DocumentKind) AllowsPayment() bool {
	return k != CreditNote && k != DebitNote && k != NaturalPersonInvoice
}

// ListsVatTotals is false for 170 alone: the VAT totals group (UJP09) is on every table but 170's, whose page
// lists the per-line VAT (UJP07-12 to UJP07-19) and the document's VAT amount (UJP08-04) and no breakdown by
// indicator.
//
// ProvisionalSpec: 170 has no example, so its missing VAT totals group rests on its table alone.
func (k DocumentKind) ListsVatTotals() bool {
	return k != NaturalPersonInvoice
}

// RequiresPaymentType is true for 130 and 310, where UJP10-01 and UJP10-02 are ЗШ and ЗП; they are optional on
// 100.
func (k DocumentKind) RequiresPaymentType() bool {
	return k == AdvanceInvoice || k == CashTurnover
}

// AllowsAdvanceDeduction is true for 100 and 170, the only tables with UJP08-06 to UJP08-08.
func (k DocumentKind) AllowsAdvanceDeduction() bool {
	return k == Invoice || k == NaturalPersonInvoice
}

// AllowsAttributes is true for 100 alone: attribute groups (UJP07-26, UJP12-01) were added to 100 on 15.10 and
// to no other kind.
func (k DocumentKind) AllowsAttributes() bool {
	return k == Invoice
}

// ListsCurrencyRate is true for 130 and 310, which list UJP10-10 and UJP10-11. The 15.10 changelog removed them
// from 100, and 110 and 120 have no payment group.
func (k DocumentKind) ListsCurrencyRate() bool {
	return k == AdvanceInvoice || k == CashTurnover
}

// RequiresUnit is true for 130 and 310, where UJP07-07 is mandatory; it is optional on 100, 110 and 120.
func (k DocumentKind) RequiresUnit() bool {
	return k == AdvanceInvoice || k == CashTurnover
}

// DocIDMaxLength is UJP01-11's length: 30, and 12 on 310.
func (k DocumentKind) DocIDMaxLength() int {
	if k == CashTurnover {
		return 12
	}
	return 30
}

// PartyNameMaxLength is UJP03-06's and UJP05-06's: 150, and 80 on 310.
func (k DocumentKind) PartyNameMaxLength() int {
	if k == CashTurnover {
		return 80
	}
	return 150
}

// StreetMaxLength is UJP03-07-01's and UJP05-07-01's: 80, and 60 on 310.
func (k DocumentKind) StreetMaxLength() int {
	if k == CashTurnover {
		return 60
	}
	return 80
}

// StreetNumberMaxLength is UJP03-07-02's and UJP05-07-02's: 20, and 10 on 310.
func (k DocumentKind) StreetNumberMaxLength() int {
	if k == CashTurnover {
		return 10
	}
	return 20
}

// SubsidiaryNameMaxLength is UJP03-09's and UJP05-09's: 150, and 100 on 310.
func (k DocumentKind) SubsidiaryNameMaxLength() int {
	if k == CashTurnover {
		return 100
	}
	return 150
}
