package money_test

import (
	"testing"

	"github.com/blagojsk/e-faktura/golang/decimal"
	"github.com/blagojsk/e-faktura/golang/internal/money"
)

func d(s string) decimal.Decimal { return decimal.MustParse(s) }

func equalByComparing(t *testing.T, got decimal.Decimal, want string) {
	t.Helper()
	if got.Cmp(d(want)) != 0 {
		t.Errorf("got %s, want %s", got, want)
	}
}

func scaleIs(t *testing.T, got decimal.Decimal, want int32) {
	t.Helper()
	if got.Scale() != want {
		t.Errorf("scale of %s = %d, want %d", got, got.Scale(), want)
	}
}

func TestMoney_thereIsOneRoundingModeAndItIsHalfUp(t *testing.T) {
	if money.Mode != "HALF_UP" {
		t.Errorf("Mode = %q, want HALF_UP", money.Mode)
	}
}

func TestMoney_aLineValueIsCarriedToFourDecimals(t *testing.T) {
	equalByComparing(t, money.Line(d("4.761905")), "4.7619")
	equalByComparing(t, money.Line(d("305.084754")), "305.0848")
	equalByComparing(t, money.Line(d("0.00005")), "0.0001")
	scaleIs(t, money.Line(d("5")), 4)
}

func TestMoney_aTotalIsRoundedToTwoDecimals(t *testing.T) {
	equalByComparing(t, money.Total(d("0.125")), "0.13")
	equalByComparing(t, money.Total(d("0.124")), "0.12")
	equalByComparing(t, money.Total(d("0.005")), "0.01")
	scaleIs(t, money.Total(d("5")), 2)
}

func TestMoney_aWholeNumberFieldIsRoundedToZeroDecimals(t *testing.T) {
	equalByComparing(t, money.Whole(d("3417.1001")), "3417")
	equalByComparing(t, money.Whole(d("694.5")), "695")
	scaleIs(t, money.Whole(d("300.0032")), 0)
}

func TestMoney_theRoundedGrossIsWholeInMkdAndAtTwoDecimalsInAForeignCurrency(t *testing.T) {
	equalByComparing(t, money.GrossRounded(d("667.5032"), true), "668")
	scaleIs(t, money.GrossRounded(d("667.5032"), true), 0)
	equalByComparing(t, money.GrossRounded(d("667.5032"), false), "667.50")
	scaleIs(t, money.GrossRounded(d("667.5032"), false), 2)
}

func TestMoney_halfRoundsAwayFromZeroSoAStornoMirrorsItsOriginal(t *testing.T) {
	equalByComparing(t, money.Whole(d("-694.5")), "-695")
	equalByComparing(t, money.Total(d("-0.125")), "-0.13")
}

func TestGo_theScalesAreTheDocumentedConstants(t *testing.T) {
	if money.LineScale != 4 || money.TotalScale != 2 || money.WholeScale != 0 {
		t.Errorf("scales = %d, %d, %d; want 4, 2, 0", money.LineScale, money.TotalScale, money.WholeScale)
	}
}
