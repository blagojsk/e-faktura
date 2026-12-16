package model

import (
	"slices"
	"strings"

	"github.com/blagojsk/e-faktura/golang/civil"
	"github.com/blagojsk/e-faktura/golang/decimal"
)

// VatGroup is one of the four tax-rate groups (the code list for UJP07-14 and UJP09-01-03). The letters are not
// alphabetical by rate: DDV-V is 10 and DDV-B is 5. The rates themselves are public tax law, independent of the
// wire format. The zero VatGroup is none.
type VatGroup int

const (
	DdvA VatGroup = iota + 1
	DdvV
	DdvB
	DdvG
)

// VatGroups lists the four groups.
func VatGroups() []VatGroup {
	return []VatGroup{DdvA, DdvV, DdvB, DdvG}
}

// Code is the group's code as UJP's code list spells it, e.g. DDV-A.
func (g VatGroup) Code() string {
	switch g {
	case DdvA:
		return "DDV-A"
	case DdvV:
		return "DDV-V"
	case DdvB:
		return "DDV-B"
	case DdvG:
		return "DDV-G"
	}
	return "null"
}

// Percent is the rate as a percentage: 18, 10, 5 or 0 (UJP07-13, UJP09-01-04).
func (g VatGroup) Percent() decimal.Decimal {
	switch g {
	case DdvA:
		return decimal.FromInt(18)
	case DdvV:
		return decimal.FromInt(10)
	case DdvB:
		return decimal.FromInt(5)
	case DdvG:
		return decimal.FromInt(0)
	}
	return decimal.Decimal{}
}

// String is the group's code.
func (g VatGroup) String() string { return g.Code() }

// VatGroupFromCode is the group with this code, or the zero VatGroup when the code names none.
func VatGroupFromCode(code string) VatGroup {
	for _, g := range VatGroups() {
		if g.Code() == code {
			return g
		}
	}
	return 0
}

// VatImpact is how a tax indicator affects the VAT calculation, the axis the gateway's own validation branches on
// (the API description's "Валидација на даночни индикатори", /тест_апи). The first four are described there;
// Marginalna appears only in the gateway's TaxIndicatorDto enumeration (openapi-2026-10-20) with no description
// of its arithmetic. The zero VatImpact is none.
type VatImpact int

const (
	// Standard: VAT is calculated at the group's rate and shown.
	Standard VatImpact = iota + 1
	// Nula: a 0% item, no VAT is calculated and 0 is shown.
	Nula
	// Osloboden: turnover exempt from VAT, no VAT is calculated or shown, 0 is sent.
	Osloboden
	// Prenesen: transferred tax liability under article 32, no VAT on the items or the document totals, but it
	// is shown in the totals per tax indicator, with a note.
	Prenesen
	// Marginalna: the margin scheme. How the gateway computes it is not described by any obtained document.
	Marginalna
)

// String is the impact's Java name, e.g. STANDARD.
func (v VatImpact) String() string {
	switch v {
	case Standard:
		return "STANDARD"
	case Nula:
		return "NULA"
	case Osloboden:
		return "OSLOBODEN"
	case Prenesen:
		return "PRENESEN"
	case Marginalna:
		return "MARGINALNA"
	}
	return "null"
}

func vatImpactOf(name string) VatImpact {
	for v := Standard; v <= Marginalna; v++ {
		if v.String() == name {
			return v
		}
	}
	panic("model: unknown VAT impact " + name)
}

// TaxIndicator is a tax indicator (UJP07-19, UJP09-01-01): the code, how it affects the VAT calculation, the
// rate group the catalogue pairs it with, and the note the gateway wants printed with it. About 90 sales
// indicators exist and the list grows with the changelog, so this is a value and not an enum: look one up in
// TaxIndicatorsSnapshot20260827, or state an indicator the snapshot does not know by its impact.
//
// The group is the zero VatGroup for an indicator the catalogue offers with several groups (for example
// DDV-14-4); the line's own group then decides the rate. A note is required unless the impact is Standard: the
// gateway refuses an invalid note (E1032), and every non-standard indicator in the catalogue carries one. The
// zero TaxIndicator is none.
type TaxIndicator struct {
	code      string
	vatImpact VatImpact
	group     VatGroup
	note      string
}

