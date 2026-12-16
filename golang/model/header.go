package model

import "github.com/blagojsk/e-faktura/golang/civil"

// Header is the general information of a document (UJP01). The rules that depend on the document's kind (the
// turnover date, the length of the id, which indicator is valid) are checked by Document.
//
// AlternativeMode is a boolean here whatever the field is on the wire: the gateway's changelog types it Boolean
// (14.09), the type pages Integer (08.10), and every 21.10 example of 100 sends false. The zero Header is none.
type Header struct {
	number, id                string
	date, turnoverDate        civil.Date
	deliveryDate              civil.Date
	delivery                  string
	periodStart, periodEnd    civil.Date
	notes, headerText, footer string
	indicator                 DocIndicator
	alternativeMode           bool
}

// HeaderFields is every field of a Header, for NewHeaderOf. A zero date, "" and a zero indicator leave a field
// out.
type HeaderFields struct {
	Number, ID                    string
	Date, TurnoverDate            civil.Date
	DeliveryDate                  civil.Date
	Delivery                      string
	PeriodStart, PeriodEnd        civil.Date
	Notes, HeaderText, FooterText string
	Indicator                     DocIndicator
	AlternativeMode               bool
}

// NewHeader is a header of the three mandatory facts; the turnover date is added where the kind needs it.
func NewHeader(number, id string, date civil.Date) (Header, error) {
	return NewHeaderOf(HeaderFields{Number: number, ID: id, Date: date})
}

// NewHeaderOf checks and returns a header of every field.
func NewHeaderOf(f HeaderFields) (Header, error) {
	var c check
	c.required(f.Number, "UJP01-09", "number", 30)
	c.required(f.ID, "UJP01-11", "id", 30)
	c.present(!f.Date.IsZero(), "UJP01-03", "date")
	c.optional(f.Delivery, "UJP01-05", "delivery", 30)
	c.that(f.PeriodStart.IsZero() || f.PeriodEnd.IsZero() || !f.PeriodEnd.Before(f.PeriodStart), "UJP01-08",
		"periodEnd", "must not precede periodStart (UJP01-07)")
	c.optional(f.Notes, "UJP01-10", "notes", 300)
	c.optional(f.HeaderText, "UJP01-12", "headerText", 300)
	c.optional(f.FooterText, "UJP01-13", "footerText", 300)
	if c.err != nil {
		return Header{}, c.err
	}
	return Header{number: f.Number, id: f.ID, date: f.Date, turnoverDate: f.TurnoverDate,
		deliveryDate: f.DeliveryDate, delivery: f.Delivery, periodStart: f.PeriodStart, periodEnd: f.PeriodEnd,
		notes: f.Notes, headerText: f.HeaderText, footer: f.FooterText, indicator: f.Indicator,
		alternativeMode: f.AlternativeMode}, nil
}

// Fields returns every field of h.
func (h Header) Fields() HeaderFields {
	return HeaderFields{Number: h.number, ID: h.id, Date: h.date, TurnoverDate: h.turnoverDate,
		DeliveryDate: h.deliveryDate, Delivery: h.delivery, PeriodStart: h.periodStart, PeriodEnd: h.periodEnd,
		Notes: h.notes, HeaderText: h.headerText, FooterText: h.footer, Indicator: h.indicator,
		AlternativeMode: h.alternativeMode}
}

func (h Header) Number() string           { return h.number }
func (h Header) ID() string               { return h.id }
func (h Header) Date() civil.Date         { return h.date }
func (h Header) TurnoverDate() civil.Date { return h.turnoverDate }
func (h Header) DeliveryDate() civil.Date { return h.deliveryDate }
func (h Header) Delivery() string         { return h.delivery }
func (h Header) PeriodStart() civil.Date  { return h.periodStart }
func (h Header) PeriodEnd() civil.Date    { return h.periodEnd }
func (h Header) Notes() string            { return h.notes }
func (h Header) HeaderText() string       { return h.headerText }
func (h Header) FooterText() string       { return h.footer }
func (h Header) Indicator() DocIndicator  { return h.indicator }
func (h Header) AlternativeMode() bool    { return h.alternativeMode }

// IsZero reports whether h is the zero Header, which stands for none.
func (h Header) IsZero() bool { return h == Header{} }

// WithTurnoverDate returns h with the turnover date.
func (h Header) WithTurnoverDate(value civil.Date) Header {
	h.turnoverDate = value
	return h
}

// WithDelivery returns h with the delivery date and the delivery note.
func (h Header) WithDelivery(deliveryDate civil.Date, delivery string) (Header, error) {
	f := h.Fields()
	f.DeliveryDate, f.Delivery = deliveryDate, delivery
	return NewHeaderOf(f)
}

// WithPeriod returns h with the period.
func (h Header) WithPeriod(start, end civil.Date) (Header, error) {
	f := h.Fields()
	f.PeriodStart, f.PeriodEnd = start, end
	return NewHeaderOf(f)
}

// WithNotes returns h with the notes.
func (h Header) WithNotes(value string) (Header, error) {
	f := h.Fields()
	f.Notes = value
	return NewHeaderOf(f)
}

// WithTexts returns h with the header and footer texts.
func (h Header) WithTexts(headerText, footerText string) (Header, error) {
	f := h.Fields()
	f.HeaderText, f.FooterText = headerText, footerText
	return NewHeaderOf(f)
}

// WithIndicator returns h with the indicator.
func (h Header) WithIndicator(value DocIndicator) Header {
	h.indicator = value
	return h
}

// WithAlternativeMode returns h with the alternative mode.
func (h Header) WithAlternativeMode(value bool) Header {
	h.alternativeMode = value
	return h
}
