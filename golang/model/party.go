package model

// Party is the seller or the buyer. The seller is always an identified business. A buyer is a business with a
// ЕДБ, a non-resident with a foreign tax number, or a private individual (NaturalPerson), who is billed on a 170
// with a complete address and refused by name on every other kind.
//
// The ЕДБ is required and not format-checked: a 13-digit rule would reject legitimate cross-border
// counterparties and fixture cases the library cannot confirm. The zero Party is none.
type Party struct {
	country                    Country
	tin, foreignTin, vatNumber string
	name                       string
	address                    Address
	subsidiary                 Subsidiary
	contact, email             string
}

// PartyFields is every field of a Party, for NewParty. A zero Country is MK; "" and a zero Address or Subsidiary
// leave a field out.
type PartyFields struct {
	Country                    Country
	Tin, ForeignTin, VatNumber string
	Name                       string
	Address                    Address
	Subsidiary                 Subsidiary
	Contact, Email             string
}

// NewParty checks and returns a party of every field.
func NewParty(f PartyFields) (Party, error) {
	if f.Country.IsZero() {
		f.Country = CountryMK
	}
	var c check
	c.optional(f.Tin, "UJP03-03", "tin", 30)
	c.optional(f.ForeignTin, "UJP05-04", "foreignTin", 30)
	c.optional(f.VatNumber, "UJP03-05", "vatNumber", 30)
	c.required(f.Name, "UJP03-06", "name", 150)
	c.optional(f.Contact, "UJP03-11", "contact", 200)
	c.optional(f.Email, "UJP03-12", "email", 60)
	if c.err != nil {
		return Party{}, c.err
	}
	return Party{country: f.Country, tin: f.Tin, foreignTin: f.ForeignTin, vatNumber: f.VatNumber, name: f.Name,
		address: f.Address, subsidiary: f.Subsidiary, contact: f.Contact, email: f.Email}, nil
}

// Company is a business known by its ЕДБ, with a complete address.
func Company(name, tin string, address Address) (Party, error) {
	var c check
	c.required(tin, "UJP03-03", "tin", 30)
	c.present(!address.IsZero(), "UJP03-07", "address")
	if c.err != nil {
		return Party{}, c.err
	}
	return NewParty(PartyFields{Country: CountryMK, Tin: tin, Name: name, Address: address})
}

// ForeignCompany is a non-resident business: a foreign tax number (UJP05-04) in place of a ЕДБ.
func ForeignCompany(country Country, foreignTin, name string, address Address) (Party, error) {
	var c check
	c.required(foreignTin, "UJP05-04", "foreignTin", 30)
	c.present(!address.IsZero(), "UJP05-07", "address")
	if c.err != nil {
		return Party{}, c.err
	}
	return NewParty(PartyFields{Country: country, ForeignTin: foreignTin, Name: name, Address: address})
}

// NaturalPerson is a private individual known by name, and whatever address is on record (the zero Address for
// none); refused wherever a business is required.
func NaturalPerson(name string, address Address) (Party, error) {
	return NewParty(PartyFields{Country: CountryMK, Name: name, Address: address})
}

// Fields returns every field of p.
func (p Party) Fields() PartyFields {
	return PartyFields{Country: p.country, Tin: p.tin, ForeignTin: p.foreignTin, VatNumber: p.vatNumber,
		Name: p.name, Address: p.address, Subsidiary: p.subsidiary, Contact: p.contact, Email: p.email}
}

func (p Party) Country() Country       { return p.country }
func (p Party) Tin() string            { return p.tin }
func (p Party) ForeignTin() string     { return p.foreignTin }
func (p Party) VatNumber() string      { return p.vatNumber }
func (p Party) Name() string           { return p.name }
func (p Party) Address() Address       { return p.address }
func (p Party) Subsidiary() Subsidiary { return p.subsidiary }
func (p Party) Contact() string        { return p.contact }
func (p Party) Email() string          { return p.email }

// IsZero reports whether p is the zero Party, which stands for none.
func (p Party) IsZero() bool { return p == Party{} }

// IsNaturalPerson is true exactly when the party carries no tax number of either kind.
func (p Party) IsNaturalPerson() bool {
	return p.tin == "" && p.foreignTin == ""
}

func (p Party) with(change func(*PartyFields)) (Party, error) {
	f := p.Fields()
	change(&f)
	return NewParty(f)
}

// WithCountry returns p in another country.
func (p Party) WithCountry(value Country) (Party, error) {
	return p.with(func(f *PartyFields) { f.Country = value })
}

// WithForeignTin returns p with a foreign tax number.
func (p Party) WithForeignTin(value string) (Party, error) {
	return p.with(func(f *PartyFields) { f.ForeignTin = value })
}

// WithVatNumber returns p with a VAT number.
func (p Party) WithVatNumber(value string) (Party, error) {
	return p.with(func(f *PartyFields) { f.VatNumber = value })
}

// WithSubsidiary returns p with a subsidiary.
func (p Party) WithSubsidiary(value Subsidiary) (Party, error) {
	return p.with(func(f *PartyFields) { f.Subsidiary = value })
}

// WithContact returns p with a contact.
func (p Party) WithContact(value string) (Party, error) {
	return p.with(func(f *PartyFields) { f.Contact = value })
}

// WithEmail returns p with an email address.
func (p Party) WithEmail(value string) (Party, error) {
	return p.with(func(f *PartyFields) { f.Email = value })
}
