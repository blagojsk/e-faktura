// Package money is the one rounding rule the library uses: half-up, applied at the scale each layer of UJP's
// document is defined to carry (/json-struktura, "Заокружување"). A line's values are carried to 4 decimals and
// not rounded further; VAT and document totals are summed from those unrounded values and rounded once, to 2;
// the fields of UJP08-08 to UJP08-12 are whole numbers in MKD and carry two decimals in a foreign currency. A
// second rounding mode, or rounding a line before it is summed, makes the totals disagree with the gateway's own
// recomputation.
package money

import "github.com/blagojsk/e-faktura/golang/decimal"

// Mode names the one rounding mode, for a reader looking for it: half away from zero.
const Mode = "HALF_UP"

const (
	// LineScale is the decimals a line value (quantity, price, VAT per unit or per line) is carried to.
	LineScale = 4
	// TotalScale is the decimals a VAT total or a document total is rounded to.
	TotalScale = 2
	// WholeScale is the decimals of UJP08-08 to UJP08-12 (advance, final amount, gross rounded, increase,
	// decrease) in MKD. They became Decimal 15.2 on 19.10.2026; the changelog keeps an MKD sum a whole number and
	// reserves the decimals for a foreign currency, where they carry TotalScale.
	WholeScale = 0
)

// Line rounds to LineScale decimals, e.g. 4.761905 -> 4.7619.
func Line(value decimal.Decimal) decimal.Decimal {
	return value.RoundHalfUp(LineScale)
}

// Total rounds to TotalScale decimals, e.g. 0.125 -> 0.13.
func Total(value decimal.Decimal) decimal.Decimal {
	return value.RoundHalfUp(TotalScale)
}

// Whole rounds to a whole number, e.g. 3417.1001 -> 3417.
//
// ProvisionalSpec: docGrossAmountR: banking rounding (28.04 changelog) or half-up (/json-struktura, followed
// here). No example is a tie (the 21.10 multi-item sums 667.5032, and 667.5 would be 668 under either mode), so
// none settles it.
func Whole(value decimal.Decimal) decimal.Decimal {
	return value.RoundHalfUp(WholeScale)
}

// GrossRounded is docGrossAmountR: the gross rounded to a whole number in MKD, and to the two decimals of a
// foreign currency, where the 19.10.2026 changelog makes the field Decimal 15.2.
//
// ProvisionalSpec: docGrossAmountR in a foreign currency is the gross at 2 decimals: the 19.10 changelog allows
// decimals there and names no rule, and the 21.10 EUR examples (kind 510, page 63, and kind 630, page 76) have a
// whole gross, so they cannot show whether it is rounded to 0 or kept at 2.
func GrossRounded(gross decimal.Decimal, domestic bool) decimal.Decimal {
	if domestic {
		return Whole(gross)
	}
	return Total(gross)
}