// NewTaxIndicator checks and returns the indicator; group 0 and note "" leave them out.
func NewTaxIndicator(code string, vatImpact VatImpact, group VatGroup, note string) (TaxIndicator, error) {
	var c check
	c.required(code, "UJP07-19", "taxIndicator.code", 30)
	c.present(vatImpact != 0, "UJP07-19", "taxIndicator.vatImpact")
	c.optional(note, "UJP09-01-02", "vatTaxIndicatorNote", 200)
	c.that(vatImpact == Standard || note != "", "UJP09-01-02", "vatTaxIndicatorNote",
		"is required for "+code+", whose impact is "+vatImpact.String())
	if c.err != nil {
		return TaxIndicator{}, c.err
	}
	return TaxIndicator{code: code, vatImpact: vatImpact, group: group, note: note}, nil
}

// StandardIndicator is the plain indicator of a rate group: DDV-A, DDV-V, DDV-B.
func StandardIndicator(group VatGroup) TaxIndicator {
	return TaxIndicator{code: group.Code(), vatImpact: Standard, group: group}
}

func (t TaxIndicator) Code() string         { return t.code }
func (t TaxIndicator) VatImpact() VatImpact { return t.vatImpact }
func (t TaxIndicator) Group() VatGroup      { return t.group }
func (t TaxIndicator) Note() string         { return t.note }

// IsZero reports whether t is the zero TaxIndicator.
func (t TaxIndicator) IsZero() bool { return t == TaxIndicator{} }

// TaxIndicatorSnapshot is an immutable set of indicators looked up by code, with the date it was taken.
type TaxIndicatorSnapshot struct {
	retrievedOn civil.Date
	order       []string
	byCode      map[string]TaxIndicator
}

// RetrievedOn is when the catalogue was read.
func (s *TaxIndicatorSnapshot) RetrievedOn() civil.Date { return s.retrievedOn }

// Find returns the indicator with this code, and whether the snapshot knows it.
func (s *TaxIndicatorSnapshot) Find(code string) (TaxIndicator, bool) {
	t, ok := s.byCode[code]
	return t, ok
}

// Get returns the indicator with this code, refusing by name when the snapshot does not know it.
func (s *TaxIndicatorSnapshot) Get(code string) (TaxIndicator, error) {
	t, ok := s.byCode[code]
	if !ok {
		return TaxIndicator{}, &DocumentValidationError{Message: "UJP07-19 taxIndicator " + code +
			" is not in the snapshot of " + s.retrievedOn.String() + "; state its vatImpact explicitly"}
	}
	return t, nil
}

// All returns every indicator, in the page's order.
func (s *TaxIndicatorSnapshot) All() []TaxIndicator {
	all := make([]TaxIndicator, 0, len(s.order))
	for _, code := range s.order {
		all = append(all, s.byCode[code])
	}
	return all
}

// Codes returns every code, in the page's order.
func (s *TaxIndicatorSnapshot) Codes() []string {
	return slices.Clone(s.order)
}

// TaxIndicatorsSnapshot20260827 is the tax-indicator catalogue as a dated snapshot, because the list changed
// three times between July and October 2026 and a closed enum would go stale with the next changelog entry. A
// caller may still name an indicator the snapshot does not know, with NewTaxIndicator and its impact. It is named
// for the page's last edit, which is the version of the catalogue it holds; RetrievedOn is when it was read.
//
// The snapshot is the sales table of efakturawiki.ujp.gov.mk/danocni-indikatori, retrieved 2026-10-19 (the
// page's last edit is 2026-08-27; the 02.10 changelog lists the same codes as new). The page carries a code, a
// name, a note, a description and the rate group. It carries no vatImpact, so the impact of each entry is this
// library's reading of its name, against the four descriptions in the API description's "Валидација на даночни
// индикатори" and the gateway's own examples, which settle only DDV-G (Nula) and DDV-A (Standard). Which impact
// a code has matters only for Standard against the rest (VAT calculated or not) and for Prenesen (VAT shown in
// the per-indicator totals only); Nula against Osloboden is a label.
//
// Two rows are not byte for byte as the page prints them. The page prints DDV-10-14-4-6 twice, the second for
// article 14 paragraph 6; the changelog's list of new indicators names DDV-10-14-6, so the second row is stored
// under that code. Four codes contain a Cyrillic letter on the page (DDV-11-A-О, DDV-PNPI-DS-А, DDV-PNPI-А,
// DDV-M-ТО) and are stored exactly so, with the letter escaped in this source: a lookup does not normalise it.
// The nine purchase-side indicators (DDV-22 to DDV-36) are not part of the snapshot.
//
// ProvisionalSpec: vatImpact of every entry except DDV-A, DDV-V, DDV-B and DDV-G is the library's reading of the
// indicator's name: the /danocni-indikatori page has no vatImpact column.
var TaxIndicatorsSnapshot20260827 = parseTaxIndicators(civil.DateOf(2026, 10, 19), taxIndicatorRows)

