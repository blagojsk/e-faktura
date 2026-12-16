package model

import (
	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/internal/refusal"
)

// Currency is an ISO 4217 currency code, such as MKD or EUR.
type Currency string

// MKD is the Macedonian denar, the currency of every example.
const MKD Currency = "MKD"

// NewCurrency checks that code is an assigned ISO 4217 code, the list java.util.Currency holds: three upper-case
// Latin letters that name a currency, so a well-formed XXY is refused.
func NewCurrency(code string) (Currency, error) {
	if _, ok := iso4217[code]; !ok {
		return "", refusal.Argument("Not an ISO 4217 currency code: %q", code)
	}
	return Currency(code), nil
}

// Code is the ISO 4217 code.
func (c Currency) Code() string { return string(c) }

// Payment is how and when a document is paid (UJP10). The type is optional on a 100 and mandatory on 130 and
// 310; Document enforces that per kind. The currency defaults to MKD, the currency of every example. The zero
// Payment is none.
//
// ProvisionalSpec: an absent currency reads as MKD, the currency of every example; the tables mark the currency
// optional and say nothing about a default.
type Payment struct {
	typ                       PaymentType
	dueDays                   int
	hasDueDays                bool
	dueDate                   civil.Date
	terms, interest, discount string
	note                      string
	currency                  Currency
}

// PaymentFields is every field of a Payment, for NewPayment. A zero PaymentType, a nil DueDays, a zero date, ""
// and an empty Currency leave a field out; the currency then is MKD.
type PaymentFields struct {
	Type                      PaymentType
	DueDays                   *int
	DueDate                   civil.Date
	Terms, Interest, Discount string
	Note                      string
	Currency                  Currency
}

// NewPayment checks and returns a payment of every field.
func NewPayment(f PaymentFields) (Payment, error) {
	if f.Currency != "" {
		if _, err := NewCurrency(f.Currency.Code()); err != nil {
			return Payment{}, err
		}
	}
	var c check
	c.that(f.DueDays == nil || (*f.DueDays >= 0 && *f.DueDays <= 9999), "UJP10-03", "dueDays",
		"is a number of days from 0 to 9999")
	c.optional(f.Terms, "UJP10-05", "terms", 200)
	c.optional(f.Interest, "UJP10-06", "interest", 100)
	c.optional(f.Discount, "UJP10-07", "discount", 100)
	c.optional(f.Note, "UJP10-12", "note", 100)
	if c.err != nil {
		return Payment{}, c.err
	}
	p := Payment{typ: f.Type, dueDate: f.DueDate, terms: f.Terms, interest: f.Interest, discount: f.Discount,
		note: f.Note, currency: f.Currency}
	if f.DueDays != nil {
		p.dueDays, p.hasDueDays = *f.DueDays, true
	}
	if p.currency == "" {
		p.currency = MKD
	}
	return p, nil
}

// PaymentOf is a payment by this type (the zero PaymentType for none stated), in MKD, with nothing else stated.
func PaymentOf(typ PaymentType) Payment {
	return Payment{typ: typ, currency: MKD}
}

func (p Payment) Type() PaymentType { return p.typ }

// DueDays is the number of days to pay in, and whether one is stated.
func (p Payment) DueDays() (int, bool) { return p.dueDays, p.hasDueDays }
func (p Payment) DueDate() civil.Date  { return p.dueDate }
func (p Payment) Terms() string        { return p.terms }
func (p Payment) Interest() string     { return p.interest }
func (p Payment) Discount() string     { return p.discount }
func (p Payment) Note() string         { return p.note }
func (p Payment) Currency() Currency   { return p.currency }

// IsZero reports whether p is the zero Payment, which stands for none.
func (p Payment) IsZero() bool { return p == Payment{} }

// Mode is whether a document is an ordinary one (Ordinary), a storno of another (Storno), or a correction of
// another (Correction): the docStorno axis (UJP01-14: 0, 1, 2), independent of the document's kind. A storno
// names the original through a reference of type ST and a correction through one of type KR (changelog
// 22.10.2026), each with the original's EUID; Document requires the one that fits. A nil Mode is Ordinary.
//
// A storno is the one place a quantity is negative, and the model writes the sign: the caller describes the
// original's lines, so a caller cannot negate one line and forget another.
//
// ProvisionalSpec: docStorno has no row on the 110, 120 and 130 pages (their examples send 0); nothing says a
// storno or a correction is valid on them, and the model does not refuse one.
type Mode interface {
	isMode()
}

// Ordinary is a regular document (docStorno 0).
type Ordinary struct{}

// Storno is a new document with negative amounts that voids the one it references (docStorno 1).
type Storno struct {
	reason  VoidReason
	comment string
}

// Correction is a replacement document that corrects the one it references (docStorno 2).
type Correction struct {
	reason  CorrectionReason
	comment string
}

func (Ordinary) isMode()   {}
func (Storno) isMode()     {}
func (Correction) isMode() {}

// NewStorno checks and returns a storno; comment "" leaves it out.
func NewStorno(reason VoidReason, comment string) (Storno, error) {
	var c check
	c.present(!reason.IsZero(), "UJP01-14", "storno.reason")
	c.optional(comment, "UJP01-14", "storno.comment", 300)
	c.that(!reason.needsComment() || comment != "", "UJP01-14", "storno.comment",
		"is required for reason "+reason.Code()+": the code list asks for free text")
	if c.err != nil {
		return Storno{}, c.err
	}
	return Storno{reason: reason, comment: comment}, nil
}

func (s Storno) Reason() VoidReason { return s.reason }
func (s Storno) Comment() string    { return s.comment }

// NewCorrection checks and returns a correction; comment "" leaves it out.
func NewCorrection(reason CorrectionReason, comment string) (Correction, error) {
	var c check
	c.present(!reason.IsZero(), "UJP01-14", "correction.reason")
	c.optional(comment, "UJP01-14", "correction.comment", 300)
	c.that(!reason.needsComment() || comment != "", "UJP01-14", "correction.comment",
		"is required for reason "+reason.Code()+": the code list asks for free text")
	if c.err != nil {
		return Correction{}, c.err
	}
	return Correction{reason: reason, comment: comment}, nil
}

func (c Correction) Reason() CorrectionReason { return c.reason }
func (c Correction) Comment() string          { return c.comment }