func parseTaxIndicators(retrievedOn civil.Date, rows []string) *TaxIndicatorSnapshot {
	s := &TaxIndicatorSnapshot{retrievedOn: retrievedOn, byCode: map[string]TaxIndicator{}}
	for _, row := range rows {
		columns := strings.SplitN(row, "|", 4)
		var group VatGroup
		if columns[2] != "-" {
			group = VatGroupFromCode("DDV-" + columns[2])
		}
		if _, exists := s.byCode[columns[0]]; !exists {
			s.order = append(s.order, columns[0])
		}
		s.byCode[columns[0]] = TaxIndicator{code: columns[0], vatImpact: vatImpactOf(columns[1]), group: group,
			note: strings.TrimSpace(columns[3])}
	}
	return s
}

// taxIndicatorRows are the rows of the page: code, impact, rate group letter (or - when several), note.
var taxIndicatorRows = []string{
	"DDV-G|NULA|G|ДДВ не е пресметан согласно член 51 став 3 од ЗДДВ",
	"DDV-A|STANDARD|A|",
	"DDV-V|STANDARD|V|",
	"DDV-B|STANDARD|B|",
	"DDV-7-I|NULA|G|ДДВ не е пресметан согласно член 24 став 1 точка 1 од ЗДДВ",
	"DDV-8-2|NULA|G|ДДВ не е пресметан согласно член 24 став 1 точка 2 од ЗДДВ",
	"DDV-8-3|NULA|G|ДДВ не е пресметан согласно член 24 став 1 точка 3 од ЗДДВ",
	"DDV-8-4|NULA|G|ДДВ не е пресметан согласно член 24 став 1 точка 4 од ЗДДВ",
	"DDV-8-5|NULA|G|ДДВ не е пресметан согласно член 24 став 1 точка 5 од ЗДДВ",
	"DDV-8-6|NULA|G|ДДВ не е пресметан согласно член 24 став 1 точка 6 од ЗДДВ",
	"DDV-8-7|NULA|G|ДДВ не е пресметан согласно член 24 став 1 точка 7 од ЗДДВ",
	"DDV-8-8|NULA|G|ДДВ не е пресметан согласно член 24 став 1 точка 8 од ЗДДВ",
	"DDV-8-9|NULA|G|ДДВ не е пресметан согласно член 24 став 1 точка 9 од ЗДДВ",
	"DDV-8-10|NULA|G|ДДВ не е пресметан согласно член 24 став 1 точка 10 од ЗДДВ",
	"DDV-8-P|NULA|G|ДДВ не е пресметан согласно член 24-а од ЗДДВ",
	"DDV-8-ZDSJD|NULA|G|ДДВ не е пресметан согласно член 15-б од ЗДСЈД",
	"DDV-8-DR|NULA|G|ДДВ не е пресметан согласно друг пропис",
	"DDV-8-Z|NULA|G|ДДВ не е пресметан согласно член 38-б од ЗДДВ",
	"DDV-9-1|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 1 од ЗДДВ",
	"DDV-9-2|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 2 од ЗДДВ",
	"DDV-9-3|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 3 од ЗДДВ",
	"DDV-9-4|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 4 од ЗДДВ",
	"DDV-9-5|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 5 од ЗДДВ",
	"DDV-9-6|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 6 од ЗДДВ",
	"DDV-9-7|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 7 од ЗДДВ",
	"DDV-9-8|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 8 од ЗДДВ",
	"DDV-9-8-a|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 8-a од ЗДДВ",
	"DDV-9-9|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 9 од ЗДДВ",
	"DDV-9-10|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 10 од ЗДДВ",
	"DDV-9-11|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 11 од ЗДДВ",
	"DDV-9-12|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 12 од ЗДДВ",
	"DDV-9-13|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 13 од ЗДДВ",
	"DDV-9-14|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 14 од ЗДДВ",
	"DDV-9-15|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 15 од ЗДДВ",
	"DDV-9-16|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 16 од ЗДДВ",
	"DDV-9-17|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 17 од ЗДДВ",
	"DDV-9-17-a|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 17-a од ЗДДВ",
	"DDV-9-17-b|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 17-б од ЗДДВ",
	"DDV-9-18|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 18 од ЗДДВ",
	"DDV-9-19|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 19 од ЗДДВ",
	"DDV-9-19-a|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 19-а од ЗДДВ",
	"DDV-9-19-b|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 19-б од ЗДДВ",
	"DDV-9-20|OSLOBODEN|G|ДДВ не е пресметан согласно член 23 точка 20 од ЗДДВ",
	"DDV-9-DR|OSLOBODEN|G|ДДВ не е пресметан согласно друг пропис",
	"DDV-10-13-1-1|OSLOBODEN|G|Прометот на добра не е предмет на оданочување во земјата согласно член 2 и 13 став 1 точка 1 од ЗДДВ",
	"DDV-10-13-1-2|OSLOBODEN|G|Прометот на добра не е предмет на оданочување во земјата согласно член 2 и 13 став 1 точка 2 од ЗДДВ",
	"DDV-10-13-1-3|OSLOBODEN|G|Прометот на добра не е предмет на оданочување во земјата согласно член 2 и 13 став 1 точка 3 од ЗДДВ",
	"DDV-10-13-1-4|OSLOBODEN|G|Прометот на добра не е предмет на оданочување во земјата согласно член 2 и 13 став 1 точка 4 од ЗДДВ",
	"DDV-10-13-1-5|OSLOBODEN|G|Прометот на добра не е предмет на оданочување во земјата согласно член 2 и 13 став 1 точка 5 од ЗДДВ",
	"DDV-10-13-3|OSLOBODEN|G|Прометот на добра не е предмет на оданочување во земјата согласно член 2 и 13 став 3 од ЗДДВ",
	"DDV-10-14-2|OSLOBODEN|G|Прометот не е предмет на оданочување во земјата согласно член 2 и 14 став 2 од ЗДДВ",
	"DDV-10-14-4-1|OSLOBODEN|G|Прометот не е предмет на оданочување во земјата согласно член 2 и 14 став 4 точка 1 од ЗДДВ",
	"DDV-10-14-4-2|OSLOBODEN|G|Прометот не е предмет на оданочување во земјата согласно член 2 и 14 став 4 точка 2 од ЗДДВ",
	"DDV-10-14-4-3|OSLOBODEN|G|Прометот не е предмет на оданочување во земјата согласно член 2 и 14 став 4 точка 3 од ЗДДВ",
	"DDV-10-14-4-4|OSLOBODEN|G|Прометот не е предмет на оданочување во земјата согласно член 2 и 14 став 4 точка 4 од ЗДДВ",
	"DDV-10-14-4-5|OSLOBODEN|G|Прометот не е предмет на оданочување во земјата согласно член 2 и 14 став 4 точка 5 од ЗДДВ",
	"DDV-10-14-4-6|OSLOBODEN|G|Прометот не е предмет на оданочување во земјата согласно член 2 и 14 став 4 точка 6 од ЗДДВ",
	"DDV-10-14-4-7|OSLOBODEN|G|Прометот не е предмет на оданочување во земјата согласно член 2 и 14 став 4 точка 7 од ЗДДВ",
	"DDV-10-14-4-8|OSLOBODEN|G|Прометот не е предмет на оданочување во земјата согласно член 2 и 14 став 4 точка 8 од ЗДДВ",
	"DDV-10-14-4-9|OSLOBODEN|G|Прометот не е предмет на оданочување во земјата согласно член 2 и 14 став 4 точка 9 од ЗДДВ",
	"DDV-10-14-4-10|OSLOBODEN|G|Прометот не е предмет на оданочување во земјата согласно член 2 и 14 став 4 точка 10 од ЗДДВ",
	"DDV-10-14-4-11|OSLOBODEN|G|Прометот не е предмет на оданочување во земјата согласно член 2 и 14 став 4 точка 11 од ЗДДВ",
	"DDV-10-14-6|OSLOBODEN|G|Прометот не е предмет на оданочување во земјата согласно член 2 и 14 став 6 од ЗДДВ",
	"DDV-11-A-G|PRENESEN|A|Пренесување на даночна обврска согласно член 32-а став 1 точка 1 од ЗДДВ",
	"DDV-11-A-\u041e|PRENESEN|A|Пренесување на даночна обврска согласно член 32-а став 1 точка 2 од ЗДДВ",
	"DDV-PNPI-DS-\u0410|PRENESEN|A|Пренесување на даночна обврска согласно член 32-а став 1 точка 3 од ЗДДВ",
	"DDV-PNPI-DS-V|PRENESEN|V|Пренесување на даночна обврска согласно член 32-а став 1 точка 3 од ЗДДВ",
	"DDV-PNPI-DS-B|PRENESEN|B|Пренесување на даночна обврска согласно член 32-а став 1 точка 3 од ЗДДВ",
	"DDV-PNPI-\u0410|STANDARD|A|Промет во постапка на присилна наплата или присилно извршување согласно член 43-а од ЗДДВ",
	"DDV-PNPI-V|STANDARD|V|Промет во постапка на присилна наплата или присилно извршување согласно член 43-а од ЗДДВ",
	"DDV-PNPI-B|STANDARD|B|Промет во постапка на присилна наплата или присилно извршување согласно член 43-а од ЗДДВ",
	"DDV-12-4|PRENESEN|A|Данок кој се должи член 32 точка 4 од ЗДДВ",
	"DDV-14-4|PRENESEN|-|Данок кој се должи член 32 точка 4 од ЗДДВ",
	"DDV-12-5|PRENESEN|A|Данок кој се должи член 32 точка 5 од ЗДДВ",
	"DDV-14-5|PRENESEN|-|Данок кој се должи член 32 точка 5 од ЗДДВ",
	"DDV-uvoz|PRENESEN|-|Данок кој се должи согласно член 32 точка 2 од ЗДДВ",
	"DDV-M-\u0422\u041e|MARGINALNA|A|Маргинална шема за оданочување на тур-оператори",
	"DDV-M-18|MARGINALNA|A|Маргинална шема за оданочување на употребувани добра",
	"DDV-M-5|MARGINALNA|B|Маргинална шема за оданочување на употребувани добра",
	"DDV-PS|OSLOBODEN|G|Проодна ставка согласно член 18 точка 3 од ЗДДВ",
	"DDV-18-BN|STANDARD|A|",
	"DDV-10-BN|STANDARD|V|",
	"DDV-5-BN|STANDARD|B|",
	"DDV-vaucer-E|STANDARD|-|Еднонаменски вредносен ваучер",
	"DDV-vaucer-P|OSLOBODEN|G|Повеќе наменски вредносен ваучер - Не се пресметува ДДВ",
	"ZDSJD-18|STANDARD|A|Промет кој подлежи на даночни потикнувања согласно Законот за донации и за спонзорства во јавните дејности.",
	"ZDSJD-10|STANDARD|V|Промет кој подлежи на даночни потикнувања согласно Законот за донации и за спонзорства во јавните дејности.",
	"ZDSJD-5|STANDARD|B|Промет кој подлежи на даночни потикнувања согласно Законот за донации и за спонзорства во јавните дејности.",
	"DDV-14-3-18|STANDARD|A|Промет кој подлежи на оданочување со ДДВ согласно член 14 став 3 од ЗДДВ",
	"DDV-14-3-5|STANDARD|B|Промет кој подлежи на оданочување со ДДВ согласно член 14 став 3 од ЗДДВ",
}
